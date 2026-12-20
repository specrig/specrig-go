// Package cells reads the model of a feature, cells/1: it adds the cells of the
// operations the feature touches and checks that every cell has an answer.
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
	Touches Touches `yaml:"touches"`
	Cells   []Cell  `yaml:"cells"`
}

type Touches struct {
	Serves    []string `yaml:"serves"`
	Consumes  []string `yaml:"consumes"`
	Calls     []string `yaml:"calls"`
	Publishes []string `yaml:"publishes"`
}

type Cell struct {
	Cell   string `yaml:"cell"`
	Answer string `yaml:"answer"`
	Says   Says   `yaml:"says"`
	Whose  string `yaml:"whose"`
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

// Kinds are the cells of an operation or an event, by its key in surface/1.
var Kinds = map[string][]string{
	"serves":   asked,
	"consumes": slices.Concat(asked, []string{"delivered out of order", "naming what does not exist", "failing while it is handled"}),
	"calls": {"no answer", "a refusal", "nonsense", "the work done and the answer lost",
		"stopping between the call and its record"},
	"publishes": {"the record saved and the publish failed", "published and the record not saved"},
}

var keys = []string{"serves", "consumes", "calls", "publishes"}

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
	New   []string
	// Open are the cells left unanswered, with what is wrong with each.
	Open []Note
	// Questions are the cells answered by a question, with the question.
	Questions []Note
	Counts    map[string]int
}

// Fails is whether the specification is unfinished: a cell open or a question asked.
func (r Result) Fails() bool { return len(r.Open)+len(r.Questions) > 0 }

type Note struct{ Cell, Text string }

func (t Touches) of(key string) []string {
	switch key {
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
// when it lacked any, and judges every cell against the service in dir.
func Check(dir, path string) (Result, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	if err := surface.Identify(body, Format); err != nil {
		return Result{}, fmt.Errorf("%s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return Result{}, fmt.Errorf("%s: %w", path, err)
	}
	var file File
	if err := doc.Decode(&file); err != nil {
		return Result{}, fmt.Errorf("%s: %w", path, err)
	}

	var served surface.Surface
	switch s, err := surface.Read(filepath.Join(dir, "tests", "surface.yaml")); {
	case err == nil:
		served = s
	case !errors.Is(err, fs.ErrNotExist):
		return Result{}, err
	}

	r := Result{Counts: map[string]int{}}
	listed := map[string]bool{}
	for _, c := range file.Cells {
		listed[c.Cell] = true
	}
	for _, key := range keys {
		for _, entry := range file.Touches.of(key) {
			if !slices.Contains(of(served, key), entry) {
				r.New = append(r.New, key+" "+entry)
			}
			for _, kind := range Kinds[key] {
				cell := key + " " + entry + " × " + kind
				if !listed[cell] {
					listed[cell] = true
					r.Added = append(r.Added, cell)
					file.Cells = append(file.Cells, Cell{Cell: cell})
				}
			}
		}
	}
	if len(r.Added) > 0 {
		if err := add(&doc, r.Added); err != nil {
			return Result{}, fmt.Errorf("%s: %w", path, err)
		}
		var out bytes.Buffer
		enc := yaml.NewEncoder(&out)
		enc.SetIndent(2)
		if err := enc.Encode(&doc); err != nil {
			return Result{}, err
		}
		if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			return Result{}, err
		}
	}

	cases := flows.Cases(filepath.Join(dir, "tests"))
	seen := map[string]bool{}
	for _, c := range file.Cells {
		open := func(text string) { r.Open = append(r.Open, Note{c.Cell, text}) }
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
		case c.Answer == "out" && strings.TrimSpace(c.Whose) == "":
			open("out says not whose it is")
		default:
			r.Counts[c.Answer]++
			if c.Answer == "question" {
				r.Questions = append(r.Questions, Note{c.Cell, c.Says.String()})
			}
		}
	}
	return r, nil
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
