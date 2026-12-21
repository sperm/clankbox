# ClankBox

**Keep your clankers contained.** Experimental Linux CLI. Use disposable
projects and test accounts while evaluating it.

## Install on Arch Linux (x86_64)

Use the trusted download URL for the generated `install.sh` release asset.
The default install is for your account in `~/.local/bin`.

```sh
curl -fsSL "$INSTALL_URL" | bash
```

For all users, install in `/usr/local/bin` instead.

```sh
curl -fsSL "$INSTALL_URL" | sudo bash
```

From a checkout, build the same installer locally with Go 1.24+ and Make.

```sh
make dist
curl -fsSL "file://$PWD/dist/install.sh" | bash
```

The installer includes the CLI and checks its SHA-256 digest before replacing
an existing installation. Only use a trusted source, since the digest is part
of the script. It checks for `podman`, `shadow` and `passt`.
If any are missing it asks pacman to install just those packages, using
sudo or doas when needed. Review the transaction in your terminal.
Re-run the installer to upgrade. Existing project data stays in place.

Run ClankBox as your normal user, including after a system install.
Each user needs subordinate UID and GID ranges for rootless Podman.
If your shell cannot find a per-user install, add `~/.local/bin` to PATH.

## Tab completion

The installer places completions for Fish, Bash and Zsh under the install
prefix's `share` directory (or `$XDG_DATA_HOME` for a user install). Open a
new Fish shell and try `clankbox ssh stat<Tab>`. Bash uses bash-completion.
For a per-user Zsh install, add
`fpath=("${XDG_DATA_HOME:-$HOME/.local/share}/zsh/site-functions" $fpath)`
before running `compinit` in your `.zshrc`.

To load completions just for the current shell, use the matching command.

```sh
clankbox completion fish | source           # Fish
source <(clankbox completion bash)          # Bash
source <(clankbox completion zsh)           # Zsh after compinit
```

## First project

```sh
clankbox doctor
cd ~/Projects/my-app
clankbox claude
clankbox codex resume
clankbox dsh
clankbox dsh --headless "Review the tests"
```

Run `clankbox` for the menu or `clankbox config` to edit permissions.
Use **↑/↓** to move and **←/→** to change the current setting. **Enter**
opens the review or runs the selected action. Press **x** to remove a path
exception or website. **Esc** goes back. Changes take effect only after
you choose **Save permissions**.

Leave a Claude or Codex login import off to sign in inside the corresponding agent guest.
Copies go into that agent’s private home on its next launch and never overwrite
existing logins. Processes in that guest can read its own credentials.

* `init` creates a separate project here. Other commands find the nearest
  configured ancestor. `config`, `info` and `list` manage the saved settings.
* `enter` opens Bash. `run npm test` runs a command. A project permits one
  CLI session at a time. Containers use Podman’s init process and get five
  seconds to stop gracefully on exit, Ctrl+C or `clankbox stop`. The first
  launch after upgrading recreates older containers from a private snapshot
  while retaining project volumes. `restart` starts and checks the container
  then stops it again.
* `update [claude|codex|dsh]` explicitly downloads the versions pinned in
  config.go, even for an offline project. Run it before offline use. New
  versions require a new build. Provisioning uses a separate Debian-based
  Node image without project or home mounts. Agent sessions run unprivileged.
* `reset` erases the environment and logins. `delete` also removes settings.
  Both require confirmation. Neither reverts edits to project files.
* `--offline`, `--api-only`, `--readonly` precede the command and only tighten
  access. Native argument forwarding starts after the agent name.

## Agent isolation

Claude, Codex and DSH each use a separate per-project container, home volume,
tool volume and snapshot. The generic shell has its own guest. They share
only the configured project and additional mounts. Existing shared homes
and snapshots are retained on disk but are excluded from new guests. Sign in
again or select the appropriate login import in the configuration menu.

Use `clankbox dsh` for the browser UI or `clankbox dsh --headless TASK`
for a one-shot task. New DSH web profiles register `/work` as their default
workspace when project access is enabled. The web relay binds to host loopback and retains DSH's
native authentication. Configure the DSH API key in its own web UI. Importing
the host DSH store would copy the host browser signing secret, so that import
is disabled. DSH can read its own API key and browser signing
secret and can bypass its internal workspace policy. Podman enforces the
saved project permissions, including read-only and hidden mounts.
Avoid storing credentials in shared project files or inherited skills.

## Read-only instructions and skills

Run `clankbox config` in a project and toggle the **Inherit instructions** and **Inherit skills** entries with
**←/→**. Press **Enter** to review and choose **Save permissions**. Both inheritance settings start off and apply to both CLI and SSH sessions for that project.

* `~/.codex/AGENTS.md` shares your global Codex instructions.
* `~/.claude/CLAUDE.md` shares your global Claude instructions.
* `~/.agents/skills` shares your user skills.
* `~/.claude/skills` shares your Claude skills.
* `~/.codex/skills` shares the entire Codex skills directory, including
  `.system`. Leave this off if Codex should manage its own skills in the sandbox.

Use ←/→ to cycle through combinations of detected instruction files and skill
directories, including all available sources or none.

Each selected file or directory appears at the same relative path under
`/home/agent`. These mounts temporarily hide any guest files at those paths.
Turn a setting off to reveal the guest files again. If a selected host path
goes missing, disable it in `clankbox config` or restore it before launching.

Every sandbox process can read the selected content, including scripts and
any secrets stored alongside skills. Login imports remain separate. Use
`clankbox info` to check the saved selections. If SSH holds the project lock,
run `clankbox stop` before changing settings, then `clankbox ssh start` to reconnect.

## Experimental desktop SSH

Install OpenSSH and run these commands from the project directory with an
installed ClankBox binary.

```sh
clankbox ssh setup codex  # or claude
clankbox ssh status
```

Select the printed alias in the desktop SSH connection picker and open
`/work`. To check the connection independently, run `ssh ALIAS pwd`.
ChatGPT/Codex and Claude Desktop still need live validation. For each client,
verify a project edit, terminal command and reconnection before relying on it.

Setup provisions the selected agent (Codex by default) and adds an Include to `~/.ssh/config`. Each project
has its own client key and pinned host key. The local ProxyCommand starts a
rootless sandbox on demand over a Unix socket. SSH sessions share the selected agent’s CLI home and tools. To switch agents,
run `clankbox stop`, then `clankbox ssh setup claude` or `clankbox ssh setup codex`,
and resume with `clankbox ssh start`. Use the printed alias. The project lock
remains held until five minutes after the last disconnect. After idle
shutdown the next SSH connection starts the sandbox automatically.

An explicit `clankbox stop` disconnects clients and pauses SSH for this project,
so a desktop app retrying in the background cannot start the sandbox again.
CLI commands still work while SSH is paused. Run `clankbox ssh start` to
resume SSH and start the sandbox with its existing alias and keys.
`clankbox ssh status` and `clankbox list` distinguish paused SSH from idle
(stopped) and running SSH. Run `clankbox ssh remove` to remove the alias and keys. Reset clears guest data and retains registration. Delete
removes both.

Only remote execution is isolated. Desktop apps and local integrations keep
their host permissions. Agent, X11 and port forwarding are disabled. SSH
uses saved project permissions. API-only SSH allows the sites explicitly
approved in project settings. Authentication and helper downloads may fail
under restricted networking. Offline projects require prior provisioning
with `clankbox update codex` while online.

## Manage sandboxes from anywhere

```sh
clankbox list             # Show IDs and project paths for this user
clankbox list --delete    # Pick a sandbox with the arrow keys
clankbox delete ID        # Substitute the full ID from the list
clankbox delete --all     # Review and confirm deletion of every listed sandbox
```

A moved or missing project still appears in the list. Plain `clankbox delete`
targets the nearest configured project or opens the picker outside a project.
Close active sessions before deleting. The prompt defaults to Cancel.
Deletion removes the selected containers, private images, volumes, saved
logins and settings. It leaves project files and the shared base image intact.

## Boundaries

Settings use a generated TOML subset in
`~/.local/share/clankbox/projects/<id>/config.toml`. Use the wizard to edit.
Podman volumes store private home and tools. Mount changes trigger a local
image commit excluding volumes. Store secrets only in the private home.
The writable layer and snapshots can retain files written elsewhere.
System package installation is unavailable to unprivileged sessions.

Writable files in /work and /extra are live host files. Review changes before
running builds, hooks or scripts on the host. A mask hides contents but can
leave the name visible. Rules cannot overlap. Hidden project mode omits all
project mounts. Hard links, special files and many host mount boundaries
are rejected. Avoid concurrent host changes during validation and startup.
New sockets, bind aliases and race conditions are outside the tested coverage.
Containers share the host kernel. SELinux restrictions may prevent mounts.
ClankBox does not change host labels or firewall rules.

Full networking is the default. Offline and API modes use Podman network
none. API mode relays HTTPS CONNECT over a Unix socket to a host-side
gateway. It accepts public IPv4 destinations on port 443 with matching TLS
SNI. Only the selected agent gets automatic hosts. Claude uses api.anthropic.com,
Codex uses api.openai.com and chatgpt.com, DSH uses api.deepseek.com.
Shell and run get only user-approved sites. The proxy logs denials to stderr.
Use config to approve additional hosts, including login sites, and remove
temporary grants afterwards. Clients ignoring the proxy may fail.
Whole hosts are allowed. The gateway cannot inspect encrypted routes,
prevent domain fronting or stop uploads to allowed providers.

## Security regression tests

The maintainer test suites are kept locally. Run them as a regular user in
a disposable Arch VM. Neither target needs an agent account or an API key.

* `make test-security-local` checks mount rules, protected paths, Podman
  launch arguments with a stand-in executable, provider allowlists, DNS
  policy and HTTPS forwarding. It uses in-memory connections for both
  approved and rejected TLS requests.
* `make test-security` runs those checks and then requires real rootless
  Podman and OpenSSH. It tests key rejection, PTYs, guest SFTP, concurrent
  connections, crash recovery, idle shutdown, explicit stop, restart,
  Ctrl+C, SIGTERM and config preservation.
  It builds the shared base image if missing, which needs internet
  access. It fails if Podman or a required check is unavailable.

The live suite creates two temporary projects with synthetic data and a
separate ClankBox registry. It checks file and directory masks, read-only
mounts, hidden projects, DSH home and file mode isolation, process privileges, offline routing, explicit API
gateway denials, private home isolation and deletion. It checks that project
files and the second sandbox survive deleting the first. It cleans up its
own resources on normal completion or test failure, leaving the base image
cached. A forced stop can interrupt cleanup. The log includes both test IDs.

These tests cover specific isolation guarantees. They do not certify
kernel isolation, secure erasure of disk blocks or live provider access.

## Development and release checks

With the local maintainer test suites present, `make test` runs unit tests,
vet and the lightweight terminal wizard tests.
`make test-installer` builds the full Bubble Tea binary and exercises both
install scopes with simulated package management and Podman in a temporary
directory. `make dist` packages that binary into `dist/install.sh`. Attach
this file to a GitHub release. The template under packaging is incomplete
without the binary. For a private release, collaborators with authenticated
GitHub CLI access can run `gh release download -p install.sh -O - | bash`
from the checkout.

Run `bash tests/podman.sh` after `make test` on Arch Linux.
It provisions a disposable project and leaves it for diagnosis on failure.
Before release verify each pinned harness, login, streaming, resume,
LAN isolation, additional mounts, gateway approvals and
denials, shell and dependency persistence after reboot, and snapshot recovery.
No provider compatibility or distribution certification is claimed.
