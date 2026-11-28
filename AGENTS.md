# Agent guide

## Getting started

- Use the Go version in `go.mod`. This project uses Go 1.27 generic methods.
- Run `go test ./...` from the repository root. For a focused check, use `go test ./orm -run TestSelect` or pass the package you changed.
- Format changed Go files with `gofmt -w`. The README contains examples of the public API.

## Package map

| Path | Responsibility |
| --- | --- |
| `query.go` | Typed queries and commands, parameter binding, and row scanning through `database/sql`. |
| `dialect.go` | Shared SQLite, PostgreSQL, and MySQL dialect values. |
| `orm/` | Typed column handles and SELECT construction. `join.go` resolves sources and join conditions. `projection.go` and `filter.go` validate tagged result and parameter structs. `select.go` compiles projection and filter options. |
| `modelgen/` | Catalog queries, database-to-Go type mapping, and source generation for models and optional column handles. |
| `typesqltest/` | Ordered SQL and argument expectations on a mock `*sql.DB` for tests. |

## Working on queries

- Handwritten queries use driver-native SQL. ORM-generated queries quote identifiers and use the dialect's placeholders. Keep values in bound arguments.
- `orm.Select` returns an ordinary `typesql.Query`. `FieldsFor` and `WhereFor` use `db` tags and check names and types when building the query. `Fields` and `Where` supply explicit mappings. Filters bind values in predicate order, including when an `In` list is empty. Use `Select[struct{}]` for an unfiltered query.
- Include each table once in an ORM query. The builder takes column handles directly and qualifies columns with their table names. `NullableField` passes a pointer to its setter after a successful scan. A NULL column value produces a nil pointer.
- Keep generated code formatted and check that it still uses the public model and ORM APIs. `modelgen.Generate` returns source bytes. Its caller writes the generated file.

## Testing SQL changes

- Use Testify `require` for checks that must pass before the test can continue. Use `assert` for independent checks.
- Use `typesqltest.New(t)` to test the normal `typesql.Client` against expected SQL, arguments, and rows. Give each parallel test its own mock. `ExpectQuery` and `ExpectExec` verify calls in registration order. For Testify matchers, counts, or explicit ordering, use `OnQuery` or `OnExec`. Unmet expectations are reported at cleanup.
- Use `ExpectTypedQuery` to stub a typed query and its parameters. Use literal SQL expectations to check ORM SQL generation independently.
- See `orm/select_test.go` for an example covering dialect-specific SQL, an empty `IN` list, and a NULL left-join result. Use a real database test when the behavior depends on SQL execution or a database catalog.
