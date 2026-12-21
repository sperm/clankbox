//go:build tea

package main

import tea "github.com/charmbracelet/bubbletea"

func (m *model) Init() tea.Cmd { return nil }
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = k.Height
	case tea.KeyMsg:
		if m.key(k.String()) {
			return m, tea.Quit
		}
	}
	return m, nil
}
func runMenu(m *model) {
	_, e := tea.NewProgram(m, tea.WithAltScreen()).Run()
	check(e)
}
