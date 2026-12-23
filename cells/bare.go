package cells

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Field is one an answer of a backend had, and how its contract lets it go without.
type Field struct {
	Request string `json:"request"`
	Field   string `json:"field"`
}

func (f Field) place() Place { return Place{kind: bareCell, File: f.Request, Text: f.Field} }

// answered is what the harness of an app tells of one case.
type answered struct {
	Case   string   `json:"case"`
	Title  string   `json:"title"`
	Fields []Field  `json:"fields"`
	Tried  bool     `json:"tried"`
	Broke  []string `json:"broke"`
}

func (a answered) feature() string {
	file, _, _ := strings.Cut(a.Title, ".feature: ")
	return file
}

// Bare is what became of an app on answers short of a field.
type Bare struct {
	Fields  int
	Broke   []Place
	Untried []Field
	Left    int // there was no time for
	Took    time.Duration
	asked   map[string]bool // the cells of the fields there was no word on
}

// One screen may do without a field another breaks without.
const casesOfAField = 3

// Bare runs the suite as it is, and then with one field gone from the answers of each
// case until each field has been tried. It starts no run it has no time for.
func (s Suite) Bare(ctx context.Context, most time.Duration) (Bare, error) {
	began := time.Now()
	dir, err := os.MkdirTemp("", "specrig-bare-")
	if err != nil {
		return Bare{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	r, cases, err := s.answered(ctx, filepath.Join(dir, "0"), nil)
	command := strings.Join(s.Command, " ")
	switch {
	case err != nil:
		return Bare{}, err
	case !r.Green:
		return Bare{}, fmt.Errorf("`%s` is red on the answers its steps give:\n%s", command, r.Tail)
	case len(cases) == 0:
		return Bare{}, fmt.Errorf("`%s` tells nothing of its answers: its harness knows no SPECRIG_BARE, or the command does not hand it on", command)
	}
	usual := map[string]bool{}
	holders := map[Field][]answered{}
	for _, c := range cases {
		for _, broke := range c.Broke {
			usual[broke] = true
		}
		for _, f := range c.Fields {
			holders[f] = append(holders[f], c)
		}
	}
	var fields []Field
	for f := range holders {
		fields = append(fields, f)
	}
	slices.SortFunc(fields, func(a, b Field) int {
		return cmp.Or(len(holders[a])-len(holders[b]), strings.Compare(a.place().cell(), b.place().cell()))
	})

	out := Bare{Fields: len(fields), asked: map[string]bool{}}
	planned, told := map[Field][]string{}, map[Field]bool{}
	for n := 1; ; n++ {
		plan := planOf(fields, holders, planned)
		if len(plan) == 0 {
			break
		}
		if out.Took = r.Took; time.Since(began)+r.Took >= most {
			break
		}
		for id, f := range plan {
			planned[f] = append(planned[f], id)
		}
		_, cases, err := s.answered(ctx, filepath.Join(dir, fmt.Sprint(n)), plan)
		if err != nil {
			return out, err
		}
		for _, c := range cases {
			f := plan[c.Case]
			told[f] = told[f] || c.Tried
			for _, broke := range c.Broke {
				if place := f.place(); c.Tried && !usual[broke] && !slices.ContainsFunc(out.Broke, func(p Place) bool { return p.cell() == place.cell() }) {
					place.Why = broke + " in " + c.Title
					out.Broke = append(out.Broke, place)
				}
			}
		}
	}
	for _, f := range fields {
		switch {
		case told[f]:
			continue
		case len(planned[f]) == 0:
			out.Left++
		default:
			out.Untried = append(out.Untried, f)
		}
		out.asked[f.place().cell()] = true
	}
	slices.SortFunc(out.Broke, func(a, b Place) int { return strings.Compare(a.cell(), b.cell()) })
	return out, nil
}

// planOf is the field each case is to go without next, while there is one no case went
// without: the cases left over try the others again, those of another feature first.
func planOf(fields []Field, holders map[Field][]answered, planned map[Field][]string) map[string]Field {
	plan := map[string]Field{}
	load := func(c answered) int {
		n := 0
		for _, f := range c.Fields {
			if len(planned[f]) == 0 {
				n++
			}
		}
		return n
	}
	for _, f := range fields {
		if len(planned[f]) > 0 {
			continue
		}
		var free []answered
		for _, c := range holders[f] {
			if _, taken := plan[c.Case]; !taken {
				free = append(free, c)
			}
		}
		if len(free) > 0 {
			plan[slices.MinFunc(free, func(a, b answered) int { return load(a) - load(b) }).Case] = f
		}
	}
	if len(plan) == 0 {
		return nil
	}
	for _, sameFeature := range []bool{false, true} {
		for _, f := range fields {
			cases, features := 0, map[string]bool{}
			for _, c := range holders[f] {
				if slices.Contains(planned[f], c.Case) || plan[c.Case] == f {
					cases++
					features[c.feature()] = true
				}
			}
			for _, c := range holders[f] {
				_, taken := plan[c.Case]
				if taken || cases == casesOfAField || slices.Contains(planned[f], c.Case) || features[c.feature()] && !sameFeature {
					continue
				}
				plan[c.Case] = f
				cases++
				features[c.feature()] = true
			}
		}
	}
	return plan
}

func (s Suite) answered(ctx context.Context, dir string, plan map[string]Field) (Ran, []answered, error) {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return Ran{}, nil, err
	}
	if plan != nil {
		body, err := json.Marshal(plan)
		if err != nil {
			return Ran{}, nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "plan.json"), body, 0o644); err != nil {
			return Ran{}, nil, err
		}
	}
	r, err := s.exec(ctx, []string{"SPECRIG_BARE=" + dir}, 0, io.Discard)
	if err != nil {
		return r, nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	var out []answered
	for _, file := range files {
		if filepath.Base(file) == "plan.json" {
			continue
		}
		body, unread := os.ReadFile(file)
		var c answered
		if err = errors.Join(err, unread, json.Unmarshal(body, &c)); err != nil {
			return r, nil, err
		}
		out = append(out, c)
	}
	return r, out, err
}

// Found is what the models are to ask about the fields.
func (b Bare) Found() Found {
	return Found{kind: bareCell, Places: b.Broke, asks: func(cell string) bool {
		return b.asked[cell] || slices.ContainsFunc(b.Broke, func(p Place) bool { return p.cell() == cell })
	}}
}
