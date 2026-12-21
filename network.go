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
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"
)

var providers = map[string][]string{"claude": {"api.anthropic.com"}, "codex": {"api.openai.com", "chatgpt.com"}, "dsh": {"api.deepseek.com"}}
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
	sites  []string
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(string, string, time.Duration) (net.Conn, error)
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
		fmt.Fprintf(os.Stderr, "Blocked %q (approve HTTPS hosts via clankbox config)\n", r.RequestURI)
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
	s := http.Server{BaseContext: func(net.Listener) context.Context { return ctx }, Handler: newGateway(c, agent), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	go s.Serve(l)
	return func() {
		cancel()
		if err := s.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "clankbox: close gateway:", err)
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
	workers.Add(2)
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
	url := "http://" + l.Addr().String()
	fmt.Println(url)
	go func() {
		defer workers.Done()
		for range 60 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			if relay().Run() == nil {
				exec.CommandContext(ctx, "xdg-open", url).Run()
				return
			}
		}
	}()
	return port, func() { cancel(); l.Close(); workers.Wait() }
}
