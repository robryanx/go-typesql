// Package orm builds simple typed SELECT queries from database-tagged structs.
package orm

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/robryanx/go-typesql"
)

// Table maps the exported, db-tagged fields of R to a database table.
// Construct it with NewTable.
type Table[R any] struct {
	selectSQL   string
	placeholder string
	columns     []column
}

type column struct {
	index  int
	quoted string
}

// NewTable maps a Go struct to a table using its db tags in declaration order.
// Provide the table name alone or provide a schema and a table name as separate
// identifiers. Each identifier is quoted for the chosen dialect.
func NewTable[R any](dialect typesql.Dialect, name ...string) (*Table[R], error) {
	row := reflect.TypeFor[R]()
	if row.Kind() != reflect.Struct {
		return nil, fmt.Errorf("orm: model %s must be a struct", row)
	}
	if len(name) < 1 || len(name) > 2 {
		return nil, fmt.Errorf("orm: expected a table name or schema and table name")
	}
	quote, placeholder := `"`, "?"
	switch dialect {
	case typesql.SQLite:
	case typesql.MySQL:
		quote = "`"
	case typesql.PostgreSQL:
		placeholder = "$1"
	default:
		return nil, fmt.Errorf("orm: unsupported dialect %q", dialect)
	}
	quoteIdentifier := func(identifier string) string {
		return quote + strings.ReplaceAll(identifier, quote, quote+quote) + quote
	}
	qualified := make([]string, len(name))
	for i, part := range name {
		if part == "" || strings.ContainsRune(part, 0) {
			return nil, fmt.Errorf("orm: invalid table identifier %q", part)
		}
		qualified[i] = quoteIdentifier(part)
	}

	var columns []column
	var names []string
	seen := make(map[string]bool)
	for i := range row.NumField() {
		field := row.Field(i)
		name, ok := field.Tag.Lookup("db")
		if !ok {
			continue
		}
		if !field.IsExported() || name == "" || strings.ContainsRune(name, 0) {
			return nil, fmt.Errorf("orm: invalid column mapping for %s.%s", row, field.Name)
		}
		if seen[name] {
			return nil, fmt.Errorf("orm: duplicate column %q in %s", name, row)
		}
		seen[name] = true
		quoted := quoteIdentifier(name)
		columns = append(columns, column{index: i, quoted: quoted})
		names = append(names, quoted)
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("orm: model %s has no db-tagged fields", row)
	}

	return &Table[R]{
		selectSQL:   "SELECT " + strings.Join(names, ", ") + " FROM " + strings.Join(qualified, "."),
		placeholder: placeholder,
		columns:     columns,
	}, nil
}

// All builds a query that selects every row in the table.
func (t *Table[R]) All() typesql.Query[struct{}, R] {
	return t.Query[struct{}](t.selectSQL, nil)
}

// WhereEqual builds a reusable query that compares a model field with a value.
// field must return the address of a db-tagged field in the supplied model.
func (t *Table[R]) WhereEqual[V any](field func(*R) *V) (typesql.Query[V, R], error) {
	var zero typesql.Query[V, R]
	if field == nil || reflect.TypeFor[V]().Size() == 0 {
		return zero, fmt.Errorf("orm: equality requires a db-tagged field with a non-zero size")
	}
	var sample R
	selected := field(&sample)
	value := reflect.ValueOf(&sample).Elem()
	for _, col := range t.columns {
		candidate, ok := value.Field(col.index).Addr().Interface().(*V)
		if ok && candidate == selected {
			statement := t.selectSQL + " WHERE " + col.quoted + " = " + t.placeholder
			return t.Query(statement, func(value V) []any { return []any{value} }), nil
		}
	}
	return zero, fmt.Errorf("orm: equality requires a db-tagged field from %T", sample)
}

// Query wraps handwritten SQL that returns the model's tagged columns in
// struct field order, using the same row mapping as the table's built-in queries.
func (t *Table[R]) Query[P any](statement string, bind func(P) []any) typesql.Query[P, R] {
	return typesql.NewQuery(statement, bind, t.destinations)
}

func (t *Table[R]) destinations(row *R) []any {
	value := reflect.ValueOf(row).Elem()
	destinations := make([]any, 0, len(t.columns))
	for _, col := range t.columns {
		destinations = append(destinations, value.Field(col.index).Addr().Interface())
	}
	return destinations
}
