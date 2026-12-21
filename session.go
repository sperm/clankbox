package main

import (
	"io"
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const sshShell = "/bin/bash"

type stdio struct {
	io.Reader
	io.WriteCloser
}

func guestSFTP() {
	s, e := sftp.NewServer(stdio{os.Stdin, os.Stdout})
	check(e)
	defer s.Close()
	if e = s.Serve(); e != io.EOF {
		check(e)
	}
}

type dimensions struct{ Cols, Rows, X, Y uint32 }

func (w dimensions) size() *pty.Winsize {
	return &pty.Winsize{Cols: uint16(w.Cols), Rows: uint16(w.Rows)}
}
func sshSession(n string, ch ssh.Channel, requests <-chan *ssh.Request) {
	defer ch.Close()
	var size *pty.Winsize
	var terminal *os.File
	var q *exec.Cmd
	done := make(chan uint32, 1)
	for {
		select {
		case status := <-done:
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
			return
		case r, open := <-requests:
			if !open {
				if q != nil {
					timer := signalChild(q, syscall.SIGTERM)
					if terminal != nil {
						terminal.Close()
					}
					<-done
					timer.Stop()
				}
				return
			}
			ok := false
			var arg struct{ Value string }
			switch {
			case r.Type == "window-change" && size != nil:
				var w dimensions
				if ssh.Unmarshal(r.Payload, &w) == nil {
					size = w.size()
					ok = terminal == nil || pty.Setsize(terminal, size) == nil
				}
			case q != nil:
			case r.Type == "pty-req":
				var t struct {
					Term             string
					Cols, Rows, X, Y uint32
					Modes            string
				}
				if ssh.Unmarshal(r.Payload, &t) == nil {
					size = dimensions{Cols: t.Cols, Rows: t.Rows}.size()
					ok = true
				}
			case r.Type == "shell" || r.Type == "exec" || r.Type == "subsystem":
				args := []string{"exec", "-i", "-w", "/work", "-e", "SHELL=" + sshShell, "-e", "CLANKBOX_SSH=1"}
				if size != nil {
					args = append(args, "-t", "-e", "TERM=xterm-256color")
				}
				args = append(args, n)
				if r.Type == "shell" {
					args = append(args, sshShell, "-l")
				} else if ssh.Unmarshal(r.Payload, &arg) != nil {
					break
				} else if r.Type == "exec" {
					args = append(args, sshShell, "-c", arg.Value)
				} else if arg.Value == "sftp" && size == nil {
					args = append(args, "/usr/local/bin/clankbox-sftp", "guest-sftp")
				} else {
					break
				}
				q = proc(args...)
				q.Stderr = nil
				var err error
				var input io.WriteCloser
				if size != nil {
					terminal, err = pty.StartWithSize(q, size)
					input = terminal
				} else {
					q.Stdout = ch
					q.Stderr = ch.Stderr()
					input, err = q.StdinPipe()
					if err == nil {
						err = q.Start()
					}
				}
				if err != nil {
					r.Reply(false, nil)
					return
				}
				interactive := size != nil
				go func() {
					io.Copy(input, ch)
					if !interactive {
						input.Close()
					}
				}()
				go func() {
					if terminal != nil {
						io.Copy(ch, terminal)
						terminal.Close()
					}
					q.Wait()
					status := q.ProcessState.ExitCode()
					if status < 0 {
						status = 1
					}
					done <- uint32(status)
				}()
				ok = true
			}
			r.Reply(ok, nil)
		}
	}
}
