package orm

import (
	"slices"
	"strings"

	"github.com/robryanx/go-typesql"
)

// Column is a validated field of type V in a table with row type R.
// Obtain one from Table.Column or from modelgen's generated columns.
type Column[R, V any] struct {
	table  *Table[R]
	quoted string
}

// Table returns the table the column belongs to, including for generated handles.
func (c Column[R, V]) Table() *Table[R] {
	return c.table
}

// Equal builds a query that compares the column with a single value.
func (c Column[R, V]) Equal() typesql.Query[V, R] {
	statement := c.table.selectSQL + " WHERE " + c.quoted + " = " + placeholder(c.table.name.dialect, 1)
	return c.table.Query(statement, func(value V) []any { return []any{value} })
}

// In builds a query that matches the column against a slice of values.
// A nil or empty slice matches no rows.
func (c Column[R, V]) In() typesql.Query[[]V, R] {
	return typesql.NewQueryFunc(func(values []V) (string, []any) {
		condition, args := bindIn(c.table.name.dialect, c.quoted, nil, values)
		return c.table.selectSQL + " WHERE " + condition, args
	}, c.table.destinations)
}

func bindIn[V any](dialect typesql.Dialect, column string, args []any, values []V) (string, []any) {
	if len(values) == 0 {
		return "1 = 0", args
	}
	placeholders := make([]string, len(values))
	args = slices.Grow(args, len(values))
	for i, value := range values {
		placeholders[i] = placeholder(dialect, len(args)+1)
		args = append(args, value)
	}
	return column + " IN (" + strings.Join(placeholders, ", ") + ")", args
}
