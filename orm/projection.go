package orm

import (
	"database/sql"
	"fmt"
	"reflect"
)

// FieldsFor projects the exported db-tagged fields of a result struct, in
// declaration order. Tags can name a column, table.column, or schema.table.column.
// Select checks that each tag matches one source column and has the expected
// Go type. Values that can be NULL need a field that can receive NULL.
func FieldsFor[R any]() FieldsOption[R] {
	return func(scope tableScope) ([]FieldMapping[R], error) {
		row := reflect.TypeFor[R]()
		if row.Kind() != reflect.Struct {
			return nil, fmt.Errorf("orm: projection %s must be a struct", row)
		}
		var fields []FieldMapping[R]
		for i := range row.NumField() {
			field := row.Field(i)
			tag, tagged := field.Tag.Lookup("db")
			if !tagged {
				continue
			}
			if !field.IsExported() || !validIdentifier(tag) {
				return nil, fmt.Errorf("orm: invalid column mapping for %s.%s", row, field.Name)
			}
			column, err := scope.findTaggedColumn(tag)
			if err != nil {
				return nil, fmt.Errorf("orm: projection %s.%s: %w", row, field.Name, err)
			}
			if want := column.fieldType(); field.Type != want {
				return nil, fmt.Errorf("orm: projection %s.%s for %q must have type %s, got %s", row, field.Name, tag, want, field.Type)
			}
			fields = append(fields, FieldMapping[R]{
				column: column.ref,
				destination: func(result *R) (any, func()) {
					return reflect.ValueOf(result).Elem().Field(i).Addr().Interface(), nil
				},
			})
		}
		return fields, nil
	}
}

type taggedColumn struct {
	ref      columnRef
	typ      reflect.Type
	nullable bool
}

func (scope tableScope) findTaggedColumn(tag string) (taggedColumn, error) {
	var match taggedColumn
	for _, table := range scope.tables {
		for _, col := range table.name.columns {
			if tag != col.name && tag != table.name.unqualified+"."+col.name && tag != table.name.tagName+"."+col.name {
				continue
			}
			if match.typ != nil {
				return taggedColumn{}, fmt.Errorf("column %q is ambiguous; qualify it with its table or schema", tag)
			}
			match = taggedColumn{
				ref:      columnRef{table: table.name, quoted: col.quoted},
				typ:      table.name.model.Field(col.index).Type,
				nullable: table.nullable,
			}
		}
	}
	if match.typ == nil {
		return taggedColumn{}, fmt.Errorf("column %q is outside the query or has no db tag on a source model", tag)
	}
	return match, nil
}

func (column taggedColumn) fieldType() reflect.Type {
	typ := column.typ
	if !column.nullable || typ.Kind() == reflect.Pointer || typ == reflect.TypeFor[any]() || typ == reflect.TypeFor[[]byte]() {
		return typ
	}
	ptr := reflect.PointerTo(typ)
	if ptr.Implements(reflect.TypeFor[sql.Scanner]()) {
		return typ
	}
	return ptr
}
