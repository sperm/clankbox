//go:build !tea

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func stty(args ...string) string {
	q := exec.Command("stty", args...)
	q.Stdin = os.Stdin
	b, e := q.Output()
	check(e)
	return strings.TrimSpace(string(b))
}
func runMenu(m *model) {
	state := stty("-g")
	defer stty(state)
	fmt.Sscan(stty("size"), &m.height)
	stty("-icanon", "-isig", "-echo", "min", "0", "time", "1")
	read := func() byte { var b [1]byte; os.Stdin.Read(b[:]); return b[0] }
	for {
		fmt.Print("\033[H\033[2J", m.View(), "\n")
		k := read()
		for k == 0 {
			k = read()
		}
		key := string(k)
		switch k {
		case 27:
			key = "esc"
			if prefix := read(); prefix == '[' || prefix == 'O' {
				switch read() {
				case 'A':
					key = "up"
				case 'B':
					key = "down"
				case 'C':
					key = "right"
				case 'D':
					key = "left"
				case '3':
					if read() == '~' {
						key = "delete"
					}
				default:
					continue
				}
			}
		case '\n', '\r':
			key = "enter"
		case 127, 3:
			key = "esc"
		}
		if m.key(key) {
			return
		}
	}
}
