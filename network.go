package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

var providers = map[string][]string{
	"claude": {"api.anthropic.com", "claude.ai", "claude.com", "platform.claude.com", "console.anthropic.com", "sso.claude.com"},
	"codex":  {"api.openai.com", "chatgpt.com", "auth.openai.com", "auth0.openai.com", "files.oaiusercontent.com", "uploads.openai.com"},
	"dsh":    {"api.deepseek.com"},
}
var domain = regexp.MustCompile("^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?[.])+[a-z]{2,63}$")

func valid(s string) bool { return len(s) <= 253 && domain.MatchString(s) }
func public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.Is4() || !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4"} {
		if netip.MustParsePrefix(s).Contains(a) {
			return false
		}
	}
	return true
}

type gateway struct {
	sites   []string
	lookup  func(context.Context, string, string) ([]netip.Addr, error)
	dial    func(string, string, time.Duration) (net.Conn, error)
	blocked func(string)
}

func newGateway(c Config, agent string) gateway {
	return gateway{
		sites:  append(slices.Clone(c.Sites), providers[agent]...),
		lookup: net.DefaultResolver.LookupNetIP,
		dial:   net.DialTimeout,
	}
}

func (g gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, port, e := net.SplitHostPort(r.RequestURI)
	if e != nil || r.Method != "CONNECT" || port != "443" || !valid(h) || !slices.Contains(g.sites, h) {
		if g.blocked != nil && valid(h) {
			g.blocked(h)
		}
		http.Error(w, "denied", 403)
		return
	}
	ips, e := g.lookup(r.Context(), "ip4", h+".")
	if e != nil || len(ips) == 0 {
		http.Error(w, "DNS", 502)
		return
	}
	for _, ip := range ips {
		if !public(ip) {
			http.Error(w, "denied", 403)
			return
		}
	}
	remote, e := g.dial("tcp4", ips[0].String()+":443", 10*time.Second)
	if e != nil {
		http.Error(w, "connect", 502)
		return
	}
	defer remote.Close()
	local, b, e := w.(http.Hijacker).Hijack()
	if e != nil {
		return
	}
	defer local.Close()
	// Server.Close does not own a CONNECT tunnel after Hijack.
	stop := context.AfterFunc(r.Context(), func() { local.Close(); remote.Close() })
	defer stop()
	fmt.Fprint(local, "HTTP/1.1 200 Connection Established\r\n\r\n")
	local.SetReadDeadline(time.Now().Add(10 * time.Second))
	var hello bytes.Buffer
	reader := io.TeeReader(io.LimitReader(b.Reader, 65536), &hello)
	matched := false
	server := tls.Server(peek{local, reader}, &tls.Config{GetConfigForClient: func(info *tls.ClientHelloInfo) (*tls.Config, error) {
		matched = info.ServerName == h
		return nil, errors.New("inspection complete")
	}})
	server.Handshake()
	if !matched {
		return
	}
	local.SetReadDeadline(time.Time{})
	go func() {
		io.Copy(remote, io.MultiReader(&hello, b.Reader))
		if tcp, ok := remote.(*net.TCPConn); ok {
			tcp.CloseWrite()
		}
	}()
	io.Copy(local, remote)
}
func serve(c Config, agent string) func() {
	path := dir(c.Root) + "/proxy/socket"
	os.Remove(path)
	l, e := net.Listen("unix", path)
	check(e)
	ctx, cancel := context.WithCancel(context.Background())
	g := newGateway(c, agent)
	var mu sync.Mutex
	blocked := map[string]bool{}
	g.blocked = func(host string) {
		mu.Lock()
		defer mu.Unlock()
		blocked[host] = true
	}
	s := http.Server{BaseContext: func(net.Listener) context.Context { return ctx }, Handler: g, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	go s.Serve(l)
	return func() {
		cancel()
		if err := s.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "clankbox: close gateway:", err)
		}
		mu.Lock()
		defer mu.Unlock()
		hosts := make([]string, 0, len(blocked))
		for host := range blocked {
			hosts = append(hosts, host)
		}
		slices.Sort(hosts)
		for _, host := range hosts {
			fmt.Fprintf(os.Stderr, "Blocked %s (approve HTTPS hosts via clankbox config)\n", host)
		}
	}
}

type peek struct {
	net.Conn
	r io.Reader
}

func (p peek) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p peek) Write(b []byte) (int, error) { return len(b), nil }

// The relay copies browser input independently of Cmd.Wait so an idle client
// cannot keep a dead guest connection open.
func forwardBrowser(ctx context.Context, conn net.Conn, q *exec.Cmd) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	input, err := q.StdinPipe()
	if err != nil {
		return
	}
	q.Stdout = conn
	if q.Start() != nil {
		input.Close()
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		io.Copy(input, conn)
		input.Close()
	}()
	q.Wait()
	conn.Close()
	<-done
}

func browser(name string) (string, func()) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	check(err)
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	ctx, cancel := context.WithCancel(context.Background())
	relay := func() *exec.Cmd {
		q := exec.CommandContext(ctx, "podman", "exec", "-i", "-e", "PATH="+systemPath, name, "/usr/bin/socat", "-", "TCP:127.0.0.1:"+port)
		q.WaitDelay = shutdownGrace
		return q
	}
	var workers sync.WaitGroup
	workers.Add(1)
	go func() {
		defer workers.Done()
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() { defer workers.Done(); forwardBrowser(ctx, conn, relay()) }()
		}
	}()
	return port, func() { cancel(); l.Close(); workers.Wait() }
}

// Only hand off DSH's native login URL for this session's loopback listener.
func loginURL(line, port string) string {
	raw, ok := strings.CutPrefix(strings.TrimSpace(line), "dsh web: ")
	if !ok {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Host != "127.0.0.1:"+port || u.User != nil || u.Path != "/" || u.Fragment != "" {
		return ""
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(query) != 1 || len(query["token"]) != 1 || query.Get("token") == "" {
		return ""
	}
	return raw
}

type browserOutput struct {
	out          io.Writer
	port         string
	open         func(string)
	line         []byte
	skip, opened bool
}

func (b *browserOutput) Write(data []byte) (int, error) {
	n, err := b.out.Write(data)
	for _, ch := range data[:n] {
		if b.opened {
			break
		}
		if ch == '\n' {
			if !b.skip {
				if url := loginURL(string(b.line), b.port); url != "" {
					b.opened = true
					b.open(url)
				}
			}
			b.line, b.skip = b.line[:0], false
		} else if len(b.line) < 8192 && !b.skip {
			b.line = append(b.line, ch)
		} else {
			b.skip = true
		}
	}
	return n, err
}

func openBrowser(url string) {
	q := exec.Command("xdg-open", url)
	if err := q.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "Could not open the browser automatically. Use the DSH login URL above.")
		return
	}
	go func() { _ = q.Wait() }()
}
