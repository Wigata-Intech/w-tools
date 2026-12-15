# Changelog

All notable changes to `cli`. Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions are per-module tags (`cli/vX.Y.Z`), semver, v0 until proven in production.

## [Unreleased]

## [0.2.2] - 2026-12-15

### Added

- `migrationx`: `DialectPostgres` — transactional DDL, a session-level advisory lock keyed from the history table's name and retried until `LockTimeout`, `$1, $2` placeholders for the engine's own statements, a history table with a `TIMESTAMPTZ` `applied_at`, created under a transaction-level advisory lock on a key of its own, dirty tracking for no-transaction migrations as on mysql, and a scanner that keeps `$$ ... $$` and `$tag$ ... $tag$` bodies unsplit; a failed lock release discards the connection so the session ends; sqlite and mysql behave as before

### Changed

- Go floor raised from 1.26.8 to 1.27.4: govulncheck finds GO-2026-6859 (an HTTP/1 server crash from a `MaxBytesReader` header race in `net/http`) in every Go 1.27 release before 1.27.4

## [0.2.1] - 2026-09-28

### Added

- `migrationx`: `Merge` combines several migration sources (a service's own plus library-owned embedded `fs.FS` sets) into one flat view for `New` — one timeline, one history table; directories and dot-files such as `.gitkeep` at each source's root are skipped, any other file still reaches `New`'s stray-file check, and the same file name in two sources fails with the exported `ErrDuplicateFile`
- Struct binding: `Bind` recurses into untagged exported struct fields as sections, so a sectioned config (`Log`, `HTTP`, `Database`) binds in one call; flag names, env names, and flat config file keys come from the leaf field alone, exactly as for top-level fields, and a name declared in two sections panics like any duplicate — tagged structs, pointers to structs, and `flag.Value`/`encoding.TextUnmarshaler` types stay leaves
- List flags: `FlagSet.StringList`/`StringListVar` and `FlagSet.PrefixList`/`PrefixListVar` (`[]netip.Prefix`), also bindable as `[]string` and `[]netip.Prefix` struct fields — comma-separated, whitespace around entries trimmed, a blank value is the empty list, an empty or malformed entry is rejected (exit 2), prefixes are kept as written (host bits included); `FuzzListFlags` checks both against a mirror oracle

## [0.2.0] - 2026-09-28

### Added

- `migrationx`: `UpTo`/`DownTo` log a warning when the given version matches no migration on the filesystem, instead of silently applying against the nearest bound
- `migrationx`: dirty-state tracking for no-transaction migrations on mysql — the history table's `dirty` column marks a version before its statements run and clears it on success, `Up`/`Down` refuse to rerun while any version is dirty, `Status` reports it inline via `Migration.Dirty` instead of failing, and `New` heals a history table created before this column existed by adding it automatically

### Changed

- `migrationx`: `Migration` gains an `Orphaned` field; `Status` now reports an applied migration whose file is missing from the filesystem with `Orphaned` set instead of failing the call — `Up`, `Down`, and `Version` still fail closed on the same condition
- Minimum Go version raised to 1.26.8 (`go.mod` directive); Go 1.25 and earlier are out of upstream support

### Fixed

- `migrationx`: the mysql migration lock is scoped to `DATABASE()` — two databases on the same MySQL server using the same history table name no longer serialize against each other; a consumer relying on that cross-database serialization gets different locking behavior

## [0.1.0] - 2026-08-14

### Added

- `migrationx` subpackage: SQL migration engine — timestamped up/down files, sha256-verified history table, per-migration transactions with a no-transaction annotation, statement scanner (quotes, comments, regions, mysql backslash and # comments), out-of-order refusal with explicit override, database-side migration locks, concurrent-runner skip protection, cancellation-safe cleanup, audited rollbacks, `Create` scaffolding

- Command tree: `Command` with subcommands, context-first `Run`, dispatch from `os.Args`, exit codes 0/1/2
- Generated help (`-h`/`--help`, `help [command]`) and root-only `version`/`--version`
- `FlagSet` mirroring the stdlib `flag` constructors, with flag inheritance down the tree
- Configuration precedence: flag > environment variable > `*_FILE` indirection > config file > default
- Mechanical env naming with a per-binary prefix derived from the root command's name (`EnvPrefix` override, `NoPrefix` sentinel)
- JSON config file support behind the `Decoder` seam for future format packages
- `Secret` flag marking: masked defaults in help, value-free error messages
- Struct binding: `FlagSet.Bind` declares flags from a config struct's `cli`/`default`/`usage` tags; `FlagSet.Required` and the `required` tag option fail startup (exit 2) when no layer supplies a value; help marks required flags
- `LoadDotEnv`: minimal dotenv loader into the process environment, real environment winning
- Config file keys are validated loosely: keys no visible flag declares are ignored (one file serves every subcommand); setting the config-path flag from the file remains an error
- Examples module: `demo` (every feature on one screen) and `service` (register-based layout — rest, cron, consumer, migrate constructed in their own packages), with `.env.example` and `config.json` samples
- Benchmark suite pricing the boot cost; measured binary-size comparison vs cobra+viper in the README — benchmark and fuzz sections carry device specs, exact commands, and raw output logs
