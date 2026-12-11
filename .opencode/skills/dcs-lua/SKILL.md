---
name: dcs-lua
description: Use when editing the DCS-side Lua scripts (Export.lua, hooks, range mission script), their UDP transport, or the install markers that inject them into Saved Games.
---

# DCS-side Lua

`dcs-lua/` is the only code that runs inside DCS. It sends telemetry over UDP and
is installed into `Saved Games\DCS\Scripts`. Every change ships twice: as source
and as an embedded copy in the Go binary.

## Files

| File | Runs as | Sends |
|---|---|---|
| `Export.lua` | Export script | Unit positions (`ownship`, world updates) |
| `Hooks/dcsmanager.lua` | Hook (loads with DCS, any mission) | Game events, players, chat |
| `Hooks/dcsmanager-range.lua` | Hook | MOOSE range passes, `S_EVENT_LAND` touchdowns |
| `Missions/dcsmanager-range.lua` | DO SCRIPT inside a generated mission | Range passes, when the hook cannot |

Config lives in `Config/dcsmanager.cfg` and `Config/dcsmanager-range.cfg`; the
`dcsmanager_*` environment table overrides it. `Export.lua` is wrapped by
`BEGIN`/`END` markers so install and uninstall can edit it without touching the
rest of the user's file.

## Transport rules

- **Coalitions are canonical on the wire.** DCS export functions report
  `Enemies` / `Allies` / `Neutrals`; the wire format and the UI use
  `red` / `blue` / `neutral`. Normalise before filtering and before sending, or
  the world filter silently drops every unit and the replay colours the ownship
  as unknown. The backend normalises again at ingest and on read.

- **LuaSocket returns, it does not raise.** `conn:send()` yields
  `(nil, err)` on failure and `1` on success. `pcall` only wraps exceptions, so
  check both: `local ok, sent, err = pcall(conn.send, conn, payload)`.
- **Never assume a configured socket option exists.** DCS ships a LuaSocket
  without `setpayloadsize`; call it only behind `if conn.setpayloadsize`.
- **Split datagrams.** `MAX_DATAGRAM = 7000`; a larger payload fails outright and
  the failure is silent if the return value is ignored.
- **Log the first failures.** A send failure must reach `dcs.log` at least once,
  then back off to avoid flooding the log every frame.
- **Reconnect on failure.** Drop the socket so the next send re-resolves the
  destination; a socket without a peer accepts every send and delivers nothing.

## Lifecycle rules

- Chain previous handlers instead of replacing them: `LuaExportStart`,
  `LuaExportStop`, `LuaExportBeforeNextFrame`, `LuaExportActivityNextEvent`.
  Another mod (Tacview, SRS) may already have installed one.
- Never block a frame. Do the network work in the activity callback or a timer,
  not in `BeforeNextFrame`.
- Keep state local to the chunk. Leaking globals collides with other scripts.
- Only one RANGE object may score a pass: the hook and the mission script must
  not both be active in the same mission.

## Installing and building

```powershell
node tools/check-lua.mjs --strict      # syntax + BEGIN/END markers
node tools/gen-lua-embed.mjs          # regenerate backend/internal/luafiles
node tools/gen-lua-embed.mjs --check  # what CI runs
```

Never edit `backend/internal/luafiles/luafiles.go`: it is generated and CI fails
if it differs from `dcs-lua/`.

The Go installer (`install` / `uninstall` subcommands, and the GUI) writes the
scripts into `Saved Games\DCS\Scripts`; uninstall removes the marked block and
both hooks. It refuses to run while DCS is open.

## Verification

Syntax checking proves very little. A transport change is verified by loading a
mission in DCS, confirming the first packet reaches the server (`udp` log line,
live unit count) and that `dcs.log` stays quiet. When testing with the test
tools, the session is tagged `test` and must not be mistaken for a real flight.

## Other export scripts

Tacview, SRS and DCS-BIOS all edit the same `Export.lua`. The installer merges a
marked block and never overwrites the rest; both sides chain the handlers they
find. DCS-BIOS also owns UDP 7778, which is why the manager listens on 7776.
DCS-BIOS is GPL-3.0 while this repository is MIT: interoperate through the
documented port and the export chain, never copy its Lua into `dcs-lua/`.

See `docs/telemetry.md`, `docs/range.md` and `docs/landing.md` for the wire
format and the scoring rules.
