package routes_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/mini-maxit/backend/internal/api/http/httputils"
	"github.com/mini-maxit/backend/internal/api/http/middleware"
	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/stretchr/testify/assert"
)

const (
	pathContests1Groups              = "/contests/1/groups"
	pathContests1Participants        = "/contests/1/participants"
	pathContests1TaskStats           = "/contests/1/task-stats"
	pathContests1Tasks9              = "/contests/1/tasks/9"
	pathContests1TasksOrder          = "/contests/1/tasks/order"
	pathContests1Tasks               = "/contests/1/tasks"
	pathContests1TasksUserStatistics = "/contests/1/tasks/user-statistics"
	pathContestsMyActive             = "/contests/my/active"
	pathContestsMyPast               = "/contests/my/past"
	pathQueueReconnect               = "/queue/reconnect"
	pathQueueStatus                  = "/queue/status"
	pathStatus                       = "/status"
	pathSubmissionsMy                = "/submissions/my"
	pathSubmissionsUsers7            = "/submissions/users/7"
	pathTasks9                       = "/tasks/9"
	pathTasksMy                      = "/tasks/my"
	pathUsers7PasswordReset          = "/users/7/password/reset"
	pathUsers7                       = "/users/7"
	bodyUserIDs7                     = `{"userIds":[7]}`
	fieldLanguageID                  = "languageID"
	fieldTaskID                      = "taskID"
)

// newRouteHarness mounts routes via their real Register* function and injects the
// db session, current user and parsed query params the production middleware would.
func newRouteHarness(register func(*mux.Router), user schemas.User) http.Handler {
	r := mux.NewRouter()
	register(r)
	withUser := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), httputils.UserKey, user)))
	})
	return middleware.QueryParamsMiddleware(httputils.MockDatabaseMiddleware(withUser, &testutils.MockDatabase{}))
}

func serve(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// routeCase is one request against a fresh harness; expect sets up mocks M before the call.
type routeCase[M any] struct {
	name   string
	method string
	path   string
	body   string
	expect func(m M)
	status int
	check  func(t *testing.T, w *httptest.ResponseRecorder)
}

func runRouteCases[M any](t *testing.T, setup func(t *testing.T) (http.Handler, M), cases []routeCase[M]) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, m := setup(t)
			if tc.expect != nil {
				tc.expect(m)
			}
			w := serve(h, tc.method, tc.path, tc.body)
			assert.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.check != nil {
				tc.check(t, w)
			}
		})
	}
}
