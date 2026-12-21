package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	p "path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

var home, _ = os.UserHomeDir()
var base = p.Join(home, ".local/share/clankbox/projects")
var cwd, _ = os.Getwd()
var agents = []string{"claude", "codex", "dsh"}
var creds = []string{".claude/.credentials.json", ".codex/auth.json", ".dsh/.credentials.yaml"}
var inheritable = []string{".codex/AGENTS.md", ".claude/CLAUDE.md", ".agents/skills", ".claude/skills", ".codex/skills"}
var skillDirs = inheritable[2:]
var packages = []string{"@anthropic-ai/claude-code@2.1.347", "@openai/codex@0.179.0", "@deepseek-ai/dsh@0.3.0-rc.4"}

type Rule struct{ Path, Mode string }
type Config struct {
	Root, Network, Mode string
	Rules               []Rule
	Sites, Imports      []string
	Inherit             []string
	InheritHostSkills   bool
	AllowAgentWebTools  bool
}

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func require(ok bool, s string) {
	if !ok {
		panic(s)
	}
}
func instructionFile(rel string) bool {
	return rel == ".codex/AGENTS.md" || rel == ".claude/CLAUDE.md"
}
func detectedInheritance(rel string) bool {
	path := p.Join(home, rel)
	info, err := os.Stat(path)
	real, realErr := p.EvalSymlinks(path)
	return err == nil && realErr == nil && real == path && (instructionFile(rel) && info.Mode().IsRegular() || !instructionFile(rel) && info.IsDir())
}
func (c Config) inheritPaths() []string {
	paths := slices.Clone(c.Inherit)
	if c.InheritHostSkills {
		for _, rel := range skillDirs {
			if detectedInheritance(rel) {
				paths = append(paths, rel)
			}
		}
	}
	return paths
}
func exists(f string) bool    { _, e := os.Stat(f); return e == nil }
func id(root string) string   { return fmt.Sprintf("cb-%x", sha256.Sum256([]byte(root)))[:27] }
func dir(root string) string  { return p.Join(base, id(root)) }
func file(root string) string { return dir(root) + "/config.toml" }
func discover(path string) Config {
	for d := path; d != "/"; d = p.Dir(d) {
		b, e := os.ReadFile(file(d))
		if os.IsNotExist(e) {
			continue
		}
		check(e)
		c := parseConfig(b)
		require(c.Root == d, "project mismatch")
		return c
	}
	return Config{Root: path, Network: "full", Mode: "rw"}
}
func parseConfig(b []byte) Config {
	var c Config
	var skillsConfigured bool
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" {
			continue
		}
		k, v, _ := strings.Cut(l, " = ")
		if strings.HasPrefix(k, "rule") {
			k = "rule"
		}
		switch k {
		case "root":
			check(json.Unmarshal([]byte(v), &c.Root))
		case "network":
			check(json.Unmarshal([]byte(v), &c.Network))
		case "permission":
			check(json.Unmarshal([]byte(v), &c.Mode))
		case "sites":
			check(json.Unmarshal([]byte(v), &c.Sites))
		case "imports":
			check(json.Unmarshal([]byte(v), &c.Imports))
		case "inherit_readonly":
			check(json.Unmarshal([]byte(v), &c.Inherit))
		case "inherit_host_skills":
			check(json.Unmarshal([]byte(v), &c.InheritHostSkills))
			skillsConfigured = true
		case "allow_agent_web_tools":
			check(json.Unmarshal([]byte(v), &c.AllowAgentWebTools))
		case "rule":
			var r [2]string
			check(json.Unmarshal([]byte(v), &r))
			c.Rules = append(c.Rules, Rule{r[0], r[1]})
		default:
			panic("invalid config")
		}
	}
	c.Imports = slices.DeleteFunc(c.Imports, func(s string) bool { return s == "dsh" })
	if !skillsConfigured {
		c.InheritHostSkills = true
		for _, rel := range skillDirs {
			c.InheritHostSkills = c.InheritHostSkills && slices.Contains(c.Inherit, rel)
		}
	}
	c.Inherit = slices.DeleteFunc(c.Inherit, func(rel string) bool { return slices.Contains(skillDirs, rel) })
	return c
}
func encode(v any) string { b, e := json.Marshal(v); check(e); return string(b) }
func (c Config) String() string {
	s := fmt.Sprintf("root = %s\nnetwork = %s\npermission = %s\nsites = %s\nimports = %s\n", encode(c.Root), encode(c.Network), encode(c.Mode), encode(append([]string{}, c.Sites...)), encode(append([]string{}, c.Imports...)))
	if len(c.Inherit) != 0 {
		s += "inherit_readonly = " + encode(c.Inherit) + "\n"
	}
	s += "inherit_host_skills = " + encode(c.InheritHostSkills) + "\n"
	s += "allow_agent_web_tools = " + encode(c.AllowAgentWebTools) + "\n"
	for i, r := range c.Rules {
		s += "rule" + strconv.Itoa(i) + " = " + encode([]string{r.Path, r.Mode}) + "\n"
	}
	return s
}
func write(path, data string) {
	f, e := os.CreateTemp(p.Dir(path), "tmp")
	check(e)
	defer os.Remove(f.Name())
	_, e = f.WriteString(data)
	check(e)
	check(f.Close())
	check(os.Rename(f.Name(), path))
}
func inside(a, b string) bool  { return a == b || strings.HasPrefix(b, a+"/") }
func overlap(a, b string) bool { return inside(a, b) || inside(b, a) }
func safe(path string) {
	real, e := p.EvalSymlinks(path)
	check(e)
	require(real == path && p.IsAbs(path) && path != "/" && !strings.ContainsAny(path, ",:\n\r"), "unsafe path "+path)
	require(!inside(path, home) && !overlap(path, p.Dir(base)) && !overlap(path, home+"/.config/clankbox"), "protected location")
	for _, cred := range creds {
		require(!overlap(path, p.Join(home, cred)), "use login import instead")
	}
	for _, s := range []string{"/dev", "/proc", "/sys", "/run", "/etc", "/boot", "/root", "/usr", "/var", "/opt", home + "/.local/share/containers"} {
		require(!overlap(s, path), "restricted path "+path)
	}
}

// Reject nested mounts and bind aliases before walking any host tree.
func mountBoundary(path string) {
	data, e := os.ReadFile("/proc/self/mountinfo")
	check(e)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		m, e := strconv.Unquote("\"" + fields[4] + "\"")
		check(e)
		if m == "/" {
			continue
		}
		require(!inside(path, m) && (!inside(m, path) || (fields[3] == "/" || m == "/home" && fields[3] == "/@home") && slices.Contains([]string{"/home", "/tmp", "/mnt", "/media"}, m)), "restricted mount boundary "+m)
	}
}
func scan(path string) {
	mountBoundary(path)
	check(p.Walk(path, func(f string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if i.Mode()&os.ModeSymlink != 0 && path != f {
			return nil
		}
		if i.IsDir() || i.Mode().IsRegular() && i.Sys().(*syscall.Stat_t).Nlink == 1 {
			return nil
		}
		return fmt.Errorf("special file or hard link: %q", f)
	}))
}

var modes = []string{"rw", "ro", "hidden"}
var networks = []string{"full", "api", "offline"}

func (c Config) readOnly() Config {
	if c.Mode == "rw" {
		c.Mode = "ro"
	}
	c.Rules = slices.Clone(c.Rules)
	for i, r := range c.Rules {
		if r.Mode == "rw" {
			c.Rules[i].Mode = "ro"
		}
	}
	return c
}

func (c Config) mounts() []string {
	safe(c.Root)
	i, e := os.Stat(c.Root)
	check(e)
	require(i.IsDir() && slices.Contains(modes, c.Mode) && slices.Contains(networks, c.Network), "invalid project")
	for _, s := range c.Sites {
		require(valid(s), "invalid hostname")
	}
	for _, s := range c.Imports {
		require(s != "dsh" && slices.Contains(agents, s), "unsupported login")
	}
	var args []string
	bind := func(src, dst, m string) { args = append(args, "-v", src+":"+dst+":"+m+",nosuid,nodev") }
	if c.Mode != "hidden" {
		scan(c.Root)
		bind(c.Root, "/work", c.Mode)
	}
	// Only these individual sources may be mounted over the private home.
	// Reject aliases through project/extra mounts, even if currently read-only.
	inherited := c.inheritPaths()
	for j, rel := range inherited {
		require(slices.Contains(inheritable, rel) && !slices.Contains(inherited[:j], rel), "invalid inheritance selection")
		src := p.Join(home, rel)
		safe(src)
		info, err := os.Stat(src)
		check(err)
		if instructionFile(rel) {
			require(info.Mode().IsRegular(), "expected a regular "+src)
		} else {
			require(info.IsDir(), "expected a directory at "+src)
		}
		require(!overlap(c.Root, src), "inherited path overlaps project: "+src)
		for _, r := range c.Rules {
			require(!overlap(r.Path, src), "inherited path overlaps access rule: "+src)
		}
		scan(src)
		bind(src, "/home/agent/"+rel, "ro")
	}
	for j, r := range c.Rules {
		safe(r.Path)
		require(slices.Contains(modes, r.Mode) && !inside(r.Path, c.Root), "invalid exception")
		for _, prev := range c.Rules[:j] {
			require(!overlap(prev.Path, r.Path), "overlapping rules")
		}
		if !inside(c.Root, r.Path) {
			scan(r.Path)
			require(r.Mode != "hidden", "remove extra instead")
			bind(r.Path, fmt.Sprintf("/extra/%d-%s", j, p.Base(r.Path)), r.Mode)
			continue
		}
		if c.Mode == "hidden" {
			continue
		}
		dst := "/work" + strings.TrimPrefix(r.Path, c.Root)
		if r.Mode == "hidden" {
			i, e := os.Stat(r.Path)
			check(e)
			if i.IsDir() {
				args = append(args, "--tmpfs", dst+":ro,noexec,nosuid,nodev,size=4k")
			} else {
				bind("/dev/null", dst, "ro")
			}
		} else {
			bind(r.Path, dst, r.Mode)
		}
	}
	return args
}
