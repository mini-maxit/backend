package types_test

import (
	"testing"

	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPermissionValueAndScan(t *testing.T) {
	v, err := types.PermissionManage.Value()
	require.NoError(t, err)
	assert.Equal(t, "manage", v)

	_, err = types.Permission("").Value()
	require.Error(t, err)

	var p types.Permission
	require.NoError(t, p.Scan("owner"))
	assert.Equal(t, types.PermissionOwner, p)

	require.Error(t, p.Scan("superuser"))
	require.Error(t, p.Scan(42))
	assert.Equal(t, types.PermissionOwner, p, "failed scan leaves the value unchanged")
}

func TestPermissionHasPermission(t *testing.T) {
	tests := []struct {
		have, need types.Permission
		want       bool
	}{
		{types.PermissionOwner, types.PermissionManage, true},
		{types.PermissionOwner, types.PermissionOwner, true},
		{types.PermissionManage, types.PermissionEdit, true},
		{types.PermissionManage, types.PermissionOwner, false},
		{types.PermissionEdit, types.PermissionEdit, true},
		{types.PermissionEdit, types.PermissionManage, false},
		{types.Permission(""), types.PermissionEdit, false},
		{types.Permission("bogus"), types.PermissionEdit, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.have)+">="+string(tt.need), func(t *testing.T) {
			assert.Equal(t, tt.want, tt.have.HasPermission(tt.need))
		})
	}
}

func TestUserRoleValueAndScan(t *testing.T) {
	v, err := types.UserRoleTeacher.Value()
	require.NoError(t, err)
	assert.Equal(t, "teacher", v)

	_, err = types.UserRole("").Value()
	require.Error(t, err)

	var r types.UserRole
	for _, role := range []string{"student", "teacher", "admin"} {
		require.NoError(t, r.Scan(role))
		assert.Equal(t, types.UserRole(role), r)
	}
	require.Error(t, r.Scan("root"))
	require.Error(t, r.Scan([]byte("admin")))
}

func TestIntToWorkerStatusType(t *testing.T) {
	assert.Equal(t, types.WorkerStatusIdle, types.IntToWorkerStatusType(0))
	assert.Equal(t, types.WorkerStatusBusy, types.IntToWorkerStatusType(1))
	assert.Equal(t, types.WorkerStatusInvalid, types.IntToWorkerStatusType(2))
	assert.Equal(t, types.WorkerStatusInvalid, types.IntToWorkerStatusType(-1))
}

func TestSubmissionResultCodeIsValid(t *testing.T) {
	assert.False(t, types.SubmissionResultCodeUnknown.IsValid())
	for c := types.SubmissionResultCodeSuccess; c <= types.SubmissionResultCodeInternlError; c++ {
		assert.True(t, c.IsValid(), c.String())
	}
	assert.False(t, types.SubmissionResultCodeInvalid.IsValid())
}

func TestTestResultStatusCodeIsValid(t *testing.T) {
	assert.False(t, types.TestResultStatusCode(0).IsValid())
	for c := types.TestResultStatusCodeOK; c <= types.TestResultStatusCodeRuntimeError; c++ {
		assert.True(t, c.IsValid(), c.String())
	}
	assert.False(t, types.TestResultStatusCodeNotExecuted.IsValid())
	assert.False(t, types.TestResultStatusCodeInvalid.IsValid())
}
