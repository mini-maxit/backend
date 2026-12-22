package service_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesForTeachersHideAdminFields(t *testing.T) {
	user := models.User{ID: 1, Email: "a@b.c", Role: types.UserRoleStudent, CreatedAt: time.Now()}

	body, err := json.Marshal(service.UserToSchemaWithoutAdminFields(&user))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":1,"name":"","surname":"","email":"a@b.c"}`, string(body))

	group := service.GroupToSchemaDetailed(&models.Group{Users: []models.User{user}})
	assert.Equal(t, user.Email, group.Users[0].Email)
	assert.Empty(t, group.Users[0].Role)
	assert.Zero(t, group.Users[0].CreatedAt)
}

// Students can read every type listed here, so none may carry account data or a raw creator ID.
func TestStudentResponsesHaveNoPrivateFields(t *testing.T) {
	for _, response := range []any{
		schemas.ContestDetailed{},
		schemas.PublicContest{},
		schemas.ContestWithStats{},
		schemas.PastContestWithStats{},
		schemas.ContestTask{},
		schemas.ContestResults{},
		schemas.TaskWithContestStats{},
		schemas.TaskDetailed{},
		schemas.MyTasksResponse{},
		schemas.SubmissionDetailed{},
		schemas.SubmissionGroup{},
		schemas.LanguageConfig{},
	} {
		responseType := reflect.TypeOf(response)
		t.Run(responseType.Name(), func(t *testing.T) {
			fields := map[string]bool{}
			collectJSONFields(responseType, fields)
			assert.NotEmpty(t, fields)
			for _, private := range strings.Fields("createdBy email role submissionResultId testCaseId") {
				assert.NotContains(t, fields, private)
			}
		})
	}
}

func collectJSONFields(typ reflect.Type, fields map[string]bool) {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || typ == reflect.TypeFor[time.Time]() {
		return
	}
	for field := range typ.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name != "" {
			fields[name] = true
		}
		collectJSONFields(field.Type, fields)
	}
}
