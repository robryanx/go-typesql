package orm_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/orm"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errQueryCaptured = errors.New("query captured")

type queryRecorder struct {
	typesql.DBTX
	statement string
	args      []any
}

func TestExpectTypedQueryWithORM(t *testing.T) {
	users, err := orm.NewTable[user](typesql.PostgreSQL, "users")
	require.NoError(t, err)
	byIDs, err := users.WhereIn(func(u *user) *int64 { return &u.ID })
	require.NoError(t, err)

	database := typesqltest.New(t)
	ids := []int64{42, 73}
	database.ExpectTypedQuery(byIDs, ids).ReturnsRows([]string{"id"}, []any{42}, []any{73})
	database.ExpectTypedQuery(byIDs, nil).ReturnsRows([]string{"id"})
	queries := typesql.New(database.DB())

	rows, err := queries.Many(t.Context(), byIDs, ids)
	require.NoError(t, err)
	assert.Equal(t, []user{{ID: 42}, {ID: 73}}, rows)
	rows, err = queries.Many(t.Context(), byIDs, nil)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func (db *queryRecorder) QueryContext(_ context.Context, statement string, args ...any) (*sql.Rows, error) {
	db.statement, db.args = statement, args
	return nil, errQueryCaptured
}

type user struct {
	ID       int64 `db:"id"`
	Untagged int64
}

func TestWhereIn(t *testing.T) {
	for _, dialect := range []struct {
		name      typesql.Dialect
		selectSQL string
		column    string
		multiple  string
		single    string
	}{
		{typesql.SQLite, `SELECT "id" FROM "users"`, `"id"`, "?, ?, ?", "?"},
		{typesql.MySQL, "SELECT `id` FROM `users`", "`id`", "?, ?, ?", "?"},
		{typesql.PostgreSQL, `SELECT "id" FROM "users"`, `"id"`, "$1, $2, $3", "$1"},
	} {
		t.Run(string(dialect.name), func(t *testing.T) {
			users, err := orm.NewTable[user](dialect.name, "users")
			require.NoError(t, err)
			byIDs := orm.Must(users.WhereIn(func(u *user) *int64 { return &u.ID }))
			db := new(queryRecorder)
			queries := typesql.New(db)
			prefix := dialect.selectSQL + " WHERE " + dialect.column + " IN ("
			for _, tc := range []struct {
				values []int64
				sql    string
				args   []any
			}{
				{[]int64{73, 42, 73}, prefix + dialect.multiple + ")", []any{int64(73), int64(42), int64(73)}},
				{nil, dialect.selectSQL + " WHERE 1 = 0", nil},
				{[]int64{17}, prefix + dialect.single + ")", []any{int64(17)}},
				{[]int64{}, dialect.selectSQL + " WHERE 1 = 0", nil},
			} {
				_, err := queries.Many(t.Context(), byIDs, tc.values)
				require.ErrorIs(t, err, errQueryCaptured, "values %#v", tc.values)
				assert.Equal(t, tc.sql, db.statement, "values %#v", tc.values)
				assert.Equal(t, tc.args, db.args, "values %#v", tc.values)
			}
		})
	}
}

func TestWhereInRejectsInvalidField(t *testing.T) {
	users, err := orm.NewTable[user](typesql.SQLite, "users")
	require.NoError(t, err)
	_, err = users.WhereIn(func(u *user) *int64 { return &u.Untagged })
	assert.Error(t, err, "WhereIn accepted an untagged field")
}

func TestMustPanicsWithOriginalError(t *testing.T) {
	want := errors.New("invalid definition")
	assert.PanicsWithValue(t, want, func() { orm.Must(0, want) })
}
