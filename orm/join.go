package orm

import (
	"fmt"
	"slices"
	"strings"

	"github.com/robryanx/go-typesql"
)

// Relation identifies an aliased table in a SELECT statement.
type Relation struct {
	table tableName
	alias string
}

// As gives the table an alias scoped to a SELECT statement. Use distinct
// aliases to reference the same table more than once.
func (t *Table[R]) As(alias string) Relation {
	return Relation{table: t.name, alias: alias}
}

// ColumnRef is a typed reference to a column in an aliased relation.
type ColumnRef[V any] struct {
	ref columnRef
}

type columnRef struct {
	relation Relation
	quoted   string
}

// At qualifies a column with a relation from its table. Select reports an
// error if the relation belongs to a different table.
func (c Column[R, V]) At(relation Relation) ColumnRef[V] {
	if c.table == nil || c.table.name != relation.table {
		return ColumnRef[V]{}
	}
	return ColumnRef[V]{ref: columnRef{relation: relation, quoted: c.quoted}}
}

// Nullable gives a reference a pointer value type without changing its SQL.
// Use it to scan a non-nullable column from the right side of a LEFT JOIN or
// to compare a non-nullable column with a nullable column in OnEqual.
func Nullable[V any](column ColumnRef[V]) ColumnRef[*V] {
	return ColumnRef[*V]{ref: column.ref}
}

// JoinCondition is a column comparison in a join's ON clause.
type JoinCondition struct {
	left, right columnRef
}

// OnEqual compares two column references of the same Go value type.
func OnEqual[V any](left, right ColumnRef[V]) JoinCondition {
	return JoinCondition{left: left.ref, right: right.ref}
}

// Join adds a relation and its ON conditions to a FROM clause.
type Join struct {
	kind     string
	relation Relation
	on       []JoinCondition
}

// InnerJoin adds rows that match all of the supplied conditions.
func InnerJoin(relation Relation, on ...JoinCondition) Join {
	return Join{kind: "INNER JOIN", relation: relation, on: slices.Clone(on)}
}

// LeftJoin preserves rows on the left when the right side has no match.
func LeftJoin(relation Relation, on ...JoinCondition) Join {
	return Join{kind: "LEFT JOIN", relation: relation, on: slices.Clone(on)}
}

// FromClause describes the relations in a SELECT statement.
type FromClause struct {
	base  Relation
	joins []Join
}

// From starts with a base relation and optionally adds joins in order.
func From(base Relation, joins ...Join) FromClause {
	return FromClause{base: base, joins: slices.Clone(joins)}
}

type relationScope struct {
	dialect typesql.Dialect
	aliases map[string]Relation
}

func (s relationScope) add(relation Relation) (string, error) {
	if relation.table.qualified == "" || !validIdentifier(relation.alias) {
		return "", fmt.Errorf("orm: invalid relation alias %q or missing table", relation.alias)
	}
	if relation.table.dialect != s.dialect {
		return "", fmt.Errorf("orm: relation %q uses dialect %q, expected %q", relation.alias, relation.table.dialect, s.dialect)
	}
	if _, exists := s.aliases[relation.alias]; exists {
		return "", fmt.Errorf("orm: duplicate relation alias %q", relation.alias)
	}
	s.aliases[relation.alias] = relation
	return relation.table.qualified + " AS " + quoteIdentifier(s.dialect, relation.alias), nil
}

func (s relationScope) resolve(column columnRef) (string, error) {
	if column.quoted == "" {
		return "", fmt.Errorf("orm: column reference requires a column from its relation")
	}
	if s.aliases[column.relation.alias] != column.relation {
		return "", fmt.Errorf("orm: column reference uses relation %q outside the current scope", column.relation.alias)
	}
	return quoteIdentifier(s.dialect, column.relation.alias) + "." + column.quoted, nil
}

func (from FromClause) compile() (string, relationScope, error) {
	scope := relationScope{dialect: from.base.table.dialect, aliases: make(map[string]Relation, 1+len(from.joins))}
	base, err := scope.add(from.base)
	if err != nil {
		return "", scope, err
	}
	var sql strings.Builder
	sql.WriteString(" FROM " + base)
	for _, join := range from.joins {
		if err := join.appendSQL(&sql, scope); err != nil {
			return "", scope, err
		}
	}
	return sql.String(), scope, nil
}

func (join Join) appendSQL(sql *strings.Builder, scope relationScope) error {
	relation, err := scope.add(join.relation)
	if err != nil {
		return err
	}
	if len(join.on) == 0 {
		return fmt.Errorf("orm: join on %q requires an ON condition", join.relation.alias)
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
	sql.WriteString(" " + join.kind + " " + relation + " ON " + strings.Join(conditions, " AND "))
	return nil
}
