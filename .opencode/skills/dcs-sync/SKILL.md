---
name: dcs-sync
description: Use when changing document synchronization between the desktop and the server - push, pull, cursor, ownership, visibility, tombstones or conflict handling.
---

# Document synchronization

The desktop can upload finished missions and synchronize shared documents with
the optional server. Sync has already regressed twice; treat it as the riskiest
area of the repository.

## Flow

1. Desktop `POST /api/sync/upload` sends finished missions (owner + client id +
   external id). This is one-way and unrelated to the cursor.
2. Desktop `POST /api/sync/push` sends documents whose `dirty = 1`.
3. Desktop `GET /api/sync/pull?since=<revision>` receives changes and applies
   them locally.
4. Conflicts are stored server-side and readable through `/api/sync/conflicts`.

Entry points: `backend/internal/api/sync.go` (`handleSyncPush`,
`handleSyncPull`), desktop client `backend/internal/syncer/`, storage
`backend/internal/db/documents_sync.go` and `checklist_runs.go`.

## Document types

| Table | Type | Key | Tombstone |
|---|---|---|---|
| `flight_plans` | flight plan | `uid` | `deleted_at` |
| `checklists` | checklist | `uid` | `deleted_at` |
| `checklist_prefs` | favourites and ordering | owner + checklist | `deleted_at` |
| `checklist_runs` | execution history | `uid` | no (runs are append-only) |

Common columns: `owner_id`, `visibility` (`private` / `squadron`), `revision`
(document version), `sync_revision` (server sequence), `updated_at`, `dirty`.

## Rules

- **One global counter.** `nextSyncRevision()` increments `server_meta.revision`;
  every upsert takes a fresh value. Never reuse a document's own `revision` as
  the cursor.
- **Keyset pull.** Each query is
  `WHERE sync_revision > ? ORDER BY sync_revision ASC, id ASC LIMIT 500`.
- **Upper bound first.** `handleSyncPull` reads `SyncCursor()` before the four
  queries, so a write that lands during the pull is returned by the next one.
- **Truncation is safe.** When a type returns a full page, remember the last
  `sync_revision`; `nextSyncCursor` returns the lowest such value, clamped to
  `since`. Repeats are harmless because upserts are idempotent. Advancing to the
  global cursor would silently skip rows from the other types.
- **Last write wins.** Compare `updated_at`, then `revision` on a tie; the loser
  becomes a conflict copy. Never overwrite a newer row with an older one.
- **Ownership before write.** A document addressed by `uid` may only be modified
  by its owner (or an admin). This holds even when the client supplies the `uid`
  in the request body, and it must inspect soft-deleted rows too.
- **Tombstones travel.** A deleted document is a normal row with `deleted_at`
  set: it is exported, pulled, and applied as a deletion. Filtering tombstones
  out of a pull resurrects documents.
- **Visibility filter.** Non-admins see their own documents, `squadron`
  documents, and ownerless ones. Admins see everything.
- **The dirty flag is the outbox.** A pulled document is stored clean, so it is
  never sent back. `Mark*Synced` is conditional on `updated_at`, so an edit made
  while the request was in flight keeps its dirty flag.
- **Local apply is conditional.** `ApplySynced*` only writes when the incoming
  `updated_at` is newer, so a pull cannot overwrite a local edit.

## Failure modes already seen

| Symptom | Cause |
|---|---|
| Documents missing after a large pull | Cursor advanced to the global revision while one type was truncated |
| Another account's checklist overwritten | Write by `uid` trusted the body's owner |
| Deleted item reappears | Tombstone filtered out of the export or the pull |
| Local edit lost after a pull | Apply did not compare `updated_at` |
| Same document sent forever | `Mark*Synced` not called, or dirty flag not cleared |

## Verification

Unit tests exist for the cursor and for cross-owner writes. The end-to-end
scenario is issue #3: two accounts, private then squadron visibility, tombstone,
conflict, and more than 500 rows of one type. Add it before changing this code.

```powershell
cd backend; go test -race ./internal/api ./internal/db ./internal/syncer
```
