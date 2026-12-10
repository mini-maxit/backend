package routes_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type cmMocks struct {
	cs *mock_service.MockContestService
	ss *mock_service.MockSubmissionService
}

func cmSetup(t *testing.T) (http.Handler, cmMocks) {
	ctrl := gomock.NewController(t)
	m := cmMocks{cs: mock_service.NewMockContestService(ctrl), ss: mock_service.NewMockSubmissionService(ctrl)}
	route := routes.NewContestsManagementRoute(m.cs, m.ss)
	h := newRouteHarness(func(r *mux.Router) { routes.RegisterContestsManagementRoute(r, route) },
		schemas.User{ID: 2, Role: types.UserRoleTeacher})
	return h, m
}

var any_ = gomock.Any()

func TestContestsManagementRoutes(t *testing.T) {
	sid := func(v int64) *int64 { return &v }

	runRouteCases(t, cmSetup, []routeCase[cmMocks]{
		// assignable tasks
		{name: "assignable tasks: bad id", method: http.MethodGet, path: "/contests/x/tasks/assignable-tasks", status: http.StatusBadRequest},
		{name: "assignable tasks: wrong method", method: http.MethodPost, path: "/contests/1/tasks/assignable-tasks", status: http.StatusMethodNotAllowed},
		{name: "assignable tasks: ok with search", method: http.MethodGet, path: "/contests/1/tasks/assignable-tasks?search=sum&limit=5",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetAssignableTasks(any_, any_, int64(1), any_, "sum").DoAndReturn(
					func(_, _ any, _ int64, p schemas.PaginationParams, _ string) (schemas.PaginatedResult[[]schemas.Task], error) {
						assert.Equal(t, 5, p.Limit)
						return schemas.PaginatedResult[[]schemas.Task]{Items: []schemas.Task{{ID: 9}}}, nil
					})
			}, status: http.StatusOK},
		{name: "assignable tasks: forbidden", method: http.MethodGet, path: "/contests/1/tasks/assignable-tasks",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetAssignableTasks(any_, any_, int64(1), any_, "").Return(schemas.PaginatedResult[[]schemas.Task]{}, errors.ErrForbidden)
			}, status: http.StatusForbidden},

		// add task
		{name: "add task: invalid json", method: http.MethodPost, path: pathContests1Tasks, body: `{`, status: http.StatusBadRequest},
		{name: "add task: missing taskId fails validation", method: http.MethodPost, path: pathContests1Tasks, body: `{}`, status: http.StatusBadRequest},
		{name: "add task: bad contest id", method: http.MethodPost, path: "/contests/abc/tasks", body: `{"taskId":9}`, status: http.StatusBadRequest},
		{name: "add task: ok", method: http.MethodPost, path: pathContests1Tasks, body: `{"taskId":9,"timeLimitMs":500}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().AddTaskToContest(any_, any_, int64(1), any_).DoAndReturn(
					func(_, _ any, _ int64, req *schemas.AddTaskToContest) error {
						assert.Equal(t, int64(9), req.TaskID)
						assert.Equal(t, int64(500), *req.TimeLimitMs.Value)
						return nil
					})
			}, status: http.StatusOK},
		{name: "add task: end before start", method: http.MethodPost, path: pathContests1Tasks, body: `{"taskId":9}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().AddTaskToContest(any_, any_, int64(1), any_).Return(errors.ErrEndBeforeStart)
			},
			status: http.StatusBadRequest},

		// list contest tasks
		{name: "contest tasks: ok", method: http.MethodGet, path: "/contests/1/tasks?search=a",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetTasksForContest(any_, any_, int64(1), any_, "a").Return(schemas.PaginatedResult[[]schemas.ContestTask]{}, nil)
			}, status: http.StatusOK},
		{name: "contest tasks: not found", method: http.MethodGet, path: pathContests1Tasks,
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetTasksForContest(any_, any_, int64(1), any_, "").Return(schemas.PaginatedResult[[]schemas.ContestTask]{}, errors.ErrNotFound)
			}, status: http.StatusNotFound},
		{name: "contest tasks: wrong method", method: http.MethodPatch, path: pathContests1Tasks, status: http.StatusMethodNotAllowed},

		// reorder
		{name: "reorder: wrong method", method: http.MethodPost, path: pathContests1TasksOrder, status: http.StatusMethodNotAllowed},
		{name: "reorder: bad id", method: http.MethodPut, path: "/contests/x/tasks/order", body: `{"taskIds":[1]}`, status: http.StatusBadRequest},
		{name: "reorder: ok", method: http.MethodPut, path: pathContests1TasksOrder, body: `{"taskIds":[3,1,2]}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().ReorderTasksInContest(any_, any_, int64(1), []int64{3, 1, 2}).Return(nil)
			},
			status: http.StatusOK},
		{name: "reorder: duplicate ids rejected by service", method: http.MethodPut, path: pathContests1TasksOrder, body: `{"taskIds":[1,1]}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().ReorderTasksInContest(any_, any_, int64(1), any_).Return(errors.ErrInvalidData)
			},
			status: http.StatusBadRequest},

		// update task in contest
		{name: "update task: wrong method", method: http.MethodPost, path: pathContests1Tasks9, status: http.StatusMethodNotAllowed},
		{name: "update task: bad task id", method: http.MethodPut, path: "/contests/1/tasks/x", body: `{}`, status: http.StatusBadRequest},
		{name: "update task: bad contest id", method: http.MethodPut, path: "/contests/x/tasks/9", body: `{}`, status: http.StatusBadRequest},
		{name: "update task: ok", method: http.MethodPut, path: pathContests1Tasks9, body: `{"memoryLimitKb":null}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().UpdateTaskInContest(any_, any_, int64(1), int64(9), any_).DoAndReturn(
					func(_, _ any, _, _ int64, req *schemas.UpdateTaskInContest) error {
						assert.True(t, req.MemoryLimitKB.Set, "explicit null reaches the service")
						assert.Nil(t, req.MemoryLimitKB.Value)
						return nil
					})
			}, status: http.StatusOK},
		{name: "update task: not found", method: http.MethodPut, path: pathContests1Tasks9, body: `{}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().UpdateTaskInContest(any_, any_, int64(1), int64(9), any_).Return(errors.ErrNotFound)
			}, status: http.StatusNotFound},

		// created / managed contests
		{name: "created: ok", method: http.MethodGet, path: "/contests/created",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetContestsCreatedByUser(any_, int64(2), any_).Return(schemas.PaginatedResult[[]schemas.CreatedContest]{}, nil)
			}, status: http.StatusOK},
		{name: "created: wrong method", method: http.MethodPost, path: "/contests/created", status: http.StatusMethodNotAllowed},
		{name: "managed: bad scope", method: http.MethodGet, path: "/contests/managed?scope=mine", status: http.StatusBadRequest},
		{name: "managed: scope all", method: http.MethodGet, path: "/contests/managed?scope=all",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetManagedContests(any_, any_, true, any_).Return(schemas.PaginatedResult[[]schemas.ManagedContest]{}, nil)
			}, status: http.StatusOK},
		{name: "managed: non-admin all is forbidden", method: http.MethodGet, path: "/contests/managed?scope=all",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetManagedContests(any_, any_, true, any_).Return(schemas.PaginatedResult[[]schemas.ManagedContest]{}, errors.ErrForbidden)
			}, status: http.StatusForbidden},
		{name: "managed: default", method: http.MethodGet, path: "/contests/managed",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetManagedContests(any_, any_, false, any_).Return(schemas.PaginatedResult[[]schemas.ManagedContest]{}, nil)
			}, status: http.StatusOK},

		// stats
		{name: "task stats: ok", method: http.MethodGet, path: pathContests1TaskStats,
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetTaskStatsForContest(any_, any_, int64(1)).Return([]schemas.ContestTaskStats{}, nil)
			},
			status: http.StatusOK},
		{name: "task stats: bad id", method: http.MethodGet, path: "/contests/x/task-stats", status: http.StatusBadRequest},
		{name: "task stats: wrong method", method: http.MethodPost, path: pathContests1TaskStats, status: http.StatusMethodNotAllowed},
		{name: "task stats: forbidden", method: http.MethodGet, path: pathContests1TaskStats,
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetTaskStatsForContest(any_, any_, int64(1)).Return(nil, errors.ErrForbidden)
			},
			status: http.StatusForbidden},
		{name: "task user stats: ok", method: http.MethodGet, path: "/contests/1/tasks/9/user-stats",
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetUserStatsForContestTask(any_, any_, int64(1), int64(9)).Return([]schemas.TaskUserStats{}, nil)
			}, status: http.StatusOK},
		{name: "task user stats: bad task id", method: http.MethodGet, path: "/contests/1/tasks/x/user-stats", status: http.StatusBadRequest},
		{name: "task user stats: not in contest", method: http.MethodGet, path: "/contests/1/tasks/9/user-stats",
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetUserStatsForContestTask(any_, any_, int64(1), int64(9)).Return(nil, errors.ErrNotFound)
			}, status: http.StatusNotFound},
		{name: "task user submissions: ok", method: http.MethodGet, path: "/contests/1/tasks/9/users/5/submissions",
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetAll(any_, any_, sid(5), sid(9), sid(1), any_).Return(&schemas.PaginatedResult[[]schemas.Submission]{}, nil)
			}, status: http.StatusOK},
		{name: "task user submissions: bad user id", method: http.MethodGet, path: "/contests/1/tasks/9/users/x/submissions", status: http.StatusBadRequest},
		{name: "task user submissions: wrong method", method: http.MethodPost, path: "/contests/1/tasks/9/users/5/submissions", status: http.StatusMethodNotAllowed},
		{name: "user stats: all users", method: http.MethodGet, path: "/contests/1/user-stats",
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetUserStatsForContest(any_, any_, int64(1), (*int64)(nil)).Return([]schemas.UserContestStats{}, nil)
			}, status: http.StatusOK},
		{name: "user stats: single user", method: http.MethodGet, path: "/contests/1/user-stats?userId=5",
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetUserStatsForContest(any_, any_, int64(1), sid(5)).Return([]schemas.UserContestStats{}, nil)
			}, status: http.StatusOK},
		{name: "user stats: bad userId", method: http.MethodGet, path: "/contests/1/user-stats?userId=abc", status: http.StatusBadRequest},

		// groups
		{name: "add groups: ok", method: http.MethodPost, path: pathContests1Groups, body: `{"groupIds":[4,5]}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().AddGroupToContest(any_, any_, int64(1), int64(4)).Return(nil)
				m.cs.EXPECT().AddGroupToContest(any_, any_, int64(1), int64(5)).Return(nil)
			}, status: http.StatusOK},
		{name: "add groups: stops at first failure", method: http.MethodPost, path: pathContests1Groups, body: `{"groupIds":[4,5]}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().AddGroupToContest(any_, any_, int64(1), int64(4)).Return(errors.ErrGroupAlreadyAssignedToContest)
			}, status: http.StatusConflict},
		{name: "add groups: empty list", method: http.MethodPost, path: pathContests1Groups, body: `{"groupIds":[]}`, status: http.StatusBadRequest},
		{name: "add groups: bad body", method: http.MethodPost, path: pathContests1Groups, body: `[`, status: http.StatusBadRequest},
		{name: "remove groups: ok", method: http.MethodDelete, path: pathContests1Groups, body: `{"groupIds":[4]}`,
			expect: func(m cmMocks) { m.cs.EXPECT().RemoveGroupFromContest(any_, any_, int64(1), int64(4)).Return(nil) },
			status: http.StatusOK},
		{name: "remove groups: not assigned", method: http.MethodDelete, path: pathContests1Groups, body: `{"groupIds":[4]}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().RemoveGroupFromContest(any_, any_, int64(1), int64(4)).Return(errors.ErrGroupNotAssignedToContest)
			}, status: http.StatusBadRequest},
		{name: "remove groups: empty list", method: http.MethodDelete, path: pathContests1Groups, body: `{"groupIds":[]}`, status: http.StatusBadRequest},
		{name: "assignable groups: ok", method: http.MethodGet, path: "/contests/1/groups/assignable",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetAssignableGroups(any_, any_, int64(1)).Return([]schemas.Group{}, nil)
			},
			status: http.StatusOK},
		{name: "assignable groups: wrong method", method: http.MethodPost, path: "/contests/1/groups/assignable", status: http.StatusMethodNotAllowed},
		{name: "assignable groups: bad id", method: http.MethodGet, path: "/contests/x/groups/assignable", status: http.StatusBadRequest},

		// participants
		{name: "assignable participants: ok", method: http.MethodGet, path: "/contests/1/participants/assignable",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetAssignableParticipants(any_, any_, int64(1), any_).Return(schemas.PaginatedResult[[]schemas.User]{}, nil)
			}, status: http.StatusOK},
		{name: "assignable participants: forbidden", method: http.MethodGet, path: "/contests/1/participants/assignable",
			expect: func(m cmMocks) {
				m.cs.EXPECT().GetAssignableParticipants(any_, any_, int64(1), any_).Return(schemas.PaginatedResult[[]schemas.User]{}, errors.ErrForbidden)
			}, status: http.StatusForbidden},
		{name: "add participants: ok", method: http.MethodPost, path: pathContests1Participants, body: `{"userIds":[7,8]}`,
			expect: func(m cmMocks) {
				m.cs.EXPECT().AddParticipantsToContest(any_, any_, int64(1), []int64{7, 8}).Return(nil)
			},
			status: http.StatusOK},
		{name: "add participants: already participant", method: http.MethodPost, path: pathContests1Participants, body: bodyUserIDs7,
			expect: func(m cmMocks) {
				m.cs.EXPECT().AddParticipantsToContest(any_, any_, int64(1), []int64{7}).Return(errors.ErrAlreadyParticipant)
			}, status: http.StatusConflict},
		{name: "add participants: empty", method: http.MethodPost, path: pathContests1Participants, body: `{"userIds":[]}`, status: http.StatusBadRequest},
		{name: "remove participants: ok", method: http.MethodDelete, path: pathContests1Participants, body: bodyUserIDs7,
			expect: func(m cmMocks) {
				m.cs.EXPECT().RemoveParticipantsFromContest(any_, any_, int64(1), []int64{7}).Return(nil)
			},
			status: http.StatusOK},
		{name: "remove participants: not participant", method: http.MethodDelete, path: pathContests1Participants, body: bodyUserIDs7,
			expect: func(m cmMocks) {
				m.cs.EXPECT().RemoveParticipantsFromContest(any_, any_, int64(1), []int64{7}).Return(errors.ErrNotContestParticipant)
			}, status: http.StatusForbidden},
		{name: "remove participants: bad body", method: http.MethodDelete, path: pathContests1Participants, body: `nope`, status: http.StatusBadRequest},
		{name: "participants: wrong method", method: http.MethodPut, path: pathContests1Participants, status: http.StatusMethodNotAllowed},

		// submissions with task filter
		{name: "submissions: task filter", method: http.MethodGet, path: "/contests/1/submissions?taskId=9&userSearch=ann",
			expect: func(m cmMocks) {
				m.ss.EXPECT().GetAllForContest(any_, int64(1), sid(9), any_, any_, "ann", "").Return(&schemas.PaginatedResult[[]schemas.Submission]{}, nil)
			}, status: http.StatusOK},
	})
}

func TestContestsManagementRoutes_ResponseBody(t *testing.T) {
	h, m := cmSetup(t)
	m.cs.EXPECT().GetAssignableGroups(any_, any_, int64(1)).Return([]schemas.Group{{ID: 4, Name: "4B"}}, nil)

	w := serve(h, http.MethodGet, "/contests/1/groups/assignable", "")
	require.Equal(t, http.StatusOK, w.Code)
	var body httputils.APIResponse[[]schemas.Group]
	require.NoError(t, json.NewDecoder(w.Body).Decode(&body))
	require.Len(t, body.Data, 1)
	assert.Equal(t, "4B", body.Data[0].Name)
}
