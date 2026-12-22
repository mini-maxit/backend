package service_test

import (
	"encoding/json"
	stderrors "errors"
	"testing"
	"time"

	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_repository "github.com/mini-maxit/backend/package/repository/mocks"
	"github.com/mini-maxit/backend/package/service"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

type queueFixture struct {
	qs  service.QueueService
	pub *mockQueuePublisher
	sr  *mock_repository.MockSubmissionRepository
	srr *mock_repository.MockSubmissionResultRepository
	qmr *mock_repository.MockQueueMessageRepository
	cr  *mock_repository.MockContestRepository
}

func newQueueFixture(t *testing.T, connected bool) *queueFixture {
	ctrl := gomock.NewController(t)
	f := &queueFixture{
		pub: &mockQueuePublisher{connected: connected},
		sr:  mock_repository.NewMockSubmissionRepository(ctrl),
		srr: mock_repository.NewMockSubmissionResultRepository(ctrl),
		qmr: mock_repository.NewMockQueueMessageRepository(ctrl),
		cr:  mock_repository.NewMockContestRepository(ctrl),
	}
	f.qs = service.NewQueueService(mock_repository.NewMockTaskRepository(ctrl), f.cr,
		f.sr, f.srr, f.qmr, f.pub, "q", "rq")
	return f
}

func TestQueueService_PublishControlMessages(t *testing.T) {
	for name, publish := range map[string]func(service.QueueService) error{
		schemas.MessageTypeHandshake: service.QueueService.PublishHandshake,
		schemas.MessageTypeStatus:    service.QueueService.PublishWorkerStatus,
	} {
		t.Run(name, func(t *testing.T) {
			f := newQueueFixture(t, true)
			require.NoError(t, publish(f.qs))
			require.True(t, f.pub.publishCalled)
			var msg schemas.QueueMessage
			require.NoError(t, json.Unmarshal(f.pub.body, &msg))
			assert.Equal(t, name, msg.Type)
			assert.NotEmpty(t, msg.MessageID)

			f = newQueueFixture(t, false)
			require.ErrorIs(t, publish(f.qs), errors.ErrQueueNotConnected)

			f = newQueueFixture(t, true)
			f.pub.publishError = stderrors.New("channel closed")
			require.ErrorIs(t, publish(f.qs), f.pub.publishError)
		})
	}
}

func TestQueueService_UpdateWorkerStatus(t *testing.T) {
	f := newQueueFixture(t, true)
	var payload schemas.StatusResponsePayload
	require.NoError(t, json.Unmarshal([]byte(`{"busy_workers":1,"total_workers":3,"worker_status":[
		{"worker_id":2,"status":1,"processing_message_id":"42"},
		{"worker_id":0,"status":0},
		{"worker_id":1,"status":7}]}`), &payload))

	require.NoError(t, f.qs.UpdateWorkerStatus(payload))
	got := f.qs.LastWorkerStatus()
	assert.Equal(t, 1, got.BusyWorkers)
	assert.Equal(t, 3, got.TotalWorkers)
	require.Len(t, got.Statuses, 3)
	assert.Equal(t, []int{0, 1, 2}, []int{got.Statuses[0].ID, got.Statuses[1].ID, got.Statuses[2].ID}, "sorted by worker ID")
	assert.Equal(t, types.WorkerStatusIdle, got.Statuses[0].Status)
	assert.Equal(t, types.WorkerStatusInvalid, got.Statuses[1].Status)
	assert.Equal(t, types.WorkerStatusBusy, got.Statuses[2].Status)
	assert.Equal(t, "42", *got.Statuses[2].ProcessingMessageID)
	assert.WithinDuration(t, time.Now(), got.StatusTime, 5*time.Second)
}

func TestQueueService_GetSubmissionIDAndIsConnected(t *testing.T) {
	f := newQueueFixture(t, true)
	db := &testutils.MockDatabase{}
	f.qmr.EXPECT().Get(db, "m1").Return(&models.QueueMessage{SubmissionID: 12}, nil)
	id, err := f.qs.GetSubmissionID(db, "m1")
	require.NoError(t, err)
	assert.Equal(t, int64(12), id)

	boom := stderrors.New("boom")
	f.qmr.EXPECT().Get(db, "m2").Return(nil, boom)
	_, err = f.qs.GetSubmissionID(db, "m2")
	require.ErrorIs(t, err, boom)

	assert.True(t, f.qs.IsConnected())
}

func TestQueueService_RetryPendingSubmissions(t *testing.T) {
	db := &testutils.MockDatabase{}

	t.Run("repository error", func(t *testing.T) {
		f := newQueueFixture(t, true)
		boom := stderrors.New("boom")
		f.sr.EXPECT().GetPendingSubmissions(db, gomock.Any()).Return(nil, boom)
		require.ErrorIs(t, f.qs.RetryPendingSubmissions(db), boom)
	})

	t.Run("nothing pending", func(t *testing.T) {
		f := newQueueFixture(t, true)
		f.sr.EXPECT().GetPendingSubmissions(db, gomock.Any()).Return(nil, nil)
		require.NoError(t, f.qs.RetryPendingSubmissions(db))
		assert.False(t, f.pub.publishCalled)
	})

	t.Run("publishes valid ones, skips missing results and failures", func(t *testing.T) {
		f := newQueueFixture(t, true)
		f.sr.EXPECT().GetPendingSubmissions(db, gomock.Any()).Return([]models.Submission{
			{ID: 1}, // no result: skipped
			{ID: 2, Result: &models.SubmissionResult{ID: 20}}, // lookup fails: skipped
			{ID: 3, Result: &models.SubmissionResult{ID: 30}}, // published
		}, nil)
		f.sr.EXPECT().Get(db, int64(2)).Return(nil, stderrors.New("gone"))
		f.sr.EXPECT().Get(db, int64(3)).Return(&models.Submission{ID: 3, Language: models.LanguageConfig{Type: "cpp"}}, nil)
		f.srr.EXPECT().Get(db, int64(30)).Return(&models.SubmissionResult{ID: 30}, nil)
		f.sr.EXPECT().MarkProcessing(db, int64(3)).Return(nil)

		require.NoError(t, f.qs.RetryPendingSubmissions(db))
		var msg schemas.QueueMessage
		require.NoError(t, json.Unmarshal(f.pub.body, &msg))
		assert.Equal(t, "3", msg.MessageID)
		assert.Equal(t, schemas.MessageTypeTask, msg.Type)
	})
}

func TestQueueService_PublishSubmission_TaskRemovedFromContest(t *testing.T) {
	db := &testutils.MockDatabase{}
	contestID := int64(7)
	f := newQueueFixture(t, true)
	f.sr.EXPECT().Get(db, int64(1)).Return(&models.Submission{ID: 1, TaskID: 2, ContestID: &contestID}, nil)
	f.srr.EXPECT().Get(db, int64(1)).Return(&models.SubmissionResult{
		ID:          1,
		TestResults: []models.TestResult{{TestCase: models.TestCase{Order: 1, TimeLimitMs: 1000, MemoryLimitKB: 20000}}},
	}, nil)
	f.cr.EXPECT().GetContestTask(db, contestID, int64(2)).Return(nil, gorm.ErrRecordNotFound)
	f.sr.EXPECT().MarkProcessing(db, int64(1)).Return(nil)

	require.NoError(t, f.qs.PublishSubmission(db, 1, 1))
	assert.Contains(t, string(f.pub.body), `"time_limit_ms":1000`)
}

func TestWorkerService_RoleChecks(t *testing.T) {
	ctrl := gomock.NewController(t)
	ws := service.NewWorkerService(mock_service.NewMockQueueService(ctrl), mock_repository.NewMockSubmissionRepository(ctrl), &testutils.MockDatabase{})

	_, err := ws.GetStatus(&schemas.User{Role: types.UserRoleStudent})
	require.ErrorIs(t, err, errors.ErrForbidden)
	_, err = ws.GetQueueStatus(&schemas.User{Role: types.UserRoleTeacher})
	require.ErrorIs(t, err, errors.ErrForbidden)
	require.ErrorIs(t, ws.ReconnectQueue(&schemas.User{Role: types.UserRoleTeacher}), errors.ErrForbidden)
}

func TestWorkerService_GetQueueStatus(t *testing.T) {
	ctrl := gomock.NewController(t)
	qs := mock_service.NewMockQueueService(ctrl)
	sr := mock_repository.NewMockSubmissionRepository(ctrl)
	db := &testutils.MockDatabase{}
	ws := service.NewWorkerService(qs, sr, db)
	admin := &schemas.User{Role: types.UserRoleAdmin}

	qs.EXPECT().IsConnected().Return(true)
	sr.EXPECT().CountAwaitingResult(db).Return(int64(4), nil)
	st, err := ws.GetQueueStatus(admin)
	require.NoError(t, err)
	assert.True(t, st.Connected)
	assert.Equal(t, 4, st.PendingSubmissions)

	boom := stderrors.New("boom")
	qs.EXPECT().IsConnected().Return(false)
	sr.EXPECT().CountAwaitingResult(db).Return(int64(0), boom)
	_, err = ws.GetQueueStatus(admin)
	require.ErrorIs(t, err, boom)
}

func TestWorkerService_ReconnectQueue(t *testing.T) {
	ctrl := gomock.NewController(t)
	qs := mock_service.NewMockQueueService(ctrl)
	db := &testutils.MockDatabase{}
	ws := service.NewWorkerService(qs, mock_repository.NewMockSubmissionRepository(ctrl), db)
	admin := &schemas.User{Role: types.UserRoleAdmin}

	qs.EXPECT().IsConnected().Return(false)
	require.ErrorIs(t, ws.ReconnectQueue(admin), errors.ErrQueueNotConnected)

	qs.EXPECT().IsConnected().Return(true)
	qs.EXPECT().RetryPendingSubmissions(db).Return(nil)
	require.NoError(t, ws.ReconnectQueue(admin))

	boom := stderrors.New("boom")
	qs.EXPECT().IsConnected().Return(true)
	qs.EXPECT().RetryPendingSubmissions(db).Return(boom)
	require.ErrorIs(t, ws.ReconnectQueue(admin), boom)
}

func TestWorkerService_GetStatus(t *testing.T) {
	setup := func(t *testing.T) (*mock_service.MockQueueService, service.WorkerService) {
		ctrl := gomock.NewController(t)
		mq := mock_service.NewMockQueueService(ctrl)
		return mq, service.NewWorkerService(mq, mock_repository.NewMockSubmissionRepository(ctrl), &testutils.MockDatabase{})
	}

	t.Run("publish failure", func(t *testing.T) {
		mq, ws := setup(t)
		mq.EXPECT().PublishWorkerStatus().Return(errors.ErrQueueNotConnected)
		_, err := ws.GetStatus(&schemas.User{Role: types.UserRoleAdmin})
		require.ErrorIs(t, err, errors.ErrQueueNotConnected)
	})

	realQueue := func(t *testing.T, mq *mock_service.MockQueueService) service.QueueService {
		// Real queue service for its mutex/cond/status; the mock only stands in for publishing.
		rq := newQueueFixture(t, true).qs
		mq.EXPECT().StatusMux().Return(rq.StatusMux()).AnyTimes()
		mq.EXPECT().StatusCond().Return(rq.StatusCond()).AnyTimes()
		mq.EXPECT().LastWorkerStatus().DoAndReturn(rq.LastWorkerStatus).AnyTimes()
		return rq
	}

	t.Run("reply that arrives before waiting is not lost", func(t *testing.T) {
		mq, ws := setup(t)
		rq := realQueue(t, mq)
		mq.EXPECT().PublishWorkerStatus().DoAndReturn(func() error {
			return rq.UpdateWorkerStatus(schemas.StatusResponsePayload{TotalWorkers: 2})
		})
		st, err := ws.GetStatus(&schemas.User{Role: types.UserRoleTeacher})
		require.NoError(t, err)
		assert.Equal(t, 2, st.TotalWorkers)
	})

	t.Run("reply after waiting", func(t *testing.T) {
		mq, ws := setup(t)
		rq := realQueue(t, mq)
		mq.EXPECT().PublishWorkerStatus().DoAndReturn(func() error {
			go func() {
				time.Sleep(20 * time.Millisecond)
				_ = rq.UpdateWorkerStatus(schemas.StatusResponsePayload{TotalWorkers: 3})
			}()
			return nil
		})
		st, err := ws.GetStatus(&schemas.User{Role: types.UserRoleTeacher})
		require.NoError(t, err)
		assert.Equal(t, 3, st.TotalWorkers)
	})

	t.Run("old status does not count, times out", func(t *testing.T) {
		mq, ws := setup(t)
		defer service.SetWorkerStatusTimeoutForTest(50 * time.Millisecond)()
		rq := realQueue(t, mq)
		require.NoError(t, rq.UpdateWorkerStatus(schemas.StatusResponsePayload{TotalWorkers: 1}))
		mq.EXPECT().PublishWorkerStatus().Return(nil)
		_, err := ws.GetStatus(&schemas.User{Role: types.UserRoleTeacher})
		require.ErrorIs(t, err, errors.ErrTimeout)
	})
}
