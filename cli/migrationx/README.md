# migrationx

> Your schema's history as ordered SQL files — applied in transactions, verified by checksum, locked against concurrent deploys.

**Status: v0, released** — ships inside the `cli` module (tagged `cli/vX.Y.Z`). Database drivers never appear here — the engine runs on your `*sql.DB` (sqlite, mysql and postgres dialects).

## TL;DR

```bash
go get github.com/Wigata-Intech/w-tools/cli
```

- Migrations are `<unix-timestamp>_<name>.up.sql` / `.down.sql` pairs, minted by `Create` (timestamps, not sequence numbers — two engineers can't collide on merge), shipped via `embed.FS` or a directory
- Fail-closed on every run: checksum tampering, orphaned history, and late-merged out-of-order migrations all abort; out-of-order applies only with explicit permission
- Concurrent deploys are serialized by a database-side lock, and an already-applied migration is skipped, never re-executed (`-- migrationx:no-transaction` migrations excepted — deploy those serially)
- On mysql and postgres, a no-transaction migration that fails partway leaves its history row `dirty`; `Up`/`Down` refuse to run again until an operator resolves it by hand, `Status` reports it inline via `Migration.Dirty` instead of failing
- Rollbacks are audited: warn-level log lines with version, host, and operator — the database keeps no trace of a down by design
- On postgres, DDL is transactional (a failed migration rolls back whole) and the lock is a session-level advisory lock keyed from the history table's name; `$$ ... $$` and `$tag$ ... $tag$` bodies keep their semicolons without an annotation
- Trigger/procedure bodies keep their semicolons inside `-- migrationx:statement begin` / `end`
- Zero third-party dependencies

## How to use with cli

One call wires the whole `migrate` tree into your command root:

```go
root.Commands = append(root.Commands, migrationx.Command(
	func(ctx context.Context, allowOutOfOrder bool) (*migrationx.Migrator, error) {
		db, err := sql.Open("your-driver", cfg.DSN) // your driver, your DSN
		if err != nil {
			return nil, err
		}
		sub, _ := fs.Sub(migrations, "migrations") // //go:embed migrations/*.sql
		return migrationx.New(db, sub, migrationx.Config{
			Dialect:         migrationx.DialectSQLite,
			AllowOutOfOrder: allowOutOfOrder,
		})
	},
))
```

```text
app migrate create add_users        # scaffold <unix>_add_users.{up,down}.sql
app migrate up                      # apply all pending
app migrate up -one | -to <version>
app migrate up -allow-out-of-order  # accept a late-merged branch
app migrate down                    # roll back the newest; -all | -to <version>
app migrate status                  # ✓ applied, pending, out-of-order
```

## How to use standalone

The engine is plain `database/sql` — no cli required:

```go
m, err := migrationx.New(db, migrationsFS, migrationx.Config{Dialect: migrationx.DialectMySQL})
if err != nil {
	return err // a stray file, bad name, or unparseable SQL aborts here, never at apply time
}
if err := m.Up(ctx); err != nil {
	return err
}
```

`Up`, `UpByOne`, `UpTo`, `Down`, `DownTo`, `Status`, `Version` — every mutating call verifies first (checksums, orphans, ordering) and each migration runs in its own transaction with the history write, commit or rollback as one unit. On mysql, DDL auto-commits mid-migration — single-DDL-statement migrations are the recommended practice there. On postgres, DDL is transactional, so a failing statement rolls the whole migration back.

A `-- migrationx:no-transaction` migration carries that same exposure by design: its statements run outside any transaction, so a failure partway through can leave the schema changed with no history row to show it. On mysql and postgres (where `CREATE INDEX CONCURRENTLY` runs this way) the history table's `dirty` column tracks that case — `Up`/`Down` refuse to run again while any version is dirty, and `Status` surfaces it via `Migration.Dirty` instead of failing. Resolving it is a manual operator step: verify or repair the schema by hand, then either `UPDATE <table> SET dirty = 0 WHERE version = ...` or delete the row if the migration never really landed, before rerunning. On mysql, `New` heals a history table created before this column existed, adding it automatically.

On postgres the history table's `applied_at` is a `TIMESTAMPTZ`, the lock is `pg_try_advisory_lock` retried every 100 ms until `LockTimeout`, and the key is derived from the table name (advisory locks are per database, so two databases never collide). `New` creates the history table under a transaction-level advisory lock on a key of its own, so runners starting at once on an empty database create it once. The lock is held by the database session, so it does not work behind PgBouncer in transaction-pooling mode: run migrations on a direct or session-pooled connection. The scanner reads backslashes literally, as Postgres does with `standard_conforming_strings` on (its default). It does not recognize `E'...'` strings, so a backslash-escaped quote inside one mis-scans: double the quote or use a dollar-quoted string instead. Postgres nests block comments and the scanner does not, so `/* /* */ */` closes at the first `*/`: avoid nested comments.

## Library-owned migrations

A shared library can ship the DDL for its own tables as an embedded `fs.FS`. `Merge` combines it with the service's migrations into one timeline, one history table, ordered by version:

```go
merged, err := migrationx.Merge(appMigrations, somelib.Migrations)
if err != nil {
	return err // a nil source, an unlistable source, or the same file name in two sources
}
m, err := migrationx.New(db, merged, migrationx.Config{Dialect: migrationx.DialectMySQL})
```

From each source's root, directories and dot-files (a `.gitkeep` keeping the `//go:embed` pattern valid) are skipped; every other file passes through, so `New` still rejects a stray or mistyped file such as `100_a.up.sq`. The same file name in two sources fails `Merge` with `ErrDuplicateFile`; the same version under two names fails `New` as it always has. Checksums are computed over each source's own bytes, and `Create` still writes to one directory — the service's.

## What it costs

Fake-driver numbers — the engine's own work with the database costing nothing. Measured on a MacBook Pro — Apple M2 Pro (10 cores), 16 GB RAM, macOS 27.0, go1.26.8.

```bash
cd cli/migrationx && go test -run='^$' -bench=. -benchmem .
```

<details>
<summary>Raw output</summary>

```text
goos: darwin
goarch: arm64
pkg: github.com/Wigata-Intech/w-tools/cli/migrationx
cpu: Apple M2 Pro
BenchmarkParseScript-10    	   31846	     36977 ns/op	   42320 B/op	     509 allocs/op
BenchmarkLoad-10           	    7239	    175905 ns/op	  130221 B/op	    3443 allocs/op
BenchmarkUpTen-10          	   25144	     46353 ns/op	   40046 B/op	     562 allocs/op
PASS
ok  	github.com/Wigata-Intech/w-tools/cli/migrationx	4.637s
```

</details>

| Measure | Result |
| ------- | ------ |
| Scanning a 100-statement file (`BenchmarkParseScript`) | ~36 µs |
| Loading + checksumming 100 migration pairs (`BenchmarkLoad`) | ~176 µs |
| Applying ten migrations — transactions, probes, history (`BenchmarkUpTen`) | ~47 µs of engine overhead |

Migrations run once per deploy; real cost is your SQL, not the engine. Fuzzing covers the two own-parsers — the statement scanner (mirror-oracle invariants) and the filename parser (round-trip invariants):

<details>
<summary>Fuzzing — commands and raw output</summary>

```text
$ go test -run='^$' -fuzz=FuzzParseScript -fuzztime=10s .
$ go test -run='^$' -fuzz=FuzzParseFilename -fuzztime=10s .
```

</details>


The full story — module overview, precedence, entrypoints: the [cli README](../README.md).
