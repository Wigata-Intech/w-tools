# Roadmap

Where each package is and where it's going. ✅ delivered · 🚧 agreed and in progress · 💡 candidate, not committed. History of what actually shipped lives in each module's `CHANGELOG.md`. Module sections are alphabetical; Future packages always sits last.

## cli

Shipped as `cli/v0.1.0`, 2026-08-14, `migrationx` included; `cli/v0.2.0` and `cli/v0.2.1` 2026-09-28; `cli/v0.2.2` 2026-12-15.

| Status | Item |
| ------ | ---- |
| ✅ | Stdlib-only command/flag/env framework for service entrypoints: command tree, precedence chain, struct binding, generated help — shipped as `cli/v0.1.0` |
| ✅ | `cli/migrationx` — SQL migrations on `database/sql` + `embed`: timestamp-versioned files with checksums and a migration lock; drivers stay consumer-side; shipped in `cli/v0.1.0` — engine, scanner, locks, migrate command |
| ✅ | `migrationx` hardening from the v0.1.0 review: orphaned migrations reported inline by `Status` (`Migration.Orphaned`), `UpTo`/`DownTo` warn on unknown targets, mysql lock scoped to `DATABASE()`, dirty-state tracking for no-transaction mysql migrations (`Migration.Dirty`, auto-healed history column) — shipped in `cli/v0.2.0` |
| ✅ | Sectioned configs and list flags: `Bind` recurses into untagged struct sections (leaf-named flags, flat config keys), `StringList`/`PrefixList` (`[]string`, `[]netip.Prefix`) as flags and bindable fields; `migrationx.Merge` joins library-owned embedded migrations into the service's timeline — requested by the first production consumer, shipped in `cli/v0.2.1` |
| ✅ | `migrationx` on Postgres: `DialectPostgres` with transactional DDL, a session advisory migration lock (a failed release discards the connection), the history table created under its own lock, dirty-state tracking for no-transaction migrations, and dollar-quoted bodies kept whole by the scanner — requested by the first production consumer's move to Postgres, shipped in `cli/v0.2.2` |
| 💡 | Live config reload — *proposed, not approved*: would supersede the design's deliberate omissions; shape if accepted is SIGHUP-triggered re-resolution with an `OnReload` callback, never file watching |

## httpx

Design approved 2026-08-11; landing in phases, each a reviewed PR.

| Status | Item |
| ------ | ---- |
| ✅ | Server with production timeouts + graceful shutdown; route groups over `ServeMux`; every method incl. RFC 10008 `QUERY` — merged via #5 |
| ✅ | JSON respond/bind with RFC 9457 `application/problem+json` errors, swappable via `ErrorWriter` — merged via #5 |
| ✅ | `ErrorMap` — register domain-error → `Problem` mappings once at startup; handlers respond with one line |
| ✅ | Middleware: `RealIP`, `RequestID`, `Trace` (W3C traceparent), `Recover`, `Logger` (buffer-pooled, opt-in body capture) — fuzzers on the two wire-input parsers |
| ✅ | Gate middleware: `CORS` (Fetch-spec preflights, boot-time misconfig panic) and `RateLimit` (bounded-memory token bucket, pluggable `Limiter`) |
| ✅ | BFF rendering: structural `Renderer` interface — templ native, `html/template` adapter — plus the examples module (REST, BFF, and the CI-asserted redaction proof). **On probation**: templ ships its own `templ.Handler`, so `Render`/`Renderer` must earn their keep in the first real WiPays BFF page or be deleted before `v1.0.0` — v0 semantics make removal cheap now, impossible later |
| ✅ | Outbound client: tuned pooling, mandatory timeout, circuit-breaker hook, traceparent propagation, and opt-in redaction-inheriting request/response logging |
| ✅ | `x/circuitbreaker`: three-state breaker implementing the client's `Breaker` hook — experimental, own module, CI-proven fail-fast via the examples' breaker demo |
| ✅ | Idempotency-Key middleware (server) — key-value `Store` interface mapping 1:1 to Redis commands (bounded `MemoryStore` in-package), response capture/replay with configurable duplicate policy, key prefix, payload-mismatch 422, everything fails closed — shipped in `httpx/v0.1.2`. Idempotency-aware client retries stay a later, separate item |
| ✅ | Consumer-driven hardening: `Problem.Extensions` with `ErrorMap.Enrich`/`RespondRequest` (a request ID in every error body), `Config.ErrorWriter` for ServeMux's own 404/405, request-ID validation (`StrictRequestID`), `SecureHeaders`, and `BodyLimit` — requested by the first production consumer, shipped in `httpx/v0.2.1` |
| ✅ | `Recover` names the matched route pattern and `RecoverConfig.OmitPath` keeps a secret-bearing path (a payment-link token) out of the panic record — requested by the first production consumer, shipped in `httpx/v0.2.2` |
| ✅ | `IdempotencyConfig.Scope` — per-tenant idempotency keys, so two tenants sending one key never share a record — requested by the first production consumer, shipped in `httpx/v0.2.3` |
| ✅ | `Problem.Header` (`WWW-Authenticate`, `Retry-After` on a problem) and `ErrorMap.Unmapped` (log the cause behind a bare 500) — requested by the first production consumer, shipped in `httpx/v0.2.4` |
| ✅ | Idempotency hardening: `IdempotencyConfig.ValidKey` (default 1–255 visible ASCII bytes) and replay of handler-set headers only (a duplicate keeps its own request ID) — requested by the first production consumer's compliance review, shipped in `httpx/v0.2.5` |
| ✅ | Outbound client: `client.Config.CheckRedirect` (answer a redirect as is, so credentials never follow `Location`) and idle connections per host scaled with GOMAXPROCS (`max(100, 32 × GOMAXPROCS)`) — requested by the first production consumer's move of its service-to-service calls onto `httpx/client`, shipped in `httpx/v0.2.6` |
| 💡 | `Debug` convenience constructor — the internal pprof server the README recipe builds by hand, if the recipe proves too repetitive across services |
| 💡 | Distributed rate limiting: a store-backed `Limiter` (Redis), likely under `x/` |
| 💡 | Distributed circuit breaking — *uncertain on purpose*: the seam already exists (any Redis-backed implementation of `client.Breaker` plugs in today), and per-instance breaking is usually the correct semantic; if cluster coordination is ever proven necessary, the shape is local breakers sharing observations asynchronously and deciding locally — never a network hop inside `Allow` |
| 💡 | `x/websocket` — RFC 6455 implementation, its own design when its turn comes |

## logger

| Status | Item |
| ------ | ---- |
| ✅ | slog wrapper: JSON-first, base fields (`env`, `version`, `app`, `protocol`), levels incl. `PANIC` |
| ✅ | Key-based redaction and masking at any depth — structs, maps, groups, LogValuers — fail-closed |
| ✅ | `Wrap` for adopting only the redaction layer over an existing handler |
| ✅ | `ctx` parameter on every log method (reserved for enrichment) |
| ✅ | 100% test coverage, race-clean, all-linters-on, govulncheck-clean |
| ✅ | Internal benchmarks — no-rules path measured at parity with raw slog, zero allocations |
| ✅ | Fuzzing: mask invariants and full-pipeline redaction, 10M+ executions clean |
| 🚧 | First production adoption in a Wigata InTech service — gates `v1.0.0` |
| ✅ | Automatic enrichment from `ctx` — request id, trace id, real IP on every line via the `ContextAttrs` extractor func, off by default, call-site keys win (the sibling-dependency law: logger takes extractor funcs, never middleware's ctx keys; companion `middleware.RealIPFrom` in `httpx/v0.1.2`) — shipped in `logger/v0.1.3` |
| 💡 | Comparative benchmarks vs zap, zerolog, logrus — README material, after the API freezes |
| 💡 | Async/buffered slog handler — take log emission off the request path in one place instead of per-middleware goroutines |
| 💡 | Call-site / stack trace support (`AddSource`, stack attr on `Error`/`Panic`) — shaped by real WiPays usage |

## x/hasher

Design approved 2026-08-18 (allowlist pair `x/hasher` → `golang.org/x/crypto` granted with it); shipped as `x/hasher/v0.1.0` same day.

| Status | Item |
| ------ | ---- |
| ✅ | argon2id hashing on the RFC 9106 / OWASP profile: PHC-encoded self-describing hashes, constant-time verify with parameters from the stored string, bounds-checked verification, typed errors |
| ✅ | `NeedsRehash` + opt-in bcrypt legacy verification (`Config.Legacy`) — credential stores migrate login by login |
| ✅ | First consumer: golang-boilerplate register/login with the bcrypt strangler loop — proven live end to end |

## x/sshx

Design approved 2026-08-14; shipped as `x/sshx/v0.1.0` 2026-08-15 (persistent SSH connection management; first consumer is `kay`). Carries the repo's one dependency exception: `golang.org/x/crypto`, allowlisted for `x/` modules by maintainer decision.

| Status | Item |
| ------ | ---- |
| ✅ | Core client: ctx-first `Dial` with staged typed errors, `Output`/`CombinedOutput` (output survives failure), deadline-guarded `Ping`, keepalive |
| ✅ | Fail-closed host-key policies: strict `KnownHosts`, `TOFU` with caller confirmation (single prompt under concurrent first contact), explicit `InsecureAcceptAny` |
| ✅ | `Pool`/`Managed`: self-healing per-host connections, jittered exponential backoff, pool-wide dial cap, non-blocking `ErrNotReady`, `OnStateChange` |
| ✅ | Stream-based sessions: `Shell` with optional PTY and live `Resize` — the library never touches the local terminal |
| ✅ | `keys` subpackage: parse / load with passphrase callback / generate (Ed25519 default, RSA ≥ 2048); fuzzers on the parse and comment round-trip invariants |
| ✅ | `IsAuthFailure` — the one audited auth classifier, so consumers never substring-match dial errors (fed back from the first adoption); shipped in `v0.1.1` |
| 💡 | ssh-agent auth (`SSH_AUTH_SOCK`) — additive once a real consumer asks |
| 💡 | Jump/bastion hosts — needs its own design pass |

## Future packages

Each starts with its own RFC or design doc; 💡 means candidate, not commitment. Rows alphabetical.

| Status | Item |
| ------ | ---- |
| 💡 | `dbx` — `database/sql` ergonomics (tx helpers, timeouts, scanning); never imports a driver, tested against sqlite/mysql via the examples module |
| ✅ | Go 1.27 compatibility pass — the gate is green under go1.27.1 (CI `stable`). Floors moved to 1.26.8 across every module in the 2026-09-28 train, demanded by `golang.org/x/crypto` v0.56.0+ (GO-2026-6354/6355 reachable from `x/sshx`); floor bumps otherwise stay demand-driven, since a floor excludes every consumer below it |
| ✅ | Floors moved to 1.27.4 across every module on 2026-11-11, demanded by GO-2026-6859 (`net/http`, fixed in go1.27.4); ships with each module's next release (`httpx/v0.2.3` first) |
| 🚧 | `health` — protocol-agnostic named-check registry (per-resource reports, cached parallel probes) with stdlib `net/http` handlers for `/livez`, `/readyz`, `/healthz` — all three first-class, the last serving uptime monitors and non-Kubernetes deployments; `SetReady(false)` is the zero-downtime drain lever; no httpx import in either direction; design drafted 2026-08-15, awaiting approval |
| 💡 | `tomlx` / `yamlx` — config-format decoders plugging into `cli`'s decoder seam (TOML feasible; YAML only ever as a strict subset under `x/`) |
| 💡 | `x/token` — JWT on stdlib crypto only; security-sensitive, so `x/` and heavy hardening if attempted |
| 🚧 | `x/workerpool` — bounded-worker primitive: blocking `Submit` / non-blocking `TrySubmit` backpressure, panic isolation, ctx-bounded graceful drain; incubates against the boilerplate `consumer` command; design half-approved 2026-08-18 — capacity-split and task-data questions resolving before build |
