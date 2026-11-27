# Player-profile backup

The manager saves the parts of DCS's `Saved Games` folder that are painful to
lose into a portable zip (a `manifest.json` plus a `files/` tree). The same
engine is used by the **Settings > Player profile backup** page, the REST API
and the `dcsmanager backup` / `dcsmanager restore` CLI commands.

## Categories

| Id | Contents | Default |
|---|---|---|
| `logbook` | `MissionEditor/logbook.lua`, `MissionEditor/modules.lua` | yes |
| `input` | `Config/Input` (control bindings) | yes |
| `config` | `Config/options.lua`, `Config/dcsmanager.cfg` | yes |
| `scripts` | `Scripts` (`Export.lua`, hooks) | yes |
| `kneeboard` | `Kneeboard` | no, large |
| `missions` | `Missions` | no, large |
| `mods` | `Mods`, `Mods.disabled` | no, large |
| `liveries` | `Liveries` | no, large |

Archives are stored beside the database, under `data/backups/` in a portable
build and in the per-user data folder for an installed build. A restore always
writes a `.prerestore.zip` safety copy of the current state before touching
Saved Games, and refuses to run while DCS is running.

## Scheduled backups

The **Scheduled backup** block in the same settings page stores its schedule in
`settings.json`:

```json
{
  "backup": {
    "auto": true,
    "interval": "daily",
    "hour": 3,
    "retention": 5,
    "categories": ["logbook", "input", "config", "scripts"],
    "mappings": true,
    "lastRun": 1795811251375,
    "lastResult": "dcsmanager-auto-20261127-212731.zip: 5 file(s), 1.4 KB"
  }
}
```

- `interval` is `daily` or `weekly`; `hour` is local time (0–23).
- `retention` keeps the newest N **scheduled** archives. Manual archives and
  `.prerestore.zip` safety copies are never pruned.
- `mappings` also creates a separate `Config/Input` archive.
- A scheduled archive is tagged `auto` in its manifest and named
  `dcsmanager-auto-YYYYMMDD-HHMMSS.zip` (mappings:
  `dcsmanager-mappings-auto-…zip`).
- The scheduler runs once at startup and then every five minutes. A failed run
  records `lastResult` and is retried after 30 minutes.

## Restore mappings by aircraft

`Config/Input` contains one folder per aircraft plus global files such as
`disabled.lua`. The mapping restore dialog can restore only selected aircraft:

```
POST /api/backup/mappings/restore
{ "name": "dcsmanager-mappings-20261127-212639.zip",
  "dryRun": false,
  "aircraft": ["F-16C_50"] }
```

When `aircraft` is empty the whole archive is restored (including root files).
When it is non-empty, only `Config/Input/<selected aircraft>/…` entries are
restored; `disabled.lua` and other root files are left untouched. Older archives
that did not record their aircraft in the manifest have their folder list
derived from the zip entries, so the dialog still offers a filtered restore.

## API summary

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/backup/categories` | Category catalogue and defaults |
| `GET` | `/api/backup` | List stored archives |
| `POST` | `/api/backup` | Create a manual profile archive (`{categories}`) |
| `GET` | `/api/backup/settings` | Read the schedule |
| `PUT` | `/api/backup/settings` | Save the schedule |
| `POST` | `/api/backup/restore` | Restore a profile archive (`{name, dryRun}`) |
| `GET` | `/api/backup/mappings` | Inventory `Config/Input` and mapping archives |
| `POST` | `/api/backup/mappings` | Create a mapping archive (`{aircraft}`) |
| `POST` | `/api/backup/mappings/restore` | Restore mappings (`{name, dryRun, aircraft}`) |
| `GET` | `/api/backup/download/{name}` | Download an archive |

The settings endpoints are desktop-only; a server archive is managed by its
Docker volume instead.
