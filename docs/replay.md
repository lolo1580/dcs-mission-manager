# Mission replay

The **Replay** page is a read-only 2D view of the position samples the tracker
already stores. It replaces the removed live map with something a squadron can
use after a flight: where the aircraft and vehicles went, when a unit was lost,
and how the sortie unfolded.

Replay is available on the **desktop** profile. The server receives mission
events and debriefs, but not raw position samples, so it has no telemetry to draw
yet.

## Where the data comes from

Every `DCSMANAGER_TRACK_INTERVAL` (3 seconds by default), `internal/tracker`
writes one row per known unit into `track_positions`. Destroyed or despawned
units are copied into `losses` with their last known position.

Samples are kept for `DCSMANAGER_TRACK_RETENTION` (24 hours by default). The
tracker prunes older rows once an hour. The Replay page shows the effective
retention in its empty state; changing the variable requires a restart.

## API

```
GET /api/missions/{id}/track?limit=4000&units=unit-1,unit-2
```

- `limit` is a **global** point budget (100–20000, default 4000).
- `units` optionally restricts the response to the given unit ids. The UI uses
  it to refetch one selected unit with a larger budget (`limit=12000`).
- The response contains the mission, `from`/`to`, the per-unit metadata and
  points, the losses and a `truncated` flag.

Long tracks are decimated **server-side** with a row-number step, proportional
to each unit's sample count. The first and last sample of every unit are always
kept, so a track still reaches the last known position. A mission without
samples returns an empty `units` array and the configured retention, not an
error.

The route is additive: older clients can keep using `/api/history/missions`.

## UI

- Timeline with play/pause, a scrubbing slider and speeds ×1, ×10, ×60 and ×300.
- One line per unit, coloured by coalition; the ownship is thicker.
- Losses are drawn as crosses.
- The legend filters units. With exactly one visible unit, **Load full detail**
  refetches that unit at higher resolution.
- The HUD shows the selected mission time, altitude, heading and visible unit
  count.

## Tests

- `backend/internal/db/tracking_test.go` covers decimation, the global budget,
  the unit filter, empty missions and losses.
- `backend/internal/api/track_test.go` covers the HTTP shape, errors, the limit
  clamp and the no-database case.
- `frontend/tests/helpers.test.js` covers the projection bounds and timeline
  interpolation.

## Limitation

Telemetry is not uploaded to the server in 2.2. A server-side replay would need
either a positions upload (with its own storage budget and retention) or a
snapshot archive attached to the mission; both are deliberately deferred.
