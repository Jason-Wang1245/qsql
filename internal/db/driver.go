// Package db defines the database-agnostic contract the UI talks to.
// Each concrete database lives in its own sub-package and registers itself.
package db

import (
	"context"
	"time"
)

// ConnConfig holds everything needed to open a connection.
type ConnConfig struct {
	ID       string `json:"id"`
	Driver   string `json:"driver"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"-"`
	Database string `json:"database"`
	SSLMode  string `json:"sslMode"`
}

// Driver is a database backend.
type Driver interface {
	Name() string
	DefaultPort() int
	SSLModes() []string
	ParseURL(url string) (ConnConfig, error)
	Open(ctx context.Context, c ConnConfig) (Conn, error)
}

// Conn is an open database session.
type Conn interface {
	Schema(ctx context.Context) ([]Schema, error)
	// Query runs a single statement. Cancelling ctx cancels the query.
	Query(ctx context.Context, sql string) (*Result, error)
	// Preview returns the SQL Apply would run, for display.
	Preview(src TableRef, changes []Change) []string
	// Apply runs the changes against src in a single transaction.
	Apply(ctx context.Context, src TableRef, changes []Change) error
	Dialect() Dialect
	Close()
}

// Dialect describes SQL-language details used by the editor and helpers.
type Dialect interface {
	QuoteIdent(name string) string
	Keywords() []string
	LexerName() string
	DefaultSchema() string
	// AcceptsEmptyString reports whether '' is a valid value for a column of
	// type typ (true for text-like types). Where it isn't, an empty cell edit
	// is treated as NULL.
	AcceptsEmptyString(typ string) bool
}

type Schema struct {
	Name   string
	Tables []Table
}

type Table struct {
	Schema  string
	Name    string
	Kind    string // "table", "view", ...
	Columns []Column
}

type Column struct {
	Name     string
	Type     string
	PK       bool
	Nullable bool
	// Origin is the underlying table column name for result columns that map
	// directly to a table column (may differ from Name when aliased).
	Origin string
}

// TableRef identifies a table that a result came from.
type TableRef struct {
	Schema string
	Name   string
}

// Value is a cell value: nil means SQL NULL, otherwise its text form.
type Value = *string

// Str makes a non-NULL Value.
func Str(s string) Value { return &s }

type Result struct {
	Columns      []Column
	Rows         [][]Value
	Truncated    bool
	RowsAffected int64
	Tag          string
	Duration     time.Duration
	HasRows      bool // statement returned a row set (even if empty)

	// Source is non-nil only when rows can be edited: all columns come from a
	// single table and its primary key columns are present.
	Source      *TableRef
	PKIdx       []int  // indexes into Columns of the PK columns
	ReadOnlyWhy string // reason when Source is nil
}

type ChangeKind int

const (
	ChangeUpdate ChangeKind = iota
	ChangeDelete
)

// Change is one staged edit to a row identified by its primary key.
type Change struct {
	Kind     ChangeKind
	PKCols   []Column
	PKVals   []Value
	Col      Column // for updates
	NewValue Value  // for updates; nil = NULL
}

// MaxRows caps how many rows a query result keeps in memory.
const MaxRows = 1000
