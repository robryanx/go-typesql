// Package typesqltest provides a database/sql mock for tests of typesql queries
// and commands. It uses Testify to match and verify expectations at test cleanup.
package typesqltest

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"sync"
	"testing"

	testify "github.com/stretchr/testify/mock"
)

// Mock owns a test database and its SQL expectations.
type Mock struct {
	t  testing.TB
	db *sql.DB

	calls    testify.Mock
	mu       sync.Mutex
	previous *testify.Call
}

// New opens a mock database and registers cleanup for the database and any
// unmet expectations. Create a separate mock for each parallel test.
func New(t testing.TB) *Mock {
	mock := &Mock{t: t}
	mock.calls.Test(callReporter{t})
	mock.db = sql.OpenDB(mockDriver{mock: mock})
	t.Cleanup(func() {
		if err := mock.db.Close(); err != nil {
			t.Error(err)
		}
		mock.calls.AssertExpectations(t)
	})
	return mock
}

// DB returns the database to pass to typesql.New or call directly.
func (m *Mock) DB() *sql.DB { return m.db }

// QueryExpectation configures the response to an expected query.
type QueryExpectation struct {
	mock *Mock
	call *testify.Call
}

// ExpectQuery expects literal SQL and the supplied driver arguments in order.
// Configure its response with ReturnsRows or ReturnsError before executing it.
func (m *Mock) ExpectQuery(statement string, args ...any) QueryExpectation {
	m.t.Helper()
	return QueryExpectation{mock: m, call: m.expect("Query", statement, args)}
}

// ExpectTypedQuery binds a typed query at setup time and registers its SQL
// and arguments with ExpectQuery. It works with handwritten and ORM queries.
func (m *Mock) ExpectTypedQuery[P any](query interface {
	Bind(P) (string, []any, error)
}, params P) QueryExpectation {
	m.t.Helper()
	statement, args, err := query.Bind(params)
	if err != nil {
		m.t.Fatalf("typesqltest: binding expected query: %v", err)
	}
	return m.ExpectQuery(statement, args...)
}

// OnQuery registers a Testify expectation for a literal SQL statement. Match
// positional arguments as driver values and named arguments as sql.NamedArg.
// Use the call returned by ReturnsRows or ReturnsError to configure counts and order.
func (m *Mock) OnQuery(statement string, args ...any) QueryExpectation {
	return QueryExpectation{mock: m, call: m.on("Query", statement, args)}
}

// ReturnsRows returns the supplied rows using the given column order. With no
// rows, a query returns an empty result set.
func (e QueryExpectation) ReturnsRows(columns []string, rows ...[]any) *testify.Call {
	e.mock.t.Helper()
	values := make([][]driver.Value, len(rows))
	for i, row := range rows {
		if len(row) != len(columns) {
			e.mock.t.Fatalf("typesqltest: row %d has %d values for %d columns", i+1, len(row), len(columns))
		}
		values[i] = make([]driver.Value, len(row))
		for j, value := range row {
			values[i][j] = e.mock.driverValue(value)
		}
	}
	return e.call.Return(response{columns: slices.Clone(columns), rows: values})
}

// ReturnsError makes the expected query return err.
func (e QueryExpectation) ReturnsError(err error) *testify.Call {
	e.mock.t.Helper()
	return e.mock.returnsError(e.call, err)
}

// ExecExpectation configures the response to an expected command.
type ExecExpectation struct {
	mock *Mock
	call *testify.Call
}

// ExpectExec expects literal SQL and the supplied driver arguments in order.
// Configure its response with ReturnsResult or ReturnsError before executing it.
func (m *Mock) ExpectExec(statement string, args ...any) ExecExpectation {
	m.t.Helper()
	return ExecExpectation{mock: m, call: m.expect("Exec", statement, args)}
}

// OnExec registers a Testify expectation for a literal SQL command. Arguments
// match as in OnQuery. Configure counts and order on the returned Testify call.
func (m *Mock) OnExec(statement string, args ...any) ExecExpectation {
	return ExecExpectation{mock: m, call: m.on("Exec", statement, args)}
}

// ReturnsResult makes the expected command report the given ID and row count.
func (e ExecExpectation) ReturnsResult(lastInsertID, rowsAffected int64) *testify.Call {
	return e.call.Return(response{result: execResult{lastInsertID, rowsAffected}})
}

// ReturnsError makes the expected command return err.
func (e ExecExpectation) ReturnsError(err error) *testify.Call {
	e.mock.t.Helper()
	return e.mock.returnsError(e.call, err)
}

type response struct {
	columns []string
	rows    [][]driver.Value
	result  driver.Result
	err     error
}

func (m *Mock) expect(operation, statement string, args []any) *testify.Call {
	m.t.Helper()
	expected := make([]any, len(args))
	for i, arg := range args {
		value := m.expectedValue(arg)
		// Match exact values even when a bound string is Testify's wildcard.
		expected[i] = testify.MatchedBy(func(actual any) bool { return reflect.DeepEqual(value, actual) })
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	call := m.on(operation, statement, expected).Once()
	if m.previous != nil {
		call.NotBefore(m.previous)
	}
	m.previous = call
	return call
}

// A distinct type keeps SQL literal even when it equals Testify's wildcard.
type statementText string

func (m *Mock) on(operation, statement string, args []any) *testify.Call {
	return m.calls.On(operation, append([]any{statementText(statement)}, args...)...)
}

func (m *Mock) expectedValue(value any) any {
	m.t.Helper()
	if named, ok := value.(sql.NamedArg); ok {
		value = m.driverValue(named.Value)
		if named.Name != "" {
			return sql.Named(named.Name, value)
		}
		return value
	}
	return m.driverValue(value)
}

func (m *Mock) driverValue(value any) driver.Value {
	m.t.Helper()
	converted, err := driver.DefaultParameterConverter.ConvertValue(value)
	if err != nil {
		m.t.Fatalf("typesqltest: converting %T to a driver value: %v", value, err)
	}
	if bytes, ok := converted.([]byte); ok {
		return slices.Clone(bytes)
	}
	return converted
}

func (m *Mock) returnsError(call *testify.Call, err error) *testify.Call {
	m.t.Helper()
	if err == nil {
		m.t.Fatal("typesqltest: ReturnsError requires a non-nil error")
	}
	return call.Return(response{err: err})
}

type callFailure string

// Testify normally stops the goroutine on a mismatch. Turn its failure into a
// driver error so database/sql can release the connection before the test ends.
type callReporter struct{ testify.TestingT }

func (callReporter) Errorf(format string, args ...any) {
	panic(callFailure(fmt.Sprintf(format, args...)))
}

func (m *Mock) take(operation, statement string, args []driver.NamedValue) (result response, err error) {
	m.t.Helper()
	defer func() {
		if failure := recover(); failure != nil {
			message, ok := failure.(callFailure)
			if !ok {
				panic(failure)
			}
			err = errors.New(string(message))
			m.t.Error(err)
		}
	}()
	actual := make([]any, len(args)+1)
	actual[0] = statementText(statement)
	for i, arg := range args {
		actual[i+1] = arg.Value
		if arg.Name != "" {
			actual[i+1] = sql.Named(arg.Name, arg.Value)
		}
	}
	returned := m.calls.MethodCalled(operation, actual...)
	if len(returned) == 1 {
		if result, ok := returned[0].(response); ok {
			return result, result.err
		}
	}
	err = fmt.Errorf("typesqltest: configure a response for %s %q with ReturnsRows, ReturnsResult, or ReturnsError", operation, statement)
	m.t.Error(err)
	return response{}, err
}

type mockDriver struct{ mock *Mock }

func (d mockDriver) Driver() driver.Driver                        { return d }
func (d mockDriver) Open(string) (driver.Conn, error)             { return mockConn{d.mock}, nil }
func (d mockDriver) Connect(context.Context) (driver.Conn, error) { return d.Open("") }

type mockConn struct{ mock *Mock }

func (mockConn) Close() error { return nil }

func (mockConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("typesqltest: prepared statements are unsupported")
}

func (mockConn) Begin() (driver.Tx, error) {
	return nil, errors.New("typesqltest: transactions are unsupported")
}

func (c mockConn) QueryContext(ctx context.Context, statement string, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := c.mock.take("Query", statement, args)
	if err != nil {
		return nil, err
	}
	return &queryRows{columns: result.columns, rows: result.rows}, nil
}

func (c mockConn) ExecContext(ctx context.Context, statement string, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := c.mock.take("Exec", statement, args)
	return result.result, err
}

type queryRows struct {
	columns []string
	rows    [][]driver.Value
}

func (r *queryRows) Columns() []string { return r.columns }
func (*queryRows) Close() error        { return nil }

func (r *queryRows) Next(dest []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

type execResult struct{ id, count int64 }

func (r execResult) LastInsertId() (int64, error) { return r.id, nil }
func (r execResult) RowsAffected() (int64, error) { return r.count, nil }
