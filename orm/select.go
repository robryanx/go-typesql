package orm

import (
	"fmt"
	"strings"

	"github.com/robryanx/go-typesql"
)

// FieldMapping specifies a projected column and its scan destination.
type FieldMapping[R any] struct {
	column      columnRef
	destination func(*R) any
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
		destination: func(row *R) any { return destination(row) },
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
			return name + " = " + placeholder(dialect, len(args)+1), append(args, value(params))
		},
	}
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

// SelectOption configures the projection or filters of a Select query.
type SelectOption[P, R any] func(*selectOptions[P, R])

type selectOptions[P, R any] struct {
	fields []FieldMapping[R]
	where  []Predicate[P]
}

// Fields adds projected columns in the order supplied.
func Fields[P, R any](fields ...FieldMapping[R]) SelectOption[P, R] {
	return func(options *selectOptions[P, R]) {
		options.fields = append(options.fields, fields...)
	}
}

// Where adds filters combined with AND in the order supplied.
func Where[R, P any](predicates ...Predicate[P]) SelectOption[P, R] {
	return func(options *selectOptions[P, R]) {
		options.where = append(options.where, predicates...)
	}
}

// Select builds a reusable typed query. Include each table at most once and
// supply at least one field via Fields. Field and parameter mappings may run
// concurrently when multiple goroutines execute the query.
func Select[P, R any](from FromClause, options ...SelectOption[P, R]) (typesql.Query[P, R], error) {
	var zero typesql.Query[P, R]
	var config selectOptions[P, R]
	for _, option := range options {
		if option == nil {
			return zero, fmt.Errorf("orm: nil select option")
		}
		option(&config)
	}
	if len(config.fields) == 0 {
		return zero, fmt.Errorf("orm: select requires at least one field mapping")
	}
	fromSQL, scope, err := from.compile()
	if err != nil {
		return zero, err
	}
	columns := make([]string, len(config.fields))
	for i, field := range config.fields {
		if field.destination == nil {
			return zero, fmt.Errorf("orm: select field %d requires a scan destination", i+1)
		}
		columns[i], err = scope.resolve(field.column)
		if err != nil {
			return zero, err
		}
	}
	statement := "SELECT " + strings.Join(columns, ", ") + fromSQL
	destinations := func(row *R) []any {
		values := make([]any, len(config.fields))
		for i, field := range config.fields {
			values[i] = field.destination(row)
		}
		return values
	}
	if len(config.where) == 0 {
		return typesql.NewQuery[P](statement, nil, destinations), nil
	}
	whereColumns := make([]string, len(config.where))
	for i, predicate := range config.where {
		if predicate.bind == nil {
			return zero, fmt.Errorf("orm: where condition %d requires a parameter mapping", i+1)
		}
		whereColumns[i], err = scope.resolve(predicate.column)
		if err != nil {
			return zero, err
		}
	}
	dialect := scope.dialect
	return typesql.NewQueryFunc(func(params P) (string, []any) {
		conditions := make([]string, len(config.where))
		var args []any
		for i, predicate := range config.where {
			conditions[i], args = predicate.bind(dialect, whereColumns[i], params, args)
		}
		return statement + " WHERE " + strings.Join(conditions, " AND "), args
	}, destinations), nil
}
