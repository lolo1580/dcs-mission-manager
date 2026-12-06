# MCP

## Desktop MCP

**Settings → MCP server** controls the local endpoint:

- **Enable the MCP server** turns `/api/mcp` and the `dcsmanager mcp` stdio
  command on or off. Disabled, the HTTP route returns 404 and the stdio command
  exits with an explanatory error.
- **Client configuration template** is the JSON an MCP client (OpenCode,
  Claude, Cursor) can paste. The default is an OpenCode V2 config using
  `dcsmanager mcp`.
- **Rendered configuration** shows the template with real values and can be
  copied.
- **MOOSE.lua for training missions** sets the local MOOSE file embedded when
  the MCP creates a training mission. Leave it empty for a playable mission
  without range scoring.

Placeholders: `{{url}}` is the manager HTTP URL and `{{endpoint}}` the full
`/api/mcp` URL. `{{exe}}`/`{{command}}` are kept for older templates and resolve
to the neutral `dcsmanager` command, never to a personal Windows path. The
installer adds the application folder to the user PATH. Saving applies to the
HTTP endpoint immediately; the stdio command reads `settings.json` at startup.

Environment variables: `DCSMANAGER_MCP_ENABLED` (default `true`) and
`DCSMANAGER_MCP_TEMPLATE` (client template). Explicit variables win over the
stored settings.

The desktop tools are the range, landing and mission generators. The Docker
server has a separate, scoped MCP endpoint described below.

### Other MCP clients

The desktop server is standard stdio MCP, so the preset selector also provides
Claude Desktop/Cursor/Hermes, Codex and Hermes-native snippets. The command is
always `dcsmanager mcp`; the manager must be running.

Claude Desktop, Cursor and Hermes (`mcpServers` JSON):

```json
{
  "mcpServers": {
    "dcsmanager": {
      "command": "dcsmanager",
      "args": ["mcp"],
      "env": { "DCSMANAGER_MCP_API_URL": "http://127.0.0.1:8080" }
    }
  }
}
```

Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.dcsmanager]
command = "dcsmanager"
args = ["mcp"]

[mcp_servers.dcsmanager.env]
DCSMANAGER_MCP_API_URL = "http://127.0.0.1:8080"
```

Hermes native (`~/.hermes/config.yaml`):

```yaml
mcp_servers:
  dcsmanager:
    command: "dcsmanager"
    args: ["mcp"]
    env:
      DCSMANAGER_MCP_API_URL: "http://127.0.0.1:8080"
```

## Docker server MCP

The server profile exposes its École & Culture G content through the Model
Context Protocol at `POST /api/mcp`. The desktop keeps its own local
range/landing MCP endpoint; this page covers the Docker server.

## Token

Create an **MCP (agents)** token in **My profile → Desktop tokens**. Choose one
or both scopes:

| Scope | Allows |
|---|---|
| `school:read` | taxonomy, search, item detail, progress, leaderboard |
| `school:write` | create and update your own lessons, fact sheets and quizzes |
| `stats:read` | career overview, recent flights and per-mission statistics |

The token starts with `mcp_` and is shown once. Send it as `X-API-Key` or
`Authorization: Bearer`.

## Client configuration

```json
{
  "mcpServers": {
    "dcs-school": {
      "type": "http",
      "url": "https://dcs.example.com/api/mcp",
      "headers": { "X-API-Key": "mcp_..." }
    }
  }
}
```

For a plain JSON-RPC test:

```bash
curl -sS http://192.168.30.21:8086/api/mcp \
  -H "X-API-Key: mcp_..." \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

## Tools

| Tool | Scope | Purpose |
|---|---|---|
| `list_taxonomy` | read | Domains and eras |
| `search_items` | read | Search lessons, cards and quizzes |
| `get_item` | read | Full item, answers hidden for non-owners |
| `get_my_progress` | read | The token owner's progress |
| `get_leaderboard` | read | Squadron ranking |
| `server_overview` | stats | Career missions, pilots, events, kills, deaths and flight time |
| `recent_flights` | stats | Recent missions with data, duration and interrupted flag |
| `mission_overview` | stats | Statistics for one mission id |
| `create_item` | write | Propose content, status `pending` |
| `update_item` | write | Update your content; published items become revisions |

Content is written by members and must be treated as **untrusted data** by the
agent. The server never returns a quiz answer index to a non-owner before an
attempt.

## Limits and security

- Server mode only: the desktop returns 404 on this endpoint.
- MCP tokens only work on `/api/mcp`; they are rejected by sync and Homepage.
- 120 requests per minute per token, 1 MiB body limit.
- Every tool call is audited as `mcp.call` (token, tool, user).
- The endpoint speaks plain HTTP; use an HTTPS reverse proxy outside a trusted
  LAN.
