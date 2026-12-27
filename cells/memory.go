package cells

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	noticed   = "noticed"
	unnoticed = "not noticed"
	passed    = "not noticed by the first"
)

// memory is what earlier runs made of the breaks of a service, as hashes in the user's cache.
type memory struct {
	path, state string

	Tests  map[string][]string `json:"tests"`
	Breaks map[string]verdict  `json:"breaks"`
	Suites map[string]timed    `json:"suites"`
}

type timed struct {
	Took  time.Duration `json:"took"`
	State string        `json:"state"`
}

type verdict struct {
	Made  string `json:"made"`
	State string `json:"state"`
}

var records = []string{"tests/flows.yaml", "tests/surface.yaml", "tests/checks.yaml", "tests/rules.md"}

// recall forgets everything once a line of the tests is changed or gone: the case that
// noticed may be the one it stood in.
func recall(dir string, again bool) (*memory, error) {
	m := &memory{Tests: map[string][]string{}, Breaks: map[string]verdict{}, Suites: map[string]timed{}}
	files, err := listed(dir)
	if err != nil {
		return nil, err
	}
	state := sha256.New()
	for _, file := range files {
		body, err := os.ReadFile(filepath.Join(dir, file))
		test := strings.HasPrefix(file, "tests/")
		if err != nil || slices.Contains(records, file) || strings.HasPrefix(file, "tests/cells/") ||
			test && generated.Match(body[:min(len(body), 1024)]) {
			continue
		}
		_, _ = fmt.Fprintf(state, "%s %d\n", file, len(body))
		_, _ = state.Write(body)
		if test {
			m.Tests[file] = hashes(body)
		}
	}
	m.state = hex.EncodeToString(state.Sum(nil))

	cache, err := os.UserCacheDir()
	if err != nil {
		return m, nil
	}
	service, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	cache = filepath.Join(cache, "specrig", "breaks")
	forget(cache)
	name := sha256.Sum256([]byte(service))
	m.path = filepath.Join(cache, hex.EncodeToString(name[:8])+".json")
	var old memory
	if body, err := os.ReadFile(m.path); err == nil && json.Unmarshal(body, &old) == nil && old.Breaks != nil && !again && grew(old.Tests, m.Tests) {
		m.Breaks = old.Breaks
		if old.Suites != nil {
			m.Suites = old.Suites
		}
	}
	return m, nil
}

func forget(cache string) {
	entries, _ := os.ReadDir(cache)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 30*24*time.Hour {
			_ = os.Remove(filepath.Join(cache, e.Name()))
		}
	}
}

func hashes(body []byte) []string {
	out := []string{}
	for _, line := range bytes.Split(body, []byte("\n")) {
		if line = bytes.TrimRight(line, " \t\r"); len(line) > 0 {
			h := fnv.New64a()
			_, _ = h.Write(line)
			out = append(out, strconv.FormatUint(h.Sum64(), 36))
		}
	}
	return out
}

// grew is whether every line of the old tests still stands, in its order.
func grew(old, now map[string][]string) bool {
	for file, lines := range old {
		at := 0
		for _, line := range now[file] {
			if at < len(lines) && lines[at] == line {
				at++
			}
		}
		if at < len(lines) {
			return false
		}
	}
	return true
}

// of is what is known of a break: one a case noticed stays so while the function around it
// does, and any other only while nothing has changed.
func (m *memory) of(b Break) string {
	if v := m.Breaks[b.key()]; v.Made == noticed || v.State == m.state {
		return v.Made
	}
	return ""
}

func (m *memory) keep(b Break, made string) {
	m.Breaks[b.key()] = verdict{made, m.state}
	m.save()
}

// took is how long a command ran on the files as they are now, 0 when none did.
func (m *memory) took(command []string) time.Duration {
	if t := m.Suites[strings.Join(command, "\x00")]; t.State == m.state {
		return t.Took
	}
	return 0
}

func (m *memory) time(command []string, took time.Duration) {
	m.Suites[strings.Join(command, "\x00")] = timed{took, m.state}
	m.save()
}

func (m *memory) save() {
	if m.path == "" {
		return
	}
	body, err := json.Marshal(m)
	if err != nil || os.MkdirAll(filepath.Dir(m.path), 0o755) != nil {
		return
	}
	if with := m.path + ".new"; os.WriteFile(with, body, 0o644) == nil {
		_ = os.Rename(with, m.path)
	}
}

var holder = regexp.MustCompile(`^[\w\s]*\b(class|trait|interface|enum|struct|record|namespace|module)\b`)

func (b Break) key() string {
	code := strings.Split(b.body, "\n")
	from := b.at.From - 1
	for above := leader(code, from); above >= 0 && !holder.MatchString(code[above]); above = leader(code, from) {
		from = above
	}
	part := strings.Join(code[from:max(lastUnder(code, from), b.at.To-1)+1], "\n")
	start := len(b.body) - len(strings.Join(code[from:], "\n"))
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\n%d %d %s\n%s", b.file, b.from-start, b.to-b.from, b.way, part))
	return hex.EncodeToString(sum[:16])
}
