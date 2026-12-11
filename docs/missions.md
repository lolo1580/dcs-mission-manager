# Mission generator - .miz and training ranges

The mission generator creates a playable DCS `.miz` from the airfield catalogue
and, for training, injects the DCS Manager range script with target
coordinates. The same call saves a flight plan in DCS Manager, visible under
**Flights → Planned missions**.

This is a desktop-only feature: it writes into `Saved Games\DCS\Missions` and is
never exposed in the server profile.

## From an MCP agent

The existing `dcsmanager mcp` server (stdio) and `/api/mcp` HTTP endpoint expose:

- `create_training_mission` — one player slot, targets and the range script.
- `create_mission` — one player slot, free flight.
- `list_mission_airfields` — names, ICAO, coordinates and elevation.
- `list_mission_plans` — recent generated plans.

Example prompt:

> Crée une mission d'entraînement nommée « Syria Range », théâtre Syria,
> F/A-18C, départ Incirlik, avec trois cibles à 36.20/37.10, 36.21/37.11 et
> 36.22/37.12, good hit 50 m.

The agent should first call `list_mission_airfields` to check the airfield name,
then `create_training_mission`. The response contains the `.miz` path, its size,
a warning when MOOSE is missing, and the saved flight plan.

## REST API

| Method | Route | Role |
|---|---|---|
| GET | `/api/missions/airfields?theatre=Syria` | Airfields available for generation |
| POST | `/api/missions/generate` | Generate the `.miz` and save the plan |
| GET | `/api/missions/plans` | Recent generated/planned missions |

Request example:

```json
{
  "name": "Syria Range",
  "theatre": "Syria",
  "aircraft": "FA-18C_hornet",
  "airfield": "Incirlik",
  "training": true,
  "altitudeM": 2500,
  "speedMps": 180,
  "radiusM": 5000,
  "rangeName": "Syria Range",
  "targets": [
    { "name": "Target 1", "lat": 36.20, "lng": 37.10, "goodHitM": 50 },
    { "name": "Target 2", "lat": 36.21, "lng": 37.11, "goodHitM": 50 }
  ]
}
```

The mission starts in flight over the selected airfield, at `altitudeM`, and
routes to the range centre (the average of the targets). A second point returns
to the airfield. Each target gets a visible cluster (warehouse, containers and
barrels) at its coordinates, the briefing lists them, and the F10 range menu can
mark them with smoke.

## MOOSE and range scoring

The range script uses MOOSE `RANGE`, so a generated training mission only
scores passes when MOOSE is embedded in it. Set the path explicitly:

```env
DCSMANAGER_MOOSE_LUA=D:\DCS Mod\Tech\Moose.lua
```

The manager also looks in `Saved Games\DCS\Scripts\Moose.lua`,
`Saved Games\DCS\Mods\Tech\Moose\Moose.lua` and under the detected DCS install.
Tested with MOOSE 2.9.19 (released 2026-10-11); MOOSE identifies itself by
commit hash, not by release number, so note the `MOOSE GITHUB Commit Hash ID`
line in `dcs.log` when reporting a scoring problem.
When no MOOSE file is found, the mission is still generated and playable with
visible targets, but the response contains a warning and range scoring stays
inactive. The mission-start trigger uses **DO SCRIPT FILE** to run
`l10n/DEFAULT/dcsmanager-range.lua`. That file defines `DCSM_TRAINING = true`,
sets `DCSM_RANGE_CONFIG`, then runs `dcs-lua/Missions/dcsmanager-range.lua`.
The script is stored as a file on purpose: DCS truncates large DO SCRIPT strings,
which breaks MOOSE loading with `'=' expected near '<eof>'`.

The MOOSE file is read locally and embedded in the `.miz` as that Lua file; it is
not shipped in the manager installer. A 9.8 MB MOOSE makes the mission about
10 MB uncompressed.

The generated mission uses the standalone mission script, which needs a UDP
transport. Run `dcsmanager install-lua` so the hook can provide the GUI bridge,
and disable the **global** range scoring (`dcsmanager_range_enabled = false`)
when you fly generated missions: otherwise the hook and the embedded mission
script would create two RANGE objects and score each pass twice. The landing
part of the hook can stay enabled; it also keeps the bridge available.

## Generated file

The `.miz` is a zip containing:

- `mission` — one player aircraft (`Client`), route and trigger rules;
- `options`, `warehouses`, `theatre`;
- `l10n/DEFAULT/dictionary` — briefing and training flag;
- `l10n/DEFAULT/dcsmanager-range.lua` — MOOSE and the range script, loaded as a
  mission-start DO SCRIPT FILE (`mapResource` key `ResKey_1`);
- `l10n/DEFAULT/mapResource`.

Names are sanitised. An existing filename is never overwritten: `Mission.miz`,
`Mission (2).miz`, etc.

## Coordinates

DCS missions store map X/Y, not latitude/longitude. The generator embeds the
Transverse Mercator parameters used by pydcs for Caucasus, Nevada, Persian Gulf,
Normandy, The Channel, Syria, Marianas, South Atlantic, Sinai, Kola,
Afghanistan, Iraq and Cold War Germany. Airfield coordinates come from the same
catalogue as the Aerodromes page (embedded data plus DCS terrain files when
available).

## Limits

- One player slot, **F/A-18C only** with an embedded air-to-ground payload; no
  AI wingman, threats or carriers yet.
- Targets are both physical static objects and MOOSE scoring coordinates. Each
  point gets a warehouse, a container and barrels; no strafe pit or AI threat is
  generated, and the F10 range menu can smoke them.
- Air start only; the airfield is the reference point, not a runway/parking
  slot.
- The .miz structure comes from a minimal template; complex mission features
  (weather, triggers, multiple groups, scripts) are not exposed.
- MOOSE is embedded at generation time, so updating MOOSE requires regenerating
  the mission.
