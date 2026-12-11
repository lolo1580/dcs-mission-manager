---
name: dcs-manager
description: Use when working in the DCS Manager repository to locate a component, choose the right command, or check a project invariant before changing code.
---

# DCS Manager

A local companion for DCS World: one Windows `.exe` (SQLite, no service) plus an
optional multi-user Docker server. The desktop works without the server.

Read `docs/agents/workflow.md` for the loop and the gates. This skill is the map;
the detail lives in `docs/`.

## Repository map

| Path | Contains |
|---|---|
| `backend/cmd/dcsmanager` | The binary and its subcommands (`serve`, `install`, `uninstall`, `setup-check`, `mcp`) |
| `backend/internal/app` | Wiring, desktop vs server bootstrap, scheduled jobs |
| `backend/internal/api` | HTTP handlers, auth/session, sync endpoints, SSE, static UI |
| `backend/internal/db` | SQLite schema, queries, document sync storage, backups |
| `backend/internal/ingest`, `tcp`, `udp`, `tracker`, `live` | Telemetry pipeline from the Lua scripts to storage |
| `backend/internal/source` | Live vs simulated-session detection |
| `backend/internal/debrief`, `debriefstore` | `debrief.log` transfer, parsing, retention |
| `backend/internal/training`, `landing` | Range pass scoring, touchdown scoring |
| `backend/internal/flightplan`, `checklist`, `stats`, `school` | Domain documents and views |
| `backend/internal/missiongen`, `mcp` | `.miz` generation and the MCP surface |
| `backend/internal/srs`, `tts`, `llm` | Radio calls, speech, LiteLLM comments |
| `backend/internal/install`, `userinstall`, `backup`, `updatecheck` | DCS-side install, profile backup, updates |
| `backend/internal/luafiles` | Generated embed of `dcs-lua/` (never edit by hand) |
| `dcs-lua/` | `Export.lua`, `Hooks/dcsmanager.lua`, `Hooks/dcsmanager-range.lua`, `Missions/dcsmanager-range.lua` |
| `frontend/src/lib` | Svelte panels and stores (`router.js`, `session.js`, `i18n.js`) |
| `installer/`, `tools/`, `build.ps1` | Inno Setup script, build and verification scripts |
| `docs/` | One file (and usually a `.fr.md`) per subsystem; start at `docs/architecture.md` |

## Commands

```powershell
# Backend
cd backend; gofmt -l .; go vet ./...; go test ./...

# Frontend
cd frontend; npm ci; npm test; npm run build

# Generated artifacts and version metadata
node tools/gen-lua-embed.mjs --check
node tools/check-lua.mjs --strict
node tools/check-version.mjs

# Packaging
pwsh -File tools/build-installer.ps1 -TestBuild
pwsh -File tools/test-installer.ps1
```

CI adds `go test -race ./...`, `govulncheck`, a smoke run, and a real
install/upgrade/uninstall cycle. A local pass does not excuse a red CI.

## Invariants

- `VERSION` is the single version source. Never hardcode a version elsewhere.
- `backend/internal/luafiles/luafiles.go` is generated from `dcs-lua/`; edit the
  Lua source, then run `node tools/gen-lua-embed.mjs`.
- LuaSocket returns `(nil, err)` on failure without raising. `pcall`'s first
  value is not a success flag: check the returned value too.
- A checklist written by UID must verify the real owner, including soft-deleted
  rows, before any write.
- A sync pull cursor never advances past a page that was truncated.
- English and French dictionaries must define the same keys (`frontend/tests/i18n.test.js`).
- No private user paths (local home directories, server credentials) in the
  repository or in fixtures.
- SQLite only. The server is stateless: everything lives in the volume.

## External projects

- **MOOSE** (GPL-3.0): optional and user-supplied through `DCSMANAGER_MOOSE_LUA`.
  It is embedded into generated training missions, never vendored in this
  repository. The range hook depends on exact signatures (`OnAfterImpact`,
  `OnAfterStrafeResult`), so a MOOSE update can break scoring.
- **DCS-BIOS** (GPL-3.0): coexists through UDP 7778 and the `Export.lua` chain.
- **DCS Mission Intel / MINT** (no declared license): reference only, never copy
  its code; see issue #9.

## Sources

- **This repository** is the primary source: `docs/architecture.md`,
  `docs/telemetry.md`, `docs/range.md`, `docs/landing.md`, `docs/docker.md`,
  `docs/backup.md`, `docs/missions.md`, `docs/mcp.md`.
- **Libraries**: resolve with Context7 by name (`svelte`, `vite`, `dompurify`,
  `marked`, `golang.org/x/crypto`) before writing or explaining their API.
- **Go standard library**: `pkg.go.dev` rather than Context7.
- **DCS Lua API**: no reliable Context7 entry. Read `docs/telemetry.md` and the
  scripts in `dcs-lua/`; DCS's shipped LuaSocket lacks `setpayloadsize`.
