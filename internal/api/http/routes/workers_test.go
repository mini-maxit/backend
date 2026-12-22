package routes_test

import (
	"net/http"
	"testing"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/routes"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_service "github.com/mini-maxit/backend/package/service/mocks"
	"go.uber.org/mock/gomock"
)

func workerSetup(t *testing.T) (http.Handler, *mock_service.MockWorkerService) {
	ctrl := gomock.NewController(t)
	ws := mock_service.NewMockWorkerService(ctrl)
	route := routes.NewWorkerRoute(ws)
	return newRouteHarness(func(r *mux.Router) { routes.RegisterWorkerRoutes(r, route) },
		schemas.User{ID: 1, Role: types.UserRoleAdmin}), ws
}

func TestWorkerRoutes(t *testing.T) {
	runRouteCases(t, workerSetup, []routeCase[*mock_service.MockWorkerService]{
		{name: "status: ok", method: http.MethodGet, path: pathStatus,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().GetStatus(any_).Return(&schemas.WorkersStatus{TotalWorkers: 2}, nil)
			}, status: http.StatusOK},
		{name: "status: timeout", method: http.MethodGet, path: pathStatus,
			expect: func(ws *mock_service.MockWorkerService) { ws.EXPECT().GetStatus(any_).Return(nil, errors.ErrTimeout) },
			status: http.StatusGatewayTimeout},
		{name: "status: wrong method", method: http.MethodPost, path: pathStatus, status: http.StatusMethodNotAllowed},
		{name: "queue status: ok", method: http.MethodGet, path: pathQueueStatus,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().GetQueueStatus(any_).Return(&schemas.QueueStatus{Connected: true}, nil)
			}, status: http.StatusOK},
		{name: "queue status: forbidden", method: http.MethodGet, path: pathQueueStatus,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().GetQueueStatus(any_).Return(nil, errors.ErrForbidden)
			},
			status: http.StatusForbidden},
		{name: "queue status: wrong method", method: http.MethodPost, path: pathQueueStatus, status: http.StatusMethodNotAllowed},
		{name: "reconnect: ok", method: http.MethodPost, path: pathQueueReconnect,
			expect: func(ws *mock_service.MockWorkerService) { ws.EXPECT().ReconnectQueue(any_).Return(nil) },
			status: http.StatusOK},
		{name: "reconnect: queue down", method: http.MethodPost, path: pathQueueReconnect,
			expect: func(ws *mock_service.MockWorkerService) {
				ws.EXPECT().ReconnectQueue(any_).Return(errors.ErrQueueNotConnected)
			},
			status: http.StatusServiceUnavailable},
		{name: "reconnect: wrong method", method: http.MethodGet, path: pathQueueReconnect, status: http.StatusMethodNotAllowed},
	})
}
