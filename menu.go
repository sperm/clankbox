package main

import (
	"fmt"
	"strings"
)

type row struct {
	label, value   string
	change         func(int) string
	action, remove func()
	disabled       bool
}

type model struct {
	title             string
	rows              []row
	i, height, page   int
	settings, removed bool
}

func menu(title string, opts []string) int {
	m := &model{title: title}
	for _, label := range opts {
		m.rows = append(m.rows, row{label: label})
	}
	runMenu(m)
	return m.i
}

func (m *model) size() int {
	if m.height <= 0 {
		return 24
	}
	return m.height
}

// Long reviews and delete prompts must remain readable in short terminals.
func (m *model) pageSize() int { return max(1, m.size()-len(m.rows)-5) }

// Both renderers use the same key bindings. A step never closes the menu.
func (m *model) key(k string) bool {
	if m.i < 0 {
		return true
	}
	r := &m.rows[m.i]
	switch k {
	case "up", "k":
		m.i = (m.i + len(m.rows) - 1) % len(m.rows)
	case "down", "j":
		m.i = (m.i + 1) % len(m.rows)
	case "left", "h", "right", "l":
		d := 1
		if k == "left" || k == "h" {
			d = -1
		}
		if r.change != nil && !r.disabled {
			r.value = r.change(d)
		} else if !m.settings {
			m.page = max(0, min(m.page+d, strings.Count(m.title, "\n")/m.pageSize()))
		}
	case "x", "delete":
		if r.remove != nil {
			m.removed = true
			return true
		}
	case "esc", "q", "ctrl+c", "backspace":
		m.i = -1
		return true
	case "enter", " ":
		return true
	}
	return false
}

func (m *model) View() string {
	if m.i < 0 {
		return ""
	}
	keys := "↑↓ select   Enter choose   Esc back"
	if m.settings {
		keys = "↑↓ move   ←→ change   Enter review   Esc cancel"
		if m.rows[m.i].action != nil {
			keys = "↑↓ move   Enter select   Esc cancel"
		}
		if m.rows[m.i].remove != nil {
			keys += "   x remove"
		}
	}
	title := m.title
	if !m.settings {
		parts := strings.Split(title, "\n")
		size := m.pageSize()
		if len(parts) > size {
			pages := (len(parts) + size - 1) / size
			page := min(m.page, pages-1)
			title = strings.Join(parts[page*size:min(len(parts), (page+1)*size)], "\n")
			keys += fmt.Sprintf("   ←→ page %d/%d", page+1, pages)
		}
	}
	lines := []string{"\033[1;36m CLANKBOX\033[0m   " + keys, title, ""}
	count := max(1, m.size()-5-strings.Count(title, "\n"))
	start := max(0, min(m.i-count+3, len(m.rows)-count, m.i))
	for j := start; j < min(len(m.rows), start+count); j++ {
		r := m.rows[j]
		line := r.label
		if r.value != "" {
			line = fmt.Sprintf("%-32s  ‹ %s ›", r.label, r.value)
		}
		prefix := "   "
		if j == m.i {
			prefix = "\033[1;36m ▸ "
		}
		if r.disabled {
			prefix += "\033[2m"
		}
		lines = append(lines, prefix+line+"\033[0m")
	}
	if len(m.rows) > count {
		lines = append(lines, fmt.Sprintf("   %d / %d", m.i+1, len(m.rows)))
	}
	return strings.Join(lines, "\n")
}
