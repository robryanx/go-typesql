# go-typesql

Run handwritten SQL and simple ORM queries through the same typed Go 1.27 client. The library uses `database/sql` and the driver your application chooses. You can write model structs by hand or generate them from your schema.

## Define a query

```go
type User struct {
    ID    int64  `db:"id"`
    Email string `db:"email"`
}

var userByID = typesql.NewQuery(
    `SELECT id, email FROM users WHERE id = ?`,
    func(id int64) []any { return []any{id} },
    func(user *User) []any { return []any{&user.ID, &user.Email} },
)
```

Open a `*sql.DB` with your chosen driver. Handwritten SQL goes to the driver as supplied. This example uses `?` for SQLite or MySQL. Use `$1` in a PostgreSQL application.

```go
queries := typesql.New(db)
user, err := queries.One(ctx, userByID, int64(42))
```

Go infers `int64` and `User` from the query. Passing a `string` as the ID is a compile error. Use a parameter struct for queries with multiple inputs. For queries without inputs, use `NewQuery[struct{}](statement, nil, destinations)` and pass `struct{}{}` when you call it.

## Run queries and commands

| Method | Result |
| --- | --- |
| `One(ctx, query, params)` | First row as `R`, or `sql.ErrNoRows` |
| `Many(ctx, query, params)` | All rows in the first result set as `[]R`, or a nil slice for an empty result |
| `Exec(ctx, command, params)` | The driver's `sql.Result`, for statements without result rows |

Use `NewCommand(statement, bind)` to define an `INSERT`, `UPDATE`, or `DELETE` for `Exec`. Where the database supports `RETURNING`, define it with `NewQuery` and use `One` or `Many`. Use `queries.With(tx)` to run the same definitions through a `*sql.Tx`. The caller manages the transaction and the underlying connection.

Supply the arguments in driver order and the scan destinations in result-column order. Parameter values are passed separately to `database/sql`. Go checks the declared parameter and result types at the call site. SQL syntax, schema compatibility, placeholder counts, and scan conversions are checked at runtime.

## Generate table structs

The `modelgen` package reads an existing database through `database/sql`. It emits one struct per requested table, with fields in column order and `db` tags containing the original column names. Nullable columns use pointers when a concrete Go type is available.

For example, save this as `internal/genmodels/main.go` in an application that already has the SQLite driver installed and a migrated `app.db`.

```go
package main

import (
    "context"
    "database/sql"
    "log"
    "os"

    _ "github.com/mattn/go-sqlite3"

    "github.com/robryanx/go-typesql"
    "github.com/robryanx/go-typesql/modelgen"
)

func main() {
    db, err := sql.Open("sqlite3", "file:app.db?mode=ro")
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    source, err := modelgen.Generate(context.Background(), db, modelgen.Options{
        Dialect: typesql.SQLite,
        Package: "store",
        Tables: []modelgen.Table{{Name: "users", Struct: "User"}},
    })
    if err != nil {
        log.Fatal(err)
    }
    if err := os.WriteFile("models_gen.go", source, 0o644); err != nil {
        log.Fatal(err)
    }
}
```

Run `go run ./internal/genmodels` from the destination package directory, or use `//go:generate go run ./internal/genmodels` in that package. Set `Package` to the destination package name. For PostgreSQL or MySQL, use the matching driver and `Dialect`. Set `Table.Schema` if the table lives outside the default schema. SQLite introspection requires SQLite 3.37 or newer. For MySQL date and timestamp fields, configure the driver to return `time.Time` values, such as `parseTime=true` with `go-sql-driver/mysql`.

The generator covers common scalar types. It reports unsupported PostgreSQL and MySQL column types with the table and column name. SQLite columns without a concrete mapping use `any`.

## Build simple queries with the ORM

Register a table using a generated struct or a handwritten struct with `db` tags. The ORM quotes identifiers and picks placeholders for the selected dialect. `All`, `WhereEqual`, and `WhereIn` return ordinary `typesql.Query` values.

```go
users, err := orm.NewTable[User](typesql.SQLite, "users")
if err != nil {
    return err
}

byID, err := users.WhereEqual(func(user *User) *int64 { return &user.ID })
if err != nil {
    return err
}

user, err := queries.One(ctx, byID, int64(42))
```

Use `WhereIn` when the filter takes a slice of values. For fixed definitions, `orm.Must` unwraps the query and panics if the field selector is invalid. It also works with `WhereEqual` and `NewTable`.

```go
byIDs := orm.Must(users.WhereIn(func(user *User) *int64 { return &user.ID }))
matchedUsers, err := queries.Many(ctx, byIDs, []int64{42, 73})
```

Reuse `byIDs` with different slice lengths. The query generates one placeholder per value and passes the values as bound arguments. A nil or empty slice matches no rows.

Use `users.Query(sql, bind)` to reuse the ORM's scan mapping with handwritten SQL that returns every tagged column in struct order. Use `typesql.NewQuery` for handwritten SQL with custom projections, joins, or aggregates.

### Use generated column handles

Set `ColumnHandles: true` in `modelgen.Options` and regenerate. For a model named `User`, `NewUserColumns` binds the handles to the table name, schema, and dialect supplied to the generator.

```go
users := NewUserColumns()
byIDs := users.ID.In()
byEmail := users.Email.Equal()
```

Run these with `queries.Many` or `queries.One`. Each handle uses the Go type of its model field, including pointer types for nullable fields. For handwritten models, use `orm.Must(table.Column(func(u *User) *int64 { return &u.ID }))` to create the same kind of handle.

### Join tables and map results

Use `orm.Select` with `orm.From`, `orm.InnerJoin` or `orm.LeftJoin`, and `orm.FieldsFor` and `orm.WhereFor` to map results and parameters by their `db` tags. Use column handles in join conditions. The ORM qualifies columns with their table names. Include each table once per query. For a self-join, write the SQL with `typesql.NewQuery`.

```go
type UserOrder struct {
    Email   string `db:"users.email"`
    OrderID *int64 `db:"orders.id"`
}

type OrderFilter struct {
    UserIDs []int64 `db:"users.id,in"`
}

users, orders := NewUserColumns(), NewOrderColumns()

userOrders := orm.Must(orm.Select(
    orm.From(users.ID.Table(),
        orm.LeftJoin(orders.ID.Table(), orm.OnEqual(users.ID, orders.UserID)),
    ),
    orm.FieldsFor[UserOrder](),
    orm.WhereFor[OrderFilter](),
))

rows, err := queries.Many(ctx, userOrders, OrderFilter{UserIDs: []int64{42, 73}})
```

`FieldsFor` selects tagged fields in declaration order. A tag can use `column` when the name is unique, `table.column`, or `schema.table.column`. `Select` checks tag names and Go field types when building the query. A scalar such as an order ID from the right side of a left join uses a pointer field, which is nil when the join has no match.

For explicit mappings, use `Fields` with `Field` or `NullableField`. A `NullableField` setter receives `nil` for SQL `NULL` and runs after a successful row scan. `OnEqual` takes columns with the same Go value type. Use `Nullable` on a non-nullable reference to compare it with a nullable foreign key.

`WhereFor` uses the same column names as `FieldsFor`. A plain tag such as `db:"users.email"` binds an equality filter. Add `,in` to bind a slice of values. An empty or nil slice matches no rows. `Select` checks parameter field types when building the query and combines filters with `AND` in declaration order.

For explicit parameter mappings, use `Where` with `Equal` or `In`. For an unfiltered query, use `orm.Select[struct{}]`. For a single-table projection, pass the table to `orm.From` by itself.

## Test queries without a database server

Import `github.com/robryanx/go-typesql/typesqltest` in your tests. Pass its `*sql.DB` to the same client you use in production for handwritten SQL and ORM queries. `ExpectQuery` and `ExpectExec` each expect one call in registration order. Testify checks for unmet expectations at test cleanup.

This example uses `github.com/stretchr/testify/require` and `github.com/stretchr/testify/assert` to check the result.

```go
func TestUserByID(t *testing.T) {
    mock := typesqltest.New(t)
    mock.ExpectQuery("SELECT id, email FROM users WHERE id = ?", 42).
        ReturnsRows([]string{"id", "email"}, []any{42, "a@example.org"})

    queries := typesql.New(mock.DB())
    user, err := queries.One(t.Context(), userByID, int64(42))
    require.NoError(t, err)
    assert.Equal(t, "a@example.org", user.Email)
}
```

Use `ExpectExec` with `ReturnsResult` for commands. Both expectation types support `ReturnsError`. SQL is matched literally, including whitespace.

Use `ExpectTypedQuery` when a test already has the typed query, including queries from `WhereEqual`, `WhereIn`, and `orm.Select`. For example, the `byIDs` query from above can be tested through the normal client.

```go
database := typesqltest.New(t)
ids := []int64{42, 73}
database.ExpectTypedQuery(byIDs, ids).
    ReturnsRows([]string{"id", "email"}, []any{42, "a@example.org"})

users, err := typesql.New(database.DB()).Many(t.Context(), byIDs, ids)
require.NoError(t, err)
assert.Equal(t, []User{{ID: 42, Email: "a@example.org"}}, users)
```

`ExpectTypedQuery` generates the expected SQL and arguments from the query at setup time. Use literal SQL with `ExpectQuery` when the test needs to verify the generated SQL itself.

Use `OnQuery` or `OnExec` with `github.com/stretchr/testify/mock` when you want argument matchers, repeat counts, or explicit call ordering.

```go
read := database.OnQuery("SELECT id, email FROM users WHERE id = ?",
    mock.MatchedBy(func(id int64) bool { return id > 0 }),
).ReturnsRows([]string{"id", "email"}, []any{42, "a@example.org"}).Once()

update := database.OnExec("UPDATE users SET email = ? WHERE id = ?", mock.Anything, int64(42)).
    ReturnsResult(0, 1).Once()
mock.InOrder(read, update)
```

Testify matches `OnQuery` and `OnExec` arguments after `database/sql` conversion. For example, integers usually arrive as `int64` and named arguments arrive as `sql.NamedArg` values. The `ExpectQuery` and `ExpectExec` helpers convert expected values for you.
