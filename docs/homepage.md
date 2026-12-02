# Homepage dashboard

DCS Manager exposes a small read-only JSON summary for
[Homepage](https://gethomepage.dev/) (`homepage.io` in everyday speech). The
endpoint is available in **server mode only** and requires a dedicated token.

## Create a token

1. Sign in to the server as a member or administrator.
2. Open **My profile → Desktop tokens**.
3. Choose **Homepage dashboard**, keep the recommended 365-day expiry, and
   create the token.
4. Copy the value once: it starts with `hp_` and is never shown again.

The token only works on `/api/homepage`. It cannot read `/api/sync` and cannot
be used as a session cookie.

## Endpoint

```bash
curl -H "X-API-Key: hp_..." http://192.168.30.21:8086/api/homepage
```

`Authorization: Bearer hp_...` is also accepted. The response is cached for 30
seconds and limited to 60 requests per minute per token.

```json
{
  "status": "ok",
  "version": "2.1.0",
  "mode": "server",
  "uptimeSeconds": 86400,
  "flights": 42,
  "pilots": 8,
  "lessons": 12,
  "fiches": 87,
  "quizzes": 9,
  "members": 8,
  "topPilot": "Alice",
  "topPoints": 420,
  "lastFlight": "Operation Tempest",
  "lastFlightAt": 1760000000000,
  "updatedAt": 1760000000000
}
```

`status` becomes `degraded` if the database cannot answer; the widget then
shows the dashboard as offline.

## Homepage configuration

```yaml
- DCS Manager:
    icon: dcs-manager.png
    href: http://192.168.30.21:8086
    description: Serveur escadrille
    widget:
      type: customapi
      url: http://192.168.30.21:8086/api/homepage
      refreshInterval: 30000
      headers:
        X-API-Key: hp_...
      mappings:
        - field: status
          label: Statut
          remap:
            - value: ok
              to: En ligne
            - any: true
              to: Hors ligne
        - field: version
          label: Version
        - field: flights
          label: Vols
          format: number
        - field: pilots
          label: Pilotes
          format: number
        - field: fiches
          label: Fiches
          format: number
        - field: topPilot
          label: Top pilote
        - field: lastFlightAt
          label: Dernier vol
          format: relativeDate
          locale: fr
```

Keep the token in `services.yaml` (not in Docker labels) so it does not appear
in `docker inspect`. Put Homepage behind HTTPS if it is not on the same trusted
LAN.
