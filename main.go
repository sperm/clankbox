package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	p "path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

func main() {
	defer func() {
		if v := recover(); v != nil {
			if sig, ok := v.(interrupted); ok {
				os.Exit(128 + int(sig))
			}
			fmt.Fprintln(os.Stderr, "clankbox:", v)
			if e, ok := v.(*exec.ExitError); ok && e.ExitCode() > 0 {
				os.Exit(e.ExitCode())
			}
			os.Exit(1)
		}
	}()
	check(rootCommand().Execute())
}

func rootCommand() *cobra.Command {
	return &cobra.Command{
		Use:                "clankbox",
		Short:              "Keep your clankers contained.",
		DisableFlagParsing: true,
		ValidArgsFunction:  complete,
		Run:                func(_ *cobra.Command, args []string) { dispatch(args) },
	}
}

const commands = "ssh claude codex dsh enter run config init info list stop restart reset delete update doctor version completion"

func dispatch(a []string) {
	var flags []string
	for len(a) > 0 && slices.Contains(restrictions, a[0]) {
		flags = append(flags, a[0])
		a = a[1:]
	}
	cmd := ""
	if len(a) > 0 {
		cmd = a[0]
		a = a[1:]
	}
	switch cmd {
	case "completion":
		require(len(flags) == 0, "usage: clankbox completion fish|bash|zsh")
		completionScript(rootCommand(), a)
		return
	case "guest-sftp":
		guestSFTP()
		return
	case "ssh-server", "ssh-proxy":
		require(len(a) == 1, "project ID required")
		internalSSH(cmd, a[0])
		return
	case "help", "--help", "-h":
		fmt.Println("clankbox [--readonly] [--offline|--api-only] COMMAND [args...]\n" + commands + "\n\n  dsh [web|--headless TASK]  Run DSH in its private guest\n  completion SHELL    Print completions for fish, bash or zsh\n  stop                Stop this sandbox and pause SSH auto-start\n  ssh start           Resume SSH and start this sandbox\n  list [--delete]     List all sandboxes or pick one to delete\n  delete [ID|--all]   Delete the current sandbox, one by ID, or all after confirmation")
		return
	case "version":
		fmt.Println("0.1.0-dev")
		return
	case "doctor":
		checkInstallation()
		for _, tool := range []string{"ssh", "sftp"} {
			if _, e := exec.LookPath(tool); e != nil {
				fmt.Println("Missing SSH tool", tool)
			}
		}
		fmt.Println("Rootless Podman ready")
		return
	case "list":
		require(len(a) == 0 || len(a) == 1 && a[0] == "--delete", "usage: clankbox list [--delete]")
		listSandboxes(len(a) > 0)
		return
	case "delete":
		require(len(a) <= 1, "usage: clankbox delete [ID|--all]")
		if len(a) == 1 {
			deleteByID(a[0])
			return
		}
	case "reset":
		require(len(a) == 0, "usage: clankbox reset")
	}
	cwd = mustPath(cwd)
	c := discover(cwd)
	if cmd == "" {
		cmd = choose("Manage "+clean(c.Root), []string{"claude", "codex", "dsh", "enter", "config", "info", "all sandboxes", "stop", "restart", "update", "reset", "delete", "ssh"})
		if cmd == "ssh" {
			a = []string{choose("SSH", sshActions)}
		}
	}
	if cmd == "all sandboxes" {
		listSandboxes(true)
		return
	}
	require(slices.Contains(strings.Fields(commands), cmd), "unknown command, see --help")
	if cmd == "init" {
		require(!exists(file(cwd)), "already configured")
		c = Config{Root: cwd, Mode: "rw", Network: "full"}
	}
	name := id(c.Root)
	configured := exists(file(c.Root))
	if cmd == "delete" {
		if !configured {
			listSandboxes(true)
		} else {
			deleteSandboxes([]Config{c})
		}
		return
	}
	if cmd == "info" || cmd == "stop" {
		require(configured, "project not configured")
		if cmd == "info" {
			fmt.Print(c.String())
			return
		}
		require(len(a) == 0, "usage: clankbox stop")
		doctor()
		stopProject(c)
		return
	}
	if cmd == "ssh" {
		require(len(flags) == 0 && len(a) >= 1 && slices.Contains(sshActions, a[0]) && (len(a) == 1 || len(a) == 2 && a[0] == "setup" && slices.Contains([]string{"claude", "codex"}, a[1])), "ssh setup [codex|claude] | start | status | remove")
		if a[0] == "start" {
			require(configured, "project not configured")
			startSSH(c)
			return
		}
		if a[0] == "status" {
			s := sshStatus(c)
			if s == "" {
				s = "not registered"
			}
			fmt.Println(s)
			return
		}
		if a[0] == "remove" {
			stopSSH(c)
		}
	}
	if cmd == "reset" && configured {
		require(choose(cmd+" sandbox data for "+clean(c.Root)+"?", []string{"Cancel", "Erase sandbox"}) == "Erase sandbox", "cancelled")
		stopSSH(c)
	}
	lock := lockProject(name)
	defer lock.Close()
	if !configured {
		require(!exists(file(c.Root)), "configuration changed, retry")
	}
	if configured {
		c = discover(c.Root)
		require(id(c.Root) == name && exists(file(c.Root)), "configuration changed")
	}
	if !configured {
		require(slices.Contains(strings.Fields("claude codex dsh enter run init config ssh"), cmd), "project not configured")
	}
	if !configured && cmd == "ssh" {
		require(a[0] == "setup", "project not configured")
	}
	if !configured || cmd == "config" {
		c = wizard(c, configured)
		beginProgress("Validating project permissions")
		defer finishProgress()
		c.mounts()
		check(os.MkdirAll(dir(c.Root), 0700))
		write(file(c.Root), c.String())
		if cmd == "init" || cmd == "config" {
			return
		}
	}
	if cmd == "ssh" && a[0] == "remove" {
		registerSSH(c, true)
		return
	}
	if startup == nil {
		beginProgress("Checking rootless Podman")
		defer finishProgress()
	}
	progress("Checking rootless Podman")
	doctor()
	if cmd == "ssh" {
		c.mounts()
		if !has("image", image) {
			require(c.Network != "offline", "run clankbox update codex first")
			build()
		}
		agent := sshAgent(c)
		if len(a) == 2 {
			agent = a[1]
		}
		provision(name, slices.Index(agents, agent), c.Network == "offline", false)
		check(os.MkdirAll(sshDir(c), 0700))
		write(sshDir(c)+"/agent", agent)
		registerSSH(c, false)
		finishProgress()
		fmt.Println(alias(c))
		return
	}
	if cmd == "reset" {
		finishProgress()
		erase(name, c, false)
		return
	}
	if slices.Contains(flags, "--offline") {
		c.Network = "offline"
	} else if slices.Contains(flags, "--api-only") && c.Network == "full" {
		c.Network = "api"
	}
	if slices.Contains(flags, "--readonly") {
		c = c.readOnly()
	}
	launch(c, cmd, a)
}
func mustPath(s string) string { v, e := p.EvalSymlinks(s); check(e); return v }
func checkInstallation() {
	require(os.Getuid() != 0, "run as a regular user")
	var missing []string
	for _, dep := range []struct {
		pkg      string
		commands []string
	}{
		{"podman", []string{"podman"}},
		{"shadow", []string{"newuidmap", "newgidmap"}},
		{"passt", []string{"pasta"}},
	} {
		for _, command := range dep.commands {
			if _, err := exec.LookPath(command); err != nil {
				missing = append(missing, dep.pkg)
				break
			}
		}
	}
	require(len(missing) == 0, "missing tools. On Arch run sudo pacman -S --needed "+strings.Join(missing, " "))
	doctor()
}

func doctor() {
	require(os.Getuid() != 0, "run as a regular user")
	result, err := podOutput("info", "--format", "{{.Host.Security.Rootless}}")
	if err != nil {
		showCommandError(err)
		panic(fmt.Errorf("podman info failed (%w). Check your user session and subordinate UID/GID ranges in /etc/subuid and /etc/subgid", err))
	}
	require(strings.TrimSpace(string(result)) == "true", "requires rootless Podman")
}
func proc(args ...string) *exec.Cmd {
	q := exec.Command("podman", args...)
	q.Stderr = os.Stderr
	return q
}
func out(args ...string) string {
	b, e := podOutput(args...)
	if e != nil {
		showCommandError(e)
	}
	check(e)
	return strings.TrimSpace(string(b))
}
func podOutput(args ...string) ([]byte, error) {
	q := proc(args...)
	if startup != nil {
		q.Stderr = nil
	}
	return q.Output()
}
func showCommandError(err error) {
	if startup != nil {
		finishProgress()
		if exit, ok := err.(*exec.ExitError); ok {
			fmt.Fprint(os.Stderr, string(exit.Stderr))
		}
	}
}
func pod(args ...string) {
	q := proc(args...)
	q.Stdout = os.Stdout
	if startup == nil {
		check(q.Run())
		return
	}
	var output bytes.Buffer
	q.Stdout, q.Stderr = &output, &output
	if err := q.Run(); err != nil {
		finishProgress()
		fmt.Fprint(os.Stderr, output.String())
		check(err)
	}
}
