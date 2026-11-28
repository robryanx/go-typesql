package orm

import (
	"strings"

	"github.com/robryanx/go-typesql"
)

// Column is a validated field of type V in a table with row type R.
// Obtain one from Table.Column or from modelgen's generated columns.
type Column[R, V any] struct {
	table  *Table[R]
	quoted string
}

// Equal builds a query that compares the column with a single value.
func (c Column[R, V]) Equal() typesql.Query[V, R] {
	statement := c.table.selectSQL + " WHERE " + c.quoted + " = " + c.table.placeholder(1)
	return c.table.Query(statement, func(value V) []any { return []any{value} })
}

// In builds a query that matches the column against a slice of values.
// A nil or empty slice matches no rows.
func (c Column[R, V]) In() typesql.Query[[]V, R] {
	prefix := c.table.selectSQL + " WHERE " + c.quoted + " IN ("
	return typesql.NewQueryFunc(func(values []V) (string, []any) {
		if len(values) == 0 {
			return c.table.selectSQL + " WHERE 1 = 0", nil
		}
		placeholders := make([]string, len(values))
		args := make([]any, len(values))
		for i, value := range values {
			placeholders[i] = c.table.placeholder(i + 1)
			args[i] = value
		}
		return prefix + strings.Join(placeholders, ", ") + ")", args
	}, c.table.destinations)
}
