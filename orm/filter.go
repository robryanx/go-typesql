package orm

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/robryanx/go-typesql"
)

// WhereFor filters by the exported db-tagged fields of a parameter struct.
// A column tag compares for equality. Append ,in to match a slice of column
// values. Tags use the same column names as FieldsFor. Select validates the
// field types and combines the predicates with AND in declaration order.
func WhereFor[P any]() WhereOption[P] {
	return func(scope tableScope) ([]Predicate[P], error) {
		params := reflect.TypeFor[P]()
		if params.Kind() != reflect.Struct {
			return nil, fmt.Errorf("orm: filter %s must be a struct", params)
		}
		var predicates []Predicate[P]
		for i := range params.NumField() {
			field := params.Field(i)
			tag, tagged := field.Tag.Lookup("db")
			if !tagged {
				continue
			}
			name, operator := tag, "eq"
			if separator := strings.LastIndexByte(tag, ','); separator >= 0 {
				name, operator = tag[:separator], tag[separator+1:]
			}
			if !field.IsExported() || !validIdentifier(name) {
				return nil, fmt.Errorf("orm: invalid filter mapping for %s.%s", params, field.Name)
			}
			column, err := scope.findTaggedColumn(name)
			if err != nil {
				return nil, fmt.Errorf("orm: filter %s.%s: %w", params, field.Name, err)
			}
			predicate, err := taggedPredicate[P](column, operator, field.Type, i)
			if err != nil {
				return nil, fmt.Errorf("orm: filter %s.%s for %q: %w", params, field.Name, name, err)
			}
			predicates = append(predicates, predicate)
		}
		if len(predicates) == 0 {
			return nil, fmt.Errorf("orm: filter %s has no db-tagged fields", params)
		}
		return predicates, nil
	}
}

func taggedPredicate[P any](column taggedColumn, operator string, field reflect.Type, index int) (Predicate[P], error) {
	predicate := Predicate[P]{column: column.ref}
	switch operator {
	case "eq":
		if field != column.typ {
			return Predicate[P]{}, fmt.Errorf("must have type %s, got %s", column.typ, field)
		}
		predicate.bind = func(dialect typesql.Dialect, name string, params P, args []any) (string, []any) {
			return bindEqual(dialect, name, args, reflect.ValueOf(params).Field(index).Interface())
		}
	case "in":
		if field.Kind() != reflect.Slice || field.Elem() != column.typ {
			return Predicate[P]{}, fmt.Errorf("must be a slice of %s, got %s", column.typ, field)
		}
		predicate.bind = func(dialect typesql.Dialect, name string, params P, args []any) (string, []any) {
			values := reflect.ValueOf(params).Field(index)
			return bindInValues(dialect, name, args, values.Len(), func(i int) any { return values.Index(i).Interface() })
		}
	default:
		return Predicate[P]{}, fmt.Errorf("unsupported operator %q", operator)
	}
	return predicate, nil
}
