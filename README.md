# ClankBox

**Keep your clankers contained.** ClankBox runs coding agents in per-project,
rootless Podman containers, each with a private guest home, so agents see only
the project files and mounts you allow. It is experimental: use a disposable
project and a test account.

## Supported harnesses

Each runs in its own container with a private home; the shell
(`clankbox enter`) gets its own as well.

| Harness | Run |
| --- | --- |
| Claude | `clankbox claude` |
| Codex | `clankbox codex` (supports `resume`) |
| OpenCode | `clankbox opencode`, `clankbox opencode web` (browser UI) or `clankbox opencode run TASK` |

## Quickstart

On **Arch Linux x86_64**, run this as your normal user:

```sh
bash -o pipefail -c 'curl -fsSL https://github.com/sperm/clankbox/releases/latest/download/install.sh | bash' && \
  export PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:$PATH"
```

The installer recommends updating Arch and asks before installing. Check
rootless Podman, then start Codex in a disposable project. On first launch,
review the project's permissions and choose **Save permissions**.

```sh
clankbox doctor
mkdir -p ~/Projects/clankbox-demo && cd ~/Projects/clankbox-demo
clankbox codex
```

## Installation options

The default install goes to `~/.local/bin`. The installer verifies the CLI's
SHA-256 digest and asks pacman to install missing `podman`, `shadow` and
`passt` packages via sudo or doas. Each user needs subordinate UID/GID ranges
for rootless Podman; rerun the installer to upgrade. Pipe the same URL to
`sudo bash` for a `/usr/local/bin` install, then run ClankBox as your normal
user. Per-user installs also configure PATH for future Fish, Zsh and Bash
sessions.

To build from source, use a checkout with Go 1.24+ and Make:

```bash
make dist
bash dist/install.sh
```

## Tab completion

The installer adds Fish, Bash and Zsh completions under the install prefix's
`share` directory (`$XDG_DATA_HOME` for user installs). For a per-user Zsh
install, add
`fpath=("${XDG_DATA_HOME:-$HOME/.local/share}/zsh/site-functions" $fpath)`
before `compinit` in `.zshrc`. To load completions now:

```sh
clankbox completion fish | source           # Fish
source <(clankbox completion bash)          # Bash
source <(clankbox completion zsh)           # Zsh after compinit
```

## Using a project

From the project directory, launch an agent:

```sh
clankbox claude
clankbox codex resume
clankbox opencode web
clankbox opencode run "Review the tests"
```

Run `clankbox` for the menu or `clankbox config` to edit permissions. **↑/↓**
moves, **←/→** changes a setting, **Enter** reviews or runs the selected action,
**x** removes a path exception or website, and **Esc** goes back. Changes apply
only after **Save permissions**.

Leave a Claude or Codex login import off to sign in inside that agent's guest.
Copies go into the agent's private home on its next launch and never overwrite
existing logins; guest processes can read their own credentials.

- `init` starts a project; other commands use the nearest configured ancestor.
  `config`, `info` and `list` manage settings.
- `enter` opens Bash and `run npm test` runs one command. A project runs one CLI
  session at a time. Containers stop gracefully within five seconds on exit,
  Ctrl+C or `clankbox stop`. The first launch after an upgrade recreates older
  containers from a private snapshot, keeping project volumes. `restart`
  starts, checks and stops the container.
- `update [claude|codex|opencode]` downloads pinned tool versions even for
  offline projects; run it before going offline. New versions need a new build.
  Provisioning uses a separate Debian-based Node image without project or home
  mounts, and agent sessions run unprivileged.
- `reset` erases the environment and logins; `delete` also removes settings.
  Both ask for confirmation and neither reverts project-file edits.
- `--offline`, `--api-only` and `--readonly` precede the command and only
  tighten access. Native arguments follow the agent name.

## Agent isolation

Harnesses and the shell each get a separate per-project container, home volume,
tools and snapshot. They share only the configured project and extra mounts.
Existing shared homes and snapshots stay on disk but are excluded from new
guests; sign in again or choose the right login import.

`clankbox opencode web` runs OpenCode's web server on guest loopback behind
basic auth. Each launch prints a fresh password for the username `opencode`; the
relay binds to host loopback and opens the browser. Web options that change the
listener (`--hostname`, `--port`, `--mdns`, `--cors`) are refused. OpenCode works
with many model providers. In API-only mode, approve your provider's API host
under websites, for example `api.deepseek.com`. A model server on the host, such
as Ollama, is not reachable in API-only or offline mode.

DSH was replaced by OpenCode. `clankbox dsh` explains the change, and `reset` or
`delete` still remove old DSH containers, volumes and settings. Avoid storing
credentials in shared project files or inherited skills.

## Read-only instructions and skills

In `clankbox config`, toggle **Inherit host agents.md** and **Inherit host
skills** with **←/→**, then choose **Save permissions**. Both start off and
apply to CLI and SSH sessions.

- `~/.codex/AGENTS.md`, `~/.claude/CLAUDE.md`, `~/.config/opencode/AGENTS.md` —
  global instructions.
- `~/.agents/skills`, `~/.claude/skills`, `~/.codex/skills`,
  `~/.config/opencode/skills` — skills. The Codex directory includes `.system`,
  so leave it off if Codex should manage its own.

Use **←/→** to cycle through detected instruction files; the skills toggle
shares all four directories. Selected files appear at the same relative paths
under `/home/agent`, hiding guest files there; turn the setting off to reveal
them, or disable it if a host path disappears.

Every sandbox process can read selected content, including secrets stored
beside skills. Login imports stay separate. `clankbox info` shows selections;
if SSH holds the project lock, run `clankbox stop`, change settings, then
`clankbox ssh start`.

## Experimental desktop SSH

Install OpenSSH and run, from the project directory:

```sh
clankbox ssh setup codex  # or claude
clankbox ssh status
```

Pick the printed alias in the desktop SSH connection picker and open `/work`
(`ssh ALIAS pwd` checks the connection). ChatGPT/Codex and Claude Desktop still
need live validation; for each, verify an edit, terminal command and
reconnection before relying on it.

Setup provisions the chosen agent (Codex by default), adds an Include to
`~/.ssh/config`, and gives each project its own client key and pinned host key.
A local ProxyCommand starts a rootless sandbox on demand over a Unix socket, and
sessions share the agent's CLI home and tools. Switch agents with
`clankbox stop`, then `clankbox ssh setup claude` (or `codex`), then
`clankbox ssh start`. The project lock is held for five minutes after the last
disconnect; idle shutdown lets the next connection start the sandbox.

Explicit `clankbox stop` disconnects clients and pauses SSH, so background
desktop-app retries cannot restart it; CLI commands still work. `ssh start`
resumes with the existing alias and keys, and `ssh status` and `list`
distinguish paused, idle and running SSH. `ssh remove` deletes the alias and
keys; reset clears guest data but keeps registration; delete removes both.

Only remote execution is isolated; desktop apps and local integrations keep
host permissions. Agent, X11 and port forwarding are disabled. SSH uses saved
permissions, and API-only SSH allows only approved sites. Authentication and
helper downloads may fail on restricted networks; offline projects need prior
provisioning with `clankbox update codex` while online.

## Manage sandboxes from anywhere

```sh
clankbox list             # Show IDs and project paths for this user
clankbox list --delete    # Pick a sandbox with the arrow keys
clankbox delete ID        # Substitute the full ID from the list
clankbox delete --all     # Review and confirm deletion of every listed sandbox
```

A moved or missing project still appears in the list. Plain `clankbox delete`
targets the nearest configured project or opens the picker outside one. Close
active sessions first. Deletion removes containers, private images, volumes,
saved logins and settings but leaves project files and the shared base image
intact.

## Boundaries

Settings live in a generated TOML subset at
`~/.local/share/clankbox/projects/<id>/config.toml`; edit them with the wizard.
Podman volumes hold private home and tools. Mount changes commit a local image
without volumes. Put secrets only in the private home; the writable layer and
snapshots can retain files written elsewhere. Unprivileged sessions cannot
install system packages.

`/work` and `/extra` are live host files, so review changes before host-side
builds, hooks or scripts. Masks hide content but can reveal names; rules cannot
overlap, and hidden-project mode omits all project mounts. Hard links, special
files and many mount boundaries are rejected. Avoid host changes during
validation and startup; sockets, bind aliases and races are untested. Containers
share the host kernel, SELinux may block mounts, and ClankBox does not change
host labels or firewall rules.

Full networking is the default; offline and API modes use Podman network none.
API mode relays HTTPS CONNECT over a Unix socket to a host gateway accepting
public IPv4:443 destinations with matching TLS SNI. Only the selected agent gets
automatic hosts (including for SSH): exact provider API, authentication and
file-service hostnames for Claude and Codex; `opencode.ai` and `models.dev` for
OpenCode, whose provider hosts you approve yourself. Shell
and run get only approved sites. Blocked hostnames are reported once per session
on exit (in the SSH supervisor log for SSH) and can be approved in config;
remove temporary grants afterwards. Clients ignoring the proxy may fail. Whole
hosts are allowed; the gateway cannot inspect encrypted routes, prevent domain
fronting or stop uploads to allowed providers.

In API-only mode, **Allow agent web tools** defaults to No. Read-only managed
Codex requirements and Claude settings disable hosted web tools and provider
integrations, and read-only OpenCode settings in `/etc/opencode` deny web fetch
and search and disable session sharing. Enabling the option permits
those tools while keeping Codex and Claude connector restrictions; full internet
mode uses normal harness settings. The HTTPS gateway independently enforces
direct network access, and processes with provider credentials can make their
own provider API requests.

## Testing and releases

Run the maintainer suites as a regular user in a disposable Arch VM; neither
needs an agent account or API key.

- `make test-security-local` checks mounts, protected paths, launch arguments,
  provider allowlists, DNS policy and HTTPS forwarding.
- `make test-security` adds real rootless Podman and OpenSSH checks, including
  key rejection, PTYs, guest SFTP, concurrency, crash recovery, lifecycle,
  signals and config preservation. It builds the base image if missing and
  fails when Podman or a required check is unavailable.

The live suite creates two temporary projects with synthetic data and its own
registry, checking masks, mount permissions, OpenCode isolation, routing and
deletion. It cleans up unless force-stopped and keeps the base image cached.
Neither suite certifies kernel isolation, secure disk erasure or live provider
access.

With the local suites present, `make test` runs unit tests, vet and terminal
wizard tests; `make test-installer` builds the full Bubble Tea binary and tests
both install scopes with simulated package management and Podman. `make dist`
creates `dist/install.sh` and `dist/clankbox-linux-amd64.gz`; publish both
together. Set `CLANKBOX_DIST_URL` when building to embed a release directory URL
(default: latest GitHub release). Run `bash tests/podman.sh` after `make test`
on Arch Linux; failure leaves a disposable project for diagnosis.

Before release, verify each pinned harness, login, streaming, resume, LAN
isolation, extra mounts, gateway approvals and denials, shell and dependency
persistence after reboot, and snapshot recovery. No provider compatibility or
distribution certification is claimed.
