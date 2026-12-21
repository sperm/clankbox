package main

import (
	"bufio"
	"fmt"
	"os"
	p "path/filepath"
	"slices"
	"strconv"
	"strings"
)

func clean(s string) string { q := strconv.Quote(s); return q[1 : len(q)-1] }
func choose(title string, opts []string) string {
	i := menu(title, opts)
	require(i >= 0, "cancelled")
	return opts[i]
}
func pick(root string) string {
	d := root
	for {
		ents, e := os.ReadDir(d)
		if e != nil {
			fmt.Println(e)
			return ""
		}
		opts := []string{"Select directory", ".."}
		var paths []string
		for _, v := range ents {
			if v.Type()&os.ModeSymlink != 0 || !v.IsDir() && !v.Type().IsRegular() {
				continue
			}
			label := clean(v.Name())
			if v.IsDir() {
				label += "/"
			}
			opts = append(opts, label)
			paths = append(paths, p.Join(d, v.Name()))
		}
		i := menu(clean(d), opts)
		if i < 0 {
			return ""
		}
		if i == 0 {
			return d
		}
		if i == 1 {
			d = p.Dir(d)
			continue
		}
		d = paths[i-2]
		if !strings.HasSuffix(opts[i], "/") {
			return d
		}
	}
}
func wizard(c Config, existing bool) Config {
	if !existing {
		for _, s := range []string{".env", ".ssh", "secrets", ".git"} {
			f := p.Join(c.Root, s)
			if exists(f) {
				m := "hidden"
				if s == ".git" {
					m = "ro"
				}
				c.Rules = append(c.Rules, Rule{f, m})
			}
		}
	}
	cursor := 0
	for {
		rows := settings(&c)
		m := &model{title: "Project  " + clean(c.Root) + "\nRead/write permits deletion. Hidden masks contents.", rows: rows, i: min(cursor, len(rows)-1), settings: true}
		runMenu(m)
		require(m.i >= 0, "cancelled")
		cursor = m.i
		r := rows[cursor]
		switch {
		case m.removed:
			r.remove()
		case r.action != nil:
			r.action()
		default:
			if menu(review(c), []string{"Back to editing", "Save permissions"}) == 1 {
				return c
			}
		}
	}
}

var labels = map[string]string{
	"full": "Full internet", "api": "API hosts only", "offline": "Offline",
	"rw": "Read/write", "ro": "Read only", "hidden": "Hidden",
}

func setting(name string, current *string, choices []string) row {
	return row{label: name, value: labels[*current], change: func(step int) string {
		i := slices.Index(choices, *current)
		*current = choices[(i+step+len(choices))%len(choices)]
		return labels[*current]
	}}
}

func toggle(name, item, path string, selected *[]string) row {
	on := slices.Contains(*selected, item)
	if !on && !exists(path) {
		return row{label: name, value: "Unavailable", disabled: true}
	}
	value := func() string {
		if on {
			return "On"
		}
		return "Off"
	}
	return row{label: name, value: value(), change: func(int) string {
		if on {
			i := slices.Index(*selected, item)
			*selected = slices.Delete(*selected, i, i+1)
		} else if exists(path) {
			*selected = append(*selected, item)
		} else {
			return "Unavailable"
		}
		on = !on
		return value()
	}}
}

// Cycle through every combination of the detected sources, including off.
func inheritanceSetting(name string, paths, names []string, selected *[]string) row {
	current := 0
	available := 0
	for i, rel := range paths {
		if slices.Contains(*selected, rel) {
			current |= 1 << i
		}
		if detectedInheritance(rel) {
			available |= 1 << i
		}
	}
	value := func() string {
		if current == 0 {
			return "Off"
		}
		var enabled []string
		for i, name := range names {
			if current&(1<<i) != 0 {
				if available&(1<<i) == 0 {
					name += " (missing)"
				}
				enabled = append(enabled, name)
			}
		}
		return strings.Join(enabled, " + ")
	}
	if available == 0 && current == 0 {
		return row{label: name, value: "Unavailable", disabled: true}
	}
	var choices []int
	for mask := 0; mask < 1<<len(paths); mask++ {
		if mask&^available == 0 {
			choices = append(choices, mask)
		}
	}
	return row{label: name, value: value(), change: func(step int) string {
		i := slices.Index(choices, current)
		if i < 0 {
			current = 0
		} else {
			current = choices[(i+step+len(choices))%len(choices)]
		}
		*selected = slices.DeleteFunc(*selected, func(rel string) bool { return slices.Contains(paths, rel) })
		for i, rel := range paths {
			if current&(1<<i) != 0 {
				*selected = append(*selected, rel)
			}
		}
		return value()
	}}
}

func yesNo(value bool) string {
	if value {
		return "Yes"
	}
	return "No"
}

func boolSetting(name string, current *bool) row {
	return row{label: name, value: yesNo(*current), change: func(int) string {
		*current = !*current
		return yesNo(*current)
	}}
}

func settings(c *Config) []row {
	rows := []row{setting("Network", &c.Network, networks), setting("Project access", &c.Mode, modes)}
	for i, agent := range agents {
		if agent == "dsh" {
			rows = append(rows, row{label: "DSH login", value: "Sign in via web", disabled: true})
			continue
		}
		rows = append(rows, toggle("Import "+agent+" login", agent, p.Join(home, creds[i]), &c.Imports))
	}
	rows = append(rows,
		inheritanceSetting("Inherit host agents.md", inheritable[:2], []string{"Codex", "Claude"}, &c.Inherit),
		boolSetting("Inherit host skills", &c.InheritHostSkills),
		boolSetting("Allow agent web tools (API only)", &c.AllowAgentWebTools),
	)
	for i, rule := range c.Rules {
		name := rule.Path
		choices := []string{"rw", "ro"}
		if inside(c.Root, rule.Path) {
			name = "." + strings.TrimPrefix(rule.Path, c.Root)
			choices = modes
		}
		r := setting(clean(name), &c.Rules[i].Mode, choices)
		r.remove = func() { c.Rules = slices.Delete(c.Rules, i, i+1) }
		rows = append(rows, r)
	}
	for i, site := range c.Sites {
		rows = append(rows, row{label: "Allow HTTPS  " + clean(site), remove: func() { c.Sites = slices.Delete(c.Sites, i, i+1) }})
	}
	addPath := func(root string, internal bool) func() {
		return func() {
			s := pick(root)
			if s != "" && s != c.Root && inside(c.Root, s) == internal {
				c.Rules = append(c.Rules, Rule{s, "ro"})
			}
		}
	}
	return append(rows,
		row{label: "+ Path exception", action: addPath(c.Root, true)},
		row{label: "+ Additional access (read only)", action: addPath(home, false)},
		row{label: "+ HTTPS website", action: func() {
			fmt.Print("HTTPS hostname (blank to go back) > ")
			s, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			s = strings.ToLower(strings.TrimSpace(s))
			if valid(s) && !slices.Contains(c.Sites, s) {
				c.Sites = append(c.Sites, s)
			}
		}},
		row{label: "Review permissions"})
}

func review(c Config) string {
	lines := []string{"Review  " + clean(c.Root), "Network  " + labels[c.Network], "Project  " + labels[c.Mode]}
	for _, r := range c.Rules {
		lines = append(lines, labels[r.Mode]+"  "+clean(r.Path))
	}
	for _, s := range c.Sites {
		lines = append(lines, "Allow HTTPS  "+clean(s))
	}
	if c.Network == "api" {
		lines = append(lines, "Allow agent web tools  "+yesNo(c.AllowAgentWebTools))
		for _, agent := range agents {
			for _, host := range providers[agent] {
				lines = append(lines, agent+" HTTPS  "+host)
			}
		}
	}
	inherited := c.inheritPaths()
	for _, s := range inherited {
		lines = append(lines, "Inherit read only  ~/"+clean(s))
	}
	for _, s := range c.Imports {
		lines = append(lines, "Copy login  "+clean(s))
	}
	if len(c.Imports)+len(inherited) > 0 {
		lines = append(lines, "Every sandbox process can read shared files and copied logins.")
	}
	if c.Network != "offline" {
		lines = append(lines, "Permitted hosts can receive project data.")
	}
	return strings.Join(lines, "\n")
}
