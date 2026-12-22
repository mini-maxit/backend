package service_test

import (
	"encoding/json"
	"testing"

	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesForTeachersHideUserRole(t *testing.T) {
	user := models.User{ID: 1, Email: "a@b.c", Role: types.UserRoleStudent}

	group, err := json.Marshal(service.GroupToSchemaDetailed(&models.Group{Users: []models.User{user}}))
	require.NoError(t, err)
	assert.Contains(t, string(group), `"email":"a@b.c"`)
	assert.NotContains(t, string(group), `"role"`)
}
