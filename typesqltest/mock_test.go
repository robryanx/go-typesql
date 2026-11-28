package typesqltest_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestMockWithTypesql(t *testing.T) {
	mock := typesqltest.New(t)
	queries := typesql.New(mock.DB())

	const insert = "INSERT INTO users (email) VALUES (?)"
	mock.ExpectExec(insert, "a@example.org").ReturnsResult(7, 1)
	result, err := queries.Exec(t.Context(), typesql.NewCommand(insert, func(email string) []any { return []any{email} }), "a@example.org")
	require.NoError(t, err)
	id, err := result.LastInsertId()
	require.NoError(t, err)
	assert.Equal(t, int64(7), id)
	count, err := result.RowsAffected()
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)

	const selectEmail = "SELECT email FROM users WHERE id = :id"
	byID := typesql.NewQuery(selectEmail,
		func(id int64) []any { return []any{sql.Named("id", id)} },
		func(email *string) []any { return []any{email} },
	)
	mock.ExpectQuery(selectEmail, sql.Named("id", 7)).ReturnsRows([]string{"email"}, []any{"a@example.org"})
	email, err := queries.One(t.Context(), byID, int64(7))
	require.NoError(t, err)
	assert.Equal(t, "a@example.org", email)

	want := errors.New("connection lost")
	mock.ExpectTypedQuery(byID, 9).ReturnsError(want)
	_, err = queries.One(t.Context(), byID, int64(9))
	assert.ErrorIs(t, err, want)
}

func TestMockWithTestify(t *testing.T) {
	database := typesqltest.New(t)
	const insert = "INSERT INTO users (email) VALUES (?)"
	const selectEmail = "SELECT email FROM users WHERE id = ?"
	database.OnExec(insert, mock.Anything).ReturnsResult(0, 1).Twice()
	database.OnQuery(selectEmail, mock.MatchedBy(func(id int64) bool { return id > 0 })).
		ReturnsRows([]string{"email"}, []any{"a@example.org"}).Twice()
	for _, id := range []int64{1, 2} {
		_, err := database.DB().ExecContext(t.Context(), insert, "a@example.org")
		require.NoError(t, err)
		var email string
		err = database.DB().QueryRowContext(t.Context(), selectEmail, id).Scan(&email)
		require.NoError(t, err, "id %d", id)
		assert.Equal(t, "a@example.org", email, "id %d", id)
	}
}
