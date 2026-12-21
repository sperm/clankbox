package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func lockProject(name string) *os.File {
	check(os.MkdirAll(base, 0700))
	lock, err := os.OpenFile(filepath.Join(base, name+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	check(err)
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		panic(fmt.Errorf("cannot lock %s (close any running session first): %w", name, err))
	}
	return lock
}

// Read only the registry. A project can still be removed after its checkout moves.
func registered() []Config {
	entries, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil
	}
	check(err)
	var projects []Config
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "cb-") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(base, entry.Name(), "config.toml"))
		if os.IsNotExist(err) {
			continue
		}
		check(err)
		c := parseConfig(b)
		require(filepath.IsAbs(c.Root) && id(c.Root) == entry.Name(), "invalid project registration: "+clean(entry.Name()))
		projects = append(projects, c)
	}
	return projects
}

func projectLabel(c Config) string {
	label := id(c.Root) + "  " + clean(c.Root)
	if s := sshStatus(c); s != "" {
		label += "  " + s
	}
	return label
}

func listSandboxes(pick bool) {
	projects := registered()
	if len(projects) == 0 {
		if pick {
			fmt.Println("No sandboxes configured.")
		}
		return
	}
	var labels []string
	for _, c := range projects {
		if !pick {
			fmt.Println(projectLabel(c))
			continue
		}
		labels = append(labels, projectLabel(c))
	}
	if pick {
		if i := menu("All sandboxes · Select a sandbox to delete", labels); i >= 0 {
			deleteSandboxes(projects[i : i+1])
		}
	}
}

func deleteByID(target string) {
	projects := registered()
	if target == "--all" {
		if len(projects) == 0 {
			fmt.Println("No sandboxes configured.")
			return
		}
		deleteSandboxes(projects)
		return
	}
	for _, c := range projects {
		if id(c.Root) == target {
			deleteSandboxes([]Config{c})
			return
		}
	}
	panic("unknown sandbox ID. Run clankbox list for the full IDs")
}

func deleteSandboxes(projects []Config) {
	// Acquire every lock before removing anything. Never fall back to a parent.
	var labels []string
	held := map[string]bool{}
	for _, c := range projects {
		if !strings.HasSuffix(sshStatus(c), " running") {
			l := lockProject(id(c.Root))
			defer l.Close()
			held[c.Root] = true
		}
		b, err := os.ReadFile(file(c.Root))
		check(err)
		require(parseConfig(b).Root == c.Root, "registration changed, retry")
		labels = append(labels, projectLabel(c))
	}
	action := "Delete sandbox"
	if len(projects) > 1 {
		action = fmt.Sprintf("Delete all %d sandboxes", len(projects))
	}
	prompt := strings.Join(labels, "\n") + "\n" + action + "? This erases saved logins, history, tools and settings. Project files stay on disk."
	if menu(prompt, []string{"Cancel", action}) != 1 {
		return
	}
	doctor()
	for _, c := range projects {
		if held[c.Root] {
			continue
		}
		stopSSH(c)
		l := lockProject(id(c.Root))
		defer l.Close()
		require(optional(file(c.Root)) == c.String(), "registration changed, retry")
	}
	for _, c := range projects {
		erase(id(c.Root), c, true)
		fmt.Println("Deleted", projectLabel(c))
	}
}
