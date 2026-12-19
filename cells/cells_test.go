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
		if !e.IsDir() || e.Name() == "service" {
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
				New       []string `yaml:"new"`
				Open      []string `yaml:"open"`
				Questions []string `yaml:"questions"`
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

			r, err := Check(filepath.Join(fixtures, "service"), path)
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
			for _, c := range []struct {
				what      string
				got, want []string
			}{{"new", r.New, want.New}, {"open", cells(r.Open), want.Open}, {"questions", cells(r.Questions), want.Questions}} {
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

func TestANewerVersionIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cells.yaml")
	if err := os.WriteFile(path, []byte("specrig: cells/2\ncells: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Check(filepath.Join(fixtures, "service"), path)

	if err == nil || !strings.Contains(err.Error(), "cells/2") {
		t.Fatalf("got %v, want a refusal naming cells/2", err)
	}
}
