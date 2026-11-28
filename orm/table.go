// Package orm builds simple typed SELECT queries from database-tagged structs.
package orm

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/robryanx/go-typesql"
)

// Table maps the exported, db-tagged fields of R to a database table.
// Construct it with NewTable.
type Table[R any] struct {
	selectSQL string
	name      tableName
}

type tableName struct {
	qualified   string
	unqualified string
	tagName     string
	dialect     typesql.Dialect
	model       reflect.Type
	columns     []column
}

// TableSource is a table created with NewTable or obtained from a column handle.
type TableSource interface {
	selectTable() tableName
}

func (t *Table[R]) selectTable() tableName {
	if t == nil {
		return tableName{}
	}
	return t.name
}

func sourceTable(source TableSource) tableName {
	if source == nil {
		return tableName{}
	}
	return source.selectTable()
}

func (name tableName) key() string {
	if name.dialect == typesql.SQLite {
		// SQLite folds ASCII identifier case, including quoted names.
		return strings.Map(func(r rune) rune {
			if 'A' <= r && r <= 'Z' {
				return r + ('a' - 'A')
			}
			return r
		}, name.qualified)
	}
	return name.qualified
}

type column struct {
	index  int
	name   string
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
	switch dialect {
	case typesql.SQLite, typesql.PostgreSQL, typesql.MySQL:
	default:
		return nil, fmt.Errorf("orm: unsupported dialect %q", dialect)
	}
	qualified := make([]string, len(name))
	for i, part := range name {
		if !validIdentifier(part) {
			return nil, fmt.Errorf("orm: invalid table identifier %q", part)
		}
		qualified[i] = quoteIdentifier(dialect, part)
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
		if !field.IsExported() || !validIdentifier(name) {
			return nil, fmt.Errorf("orm: invalid column mapping for %s.%s", row, field.Name)
		}
		if seen[name] {
			return nil, fmt.Errorf("orm: duplicate column %q in %s", name, row)
		}
		seen[name] = true
		quoted := quoteIdentifier(dialect, name)
		columns = append(columns, column{index: i, name: name, quoted: quoted})
		names = append(names, quoted)
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("orm: model %s has no db-tagged fields", row)
	}

	qualifiedName := strings.Join(qualified, ".")
	return &Table[R]{
		selectSQL: "SELECT " + strings.Join(names, ", ") + " FROM " + qualifiedName,
		name: tableName{
			qualified:   qualifiedName,
			unqualified: name[len(name)-1],
			tagName:     strings.Join(name, "."),
			dialect:     dialect,
			model:       row,
			columns:     columns,
		},
	}, nil
}

func validIdentifier(identifier string) bool {
	return identifier != "" && !strings.ContainsRune(identifier, 0)
}

func quoteIdentifier(dialect typesql.Dialect, identifier string) string {
	quote := `"`
	if dialect == typesql.MySQL {
		quote = "`"
	}
	return quote + strings.ReplaceAll(identifier, quote, quote+quote) + quote
}

// All builds a query that selects every row in the table.
func (t *Table[R]) All() typesql.Query[struct{}, R] {
	return t.Query[struct{}](t.selectSQL, nil)
}

// WhereEqual builds a reusable query that compares a model field with a value.
// field must return the address of a db-tagged field in the supplied model.
func (t *Table[R]) WhereEqual[V any](field func(*R) *V) (typesql.Query[V, R], error) {
	col, err := t.column(field, "equality")
	if err != nil {
		return typesql.Query[V, R]{}, err
	}
	return col.Equal(), nil
}

// WhereIn builds a reusable query that matches a model field against a slice.
// field must return the address of a db-tagged field in the supplied model.
// A nil or empty slice matches no rows.
func (t *Table[R]) WhereIn[V any](field func(*R) *V) (typesql.Query[[]V, R], error) {
	col, err := t.column(field, "IN")
	if err != nil {
		return typesql.Query[[]V, R]{}, err
	}
	return col.In(), nil
}

func placeholder(dialect typesql.Dialect, position int) string {
	if dialect == typesql.PostgreSQL {
		return "$" + strconv.Itoa(position)
	}
	return "?"
}

// Column resolves a db-tagged field to a typed column for reuse in queries.
// field must return the address of the field in the supplied model.
func (t *Table[R]) Column[V any](field func(*R) *V) (Column[R, V], error) {
	return t.column(field, "column selection")
}

func (t *Table[R]) column[V any](field func(*R) *V, operation string) (Column[R, V], error) {
	if field == nil || reflect.TypeFor[V]().Size() == 0 {
		return Column[R, V]{}, fmt.Errorf("orm: %s requires a db-tagged field with a non-zero size", operation)
	}
	var sample R
	selected := field(&sample)
	value := reflect.ValueOf(&sample).Elem()
	for _, col := range t.name.columns {
		candidate, ok := value.Field(col.index).Addr().Interface().(*V)
		if ok && candidate == selected {
			return Column[R, V]{table: t, quoted: col.quoted}, nil
		}
	}
	return Column[R, V]{}, fmt.Errorf("orm: %s requires a db-tagged field from %T", operation, sample)
}

// Query wraps handwritten SQL that returns the model's tagged columns in
// struct field order, using the same row mapping as the table's built-in queries.
func (t *Table[R]) Query[P any](statement string, bind func(P) []any) typesql.Query[P, R] {
	return typesql.NewQuery(statement, bind, t.destinations)
}

func (t *Table[R]) destinations(row *R) []any {
	value := reflect.ValueOf(row).Elem()
	destinations := make([]any, 0, len(t.name.columns))
	for _, col := range t.name.columns {
		destinations = append(destinations, value.Field(col.index).Addr().Interface())
	}
	return destinations
}
