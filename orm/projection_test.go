package orm_test

import (
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/orm"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSelectTaggedProjection(t *testing.T) {
	type customerOrder struct {
		Email           string `db:"email"`
		OrderID         *int64 `db:"orders.id"`
		CustomerID      int64  `db:"sales.customers.id"`
		OrderCustomerID *int64 `db:"orders.customer_id"`
		Ignored         string
	}
	type customerFilter struct {
		ID int64 `db:"sales.customers.id"`
	}
	customers := orm.Must(orm.NewTable[customer](typesql.PostgreSQL, "sales", "customers"))
	orders := orm.Must(orm.NewTable[order](typesql.PostgreSQL, "orders"))
	id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
	orderCustomer := orm.Must(orders.Column(func(row *order) **int64 { return &row.CustomerID }))
	from := orm.From(customers, orm.LeftJoin(orders, orm.OnEqual(orm.Nullable(id), orderCustomer)))
	query, err := orm.Select(from, orm.FieldsFor[customerOrder](), orm.WhereFor[customerFilter]())
	require.NoError(t, err)

	database := typesqltest.New(t)
	statement := `SELECT "sales"."customers"."email", "orders"."id", "sales"."customers"."id", "orders"."customer_id"` +
		` FROM "sales"."customers" LEFT JOIN "orders" ON "sales"."customers"."id" = "orders"."customer_id"` +
		` WHERE "sales"."customers"."id" = $1`
	database.ExpectQuery(statement, 42).ReturnsRows([]string{"email", "id", "id", "customer_id"},
		[]any{"a@example.org", 23, 42, 42},
		[]any{"a@example.org", nil, 42, nil},
	)
	rows, err := typesql.New(database.DB()).Many(t.Context(), query, customerFilter{ID: 42})
	require.NoError(t, err)
	orderID, customerID := int64(23), int64(42)
	assert.Equal(t, []customerOrder{
		{Email: "a@example.org", OrderID: &orderID, CustomerID: 42, OrderCustomerID: &customerID},
		{Email: "a@example.org", CustomerID: 42},
	}, rows)
}

func TestSelectRejectsInvalidTaggedProjection(t *testing.T) {
	customers := orm.Must(orm.NewTable[customer](typesql.SQLite, "customers"))
	orders := orm.Must(orm.NewTable[order](typesql.SQLite, "orders"))
	id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
	orderCustomer := orm.Must(orders.Column(func(row *order) **int64 { return &row.CustomerID }))
	from := orm.From(customers, orm.LeftJoin(orders, orm.OnEqual(orm.Nullable(id), orderCustomer)))

	t.Run("ambiguous column", func(t *testing.T) {
		_, err := orm.Select[struct{}](from, orm.FieldsFor[struct {
			ID int64 `db:"id"`
		}]())
		assert.ErrorContains(t, err, `column "id" is ambiguous`)
	})
	t.Run("unknown column", func(t *testing.T) {
		_, err := orm.Select[struct{}](from, orm.FieldsFor[struct {
			ID int64 `db:"other.id"`
		}]())
		assert.ErrorContains(t, err, `column "other.id" is outside the query`)
	})
	t.Run("wrong type", func(t *testing.T) {
		_, err := orm.Select[struct{}](from, orm.FieldsFor[struct {
			ID string `db:"customers.id"`
		}]())
		assert.ErrorContains(t, err, "must have type int64, got string")
	})
	t.Run("left join needs nullable field", func(t *testing.T) {
		_, err := orm.Select[struct{}](from, orm.FieldsFor[struct {
			ID int64 `db:"orders.id"`
		}]())
		assert.ErrorContains(t, err, "must have type *int64, got int64")
	})
}
