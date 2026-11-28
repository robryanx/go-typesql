package orm

import (
	"fmt"
	"slices"
	"strings"

	"github.com/robryanx/go-typesql"
)

// JoinCondition is a column comparison in a join's ON clause.
type JoinCondition struct {
	left, right columnRef
}

// OnEqual compares two columns of the same Go value type.
func OnEqual[V any](left, right ColumnExpression[V]) JoinCondition {
	return JoinCondition{left: columnReference(left), right: columnReference(right)}
}

// Join adds a table and its ON conditions to a FROM clause.
type Join struct {
	kind  string
	table tableName
	on    []JoinCondition
}

const leftJoin = "LEFT JOIN"

// InnerJoin adds rows that match all of the supplied conditions.
func InnerJoin(table TableSource, on ...JoinCondition) Join {
	return Join{kind: "INNER JOIN", table: sourceTable(table), on: slices.Clone(on)}
}

// LeftJoin preserves rows on the left when the right side has no match.
func LeftJoin(table TableSource, on ...JoinCondition) Join {
	return Join{kind: leftJoin, table: sourceTable(table), on: slices.Clone(on)}
}

// FromClause describes the tables in a SELECT statement.
type FromClause struct {
	base  tableName
	joins []Join
}

// From starts with a base table and optionally adds joins in order.
func From(base TableSource, joins ...Join) FromClause {
	return FromClause{base: sourceTable(base), joins: slices.Clone(joins)}
}

type tableScope struct {
	dialect typesql.Dialect
	tables  map[string]scopedTable
}

type scopedTable struct {
	name     tableName
	nullable bool
}

func (s tableScope) add(table tableName, nullable bool) error {
	if table.qualified == "" {
		return fmt.Errorf("orm: missing table")
	}
	if table.dialect != s.dialect {
		return fmt.Errorf("orm: table %s uses dialect %q, expected %q", table.qualified, table.dialect, s.dialect)
	}
	key := table.key()
	if _, exists := s.tables[key]; exists {
		return fmt.Errorf("orm: table %s appears more than once", table.qualified)
	}
	s.tables[key] = scopedTable{name: table, nullable: nullable}
	return nil
}

func (s tableScope) resolve(column columnRef) (string, error) {
	if column.quoted == "" {
		return "", fmt.Errorf("orm: missing column")
	}
	table, exists := s.tables[column.table.key()]
	if !exists || table.name.model != column.table.model || table.name.dialect != column.table.dialect {
		return "", fmt.Errorf("orm: column %s.%s refers to a table outside the current scope", column.table.qualified, column.quoted)
	}
	return table.name.qualified + "." + column.quoted, nil
}

func (from FromClause) compile() (string, tableScope, error) {
	scope := tableScope{dialect: from.base.dialect, tables: make(map[string]scopedTable, 1+len(from.joins))}
	if err := scope.add(from.base, false); err != nil {
		return "", scope, err
	}
	var sql strings.Builder
	sql.WriteString(" FROM " + from.base.qualified)
	for _, join := range from.joins {
		if err := join.appendSQL(&sql, scope); err != nil {
			return "", scope, err
		}
	}
	return sql.String(), scope, nil
}

func (join Join) appendSQL(sql *strings.Builder, scope tableScope) error {
	if err := scope.add(join.table, join.kind == leftJoin); err != nil {
		return err
	}
	if len(join.on) == 0 {
		return fmt.Errorf("orm: join on %s requires an ON condition", join.table.qualified)
	}
	conditions := make([]string, 0, len(join.on))
	for _, condition := range join.on {
		left, err := scope.resolve(condition.left)
		if err != nil {
			return err
		}
		right, err := scope.resolve(condition.right)
		if err != nil {
			return err
		}
		conditions = append(conditions, left+" = "+right)
	}
	sql.WriteString(" " + join.kind + " " + join.table.qualified + " ON " + strings.Join(conditions, " AND "))
	return nil
}
