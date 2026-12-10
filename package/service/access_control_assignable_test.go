package service_test

import (
	stderrors "errors"
	"testing"

	"github.com/mini-maxit/backend/internal/testutils"
	"github.com/mini-maxit/backend/package/domain/models"
	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/errors"
	mock_repository "github.com/mini-maxit/backend/package/repository/mocks"
	"github.com/mini-maxit/backend/package/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gorm.io/gorm"
)

func TestAccessControlService_GetAssignableUsers(t *testing.T) {
	db := &testutils.MockDatabase{}
	params := schemas.PaginationParams{Limit: 10}
	manager := &schemas.User{ID: 2, Role: types.UserRoleTeacher}

	setup := func(t *testing.T) (service.AccessControlService, *mock_repository.MockAccessControlRepository, *mock_repository.MockTaskRepository) {
		ctrl := gomock.NewController(t)
		acr := mock_repository.NewMockAccessControlRepository(ctrl)
		tr := mock_repository.NewMockTaskRepository(ctrl)
		acs := service.NewAccessControlService(acr, mock_repository.NewMockUserRepository(ctrl), tr,
			mock_repository.NewMockContestRepository(ctrl), mock_repository.NewMockGroupRepository(ctrl))
		return acs, acr, tr
	}

	t.Run("resource missing", func(t *testing.T) {
		acs, _, tr := setup(t)
		tr.EXPECT().Get(db, int64(9)).Return(nil, gorm.ErrRecordNotFound)
		_, err := acs.GetAssignableUsers(db, manager, types.ResourceTypeTask, 9, params)
		assert.ErrorIs(t, err, errors.ErrNotFound)
	})

	t.Run("resource lookup error", func(t *testing.T) {
		acs, _, tr := setup(t)
		boom := stderrors.New("boom")
		tr.EXPECT().Get(db, int64(9)).Return(nil, boom)
		_, err := acs.GetAssignableUsers(db, manager, types.ResourceTypeTask, 9, params)
		assert.ErrorIs(t, err, boom)
	})

	t.Run("edit permission is not enough", func(t *testing.T) {
		acs, acr, tr := setup(t)
		tr.EXPECT().Get(db, int64(9)).Return(&models.Task{ID: 9}, nil)
		perm := types.PermissionEdit
		acr.EXPECT().GetUserPermission(db, types.ResourceTypeTask, int64(9), manager.ID).Return(perm, nil)
		_, err := acs.GetAssignableUsers(db, manager, types.ResourceTypeTask, 9, params)
		assert.ErrorIs(t, err, errors.ErrForbidden)
	})

	t.Run("manager gets mapped page", func(t *testing.T) {
		acs, acr, tr := setup(t)
		tr.EXPECT().Get(db, int64(9)).Return(&models.Task{ID: 9}, nil)
		acr.EXPECT().GetUserPermission(db, types.ResourceTypeTask, int64(9), manager.ID).Return(types.PermissionManage, nil)
		acr.EXPECT().GetAssignableUsers(db, types.ResourceTypeTask, int64(9), params).
			Return([]models.User{{ID: 5, Name: "T", Role: types.UserRoleTeacher}}, int64(11), nil)

		res, err := acs.GetAssignableUsers(db, manager, types.ResourceTypeTask, 9, params)
		require.NoError(t, err)
		require.Len(t, res.Items, 1)
		assert.Equal(t, int64(5), res.Items[0].ID)
		assert.Equal(t, 11, res.Pagination.TotalItems)
	})
}
