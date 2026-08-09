// Package schema turns arbitrary CREATE TABLE DDL into a structured model
// by actually executing it against a throwaway in-memory SQLite database
// and reading the result back via PRAGMA introspection — rather than
// hand-rolling a SQL grammar parser. SQLite's own parser is the ground
// truth for whether the DDL is valid, and PRAGMA table_info /
// foreign_key_list report exactly what it understood, composite keys and
// all.
package schema

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

// Column describes one column of an introspected table.
type Column struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	NotNull bool   `json:"not_null"`
	PKOrder int    `json:"-"` // 0 = not part of the primary key, else 1-based position
	InPK    bool   `json:"in_primary_key"`
}

// ForeignKey describes one FK constraint: table.Column references
// RefTable.RefColumn.
type ForeignKey struct {
	Column    string `json:"column"`
	RefTable  string `json:"ref_table"`
	RefColumn string `json:"ref_column"`
}

// Table is the introspected shape of one CREATE TABLE statement.
type Table struct {
	Name        string       `json:"name"`
	Columns     []Column     `json:"columns"`
	PrimaryKey  []string     `json:"primary_key"`
	ForeignKeys []ForeignKey `json:"foreign_keys,omitempty"`
}

// ColumnNames returns t's column names in declaration order.
func (t Table) ColumnNames() []string {
	names := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		names[i] = c.Name
	}
	return names
}

// NonKeyColumns returns t's column names that are not part of the primary
// key, in declaration order — the candidate pool analyze.DetectViolations
// searches for redundant functional dependencies.
func (t Table) NonKeyColumns() []string {
	pk := map[string]bool{}
	for _, k := range t.PrimaryKey {
		pk[k] = true
	}
	var out []string
	for _, c := range t.Columns {
		if !pk[c.Name] {
			out = append(out, c.Name)
		}
	}
	return out
}

// Introspect executes ddl (one or more semicolon-separated CREATE TABLE
// statements) against a fresh in-memory SQLite database and returns the
// resulting schema in declaration order. A syntax error or unsupported
// statement is reported with SQLite's own error message, so a visitor
// pasting broken DDL gets the same diagnostic SQLite itself would give.
func Introspect(ddl string) ([]Table, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open in-memory database: %w", err)
	}
	defer db.Close()

	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	if _, err := db.Exec(ddl); err != nil {
		return nil, fmt.Errorf("invalid DDL: %w", err)
	}

	names, err := tableNames(db)
	if err != nil {
		return nil, err
	}

	tables := make([]Table, 0, len(names))
	for _, name := range names {
		t, err := describeTable(db, name)
		if err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return tables, nil
}

// tableNames returns every user-created table in ddl's CREATE order (SQLite
// exposes this via sqlite_master's implicit rowid order), excluding
// SQLite's own internal sqlite_* tables.
func tableNames(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func describeTable(db *sql.DB, name string) (Table, error) {
	t := Table{Name: name}

	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", quoteIdent(name)))
	if err != nil {
		return t, fmt.Errorf("describe %s: %w", name, err)
	}
	type pkCol struct {
		name  string
		order int
	}
	var pkCols []pkCol
	for rows.Next() {
		var cid, notNull, pk int
		var colName, colType string
		var dflt any
		if err := rows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return t, err
		}
		col := Column{Name: colName, Type: colType, NotNull: notNull != 0, PKOrder: pk, InPK: pk > 0}
		t.Columns = append(t.Columns, col)
		if pk > 0 {
			pkCols = append(pkCols, pkCol{colName, pk})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return t, err
	}

	sort.Slice(pkCols, func(i, j int) bool { return pkCols[i].order < pkCols[j].order })
	for _, c := range pkCols {
		t.PrimaryKey = append(t.PrimaryKey, c.name)
	}

	fkRows, err := db.Query(fmt.Sprintf("PRAGMA foreign_key_list(%s)", quoteIdent(name)))
	if err != nil {
		return t, fmt.Errorf("describe foreign keys of %s: %w", name, err)
	}
	defer fkRows.Close()
	for fkRows.Next() {
		var id, seq int
		var refTable, from, to string
		var onUpdate, onDelete, match string
		if err := fkRows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return t, err
		}
		t.ForeignKeys = append(t.ForeignKeys, ForeignKey{Column: from, RefTable: refTable, RefColumn: to})
	}
	return t, fkRows.Err()
}

// quoteIdent wraps name in double quotes for safe interpolation into a
// PRAGMA statement, which (unlike normal DML) cannot be parameterized.
// PRAGMA table_info/foreign_key_list only ever run against table names
// SQLite itself just reported via sqlite_master, never user-supplied
// strings directly, so this only needs to handle SQL identifier quoting,
// not adversarial input.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
