# Training range - scoring and radio announcements

The training range turns MOOSE `RANGE` results into a persistent training log:
one row per bomb, rocket or strafing pass, with CEP, systematic bias, an
instructor debrief, MCP tools for an AI agent, and optional real-time radio
announcements through DCS-SimpleRadio-Standalone (SRS).

DCS ingestion is desktop-only: the DCS side sends UDP to the manager running on
the same Windows machine, and nothing is uploaded to the server profile. A Linux
backend can still own the listener and use `dcsmanager srs-agent` on the Windows
PC for the radio; see “Linux backend, Windows SRS”.

## Data flow

```
DCS mission (MOOSE RANGE)
        │  net.dostring_in("gui", …)
        ▼
Hooks/dcsmanager-range.lua  ── UDP/JSON :5005 ──►  internal/training
                                                        │
                                          SQLite range_sessions / range_passes
                                                        │
                         ┌──────────────────────────────┼──────────────────────────┐
                         ▼                              ▼                          ▼
                  /api/range/*                    MCP tools                  internal/srs
                  (Svelte panel)             (dcsmanager mcp, /api/mcp)   DCS-SR-ExternalAudio.exe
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

The range data and SRS are separate concerns. A mission counts as training when
either condition is true:

1. its mission state sets `DCSM_TRAINING = true`. Add a **MISSION START → DO
   SCRIPT** trigger with:
   ```lua
   DCSM_TRAINING = true
   ```
2. its mission name matches `dcsmanager_training_missions` (exact,
   case-insensitive; a trailing `*` is a prefix match).

The hook sends `"training": true|false` in the session payload. With
**Settings → SRS radio & AI → Only announce in training missions** (or
`DCSMANAGER_SRS_TRAINING_ONLY=true`, the default), SRS stays silent for range
passes and landings outside those missions. The range is still recorded, so the
history keeps the flights; only the radio is muted. Training sessions show a
**Training** badge in the session list.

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
    "quality": "fair",
    "missionTimeS": 812.5
  }
}
```

Validation is shared by UDP and `POST /api/range/ingest`: one pass per
datagram, `weaponKind` in `bomb|rocket|gun`, bounded coordinates, distances,
altitudes and speeds, gun `roundsHit <= roundsFired`, and server-side
recomputation of the hit percentage. Invalid payloads are counted and logged,
never crash the listener.

The session is upserted by `uid`; the pass is unique on `(session_id, seq)`, so
retransmissions are idempotent.

## Auto-test without DCS

**Settings → SRS radio & AI → Auto-test** injects a bomb, rocket or gun pass.
The endpoint is `POST /api/range/simulate`:

```json
{ "kind": "bomb", "bypassSrs": true }
```

It sends a real UDP datagram to the configured range listener, waits for the
row in SQLite, runs LiteLLM and Kokoro, then sends the result to SRS. The
response contains one stage per brick with its latency (`udp`, `db`, `llm`,
`tts`, `srs`), the AI text, token usage, and the generated WAV as base64. With
`bypassSrs=true` the executable is skipped and the UI plays the WAV locally;
without it, the SRS executable is also exercised. The UI shows the stages and
an audio player. Simulated sessions use a `sim-` UID, are deliberately hidden from the Camp de
tir history, CEP and MCP queries, and are **purged** (passes and AI audit rows
included) immediately after the response. A startup purge cleans any leftovers
from a crash or an older build.

## Settings tab (recommended)

Open **Settings → SRS radio & AI**. Everything is saved in `settings.json` and
applied immediately: no environment variable, no restart.

- **Enable SRS announcements**, **one AI comment per pass**, and **only
  announce in training missions**.
- `DCS-SR-ExternalAudio.exe` path, frequency, modulation, coalition
  (`red` = `-c 1`), SRS port, transmitter name and volume.
- Voice engine (`http` for Kokoro), speech URL, model, voice (`ff_siwis` /
  `am_adam`), format and token.
- LiteLLM URL, model (`nemotron-mini:4b`) and token.
- Windows agent URL and token when the backend is on Linux.
- **Test announcement** speaks a fixed sentence through the current settings.

Environment variables still exist for CI and advanced setups; when one is set
explicitly it overrides the stored value.

## Backend configuration

| Variable | Default | Role |
|---|---|---|
| `DCSMANAGER_RANGE_UDP_ADDR` | `127.0.0.1:5005` | Range ingestion address |
| `DCSMANAGER_RANGE_UDP_ENABLED` | `true` | Enable the listener (forced off in server mode) |
| `DCSMANAGER_RANGE_AI_COMMENT` | `true` | Generate one persisted AI sentence per pass |
| `DCSMANAGER_SRS_ENABLED` | `false` | Enable radio announcements |
| `DCSMANAGER_SRS_EXE` | auto-detected | Path to `DCS-SR-ExternalAudio.exe` |
| `DCSMANAGER_SRS_FREQ` | `251.0` | Radio frequency (MHz) |
| `DCSMANAGER_SRS_MODULATION` | `AM` | `AM` or `FM` |
| `DCSMANAGER_SRS_COALITION` | `red` | `red` (1), `blue` (2) or `spectators` (0) |
| `DCSMANAGER_SRS_PORT` | `5002` | Local SRS server port |
| `DCSMANAGER_SRS_NAME` | `DCS Manager Range` | Transmitter name |
| `DCSMANAGER_SRS_VOLUME` | `1.0` | Volume, `0` to `1` (not percent) |
| `DCSMANAGER_SRS_SPEED` | `1.0` | Speech speed |
| `DCSMANAGER_SRS_LANG` | `en-US` | Text/TTS language (English-only radio by default) |
| `DCSMANAGER_SRS_GENDER` | *(empty)* | Optional `male`/`female` |
| `DCSMANAGER_SRS_VOICE` | *(empty)* | Optional exact Windows voice (wins over language/gender) |
| `DCSMANAGER_SRS_TTS` | `native` | `native`, `external`, `http` or `off` |
| `DCSMANAGER_SRS_TTS_CMD` | *(empty)* | External TTS template with `{text}` and `{out}` |
| `DCSMANAGER_SRS_TTS_URL` | *(empty)* | Kokoro `/v1/audio/speech` URL (mode `http`) |
| `DCSMANAGER_SRS_TTS_TOKEN` | *(empty)* | Bearer token for the TTS endpoint |
| `DCSMANAGER_SRS_TTS_MODEL` | `kokoro` | TTS model name |
| `DCSMANAGER_SRS_TTS_VOICE` | `am_adam` | Kokoro English voice; see the voice list below |
| `DCSMANAGER_SRS_TTS_FORMAT` | `wav` | Audio format requested from Kokoro |
| `DCSMANAGER_SRS_TTS_TIMEOUT` | `10` | TTS request timeout (seconds) |
| `DCSMANAGER_SRS_LLM_URL` | *(empty)* | LiteLLM `/v1` endpoint for AI comments |
| `DCSMANAGER_SRS_LLM_TOKEN` | *(empty)* | Bearer token (`LITELLM_MASTER_KEY`) |
| `DCSMANAGER_SRS_LLM_MODEL` | `nemotron-mini:4b` | Model name |
| `DCSMANAGER_SRS_LLM_TIMEOUT` | `25` | LLM timeout (seconds; cold 4B load can take ~12 s) |
| `DCSMANAGER_SRS_LLM_MAX_TOKENS` | `60` | Maximum completion tokens |
| `DCSMANAGER_SRS_AGENT_URL` | *(empty)* | Windows SRS agent URL (Linux backend) |
| `DCSMANAGER_SRS_AGENT_TOKEN` | *(empty)* | Agent bearer token |
| `DCSMANAGER_SRS_AGENT_LISTEN` | `127.0.0.1:7782` | Agent listen address |
| `DCSMANAGER_SRS_COALESCE` | `aggregate` | `off`, `latest` or `aggregate` |
| `DCSMANAGER_SRS_MIN_GAP` | `4` | Minimum seconds between two calls for one pilot |
| `DCSMANAGER_SRS_AGGREGATE_WINDOW` | `2` | Seconds used to collect a salvo |
| `DCSMANAGER_SRS_TRANSMIT_AT_TARGET` | `true` | Add `-L/-O/-A` at the impact point |
| `DCSMANAGER_SRS_TIMEOUT` | `30` | Timeout of one external audio call (seconds) |
| `DCSMANAGER_SRS_ANNOUNCE` | `all` | `all`, `scored` or `poor` |
| `DCSMANAGER_SRS_TRAINING_ONLY` | `true` | Only announce in missions flagged as training |

Auto-detection looks in `%ProgramFiles%\DCS-SimpleRadio-Standalone`,
`%ProgramFiles(x86)%` and `%LOCALAPPDATA%\Programs`, for the usual folder names.

### Kokoro voices

The radio is **English-only**: the Settings selector lists US and UK voices,
female and male, with short tone descriptions, and still accepts a custom ID.
Picking a US/UK voice also sets the message language to `en-US` / `en-GB`.

| Accent / type | Default | Examples |
|---|---|---|
| English US, female | — | `af_heart`, `af_bella`, `af_nicole`, `af_sarah`, `af_sky`, `af_nova`, `af_jessica` |
| English US, male | `am_adam` | `am_michael`, `am_onyx`, `am_liam`, `am_eric`, `am_echo`, `am_fenrir` |
| English UK, female | — | `bf_emma`, `bf_isabella`, `bf_lily`, `bf_alice` |
| English UK, male | `bm_george` | `bm_lewis`, `bm_daniel`, `bm_fable` |

### Announcement pipeline

`internal/srs` owns a bounded queue (64) and a single worker, so two
announcements never overlap. A full queue drops the announcement and increments
a counter; ingestion is never blocked. In `aggregate` mode, passes from the same
pilot inside the aggregation window become one call ("salvo of 6 passes, average
distance 87 metres"). `latest` keeps only the newest pass per pilot; `off` speaks
each pass.

The deterministic phrase is used by default:

```
Colt 1-1, impact 96 metres, 2 o'clock, excellent pass.
Colt 1-1, strafe, 12 hits out of 30, 40 percent accuracy, fair pass.
```

If `DCSMANAGER_SRS_LLM_URL` is set, a short completion (3-second timeout,
60 tokens) may rephrase it. Any error silently falls back to the deterministic
phrase. `DCSMANAGER_SRS_TTS=external` runs the configured template and passes
the resulting audio file with `-i`; otherwise the native Windows voice is used
with `-t`. The command line follows the DCS-SimpleTextToSpeech reference:
`-f -m -c -p -n -h`, then `-V` or `-l/-g`, `-s`, `-v`, optional `-L/-O/-A`, and
finally `-t` or `-i`.

## AI comment and voice pipeline

When `DCSMANAGER_RANGE_AI_COMMENT=true` and `DCSMANAGER_SRS_LLM_URL` is set, each
persisted pass is sent to a bounded AI queue (256, two workers). The LLM returns
one short instructor sentence; it is stored in `range_passes.ai_comment` with
`ai_model`, `ai_tokens_in`, `ai_tokens_out`, `ai_latency_ms` and `ai_error`. Every
call is also appended to `range_ai_calls`, which powers `/api/range/ai/usage`.
The UDP listener never waits for the LLM: a failure falls back to the
deterministic phrase and the radio still speaks.

With `DCSMANAGER_SRS_TTS=http`, the sentence is sent to Kokoro
(`POST /v1/audio/speech`, `response_format=wav`). The returned file is passed to
`DCS-SR-ExternalAudio.exe` with `-i`. The voice defaults to `ff_siwis` for French
and `am_adam` otherwise. A TTS error falls back to the native Windows voice
(`-t`).

### Linux backend, Windows SRS

Run `dcsmanager srs-agent` on the Windows PC that owns SRS. The Linux backend
sets `DCSMANAGER_SRS_AGENT_URL=http://<windows>:7782` and the same
`DCSMANAGER_SRS_AGENT_TOKEN`; it sends the text or base64 WAV plus the impact
coordinates. The agent writes the audio, runs `DCS-SR-ExternalAudio.exe`, and
returns an error if the executable fails. Configure the frequency, modulation,
coalition and executable on the **agent** side (its own `DCSMANAGER_SRS_*`
environment); the Linux backend only needs the agent URL and token. Keep the
agent on the LAN and do not expose it publicly.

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
| POST | `/api/range/simulate` | Auto-test: UDP + DB + LLM + TTS + SRS stages (desktop only) |
| GET | `/api/srs/status` | Announcer configuration and counters |
| POST | `/api/srs/test` | Speak a test sentence (desktop only) |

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
- **MOOSE is loaded after mission start**: the retry loop handles it. A mission
  script only works if MOOSE is already loaded when it runs.
- **Wrong coordinates**: `center` and `targets` are decimal degrees, not the
  DCS mission-editor X/Y grid. Use the coordinate tool.
- **SRS silent**: run the settings test button; check `exeFound`. The volume is
  a ratio (`1.0` = full), not `100`. The SRS client must be connected and tuned
  to the configured frequency/modulation/coalition.
- **SRS overlapped or flooded**: keep `aggregate`, increase `SRS_MIN_GAP`, or
  lower the burst window. The queue drops rather than blocking DCS.
- **MCP tools fail**: the manager must be running; check
  `DCSMANAGER_MCP_API_URL`, and the API token if the UI is exposed beyond
  loopback.
