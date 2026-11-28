package typesqltest_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/mock"
)

func TestMockWithTypesql(t *testing.T) {
	mock := typesqltest.New(t)
	queries := typesql.New(mock.DB())

	const insert = "INSERT INTO users (email) VALUES (?)"
	mock.ExpectExec(insert, "a@example.org").ReturnsResult(7, 1)
	result, err := queries.Exec(t.Context(), typesql.NewCommand(insert, func(email string) []any { return []any{email} }), "a@example.org")
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if id != 7 || err != nil {
		t.Fatalf("LastInsertId returned %d, %v", id, err)
	}
	count, err := result.RowsAffected()
	if count != 1 || err != nil {
		t.Fatalf("RowsAffected returned %d, %v", count, err)
	}

	const selectEmail = "SELECT email FROM users WHERE id = :id"
	byID := typesql.NewQuery(selectEmail,
		func(id int64) []any { return []any{sql.Named("id", id)} },
		func(email *string) []any { return []any{email} },
	)
	mock.ExpectQuery(selectEmail, sql.Named("id", 7)).ReturnsRows([]string{"email"}, []any{"a@example.org"})
	email, err := queries.One(t.Context(), byID, int64(7))
	if email != "a@example.org" || err != nil {
		t.Fatalf("One returned %q, %v", email, err)
	}

	want := errors.New("connection lost")
	mock.ExpectQuery(selectEmail, sql.Named("id", 9)).ReturnsError(want)
	if _, err := queries.One(t.Context(), byID, int64(9)); !errors.Is(err, want) {
		t.Fatalf("One returned %v, want %v", err, want)
	}
}

func TestMockWithTestify(t *testing.T) {
	database := typesqltest.New(t)
	const insert = "INSERT INTO users (email) VALUES (?)"
	const selectEmail = "SELECT email FROM users WHERE id = ?"
	database.OnExec(insert, mock.Anything).ReturnsResult(0, 1).Twice()
	database.OnQuery(selectEmail, mock.MatchedBy(func(id int64) bool { return id > 0 })).
		ReturnsRows([]string{"email"}, []any{"a@example.org"}).Twice()
	for _, id := range []int64{1, 2} {
		if _, err := database.DB().ExecContext(t.Context(), insert, "a@example.org"); err != nil {
			t.Fatal(err)
		}
		var email string
		err := database.DB().QueryRowContext(t.Context(), selectEmail, id).Scan(&email)
		if email != "a@example.org" || err != nil {
			t.Fatalf("Scan returned %q, %v", email, err)
		}
	}
}
