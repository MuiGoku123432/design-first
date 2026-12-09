# Runtime and persistence

## Which runtime should Stage 1 adopt?

### Takeaway

Use CPython 3.14 for the reference slice. Keep one distribution and one internal package with records, validation and policy, Git access, and CLI modules. Use strict UTF-8 JSON records and Markdown prose where needed, and call system Git with argument lists and explicit object revisions. A compiled Go release is the clearest alternative if distributing to users without an interpreter becomes a binding requirement.

### Cited Findings

- CPython 3.14 and 3.15 are in bugfix support, with end of life scheduled for October 2030 and 2031 respectively. CPython 3.13 is in security support through October 2029. The coordinator observed Python 3.14.10 locally. [CPython supported versions](https://devguide.python.org/versions/#supported-versions)
- PyPA documents console script entries in `pyproject.toml`. Astral documents that `uv --locked` fails when the lockfile is out of date and `--frozen` skips lockfile freshness checking. [PyPA executable scripts](https://packaging.python.org/en/latest/guides/writing-pyproject-toml/#creating-executable-scripts) [uv locking and syncing](https://docs.astral.sh/uv/concepts/projects/sync/#automatic-lock-and-sync)
- Node lists 22, 24, and 26 as LTS. `npm ci` requires an existing lock, fails on a lock/manifest mismatch, and leaves dependency manifests alone. `node:sqlite` was added in 22.5, became available without an experimental flag in 22.13 while still experimental, and became release-candidate in the 24 line as of 24.15.0. The 26 docs likewise flag SQLite as a release candidate. [Node release table](https://nodejs.org/en/about/previous-releases) [npm ci](https://docs.npmjs.com/cli/v11/commands/npm-ci/#description) [Node 24 SQLite](https://nodejs.org/docs/latest-v24.x/api/sqlite.html#sqlite) [Node 26 SQLite](https://nodejs.org/api/sqlite.html#sqlite)
- Go 1.27 is the newest major in the release history and 1.26 is also supported under its two-major policy. The module tool hashes downloaded module content and checks against known hashes. Go's standard library offers the generic SQL interface and requires an external database driver. [Go releases](https://go.dev/doc/devel/release#policy) [Module authentication](https://go.dev/ref/mod#authenticating) [Go SQL package](https://pkg.go.dev/database/sql#pkg-overview)
- JSON canonicalization, if needed for signed semantic content, requires agreeing on exact serialization rules across implementations. JCS specifies I-JSON constraints and deterministic property sorting. [RFC 8785](https://www.rfc-editor.org/rfc/rfc8785.html)

### Inferences

- CPython 3.14 covers the initial file/Git workflow with standard library argument parsing, JSON, cryptographic hashes, subprocesses, and test fixtures. A project-specific schema validator or one pinned JSON Schema dependency can be chosen explicitly. Avoid hand-rolling a general schema engine. Reject duplicate JSON keys and nonfinite numbers at parse time. For first-slice approval digests, hash exact Git content through a versioned, unambiguous manifest over sorted paths, modes, and content digests. This avoids semantic canonicalization dependencies while making formatting-only edits require review by design.
- Use a normal framework packaging lock if runtime/build dependencies warrant it. Separately, use the consuming project's design manifest to pin the expected verifier and contract versions. Record the exact verifier/toolchain used by clean-clone acceptance. The clean offline acceptance run can use a previously provisioned interpreter and tooling.
- Node is plausible if maintainers prioritize TypeScript or npm distribution. Go can produce a platform-specific executable for lower installer friction, with Go-toolchain CI, release targets and a future SQLite driver selection as costs. Either remains a viable alternative if maintainer staffing or packaging targets dictate it.

### Gaps

- No repository convention mandates a runtime. Supported target OS and actual maintainer preferences remain to be confirmed. No cross-platform distributions were built during kickoff.

## Which local persistence is appropriate?

### Takeaway

Use Git for Stage 1 canonical records and deterministic output. Stage 2 can add one SQLite file on a supported local filesystem outside the disposable index, with explicit transactions and crash recovery. Start with rollback journaling and add WAL if measured contention warrants it.

### Cited Findings

- SQLite permits simultaneous read transactions and only one simultaneous write transaction. `BEGIN IMMEDIATE` can fail with `SQLITE_BUSY` if another writer holds the database. [SQLite transaction behavior](https://sqlite.org/lang_transaction.html#read_transactions_versus_write_transactions)
- WAL supports reader/writer concurrency, requires the same host, can still return busy, and does not provide one atomic transaction spanning attached database files. SQLite documents a rare multi-connection WAL-reset corruption bug fixed in 3.51.3 and later, with backports in 3.44.6 and 3.50.7. [WAL overview](https://sqlite.org/wal.html#overview) [WAL-reset bug](https://sqlite.org/wal.html#the_wal_reset_bug)
- CPython's `sqlite3` is optional and exposes the linked runtime's SQLite version. FTS5 availability depends on SQLite build configuration or loading an extension. SQLite documents different power-loss guarantees by journal and synchronous settings. [CPython 3.14 sqlite3](https://docs.python.org/3.14/library/sqlite3.html#sqlite3.sqlite_version) [FTS5 builds](https://sqlite.org/fts5.html#compiling_and_using_fts5) [SQLite synchronous setting](https://sqlite.org/pragma.html#pragma_synchronous)

### Inferences

- Keep runtime state, immutable Git authority, and the rebuildable cache in distinct locations. Put transition and outbox writes in one short transaction and define bounded busy retries. Use durable unique operation IDs, conditional Git ref updates, and fenced job completion. Resume by detecting whether the intended Git update already occurred, retrying only from its expected ref, and surfacing conflicting state. SQLite and Git have separate commit boundaries.
- Gate WAL on the actually linked engine and a known fixed version or explicit backport. Verify behavior on supported filesystems using multi-process fixtures before promising concurrency. FTS5 and graph projections are later optimizations and should be evaluated against deterministic revision-scoped Git traversal.
- In Stage 2, inject interruption before the Git mutation, after the Git update but before marking the operation complete in SQLite, and after committing the transition/outbox but before acknowledgement. Verify a single effective transition, idempotent redelivery, stale lease rejection, and preserved canonical records. Specify and separately test power-loss guarantees if they are required.

### Gaps

- No local SQLite process, concurrent writer tests, network mounts, FTS5 probe, or failure-injection experiments were run. Engine version, filesystem behavior, and real workload contention still need validation in the supported runtime distribution.
