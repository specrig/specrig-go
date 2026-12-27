// Package cells reads the model of a feature, cells/1: it adds the cells of the
// operations the feature touches, checks that every cell has an answer and writes
// the page of rules.
package cells

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/specrig/specrig-go/flows"
	"github.com/specrig/specrig-go/surface"
)

const Format = "cells/1"

type File struct {
	Specrig string  `yaml:"specrig"`
	Service string  `yaml:"service"`
	Feature string  `yaml:"feature"`
	Model   Model   `yaml:"model"`
	Touches Touches `yaml:"touches"`
	Cells   []Cell  `yaml:"cells"`
}

type Model struct {
	Actors     Lines  `yaml:"actors"`
	States     Lines  `yaml:"states"`
	Rules      []Rule `yaml:"rules"`
	Inputs     Lines  `yaml:"inputs"`
	Neighbours Lines  `yaml:"neighbours"`
}

// YAML reads a sentence with an unquoted ": " in it as a mapping.
type Lines []string

func (l *Lines) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.SequenceNode:
		for _, item := range node.Content {
			if err := l.UnmarshalYAML(item); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			var says string
			if err := node.Content[i+1].Decode(&says); err != nil {
				return err
			}
			*l = append(*l, node.Content[i].Value+": "+says)
		}
	default:
		if says := strings.TrimSpace(node.Value); says != "" && node.Tag != "!!null" {
			*l = append(*l, says)
		}
	}
	return nil
}

type Rule struct {
	Rule  string `yaml:"rule"`
	Whose string `yaml:"whose"`
}

func (r *Rule) UnmarshalYAML(node *yaml.Node) error {
	if ruleKeys(node) {
		type plain Rule
		return node.Decode((*plain)(r))
	}
	var says Lines
	if err := node.Decode(&says); err != nil {
		return err
	}
	r.Rule = strings.Join(says, "; ")
	return nil
}

func ruleKeys(node *yaml.Node) bool {
	for i := 0; node.Kind == yaml.MappingNode && i < len(node.Content); i += 2 {
		if node.Content[i].Value == "rule" {
			return true
		}
	}
	return false
}

type Touches struct {
	Pages     []string `yaml:"pages"`
	Serves    []string `yaml:"serves"`
	Consumes  []string `yaml:"consumes"`
	Calls     []string `yaml:"calls"`
	Publishes []string `yaml:"publishes"`
	Code      []string `yaml:"code"`
}

type Cell struct {
	Cell   string `yaml:"cell"`
	Answer string `yaml:"answer"`
	Says   Says   `yaml:"says"`
	Whose  string `yaml:"whose"`
	Awaits string `yaml:"awaits"`
}

// awaited is the neighbour an answer holds only once it has changed, and what it has to do.
func (c Cell) awaited() (neighbour, does string, ok bool) {
	neighbour, does, _ = strings.Cut(c.Awaits, ": ")
	neighbour, does = strings.TrimSpace(neighbour), strings.TrimSpace(does)
	return neighbour, does, neighbour != "" && does != ""
}

// Says is the answer of a cell: one text, or the cases and cells a case or as names.
type Says []string

func (s *Says) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.SequenceNode {
		return node.Decode((*[]string)(s))
	}
	var one string
	if err := node.Decode(&one); err != nil {
		return err
	}
	*s = Says{one}
	return nil
}

func (s Says) String() string { return strings.Join(s, "; ") }

func (s Says) empty() bool {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

var Answers = []string{"case", "as", "fact", "out", "question"}

var asked = []string{
	"zero or negative", "empty or missing", "enormous", "malformed",
	"unknown or someone else's", "the same request again", "two at the same time",
}

// Kinds are the cells of a page, an operation or an event, by its key in touches.
var Kinds = map[string][]string{
	"pages":    {"opened by its link", "reloaded or gone back to", "the session over", "changed elsewhere since it opened"},
	"serves":   asked,
	"consumes": slices.Concat(asked, []string{"delivered out of order", "naming what does not exist", "failing while it is handled"}),
	"calls": {"no answer", "a refusal", "nonsense", "the work done and the answer lost",
		"stopping between the call and its record"},
	"publishes": {"the record saved and the publish failed", "published and the record not saved"},
}

// What an app asks of a backend is asked about as its user meets it.
var (
	reads = []string{"still on its way", "nothing in it", "missing a field it may lack", "a refusal", "no answer",
		"answered after a later one"}
	changes = []string{"something typed empty or malformed", "pressed again before the answer", "a refusal",
		"no answer, the work done or not", "the user gone before the answer"}
)

var keys = []string{"pages", "serves", "consumes", "calls", "publishes"}

func kinds(key, entry string, app bool) []string {
	switch verb, _, _ := strings.Cut(entry, " "); {
	case key != "calls" || !app:
		return Kinds[key]
	case verb == "GET", verb == "HEAD":
		return reads
	default:
		return changes
	}
}

// An app's surface has clients alone, and before it has any code only the model says it is one.
func (t Touches) ofApp(s surface.Surface) bool {
	return len(s.Serves)+len(s.Consumes)+len(s.Calls)+len(s.Publishes) == 0 &&
		(len(s.Clients) > 0 || len(t.Pages) > 0 && len(t.Serves)+len(t.Consumes) == 0)
}

func requests(s surface.Surface) []string {
	var out []string
	for _, of := range s.Clients {
		out = append(out, of...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Dir is where a service keeps the models of its features, one file each.
var Dir = filepath.Join("tests", "cells")

// Models are the files in the service's Dir, none when it has no Dir.
func Models(service string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(service, Dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".yaml" {
			files = append(files, filepath.Join(service, Dir, e.Name()))
		}
	}
	return files, nil
}

type Result struct {
	Added []string
	// Dropped are the cells of the code that nothing asks any more.
	Dropped []Note
	// Unwritten is whether the file is left without what was added and dropped.
	Unwritten bool
	New       []string
	// Open are the cells left unanswered and the parts not as the format has them.
	Open []Note
	// Questions are the cells answered by a question, with the question.
	Questions []Note
	// Unagreed are the rules with no whose; they fail nothing.
	Unagreed []string
	// Awaited are the changes of neighbours the answers wait for.
	Awaited []Note
	Counts  map[string]int
}

// Fails is whether the specification is unfinished: a cell open or a question asked.
func (r Result) Fails() bool { return len(r.Open)+len(r.Questions) > 0 }

// Summary is the count of each answer and of what fails nothing and is not done either.
func Summary(results ...Result) string {
	total, open, awaited, unagreed, counts := 0, 0, 0, map[string]bool{}, map[string]int{}
	for _, r := range results {
		open, awaited = open+len(r.Open), awaited+len(r.Awaited)
		// Two models may name one file of cases, and its rules are theirs both.
		for _, rule := range r.Unagreed {
			unagreed[rule] = true
		}
		for answer, n := range r.Counts {
			total += n
			counts[answer] += n
		}
	}
	var each []string
	for _, answer := range Answers {
		each = append(each, fmt.Sprintf("%s %d", answer, counts[answer]))
	}
	out := fmt.Sprintf("cells: %d — %s; rules nobody has agreed to: %d", total, strings.Join(each, ", "), len(unagreed))
	if awaited > 0 {
		out += fmt.Sprintf("; awaited of neighbours: %d", awaited)
	}
	if open > 0 {
		out += fmt.Sprintf("; open: %d", open)
	}
	return out
}

type Note struct{ Cell, Text string }

func (t Touches) of(key string) []string {
	switch key {
	case "pages":
		return t.Pages
	case "serves":
		return t.Serves
	case "consumes":
		return t.Consumes
	case "calls":
		return t.Calls
	default:
		return t.Publishes
	}
}

func of(s surface.Surface, key string) []string {
	switch key {
	case "serves":
		return s.Serves
	case "consumes":
		return s.Consumes
	case "calls":
		return s.Calls
	default:
		return s.Publishes
	}
}

// Check adds the missing cells of touches to the file at path, writing it back
// when it lacked any, and judges every cell against the service in dir. With a
// system, the root of the services' set, their records add cells too, and so does what
// was found in the code. What was found by breaks and bare answers is written nowhere:
// they are run while the models are closed.
func Check(dir, path, system string, found ...Found) (Result, error) {
	file, doc, err := read(path)
	if err != nil {
		return Result{}, err
	}

	var served surface.Surface
	switch s, err := surface.Read(filepath.Join(dir, "tests", "surface.yaml")); {
	case err == nil:
		served = s
	case !errors.Is(err, fs.ErrNotExist):
		return Result{}, err
	}

	var links []flows.Link
	if system != "" {
		if links, err = flows.Disagreements(system, file.Service, file.Touches.Calls); err != nil {
			return Result{}, err
		}
	}

	app := file.Touches.ofApp(served)
	if app {
		served.Calls = requests(served)
	}
	// Pages are in no record, nor are the requests of an app whose client the stack cannot read.
	unrecorded := func(key string) bool { return key == "pages" || app && key == "calls" && len(served.Calls) == 0 }

	r := Result{Counts: map[string]int{}}
	listed := map[string]bool{}
	for _, c := range file.Cells {
		listed[c.Cell] = true
	}
	for _, key := range keys {
		for _, entry := range file.Touches.of(key) {
			if !unrecorded(key) && !slices.Contains(of(served, key), entry) {
				r.New = append(r.New, key+" "+entry)
			}
			for _, kind := range slices.Concat(kinds(key, entry, app), disputed(links, file.Service, key, entry)) {
				cell := key + " " + entry + " × " + kind
				if !listed[cell] {
					listed[cell] = true
					r.Added = append(r.Added, cell)
					file.Cells = append(file.Cells, Cell{Cell: cell})
				}
			}
		}
	}
	parts := file.Touches.parts(dir)
	for _, p := range parts {
		if p.missing {
			r.New = append(r.New, "code "+p.entry)
		}
	}
	at := map[string]string{}
	settled := map[string]string{}
	if len(found) > 0 {
		others := map[string]bool{}
		paths, _ := Models(dir)
		for _, other := range paths {
			if f, _, err := read(other); err == nil && other != path {
				for _, c := range f.Cells {
					others[c.Cell] = true
				}
			}
		}
		for _, f := range found {
			for _, p := range f.Places {
				cell := p.cell()
				at[cell] = p.where()
				if file.Touches.has(parts, p) && !listed[cell] && !others[cell] {
					listed[cell] = true
					r.Added = append(r.Added, cell)
					file.Cells = append(file.Cells, Cell{Cell: cell})
				}
			}
			for _, c := range file.Cells {
				if strings.HasPrefix(c.Cell, f.kind) && !f.asks(c.Cell) {
					settled[c.Cell] = ofCode[f.kind].settled
				}
			}
		}
		file.Cells = slices.DeleteFunc(file.Cells, func(c Cell) bool {
			if settled[c.Cell] == "" || !c.fallsWithItsCode() {
				return false
			}
			r.Dropped = append(r.Dropped, Note{c.Cell, strings.TrimSpace(c.Answer+" "+c.Says.String()) + " — " + settled[c.Cell]})
			return true
		})
	}
	r.Unwritten = len(r.Added)+len(r.Dropped) > 0 && slices.ContainsFunc(found, func(f Found) bool { return f.kind != codeCell })
	if len(r.Added)+len(r.Dropped) > 0 && !r.Unwritten {
		if err := add(doc, r.Added); err != nil {
			return Result{}, fmt.Errorf("%s: %w", path, err)
		}
		drop(doc, r.Dropped)
		var out bytes.Buffer
		enc := yaml.NewEncoder(&out)
		enc.SetIndent(2)
		if err := enc.Encode(doc); err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			return Result{}, err
		}
	}

	r.Open = unknownKeys(doc.Content[0])
	if served.Service != "" && file.Service != served.Service {
		r.Open = append(r.Open, Note{"service", fmt.Sprintf("the model is of %q, the surface of %q", file.Service, served.Service)})
	}
	if app && len(file.Touches.Pages) == 0 {
		r.Open = append(r.Open, Note{"touches", "no page of the app is named under pages"})
	}
	var open []Note
	open, r.Unagreed = file.judgeRules(flows.Features(filepath.Join(dir, "tests")), siblings(dir))
	r.Open = append(r.Open, open...)
	cases := flows.Cases(filepath.Join(dir, "tests"))
	by := file.byName()
	seen := map[string]bool{}
	for _, c := range file.Cells {
		open := func(text string) {
			if where := at[c.Cell]; where != "" {
				text += ", " + where
			}
			r.Open = append(r.Open, Note{c.Cell, text})
		}
		switch {
		case strings.TrimSpace(c.Cell) == "":
			open("a cell with no name")
			continue
		case seen[c.Cell]:
			open("listed twice")
			continue
		}
		seen[c.Cell] = true
		var unheld []string
		for _, n := range c.Says {
			n = strings.TrimSpace(n)
			if c.Answer == "case" && !cases[n] || c.Answer == "as" && (n == c.Cell || !listed[n] && !cases[n]) {
				unheld = append(unheld, n)
			}
		}
		_, loop := finalAnswers(by, c, nil)
		neighbour, does, awaited := c.awaited()
		switch {
		case c.Answer == "":
			open("no answer")
		case !slices.Contains(Answers, c.Answer):
			open(fmt.Sprintf("%q is no answer (%s)", c.Answer, strings.Join(Answers, ", ")))
		case c.Says.empty():
			open(c.Answer + " says nothing")
		case c.Answer == "case" && len(unheld) > 0:
			open("no case below tests/ is " + strings.Join(unheld, "; "))
		case c.Answer == "as" && len(unheld) > 0:
			open("no other cell of the file and no case below tests/ is " + strings.Join(unheld, "; "))
		case loop != nil:
			open("ends in no answer: " + strings.Join(loop, " → "))
		case c.Answer == "out" && strings.TrimSpace(c.Whose) == "":
			open("out says not whose it is")
		case c.Awaits != "" && !awaited:
			open("awaits is not \"<service>: <what it has to do>\"")
		case awaited && strings.TrimSpace(c.Whose) == "":
			open("awaits " + neighbour + " and says not whose word it is")
		case c.Answer == "case" && at[c.Cell] != "":
			open(ofCode[kindOf(c.Cell)].missed)
		case settled[c.Cell] != "":
			open(settled[c.Cell] + ": does the answer still hold?")
		default:
			r.Counts[c.Answer]++
			if awaited {
				r.Awaited = append(r.Awaited, Note{neighbour, does})
			}
			if c.Answer == "question" {
				r.Questions = append(r.Questions, Note{c.Cell, c.Says.String()})
			}
		}
	}
	return r, nil
}

func read(path string) (File, *yaml.Node, error) {
	var file File
	body, err := os.ReadFile(path)
	if err != nil {
		return file, nil, err
	}
	if err := surface.Identify(body, Format); err != nil {
		return file, nil, fmt.Errorf("%s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return file, nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := doc.Decode(&file); err != nil {
		return file, nil, fmt.Errorf("%s: %w", path, err)
	}
	return file, &doc, nil
}

func unknownKeys(root *yaml.Node) []Note {
	var out []Note
	look := func(of string, node *yaml.Node, known ...string) {
		if node.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			if key := node.Content[i].Value; !slices.Contains(known, key) {
				out = append(out, Note{of, fmt.Sprintf("%s has no key %q", Format, key)})
			}
		}
	}
	look("the file", root, "specrig", "service", "feature", "model", "touches", "cells")
	for i := 0; i+1 < len(root.Content); i += 2 {
		switch value := root.Content[i+1]; root.Content[i].Value {
		case "model":
			look("model", value, "actors", "states", "rules", "inputs", "neighbours")
			for j := 0; j+1 < len(value.Content); j += 2 {
				for _, item := range value.Content[j+1].Content {
					if value.Content[j].Value == "rules" && ruleKeys(item) {
						look("model", item, "rule", "whose")
					}
				}
			}
		case "touches":
			look("touches", value, append(slices.Clone(keys), "code")...)
		case "cells":
			for _, c := range value.Content {
				var named Cell
				_ = c.Decode(&named)
				look(named.Cell, c, "cell", "answer", "says", "whose", "awaits")
			}
		}
	}
	return out
}

const (
	codeCell  = "code "
	breakCell = "break "
	bareCell  = "bare "
)

// ofCode is what is said of the cells a run of the suite adds, by what their names begin with.
var ofCode = map[string]struct{ missed, settled string }{
	codeCell:  {"the case does not run it", "the cases run it now, or the code is gone"},
	breakCell: {"the case does not notice it", "a case notices it now, or the condition is gone"},
	bareCell:  {"the app still breaks without it", "the app does without it now, or no case is answered with it"},
}

func kindOf(cell string) string {
	for kind := range ofCode {
		if strings.HasPrefix(cell, kind) {
			return kind
		}
	}
	return ""
}

// Found is what a run of the suite left for the models to ask about.
type Found struct {
	Places []Place
	kind   string
	asks   func(cell string) bool // whether a cell of its kind is still to be asked
}

// An answer someone gave outlives the code it was given for, until they say so.
func (c Cell) fallsWithItsCode() bool {
	return c.Answer == "case" || strings.TrimSpace(c.Whose) == "" && c.Answer != "out" && c.Answer != "question"
}

func (f File) byName() map[string]Cell {
	by := map[string]Cell{}
	for _, c := range f.Cells {
		by[c.Cell] = c
	}
	return by
}

func finalAnswers(by map[string]Cell, c Cell, path []string) (out []Cell, loop []string) {
	if c.Answer != "as" {
		return []Cell{c}, nil
	}
	path = append(path, c.Cell)
	for _, n := range c.Says {
		n = strings.TrimSpace(n)
		next, listed := by[n]
		if i := slices.Index(path, n); i >= 0 {
			return nil, append(slices.Clone(path[i:]), n)
		}
		if !listed {
			out = append(out, Cell{Cell: c.Cell, Answer: "case", Says: Says{n}})
			continue
		}
		more, loop := finalAnswers(by, next, path)
		if loop != nil {
			return nil, loop
		}
		out = append(out, more...)
	}
	return out, nil
}

func (f File) ownFeatures(all []flows.Feature) []flows.Feature {
	var says []string
	for _, r := range f.Model.Rules {
		says = append(says, r.Rule)
	}
	for _, c := range f.Cells {
		if c.Answer == "case" || c.Answer == "as" {
			says = append(says, c.Says...)
		}
	}
	return slices.DeleteFunc(slices.Clone(all), func(of flows.Feature) bool {
		return !slices.ContainsFunc(says, func(s string) bool {
			file, _, ok := named(s)
			return ok && in(of, file)
		})
	})
}

func named(says string) (file, title string, ok bool) {
	file, title, ok = strings.Cut(strings.TrimSpace(says), ".feature: ")
	return file + ".feature", title, ok
}

func in(f flows.Feature, file string) bool {
	return f.File == file || strings.HasSuffix(f.File, "/"+file)
}

func holds(features []flows.Feature, file, title string) bool {
	return slices.ContainsFunc(features, func(f flows.Feature) bool { return in(f, file) && slices.Contains(f.Rules, title) })
}

// A Rule may be agreed to in one model and stand in a file another names too.
func siblings(dir string) []File {
	var out []File
	paths, _ := Models(dir)
	for _, path := range paths {
		if f, _, err := read(path); err == nil {
			out = append(out, f)
		}
	}
	return out
}

func agreed(models []File, f flows.Feature, title string) (whose string) {
	for _, m := range models {
		for _, r := range m.Model.Rules {
			if file, t, ok := named(r.Rule); ok && t == title && in(f, file) && strings.TrimSpace(r.Whose) != "" {
				return r.Whose
			}
		}
	}
	return ""
}

func (f File) judgeRules(features []flows.Feature, siblings []File) (open []Note, unagreed []string) {
	own := f.ownFeatures(features)
	bare := func(s string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), ".")) }
	for _, r := range f.Model.Rules {
		file, title, names := named(r.Rule)
		repeated := ""
		for _, of := range own {
			for _, t := range of.Rules {
				if !names && bare(t) == bare(r.Rule) {
					repeated = of.File + ": " + t
				}
			}
		}
		switch {
		case strings.TrimSpace(r.Rule) == "":
			open = append(open, Note{"model", "a rule that says nothing"})
		case names && !holds(features, file, title):
			open = append(open, Note{"model", "no Rule with a case below tests/ is " + r.Rule})
		case repeated != "":
			open = append(open, Note{"model", fmt.Sprintf("the cases have the rule already: name it, %q", repeated)})
		case !names && strings.TrimSpace(r.Whose) == "":
			unagreed = append(unagreed, r.Rule)
		}
	}
	stated := false
	for _, of := range own {
		for _, t := range of.Rules {
			stated = true
			if agreed(append(siblings, f), of, t) == "" {
				unagreed = append(unagreed, of.File+": "+t)
			}
		}
	}
	if len(f.Model.Rules) == 0 && !stated {
		open = append(open, Note{"model", "no rule of the feature is written"})
	}
	return open, unagreed
}

// disputed are the kinds an entry has from the refusals this service's cases and
// another's disagree on.
func disputed(links []flows.Link, service, key, entry string) []string {
	var kinds []string
	for _, l := range links {
		if !surface.Takes(l.Message, entry) {
			continue
		}
		switch {
		case key == "calls" && l.From == service:
			for _, refusal := range l.NeverMet {
				kinds = append(kinds, "a refusal: "+refusal)
			}
		case key == "serves" && l.To == service:
			for _, refusal := range l.NeverGiven {
				kinds = append(kinds, l.From+" expects "+refusal)
			}
		}
	}
	return kinds
}

// add appends a cell with no answer for each name to the cells of doc, keeping
// everything else as written.
func add(doc *yaml.Node, names []string) error {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return errors.New("not a mapping")
	}
	root := doc.Content[0]
	var list *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "cells" {
			list = root.Content[i+1]
		}
	}
	if list == nil {
		list = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "cells"}, list)
	}
	if list.Kind == yaml.ScalarNode && list.Tag == "!!null" {
		*list = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	}
	if list.Kind != yaml.SequenceNode {
		return errors.New("cells is not a list")
	}
	scalar := func(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }
	for _, name := range names {
		list.Content = append(list.Content, &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
			scalar("cell"), scalar(name), scalar("answer"), scalar(""), scalar("says"), scalar(""),
		}})
	}
	return nil
}

func drop(doc *yaml.Node, cells []Note) {
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != "cells" {
			continue
		}
		list := root.Content[i+1]
		list.Content = slices.DeleteFunc(list.Content, func(node *yaml.Node) bool {
			var c Cell
			_ = node.Decode(&c)
			return slices.ContainsFunc(cells, func(n Note) bool { return n.Cell == c.Cell })
		})
	}
}
