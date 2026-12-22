package queue_test

import (
	"context"
	stderrors "errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/mini-maxit/backend/internal/api/queue"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/schemas"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestMain(m *testing.M) {
	*queue.RetryDelay = time.Millisecond
	os.Exit(m.Run())
}

const taskMessage = `{"message_id":"12","type":"task","ok":true}`

// fakeClient is a minimal queue.Client whose Consume channel the test feeds directly.
type fakeClient struct {
	mu          sync.Mutex
	msgs        chan amqp.Delivery
	onReconnect func()
}

func (f *fakeClient) Publish(context.Context, string, string, []byte) error { return nil }
func (f *fakeClient) IsConnected() bool                                     { return true }
func (f *fakeClient) Consume(string) (<-chan amqp.Delivery, error)          { return f.msgs, nil }
func (f *fakeClient) Start(context.Context) error                           { return nil }
func (f *fakeClient) Shutdown() error                                       { return nil }
func (f *fakeClient) OnReconnect(cb func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onReconnect = cb
}

// outcome records how a delivery was settled.
type outcome string

const (
	outcomeAck    outcome = "ack"
	outcomeNack   outcome = "nack"
	outcomeRetry  outcome = "requeue"
	outcomeReject outcome = "reject"
)

type recordingAck struct{ out chan outcome }

func (a recordingAck) Ack(uint64, bool) error { a.out <- outcomeAck; return nil }
func (a recordingAck) Nack(_ uint64, _ bool, requeue bool) error {
	if requeue {
		a.out <- outcomeRetry
	} else {
		a.out <- outcomeNack
	}
	return nil
}
func (a recordingAck) Reject(uint64, bool) error { a.out <- outcomeReject; return nil }

type listenerFixture struct {
	client *fakeClient
	qs     *mock_service.MockQueueService
	ss     *mock_service.MockSubmissionService
	ls     *mock_service.MockLanguageService
	l      queue.Listener
}

func newListenerFixture(t *testing.T) *listenerFixture {
	ctrl := gomock.NewController(t)
	f := &listenerFixture{
		client: &fakeClient{msgs: make(chan amqp.Delivery)},
		qs:     mock_service.NewMockQueueService(ctrl),
		ss:     mock_service.NewMockSubmissionService(ctrl),
		ls:     mock_service.NewMockLanguageService(ctrl),
	}
	f.qs.EXPECT().RetryPendingSubmissions(gomock.Any()).Return(nil).AnyTimes()
	f.l = queue.NewListener(&testutils.MockDatabase{}, mock_service.NewMockTaskService(ctrl), f.qs, f.ss, f.ls, f.client, "responses")
	return f
}

// send delivers body and waits for the listener to ack or nack it.
func (f *listenerFixture) send(t *testing.T, body string) outcome {
	t.Helper()
	out := make(chan outcome, 1)
	select {
	case f.client.msgs <- amqp.Delivery{Body: []byte(body), Acknowledger: recordingAck{out: out}}:
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not pick up the message")
	}
	select {
	case o := <-out:
		return o
	case <-time.After(5 * time.Second):
		t.Fatal("message was never settled")
		return ""
	}
}

func TestListener_StartsWithoutBroker(t *testing.T) {
	f := newListenerFixture(t)
	f.qs.EXPECT().PublishHandshake().Return(stderrors.New("no queue"))
	require.NoError(t, f.l.Start())
	require.NoError(t, f.l.Shutdown())
}

func TestListener_QueuesPendingSubmissions(t *testing.T) {
	ctrl := gomock.NewController(t)
	qs := mock_service.NewMockQueueService(ctrl)
	qs.EXPECT().PublishHandshake().Return(nil)
	called := make(chan struct{})
	qs.EXPECT().RetryPendingSubmissions(gomock.Any()).DoAndReturn(func(any) error { close(called); return nil })
	l := queue.NewListener(&testutils.MockDatabase{}, nil, qs, nil, nil, &fakeClient{}, "responses")
	require.NoError(t, l.Start())
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("pending submissions were not queued")
	}
	require.NoError(t, l.Shutdown())
}

func TestListener_ProcessesMessages(t *testing.T) {
	f := newListenerFixture(t)
	f.qs.EXPECT().PublishHandshake().Return(nil)
	require.NoError(t, f.l.Start())
	defer func() { require.NoError(t, f.l.Shutdown()) }()

	tests := []struct {
		name   string
		body   string
		expect func()
		want   outcome
	}{
		{name: "invalid json", body: `{`, want: outcomeNack},
		{name: "unknown type", body: `{"message_id":"1","type":"mystery"}`, want: outcomeNack},
		{name: "task: non-numeric id", body: `{"message_id":"abc","type":"task"}`, want: outcomeNack},
		{name: "task: saved on the second attempt", body: taskMessage,
			expect: func() {
				gomock.InOrder(
					f.ss.EXPECT().CreateSubmissionResult(gomock.Any(), int64(12), gomock.Any()).Return(int64(0), stderrors.New("db")),
					f.ss.EXPECT().CreateSubmissionResult(gomock.Any(), int64(12), gomock.Any()).Return(int64(1), nil),
				)
			}, want: outcomeAck},
		{name: "task: result cannot be saved", body: taskMessage,
			expect: func() {
				f.ss.EXPECT().CreateSubmissionResult(gomock.Any(), int64(12), gomock.Any()).Return(int64(0), stderrors.New("db")).Times(3)
				f.ss.EXPECT().MarkFailed(gomock.Any(), int64(12), "The result could not be saved").Return(nil)
			}, want: outcomeNack},
		{name: "task: database down", body: taskMessage,
			expect: func() {
				f.ss.EXPECT().CreateSubmissionResult(gomock.Any(), int64(12), gomock.Any()).Return(int64(0), stderrors.New("db")).Times(3)
				f.ss.EXPECT().MarkFailed(gomock.Any(), int64(12), gomock.Any()).Return(stderrors.New("db"))
			}, want: outcomeRetry},
		{name: "task: worker error", body: `{"message_id":"12","type":"task","ok":false,"payload":{"error":"bad task"}}`,
			expect: func() {
				f.ss.EXPECT().MarkFailed(gomock.Any(), int64(12), "Worker error: bad task").Return(nil)
			}, want: outcomeAck},
		{name: "handshake: worker error keeps languages", body: `{"message_id":"h","type":"handshake","ok":false,"payload":{"error":"x"}}`, want: outcomeNack},
		{name: "task: ok", body: `{"message_id":"12","type":"task","ok":true,"payload":{}}`,
			expect: func() {
				f.ss.EXPECT().CreateSubmissionResult(gomock.Any(), int64(12), gomock.Any()).DoAndReturn(
					func(_ any, _ int64, msg schemas.QueueResponseMessage) (int64, error) {
						assert.Equal(t, "12", msg.MessageID)
						return 1, nil
					})
			}, want: outcomeAck},
		{name: "handshake: bad payload", body: `{"message_id":"h","type":"handshake","ok":true,"payload":"nope"}`, want: outcomeNack},
		{name: "handshake: init fails", body: `{"message_id":"h","type":"handshake","ok":true,"payload":{"languages":[]}}`,
			expect: func() { f.ls.EXPECT().Init(gomock.Any(), gomock.Any()).Return(stderrors.New("db")).Times(3) }, want: outcomeNack},
		{name: "handshake: ok", body: `{"message_id":"h","type":"handshake","ok":true,"payload":{"languages":[{"name":"CPP","versions":["17"],"extension":"cpp"}]}}`,
			expect: func() {
				f.ls.EXPECT().Init(gomock.Any(), gomock.Any()).DoAndReturn(func(_ any, p schemas.HandShakeResponsePayload) error {
					require.Len(t, p.Languages, 1)
					assert.Equal(t, "CPP", p.Languages[0].Name)
					return nil
				})
			}, want: outcomeAck},
		{name: "status: bad payload", body: `{"message_id":"s","type":"status","ok":true,"payload":[]}`, want: outcomeNack},
		{name: "status: update fails", body: `{"message_id":"s","type":"status","ok":true,"payload":{}}`,
			expect: func() { f.qs.EXPECT().UpdateWorkerStatus(gomock.Any()).Return(stderrors.New("x")).Times(3) }, want: outcomeNack},
		{name: "status: ok", body: `{"message_id":"s","type":"status","ok":true,"payload":{"busy_workers":1,"total_workers":2}}`,
			expect: func() {
				f.qs.EXPECT().UpdateWorkerStatus(gomock.Any()).DoAndReturn(func(p schemas.StatusResponsePayload) error {
					assert.Equal(t, 2, p.TotalWorkers)
					return nil
				})
			}, want: outcomeAck},
		{name: "panic in handler is recovered and nacked", body: `{"message_id":"13","type":"task","ok":true}`,
			expect: func() {
				f.ss.EXPECT().CreateSubmissionResult(gomock.Any(), int64(13), gomock.Any()).DoAndReturn(
					func(any, int64, schemas.QueueResponseMessage) (int64, error) { panic("boom") }).Times(3)
				f.ss.EXPECT().MarkFailed(gomock.Any(), int64(13), gomock.Any()).Return(nil)
			}, want: outcomeNack},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.expect != nil {
				tt.expect()
			}
			assert.Equal(t, tt.want, f.send(t, tt.body))
		})
	}
}

func TestListener_ReconnectSendsHandshake(t *testing.T) {
	f := newListenerFixture(t)
	f.qs.EXPECT().PublishHandshake().Return(nil).Times(3)
	require.NoError(t, f.l.Start())
	defer func() { require.NoError(t, f.l.Shutdown()) }()

	f.client.mu.Lock()
	cb := f.client.onReconnect
	f.client.mu.Unlock()
	require.NotNil(t, cb)
	cb()
	cb() // a failing handshake on reconnect is only logged
}

func TestListener_ShutdownWhileIdle(t *testing.T) {
	f := newListenerFixture(t)
	f.qs.EXPECT().PublishHandshake().Return(nil)
	require.NoError(t, f.l.Start())

	done := make(chan struct{})
	go func() {
		assert.NoError(t, f.l.Shutdown())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown hung")
	}
}
