package orm_test

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/orm"
)

var errQueryCaptured = errors.New("query captured")

type queryRecorder struct {
	typesql.DBTX
	statement string
	args      []any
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
			if err != nil {
				t.Fatal(err)
			}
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
				if _, err := queries.Many(t.Context(), byIDs, tc.values); !errors.Is(err, errQueryCaptured) {
					t.Fatalf("Many with %v returned %v", tc.values, err)
				}
				if db.statement != tc.sql || !reflect.DeepEqual(db.args, tc.args) {
					t.Errorf("Many with %v sent (%q, %v), want (%q, %v)", tc.values, db.statement, db.args, tc.sql, tc.args)
				}
			}
		})
	}
}

func TestWhereInRejectsInvalidField(t *testing.T) {
	users, err := orm.NewTable[user](typesql.SQLite, "users")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.WhereIn(func(u *user) *int64 { return &u.Untagged }); err == nil {
		t.Error("WhereIn accepted an untagged field")
	}
}

func TestMustPanicsWithOriginalError(t *testing.T) {
	want := errors.New("invalid definition")
	defer func() {
		if got := recover(); got != want {
			t.Errorf("Must panicked with %v, want %v", got, want)
		}
	}()
	orm.Must(0, want)
}
