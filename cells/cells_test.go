package cells

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var fixtures = filepath.Join("..", "internal", "protocol", "fixtures", "cells")

func TestFixtures(t *testing.T) {
	entries, err := os.ReadDir(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "service" || e.Name() == "app" || e.Name() == "set" || e.Name() == "page" {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			dir := filepath.Join(fixtures, e.Name())
			read := func(name string) []byte {
				body, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return body
			}
			var want struct {
				Specrig   string   `yaml:"specrig"`
				Of        string   `yaml:"of"`
				System    bool     `yaml:"system"`
				Coverage  string   `yaml:"coverage"`
				New       []string `yaml:"new"`
				Dropped   []string `yaml:"dropped"`
				Open      []string `yaml:"open"`
				Questions []string `yaml:"questions"`
				Unagreed  []string `yaml:"unagreed"`
				Awaited   []string `yaml:"awaited"`
				Fails     bool     `yaml:"fails"`
			}
			if err := yaml.Unmarshal(read("expect.yaml"), &want); err != nil {
				t.Fatal(err)
			}
			if want.Specrig != "cells-fixtures/1" {
				t.Fatalf("expect.yaml is %q", want.Specrig)
			}
			path := filepath.Join(t.TempDir(), "cells.yaml")
			if err := os.WriteFile(path, read("before.yaml"), 0o644); err != nil {
				t.Fatal(err)
			}

			service := filepath.Join(fixtures, "service")
			if want.Of != "" {
				service = filepath.Join(fixtures, want.Of)
			}
			system := ""
			if want.System {
				system = filepath.Join(fixtures, "set")
			}
			var found []Found
			if want.Coverage != "" {
				report := filepath.Join(t.TempDir(), want.Coverage)
				if err := os.WriteFile(report, read(want.Coverage), 0o644); err != nil {
					t.Fatal(err)
				}
				unrun, err := ReadCoverage(report, service)
				if err != nil {
					t.Fatal(err)
				}
				found = append(found, Unrun(unrun))
			}
			r, err := Check(service, path, system, found...)
			if err != nil {
				t.Fatal(err)
			}

			cells := func(notes []Note) []string {
				out := []string{}
				for _, n := range notes {
					out = append(out, n.Cell)
				}
				return out
			}
			var awaited []string
			for _, n := range r.Awaited {
				awaited = append(awaited, n.Cell+": "+n.Text)
			}
			for _, c := range []struct {
				what      string
				got, want []string
			}{{"new", r.New, want.New}, {"dropped", cells(r.Dropped), want.Dropped}, {"open", cells(r.Open), want.Open}, {"questions", cells(r.Questions), want.Questions}, {"unagreed", r.Unagreed, want.Unagreed}, {"awaited", awaited, want.Awaited}} {
				if !slices.Equal(c.got, c.want) && len(c.got)+len(c.want) > 0 {
					t.Errorf("%s:\n got %q\nwant %q", c.what, c.got, c.want)
				}
			}
			if r.Fails() != want.Fails {
				t.Errorf("fails: got %v, want %v", r.Fails(), want.Fails)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(read("after.yaml")) {
				t.Errorf("the file as written:\n%s", got)
			}
		})
	}
}

func TestARuleAgreedToInAnotherModelOfTheServiceIsAgreedTo(t *testing.T) {
	service := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(service, "tests", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("feature/refunds.feature", "Feature: Refunds\n\n  Rule: A refund is final\n\n    Scenario: Undone\n      When it is undone\n")
	write("cells/refunds.yaml", "specrig: cells/1\nservice: shop\nmodel:\n  rules:\n    - rule: \"refunds.feature: A refund is final\"\n      whose: the owner\n")
	path := write("cells/orders.yaml", "specrig: cells/1\nservice: shop\ncells:\n  - cell: an order refunded × undone\n    answer: case\n    says: \"refunds.feature: Undone\"\n")

	r, err := Check(service, path, "")

	if err != nil || r.Fails() || len(r.Unagreed) > 0 {
		t.Fatalf("got %+v, %v; want nothing left to agree to", r, err)
	}
}

func TestTheSummaryCountsWhatFailsNothingToo(t *testing.T) {
	agreed := Result{Counts: map[string]int{"case": 2, "fact": 1}}
	named := Result{Unagreed: []string{"b"}}
	left := Result{Counts: map[string]int{"case": 1, "question": 1}, Unagreed: []string{"a", "b"}, Awaited: []Note{{"stock", "void it"}}, Open: []Note{{"a cell", "no answer"}}}

	for want, got := range map[string]string{
		"cells: 3 — case 2, as 0, fact 1, out 0, question 0; rules nobody has agreed to: 0":                                    Summary(agreed),
		"cells: 5 — case 3, as 0, fact 1, out 0, question 1; rules nobody has agreed to: 2; awaited of neighbours: 1; open: 1": Summary(agreed, left, named),
	} {
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

func TestThePageOfRules(t *testing.T) {
	want, err := os.ReadFile(filepath.Join(fixtures, "page", "rules.md"))
	if err != nil {
		t.Fatal(err)
	}

	got, totals, err := Rules(filepath.Join(fixtures, "page", "set"))

	if err != nil || string(got) != string(want) {
		t.Fatalf("%v, the page as written:\n%s", err, got)
	}
	if want := (Totals{Services: 3, Rules: 8, Agreed: 4, Decided: 7, Open: 1, Awaited: 1}); totals != want {
		t.Fatalf("got %+v, want %+v", totals, want)
	}
}

func TestThePageIsWrittenOnlyWhenItChangesAndNeverOverAnothersFile(t *testing.T) {
	set := filepath.Join(fixtures, "page", "set")
	page := filepath.Join(t.TempDir(), "docs", "rules.md")
	for _, want := range []bool{true, false} {
		if _, changed, err := WriteRules(page, set); err != nil || changed != want {
			t.Fatalf("got %v, %v; want %v", changed, err, want)
		}
	}
	if err := os.WriteFile(page, []byte("# House rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := WriteRules(page, set)

	if err == nil || !strings.Contains(err.Error(), "not a page specrig-cells wrote") {
		t.Fatalf("got %v, want a refusal to write over it", err)
	}
}

func TestAPageOfNoServiceIsRefused(t *testing.T) {
	_, _, err := Rules(t.TempDir())

	if err == nil || !strings.Contains(err.Error(), "no service below") {
		t.Fatalf("got %v, want a refusal saying there is no service", err)
	}
}

func TestModelsAreTheYamlFilesOfTestsCells(t *testing.T) {
	service := t.TempDir()
	dir := filepath.Join(service, "tests", "cells")
	for _, name := range []string{"payments.yaml", "orders.yaml", "notes.md", filepath.Join("old", "refunds.yaml")} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := Models(service)

	want := []string{filepath.Join(dir, "orders.yaml"), filepath.Join(dir, "payments.yaml")}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestAServiceWithNoModelsHasNone(t *testing.T) {
	got, err := Models(t.TempDir())

	if err != nil || got != nil {
		t.Fatalf("got %q, %v; want none", got, err)
	}
}

func TestASystemWithNoOtherServiceIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cells.yaml")
	if err := os.WriteFile(path, []byte("specrig: cells/1\nservice: shop\ncells: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Check(filepath.Join(fixtures, "service"), path, filepath.Join(fixtures, "service"))

	if err == nil || !strings.Contains(err.Error(), "no service but shop") {
		t.Fatalf("got %v, want a refusal saying there is no other service", err)
	}
}

func TestANewerVersionIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cells.yaml")
	if err := os.WriteFile(path, []byte("specrig: cells/2\ncells: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Check(filepath.Join(fixtures, "service"), path, "")

	if err == nil || !strings.Contains(err.Error(), "cells/2") {
		t.Fatalf("got %v, want a refusal naming cells/2", err)
	}
}
