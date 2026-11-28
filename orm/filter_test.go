package orm_test

import (
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/orm"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectTaggedFilters(t *testing.T) {
	type result struct {
		ID int64 `db:"id"`
	}
	type filter struct {
		Email     string  `db:"email"`
		IDs       []int64 `db:"customers.id,in"`
		ManagerID int64
	}
	customers := orm.Must(orm.NewTable[customer](typesql.PostgreSQL, "customers"))
	managerID := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ManagerID }))
	query, err := orm.Select(orm.From(customers), orm.FieldsFor[result](), orm.WhereFor[filter](),
		orm.Where(orm.Equal(managerID, func(f filter) int64 { return f.ManagerID })),
	)
	require.NoError(t, err)

	database := typesqltest.New(t)
	const base = `SELECT "customers"."id" FROM "customers" WHERE "customers"."email" = $1 AND `
	database.ExpectQuery(base+`"customers"."id" IN ($2, $3) AND "customers"."manager_id" = $4`, "a@example.org", 42, 73, 1).
		ReturnsRows([]string{"id"}, []any{42})
	database.ExpectQuery(base+`1 = 0 AND "customers"."manager_id" = $2`, "a@example.org", 1).
		ReturnsRows([]string{"id"})
	queries := typesql.New(database.DB())

	params := filter{Email: "a@example.org", IDs: []int64{42, 73}, ManagerID: 1}
	rows, err := queries.Many(t.Context(), query, params)
	require.NoError(t, err)
	assert.Equal(t, []result{{ID: 42}}, rows)
	params.IDs = nil
	rows, err = queries.Many(t.Context(), query, params)
	require.NoError(t, err)
	assert.Empty(t, rows)
}

func TestSelectRejectsInvalidTaggedFilter(t *testing.T) {
	customers := orm.Must(orm.NewTable[customer](typesql.SQLite, "customers"))
	from := orm.From(customers)
	fields := orm.FieldsFor[struct {
		ID int64 `db:"id"`
	}]()

	t.Run("unknown column", func(t *testing.T) {
		_, err := orm.Select(from, fields, orm.WhereFor[struct {
			ID int64 `db:"other.id"`
		}]())
		assert.ErrorContains(t, err, `column "other.id" is outside the query`)
	})
	t.Run("wrong equality type", func(t *testing.T) {
		_, err := orm.Select(from, fields, orm.WhereFor[struct {
			ID string `db:"id"`
		}]())
		assert.ErrorContains(t, err, "must have type int64, got string")
	})
	t.Run("wrong list element type", func(t *testing.T) {
		_, err := orm.Select(from, fields, orm.WhereFor[struct {
			IDs []string `db:"id,in"`
		}]())
		assert.ErrorContains(t, err, "must be a slice of int64, got []string")
	})
	t.Run("unknown operator", func(t *testing.T) {
		_, err := orm.Select(from, fields, orm.WhereFor[struct {
			ID int64 `db:"id,gt"`
		}]())
		assert.ErrorContains(t, err, `unsupported operator "gt"`)
	})
	t.Run("missing tags", func(t *testing.T) {
		_, err := orm.Select(from, fields, orm.WhereFor[struct{ ID int64 }]())
		assert.ErrorContains(t, err, "has no db-tagged fields")
	})
}
