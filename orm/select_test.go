package orm_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/orm"
	"github.com/robryanx/go-typesql/typesqltest"
	"github.com/stretchr/testify/mock"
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
			customers := orm.Must(orm.NewTable[customer](tc.dialect, "customers"))
			orders := orm.Must(orm.NewTable[order](tc.dialect, "orders"))
			id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
			email := orm.Must(customers.Column(func(row *customer) *string { return &row.Email }))
			managerID := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ManagerID }))
			orderID := orm.Must(orders.Column(func(row *order) *int64 { return &row.ID }))
			orderCustomerID := orm.Must(orders.Column(func(row *order) **int64 { return &row.CustomerID }))
			c, o, m := id.Table().As("c"), orderID.Table().As("o"), customers.As("m")
			query, err := orm.Select(
				orm.From(c,
					orm.LeftJoin(o, orm.OnEqual(orm.Nullable(id.At(c)), orderCustomerID.At(o))),
					orm.InnerJoin(m, orm.OnEqual(managerID.At(c), id.At(m))),
				),
				orm.Fields[filter](orm.Field(email.At(c), func(row *result) *string { return &row.email })),
				orm.Fields[filter](orm.Field(orm.Nullable(orderID.At(o)), func(row *result) **int64 { return &row.orderID })),
				orm.Where[result](
					orm.Equal(email.At(c), func(f filter) string { return f.email }),
					orm.In(id.At(c), func(f filter) []int64 { return f.ids }),
				),
				orm.Where[result](orm.Equal(id.At(m), func(f filter) int64 { return f.managerID })),
			)
			if err != nil {
				t.Fatal(err)
			}
			base := "SELECT `c`.`email`, `o`.`id` FROM `customers` AS `c`" +
				" LEFT JOIN `orders` AS `o` ON `c`.`id` = `o`.`customer_id`" +
				" INNER JOIN `customers` AS `m` ON `c`.`manager_id` = `m`.`id` WHERE "
			base = strings.ReplaceAll(base, "`", tc.quote)
			where := strings.ReplaceAll("`c`.`email` = %s AND `c`.`id` IN (%s, %s) AND `m`.`id` = %s", "`", tc.quote)
			emptyWhere := strings.ReplaceAll("`c`.`email` = %s AND 1 = 0 AND `m`.`id` = %s", "`", tc.quote)
			database := typesqltest.New(t)
			join := database.OnQuery(base+fmt.Sprintf(where, tc.params[0], tc.params[1], tc.params[2], tc.params[3]),
				"a@example.org", mock.MatchedBy(func(id int64) bool { return id == 7 }), int64(8), int64(1)).
				ReturnsRows([]string{"email", "id"}, []any{"a@example.org", 23}, []any{"a@example.org", nil}).Once()
			empty := database.OnQuery(base+fmt.Sprintf(emptyWhere, tc.params[0], tc.params[1]), "a@example.org", int64(1)).
				ReturnsRows([]string{"email", "id"}).Once()
			mock.InOrder(join, empty)
			queries := typesql.New(database.DB())
			rows, err := queries.Many(t.Context(), query, filter{"a@example.org", []int64{7, 8}, 1})
			if err != nil {
				t.Fatal(err)
			}
			matchingID := int64(23)
			want := []result{{orderID: &matchingID, email: "a@example.org"}, {email: "a@example.org"}}
			if !reflect.DeepEqual(rows, want) {
				t.Fatalf("Many returned %#v, want %#v", rows, want)
			}
			rows, err = queries.Many(t.Context(), query, filter{email: "a@example.org", managerID: 1})
			if err != nil || len(rows) != 0 {
				t.Fatalf("Many with an empty IN list returned %#v, %v", rows, err)
			}
		})
	}
}

func TestSelectValidatesRelations(t *testing.T) {
	customers := orm.Must(orm.NewTable[customer](typesql.SQLite, "customers"))
	orders := orm.Must(orm.NewTable[order](typesql.SQLite, "orders"))
	otherDialect := orm.Must(orm.NewTable[order](typesql.MySQL, "orders"))
	id := orm.Must(customers.Column(func(row *customer) *int64 { return &row.ID }))
	c := customers.As("c")
	fields := orm.Fields[struct{}](orm.Field(id.At(c), func(row *int64) *int64 { return row }))
	for _, tc := range []struct {
		name string
		from orm.FromClause
		want string
	}{
		{"duplicate alias", orm.From(c, orm.LeftJoin(orders.As("c"))), "duplicate relation alias"},
		{"mixed dialects", orm.From(c, orm.LeftJoin(otherDialect.As("o"))), "expected"},
		{"missing ON", orm.From(c, orm.LeftJoin(orders.As("o"))), "requires an ON condition"},
		{"out of scope", orm.From(c, orm.LeftJoin(orders.As("o"), orm.OnEqual(id.At(c), id.At(customers.As("m"))))), "outside the current scope"},
		{"wrong table", orm.From(c, orm.LeftJoin(orders.As("o"), orm.OnEqual(id.At(c), id.At(orders.As("o"))))), "column from its relation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := orm.Select(tc.from, fields); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Select returned %v, want an error containing %q", err, tc.want)
			}
		})
	}
}
