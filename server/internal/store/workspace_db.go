package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/orbipin/orbipin/server/internal/billing"
)

// workspaceDB is an immutable view of the pool. Empty scope is reserved for
// legacy, single-workspace SQLite files. No PostgreSQL operation may run on a
// pooled connection without first binding its transaction to a workspace.
type workspaceDB struct {
	pool         *sql.DB
	scope        string
	widgetPolicy billing.WidgetPolicy
}

type transaction struct {
	*sql.Tx
	db workspaceDB
}

func (db workspaceDB) key(columns string) string {
	if db.scope != "" {
		return "workspace_id," + columns
	}
	return columns
}

// Queries are static SQL templates. '?' is reserved exclusively for parameters.
// Values always go through the driver's bind protocol, never through this code.
func (db workspaceDB) bind(q string) string {
	if db.scope == "" || !strings.Contains(q, "?") {
		return q
	}
	var b strings.Builder
	for i := 1; ; i++ {
		head, tail, found := strings.Cut(q, "?")
		b.WriteString(head)
		if !found {
			return b.String()
		}
		b.WriteByte('$')
		b.WriteString(strconv.Itoa(i))
		q = tail
	}
}

// Only writers lock the account. This preserves the read-check-write semantics
// of the original store without serializing unrelated tenants. Transaction-local
// settings disappear on both commit and rollback, including after driver errors.
func (db workspaceDB) begin(write bool) (*transaction, error) {
	return db.beginContext(context.Background(), write)
}

func (db workspaceDB) beginContext(ctx context.Context, write bool) (*transaction, error) {
	var opts *sql.TxOptions
	if db.scope != "" && !write {
		// Readers may assemble one response from several queries. Bind the
		// workspace and all subsequent reads to the same committed snapshot.
		opts = &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}
	}
	tx, err := db.pool.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	if db.scope != "" {
		query := "SELECT set_config('orbipin.workspace', workspace_id, true) FROM accounts WHERE workspace_id=$1"
		if write {
			query += " FOR NO KEY UPDATE"
		}
		var scope string
		if err := tx.QueryRowContext(ctx, query, db.scope).Scan(&scope); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return &transaction{tx, db}, nil
}

func (db workspaceDB) Begin() (*transaction, error) { return db.begin(true) }

func (tx *transaction) Exec(q string, args ...any) (sql.Result, error) {
	return tx.Tx.Exec(tx.db.bind(q), args...)
}

func (tx *transaction) Query(q string, args ...any) (*sql.Rows, error) {
	return tx.Tx.Query(tx.db.bind(q), args...)
}

func (tx *transaction) QueryRow(q string, args ...any) rowScanner {
	return tx.Tx.QueryRow(tx.db.bind(q), args...)
}

func (db workspaceDB) Exec(q string, args ...any) (sql.Result, error) {
	if db.scope == "" {
		return db.pool.Exec(q, args...)
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(q, args...)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

type scanRow func(...any) error

func (scan scanRow) Scan(dest ...any) error { return scan(dest...) }

func (db workspaceDB) QueryRow(q string, args ...any) rowScanner {
	if db.scope == "" {
		return db.pool.QueryRow(q, args...)
	}
	return scanRow(func(dest ...any) error {
		tx, err := db.begin(false)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		return tx.QueryRow(q, args...).Scan(dest...)
	})
}

type resultRows struct {
	*sql.Rows
	read *transaction
}

func (r *resultRows) Close() error {
	err := r.Rows.Close()
	if r.read != nil {
		r.read.Rollback()
	}
	return err
}

// Release the transaction on exhaustion as well as on an early Close. Some
// callers fetch another result set before their deferred Close is reached.
func (r *resultRows) Next() bool {
	if r.Rows.Next() {
		return true
	}
	r.Close()
	return false
}

func (db workspaceDB) Query(q string, args ...any) (*resultRows, error) {
	if db.scope == "" {
		r, err := db.pool.Query(q, args...)
		if err != nil {
			return nil, err
		}
		return &resultRows{Rows: r}, nil
	}
	tx, err := db.begin(false)
	if err != nil {
		return nil, err
	}
	r, err := tx.Query(q, args...)
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return &resultRows{Rows: r, read: tx}, nil
}
