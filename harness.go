package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Harness describes one coding agent. Each runs in its own guest with a
// private home, its own tools volume and its own snapshot. Descriptors choose
// tools, hosts and managed settings; config.go still owns every mount.
type Harness struct {
	Name  string // command, container, volume and version stamp suffix
	Title string // short label in menus and the wizard
	Help  string // command description in help and completion

	Package string // pinned npm spec, installed into /tools/<Name>

	// Usage and Args describe native arguments in help and completion.
	Usage string
	Args  []string

	// Hosts are allowed for this harness in API-only mode.
	Hosts []string

	// Credentials is the host login file. It is never mountable. Import says
	// whether ClankBox may copy it into the guest; otherwise LoginHint says
	// how to sign in.
	Credentials string
	Import      bool
	LoginHint   string

	Instructions string // host instruction file for "Inherit host agents.md"
	Skills       string // host skill directory for "Inherit host skills"

	// Policy writes read-only managed settings for API-only mode into setup
	// and returns where to mount them. nil means the harness has none.
	Policy func(c Config, setup string) (target string)

	// Argv builds the guest command. nil means /tools/<Name>/bin/<Name> args...
	Argv func(c Config, guest string, a []string) guestCommand

	SSH bool // can serve `clankbox ssh setup`
}

var harnesses = []Harness{
	{
		Name: "claude", Title: "Claude", Help: "Run Claude Code",
		Package:     "@anthropic-ai/claude-code@2.1.347",
		Hosts:       []string{"api.anthropic.com", "claude.ai", "claude.com", "platform.claude.com", "console.anthropic.com", "sso.claude.com"},
		Credentials: ".claude/.credentials.json", Import: true,
		Instructions: ".claude/CLAUDE.md", Skills: ".claude/skills",
		Policy: claudePolicy,
		SSH:    true,
	},
	{
		Name: "codex", Title: "Codex", Help: "Run Codex",
		Package:     "@openai/codex@0.179.0",
		Hosts:       []string{"api.openai.com", "chatgpt.com", "auth.openai.com", "auth0.openai.com", "files.oaiusercontent.com", "uploads.openai.com"},
		Credentials: ".codex/auth.json", Import: true,
		Instructions: ".codex/AGENTS.md", Skills: ".codex/skills",
		Policy: codexPolicy,
		SSH:    true,
	},
	{
		Name: "opencode", Title: "OpenCode", Help: "Run OpenCode",
		Package: "opencode-ai@1.19.6",
		Usage:   "[web|run MESSAGE]", Args: []string{"web", "run"},
		// OpenCode's own catalog and provider. Approve other providers' API
		// hosts as sites, for example api.deepseek.com.
		Hosts:       []string{"opencode.ai", "models.dev"},
		Credentials: ".local/share/opencode/auth.json", Import: true,
		Instructions: ".config/opencode/AGENTS.md", Skills: ".config/opencode/skills",
		Policy: opencodePolicy,
		Argv:   opencodeArgv,
	},
}

// Retired harnesses keep their container, volume and version names so reset,
// delete and stop still clean up old sandboxes.
var retiredHarnesses = []string{"dsh"}

// sharedSkills belongs to no single harness.
const sharedSkills = ".agents/skills"

func harness(name string) (Harness, bool) {
	i := slices.IndexFunc(harnesses, func(h Harness) bool { return h.Name == name })
	if i < 0 {
		return Harness{}, false
	}
	return harnesses[i], true
}

func harnessNames(keep func(Harness) bool) []string {
	var names []string
	for _, h := range harnesses {
		if keep == nil || keep(h) {
			names = append(names, h.Name)
		}
	}
	return names
}

// Derived lists, in harness order.
var agents = harnessNames(nil)
var sshAgents = harnessNames(func(h Harness) bool { return h.SSH })
var importable = harnessNames(func(h Harness) bool { return h.Import })
var creds, packages, instructionFiles, instructionTitles, skillDirs, inheritable = derive()
var providers = func() map[string][]string {
	m := map[string][]string{}
	for _, h := range harnesses {
		m[h.Name] = h.Hosts
	}
	return m
}()

func derive() (creds, packages, instructions, titles, skills, inheritable []string) {
	skills = []string{sharedSkills}
	for _, h := range harnesses {
		creds = append(creds, h.Credentials)
		packages = append(packages, h.Package)
		if h.Instructions != "" {
			instructions = append(instructions, h.Instructions)
			titles = append(titles, h.Title)
		}
		if h.Skills != "" {
			skills = append(skills, h.Skills)
		}
	}
	return creds, packages, instructions, titles, skills, append(slices.Clone(instructions), skills...)
}

func instructionFile(rel string) bool { return slices.Contains(instructionFiles, rel) }

func usage(cmd string, names []string) string { return cmd + " [" + strings.Join(names, "|") + "]" }

// The SSH agent when none was chosen. Its alias has no agent suffix.
const defaultSSHAgent = "codex"

var commands = strings.Join(append(append([]string{"ssh"}, agents...), "enter", "run", "config", "init", "info", "list", "stop", "restart", "reset", "delete", "update", "doctor", "version", "completion"), " ")

func harnessHelp() string {
	var s string
	for _, h := range harnesses {
		if h.Usage != "" {
			s += "\n  " + h.Name + " " + h.Usage + "  " + h.Help
		}
	}
	return s
}

// Mount machine-level requirements rather than changing the private agent home.
// These controls apply to normal CLI and SSH harness launches.
func harnessPolicy(c Config, agent string) []string {
	h, ok := harness(agent)
	if !ok || h.Policy == nil {
		return nil
	}
	setup := dir(c.Root) + "/managed-" + agent
	check(os.MkdirAll(setup, 0700))
	return []string{"-v", setup + ":" + h.Policy(c, setup) + ":ro,nosuid,nodev"}
}

func claudePolicy(c Config, setup string) string {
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
	return "/etc/claude-code"
}

func codexPolicy(c Config, setup string) string {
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
	return "/etc/codex"
}

// OpenCode reads /etc/opencode last, over the guest's own configuration.
// The HTTPS gateway still enforces network access; this only turns tools off.
func opencodePolicy(c Config, setup string) string {
	settings := map[string]any{"share": "disabled", "autoupdate": false}
	if !c.AllowAgentWebTools {
		settings["permission"] = map[string]string{"webfetch": "deny", "websearch": "deny"}
	}
	write(setup+"/opencode.json", encode(settings))
	return "/etc/opencode"
}

type guestCommand struct {
	argv    []string
	stdin   io.Reader // nil means the terminal
	stdout  io.Writer // nil means the terminal
	cleanup func()
}

// opencode web listens on guest loopback behind basic auth. The relay exposes
// it only on host loopback, and the password arrives on stdin so it stays out
// of Podman's arguments.
func opencodeArgv(c Config, guest string, a []string) guestCommand {
	if len(a) == 0 || a[0] != "web" {
		return guestCommand{argv: append([]string{"/tools/opencode/bin/opencode"}, a...)}
	}
	for _, arg := range a[1:] {
		for _, flag := range []string{"--hostname", "--port", "--mdns", "--mdns-domain", "--cors"} {
			require(arg != flag && !strings.HasPrefix(arg, flag+"="), "managed OpenCode web options")
		}
	}
	b := make([]byte, 24)
	_, err := rand.Read(b)
	check(err)
	password := hex.EncodeToString(b)
	port, closeUI := browser(guest)
	script := `IFS= read -r OPENCODE_SERVER_PASSWORD
export OPENCODE_SERVER_PASSWORD
port=$1
shift
exec /tools/opencode/bin/opencode web --hostname 127.0.0.1 --port "$port" "$@"`
	fmt.Fprintln(os.Stderr, "OpenCode web sign-in: username opencode, password "+password)
	return guestCommand{
		argv:    append([]string{"/bin/sh", "-ec", script, "sh", port}, a[1:]...),
		stdin:   strings.NewReader(password + "\n"),
		stdout:  &browserOutput{out: os.Stdout, port: port, open: openBrowser, match: opencodeURL},
		cleanup: closeUI,
	}
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Only open the web interface on this session's loopback relay.
func opencodeURL(line, port string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(ansi.ReplaceAllString(line, "")), "Web interface:")
	want := "http://127.0.0.1:" + port + "/"
	if !ok || strings.TrimSpace(rest) != want {
		return ""
	}
	return want
}
