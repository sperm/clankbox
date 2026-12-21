package main

import (
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

var restrictions = []string{"--offline", "--api-only", "--readonly"}
var shells = []string{"fish", "bash", "zsh"}
var sshActions = []string{"status", "setup", "start", "remove"}

var descriptions = map[string]string{
	"ssh": "Manage desktop SSH access", "claude": "Run Claude Code", "codex": "Run Codex",
	"dsh": "Run DeepSeek in its private guest", "enter": "Open a sandbox shell", "run": "Run a command in the sandbox",
	"config": "Edit project permissions", "init": "Create a project here", "info": "Show project permissions",
	"list": "List sandboxes", "stop": "Stop the sandbox and pause SSH", "restart": "Restart and check the sandbox",
	"reset": "Erase guest data and retain project settings", "delete": "Delete a sandbox",
	"update": "Update agent tools", "doctor": "Check installation", "version": "Show version",
	"completion": "Print a shell completion script",
	"--offline":  "Disable networking", "--api-only": "Restrict network to approved hosts",
	"--readonly": "Make project mounts read only", "--delete": "Choose a sandbox to delete",
	"--all": "Review deletion of all sandboxes", "setup": "Register this project for SSH",
	"start": "Resume SSH and start the sandbox", "status": "Show SSH alias and status", "remove": "Unregister SSH access",
	"web": "Open the web interface", "headless": "Run without the browser", "--headless": "Run without the browser",
}

func completionScript(root *cobra.Command, args []string) {
	require(len(args) == 1 && slices.Contains(shells, args[0]), "completion fish|bash|zsh")
	switch args[0] {
	case "fish":
		check(root.GenFishCompletion(os.Stdout, true))
	case "bash":
		check(root.GenBashCompletionV2(os.Stdout, true))
	case "zsh":
		check(root.GenZshCompletion(os.Stdout))
	}
}

// Complete only ClankBox's own argument positions. Never dispatch a command
// or contact Podman to service a shell's completion request.
func complete(_ *cobra.Command, args []string, prefix string) ([]cobra.Completion, cobra.ShellCompDirective) {
	var options []cobra.Completion
	add := func(word, description string) {
		if strings.HasPrefix(word, prefix) {
			options = append(options, cobra.CompletionWithDesc(word, description))
		}
	}
	i := 0
	for i < len(args) && slices.Contains(restrictions, args[i]) {
		i++
	}
	flags, rest := args[:i], args[i:]
	var choices []string
	switch len(rest) {
	case 0:
		for _, cmd := range strings.Fields(commands) {
			if len(flags) == 0 || slices.Contains([]string{"claude", "codex", "dsh", "enter", "run"}, cmd) {
				add(cmd, descriptions[cmd])
			}
		}
		for _, flag := range restrictions {
			if slices.Contains(flags, flag) || flag != "--readonly" && (slices.Contains(flags, "--offline") || slices.Contains(flags, "--api-only")) {
				continue
			}
			add(flag, descriptions[flag])
		}
	case 2:
		if rest[0] == "ssh" && rest[1] == "setup" {
			choices = []string{"codex", "claude"}
		}
	case 1:
		switch rest[0] {
		case "ssh":
			choices = sshActions
		case "completion":
			choices = shells
		case "update":
			for _, agent := range agents {
				add(agent, "Update "+agent)
			}
		case "dsh":
			choices = []string{"web", "headless", "--headless"}
		case "list":
			choices = []string{"--delete"}
		case "delete":
			choices = []string{"--all"}
			for _, c := range registered() {
				add(id(c.Root), clean(c.Root))
			}
		}
	}
	for _, word := range choices {
		add(word, descriptions[word])
	}
	return options, cobra.ShellCompDirectiveNoFileComp
}
