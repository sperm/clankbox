package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	p "path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

const image = "localhost/clankbox:0.1"
const systemPath = "/usr/local/bin:/usr/bin:/bin"
const toolPath = "/home/agent/.local/bin"
const recipe = `FROM docker.io/library/node:24-trixie
RUN apt-get update && apt-get install -y --no-install-recommends socat git python3 python3-venv build-essential ripgrep ca-certificates && rm -rf /var/lib/apt/lists/*
RUN mkdir -p /work /extra /tools /gateway /home/agent
ENV HOME=/home/agent PATH=` + toolPath + ":" + systemPath + `
ENTRYPOINT []
CMD ["/usr/bin/sleep","infinity"]
`

func has(kind, n string) bool {
	_, e := podOutput(kind, "exists", n)
	if e == nil {
		return true
	}
	if x, ok := e.(*exec.ExitError); ok && x.ExitCode() == 1 {
		return false
	}
	showCommandError(e)
	check(e)
	return false
}
func build() {
	progress("Building the sandbox image")
	d, e := os.MkdirTemp("", "clankbox")
	check(e)
	defer os.RemoveAll(d)
	write(d+"/Containerfile", recipe)
	pod("build", "--http-proxy=false", "-t", image, d)
}
func volume(n string) {
	if !has("volume", n) {
		pod("volume", "create", n)
	}
}
func provision(n string, i int, offline, force bool) {
	v := n + "-" + agents[i]
	stamp := base + "/" + n + "/" + agents[i] + ".version"
	b, _ := os.ReadFile(stamp)
	if !force && has("volume", v) && string(b) == packages[i] {
		return
	}
	require(!offline, "provision online first with clankbox update "+agents[i])
	progress("Installing " + agents[i] + " harness (" + packages[i] + ")")
	volume(v)
	pod("run", "--rm", "--http-proxy=false", "--security-opt=no-new-privileges", "-e", "PATH="+systemPath, "-v", v+":/install", image, "/usr/local/bin/npm", "install", "-g", "--prefix", "/install", packages[i])
	write(stamp, packages[i])
}
func snapshot(n string) string { return "localhost/" + n + ":private" }
func removeContainer(n string) {
	if has("container", n) {
		if out("inspect", "--format", "{{.State.Running}}", n) == "true" {
			check(stopContainer(n))
		}
		pod("rm", n)
	}
}
func erase(n string, c Config, remove bool) {
	for _, guest := range projectContainers(n) {
		removeContainer(guest)
		if has("image", snapshot(guest)) {
			pod("rmi", snapshot(guest))
		}
		os.Remove(dir(c.Root) + "/" + guest + ".json")
	}
	for _, a := range append(slices.Clone(agents), "home", "dsh-home", "claude-home", "codex-home", "shell-home") {
		if has("volume", n+"-"+a) {
			pod("volume", "rm", n+"-"+a)
		}
	}
	if remove {
		registerSSH(c, true)
		check(os.RemoveAll(dir(c.Root)))
	} else {
		for _, s := range agents {
			os.Remove(dir(c.Root) + "/" + s + ".version")
		}
		os.Remove(dir(c.Root) + "/state.json")
		c.Imports = nil
		write(file(c.Root), c.String())
	}
}
func login(n string, i int) {
	require(agents[i] != "dsh", "Sign in through the DSH web UI; host browser credentials are not imported")
	path := home + "/" + creds[i]
	require(mustPath(path) == path, "credential symlink")
	f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	check(e)
	defer f.Close()
	info, e := f.Stat()
	check(e)
	require(info.Mode().IsRegular(), "invalid credential")
	q := proc("exec", "-i", "-e", "PATH="+systemPath, "--workdir", "/home/agent", n, "/bin/sh", "-ec", `umask 077; test ! -L "$1"; mkdir -p "$1"; test ! -e "$2"; test ! -L "$2"; tmp=$(mktemp "$1/.import.XXXXXX"); cat > "$tmp"; mv -T "$tmp" "$2"`, "sh", p.Dir(creds[i]), creds[i])
	require(info.Size() <= 8<<20, "credential too large")
	q.Stdin = f
	check(q.Run())
}
func guestName(project, command string) string {
	if command == "ssh-server" {
		command = "codex"
	}
	if !slices.Contains(agents, command) {
		command = "shell"
	}
	return project + "-" + command
}

func projectContainers(project string) []string {
	return []string{project, project + "-shell", project + "-claude", project + "-codex", project + "-dsh"}
}

func launch(c Config, cmd string, a []string) {
	n := id(c.Root)
	d := dir(c.Root)
	offline := c.Network == "offline"
	i := slices.Index(agents, cmd)
	if cmd == "ssh-server" {
		i = slices.Index(agents, sshAgent(c))
	}
	if cmd == "update" {
		require(len(a) <= 1 && (len(a) == 0 || slices.Contains(agents, a[0])), "update [claude|codex|dsh]")
	}
	if !has("image", image) {
		require(!offline || cmd == "update", "missing base image, provision online first")
		build()
	}
	for j, h := range agents {
		if cmd == "update" && (len(a) == 0 || a[0] == h) || i == j {
			provision(n, j, offline && cmd != "update", cmd == "update")
		}
	}
	if cmd == "update" {
		return
	}
	progress("Preparing the sandbox")
	c.Inherit = c.inheritPaths()
	c.InheritHostSkills = false
	project := n
	n = guestName(project, cmd)
	if cmd == "ssh-server" {
		n = guestName(project, sshAgent(c))
	}
	guestPath := systemPath + ":/home/agent/.local/bin"
	if i >= 0 {
		guestPath = systemPath + ":/tools/" + agents[i] + "/bin:/home/agent/.local/bin"
	}
	privateHome := []string{"--http-proxy=false", "--userns=keep-id", "--user", strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()), "--cap-drop=all", "--security-opt=no-new-privileges", "--env", "HOME=/home/agent", "-v", n + "-home:/home/agent:U"}
	args := append([]string{"create", "--name", n, "--init", "-e", "PATH=" + guestPath}, privateHome...)
	volume(n + "-home")
	if i >= 0 {
		h := agents[i]
		args = append(args, "-v", project+"-"+h+":/tools/"+h+":ro")
	}
	args = append(args, c.mounts()...)
	dshPolicy := cmd == "dsh" && c.Network == "api" && !c.AllowAgentWebTools
	if cmd == "dsh" && (c.Mode != "hidden" || dshPolicy) {
		// DSH's first-use workspace normally uses the Documents directory.
		// Let its own registry initialize /work without rewriting existing state.
		setup := d + "/dsh-workspace"
		check(os.MkdirAll(setup, 0700))
		write(setup+"/workspace.mjs", `export const name = 'clankbox-workspace'
export const inject = ['workspaceRegistry', 'sessions']
export async function apply(ctx) {
  await ctx.workspaceRegistry.initializeDefault(async () => '/work')
}
`)
		write(setup+"/workspace.yml", `- insert:
    - id: clankbox-workspace
      name: /clankbox-workspace/workspace.mjs
`)
		if dshPolicy {
			write(setup+"/policy.mjs", `export const name = 'clankbox-web-policy'
export const inject = ['tools']
export function apply(ctx) {
  ctx.tools.guard(exec => ['web_search', 'web_fetch'].includes(exec.name)
    ? 'Web tools are disabled by ClankBox' : undefined)
}
`)
			write(setup+"/policy.yml", `- insert:
    - id: clankbox-web-policy
      name: /clankbox-workspace/policy.mjs
`)
		}
		args = append(args, "-v", setup+":/clankbox-workspace:ro,nosuid,nodev")
	}
	if c.Network != "full" {
		args = append(args, "--network=none")
	}
	if c.Network != "api" {
		for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "NODE_USE_ENV_PROXY", "NO_PROXY"} {
			args = append(args, "-e", key+"=")
		}
	}
	if c.Network == "api" {
		check(os.MkdirAll(d+"/proxy", 0700))
		agent := cmd
		if i >= 0 {
			agent = agents[i]
			args = append(args, harnessPolicy(c, agent)...)
		}
		defer serve(c, agent)()
		args = append(args, "-v", d+"/proxy:/gateway:ro")
		for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
			args = append(args, "-e", key+"=http://127.0.0.1:3128")
		}
		args = append(args, "-e", "NODE_USE_ENV_PROXY=1", "-e", "NO_PROXY=localhost,127.0.0.1")
	}
	state := d + "/" + n + ".json"
	old, _ := os.ReadFile(state)
	signature := encode(args)
	present := has("container", n)
	if present && out("inspect", "--format", "{{.State.Running}}", n) == "true" {
		check(stopContainer(n))
	}
	if len(c.Inherit) > 0 {
		// Let the guest user create mount points before the runtime does so as
		// root. Otherwise a new .codex directory prevents login and state writes.
		prep := append([]string{"run", "--rm", "--network=none", "--read-only"}, privateHome...)
		prep = append(prep, "-e", "PATH="+systemPath, "-w", "/home/agent", image, "/bin/sh", "-ec", `
			umask 077
			for target do
				parent=${target%/*}
				test ! -L "$parent" && test ! -L "$target" || { echo "unsafe inheritance target: $target" >&2; exit 1; }
				mkdir -p "$parent"
				if [ "$target" = .codex/AGENTS.md ] || [ "$target" = .claude/CLAUDE.md ]; then
					if [ ! -e "$target" ]; then touch "$target"; fi
					test -f "$target"
				else
					mkdir -p "$target"
				fi
			done`, "sh")
		pod(append(prep, c.Inherit...)...)
	}
	// Snapshots are private to each agent.
	if present && string(old) != signature {
		pod("commit", n, snapshot(n))
		pod("rm", n)
		present = false
	}
	if !present {
		img := image
		if has("image", snapshot(n)) {
			img = snapshot(n)
		}
		pod(append(args, img, "/usr/bin/sleep", "infinity")...)
		write(state, signature)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	defer finishContainer(n)
	defer finishProgress()
	progress("Starting the sandbox")
	pod("start", n)
	if c.Network == "api" {
		pod("exec", "-d", "-e", "PATH="+systemPath, n, "/usr/bin/socat", "TCP-LISTEN:3128,bind=127.0.0.1,reuseaddr,fork", "UNIX-CONNECT:/gateway/socket")
	}
	if i >= 0 && slices.Contains(c.Imports, agents[i]) {
		progress("Importing " + agents[i] + " login")
		login(n, i)
		saved := discover(c.Root)
		saved.Imports = slices.DeleteFunc(saved.Imports, func(agent string) bool { return agent == agents[i] })
		write(file(c.Root), saved.String())
	}
	if cmd == "ssh-server" {
		exe, e := os.Executable()
		check(e)
		pod("cp", exe, n+":/usr/local/bin/clankbox-sftp")
		// Debian resets PATH in /etc/profile. Restore the tool directories for
		// SSH login shells, including on containers created before SSH setup.
		profile := sshDir(c) + "/clankbox.sh"
		write(profile, `if [ "${CLANKBOX_SSH:-}" = 1 ]; then
    export PATH="`+guestPath+`:$PATH"
fi
`)
		check(os.Chmod(profile, 0644))
		pod("cp", profile, n+":/etc/profile.d/clankbox.sh")
		finishProgress()
		serveSSH(c, signals)
		return
	}
	if cmd == "restart" {
		finishProgress()
		fmt.Println("Restart verified")
		return
	}
	wd := "/home/agent"
	if c.Mode != "hidden" {
		wd = "/work" + strings.TrimPrefix(cwd, c.Root)
		for _, r := range c.Rules {
			if r.Mode == "hidden" && inside(r.Path, cwd) {
				wd = "/work"
			}
		}
	}
	var webOutput *browserOutput
	switch cmd {
	case "enter":
		a = []string{"/bin/bash", "--noprofile"}
	case "run":
		require(len(a) > 0, "run COMMAND")
	case "dsh":
		for _, arg := range a {
			for _, flag := range []string{"--profile", "--patch", "--from-default-profile", "--host", "--port", "--public-url", "--trusted-host", "--tls-cert", "--tls-key"} {
				require(arg != flag && !strings.HasPrefix(arg, flag+"="), "managed DSH options")
			}
		}
		var policy []string
		if dshPolicy {
			policy = []string{"--patch", "/clankbox-workspace/policy.yml"}
		}
		if len(a) > 0 && (a[0] == "--headless" || a[0] == "headless") {
			headless := append([]string{"/tools/dsh/bin/dsh", "headless"}, policy...)
			a = append(headless, a[1:]...)
		} else {
			if len(a) > 0 && a[0] == "web" {
				a = a[1:]
			}
			port, closeUI := browser(n)
			defer closeUI()
			webOutput = &browserOutput{out: os.Stdout, port: port, open: openBrowser}
			web := append([]string{"/tools/dsh/bin/dsh", "web"}, policy...)
			if c.Mode != "hidden" {
				web = append(web, "--patch", "/clankbox-workspace/workspace.yml")
			}
			web = append(web, "--host", "127.0.0.1", "--port", port, "--no-open")
			a = append(web, a...)
		}
	default:
		a = append([]string{"/tools/" + cmd + "/bin/" + cmd}, a...)
	}
	run := []string{"exec", "-i", "-w", wd}
	if slices.Contains(agents, cmd) {
		run = append(run, "-e", "PATH="+guestPath)
	}
	if t, _ := os.Stdin.Stat(); webOutput == nil && t.Mode()&os.ModeCharDevice != 0 {
		run = append(run, "-t")
	}
	q := proc(append(append(run, n), a...)...)
	q.Stdin = os.Stdin
	q.Stdout = os.Stdout
	if webOutput != nil {
		q.Stdout = webOutput
	}
	finishProgress()
	runForeground(q, signals)
}

// Mount machine-level requirements rather than changing the private agent home.
// These controls apply to normal CLI and SSH harness launches.
func harnessPolicy(c Config, agent string) []string {
	if agent != "codex" && agent != "claude" {
		return nil
	}
	setup := dir(c.Root) + "/managed-" + agent
	check(os.MkdirAll(setup, 0700))
	if agent == "codex" {
		requirements := "allow_remote_control = false\n"
		if !c.AllowAgentWebTools {
			requirements += "allowed_web_search_modes = [\"disabled\"]\n"
		}
		requirements += "[features]\napps = false\nplugins = false\nremote_plugin = false\n"
		if !c.AllowAgentWebTools {
			requirements += "browser_use = false\nbrowser_use_external = false\n"
		}
		requirements += "[mcp_servers]\n"
		write(setup+"/requirements.toml", requirements)
	} else {
		settings := map[string]any{
			"disableClaudeAiConnectors": true,
			"disableRemoteControl":      true,
			"disableArtifact":           true,
			"allowedMcpServers":         []string{},
		}
		if !c.AllowAgentWebTools {
			settings["permissions"] = map[string][]string{"deny": {"WebSearch", "WebFetch"}}
		}
		write(setup+"/managed-settings.json", encode(settings))
	}
	target := "/etc/codex"
	if agent == "claude" {
		target = "/etc/claude-code"
	}
	return []string{"-v", setup + ":" + target + ":ro,nosuid,nodev"}
}
