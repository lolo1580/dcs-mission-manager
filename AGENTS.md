# DCS Manager

## Agent skills

### Issue tracker

Issues and specs live in GitHub Issues for `lolo1580/dcs-mission-manager`; use the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Workflow

Triage → spec/tickets → branch → TDD → verify → review → merge → release → deploy → retro. Quality gates, Definition of Done and which MCP servers to use (and which not to) are in `docs/agents/workflow.md`.

### Project skills

Repository-specific knowledge lives in `.opencode/skills/`: `dcs-manager` (map, commands, invariants), `dcs-sync` (document synchronization), `dcs-release` (tag, installer, image, VM), `dcs-lua` (telemetry scripts). Load the matching skill before changing that area.

### Triage labels

The five canonical roles keep their default names: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context repo: `GLOSSARY.md` and `docs/adr/` at the repository root. See `docs/agents/domain.md`.
