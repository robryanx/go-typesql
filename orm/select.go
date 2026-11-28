package orm

import (
	"fmt"
	"slices"
	"strings"

	"github.com/robryanx/go-typesql"
)

// FieldMapping specifies a projected column and its scan destination.
type FieldMapping[R any] struct {
	column      columnRef
	destination func(*R) (any, func())
}

// Field maps a selected column to a field of the same Go type in the result.
// destination must return a writable field pointer in the supplied row.
func Field[R, V any](column ColumnExpression[V], destination func(*R) *V) FieldMapping[R] {
	ref := columnReference(column)
	if destination == nil {
		return FieldMapping[R]{column: ref}
	}
	return FieldMapping[R]{
		column:      ref,
		destination: func(row *R) (any, func()) { return destination(row), nil },
	}
}

// NullableField maps a column to a setter that receives a pointer to its value.
// The setter runs after a successful scan and receives nil for SQL NULL.
func NullableField[R, V any](column ColumnExpression[V], set func(*R, *V)) FieldMapping[R] {
	ref := columnReference(column)
	if set == nil {
		return FieldMapping[R]{column: ref}
	}
	return FieldMapping[R]{
		column: ref,
		destination: func(row *R) (any, func()) {
			var value *V
			return &value, func() { set(row, value) }
		},
	}
}

// Predicate binds query parameters to a WHERE condition.
type Predicate[P any] struct {
	column columnRef
	bind   func(typesql.Dialect, string, P, []any) (string, []any)
}

// Equal compares a column with a bound value drawn from the query parameters.
func Equal[P, V any](column ColumnExpression[V], value func(P) V) Predicate[P] {
	ref := columnReference(column)
	if value == nil {
		return Predicate[P]{column: ref}
	}
	return Predicate[P]{
		column: ref,
		bind: func(dialect typesql.Dialect, name string, params P, args []any) (string, []any) {
			return bindEqual(dialect, name, args, value(params))
		},
	}
}

func bindEqual(dialect typesql.Dialect, column string, args []any, value any) (string, []any) {
	return column + " = " + placeholder(dialect, len(args)+1), append(args, value)
}

// In matches a column against bound values drawn from the query parameters.
// A nil or empty slice matches no rows.
func In[P, V any](column ColumnExpression[V], values func(P) []V) Predicate[P] {
	ref := columnReference(column)
	if values == nil {
		return Predicate[P]{column: ref}
	}
	return Predicate[P]{
		column: ref,
		bind: func(dialect typesql.Dialect, name string, params P, args []any) (string, []any) {
			return bindIn(dialect, name, args, values(params))
		},
	}
}

// FieldsOption configures the projection of a Select query.
type FieldsOption[R any] func(tableScope) ([]FieldMapping[R], error)

// WhereOption configures filters for a Select query.
type WhereOption[P any] func(tableScope) ([]Predicate[P], error)

// Fields adds projected columns in the order supplied.
func Fields[R any](fields ...FieldMapping[R]) FieldsOption[R] {
	return func(tableScope) ([]FieldMapping[R], error) {
		return slices.Clone(fields), nil
	}
}

// Where adds filters combined with AND in the order supplied.
func Where[P any](predicates ...Predicate[P]) WhereOption[P] {
	return func(tableScope) ([]Predicate[P], error) {
		return predicates, nil
	}
}

// Select builds a reusable typed query. Include each table at most once and
// supply at least one field via Fields or FieldsFor. Field and parameter
// mappings may run concurrently when multiple goroutines execute the query.
func Select[P, R any](from FromClause, projection FieldsOption[R], filters ...WhereOption[P]) (typesql.Query[P, R], error) {
	var zero typesql.Query[P, R]
	if projection == nil {
		return zero, fmt.Errorf("orm: select requires at least one field mapping")
	}
	fromSQL, scope, err := from.compile()
	if err != nil {
		return zero, err
	}
	fields, err := projection(scope)
	if err != nil {
		return zero, err
	}
	if len(fields) == 0 {
		return zero, fmt.Errorf("orm: select requires at least one field mapping")
	}
	columns := make([]string, len(fields))
	for i, field := range fields {
		if field.destination == nil {
			return zero, fmt.Errorf("orm: select field %d requires a scan destination", i+1)
		}
		columns[i], err = scope.resolve(field.column)
		if err != nil {
			return zero, err
		}
	}
	statement := "SELECT " + strings.Join(columns, ", ") + fromSQL
	var predicates []Predicate[P]
	for _, option := range filters {
		if option == nil {
			return zero, fmt.Errorf("orm: nil where option")
		}
		resolved, err := option(scope)
		if err != nil {
			return zero, err
		}
		predicates = append(predicates, resolved...)
	}
	whereColumns := make([]string, len(predicates))
	for i, predicate := range predicates {
		if predicate.bind == nil {
			return zero, fmt.Errorf("orm: where condition %d requires a parameter mapping", i+1)
		}
		whereColumns[i], err = scope.resolve(predicate.column)
		if err != nil {
			return zero, err
		}
	}
	dialect := scope.dialect
	build := func(params P) (string, []any) {
		if len(predicates) == 0 {
			return statement, nil
		}
		conditions := make([]string, len(predicates))
		var args []any
		for i, predicate := range predicates {
			conditions[i], args = predicate.bind(dialect, whereColumns[i], params, args)
		}
		return statement + " WHERE " + strings.Join(conditions, " AND "), args
	}
	return typesql.NewQueryWithRowMapping(build, func(row *R) ([]any, func()) {
		values := make([]any, len(fields))
		var setters []func()
		for i, field := range fields {
			destination, set := field.destination(row)
			values[i] = destination
			if set != nil {
				setters = append(setters, set)
			}
		}
		if len(setters) == 0 {
			return values, nil
		}
		return values, func() {
			for _, set := range setters {
				set()
			}
		}
	}), nil
}
