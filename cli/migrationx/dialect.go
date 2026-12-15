package migrationx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"database/sql/driver"
)

var (
	errLockTimeout = errors.New("migrationx: could not acquire the migration lock")
	errLockNotHeld = errors.New("migrationx: the migration lock was not held at release")
)

// dialectOps is the seam between the engine and one database's way of
// doing DDL, locking, and transactions. Three implementations, all
// internal: a bring-your-own-dialect surface is speculative until asked
// for.
type dialectOps interface {
	createTable(ctx context.Context, conn *sql.Conn, table string) error
	lock(ctx context.Context, conn *sql.Conn, table string, timeout time.Duration) error
	unlock(ctx context.Context, conn *sql.Conn, table string) error
	begin(ctx context.Context, conn *sql.Conn) (txOps, error)
	backslashEscapes() bool
	dollarQuotes() bool
	formatTime(t time.Time) string
	rebind(query string) string
}

// txOps is one migration's transaction. commit and rollback receive an
// uncancellable context: cleanup must reach the database even when the
// deploy's signal context has already fired.
type txOps interface {
	exec(ctx context.Context, query string, args ...any) error
	has(ctx context.Context, query string, version int64) (bool, error)
	commit(ctx context.Context) error
	rollback(ctx context.Context) error
}

//nolint:ireturn // the seam exists to return one of three dialect shapes
func dialectFor(d Dialect) (dialectOps, error) {
	switch d {
	case DialectSQLite:
		return sqliteDialect{}, nil
	case DialectMySQL:
		return mysqlDialect{}, nil
	case DialectPostgres:
		return postgresDialect{}, nil
	default:
		return nil, fmt.Errorf("migrationx: %w: %d", errBadDialect, d)
	}
}

var errBadDialect = errors.New("Config.Dialect must be DialectSQLite, DialectMySQL or DialectPostgres")

// sqliteDialect: transactional DDL, single-writer file locking. The
// migration lock is the write transaction itself — BEGIN IMMEDIATE takes
// the file's write lock up front, and busy_timeout bounds the wait.
// Transactions run as raw statements on the pinned connection because
// database/sql offers no way to request an IMMEDIATE transaction.
type sqliteDialect struct{}

func (sqliteDialect) createTable(ctx context.Context, conn *sql.Conn, table string) error {
	_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+table+` (
	version    INTEGER PRIMARY KEY,
	name       TEXT NOT NULL,
	checksum   TEXT NOT NULL,
	applied_at TEXT NOT NULL
)`)
	return err
}

func (sqliteDialect) lock(ctx context.Context, conn *sql.Conn, _ string, timeout time.Duration) error {
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", timeout.Milliseconds())); err != nil {
		return fmt.Errorf("migrationx: %w", err)
	}
	return nil
}

func (sqliteDialect) unlock(context.Context, *sql.Conn, string) error { return nil }

//nolint:ireturn // the seam exists to return one of two tx shapes
func (sqliteDialect) begin(ctx context.Context, conn *sql.Conn) (txOps, error) {
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %w", errLockTimeout, err)
	}
	return rawTx{conn: conn}, nil
}

func (sqliteDialect) backslashEscapes() bool { return false }

func (sqliteDialect) dollarQuotes() bool { return false }

func (sqliteDialect) rebind(query string) string { return query }

func (sqliteDialect) formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// rawTx drives a transaction with literal BEGIN/COMMIT/ROLLBACK on a
// pinned connection.
type rawTx struct {
	conn *sql.Conn
}

func (t rawTx) exec(ctx context.Context, query string, args ...any) error {
	_, err := t.conn.ExecContext(ctx, query, args...)
	return err
}

func (t rawTx) has(ctx context.Context, query string, version int64) (bool, error) {
	return versionExists(ctx, t.conn, query, version)
}

func (t rawTx) commit(ctx context.Context) error {
	_, err := t.conn.ExecContext(ctx, "COMMIT")
	return err
}

// rollback must not leave an open IMMEDIATE transaction on a connection
// headed back to the consumer's pool: if ROLLBACK cannot be delivered,
// the connection is poisoned so the pool discards it.
func (t rawTx) rollback(ctx context.Context) error {
	if _, err := t.conn.ExecContext(ctx, "ROLLBACK"); err != nil {
		_ = t.conn.Raw(func(any) error { return driver.ErrBadConn })
		return err
	}
	return nil
}

// mysqlDialect: GET_LOCK serializes concurrent runners. DDL implicitly
// commits mid-transaction, so a tx-path migration with more than one DDL
// statement can half-apply on a later statement's failure with no
// history row to show it — single-DDL-statement migrations are the
// recommended practice there; this dialect does not track that case. A
// no-transaction migration carries the same exposure by design, and for
// that case the dirty column tracks the partial state and refuses the
// next run until an operator resolves it.
type mysqlDialect struct{}

func (mysqlDialect) createTable(ctx context.Context, conn *sql.Conn, table string) error {
	_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+table+` (
	version    BIGINT PRIMARY KEY,
	name       VARCHAR(255) NOT NULL,
	checksum   CHAR(64) NOT NULL,
	applied_at DATETIME NOT NULL,
	dirty      TINYINT(1) NOT NULL DEFAULT 0
)`)
	return err
}

// lockName scopes the advisory lock to DATABASE(): two databases on the
// same MySQL server using the same table name must not collide. The
// dialect already assumes one implicit default database per connection
// (table names are never schema-qualified elsewhere), so reusing that
// same assumption here needs no new Config field. MySQL caps user-level
// lock names at 64 characters (errors above that on >=5.7.5), and
// DATABASE() plus ':migrationx:' plus the table name can exceed it in
// the worst case — a documented limit, not a regression, and the
// failure is a loud error rather than a silent wrong lock.
const lockName = "CONCAT(DATABASE(), ':migrationx:', ?)"

func (mysqlDialect) lock(ctx context.Context, conn *sql.Conn, table string, timeout time.Duration) error {
	var got sql.NullInt64
	row := conn.QueryRowContext(ctx, "SELECT GET_LOCK("+lockName+", ?)", table, int64(timeout.Seconds()))
	if err := row.Scan(&got); err != nil {
		return fmt.Errorf("migrationx: acquiring lock: %w", err)
	}
	if !got.Valid || got.Int64 != 1 {
		return errLockTimeout
	}
	return nil
}

func (mysqlDialect) unlock(ctx context.Context, conn *sql.Conn, table string) error {
	_, err := conn.ExecContext(ctx, "SELECT RELEASE_LOCK("+lockName+")", table)
	return err
}

//nolint:ireturn // the seam exists to return one of two tx shapes
func (mysqlDialect) begin(ctx context.Context, conn *sql.Conn) (txOps, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return sqlTx{tx: tx}, nil
}

func (mysqlDialect) backslashEscapes() bool { return true }

func (mysqlDialect) dollarQuotes() bool { return false }

func (mysqlDialect) rebind(query string) string { return query }

func (mysqlDialect) formatTime(t time.Time) string { return t.UTC().Format(time.DateTime) }

// postgresDialect: transactional DDL, so a migration and its history row
// commit as one unit. A session-level advisory lock, keyed from the
// history table's name, serializes concurrent runners.
type postgresDialect struct{}

// createTable holds a transaction-level advisory lock while it creates the
// history table, so concurrent callers of New create it once. The key is
// its own, not the run lock's: New never waits behind a running migration.
func (postgresDialect) createTable(ctx context.Context, conn *sql.Conn, table string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", lockKey(table+" create")); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS `+table+` (
	version    BIGINT PRIMARY KEY,
	name       VARCHAR(255) NOT NULL,
	checksum   CHAR(64) NOT NULL,
	applied_at TIMESTAMPTZ NOT NULL,
	dirty      SMALLINT NOT NULL DEFAULT 0
)`); err != nil {
		return err
	}
	return tx.Commit()
}

// lockRetry is the pause between advisory-lock attempts.
const lockRetry = 100 * time.Millisecond

// lockKey derives the advisory-lock key from the history table's name.
func lockKey(table string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("migrationx:" + table))
	return int64(h.Sum64()) // #nosec G115 -- the key only needs to be a stable bigint
}

// lock retries pg_try_advisory_lock every lockRetry until the timeout. A
// failed attempt discards the connection, so a lock it may have taken
// ends with the server session.
func (postgresDialect) lock(ctx context.Context, conn *sql.Conn, table string, timeout time.Duration) error {
	key := lockKey(table)
	expire := time.NewTimer(timeout)
	defer expire.Stop()
	retry := time.NewTicker(lockRetry)
	defer retry.Stop()
	for {
		var got bool
		if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", key).Scan(&got); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			return fmt.Errorf("migrationx: acquiring lock: %w", err)
		}
		if got {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("migrationx: acquiring lock: %w", ctx.Err())
		case <-expire.C:
			return errLockTimeout
		case <-retry.C:
		}
	}
}

// unlock releases the advisory lock. A failed release discards the
// connection, so the lock ends with the server session; a release of a
// lock the session does not hold returns errLockNotHeld.
func (postgresDialect) unlock(ctx context.Context, conn *sql.Conn, table string) error {
	var released bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_advisory_unlock($1)", lockKey(table)).Scan(&released); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		return err
	}
	if !released {
		return errLockNotHeld
	}
	return nil
}

//nolint:ireturn // the seam exists to return one of two tx shapes
func (postgresDialect) begin(ctx context.Context, conn *sql.Conn) (txOps, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return sqlTx{tx: tx}, nil
}

// backslashEscapes is false: Postgres reads backslashes literally in
// ordinary strings while standard_conforming_strings is on, its default.
func (postgresDialect) backslashEscapes() bool { return false }

func (postgresDialect) dollarQuotes() bool { return true }

func (postgresDialect) formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// rebind numbers each ? as $1, $2, ... in the engine's own statements.
func (postgresDialect) rebind(query string) string {
	var b strings.Builder
	n := 0
	for i := range len(query) {
		if query[i] != '?' {
			b.WriteByte(query[i])
			continue
		}
		n++
		b.WriteByte('$')
		b.WriteString(strconv.Itoa(n))
	}
	return b.String()
}

// sqlTx wraps the standard database/sql transaction.
type sqlTx struct {
	tx *sql.Tx
}

func (t sqlTx) has(ctx context.Context, query string, version int64) (bool, error) {
	var one int64
	err := t.tx.QueryRowContext(ctx, query, version).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// probeQuery is the history-row probe in ? placeholders.
func probeQuery(table string) string {
	return "SELECT 1 FROM " + table + " WHERE version = ?" // #nosec G202 -- table is validated [A-Za-z0-9_]+ at New
}

// versionExists is the shared row probe for raw connections.
func versionExists(ctx context.Context, conn *sql.Conn, query string, version int64) (bool, error) {
	var one int64
	err := conn.QueryRowContext(ctx, query, version).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (t sqlTx) exec(ctx context.Context, query string, args ...any) error {
	_, err := t.tx.ExecContext(ctx, query, args...)
	return err
}

func (t sqlTx) commit(context.Context) error   { return t.tx.Commit() }
func (t sqlTx) rollback(context.Context) error { return t.tx.Rollback() }

// dirtyOps is the optional dialect capability for a no-transaction
// migration whose statements run with no transaction boundary: a failed
// multi-statement script can leave the database partially changed with
// no history row to show it. mysqlDialect and postgresDialect implement
// it; sqliteDialect does not.
type dirtyOps interface {
	// ensureDirtyColumn adds the dirty column to a history table created
	// before this column existed, so every other dirtyOps method can
	// assume its presence. New calls it once, after createTable and
	// before any migration runs.
	ensureDirtyColumn(ctx context.Context, conn *sql.Conn, table string) error

	// markDirty inserts the history row for version with dirty set,
	// before a no-transaction up migration's statements run.
	markDirty(ctx context.Context, conn *sql.Conn, table string, version int64, name, checksum, appliedAt string) error

	// setDirty flips the dirty flag on version's existing history row:
	// true before a no-transaction down migration's statements run,
	// false once an up migration's statements have succeeded.
	setDirty(ctx context.Context, conn *sql.Conn, table string, version int64, dirty bool) error

	// dirtyVersions reports every version left dirty by a previous run.
	dirtyVersions(ctx context.Context, conn *sql.Conn, table string) ([]int64, error)
}

func (mysqlDialect) ensureDirtyColumn(ctx context.Context, conn *sql.Conn, table string) error {
	var one int64
	err := conn.QueryRowContext(ctx,
		"SELECT 1 FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = 'dirty'",
		table).Scan(&one)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = conn.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN dirty TINYINT(1) NOT NULL DEFAULT 0") // #nosec G202 -- table is validated [A-Za-z0-9_]+ at New
	return err
}

func (d mysqlDialect) markDirty(ctx context.Context, conn *sql.Conn, table string, version int64, name, checksum, appliedAt string) error {
	return markDirtyRow(ctx, conn, d.rebind, table, version, name, checksum, appliedAt)
}

func (d mysqlDialect) setDirty(ctx context.Context, conn *sql.Conn, table string, version int64, dirty bool) error {
	return setDirtyFlag(ctx, conn, d.rebind, table, version, dirty)
}

func (mysqlDialect) dirtyVersions(ctx context.Context, conn *sql.Conn, table string) ([]int64, error) {
	return readDirtyVersions(ctx, conn, table)
}

// ensureDirtyColumn has nothing to heal: the postgres history table is
// created with the dirty column.
func (postgresDialect) ensureDirtyColumn(context.Context, *sql.Conn, string) error { return nil }

func (d postgresDialect) markDirty(ctx context.Context, conn *sql.Conn, table string, version int64, name, checksum, appliedAt string) error {
	return markDirtyRow(ctx, conn, d.rebind, table, version, name, checksum, appliedAt)
}

func (d postgresDialect) setDirty(ctx context.Context, conn *sql.Conn, table string, version int64, dirty bool) error {
	return setDirtyFlag(ctx, conn, d.rebind, table, version, dirty)
}

func (postgresDialect) dirtyVersions(ctx context.Context, conn *sql.Conn, table string) ([]int64, error) {
	return readDirtyVersions(ctx, conn, table)
}

// markDirtyRow inserts version's history row with dirty set, its
// placeholders numbered by rebind.
func markDirtyRow(ctx context.Context, conn *sql.Conn, rebind func(string) string, table string, version int64, name, checksum, appliedAt string) error {
	insert := "INSERT INTO " + table + " (version, name, checksum, applied_at, dirty) VALUES (?, ?, ?, ?, 1)" // #nosec G202 -- table is validated [A-Za-z0-9_]+ at New
	_, err := conn.ExecContext(ctx, rebind(insert), version, name, checksum, appliedAt)
	return err
}

// setDirtyFlag sets version's dirty flag, its placeholders numbered by
// rebind.
func setDirtyFlag(ctx context.Context, conn *sql.Conn, rebind func(string) string, table string, version int64, dirty bool) error {
	value := 0
	if dirty {
		value = 1
	}
	_, err := conn.ExecContext(ctx, rebind("UPDATE "+table+" SET dirty = ? WHERE version = ?"), value, version) // #nosec G202 -- table is validated [A-Za-z0-9_]+ at New
	return err
}

// readDirtyVersions reports every version whose dirty flag is set.
func readDirtyVersions(ctx context.Context, conn *sql.Conn, table string) ([]int64, error) {
	rows, err := conn.QueryContext(ctx, "SELECT version FROM "+table+" WHERE dirty = 1") // #nosec G202 -- table is validated [A-Za-z0-9_]+ at New
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []int64
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		out = append(out, version)
	}
	return out, rows.Err()
}
