// Package typesql runs typed, handwritten SQL queries through database/sql.
package typesql

import (
	"context"
	"database/sql"
	"errors"
)

var errMissingStatement = errors.New("typesql: no SQL statement")

// DBTX is the part of database/sql used by Client. *sql.DB, *sql.Tx, and
// *sql.Conn implement it.
type DBTX interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// Client runs queries and commands against a database, transaction, or connection.
type Client struct {
	db DBTX
}

// New wraps db. The caller manages its lifetime.
func New(db DBTX) *Client {
	return &Client{db: db}
}

// With returns a client that uses db, typically a transaction.
func (*Client) With(db DBTX) *Client {
	return New(db)
}

// Query is a statement that binds parameters of type P and returns rows of type R.
// Construct it with NewQuery, NewQueryFunc, or NewQueryWithRowMapping.
type Query[P, R any] struct {
	command Command[P]
	build   func(P) (string, []any)
	mapRow  func(*R) ([]any, func())
}

// NewQuery defines a native SQL statement, its parameters, and its scan destinations.
// bind returns arguments in driver order. It may be nil for a query with
// no parameters, typically with P set to struct{}. destinations returns writable
// pointers in SELECT column order. Both functions may be called concurrently
// when the query is reused by multiple goroutines.
func NewQuery[P, R any](statement string, bind func(P) []any, destinations func(*R) []any) Query[P, R] {
	return Query[P, R]{command: NewCommand(statement, bind), mapRow: scanDestinations(destinations)}
}

// NewQueryFunc defines a query whose SQL and arguments depend on its parameters.
// build returns a native SQL statement and arguments in driver order.
// destinations returns writable pointers in SELECT column order. Both functions
// may be called concurrently when the query is reused by multiple goroutines.
func NewQueryFunc[P, R any](build func(P) (string, []any), destinations func(*R) []any) Query[P, R] {
	return NewQueryWithRowMapping(build, scanDestinations(destinations))
}

// NewQueryWithRowMapping defines a query whose row mapping returns scan
// destinations and an optional function to finish filling the row. The client
// runs that function after a successful scan. Build and mapRow may be called
// concurrently when multiple goroutines execute the query.
func NewQueryWithRowMapping[P, R any](build func(P) (string, []any), mapRow func(*R) ([]any, func())) Query[P, R] {
	return Query[P, R]{build: build, mapRow: mapRow}
}

func scanDestinations[R any](destinations func(*R) []any) func(*R) ([]any, func()) {
	if destinations == nil {
		return nil
	}
	return func(row *R) ([]any, func()) { return destinations(row), nil }
}

func (q Query[P, R]) validate() error {
	if q.build == nil && q.command.statement == "" {
		return errMissingStatement
	}
	if q.mapRow == nil {
		return errors.New("typesql: missing query destinations")
	}
	return nil
}

// Bind returns the SQL statement and arguments that execution uses for params.
func (q Query[P, R]) Bind(params P) (string, []any, error) {
	if q.build != nil {
		statement, args := q.build(params)
		if statement == "" {
			return "", nil, errMissingStatement
		}
		return statement, args, nil
	}
	if q.command.statement == "" {
		return "", nil, errMissingStatement
	}
	return q.command.statement, q.command.arguments(params), nil
}

// Command is a statement that binds parameters of type P and returns a sql.Result.
// Construct it with NewCommand.
type Command[P any] struct {
	statement string
	bind      func(P) []any
}

// NewCommand defines a native SQL statement and its parameters for a command with no result rows.
// bind returns arguments in driver order. It may be nil for a command with
// no parameters, typically with P set to struct{}. It may be called concurrently
// when the command is reused by multiple goroutines.
func NewCommand[P any](statement string, bind func(P) []any) Command[P] {
	return Command[P]{statement: statement, bind: bind}
}

func (cmd Command[P]) arguments(params P) []any {
	if cmd.bind == nil {
		return nil
	}
	return cmd.bind(params)
}

// One returns the first row or sql.ErrNoRows if the result is empty.
func (c *Client) One[P, R any](ctx context.Context, query Query[P, R], params P) (R, error) {
	var result R
	if err := query.validate(); err != nil {
		return result, err
	}
	destinations, finish := query.mapRow(&result)
	statement, args, err := query.Bind(params)
	if err == nil {
		err = c.db.QueryRowContext(ctx, statement, args...).Scan(destinations...)
	}
	if err != nil {
		var zero R
		return zero, err
	}
	if finish != nil {
		finish()
	}
	return result, nil
}

// Many returns all rows in the first result set. It returns a nil slice when
// there are no rows or when an error occurs.
func (c *Client) Many[P, R any](ctx context.Context, query Query[P, R], params P) ([]R, error) {
	if err := query.validate(); err != nil {
		return nil, err
	}
	statement, args, err := query.Bind(params)
	if err != nil {
		return nil, err
	}
	rows, err := c.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []R
	for rows.Next() {
		var result R
		destinations, finish := query.mapRow(&result)
		if err := rows.Scan(destinations...); err != nil {
			return nil, err
		}
		if finish != nil {
			finish()
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return results, nil
}

// Exec runs a command and returns the driver's sql.Result.
func (c *Client) Exec[P any](ctx context.Context, cmd Command[P], params P) (sql.Result, error) {
	if cmd.statement == "" {
		return nil, errMissingStatement
	}
	return c.db.ExecContext(ctx, cmd.statement, cmd.arguments(params)...)
}
