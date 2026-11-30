# Data Plane Foundation — Phase 1 storage spine (blueprint 30 Nov 2026)

> Authoritative record for `internal/dataplane` as delivered in the run
> addressing Actions run 46416764430. Source of requirements: the attached
> engineering blueprint "DATA PLANE + CO-OP AI" (30 Nov 2026, baseline
> `ba05f99`). This document describes ONLY what is implemented in this
> repository at HEAD — it does not claim ingest, search, analytics or
> collaboration exist yet.

## What this package is

`internal/dataplane` is the Phase-1 foundation of the company-data plane:
the content-addressed object store and the catalog ports the SQL-backed
store will implement. It is library code — nothing constructs it at
runtime yet, so there is no config flag, no API surface, no UI and no
behavioral change for any existing user workflow.

## The two layers

1. **Content-addressed object store** (`objectstore.go`). Rules enforced
   in code, each covered by a contract test:
   - Bytes are hashed (SHA-256) while they stream to disk through a
     fixed 128 KiB buffer; no whole-file read into memory ever happens.
   - The write lands in a `0600` temporary file inside the scope
     directory, is fsynced, re-read and verified, then atomically renamed
     to the digest-derived path. A canceled, over-limit or mismatching
     put leaves the store byte-identical (no partial object, no temp
     residue) — tests `TestObjectStoreCapIsFailClosed`,
     `TestObjectStoreCancelLeavesNoTrace`, `TestObjectStoreVerifyDetectsTampering`.
   - Object keys are scoped by tenant/workspace. Identical content
     deduplicates only inside the same scope; the same bytes in another
     workspace are a separate object — no cross-scope existence leak
     (`TestObjectStoreScopeIsolation`). Identifiers must match a strict
     slug contract, so user-controlled strings never reach a path and
     traversal is rejected before any filesystem effect
     (`TestObjectStoreRejectsUnsafeIdentifiers`).
   - Every filesystem operation goes through `os.Root`; a symlink placed
     at an object path and pointing outside the store is not followed
     (`TestObjectStoreRejectsSymlinkEscape`). Concurrent identical puts
     race to exactly one stored file (`TestObjectStoreConcurrentIdenticalPuts`,
     run under the race detector).
2. **Catalog ports** (`ports.go`) — `WorkspaceStore`, `SourceStore`,
   `DocumentStore`, composed as `Catalog`. The contract pins the
   blueprint's core semantics: immutable document revisions assigned
   monotonically by the store, tenant/workspace-scoped reads, typed
   sentinel errors (`ErrInvalid`, `ErrNotFound`, `ErrAlreadyExists`), and
   linked-vs-managed as an explicit, never-converted source mode. The
   reference in-memory `Store` implements the ports and is exercised by
   the contract tests; the future SQLite implementation must preserve
   these semantics.

## What is deliberately deferred (and why)

- **The SQLite driver**. The blueprint requires choosing
  `modernc.org/sqlite` (or the ncruces alternative) only after every
  required Wails build target compiles and runs database + FTS5 tests
  [R05]; its published platform matrix does not list Android/iOS. Until
  that gate runs, no database dependency enters `go.mod` — this
  increment adds ZERO dependencies.
- **Runtime wiring and the feature flag**. The blueprint creates flags
  defaulting off; the flag becomes meaningful when the first consumer
  (Phase 2 ingest) is wired into `runtime.Stack`, so it lands together
  with its reader instead of as dead config.
- **Ingest, extraction, FTS search, analytics (Parquet/DuckDB), ACL
  binding and the co-op room** are later blueprint phases; none of them
  exist in this tree yet.

## Precedence and overlap

The store does not duplicate `internal/attachments` (session-upload
pipeline with its own content-addressed staging, extraction and chunk
cache) nor `internal/chunking`. The data plane is workspace/tenant-scoped
company content with versioned documents; the attachment pipeline is
per-message conversation material. Integration between them is Phase-2
work and is not attempted here.

## Next steps (in blueprint order)

Phase 2 lands the driver gate evidence, the SQL catalog behind these
ports, streaming ingest and ACL-first retrieval; the runtime wiring and
the default-off flag come with it. See the blueprint sections 5–8 for the
schema, ingestion stages and resource-governance requirements those
increments must satisfy.
