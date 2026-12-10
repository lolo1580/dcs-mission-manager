# Changelog

🇬🇧 English | [🇫🇷 Français](CHANGELOG.fr.md)

All notable changes to this project are documented in this file. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project
uses [semantic versioning](https://semver.org/).

The current timeline starts at 0.1.0. The earlier 0.1.0–2.3.0 development
history, including the 2.x builds that were never tagged or published, is kept
in [CHANGELOG.legacy.md](CHANGELOG.legacy.md).

## [0.1.0] - 2026-12-10

First public pre-release: a local companion for DCS World, with an optional
multi-user server.

### Desktop

- Unit telemetry, game events, players and chat received from `Export.lua` and
  the Lua hook, stored in SQLite and served over REST/SSE.
- **Flights** page merging live missions and `debrief.log` imports, with search,
  filters, flight details and the full debrief timeline.
- **Replay** page: read-only 2D playback of stored position samples, unit
  filtering, losses, variable speed and higher-resolution fetches per unit.
- **Career** page from the DCS logbook: hours, missions, landings, favourite maps
  and a 30-day activity heatmap.
- **Statistics** page: pilots, weapons, airframes, balance, network and
  mission-by-mission trends.
- **Training range** scoring from MOOSE `RANGE`: CEP 50/90, grade distribution,
  systematic bias, optional LLM comment, TTS and SRS radio calls.
- **Landings** scored from `S_EVENT_LAND`: sink rate, roll and pitch, history,
  training badge, grade distribution and training-gated SRS call.
- **Mission generator** over REST/MCP: playable `.miz` missions and training
  ranges from the airfield catalogue, visible static targets, optional MOOSE
  embedding and a saved flight plan.
- **MCP server** over stdio (`dcsmanager mcp`) and HTTP (`POST /api/mcp`), with
  range, landing, flight, mission, stats and school tools.
- **Checklists**: templates, create/edit/duplicate/delete, JSON/CSV import and
  export, execution view, favourites/ordering and run history.
- **Aerodromes and charts** read from the installed DCS terrain files, with a
  bundled Caucasus / Cold War Germany dataset as fallback.
- **Modules** inventory (owned vs installed), **Mods & skins** library with
  quarantine, restore, archive import and livery detection.
- **Profile backup**: portable logbook/bindings/options/scripts archives, daily
  or weekly schedules with retention, and mapping restore by aircraft.
- **Settings** grouping the DCS install, Lua scripts, modules, backups, SRS, MCP
  template and debug log.

### Server

- Optional Docker server using the same binary and SQLite schema.
- Accounts, roles, personal tokens, audit log, password recovery and optional
  SMTP reset links.
- One-way mission upload from the desktop, aggregated squadron dashboard and
  pilot/uploader filters.
- Shared checklists with owner/visibility, last-write-wins sync, tombstones and
  conflict copies.
- School and Culture G: lessons, progress, quizzes, leaderboard, fact sheets and
  admin moderation with revision history.
- Homepage API and server MCP endpoint with scoped `homepage:read`, `mcp_*`,
  `school:read/write` and `stats:read` permissions.

### DCS side

- Safe merge of the bundled Lua scripts into the DCS Saved Games folder, with
  status detection and rollback-friendly markers.
- Telemetry, event, player, chat, debrief, training-range and landing hooks.
- Global and per-mission training-range bootstrap, with duplicate-scoring
  guards for generated missions.
- Training-only SRS announcements by default, with an allowlist and explicit
  opt-out.

### Packaging

- One self-contained Windows executable with the Svelte UI embedded.
- Per-user Inno Setup installer, optional Lua installation, data migration and
  uninstall cleanup.
- Application folder added to the user `PATH` so `dcsmanager mcp` works from any
  MCP client.
- Multi-stage Docker image and Compose file for server mode.
- CI covers formatting, vet, tests, frontend build, Windows binary smoke test,
  Docker health check, installer smoke test and version-metadata consistency.

### Fixed

- The Overview storage card now reflects a configured server sync instead of
  always claiming that the Docker web app is not configured.
- Flights now uses the debrief mission time for start, end and duration when the
  live session was interrupted, and shows "Debrief recovered" instead of an
  interrupted session when a debrief is available.
- Player kills are counted from the debrief kill events and shown separately
  from the mission-wide kill total. Older player-stat rows imported with the
  mission total are repaired on startup.

### Notes

- This release resets the public version line to **0.1.0**. The 2.x numbers were
  internal test builds and were never tagged; their history is archived.
- Automated tests and packaging are green. Live DCS validation is still required
  per release; see the release notes for the exact validation scope.
