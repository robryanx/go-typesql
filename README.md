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

Use `users.Query(sql, bind)` to reuse the ORM's scan mapping with handwritten SQL that returns every tagged column in struct order. Use `typesql.NewQuery` with your own scan mapping for other projections, joins, or aggregates.

### Use generated column handles

Set `ColumnHandles: true` in `modelgen.Options` and regenerate. For a model named `User`, `NewUserColumns` binds the handles to the table name, schema, and dialect supplied to the generator.

```go
users := NewUserColumns()
byIDs := users.ID.In()
byEmail := users.Email.Equal()
```

Run these with `queries.Many` or `queries.One`. Each handle uses the Go type of its model field, including pointer types for nullable fields. For handwritten models, use `orm.Must(table.Column(func(u *User) *int64 { return &u.ID }))` to create the same kind of handle.
