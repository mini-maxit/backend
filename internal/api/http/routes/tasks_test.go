package routes_test

import (
	"net/http"
	"testing"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"go.uber.org/mock/gomock"
)

func taskSetup(t *testing.T) (http.Handler, *mock_service.MockTaskService) {
	ctrl := gomock.NewController(t)
	ts := mock_service.NewMockTaskService(ctrl)
	route := routes.NewTaskRoute(ts)
	return newRouteHarness(func(r *mux.Router) { routes.RegisterTaskRoutes(r, route) }, studentUser), ts
}

func TestTaskRoutes(t *testing.T) {
	runRouteCases(t, taskSetup, []routeCase[*mock_service.MockTaskService]{
		{name: "my tasks: ok", method: http.MethodGet, path: pathTasksMy,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().GetMyLiveTasks(any_, any_, any_).Return(&schemas.MyTasksResponse{}, nil)
			}, status: http.StatusOK},
		{name: "my tasks: error", method: http.MethodGet, path: pathTasksMy,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().GetMyLiveTasks(any_, any_, any_).Return(nil, errors.ErrForbidden)
			}, status: http.StatusForbidden},
		{name: "my tasks: wrong method", method: http.MethodPost, path: pathTasksMy, status: http.StatusMethodNotAllowed},
		{name: "task: ok", method: http.MethodGet, path: pathTasks9,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().Get(any_, any_, int64(9)).Return(&schemas.TaskDetailed{ID: 9}, nil)
			}, status: http.StatusOK},
		{name: "task: not found", method: http.MethodGet, path: pathTasks9,
			expect: func(ts *mock_service.MockTaskService) {
				ts.EXPECT().Get(any_, any_, int64(9)).Return(nil, errors.ErrTaskNotFound)
			}, status: http.StatusNotFound},
		{name: "task: bad id", method: http.MethodGet, path: "/tasks/x", status: http.StatusBadRequest},
		{name: "task: wrong method", method: http.MethodPost, path: pathTasks9, status: http.StatusMethodNotAllowed},
	})
}
