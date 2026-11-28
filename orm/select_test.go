package orm_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/orm"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type customer struct {
	ID        int64  `db:"id"`
	Email     string `db:"email"`
	ManagerID int64  `db:"manager_id"`
}

type order struct {
	ID         int64  `db:"id"`
	CustomerID *int64 `db:"customer_id"`
}

type manager struct {
	ID int64 `db:"id"`
}

func TestSelectJoins(t *testing.T) {
	type filter struct {
		email     string
		ids       []int64
		managerID int64
	}
	type result struct {
		orderID *int64
		email   string
	}
	for _, tc := range []struct {
		dialect typesql.Dialect
		quote   string
		params  [4]string
	}{
		{typesql.SQLite, `"`, [4]string{"?", "?", "?", "?"}},
		{typesql.PostgreSQL, `"`, [4]string{"$1", "$2", "$3", "$4"}},
		{typesql.MySQL, "`", [4]string{"?", "?", "?", "?"}},
	} {
		t.Run(string(tc.dialect), func(t *testing.T) {
			customers := orm.Must(orm.NewTable[customer](tc.dialect, "sales", "customers"))
			orders := orm.Must(orm.NewTable[order](tc.dialect, "orders"))
			managers := orm.Must(orm.NewTable[manager](tc.dialect, "staff", "customers"))
			id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
			email := orm.Must(customers.Column(func(row *customer) *string { return &row.Email }))
			managerID := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ManagerID }))
			orderID := orm.Must(orders.Column(func(row *order) *int64 { return &row.ID }))
			orderCustomerID := orm.Must(orders.Column(func(row *order) **int64 { return &row.CustomerID }))
			managerKey := orm.Must(managers.Column(func(row *manager) *int64 { return &row.ID }))
			query, err := orm.Select(
				orm.From(id.Table(),
					orm.LeftJoin(orderID.Table(), orm.OnEqual(orm.Nullable(id), orderCustomerID)),
					orm.InnerJoin(managers, orm.OnEqual(managerID, managerKey)),
				),
				orm.Fields(
					orm.Field(email, func(row *result) *string { return &row.email }),
					orm.NullableField(orderID, func(row *result, id *int64) { row.orderID = id }),
				),
				orm.Where(
					orm.Equal(email, func(f filter) string { return f.email }),
					orm.In(id, func(f filter) []int64 { return f.ids }),
				),
				orm.Where(orm.Equal(managerKey, func(f filter) int64 { return f.managerID })),
			)
			require.NoError(t, err)
			base := "SELECT `sales`.`customers`.`email`, `orders`.`id` FROM `sales`.`customers`" +
				" LEFT JOIN `orders` ON `sales`.`customers`.`id` = `orders`.`customer_id`" +
				" INNER JOIN `staff`.`customers` ON `sales`.`customers`.`manager_id` = `staff`.`customers`.`id` WHERE "
			base = strings.ReplaceAll(base, "`", tc.quote)
			where := strings.ReplaceAll("`sales`.`customers`.`email` = %s AND `sales`.`customers`.`id` IN (%s, %s) AND `staff`.`customers`.`id` = %s", "`", tc.quote)
			emptyWhere := strings.ReplaceAll("`sales`.`customers`.`email` = %s AND 1 = 0 AND `staff`.`customers`.`id` = %s", "`", tc.quote)
			database := typesqltest.New(t)
			join := database.OnQuery(base+fmt.Sprintf(where, tc.params[0], tc.params[1], tc.params[2], tc.params[3]),
				"a@example.org", mock.MatchedBy(func(id int64) bool { return id == 7 }), int64(8), int64(1)).
				ReturnsRows([]string{"email", "id"}, []any{"a@example.org", 23}, []any{"a@example.org", nil}).Once()
			empty := database.OnQuery(base+fmt.Sprintf(emptyWhere, tc.params[0], tc.params[1]), "a@example.org", int64(1)).
				ReturnsRows([]string{"email", "id"}).Once()
			mock.InOrder(join, empty)
			queries := typesql.New(database.DB())
			rows, err := queries.Many(t.Context(), query, filter{"a@example.org", []int64{7, 8}, 1})
			require.NoError(t, err)
			matchingID := int64(23)
			want := []result{{orderID: &matchingID, email: "a@example.org"}, {email: "a@example.org"}}
			assert.Equal(t, want, rows)
			rows, err = queries.Many(t.Context(), query, filter{email: "a@example.org", managerID: 1})
			require.NoError(t, err)
			assert.Empty(t, rows)
		})
	}
}

func TestSelectNullableFieldRunsAfterScan(t *testing.T) {
	type result struct {
		id    *int64
		email string
	}
	customers := orm.Must(orm.NewTable[customer](typesql.SQLite, "customers"))
	id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
	email := orm.Must(customers.Column(func(row *customer) *string { return &row.Email }))
	var mappedEmails []string
	query, err := orm.Select[struct{}](orm.From(customers), orm.Fields(
		orm.NullableField(id, func(row *result, value *int64) {
			row.id = value
			mappedEmails = append(mappedEmails, row.email)
		}),
		orm.Field(email, func(row *result) *string { return &row.email }),
	))
	require.NoError(t, err)
	database := typesqltest.New(t)
	database.ExpectTypedQuery(query, struct{}{}).ReturnsRows([]string{"id", "email"}, []any{nil, "a@example.org"})
	database.ExpectTypedQuery(query, struct{}{}).ReturnsRows([]string{"id", "email"}, []any{42, nil})
	queries := typesql.New(database.DB())

	row, err := queries.One(t.Context(), query, struct{}{})
	require.NoError(t, err)
	assert.Equal(t, result{email: "a@example.org"}, row)
	_, err = queries.One(t.Context(), query, struct{}{})
	require.Error(t, err)
	assert.Equal(t, []string{"a@example.org"}, mappedEmails)
}

func TestSelectValidatesTables(t *testing.T) {
	customers := orm.Must(orm.NewTable[customer](typesql.SQLite, "customers"))
	orders := orm.Must(orm.NewTable[order](typesql.SQLite, "orders"))
	duplicate := orm.Must(orm.NewTable[manager](typesql.SQLite, "CUSTOMERS"))
	missing := orm.Must(orm.NewTable[manager](typesql.SQLite, "managers"))
	otherDialect := orm.Must(orm.NewTable[order](typesql.MySQL, "orders"))
	id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
	missingID := orm.Must(missing.Column(func(row *manager) *int64 { return &row.ID }))
	fields := orm.Fields(orm.Field(id, func(row *int64) *int64 { return row }))
	for _, tc := range []struct {
		name string
		from orm.FromClause
		want string
	}{
		{"repeated table", orm.From(customers, orm.LeftJoin(customers, orm.OnEqual(id, id))), "appears more than once"},
		{"same SQLite table with different case and model", orm.From(customers, orm.LeftJoin(duplicate)), "appears more than once"},
		{"mixed dialects", orm.From(customers, orm.LeftJoin(otherDialect)), "expected"},
		{"missing ON", orm.From(customers, orm.LeftJoin(orders)), "requires an ON condition"},
		{"out of scope", orm.From(customers, orm.LeftJoin(orders, orm.OnEqual(id, missingID))), "outside the current scope"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := orm.Select[struct{}](tc.from, fields)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}
