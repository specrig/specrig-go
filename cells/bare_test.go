package cells

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type appCase struct {
	Title  string
	Fields []Field
	Usual  []string          // what it breaks on with nothing gone
	Broke  map[string]string // by the field gone
	Never  bool              // its answers go without none
}

// appSuite plays the suite of an app: each case tells what a harness would.
func appSuite(app string) int {
	var of struct {
		Red, Deaf bool
		Cases     []appCase
	}
	if json.Unmarshal([]byte(app), &of) != nil {
		return 3
	}
	dir := os.Getenv("SPECRIG_BARE")
	log, _ := os.OpenFile(os.Getenv("SPECRIG_CELLS_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	defer func() { _ = log.Close() }()
	var plan map[string]Field
	if body, err := os.ReadFile(filepath.Join(dir, "plan.json")); err == nil && json.Unmarshal(body, &plan) != nil {
		return 3
	}
	var ran []string
	for i, c := range of.Cases {
		id := fmt.Sprint(i)
		gone, planned := plan[id]
		if plan != nil && !planned || of.Deaf {
			continue
		}
		ran = append(ran, id)
		told := answered{Case: id, Title: c.Title, Broke: slices.Clone(c.Usual)}
		if planned {
			told.Tried = !c.Never
			if broke := c.Broke[gone.Request+" "+gone.Field]; broke != "" {
				told.Broke = append(told.Broke, broke)
			}
		} else {
			told.Fields = c.Fields
		}
		body, _ := json.Marshal(told)
		_ = os.WriteFile(filepath.Join(dir, id+".json"), body, 0o644)
	}
	_, _ = fmt.Fprintln(log, strings.Join(ran, ","))
	if of.Red || plan != nil {
		fmt.Println("1 failed")
		return 1
	}
	return 0
}

func app(t *testing.T, suite string, cells string) (dir, model string, s Suite, runs func() []string) {
	t.Helper()
	dir = lay(t, map[string]string{
		"tests/surface.yaml":           "specrig: surface/1\nservice: shop\nclients:\n  HttpClient:\n    - GET /orders\n    - GET /orders/{id}\n",
		"tests/feature/orders.feature": "Feature: Orders\n\n  Rule: Orders are listed\n\n    Scenario: Listed\n      When a\n\n    Scenario: Shown\n      When b\n",
		"tests/cells/orders.yaml":      ordersModel + cells,
	})
	log := filepath.Join(t.TempDir(), "runs")
	t.Setenv("SPECRIG_CELLS_APP", suite)
	t.Setenv("SPECRIG_CELLS_LOG", log)
	return dir, filepath.Join(dir, "tests", "cells", "orders.yaml"), Suite{Dir: dir, Command: []string{os.Args[0]}}, func() []string {
		body, _ := os.ReadFile(log)
		lines := strings.Split(string(body), "\n")
		return lines[:len(lines)-1]
	}
}

const ordersModel = "specrig: cells/1\nservice: shop\nmodel:\n  rules: [An order is shown]\ntouches:\n  pages: [/orders]\n  calls: [\"GET /orders\"]\n"

const (
	courier  = `{"Request": "GET /orders", "Field": "orders[].courier null"}`
	note     = `{"Request": "GET /orders", "Field": "orders[].note absent"}`
	phone    = `{"Request": "GET /orders/{orderId}", "Field": "courier.phone absent"}`
	aList    = `{"Title": "orders.feature: Listed", "Fields": [` + courier + `, ` + note + `], "Usual": ["logs TypeError: as ever"], "Broke": {"GET /orders orders[].courier null": "throws no name"}}`
	oneShown = `{"Title": "orders.feature: Shown", "Fields": [` + note + `, ` + phone + `], "Broke": {"GET /orders/{orderId} courier.phone absent": "shows undefined", "GET /orders orders[].note absent": "logs TypeError: as ever"}}`
	theApp   = `{"Cases": [` + aList + `, ` + oneShown + `]}`
)

func TestAFieldTheAppBreaksWithoutIsACellUntilItDoesNot(t *testing.T) {
	const cell = "bare GET /orders × orders[].courier null"
	dir, model, s, runs := app(t, theApp, "cells: []\n")
	try := func() (Bare, Result) {
		t.Helper()
		b, err := s.Bare(context.Background(), time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Check(dir, model, "", b.Found())
		if err != nil {
			t.Fatal(err)
		}
		return b, r
	}

	b, r := try()

	if b.Fields != 3 || len(b.Untried) != 0 || b.Left != 0 {
		t.Errorf("fields %d, not tried %q, left %d, want all 3 tried", b.Fields, b.Untried, b.Left)
	}
	if got := runs(); !slices.Equal(got, []string{"0,1", "0,1", "0,1"}) {
		t.Errorf("cases by run: %q, want both as they are, then a field each, then the field left and one again", got)
	}
	if !slices.Contains(r.Added, cell) || !slices.ContainsFunc(r.Open, func(n Note) bool {
		return n.Cell == cell && n.Text == "no answer, throws no name in orders.feature: Listed"
	}) {
		t.Errorf("added %q, open %q", r.Added, r.Open)
	}
	if bare := slices.DeleteFunc(slices.Clone(r.Added), func(c string) bool { return !strings.HasPrefix(c, "bare ") }); len(bare) != 1 {
		t.Errorf("added %q: want nothing the app did as ever and nothing of a request the model does not touch", bare)
	}
	if left := Unmodelled(dir, b.Broke); len(left) != 1 || left[0].File != "GET /orders/{orderId}" || left[0].Why != "shows undefined in orders.feature: Shown" {
		t.Errorf("of no model: %+v", left)
	}

	answer := func(says string) {
		write(t, dir, "tests/cells/orders.yaml", ordersModel+"cells:\n  - cell: "+cell+"\n"+says)
	}
	answer("    answer: case\n    says: \"orders.feature: Listed\"\n")
	if _, r = try(); !slices.ContainsFunc(r.Open, func(n Note) bool {
		return n.Cell == cell && strings.HasPrefix(n.Text, "the app still breaks without it")
	}) {
		t.Errorf("open %q, want the case that did not mend it", r.Open)
	}

	t.Setenv("SPECRIG_CELLS_APP", strings.ReplaceAll(theApp, "throws no name", ""))
	if _, r = try(); len(r.Dropped) != 1 || r.Dropped[0].Cell != cell {
		t.Errorf("dropped %q once the app does without the field", r.Dropped)
	}
	answer("    answer: out\n    says: Every order has a courier.\n    whose: the owner\n")
	if _, r = try(); len(r.Dropped) != 0 || !slices.ContainsFunc(r.Open, func(n Note) bool { return n.Cell == cell && strings.Contains(n.Text, "does the answer still hold?") }) {
		t.Errorf("dropped %q, open %q: want the owner's word asked about", r.Dropped, r.Open)
	}
}

func TestAFieldNoAnswerWentWithoutIsNamedAndItsCellStays(t *testing.T) {
	const cell = "bare GET /orders × orders[].courier null"
	dir, model, s, _ := app(t, `{"Cases": [{"Title": "orders.feature: Listed", "Fields": [`+courier+`], "Never": true, "Broke": {"GET /orders orders[].courier null": "throws no name"}}]}`,
		"cells:\n  - cell: \""+cell+"\"\n    answer: fact\n    says: Never so.\n")

	b, err := s.Bare(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Check(dir, model, "", b.Found())
	if err != nil {
		t.Fatal(err)
	}

	if len(b.Untried) != 1 || len(b.Broke) != 0 || len(r.Dropped) != 0 {
		t.Errorf("not tried %q, broke %+v, dropped %q: want the field named, nothing laid to it and its cell kept", b.Untried, b.Broke, r.Dropped)
	}
}

func TestNoRunIsMadeOnceEachFieldHasBeenTried(t *testing.T) {
	both := `{"Title": "orders.feature: Listed", "Fields": [` + courier + `, ` + note + `]}`
	_, _, s, runs := app(t, `{"Cases": [`+both+`, `+both+`]}`, "cells: []\n")

	if _, err := s.Bare(context.Background(), time.Hour); err != nil || len(runs()) != 2 {
		t.Errorf("%v, cases by run %q: want one run for a field each", err, runs())
	}
}

func TestFieldsThereIsNoTimeForAreNamed(t *testing.T) {
	_, _, s, runs := app(t, theApp, "cells: []\n")

	b, err := s.Bare(context.Background(), time.Nanosecond)

	if err != nil || b.Left != 3 || len(runs()) != 1 {
		t.Errorf("%v, left %d after %d runs, want all 3 after the first", err, b.Left, len(runs()))
	}
}

func TestEachFieldIsTriedInAFewCasesOfDifferentFeaturesFirst(t *testing.T) {
	for features, want := range map[string]string{
		"aaabbbccc": "0,3,6",
		"aaaab":     "0,1,4",
		"aa":        "0,1",
	} {
		var cases []string
		for i, feature := range features {
			cases = append(cases, fmt.Sprintf(`{"Title": "%c.feature: %d", "Fields": [%s]}`, feature, i, note))
		}
		_, _, s, runs := app(t, `{"Cases": [`+strings.Join(cases, ",")+`]}`, "cells: []\n")
		if _, err := s.Bare(context.Background(), time.Hour); err != nil {
			t.Fatal(err)
		}
		if got := runs(); len(got) != 2 || got[1] != want {
			t.Errorf("%s: cases by run: %q, want %s on the second", features, got, want)
		}
	}
}

func TestBareAnswersAreNotTriedOnASuiteThatCannotSay(t *testing.T) {
	for suite, want := range map[string]string{
		`{"Red": true, "Cases": [` + aList + `]}`:  "red on the answers its steps give",
		`{"Deaf": true, "Cases": [` + aList + `]}`: "tells nothing of its answers",
	} {
		_, _, s, runs := app(t, suite, "cells: []\n")
		if _, err := s.Bare(context.Background(), time.Hour); err == nil || !strings.Contains(err.Error(), want) || len(runs()) != 1 {
			t.Errorf("%v after %d runs, want %q after one", err, len(runs()), want)
		}
	}
}
