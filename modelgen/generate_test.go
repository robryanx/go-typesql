package modelgen_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"strings"
	"testing"

	"github.com/robryanx/go-typesql"
	"github.com/robryanx/go-typesql/modelgen"
)

func TestGenerateColumnHandles(t *testing.T) {
	db := sql.OpenDB(catalogDriver{})
	t.Cleanup(func() { db.Close() })
	options := modelgen.Options{
		Dialect: typesql.PostgreSQL,
		Package: "store",
		Tables:  []modelgen.Table{{Name: "events", Struct: "Event", Schema: "audit"}},
	}
	legacy, err := modelgen.Generate(t.Context(), db, options)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), "EventColumns") {
		t.Fatal("generated handles without opting in")
	}

	options.ColumnHandles = true
	source, err := modelgen.Generate(t.Context(), db, options)
	if err != nil {
		t.Fatal(err)
	}
	formatted := strings.Join(strings.Fields(string(source)), " ")
	for _, fragment := range []string{
		"type Event struct { ID int64 `db:\"id\"` OccurredAt *time.Time",
		`type EventColumns struct { ID orm.Column[Event, int64] OccurredAt orm.Column[Event, *time.Time] }`,
		`func NewEventColumns() EventColumns`,
		`orm.NewTable[Event](typesql.Dialect("postgresql"), "audit", "events")`,
		`func(row *Event) **time.Time { return &row.OccurredAt }`,
	} {
		if !strings.Contains(formatted, fragment) {
			t.Errorf("generated source is missing %q\n%s", fragment, source)
		}
	}
}

type catalogDriver struct{}

func (catalogDriver) Driver() driver.Driver { return catalogDriver{} }

func (catalogDriver) Connect(context.Context) (driver.Conn, error) { return catalogConn{}, nil }

func (catalogDriver) Open(string) (driver.Conn, error) { return catalogConn{}, nil }

type catalogConn struct{ driver.Conn }

func (catalogConn) Close() error { return nil }

func (catalogConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &catalogRows{
		{"id", "bigint", "int8", false},
		{"occurred_at", "timestamp with time zone", "timestamptz", true},
	}, nil
}

type catalogRows [][]driver.Value

func (*catalogRows) Columns() []string { return []string{"name", "type", "detail", "nullable"} }

func (*catalogRows) Close() error { return nil }

func (rows *catalogRows) Next(dest []driver.Value) error {
	if len(*rows) == 0 {
		return io.EOF
	}
	copy(dest, (*rows)[0])
	*rows = (*rows)[1:]
	return nil
}
