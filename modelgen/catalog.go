package modelgen

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/robryanx/go-typesql"
)

// Queryer is implemented by *sql.DB, *sql.Conn, and *sql.Tx.
type Queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type column struct {
	name     string
	dataType string
	detail   string
	nullable bool
}

const postgresColumns = `
SELECT column_name, data_type, udt_name, is_nullable = 'YES'
FROM information_schema.columns
WHERE table_name = $1 AND table_schema = COALESCE(NULLIF($2, ''), current_schema())
ORDER BY ordinal_position`

const mysqlColumns = `
SELECT column_name, data_type, column_type, is_nullable = 'YES'
FROM information_schema.columns
WHERE CAST(table_name AS BINARY) = CAST(? AS BINARY)
  AND CAST(table_schema AS BINARY) = CAST(COALESCE(NULLIF(?, ''), DATABASE()) AS BINARY)
ORDER BY ordinal_position`

// An ordinary SQLite primary key can contain NULL. A rowid alias has no
// separate primary key index, unlike a column declared INTEGER PRIMARY KEY DESC.
const sqliteColumns = `
SELECT c.name, c.type, '',
       c."notnull" = 0 AND NOT (c.pk > 0 AND (
           t.wr = 1 OR t.strict = 1 OR (
               t.type = 'table' AND upper(c.type) = 'INTEGER' AND NOT EXISTS (
                   SELECT 1 FROM pragma_index_list(?1, ?2) WHERE origin = 'pk'
               )
           )
       ))
FROM pragma_table_xinfo(?1, ?2) AS c
JOIN pragma_table_list(?1) AS t ON t.schema = ?2 COLLATE NOCASE
WHERE c.hidden <> 1
ORDER BY c.cid`

func (table Table) schema(dialect typesql.Dialect) string {
	if table.Schema == "" && dialect == typesql.SQLite {
		return "main"
	}
	return table.Schema
}

func readColumns(ctx context.Context, db Queryer, dialect typesql.Dialect, table Table) ([]column, error) {
	var statement string
	switch dialect {
	case typesql.PostgreSQL:
		statement = postgresColumns
	case typesql.MySQL:
		statement = mysqlColumns
	case typesql.SQLite:
		statement = sqliteColumns
	default:
		return nil, fmt.Errorf("unsupported dialect %q", dialect)
	}

	rows, err := db.QueryContext(ctx, statement, table.Name, table.schema(dialect))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []column
	for rows.Next() {
		var col column
		if err := rows.Scan(&col.name, &col.dataType, &col.detail, &col.nullable); err != nil {
			return nil, err
		}
		columns = append(columns, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("no visible columns found")
	}
	return columns, nil
}
