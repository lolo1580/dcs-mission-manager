# Landings - touchdown scoring

Rows from a training mission carry a **Training** badge in the latest card and
history table, so training and live sorties are visible side by side.

The landing log scores every touchdown from the aircraft state at
`S_EVENT_LAND`: sink rate, roll, pitch and speed, plus the airfield reported by
DCS. It is stored in SQLite, shown in the **Landings** tab, announced on SRS and
exposed to MCP agents.

The capture uses the same hook as the training range but a separate UDP port
(`5006`). It works **without MOOSE and without the range being enabled**: the
hook falls back to the plain DCS `getPosition()` orientation vectors. MOOSE is
only used when it is already loaded, because its `UNIT` wrapper is convenient.

DCS ingestion is desktop-only. Nothing is uploaded to a server profile.

## Data flow

```
DCS mission state (S_EVENT_LAND)
        │  net.dostring_in("gui", ...)
        ▼
Hooks/dcsmanager-range.lua ── UDP/JSON :5006 ──▶ internal/landing
                                                       │
                                             SQLite landing_scores
                                                       │
                         ┌─────────────────────────────┼──────────────────────┐
                         ▼                             ▼                      ▼
                   /api/landing/*                 MCP tools             internal/srs
                   (Svelte panel)            (dcsmanager mcp, /api/mcp)  DCS-SR-ExternalAudio.exe
```

Ports: `7776/udp` telemetry, `7779/tcp` events, `5005/udp` range passes,
`5006/udp` landings.

## DCS side

`dcsmanager install-lua` installs `Scripts/Hooks/dcsmanager-range.lua` and
`Config/dcsmanager-range.cfg`. The hook is loaded for every mission and
registers a `world.addEventHandler` listener on `S_EVENT_LAND`.

Landing keys in `Saved Games\DCS\Config\dcsmanager-range.cfg`:

```lua
dcsmanager_landing_enabled = true
dcsmanager_landing_udp_port = 5006

-- Training missions: exact names (case-insensitive), * for a prefix.
dcsmanager_training_missions = {
  "Training Mission",
  "Weapons Practice*",
}
```

A mission is training when it sets `DCSM_TRAINING = true` (MISSION START → DO
SCRIPT) or when its name matches the list. The flag is read on every event, so
it may be set by a mission trigger after DCS starts. An older config without
the list still supports the flag; the hook reads the config at DCS start.

`dcsmanager_range_enabled` only controls the range scoring. Landings continue
when it is `false`, as long as `dcsmanager_landing_enabled` is not `false`.
An older config without these keys uses the defaults (`true`, port `5006`), so
an upgrade works without editing the file.

The standalone mission script `dcs-lua/Missions/dcsmanager-range.lua` also
captures landings, for missions that already load MOOSE. Do not run it together
with the global hook: the range would score each pass twice and the landing log
would receive two rows per touchdown.

## Payload

One JSON object per datagram:

```json
{
  "type": "landing",
  "session": {
    "uid": "range-1796243824",
    "name": "Weapon Practice",
    "theatre": "Caucasus",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar",
    "callsign": "Cellar",
    "startedAt": 1796243824000,
    "training": true
  },
  "landing": {
    "uid": "landing-range-1796243824-3",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar",
    "callsign": "Cellar",
    "airfield": "Kutaisi",
    "sinkMps": 1.2,
    "rollDeg": 2.0,
    "pitchDeg": 8.0,
    "speedMps": 65.0,
    "bounced": false
  }
}
```

`uid` is unique per touchdown: retransmissions are ignored. `sinkMps` is
positive downwards, derived from the vertical velocity at the event. Roll and
pitch are degrees; speed is ground speed in metres per second. `airfield` is
the `placeDisplayName` reported by DCS (land airfield or carrier).

The hook marks `bounced` when the same aircraft fires two `S_EVENT_LAND`
events within five seconds. It is a heuristic: a go-around followed by a very
quick touchdown can be flagged, and a long float is not. Bounce detection is
per aircraft, so a formation landing does not flag the second pilot.

Validation bounds: `sinkMps` 0-50, roll and pitch -90..90, `speedMps` 0-1000,
short strings, required landing UID. Invalid datagrams are counted and logged,
never crash the listener.

## Scoring

Score starts at 100:

| Criterion | Penalty |
|---|---|
| Sink rate above 1.0 m/s | 18 points per m/s |
| Roll above 3° | 4 points per degree |
| Pitch below 2° or above 15° | 3 points per degree outside the range |

The result is clamped to 0-100 and rounded. Grades:

| Score | Grade |
|---|---|
| 90-100 | excellent |
| 75-89 | good |
| 55-74 | fair |
| 30-54 | poor |
| 0-29 | hard |

A typical airliner-style touchdown at 1.2 m/s and 2° roll scores 96. A 5 m/s
arrival with 9° of roll drops into `hard`. The scale is deliberately simple and
identical for all aircraft in this MVP.

## Auto-test without DCS

The Landings tab has a **Simulate a landing** button, backed by
`POST /api/landing/simulate`:

```json
{ "sinkMps": 1.2, "rollDeg": 2, "pitchDeg": 8, "airfield": "Kutaisi" }
```

It injects a real UDP envelope, stores the row, runs the SRS announcement and
returns the stored landing plus the generated phrase. Simulated rows use a
`sim-` session UID, are hidden from the overview, history and MCP queries, and
are **purged immediately** after the response. A startup purge removes leftovers
from a crash or an older build.

## SRS

When SRS is enabled, each touchdown is spoken through the existing announcer.
With **Only announce in training missions** (default), a touchdown outside a
training mission is stored but not spoken; the same applies to range passes.

```
Colt 1-1, landing, 236 feet per minute, roll 2 degrees, Kutaisi, excellent landing.
```

With `DCSMANAGER_SRS_LANG=fr`:

```
Colt 1-1, atterrissage, 236 pieds par minute, roulis 2 degrés, Kutaisi, excellent atterrissage.
```

A bounced landing appends `, with a bounce.` The call uses the same serial
queue, Kokoro/SAPI voice and Windows agent settings as the range announcer; see
[range.md](range.md).

## Backend configuration

| Variable | Default | Role |
|---|---|---|
| `DCSMANAGER_LANDING_UDP_ADDR` | `127.0.0.1:5006` | Landing ingestion address |
| `DCSMANAGER_LANDING_UDP_ENABLED` | `true` | Enable the listener (forced off in server mode) |
| `DCSMANAGER_SRS_TRAINING_ONLY` | `true` | Only announce range/landing calls in training missions |

The SRS variables are shared with the range; `DCSMANAGER_SRS_ENABLED` must be
`true` for spoken calls.

## REST API

| Method | Route | Role |
|---|---|---|
| GET | `/api/landing/overview` | Touchdowns, average/best score, sink, roll, grades |
| GET | `/api/landing/recent` | Latest touchdown and history |
| GET | `/api/landing/status` | Listener counters |
| POST | `/api/landing/simulate` | Auto-test (desktop only) |

Filters: `airfield`, `aircraft`, `pilot`, `days`, `from`, `before` (Unix
milliseconds or RFC 3339), `limit` (default 50, maximum 2000).

## MCP

The tools share the existing transports (`dcsmanager mcp` over stdio or
`POST /api/mcp`):

- `landing_overview` - touchdown KPIs and grade distribution.
- `landing_recent` - recent touchdowns with sink rate, roll, pitch and score.
- `get_recent_landings` - alias of `landing_recent`.

All accept `airfield`, `aircraft`, `pilot`, `days`; the recent tools also accept
`limit` (default 20).

## Testing without DCS

The repository ships a UDP emitter:

```bash
node tools/send-landing.mjs --sink 1.2 --roll 2 --airfield Kutaisi
node tools/send-landing.mjs --sink 5.5 --roll 9 --airfield Batumi
node tools/send-landing.mjs --count 3 --interval 500
node tools/send-landing.mjs --training true
```

It targets `127.0.0.1:5006` (`--host`, `--port`, `--count`, `--interval`).
The HTTP auto-test is the other option:

```bash
curl -X POST http://127.0.0.1:8080/api/landing/simulate \
  -H 'Content-Type: application/json' \
  -d '{"sinkMps":1.2,"rollDeg":2,"pitchDeg":8,"airfield":"Kutaisi"}'
```

## Limits

- Runway centreline offset and flare distance are **not** scored: the event
  does not expose the runway geometry. This needs runway data per airfield.
- Touchdown G is not available from the mission event; the MVP omits it.
- Carrier landings use the same thresholds as land runways. A carrier-specific
  profile (glideslope, ramp, arresting gear) is future work.
- The bounce flag is a five-second heuristic, not a debounced weight-on-wheels
  signal.

## Troubleshooting

- **No landings in the UI**: check `Logs\dcs.log` for `DCSM-RANGE` lines. The
  hook logs `range and landings disabled` when both keys are false. It logs
  `injection failed` when the mission state bridge is unavailable,
  `LuaSocket not found` when the hook cannot send, and `landing UDP connect
  failed` when port `5006` is wrong or already used.
- **Hook missing**: run `dcsmanager install-lua` again. An existing
  `Config/dcsmanager-range.cfg` is preserved; landing defaults still apply.
- **Rows appear but the panel is empty**: simulated rows are purged by design;
  use the emitter or fly a real touchdown.
- **SRS silent**: enable SRS in Settings and run the test button. The landing
  call shares the range voice configuration.
- **MCP tools fail**: the manager must be running; check
  `DCSMANAGER_MCP_API_URL` and the API token if the UI is exposed beyond
  loopback.
