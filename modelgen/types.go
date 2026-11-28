package modelgen

import (
	"slices"
	"strings"

	"github.com/robryanx/go-typesql"
)

func columnType(dialect typesql.Dialect, col column) string {
	switch dialect {
	case typesql.PostgreSQL:
		if col.dataType == "USER-DEFINED" {
			return ""
		}
		return postgresType(col.detail)
	case typesql.MySQL:
		return mysqlType(col.dataType, col.detail)
	case typesql.SQLite:
		return sqliteType(col.dataType)
	}
	return ""
}

func postgresType(name string) string {
	switch name {
	case "bool":
		return "bool"
	case "int2":
		return "int16"
	case "int4":
		return "int32"
	case "int8":
		return "int64"
	case "float4":
		return "float32"
	case "float8":
		return "float64"
	case "text", "varchar", "bpchar", "name", "uuid", "numeric", "time", "timetz":
		return "string"
	case "bytea", "json", "jsonb":
		return "[]byte"
	case "date", "timestamp", "timestamptz":
		return "time.Time"
	}
	return ""
}

func mysqlType(name, detail string) string {
	var integer string
	switch name {
	case "tinyint":
		integer = "int8"
	case "smallint":
		integer = "int16"
	case "mediumint", "int", "integer":
		integer = "int32"
	case "bigint":
		integer = "int64"
	case "year":
		return "int16"
	case "float":
		return "float32"
	case "double", "real":
		return "float64"
	case "char", "varchar", "tinytext", "text", "mediumtext", "longtext", "enum", "set", "decimal", "numeric", "time":
		return "string"
	case "binary", "varbinary", "tinyblob", "blob", "mediumblob", "longblob", "bit", "json":
		return "[]byte"
	case "date", "datetime", "timestamp":
		return "time.Time"
	default:
		return ""
	}
	if slices.Contains(strings.Fields(detail), "unsigned") {
		return "u" + integer
	}
	return integer
}

func sqliteType(declared string) string {
	name := strings.ToUpper(strings.TrimSpace(declared))
	switch name {
	case "BOOLEAN", "BOOL":
		return "bool"
	case "DATE", "DATETIME", "TIMESTAMP":
		return "string"
	}
	switch {
	case strings.Contains(name, "INT"):
		return "int64"
	case strings.Contains(name, "CHAR"), strings.Contains(name, "CLOB"), strings.Contains(name, "TEXT"):
		return "string"
	case strings.Contains(name, "BLOB"):
		return "[]byte"
	case strings.Contains(name, "REAL"), strings.Contains(name, "FLOA"), strings.Contains(name, "DOUB"):
		return "float64"
	default:
		return "any"
	}
}
