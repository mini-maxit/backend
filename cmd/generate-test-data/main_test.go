package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mini-maxit/backend/package/domain/schemas"
	"github.com/mini-maxit/backend/package/filestorage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixturesAreValidTasksWithSolutions(t *testing.T) {
	files, err := filestorage.NewFileStorageService("http://localhost", "http://localhost", 1)
	require.NoError(t, err)
	archives, err := filepath.Glob("fixtures/*.zip")
	require.NoError(t, err)
	require.NotEmpty(t, archives)
	for _, archive := range archives {
		require.NoError(t, files.ValidateArchiveStructure(archive), archive)
		_, err := os.Stat(strings.TrimSuffix(archive, ".zip") + ".cpp")
		require.NoError(t, err)
	}
}

func TestWindowWrapsWithoutRepeating(t *testing.T) {
	users := []*schemas.User{{ID: 1}, {ID: 2}, {ID: 3}}
	assert.Equal(t, []int64{3, 1}, ids(window(users, 2, 2)))
	assert.Equal(t, []int64{2, 3, 1}, ids(window(users, 4, 10)))
	assert.Empty(t, window(nil, 0, 5))
}
