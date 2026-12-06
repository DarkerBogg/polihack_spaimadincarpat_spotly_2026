// Package db opens the MariaDB connection pools and provides a transaction
// helper and typed checks for the MariaDB errors the services care about.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql" // registers the "mysql" driver and exposes MySQLError

	"receiptreviews/internal/config"
)

// DB holds the primary pool (all writes, and reads that must see the latest
// data) and an optional replica pool for public, cacheable reads. When no
// replica is configured, Replica is the same pool as Primary.
type DB struct {
	Primary *sql.DB
	Replica *sql.DB
}

// Open connects both pools and verifies the primary is reachable.
func Open(ctx context.Context, cfg config.Database) (*DB, error) {
	primary, err := openPool(cfg.DSN, cfg)
	if err != nil {
		return nil, fmt.Errorf("primary: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := primary.PingContext(pingCtx); err != nil {
		primary.Close()
		return nil, fmt.Errorf("primary ping: %w", err)
	}
	d := &DB{Primary: primary, Replica: primary}
	if cfg.ReplicaDSN != "" {
		replica, err := openPool(cfg.ReplicaDSN, cfg)
		if err != nil {
			primary.Close()
			return nil, fmt.Errorf("replica: %w", err)
		}
		d.Replica = replica
	}
	return d, nil
}

// Close closes both pools.
func (d *DB) Close() error {
	err := d.Primary.Close()
	if d.Replica != d.Primary {
		err = errors.Join(err, d.Replica.Close())
	}
	return err
}

// openPool creates one pool with the given limits.
func openPool(dsn string, cfg config.Database) (*sql.DB, error) {
	pool, err := sql.Open("mysql", NormalizeDSN(dsn))
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(cfg.MaxOpenConns)
	pool.SetMaxIdleConns(cfg.MaxIdleConns)
	pool.SetConnMaxLifetime(cfg.ConnMaxLifetime.Duration)
	return pool, nil
}

// requiredParams are forced onto every DSN:
//   - parseTime/loc: DATETIME columns become time.Time in UTC
//   - time_zone: the session runs in UTC, so CURRENT_DATE and NOW() inside
//     the views and defaults mean UTC regardless of the server's OS setting
//   - charset: full Unicode (emoji in reviews)
//   - clientFoundRows: UPDATE reports rows *matched*, not rows *changed*, so
//     "0 rows" reliably means "not found / not yours"
//   - interpolateParams=false: real server-side prepared statements
var requiredParams = map[string]string{
	"parseTime":         "true",
	"loc":               "UTC",
	"time_zone":         "'+00:00'",
	"charset":           "utf8mb4",
	"clientFoundRows":   "true",
	"interpolateParams": "false",
}

// NormalizeDSN appends any required parameter the DSN does not already set.
func NormalizeDSN(dsn string) string {
	base, query, _ := strings.Cut(dsn, "?")
	vals, err := url.ParseQuery(query)
	if err != nil {
		vals = url.Values{}
	}
	for k, v := range requiredParams {
		vals.Set(k, v) // always enforce; these are not optional for correctness
	}
	return base + "?" + vals.Encode()
}

// Tx runs fn inside a transaction on the primary pool. It commits when fn
// returns nil and rolls back otherwise. Deadlocks and lock-wait timeouts,
// which are normal under heavy concurrency, are retried up to three times
// with a short backoff, so fn must be safe to run again (it always is when it
// only touches the database through tx).
func (d *DB) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	const attempts = 3
	var err error
	for i := 0; i < attempts; i++ {
		err = d.runTx(ctx, fn)
		if err == nil || !isRetryable(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(i+1) * 25 * time.Millisecond):
		}
	}
	return err
}

// runTx is one attempt of Tx.
func (d *DB) runTx(ctx context.Context, fn func(tx *sql.Tx) error) (err error) {
	tx, err := d.Primary.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p) // re-panic after cleanup; the HTTP recoverer logs it
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// MariaDB error numbers used by the services.
const (
	errDupEntry        = 1062 // UNIQUE violation
	errLockWait        = 1205 // lock wait timeout
	errDeadlock        = 1213 // deadlock, transaction rolled back
	errFKParent        = 1452 // FK: referenced row missing
	errSignal          = 1644 // SIGNAL from a trigger (e.g. receipt not verified)
	errCheckConstraint = 4025 // MariaDB CHECK violation
)

// code returns the MariaDB error number, or 0 for other errors.
func code(err error) uint16 {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number
	}
	return 0
}

func isRetryable(err error) bool { c := code(err); return c == errDeadlock || c == errLockWait }

// IsDuplicate reports a UNIQUE constraint violation.
func IsDuplicate(err error) bool { return code(err) == errDupEntry }

// DuplicateKey returns the name of the violated unique key (e.g. "username",
// "uq_receipt"), or "" if err is not a duplicate-key error.
func DuplicateKey(err error) string {
	var me *mysql.MySQLError
	if !errors.As(err, &me) || me.Number != errDupEntry {
		return ""
	}
	// Message format: Duplicate entry 'x' for key 'name' (MariaDB may prefix
	// the table: 'users.username').
	i := strings.LastIndex(me.Message, "for key '")
	if i < 0 {
		return ""
	}
	key := strings.TrimSuffix(me.Message[i+len("for key '"):], "'")
	if j := strings.LastIndex(key, "."); j >= 0 {
		key = key[j+1:]
	}
	return key
}

// IsTriggerSignal reports an error raised by SIGNAL in a trigger.
func IsTriggerSignal(err error) bool { return code(err) == errSignal }

// IsCheckViolation reports a CHECK constraint violation.
func IsCheckViolation(err error) bool { return code(err) == errCheckConstraint }

// IsForeignKeyMissing reports an insert referencing a row that does not exist.
func IsForeignKeyMissing(err error) bool { return code(err) == errFKParent }

// WithAdvisoryLock runs fn only if this process obtains the named MariaDB
// advisory lock without waiting. Background jobs use it so that, with many
// servers running, exactly one performs each job. The lock lives on a single
// dedicated connection and is released when fn returns.
func (d *DB) WithAdvisoryLock(ctx context.Context, name string, fn func(ctx context.Context) error) (ran bool, err error) {
	conn, err := d.Primary.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Close()
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 0)", name).Scan(&got); err != nil {
		return false, err
	}
	if !got.Valid || got.Int64 != 1 {
		return false, nil // another server holds it
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", name) //nolint:errcheck
	return true, fn(ctx)
}
