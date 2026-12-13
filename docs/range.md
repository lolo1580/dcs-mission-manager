# Training range - scoring and debrief

The training range turns MOOSE `RANGE` results into a persistent training log:
one row per bomb, rocket or strafing pass, with CEP, systematic bias, an
instructor debrief and MCP tools for an AI agent.

DCS ingestion is desktop-only: the DCS side sends UDP to the manager running on
the same Windows machine, and nothing is uploaded to the server profile.

## Data flow

```mermaid
flowchart LR
  D[DCS mission - MOOSE RANGE] --> H[Hooks/dcsmanager-range.lua]
  H -->|UDP/JSON :5005| T[internal/training]
  T --> DB[(range_sessions / range_passes)]
  DB --> API[/api/range/*]
  DB --> MCP[MCP tools]
```
Ports: `7776/udp` telemetry, `7779/tcp` events, `5005/udp` range passes.
`7778` belongs to DCS-BIOS and is never used by the manager.

## DCS side

`dcsmanager install-lua` installs:

- `Scripts/Hooks/dcsmanager-range.lua`
- `Config/dcsmanager-range.cfg` (created once; later edits are preserved)

The hook and the generator are tested with **MOOSE 2.9.19** (`Moose.lua`,
9.87 MB, released 2026-10-11). MOOSE does not print its release number: the file
starts with `*** MOOSE GITHUB Commit Hash ID: <date>-<hash> ***`, which DCS also
writes to `dcs.log`. If scoring stops after a MOOSE update, note that line and
check that the handler signatures used below still exist.

Then edit `Saved Games\DCS\Config\dcsmanager-range.cfg`:

```lua
dcsmanager_range_enabled = true
dcsmanager_range_host = "127.0.0.1"
dcsmanager_range_udp_port = 5005

-- Training missions: exact names (case-insensitive), * for a prefix.
dcsmanager_training_missions = {
  "Training Mission",
  "Weapons Practice*",
}

dcsmanager_range = {
  name = "Practice Range",
  center = { lat = 42.300000, lng = 41.700000 },
  radius = 3000, -- metres (converted to kilometres for MOOSE)
  goodHitM = 50,
  scoreDistanceM = 1000,
  trackRockets = true,
  targets = {
    { name = "Target 1", lat = 42.301000, lng = 41.701000 },
  },
  strafePits = {
    -- { targets = { "Strafe Target 1" }, boxLength = 1000, boxWidth = 300,
    --   heading = 0, inverseHeading = false, goodPass = 20, foulLine = 100 },
  },
}
```

The hook is loaded by DCS for every mission. MOOSE lives in the mission state,
so the hook injects a bootstrap with `net.dostring_in("mission", …)` until MOOSE
and `RANGE` are available. Hooks have no timer API: the manager's own
`Hooks/dcsmanager.lua` calls `DCSM_RANGE_POLL` from its `onSimulationFrame`
callback, and the range hook throttles that to one attempt every 15 seconds.
The mission state builds the JSON; the hook owns the LuaSocket UDP socket.

### Training missions vs real missions

The range data and the training flag are separate concerns. A mission counts as
training when either condition is true:

1. its mission state sets `DCSM_TRAINING = true`. Add a **MISSION START → DO
   SCRIPT** trigger with:
   ```lua
   DCSM_TRAINING = true
   ```
2. its mission name matches `dcsmanager_training_missions` (exact,
   case-insensitive; a trailing `*` is a prefix match).

The hook sends `"training": true|false` in the session payload. The flag is
metadata: passes are recorded for every mission that has the range configured,
regardless of the flag. Training sessions show a **Training** badge in the
session list. The same counters (CEP 50/90, mean miss, gun accuracy and pass
count) are shown on the **Flights** page for every mission with scored passes,
whatever its type; `/api/range/mission/{id}` exposes them.

The map/theatre alone cannot distinguish the two: a real mission can use the
same Caucasus/Syria terrain. Use the flag or the name list. An older config
without `dcsmanager_training_missions` still supports the `DCSM_TRAINING` flag;
the hook reads the config once at DCS start.

Generated training missions (MCP/API) use the same script through
`DCSM_RANGE_CONFIG` and set `DCSM_TRAINING = true`; see
[missions.md](missions.md).

A standalone mission script is also available:
`dcs-lua/Missions/dcsmanager-range.lua`. Add it as a MISSION START → DO SCRIPT
FILE trigger. It uses the exact MOOSE signatures
`function range:OnAfterImpact(From, Event, To, result, player)` and
`function range:OnAfterStrafeResult(From, Event, To, player, result)`, captures
the dive angle from `S_EVENT_SHOT`, and sends to `127.0.0.1:5005`. Do not run it
together with the global hook: both would create a RANGE and score each pass
twice. The standalone script has its own `CONFIG.trainingMissions` list; set it
there when you do not use the hook config. If neither LuaSocket nor the GUI
bridge is available, copy the payload builder into a mission script and
desanitise LuaSocket.

Quality mapping: `SHACK`/`EXCELLENT` → excellent, `GOOD` → good,
`INEFFECTIVE` → fair, `POOR` → poor. A strafing pass marked invalid is a miss;
otherwise its grade is derived from the hit percentage.

## Payload

One JSON object per datagram (maximum 64 KiB):

```json
{
  "type": "range_pass",
  "session": {
    "uid": "range-1796243824-Practice_Range",
    "name": "Weapon Practice",
    "theatre": "Caucasus",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar",
    "training": true
  },
  "pass": {
    "seq": 12,
    "weaponKind": "bomb",
    "weaponName": "Mk 118",
    "aircraft": "FA-18C_hornet",
    "pilot": "Cellar",
    "callsign": "Cellar",
    "rangeName": "Practice Range",
    "targetName": "Target 1",
    "targetLat": 42.301,
    "targetLng": 41.701,
    "impactLat": 42.3011,
    "impactLng": 41.7012,
    "distanceM": 96.4,
    "bearingDeg": 178,
    "headingDeg": 271,
    "altReleaseM": 1150,
    "iasReleaseMs": 148,
    "slantRangeM": 3200,
    "quality": "fair",
    "missionTimeS": 812.5
  }
}
```

`slantRangeM` is optional: it is the release-to-target distance, used to derive
`mils` and `moa` (one mil = 3.43775 MOA) at read time. MOOSE RANGE does not
provide it, so those fields stay zero for MOOSE passes; a source that does
(native tracker) gets the angular error for free.

Validation is shared by UDP and `POST /api/range/ingest`: one pass per
datagram, `weaponKind` in `bomb|rocket|gun`, bounded coordinates, distances,
altitudes and speeds, gun `roundsHit <= roundsFired`, and server-side
recomputation of the hit percentage. Invalid payloads are counted and logged,
never crash the listener.

The session is upserted by `uid`; the pass is unique on `(session_id, seq)`, so
retransmissions are idempotent.

## Native exporter (no MOOSE)

`dcs-lua/Missions/dcsmanager-export.lua` scores bombing, rocket and gun passes
from DCS events, without MOOSE or MIST. The mission state cannot open a socket,
so it serialises each pass and calls `DCSM_EXPORT_SEND(json)`, exposed by
`Hooks/dcsmanager-export.lua`; the hook sends one JSON batch to
`DCSMANAGER_EXPORTER_UDP_ADDR` (default `127.0.0.1:5007`).

Setup:

1. `dcsmanager install-lua` installs the hook, its config and a copy of the
   mission script under `Scripts/DCSManager/dcsmanager-export.lua`.
2. In the mission, add a **MISSION START → DO SCRIPT FILE** trigger pointing at
   that file.
3. Optional: set `DCSM_EXPORT_CONFIG.targets` before the trigger so a miss is
   measured against a known target list. Without it, the nearest target is the
   object actually hit; a pass with no hit has no distance.
4. Enable the manager listener (`DCSMANAGER_EXPORTER_UDP_ENABLED=true`, default).

Do not run MOOSE RANGE and the exporter in the same mission: two sources would
score the same pass. The exporter stores in the same tables with
`source = "dcs-exporter"`.

> The exporter is a prototype. It must be validated in a real mission (one
> Mk-82 pass and one gun burst against known targets) before being advertised as
> a scoring source.

## Auto-test without DCS
`POST /api/range/simulate` injects a bomb, rocket or gun pass:

```json
{ "kind": "bomb" }
```

It sends a real UDP datagram to the configured range listener, waits for the
row in SQLite and optionally runs the AI comment. The response contains one
stage per brick with its latency (`udp`, `db`, `llm`), the AI text and token
usage. Simulated sessions use a `sim-` UID, are deliberately hidden from the
range history, CEP and MCP queries, and are **purged** (passes and AI audit rows
included) immediately after the response. A startup purge cleans any leftovers
from a crash or an older build.

## AI comment (optional)

When `DCSMANAGER_RANGE_AI_COMMENT=true` and `DCSMANAGER_RANGE_LLM_URL` is set,
each persisted pass is sent to a bounded queue (256, two workers). The LLM
returns one short instructor sentence, stored in `range_passes.ai_comment` with
`ai_model`, `ai_tokens_in`, `ai_tokens_out`, `ai_latency_ms` and `ai_error`.
Every call is also appended to `range_ai_calls`, which powers
`/api/range/ai/usage`. The UDP listener never waits for the LLM: a failure is
recorded in `ai_error` and the pass keeps its measurements. There is no voice and
no radio: the comment is text, shown in the range page and available over the
API and MCP.

Settings are read from `settings.json` (`radio.aiComment`, `radio.llmUrl`,
`radio.llmModel`, `radio.llmToken`, `radio.lang`) or, with priority, from the
`DCSMANAGER_RANGE_LLM_*` environment variables.

## Backend configuration

| Variable | Default | Role |
|---|---|---|
| `DCSMANAGER_RANGE_UDP_ADDR` | `127.0.0.1:5005` | Range ingestion address |
| `DCSMANAGER_RANGE_UDP_ENABLED` | `true` | Enable the listener (forced off in server mode) |
| `DCSMANAGER_RANGE_AI_COMMENT` | `true` | Generate one persisted text comment per pass |
| `DCSMANAGER_RANGE_LLM_URL` | *(empty)* | LiteLLM `/v1` endpoint for the comment |
| `DCSMANAGER_RANGE_LLM_TOKEN` | *(empty)* | Bearer token |
| `DCSMANAGER_RANGE_LLM_MODEL` | `nemotron-mini:4b` | Model name |
| `DCSMANAGER_RANGE_LLM_TIMEOUT` | `25` | LLM timeout (seconds) |
| `DCSMANAGER_RANGE_LLM_MAX_TOKENS` | `60` | Maximum completion tokens |
| `DCSMANAGER_RANGE_LLM_LANG` | `fr` | Comment language |

`DCSMANAGER_SRS_LLM_*` is still read as a fallback so an existing deployment
keeps working.
## REST API

| Method | Route | Role |
|---|---|---|
| GET | `/api/range/overview` | Sessions, passes, CEP, mean distance, grades |
| GET | `/api/range/cep?groupBy=aircraft\|weapon\|pilot` | CEP breakdown |
| GET | `/api/range/sessions` | Recent sessions with pass count |
| GET | `/api/range/sessions/{uid}` | One session and its passes |
| GET | `/api/range/passes` | Pass history |
| GET | `/api/range/bias` | Long/short, left/right, by dive and speed |
| GET | `/api/range/debrief?lang=fr` | Deterministic instructor debrief |
| GET | `/api/range/last-session?lang=fr` | Latest session, passes, AI comments and debrief |
| GET | `/api/range/ai/usage?days=30` | LLM calls, tokens, latency and failures |
| GET | `/api/range/status` | Listener and AI counters |
| POST | `/api/range/ingest` | Test/fallback ingestion (desktop only) |
| POST | `/api/range/simulate` | Auto-test: UDP + DB + optional AI stage (desktop only) |

Filters: `aircraft`, `weapon` (`bomb|rocket|gun`), `pilot`, `days`, `from`,
`before` (Unix milliseconds or RFC 3339), `limit`.

CEP is the median miss distance. Bias decomposes each miss into along-track and
cross-track components using the attack heading; nothing is stored, so changing
a filter recomputes it.

## MCP

Two transports share the same tools:

- **stdio**: `dcsmanager mcp` (the manager must be running). Point OpenCode,
  Claude Desktop or Cursor at the executable:

```json
{
  "mcpServers": {
    "dcs-range": {
      "command": "dcsmanager",
      "args": ["mcp"],
      "env": { "DCSMANAGER_MCP_API_URL": "http://127.0.0.1:8080" }
    }
  }
}
```

- **HTTP**: `POST http://<host>:8080/api/mcp` with one JSON-RPC message. On a
  desktop exposed beyond loopback, send
  `Authorization: Bearer <DCSMANAGER_API_TOKEN>`. The endpoint is hidden in
  server mode, like every other desktop-only route.

Tools: `range_overview`, `range_cep`, `range_recent_passes`,
`range_bias_analysis`, `range_debrief`, `get_recent_range_passes`,
`analyze_weapon_accuracy`, `debrief_last_session` and `range_ai_usage`. Each
returns JSON text; `analyze_weapon_accuracy` combines CEP 50/90, gun accuracy and
bias in one result, and `debrief_last_session` returns the latest session with
its AI comments.

## Testing without DCS

The repository ships an emitter that speaks the same envelope as the hook:

```bash
node tools/send-range.mjs --kind bomb --distance 96
node tools/send-range.mjs --kind rocket --count 6 --interval 300
node tools/send-range.mjs --kind gun
node tools/send-range.mjs --kind bomb --training true
```

It targets `127.0.0.1:5005` by default (`--host`, `--port`, `--count`,
`--interval`, `--training`). The HTTP fallback does the same:

```bash
curl -X POST http://127.0.0.1:8080/api/range/ingest \
  -H 'Content-Type: application/json' \
  -d '{"type":"range_pass","session":{"uid":"test-1","pilot":"Cellar"},"pass":{"seq":1,"weaponKind":"bomb","distanceM":96.4,"bearingDeg":90,"quality":"excellent"}}'
```

## Troubleshooting

- **No passes in the UI**: check `Logs\dcs.log` for `DCSM-RANGE` lines. The
  hook logs `disabled by Config/...` when the config is off, `no-moose` until
  MOOSE is loaded, and `no-targets` when the target list is empty. The bootstrap
  is retried every 15 seconds, so loading MOOSE mid-mission works.
- **Manager closed when a pass was scored**: the hook spools the JSON to
  `Scripts/DCSManager/range-spool.jsonl` (512 KB cap) and replays it every
  15 seconds. The backend dedups on `(session, seq)`, so a replay cannot
  duplicate a pass. `dcs.log` reports `pass spooled` then `spool: replayed`.
- **Is the listener alive?** The **Ingestion status** card on the range page
  shows the address, received/accepted/invalid/dropped counters, the last pass
  and the last error. **Test ingestion** injects one pass through the whole
  chain (UDP, validation, SQLite, API) without DCS; the test row is purged
  afterwards.
- **MOOSE is loaded after mission start**: the retry loop handles it. A mission
  script only works if MOOSE is already loaded when it runs.
- **Wrong coordinates**: `center` and `targets` are decimal degrees, not the
  DCS mission-editor X/Y grid. Use the coordinate tool.
- **MCP tools fail**: the manager must be running; check
  `DCSMANAGER_MCP_API_URL`, and the API token if the UI is exposed beyond
  loopback.
