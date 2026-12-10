//nolint:testpackage // Testing internal function errorCodeToHTTPStatus
package httputils

import (
	"net/http"
	"testing"

	"github.com/mini-maxit/backend/package/errors"
	"github.com/stretchr/testify/assert"
)

const (
	keyLimit = "limit"
	keyScope = "scope"
)

func TestErrorCodeToHTTPStatus_AllCodes(t *testing.T) {
	want := map[int][]*errors.ServiceError{
		http.StatusBadRequest: {
			errors.ErrTaskNotAssignedUser, errors.ErrTaskNotAssignedGroup, errors.ErrInvalidData,
			errors.ErrInvalidInputOutput, errors.ErrDecompressArchive, errors.ErrNoInputDirectory,
			errors.ErrNoOutputDirectory, errors.ErrIOCountMismatch, errors.ErrInputContainsDir,
			errors.ErrOutputContainsDir, errors.ErrInvalidInExtention, errors.ErrInvalidOutExtention,
			errors.ErrGroupNotAssignedToContest, errors.ErrInvalidLimitParam, errors.ErrInvalidOffsetParam,
			errors.ErrInvalidArchive, errors.ErrInvalidLanguage, errors.ErrEndBeforeStart,
		},
		http.StatusUnauthorized: {
			errors.ErrNotAuthorized, errors.ErrInvalidCredentials, errors.ErrSessionNotFound,
			errors.ErrSessionExpired, errors.ErrSessionUserNotFound, errors.ErrSessionRefresh,
			errors.ErrInvalidToken, errors.ErrTokenExpired, errors.ErrTokenUserNotFound, errors.ErrInvalidTokenType,
		},
		http.StatusForbidden: {
			errors.ErrCORSNotAllowed, errors.ErrForbidden, errors.ErrNotAllowed, errors.ErrPermissionDenied,
			errors.ErrContestEnded, errors.ErrContestSubmissionClosed, errors.ErrTaskSubmissionClosed,
			errors.ErrContestNotStarted, errors.ErrTaskNotStarted, errors.ErrTaskSubmissionEnded,
			errors.ErrNotContestParticipant, errors.ErrCannotAssignOwner,
		},
		http.StatusNotFound: {
			errors.ErrTaskNotFound, errors.ErrUserNotFound, errors.ErrNotFound, errors.ErrGroupNotFound,
			errors.ErrNoPendingRegistration, errors.ErrTaskNotInContest,
		},
		http.StatusConflict: {
			errors.ErrTaskExists, errors.ErrTaskAlreadyAssigned, errors.ErrUserAlreadyExists, errors.ErrUserDeleted,
			errors.ErrAccessAlreadyExists, errors.ErrGroupAlreadyAssignedToContest,
			errors.ErrAlreadyParticipant, errors.ErrAlreadyRegistered,
		},
		http.StatusInternalServerError: {
			errors.ErrDatabaseConnection, errors.ErrFileOpen, errors.ErrTempDirCreate, errors.ErrWriteTaskID,
			errors.ErrWriteOverwrite, errors.ErrCreateFormFile, errors.ErrCopyFile, errors.ErrSendRequest,
			errors.ErrReadResponse, errors.ErrExpectedStruct, errors.ErrInternalError,
		},
		http.StatusBadGateway:         {errors.ErrResponseFromFileStorage},
		http.StatusServiceUnavailable: {errors.ErrQueueNotConnected, errors.ErrFileStorageUnavailable},
		http.StatusGatewayTimeout:     {errors.ErrTimeout},
	}

	for status, errs := range want {
		for _, e := range errs {
			assert.Equal(t, status, errorCodeToHTTPStatus(e.Code), string(e.Code))
		}
	}
	assert.Equal(t, http.StatusInternalServerError, errorCodeToHTTPStatus("ERR_SOMETHING_NEW"), "unknown codes default to 500")
}

func TestParseScopeAll(t *testing.T) {
	tests := []struct {
		name          string
		params        map[string]any
		wantAll, okay bool
	}{
		{"absent", map[string]any{}, false, true},
		{"all", map[string]any{keyScope: "all"}, true, true},
		{"other value", map[string]any{keyScope: "mine"}, false, false},
		{"non-string", map[string]any{keyScope: 1}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			all, ok := ParseScopeAll(tt.params)
			assert.Equal(t, tt.wantAll, all)
			assert.Equal(t, tt.okay, ok)
		})
	}
}

func TestResponseConstructors(t *testing.T) {
	assert.Equal(t, "done", NewMessageResponse("done").Message)
	assert.Equal(t, int64(7), NewIDResponse(7).ID)
	assert.Equal(t, "Query error: limit: bad", QueryError{Filed: keyLimit, Detail: "bad"}.Error())
}
