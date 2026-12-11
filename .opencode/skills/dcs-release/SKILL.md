---
name: dcs-release
description: Use when cutting a release, rebuilding the Windows installer, publishing the Docker image, or deploying the server to the VM.
---

# Release and deployment

Three artifacts come out of one version number: the Windows installer, the
Docker image, and the GitHub release. `VERSION` is the only source.

## Before tagging

```powershell
git status --short                     # must be clean
node tools/check-version.mjs          # VERSION, package.json, lock, .iss, .env.example, syso
cd backend; go test -race ./...; cd ..
cd frontend; npm ci; npm test; npm run build; cd ..
node tools/gen-lua-embed.mjs --check
node tools/check-lua.mjs --strict
```

Bump `VERSION` and every copy it tracks first. The release workflow refuses a
tag that does not match `VERSION`.

## Tag and release

```powershell
git tag -a v0.1.1 -m "DCS Manager 0.1.1"
git push origin v0.1.1
```

`.github/workflows/release.yml` then:

1. checks out the tag, re-runs the version check, the Lua embed check, Go tests
   and frontend tests;
2. builds the installer with `tools/build-installer.ps1`, smoke-tests the
   embedded application, builds a test installer and runs
   `tools/test-installer.ps1` (install, upgrade, uninstall, data retention);
3. publishes `DCSManager-Setup-<version>.exe` and `SHA256SUMS.txt`;
4. builds a multi-arch image (`linux/amd64`, `linux/arm64`) tagged `<version>`,
   `sha-<commit>` and, for a stable version, `latest`.

A 0.x version is a normal release, not a pre-release: the update checker only
sees normal releases. A suffix (`-rc.1`) makes it a pre-release and withholds
`latest`.

## Local installer

```powershell
pwsh -File tools/build-installer.ps1 -TestBuild
pwsh -File tools/test-installer.ps1
Get-FileHash dist/DCSManager-Setup-<version>.exe -Algorithm SHA256
```

`-TestBuild` writes to `dist/test` and sets `TestBuild=1` in Inno Setup, which
disables the DCS-side install so a CI run never touches a real installation.

Installer details that matter: `VersionInfoVersion` must be numeric
(`x.y.z.0`, computed by `tools/build-installer.ps1`), the uninstaller removes
only its own `PATH` entry, and `Uninstall` removes both `Hooks/dcsmanager.lua`
and `Hooks/dcsmanager-range.lua`.

## Deploy to the VM

Host: `ssh vm-opencode`, stack in `/home/laurent/project/dcs-manager`, port
`8086`, volume `dcsmanager_data`, `.env` mode `600`.

```bash
cd /home/laurent/project/dcs-manager
docker pull ghcr.io/lolo1580/dcs-mission-manager:sha-<commit>
docker tag  ghcr.io/lolo1580/dcs-mission-manager:sha-<commit> \
            ghcr.io/lolo1580/dcs-mission-manager:0.1.0
docker compose -f docker-compose.yml -f docker-compose.host.yml up -d
sleep 10
docker compose -f docker-compose.yml -f docker-compose.host.yml ps
curl -fsS http://127.0.0.1:8086/api/health
```

The host override uses `network_mode: host` because port 8080 is taken, hence
`DCSMANAGER_HTTP_ADDR=0.0.0.0:8086`.

Verify the data survived, without touching the production volume:

```bash
docker run --rm -v dcsmanager_data:/data --entrypoint /bin/sh alpine:3.23 -c '
  apk add --no-cache -q sqlite >/dev/null 2>&1
  sqlite3 /data/dcsmanager.db "select count(*) from missions;"
  sqlite3 /data/dcsmanager.db "select count(*) from users;"
  sqlite3 /data/dcsmanager.db "select count(*) from checklists;"
  sqlite3 /data/dcsmanager.db "select count(*) from debriefs;"
'
```

## HTTPS

Two supported paths: terminate TLS in a reverse proxy, or mount a certificate
and set `DCSMANAGER_TLS_CERT` / `DCSMANAGER_TLS_KEY`. Either way set
`DCSMANAGER_SECURE_COOKIES=true` and `DCSMANAGER_PUBLIC_URL=https://...` so reset
links are correct. The compose healthcheck tries HTTPS first, then HTTP.

## Rollback

Re-tag the previous `sha-<commit>` as `0.1.0` and recreate the container. The
named volume is never removed by `compose up`; deleting it destroys the
database.

Never run a restore test against the production volume: copy the archive and
restore into a throwaway volume (`docker volume create`).
