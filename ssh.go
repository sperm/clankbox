package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	p "path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

func sshAgent(c Config) string {
	if agent := optional(sshDir(c) + "/agent"); slices.Contains(sshAgents, agent) {
		return agent
	}
	return defaultSSHAgent
}
func alias(c Config) string {
	slug := regexp.MustCompile("[^a-z0-9-]+").ReplaceAllString(strings.ToLower(p.Base(c.Root)), "-")
	a := "clankbox-" + slug[:min(len(slug), 32)] + "-" + id(c.Root)[3:15]
	if agent := sshAgent(c); agent != defaultSSHAgent {
		a += "-" + agent
	}
	return a
}
func sshDir(c Config) string { return dir(c.Root) + "/ssh" }
func signer(path string, create bool) ssh.Signer {
	if create && !exists(path) {
		_, k, e := ed25519.GenerateKey(nil)
		check(e)
		b, e := ssh.MarshalPrivateKey(k, "clankbox")
		check(e)
		write(path, string(pem.EncodeToMemory(b)))
	}
	b, e := os.ReadFile(path)
	check(e)
	s, e := ssh.ParsePrivateKey(b)
	check(e)
	return s
}
func optional(path string) string {
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return ""
	}
	check(e)
	return string(b)
}
func registerSSH(c Config, remove bool) {
	d := sshDir(c)
	if remove && !exists(d) {
		return
	}
	l := lockProject("ssh-config")
	defer l.Close()
	folder := home + "/.ssh"
	check(os.MkdirAll(folder, 0700))
	path := folder + "/config"
	if _, e := os.Lstat(path); e == nil {
		require(mustPath(path) == path, "SSH config symlink")
	}
	raw := optional(path)
	exe, e := os.Executable()
	check(e)
	require(regexp.MustCompile(`^[-a-zA-Z0-9_./+ ]+$`).MatchString(exe+base), "unsupported SSH config path")
	include := "Include \"" + base + "/cb-*/ssh/client.conf\"\nHost *\n"
	a := alias(c)
	if remove {
		check(os.RemoveAll(d))
		files, e := p.Glob(base + "/cb-*/ssh/client.conf")
		check(e)
		if len(files) == 0 && strings.HasPrefix(raw, include) {
			write(path, strings.TrimPrefix(raw, include))
		}
		return
	}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.ToLower(strings.ReplaceAll(line, "=", " ")))
		if len(fields) > 0 && fields[0] == "host" {
			for _, v := range fields[1:] {
				require(strings.Trim(v, "\"") != a, "SSH alias conflict")
			}
		}
	}
	check(os.MkdirAll(d, 0700))
	signer(d+"/identity", true)
	host := signer(d+"/host", true)
	write(d+"/known_hosts", a+" "+string(ssh.MarshalAuthorizedKey(host.PublicKey())))
	write(d+"/client.conf", fmt.Sprintf(`Host %s
  HostName %s
  User agent
  IdentityFile "%s/identity"
  IdentitiesOnly yes
  IdentityAgent none
  UserKnownHostsFile "%s/known_hosts"
  GlobalKnownHostsFile /dev/null
  StrictHostKeyChecking yes
  UpdateHostKeys no
  ForwardAgent no
  ForwardX11 no
  ClearAllForwardings yes
  ControlMaster no
  ControlPath none
  ProxyCommand '%s' ssh-proxy %s
`, a, a, d, d, exe, id(c.Root)))
	if !strings.HasPrefix(raw, include) {
		write(path, include+raw)
	}
}
func sshStatus(c Config) string {
	if !exists(sshDir(c) + "/client.conf") {
		return ""
	}
	state := "stopped"
	if exists(sshDir(c) + "/paused") {
		state = "paused"
	}
	if s, e := net.DialTimeout("unix", sshDir(c)+"/sock", time.Second); e == nil {
		s.Close()
		state = "running"
	}
	return alias(c) + " " + state
}

// Serialize manual start/stop with ProxyCommand startup. The project lock
// itself belongs to the supervisor until it finishes shutting down.
func sshGate(d string) *os.File {
	gate, e := os.OpenFile(d+"/start", os.O_CREATE|os.O_RDWR, 0600)
	check(e)
	if e := syscall.Flock(int(gate.Fd()), syscall.LOCK_EX); e != nil {
		gate.Close()
		panic(e)
	}
	return gate
}

func stopProject(c Config) {
	d := sshDir(c)
	registered := exists(d + "/client.conf")
	if registered {
		gate := sshGate(d)
		defer gate.Close()
		write(d+"/paused", "")
	}
	n := id(c.Root)
	stopped := registered && stopSSH(c)
	for _, container := range projectContainers(n) {
		if has("container", container) && out("inspect", "--format", "{{.State.Running}}", container) == "true" {
			check(stopContainer(container))
			stopped = true
		}
	}
	if stopped {
		fmt.Println("Stopped", n)
	} else {
		fmt.Println("Already stopped", n)
	}
	if registered {
		fmt.Println("SSH paused. Resume with clankbox ssh start")
	}
}

func startSSH(c Config) {
	d := sshDir(c)
	require(exists(d+"/client.conf"), "run clankbox ssh setup first")
	beginProgress("Starting the SSH sandbox")
	defer finishProgress()
	s := connectSSH(id(c.Root), d, true)
	s.Close()
	finishProgress()
	fmt.Println(alias(c), "running")
}

func stopSSH(c Config) bool {
	d := sshDir(c)
	s, e := net.Dial("unix", d+"/sock")
	if e != nil {
		return false
	}
	defer s.Close()
	s.SetDeadline(time.Now().Add(15 * time.Second))
	_, e = s.Write([]byte("S"))
	check(e)
	var b [1]byte
	_, e = s.Read(b[:])
	if e == nil {
		panic("SSH cleanup failed, see " + d + "/log")
	}
	require(e == io.EOF, "SSH shutdown timed out")
	return true
}
func internalSSH(cmd, n string) {
	require(regexp.MustCompile("^cb-[a-f0-9]{24}$").MatchString(n), "invalid project")
	d := base + "/" + n + "/ssh"
	require(exists(d+"/client.conf"), "SSH registration missing")
	if cmd == "ssh-proxy" {
		proxySSH(n, d)
		return
	}
	defer func() {
		if shutdownConn != nil {
			defer shutdownConn.Close()
			if failure := recover(); failure != nil {
				shutdownConn.Write([]byte("E"))
				panic(failure)
			}
		}
	}()
	l := lockProject(n)
	defer l.Close()
	b, e := os.ReadFile(base + "/" + n + "/config.toml")
	check(e)
	c := parseConfig(b)
	require(id(c.Root) == n && exists(d+"/client.conf"), "registration changed")
	require(!exists(d+"/paused"), "SSH paused. Resume with clankbox ssh start")
	doctor()
	launch(c, "ssh-server", nil)
}

func connectSSH(n, d string, resume bool) (conn net.Conn) {
	gate := sshGate(d)
	defer gate.Close()
	require(exists(d+"/client.conf"), "SSH registration missing")
	if exists(d + "/paused") {
		require(resume, "SSH paused. Resume with clankbox ssh start")
		check(os.Remove(d + "/paused"))
		// Failed startup (e.g. an active CLI session) must not let a queued
		// desktop retry take the project lock once it becomes available.
		defer func() {
			if conn == nil {
				write(d+"/paused", "")
			}
		}()
	}
	s, e := net.Dial("unix", d+"/sock")
	if e != nil {
		exe, e := os.Executable()
		check(e)
		q := exec.Command(exe, "ssh-server", n)
		q.Dir = "/"
		q.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		log, e := os.OpenFile(d+"/log", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		check(e)
		defer log.Close()
		q.Stderr = log
		check(q.Start())
		done := make(chan error, 1)
		go func() { done <- q.Wait() }()
		for s == nil {
			select {
			case <-done:
				panic("SSH startup failed: " + optional(d+"/log"))
			case <-time.After(100 * time.Millisecond):
				s, _ = net.Dial("unix", d+"/sock")
			}
		}
	}
	return s
}

func proxySSH(n, d string) {
	s := connectSSH(n, d, false)
	defer s.Close()
	_, e := s.Write([]byte("C"))
	check(e)
	go func() { io.Copy(s, os.Stdin); s.(*net.UnixConn).CloseWrite() }()
	io.Copy(os.Stdout, s)
}

var sshIdle = 5 * time.Minute

func serveSSH(c Config, signals <-chan os.Signal) {
	d := sshDir(c)
	key := signer(d+"/identity", false).PublicKey().Marshal()
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if m.User() == "agent" && bytes.Equal(key, k.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("unknown identity")
	}}
	cfg.AddHostKey(signer(d+"/host", false))
	os.Remove(d + "/sock")
	ln, e := net.Listen("unix", d+"/sock")
	check(e)
	defer ln.Close()
	timer := time.NewTimer(sshIdle)
	defer timer.Stop()
	incoming := make(chan net.Conn)
	closed := make(chan struct{})
	var workers sync.WaitGroup
	go func() {
		for {
			s, e := ln.Accept()
			if e != nil {
				return
			}
			select {
			case incoming <- s:
			case <-closed:
				s.Close()
				return
			}
		}
	}()
	active := map[net.Conn]bool{}
	finished := make(chan net.Conn)
	defer func() {
		close(closed)
		ln.Close()
		for s := range active {
			s.Close()
		}
		workers.Wait()
	}()
	for {
		select {
		case <-signals:
			return
		case <-timer.C:
			return
		case s := <-incoming:
			s.SetDeadline(time.Now().Add(2 * time.Second))
			var b [1]byte
			if _, e := s.Read(b[:]); e != nil {
				s.Close()
				continue
			}
			if b[0] == 'S' { // Keep control connection open through Podman cleanup.
				s.SetDeadline(time.Time{})
				shutdownConn = s
				return
			}
			timer.Stop()
			active[s] = true
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() {
					s.Close()
					select {
					case finished <- s:
					case <-closed:
					}
				}()
				s.SetDeadline(time.Now().Add(30 * time.Second))
				conn, chans, reqs, e := ssh.NewServerConn(s, cfg)
				if e != nil {
					return
				}
				defer conn.Close()
				s.SetDeadline(time.Time{})
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					if ch.ChannelType() != "session" {
						ch.Reject(ssh.Prohibited, "sessions only")
						continue
					}
					channel, requests, e := ch.Accept()
					if e == nil {
						workers.Add(1)
						go func() { defer workers.Done(); sshSession(guestName(id(c.Root), sshAgent(c)), channel, requests) }()
					}
				}
			}()
		case s := <-finished:
			delete(active, s)
			if len(active) == 0 {
				timer.Reset(sshIdle)
			}
		}
	}
}

var shutdownConn net.Conn
