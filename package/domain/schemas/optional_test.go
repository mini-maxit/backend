package schemas_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type optionalPayload struct {
	Limit schemas.OptionalInt64 `json:"limit"`
	Start schemas.OptionalTime  `json:"start"`
}

func TestOptionalFields_Unmarshal(t *testing.T) {
	t.Run("absent fields are not set", func(t *testing.T) {
		var p optionalPayload
		require.NoError(t, json.Unmarshal([]byte(`{}`), &p))
		assert.False(t, p.Limit.Set)
		assert.False(t, p.Start.Set)
	})

	t.Run("explicit null is set with nil value", func(t *testing.T) {
		var p optionalPayload
		require.NoError(t, json.Unmarshal([]byte(`{"limit":null,"start":null}`), &p))
		assert.True(t, p.Limit.Set)
		assert.Nil(t, p.Limit.Value)
		assert.True(t, p.Start.Set)
		assert.Nil(t, p.Start.Value)
	})

	t.Run("values are parsed", func(t *testing.T) {
		var p optionalPayload
		require.NoError(t, json.Unmarshal([]byte(`{"limit":42,"start":"2026-01-02T03:04:05Z"}`), &p))
		require.NotNil(t, p.Limit.Value)
		assert.Equal(t, int64(42), *p.Limit.Value)
		require.NotNil(t, p.Start.Value)
		assert.True(t, p.Start.Value.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
	})

	t.Run("wrong types are rejected", func(t *testing.T) {
		var p optionalPayload
		require.Error(t, json.Unmarshal([]byte(`{"limit":"ten"}`), &p))
		require.Error(t, json.Unmarshal([]byte(`{"start":"yesterday"}`), &p))
	})
}

func TestOptionalFields_Marshal(t *testing.T) {
	n := int64(7)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	out, err := json.Marshal(optionalPayload{
		Limit: schemas.OptionalInt64{Set: true, Value: &n},
		Start: schemas.OptionalTime{Set: true, Value: &ts},
	})
	require.NoError(t, err)
	assert.JSONEq(t, `{"limit":7,"start":"2026-01-02T03:04:05Z"}`, string(out))

	out, err = json.Marshal(optionalPayload{})
	require.NoError(t, err)
	assert.JSONEq(t, `{"limit":null,"start":null}`, string(out))
}
