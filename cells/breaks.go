package cells

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Break is a condition of the service made always true or always false.
type Break struct {
	condition
	way  string
	body string
}

func (b Break) place() Place {
	return Place{kind: breakCell, File: b.file, Text: b.text + " × always " + b.way, At: []Span{b.at}}
}

// breaksOf are both breaks of every condition in a file.
func breaksOf(dir, file string) []Break {
	body, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil
	}
	code := strings.Split(string(body), "\n")
	var out []Break
	for _, c := range conditions(file, string(body)) {
		c.text = strings.Join(strings.Fields(leadsTo(code, c.at.From-1)+" "+c.text), " ")
		for _, way := range []string{"false", "true"} {
			out = append(out, Break{c, way, string(body)})
		}
	}
	return out
}

// Choose is what to break in the service: the conditions in the code of the models and,
// with a revision, those changed since the branch left it, in any code when no model is
// given. What unrun has already is not chosen.
func Choose(dir string, models []string, since string, unrun []Place) ([]Break, error) {
	files, err := sources(dir)
	if err != nil {
		return nil, err
	}
	var lines map[string][]Span
	if since != "" {
		if lines, err = changed(dir, since); err != nil {
			return nil, err
		}
	}
	var parts []part
	for _, model := range models {
		f, _, err := read(model)
		if err != nil {
			return nil, err
		}
		parts = append(parts, f.Touches.parts(dir)...)
	}
	dead := func(file string, line int) bool {
		return slices.ContainsFunc(unrun, func(p Place) bool { return p.File == file && within(p.At, line) })
	}
	var out []Break
	for _, file := range files {
		at, touched := lines[file]
		if since != "" && !touched {
			continue
		}
		for _, b := range breaksOf(dir, file) {
			switch place := b.place(); {
			case len(models) > 0 && !slices.ContainsFunc(parts, func(p part) bool { return p.has(place) }):
			case at != nil && !slices.ContainsFunc(at, func(s Span) bool { return s.From <= b.at.To && b.at.From <= s.To }):
			case dead(file, b.at.From) || dead(file, b.at.To):
			case b.way == "false" && dead(file, b.then) || b.way == "true" && dead(file, b.past):
			default:
				out = append(out, b)
			}
		}
	}
	return out, nil
}

func within(spans []Span, line int) bool {
	return slices.ContainsFunc(spans, func(s Span) bool { return s.From <= line && line <= s.To })
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "core.quotepath=off"}, args...)...).Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(failed.Stderr)))
	}
	return string(out), err
}

func sources(dir string) ([]string, error) {
	files, err := listed(dir)
	return slices.DeleteFunc(files, func(f string) bool { return Language(f) == "" || strings.HasPrefix(f, "tests/") }), err
}

func listed(dir string) ([]string, error) {
	var files []string
	if out, err := git(dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "."); err == nil {
		files = strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	} else {
		err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() && path != dir && (strings.HasPrefix(e.Name(), ".") || slices.Contains([]string{"node_modules", "vendor", "bin", "obj", "dist"}, e.Name())) {
				return filepath.SkipDir
			}
			if rel, err := filepath.Rel(dir, path); err == nil && !e.IsDir() {
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

var hunk = regexp.MustCompile(`^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)

// changed are the lines of each file changed since the branch left the revision, and no
// lines for a file git does not have yet: all of it is new.
func changed(dir, since string) (map[string][]Span, error) {
	base, err := git(dir, "merge-base", since, "HEAD")
	if err != nil {
		return nil, err
	}
	diff, err := git(dir, "diff", "--no-ext-diff", "--no-color", "--unified=0", "--relative",
		"--src-prefix=a/", "--dst-prefix=b/", strings.TrimSpace(base), "--", ".")
	if err != nil {
		return nil, err
	}
	out := map[string][]Span{}
	file := ""
	for _, line := range strings.Split(diff, "\n") {
		if name, ok := strings.CutPrefix(line, "+++ "); ok {
			file = strings.TrimPrefix(strings.TrimRight(name, "\t\r"), "b/")
		}
		if m := hunk.FindStringSubmatch(line); m != nil {
			from, _ := strconv.Atoi(m[1])
			n := 1
			if m[2] != "" {
				n, _ = strconv.Atoi(m[2])
			}
			if n > 0 {
				out[file] = append(out[file], Span{from, from + n - 1})
			}
		}
	}
	added, err := git(dir, "ls-files", "-z", "--others", "--exclude-standard", "--", ".")
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(added, "\x00") {
		out[name] = nil
	}
	return out, nil
}

// Suite is how the whole suite of a service is run.
type Suite struct {
	Dir     string
	Command []string
	First   []string // runs the cases likeliest to notice
	Again   bool     // forgets what earlier runs found
}

// Ran is one run of the suite with a text in place of a file.
type Ran struct {
	Green bool
	Taken bool // the suite says it ran the service with the text
	Late  bool // it did not come back in time
	Took  time.Duration
	Tail  string
}

// Broken is what the suite made of the breaks.
type Broken struct {
	Noticed   int
	Unnoticed []Place
	Untried   []Note
	Known     int           // of those noticed and not, from an earlier run
	Left      int           // there was no time for
	Took      time.Duration // by the last command run on the files as they are
	noticed   map[string]int
}

func (b *Broken) take(one Break, made string) {
	place := one.place()
	if made == noticed {
		b.Noticed++
		b.noticed[place.cell()]++
	} else {
		b.Unnoticed = append(b.Unnoticed, place)
	}
}

type tail struct{ kept []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.kept = append(t.kept, p...)
	t.kept = t.kept[max(0, len(t.kept)-16*1024):]
	return len(p), nil
}

func (t *tail) lines(n int) string {
	var lines []string
	for _, line := range strings.Split(string(t.kept), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, "    "+strings.TrimRight(line, " \t\r"))
		}
	}
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

// Run runs the suite once with text in place of a file of the service; with no file, on
// the files as they are. langs are the languages of the files to be broken.
func (s Suite) Run(ctx context.Context, file, text string, langs []string, limit time.Duration, out io.Writer) (Ran, error) {
	service, err := filepath.Abs(s.Dir)
	if err != nil {
		return Ran{}, err
	}
	if service, err = filepath.EvalSymlinks(service); err != nil {
		return Ran{}, err
	}
	dir, err := os.MkdirTemp("", "specrig-break-")
	if err != nil {
		return Ran{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return Ran{}, err
	}

	replace := map[string]string{}
	if file != "" {
		real := filepath.Join(service, filepath.FromSlash(file))
		instead := filepath.Join(dir, "with", filepath.Base(file))
		if Language(file) == "cs" {
			text = fmt.Sprintf("#line 1 \"%s\"\n%s", real, text)
		}
		replace[real] = instead
		if err := os.Mkdir(filepath.Dir(instead), 0o755); err != nil {
			return Ran{}, err
		}
		if err := os.WriteFile(instead, []byte(text), 0o644); err != nil {
			return Ran{}, err
		}
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return Ran{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.json"), overlay, 0o644); err != nil {
		return Ran{}, err
	}
	env, err := compilers(service, dir, replace, langs)
	if err != nil {
		return Ran{}, err
	}

	s.Dir = service
	r, err := s.exec(ctx, append([]string{"SPECRIG_BREAK=" + dir}, env...), limit, out)
	_, missing := os.Stat(filepath.Join(dir, "taken"))
	r.Taken = missing == nil
	return r, err
}

func (s Suite) exec(ctx context.Context, env []string, limit time.Duration, out io.Writer) (Ran, error) {
	timed, stop := ctx, func() {}
	if limit > 0 {
		timed, stop = context.WithTimeout(ctx, limit)
	}
	defer stop()
	kept := &tail{}
	cmd := exec.CommandContext(timed, s.Command[0], s.Command[1:]...)
	cmd.Dir = s.Dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = io.MultiWriter(kept, out)
	cmd.Stderr = cmd.Stdout
	cmd.WaitDelay = 5 * time.Second
	together(cmd)
	began := time.Now()
	err := cmd.Run()
	r := Ran{Green: err == nil, Late: timed.Err() != nil, Took: time.Since(began), Tail: kept.lines(6)}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	var failed *exec.ExitError
	if err != nil && !errors.As(err, &failed) && !r.Late {
		return r, err
	}
	return r, nil
}

// compilers is what tells a compiler to take the texts itself.
func compilers(service, dir string, replace map[string]string, langs []string) ([]string, error) {
	var env []string
	if slices.Contains(langs, "go") {
		cmd := exec.Command("go", "env", "GOFLAGS")
		cmd.Dir = service
		flags, _ := cmd.Output()
		overlay := "-overlay=" + filepath.Join(dir, "overlay.json")
		if strings.Contains(overlay, " ") {
			overlay = "'" + overlay + "'"
		}
		// A result out of go's cache is a suite that did not run.
		env = append(env, "GOFLAGS="+strings.TrimSpace(strings.TrimSpace(string(flags))+" -count=1 "+overlay))
	}
	if slices.Contains(langs, "cs") {
		targets := filepath.Join(dir, "break.targets")
		if err := os.WriteFile(targets, []byte(msbuild(dir, replace)), 0o644); err != nil {
			return nil, err
		}
		env = append(env, "CustomAfterMicrosoftCommonTargets="+targets)
	}
	return env, nil
}

// msbuild swaps the file in the project that compiles it, before the list of what it
// compiles is compared with the last build's.
func msbuild(dir string, replace map[string]string) string {
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;", "'", "%27").Replace
	var swaps strings.Builder
	for real, with := range replace {
		fmt.Fprintf(&swaps, `
      <SpecrigBroken Include="@(Compile)" Condition="'%%(FullPath)' == '%s'" />
      <Compile Remove="@(SpecrigBroken)" />
      <Compile Include="%s" Condition="'@(SpecrigBroken)' != ''" />`, escape(real), escape(with))
	}
	return `<Project>
  <PropertyGroup>
    <TreatWarningsAsErrors>false</TreatWarningsAsErrors>
  </PropertyGroup>
  <Target Name="SpecrigBreak" BeforeTargets="_GenerateCompileDependencyCache;CoreCompile">
    <ItemGroup>` + swaps.String() + `
    </ItemGroup>
    <Touch Files="` + escape(filepath.Join(dir, "compiled")) + `" AlwaysCreate="true" Condition="'@(SpecrigBroken)' != ''" />
  </Target>
</Project>
`
}

// Leaves is whether a run leaves what it built from the file in the service's directory.
func Leaves(file string) bool {
	return slices.Contains([]string{"cs", "js", "vue", "svelte"}, Language(file))
}

// slack is what a run may take over three times the suite's own time.
var slack = 30 * time.Second

// Try runs each break on First and, where that stays green, on the whole suite. It starts
// no run it has no time for, and takes what an earlier Try found for what has not changed.
func (s Suite) Try(ctx context.Context, breaks []Break, most time.Duration) (Broken, error) {
	broken := Broken{noticed: map[string]int{}}
	known, err := recall(s.Dir, s.Again)
	if err != nil {
		return broken, err
	}
	var left []Break
	var langs []string
	leaves := false
	for _, b := range breaks {
		switch made := known.of(b); made {
		case noticed, unnoticed:
			broken.Known++
			broken.take(b, made)
		default:
			left = append(left, b)
			langs = append(langs, Language(b.file))
			leaves = leaves || Leaves(b.file)
		}
	}
	began, ran, late := time.Now(), false, false
	stages := [][]string{s.First, s.Command}
	if len(s.First) == 0 {
		stages = stages[1:]
	}
	for i, command := range stages {
		stage, whole := Suite{Dir: s.Dir, Command: command}, i == len(stages)-1
		var todo, green []Break
		for _, b := range left {
			if !whole && known.of(b) == passed {
				green = append(green, b)
			} else {
				todo = append(todo, b)
			}
		}
		if len(todo) == 0 || late {
			continue
		}
		// Timed before any break: the first one may never end.
		took, sure := known.took(command), false
		if remains := most - time.Since(began); took == 0 && remains > 0 {
			r, err := stage.asTheyAre(ctx, langs, remains, "")
			if err != nil {
				return broken, err
			}
			if took, sure = r.Took, true; !r.Late {
				known.time(command, took)
			}
		}
		for n, b := range todo {
			broken.Took = took
			if late = took >= most-time.Since(began); late {
				green = append(green, todo[n:]...)
				break
			}
			ran = true
			r, err := stage.Run(ctx, b.file, b.always(b.body, b.way), langs, 3*took+slack, io.Discard)
			// Timed by an earlier Try, the suite may be red by now for a reason of its own.
			if err == nil && !sure && !(r.Green && r.Taken) {
				var now Ran
				if now, err = stage.asTheyAre(ctx, langs, 0, ""); err == nil {
					took, sure = now.Took, true
					known.time(command, took)
				}
				if err == nil && r.Late && r.Took < 3*took+slack {
					green = append(green, b)
					continue
				}
			}
			broken.Took = took
			untried := func(why string) {
				place := b.place()
				broken.Untried = append(broken.Untried, Note{fmt.Sprintf("%s:%s %s", place.File, place.Lines(), place.Text), why})
			}
			switch {
			case err != nil:
				return broken, err
			case r.Late, !r.Green && r.Taken:
				known.keep(b, noticed)
				broken.take(b, noticed)
			case r.Green && !whole:
				known.keep(b, passed)
				green = append(green, b)
			case r.Taken:
				known.keep(b, unnoticed)
				broken.take(b, unnoticed)
			case r.Green:
				untried("the suite does not load the file")
			default:
				untried("does not build or start:\n" + r.Tail)
			}
		}
		left = green
	}
	broken.Left = len(left)
	slices.SortStableFunc(broken.Unnoticed, func(a, b Place) int {
		return cmp.Or(strings.Compare(a.File, b.File), a.At[0].From-b.At[0].From)
	})
	if leaves && ran {
		_, err = Suite{Dir: s.Dir, Command: stages[0]}.asTheyAre(ctx, langs, 0, " after the breaks")
	}
	return broken, err
}

func (s Suite) asTheyAre(ctx context.Context, langs []string, limit time.Duration, when string) (Ran, error) {
	r, err := s.Run(ctx, "", "", langs, limit, io.Discard)
	switch {
	case err != nil, r.Late:
	case !r.Green:
		err = fmt.Errorf("`%s` is red on the files as they are%s:\n%s", strings.Join(s.Command, " "), when, r.Tail)
	case !r.Taken:
		err = fmt.Errorf("`%s` takes no break: its harness knows no SPECRIG_BREAK, or the command does not hand it on", strings.Join(s.Command, " "))
	}
	return r, err
}

// merged has the places that read the same as one.
func merged(places []Place) []Place {
	var out []Place
	for _, p := range places {
		if i := slices.IndexFunc(out, func(o Place) bool { return o.cell() == p.cell() }); i >= 0 {
			out[i].At = append(slices.Clone(out[i].At), p.At...)
		} else {
			out = append(out, p)
		}
	}
	return out
}

// Found is what the models are to ask about the breaks.
func (b Broken) Found(dir string) Found {
	there := map[string]map[string]int{}
	return Found{kind: breakCell, Places: merged(b.Unnoticed), asks: func(cell string) bool {
		file, _, _ := strings.Cut(strings.TrimPrefix(cell, breakCell), " × ")
		if there[file] == nil {
			there[file] = map[string]int{}
			for _, of := range breaksOf(dir, file) {
				there[file][of.place().cell()]++
			}
		}
		return there[file][cell] > b.noticed[cell]
	}}
}
