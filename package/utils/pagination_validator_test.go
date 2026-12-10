package utils_test

import (
	"testing"

	"github.com/mini-maxit/backend/package/domain/types"
	"github.com/mini-maxit/backend/package/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func dryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=localhost dbname=unused"}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true})
	require.NoError(t, err)
	return db
}

type paginatedRow struct {
	ID int
}

func TestApplyPaginationAndSort(t *testing.T) {
	tests := []struct {
		name   string
		params types.PaginationParams
		want   string
	}{
		{"no sort", types.PaginationParams{Limit: 10, Offset: 20}, `SELECT * FROM "paginated_rows" LIMIT $1 OFFSET $2`},
		{"single sort", types.PaginationParams{Limit: 5, Sort: "id:desc"}, `SELECT * FROM "paginated_rows" ORDER BY id desc LIMIT $1`},
		{"multi sort", types.PaginationParams{Limit: 5, Offset: 1, Sort: "name:asc,id:desc"}, `SELECT * FROM "paginated_rows" ORDER BY name asc,id desc LIMIT $1 OFFSET $2`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, err := utils.ApplyPaginationAndSort(dryRunDB(t).Model(&paginatedRow{}), tt.params)
			require.NoError(t, err)
			stmt := tx.Find(&[]paginatedRow{}).Statement
			assert.Equal(t, tt.want, stmt.SQL.String())
		})
	}
}

func TestNewValidator(t *testing.T) {
	v, err := utils.NewValidator()
	require.NoError(t, err)

	type req struct {
		Email    string `json:"email" validate:"required,email"`
		Password string `json:"password" validate:"password"`
		Ignored  string `json:"-" validate:"required"`
	}

	require.NoError(t, v.Struct(req{Email: "a@b.co", Password: "Secret1!", Ignored: "x"}))

	err = v.Struct(req{Email: "nope", Password: "weak", Ignored: "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "'email'", "errors use JSON field names")
	assert.Contains(t, err.Error(), "'password'")
}
