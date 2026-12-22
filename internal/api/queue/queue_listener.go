package queue

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/queue"
	"github.com/mini-maxit/backend/package/service"
	"github.com/mini-maxit/backend/package/utils"
	amqp "github.com/rabbitmq/amqp091-go"
	"go.uber.org/zap"
)

const (
	Success = iota + 1
	Failed
	InternalError
)

const MessageTypeTask = "task"
const MessageTypeHandshake = "handshake"
const MessageTypeStatus = "status"

const (
	maxAttempts     = 3
	pendingInterval = time.Minute
)

var retryDelay = 2 * time.Second

// errInvalidMessage marks messages that can never succeed, so they are dropped without a retry.
var errInvalidMessage = errors.New("invalid message")

type Listener interface {
	// Start starts the queue listener
	Start() error
	// Shutdown stops the queue listener
	Shutdown() error
}

type listener struct {
	// Services
	database          database.Database
	taskService       service.TaskService
	queueService      service.QueueService
	submissionService service.SubmissionService
	languageService   service.LanguageService

	// Queue client
	queueClient       queue.Client
	responseQueueName string

	// Control channels
	done     chan struct{}
	shutdown chan struct{}

	// Logger
	logger *zap.SugaredLogger
}

func NewListener(
	db database.Database,
	taskService service.TaskService,
	queueService service.QueueService,
	submissionService service.SubmissionService,
	langService service.LanguageService,
	queueClient queue.Client,
	responseQueueName string,
) Listener {
	log := utils.NewNamedLogger("queue_listener")

	return &listener{
		database:          db,
		taskService:       taskService,
		queueService:      queueService,
		submissionService: submissionService,
		languageService:   langService,
		queueClient:       queueClient,
		responseQueueName: responseQueueName,
		done:              make(chan struct{}),
		shutdown:          make(chan struct{}),
		logger:            log,
	}
}

func (ql *listener) Start() error {
	ql.logger.Info("Starting queue listener...")

	// Register callback to send handshake on reconnection
	ql.queueClient.OnReconnect(func() {
		ql.logger.Info("Queue reconnected, sending handshake...")
		if err := ql.queueService.PublishHandshake(); err != nil {
			ql.logger.Warnf("Failed to publish handshake after reconnect: %v", err)
		}
	})
	// The API works without the broker, so a failed handshake must not stop the app: it is sent again on reconnect.
	if err := ql.queueService.PublishHandshake(); err != nil {
		ql.logger.Warnf("Failed to publish handshake: %v", err)
	}

	// Start listening in background
	go ql.run()
	go ql.publishPending()

	return nil
}

// publishPending regularly queues submissions that were accepted while the broker was unavailable.
func (ql *listener) publishPending() {
	ticker := time.NewTicker(pendingInterval)
	defer ticker.Stop()

	for {
		if ql.queueClient.IsConnected() {
			if err := ql.queueService.RetryPendingSubmissions(ql.database); err != nil {
				ql.logger.Warnf("Failed to queue pending submissions: %v", err)
			}
		}
		select {
		case <-ql.shutdown:
			return
		case <-ticker.C:
		}
	}
}

func (ql *listener) Shutdown() error {
	ql.logger.Info("Shutting down the queue listener...")
	close(ql.shutdown)
	<-ql.done
	ql.logger.Info("Queue listener shut down successfully")
	return nil
}

func (ql *listener) run() {
	defer close(ql.done)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ql.shutdown:
			ql.logger.Info("Shutdown signal received")
			return
		case <-ticker.C:
			if ql.queueClient.IsConnected() {
				// Try to start listening (will block until error or shutdown)
				if err := ql.listen(); err != nil {
					ql.logger.Warnf("Listening failed: %v. Will retry...", err)
				}
			}
		}
	}
}

func (ql *listener) listen() error {
	msgs, err := ql.queueClient.Consume(ql.responseQueueName)
	if err != nil {
		return err
	}

	ql.logger.Info("Started listening for messages...")

	for {
		select {
		case <-ql.shutdown:
			return nil
		case msg, ok := <-msgs:
			if !ok {
				return errors.New("message channel closed")
			}
			ql.processMessage(msg)
		}
	}
}

// processMessage handles one delivery and always settles it. A failure is retried a few times, because the database may
// be briefly unavailable. A task that still fails is marked as failed, so the submission does not wait forever.
func (ql *listener) processMessage(msg amqp.Delivery) {
	queueMessage := schemas.QueueResponseMessage{}
	if err := json.Unmarshal(msg.Body, &queueMessage); err != nil {
		ql.logger.Error("Failed to unmarshal message:", err)
		_ = msg.Nack(false, false)
		return
	}
	ql.logger.Infof("Received message: %s of type %s", queueMessage.MessageID, queueMessage.Type)

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err := ql.handle(queueMessage)
		if err == nil {
			_ = msg.Ack(false)
			ql.logger.Infof("Successfully processed message: %s", queueMessage.MessageID)
			return
		}
		ql.logger.Errorf("Failed to process message %s (attempt %d of %d): %s", queueMessage.MessageID, attempt, maxAttempts, err)
		if errors.Is(err, errInvalidMessage) {
			_ = msg.Nack(false, false)
			return
		}
		if !ql.waitRetry() {
			_ = msg.Nack(false, true)
			return
		}
	}

	if queueMessage.Type == MessageTypeTask {
		if err := ql.markFailed(queueMessage.MessageID, "The result could not be saved"); err != nil {
			// The database is still unavailable: keep the result in the queue.
			ql.logger.Errorf("Failed to mark submission %s as failed: %s", queueMessage.MessageID, err)
			_ = msg.Nack(false, true)
			return
		}
	}
	_ = msg.Nack(false, false)
}

// waitRetry pauses before the next attempt. It returns false when the listener is shutting down.
func (ql *listener) waitRetry() bool {
	select {
	case <-ql.shutdown:
		return false
	case <-time.After(retryDelay):
		return true
	}
}

// handle processes a message once. A panic is returned as an error.
func (ql *listener) handle(queueMessage schemas.QueueResponseMessage) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()

	switch queueMessage.Type {
	case MessageTypeTask:
		return ql.handleTaskMessage(queueMessage)
	case MessageTypeHandshake:
		return ql.handleHandshakeMessage(queueMessage)
	case MessageTypeStatus:
		return ql.handleStatusMessage(queueMessage)
	default:
		return fmt.Errorf("%w: unknown type %q", errInvalidMessage, queueMessage.Type)
	}
}

func (ql *listener) markFailed(messageID, reason string) error {
	submissionID, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: submission ID: %w", errInvalidMessage, err)
	}
	return ql.database.Transaction(func(session database.Database) error {
		return ql.submissionService.MarkFailed(session, submissionID, reason)
	})
}

func (ql *listener) handleTaskMessage(queueMessage schemas.QueueResponseMessage) error {
	if !queueMessage.Ok {
		return ql.markFailed(queueMessage.MessageID, "Worker error: "+workerError(queueMessage))
	}

	submissionID, err := strconv.ParseInt(queueMessage.MessageID, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: submission ID: %w", errInvalidMessage, err)
	}
	return ql.database.Transaction(func(session database.Database) error {
		_, err := ql.submissionService.CreateSubmissionResult(session, submissionID, queueMessage)
		return err
	})
}

func (ql *listener) handleHandshakeMessage(queueMessage schemas.QueueResponseMessage) error {
	// Without this check an error reply would look like a worker that supports no languages.
	if !queueMessage.Ok {
		return fmt.Errorf("%w: worker error: %s", errInvalidMessage, workerError(queueMessage))
	}

	handshakeResponse := schemas.HandShakeResponsePayload{}
	if err := json.Unmarshal(queueMessage.Payload, &handshakeResponse); err != nil {
		return fmt.Errorf("%w: handshake payload: %w", errInvalidMessage, err)
	}
	return ql.database.Transaction(func(session database.Database) error {
		return ql.languageService.Init(session, handshakeResponse)
	})
}

func (ql *listener) handleStatusMessage(queueMessage schemas.QueueResponseMessage) error {
	if !queueMessage.Ok {
		return fmt.Errorf("%w: worker error: %s", errInvalidMessage, workerError(queueMessage))
	}

	statusResponse := schemas.StatusResponsePayload{}
	if err := json.Unmarshal(queueMessage.Payload, &statusResponse); err != nil {
		return fmt.Errorf("%w: status payload: %w", errInvalidMessage, err)
	}
	return ql.queueService.UpdateWorkerStatus(statusResponse)
}

// workerError returns the reason from a worker reply with ok=false.
func workerError(queueMessage schemas.QueueResponseMessage) string {
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(queueMessage.Payload, &payload); err != nil || payload.Error == "" {
		return "unknown"
	}
	return payload.Error
}
