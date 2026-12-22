# Harness descriptors

Steps 1-4 below are implemented in `harness.go`. Each harness is one entry in
`harnesses`; menus, help, completion, the wizard, SSH, container names, the
API-only allowlist and protected credential paths are derived from it.

## Descriptor

See `Harness` in `harness.go`. Required fields are `Name`, `Title`, `Help`,
`Package`, `Hosts` and `Credentials`. Optional hooks:

- `Policy` writes read-only managed settings for API-only mode (Claude, Codex).
- `Argv` builds the guest command (OpenCode web relay).

Retired harnesses (`retiredHarnesses`, currently `dsh`) keep their container,
volume and version names so reset, delete and stop still clean them up.

`.agents/skills` is shared, not owned by one harness, so it stays a global
inheritable path.

## What a new harness costs

**Basic support** is a descriptor with `Package`, `Hosts`, `Credentials` and
`Instructions`. ClankBox can run it, isolate it and restrict its network.

**Full support** also adds `Policy`, which needs updating whenever the
harness changes its managed-settings format.

| Harness | Policy | Notes |
| --- | --- | --- |
| Claude, Codex | `/etc/claude-code`, `/etc/codex` | Provider hosts are fixed |
| OpenCode | `/etc/opencode/opencode.json` | Read after user and project config, verified with 1.19.6. Provider hosts are approved per project |
| Gemini CLI | unverified | Has system settings at `/etc/gemini-cli` |
| Copilot CLI | unverified | GitHub sign-in and Copilot API hosts |

## Guardrails to keep

- **API-only mode without `Policy`.** Provider-hosted web search runs on the
  provider's side, through an allowed API host, so the gateway cannot block it.
  If `Policy` is nil and `AllowAgentWebTools` is false, API-only mode should
  refuse or warn instead of quietly allowing web search.
- **Per-provider hosts (OpenCode).** Provider hosts are not part of the
  harness; users approve them as HTTPS websites. A provider picker in the
  wizard could add them automatically later.
- **No mount changes from descriptors.** Descriptors pick tools, hosts and
  settings files; `config.go` still owns every mount, and `Policy` files mount
  read-only under `/etc`.
- **Existing names stay stable.** Container (`<id>-claude`), volume and version
  stamp names derive from `Name`, so existing sandboxes keep working.

## Status

Done: descriptors drive every harness-specific path, and OpenCode replaced
DSH. Next candidates are Gemini CLI and Copilot CLI.
