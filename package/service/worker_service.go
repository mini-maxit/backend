package service

import (
	"time"

	"github.com/mini-maxit/backend/internal/database"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	"github.com/mini-maxit/backend/package/repository"
	"github.com/mini-maxit/backend/package/utils"
)

type WorkerService interface {
	GetStatus(currentUser *schemas.User) (*schemas.WorkersStatus, error)
	GetQueueStatus(currentUser *schemas.User) (*schemas.QueueStatus, error)
	ReconnectQueue(currentUser *schemas.User) error
}

type workerService struct {
	queueService         QueueService
	submissionRepository repository.SubmissionRepository
	db                   database.Database
}

var workerStatusTimeout = 10 * time.Second

func (ws *workerService) GetStatus(currentUser *schemas.User) (*schemas.WorkersStatus, error) {
	if err := utils.ValidateRoleAccess(
		currentUser.Role,
		[]types.UserRole{types.UserRoleAdmin, types.UserRoleTeacher},
	); err != nil {
		return nil, errors.ErrForbidden
	}

	requestedAt := time.Now()
	if err := ws.queueService.PublishWorkerStatus(); err != nil {
		return nil, err
	}

	mux, cond := ws.queueService.StatusMux(), ws.queueService.StatusCond()
	mux.Lock()
	defer mux.Unlock()

	// Wait for a status received after our request; checking StatusTime (not just
	// catching a Broadcast) means a reply that lands before we wait is not lost.
	timedOut := false
	timer := time.AfterFunc(workerStatusTimeout, func() {
		mux.Lock()
		timedOut = true
		mux.Unlock()
		cond.Broadcast()
	})
	defer timer.Stop()

	for !ws.queueService.LastWorkerStatus().StatusTime.After(requestedAt) {
		if timedOut {
			return nil, errors.ErrTimeout
		}
		cond.Wait()
	}
	result := ws.queueService.LastWorkerStatus()
	return &result, nil
}

func NewWorkerService(queueService QueueService, submissionRepository repository.SubmissionRepository, db database.Database) WorkerService {
	return &workerService{
		queueService:         queueService,
		submissionRepository: submissionRepository,
		db:                   db,
	}
}

func (ws *workerService) GetQueueStatus(currentUser *schemas.User) (*schemas.QueueStatus, error) {
	// Only admin can check queue status
	if err := utils.ValidateRoleAccess(
		currentUser.Role,
		[]types.UserRole{types.UserRoleAdmin},
	); err != nil {
		return nil, errors.ErrForbidden
	}

	connected := ws.queueService.IsConnected()

	pending, err := ws.submissionRepository.CountAwaitingResult(ws.db)
	if err != nil {
		return nil, err
	}

	return &schemas.QueueStatus{
		Connected:          connected,
		PendingSubmissions: int(pending),
		LastChecked:        time.Now(),
	}, nil
}

func (ws *workerService) ReconnectQueue(currentUser *schemas.User) error {
	// Only admin can trigger reconnection
	if err := utils.ValidateRoleAccess(
		currentUser.Role,
		[]types.UserRole{types.UserRoleAdmin},
	); err != nil {
		return errors.ErrForbidden
	}

	// Check if queue is connected
	if !ws.queueService.IsConnected() {
		return errors.ErrQueueNotConnected
	}

	// Process pending submissions
	err := ws.queueService.RetryPendingSubmissions(ws.db)
	if err != nil {
		return err
	}

	return nil
}
