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

// ColumnExpression is a typed SELECT column obtained from Column or Nullable.
type ColumnExpression[V any] interface {
	selectColumn() typedColumn[V]
}

type typedColumn[V any] struct{ ref columnRef }

type columnRef struct {
	table  tableName
	quoted string
}

func (c Column[R, V]) selectColumn() typedColumn[V] {
	return typedColumn[V]{ref: columnRef{table: c.table.selectTable(), quoted: c.quoted}}
}

func (c typedColumn[V]) selectColumn() typedColumn[V] { return c }

func columnReference[V any](column ColumnExpression[V]) columnRef {
	if column == nil {
		return columnRef{}
	}
	return column.selectColumn().ref
}

// Nullable gives a column a pointer value type without changing its SQL.
// Use it to scan a non-nullable column from the right side of a LEFT JOIN or
// to compare a non-nullable column with a nullable column in OnEqual.
func Nullable[V any](column ColumnExpression[V]) ColumnExpression[*V] {
	return typedColumn[*V]{ref: columnReference(column)}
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
	return bindInValues(dialect, column, args, len(values), func(i int) any { return values[i] })
}

func bindInValues(dialect typesql.Dialect, column string, args []any, count int, value func(int) any) (string, []any) {
	if count == 0 {
		return "1 = 0", args
	}
	placeholders := make([]string, count)
	args = slices.Grow(args, count)
	for i := range count {
		placeholders[i] = placeholder(dialect, len(args)+1)
		args = append(args, value(i))
	}
	return column + " IN (" + strings.Join(placeholders, ", ") + ")", args
}
