// Command specrig-cells fills the models of a service's features with the cells of
// what they touch, checks that every cell has an answer and writes the page of
// rules, whatever stack the service is on.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/specrig/specrig-go/cells"
)

const usage = `usage: specrig-cells [--system <root>] [--coverage <file>] <service> [<cells.yaml>]
       specrig-cells --breaks [--since <revision>] [--first <command>] [--within <time>] [--again] [--coverage <file>] <service> [<cells.yaml>] -- <command>
       specrig-cells --swap <file>=<other> <service> -- <command>
       specrig-cells --bare [--within <time>] <service> [<cells.yaml>] -- <command>
       specrig-cells --rules <page.md> <root>

With no file, every .yaml in service/tests/cells/ is checked: the model of one
feature each, committed with the cases, specrig: cells/1:

  specrig: cells/1
  service: shop
  feature: A customer pays for an order
  model:              # actors, states, rules, inputs and neighbours, a list each
    states:
      - "an order: awaiting payment, paid, cancelled"
    rules:            # may be left out where the cases stand under Rules
      - rule: "payments.feature: Only an order awaiting payment can be paid"   # a Rule of the cases
        whose: the owner, 2026-12-20
      - A payment takes any card the provider does.   # nobody has agreed to it yet
  touches:            # the operations and events of the feature, as in surface/1
    pages: []         # an app's pages the feature is on, by their addresses: /orders/{id}
    serves: [POST /orders/{id}/payments]
    calls: [POST /payments]
    consumes: []
    publishes: []
    code:             # for --coverage and --breaks: files, directories, or the code under a line of a file
      - src/payments
      - "src/api.js × function refund("
  cells:
    - cell: calls POST /payments × the work done and the answer lost
      answer: question   # case, as, fact, out or question
      says: Retry, or show the order as unpaid?
    - cell: calls POST /payments × a refusal
      answer: case
      says:              # a case or as held by several lists them
        - "payments.feature: A refused card leaves the order awaiting payment"
        - "payments.feature: A refusal is shown to the customer"
      whose: the owner, 2026-12-20   # who answered and when; an out has one
    - cell: an order cancelled × its payment
      answer: fact
      says: The provider refunds the payment of an order it is told is cancelled.
      awaits: "billing: tell the provider that an order is cancelled"   # holds once a neighbour does so
      whose: the owner, 2026-12-20   # and so has this

Every cell of a page, operation or event under touches the file lacks is added to it,
with no answer, from service/tests/surface.yaml. What an app calls, its surface having
clients alone, is asked about as its user meets it: still on its way, pressed again
before the answer. An entry the surface does not have is named as new. Named as open:
a cell with no answer, a "says" that is empty, a case — "<file>: <title>", nothing
after the title — that no .feature below service/tests holds, an as naming neither
another cell of the file nor such a case or leading back to itself, an out or an awaits
with no whose, a model with no rule, an app's with no page, a rule naming no Rule of the
cases or repeating one word for word, a service that is not the surface's, and a key the
format does not have. The questions for the owner are
listed, the rules nobody has agreed to and what is awaited of neighbours. It fails
while a cell is open or a question is.

With --system, the records of every service below root add a cell for each refusal
this service's cases and another's disagree on: "calls ... × a refusal: NotFound
sku_not_found", which a neighbour's cases give and no case here got, a call not made
yet included, and "serves ... × portal expects NotFound order_not_found", which a
caller's cases got and no case here gives.

With --coverage, a run of the whole suite recorded as a Go cover profile or as
Cobertura, the code under touches adds a cell for each place no case ran, by the line
that leads there and its own first: "code src/payments/refund.js × if (order.late) { →
throw new TooLate()". A place a case runs since, or one no longer there, takes its cell
with it, unless the answer is someone's word: that is named as open, and so is a cell
answered by a case that does not run it. What no case ran in the code of no model is
listed after the models by file and line, and fails nothing. Code below tests/ and
generated code are left out, and in Go a line that only returns the error it got.

--breaks makes each condition of the code under touches always true and always false, one
at a time, and runs <command>, which runs the whole suite, in the service's directory: a
break the suite stays green on is a cell its model lacks, "break src/refunds.js × function
refund(order) { → order.late × always false", which lives as a cell of --coverage does. No
file of the service is changed, the models included: the suite is given the broken text in
place of the file, and the cells are printed for whoever may edit the model to add. With
--since, the conditions changed since the branch left the revision are broken, whatever
model they are in; with --coverage, no condition that no case reached. The suite has to be green first,
and is stopped on a break after three times what it took then and half a minute.
With --first, a command that runs the cases of the feature alone, only a break those stay
green on is run on the whole suite; a command that stops at its first failure is quicker.
The breaks take --within at most, 10m unless given: the tool says how many are left and
fails where any is, and the same command goes on from there. A break once noticed is not
run again while the function around it and the lines of the tests stand, unless with
--again.

--swap runs the suite once with <other> in place of <file> of the service and fails where
it stays green.

--bare asks what an app does without what a backend need not send. It runs <command>, the
whole suite, as it is, and then again with one field gone from the answers of each case: one
the backend's contract calls optional left out, one it lets be null made so. A field the app
breaks without, an exception, "undefined" or "NaN" on the screen or in a request, is a cell
the model whose calls have the request lacks: "bare GET /orders × items[].courier null". It is
printed, as of a break, and no model is written. A case that only misses the value it asserts
is no find. The suite has to be green first and must not stop at its first failure, and the
runs take --within at most, as the breaks do.

--rules writes one page for people from the models and the cases of every service below
root, or of the one root is: the rules, what the owner decided, the open questions, what
no model touches yet, what is awaited of each neighbour, and the answers to one kind of
cell side by side. tests/rules.md is the page of one service.`

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return
	}
	if len(args) == 3 && args[0] == "--rules" && !strings.HasPrefix(args[1], "-") && !strings.HasPrefix(args[2], "-") {
		rules(args[1], args[2])
		return
	}
	var command []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, command = args[:i], args[i+1:]
	}
	given := map[string]string{}
	alone := []string{"--breaks", "--again", "--bare"}
	for len(args) > 1 && slices.Contains([]string{"--system", "--coverage", "--since", "--within", "--swap", "--first"}, args[0]) || len(args) > 0 && (slices.Contains(alone, args[0])) {
		if slices.Contains(alone, args[0]) {
			given[args[0]], args = "yes", args[1:]
			continue
		}
		given[args[0]], args = args[1], args[2:]
	}
	system, coverage, breaks, swap, bare := given["--system"], given["--coverage"], given["--breaks"] != "", given["--swap"], given["--bare"] != ""
	runs := 0
	for _, asked := range []bool{breaks, swap != "", bare} {
		if asked {
			runs++
		}
	}
	most, err := 10*time.Minute, error(nil)
	if given["--within"] != "" {
		most, err = time.ParseDuration(given["--within"])
	}
	if len(args) < 1 || len(args) > 2 || strings.HasPrefix(args[0], "-") || (len(args) == 2 && strings.HasPrefix(args[1], "-")) ||
		err != nil || strings.HasPrefix(given["--since"], "-") || runs > 1 || (runs == 1) != (len(command) > 0) ||
		!breaks && given["--since"]+given["--first"]+given["--again"] != "" || !breaks && !bare && given["--within"] != "" || swap != "" && (len(args) > 1 || system+coverage != "") {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	suite := cells.Suite{Dir: args[0], Command: command, First: words(given["--first"]), Again: given["--again"] != ""}
	if swap != "" {
		os.Exit(swapped(ctx, suite, swap))
	}
	code := 0
	var unrun, unnoticed, broke []cells.Place
	var found []cells.Found
	if coverage != "" {
		if unrun, err = cells.ReadCoverage(coverage, args[0]); err != nil {
			fail(err)
		}
		found = append(found, cells.Unrun(unrun))
	}
	if breaks {
		of := args[1:]
		if len(of) == 0 && given["--since"] == "" {
			if of, err = cells.Models(args[0]); err != nil {
				fail(err)
			}
			if len(of) == 0 {
				fail(fmt.Errorf("no models in %s: --since <revision> breaks what changed", cells.Dir))
			}
		}
		chosen, err := cells.Choose(args[0], of, given["--since"], unrun)
		if err != nil {
			fail(err)
		}
		broken, err := suite.Try(ctx, chosen, most)
		if err != nil {
			fail(err)
		}
		fmt.Printf("breaks: %d — noticed %d, not noticed %d, not tried %d, left %d; %d known from an earlier run\n",
			len(chosen), broken.Noticed, len(broken.Unnoticed), len(broken.Untried), broken.Left, broken.Known)
		for _, n := range broken.Untried {
			fmt.Printf("  not tried: %s — %s\n", n.Cell, n.Text)
		}
		if broken.Left > 0 {
			code = 1
			each := ""
			if broken.Took > 0 {
				each = fmt.Sprintf(", at about %s each", broken.Took.Round(time.Second))
			}
			fmt.Printf("  left: %d%s, past --within %s: the same command goes on from there\n", broken.Left, each, most)
		}
		unnoticed = broken.Unnoticed
		found = append(found, broken.Found(args[0]))
	}
	if bare {
		short, err := suite.Bare(ctx, most)
		if err != nil {
			fail(err)
		}
		fmt.Printf("fields an answer may lack: %d — the app breaks without %d, not tried %d, left %d\n", short.Fields, len(short.Broke), len(short.Untried), short.Left)
		for _, f := range short.Untried {
			fmt.Printf("  not tried: %s %s — no case it was gone in came to an end\n", f.Request, f.Field)
		}
		if short.Left > 0 {
			code = 1
			fmt.Printf("  left: %d, past --within %s: a run takes about %s\n", short.Left, most, short.Took.Round(time.Second))
		}
		broke = short.Broke
		found = append(found, short.Found())
	}
	files := args[1:]
	if len(files) == 0 {
		found, err := cells.Models(args[0])
		if err != nil {
			fail(err)
		}
		if len(found) == 0 {
			fmt.Printf("no models in %s\n", cells.Dir)
		}
		files = found
	}
	var results []cells.Result
	for _, path := range files {
		r, err := cells.Check(args[0], path, system, found...)
		if err != nil {
			fail(err)
		}
		results = append(results, r)
		if report(r, path, len(files) > 1) {
			code = 1
		}
	}
	if places := cells.Unmodelled(args[0], unrun); len(places) > 0 {
		fmt.Printf("run by no case, in the code of no model: %d, by file and line\n", len(places))
		for len(places) > 0 {
			of := cells.Place{File: places[0].File}
			for len(places) > 0 && places[0].File == of.File {
				of.At, places = append(of.At, places[0].At...), places[1:]
			}
			slices.SortFunc(of.At, func(a, b cells.Span) int { return a.From - b.From })
			fmt.Printf("  %s: %s\n", of.File, of.Lines())
		}
	}
	if places := cells.Unmodelled(args[0], unnoticed); len(places) > 0 {
		fmt.Printf("noticed by no case, in the code of no model: %d\n", len(places))
		for _, p := range places {
			fmt.Printf("  %s:%s %s\n", p.File, p.Lines(), p.Text)
		}
	}
	if places := cells.Unmodelled(args[0], broke); len(places) > 0 {
		fmt.Printf("the app breaks without, in the requests of no model: %d\n", len(places))
		for _, p := range places {
			fmt.Printf("  %s %s: %s\n", p.File, p.Text, p.Why)
		}
	}
	if len(results) > 1 {
		fmt.Printf("all %d models: %s\n", len(results), cells.Summary(results...))
	}
	os.Exit(code)
}

func words(command string) []string {
	var out []string
	var word strings.Builder
	quote, open := rune(0), false
	for _, r := range command {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, open = r, true
		case quote == 0 && unicode.IsSpace(r):
			if open {
				out = append(out, word.String())
			}
			word.Reset()
			open = false
		default:
			word.WriteRune(r)
			open = true
		}
	}
	if open {
		out = append(out, word.String())
	}
	return out
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(1)
}

func swapped(ctx context.Context, suite cells.Suite, swap string) int {
	file, other, ok := strings.Cut(swap, "=")
	if filepath.IsAbs(file) {
		root, _ := filepath.Abs(suite.Dir)
		file, _ = filepath.Rel(root, file)
	}
	if _, err := os.Stat(filepath.Join(suite.Dir, file)); err != nil || !ok {
		fail(fmt.Errorf("--swap takes <file>=<other>, and %s has no %s", suite.Dir, file))
	}
	text, err := os.ReadFile(other)
	if err != nil {
		fail(err)
	}
	r, err := suite.Run(ctx, filepath.ToSlash(file), string(text), languages(file), 0, os.Stdout)
	if err != nil {
		fail(err)
	}
	if cells.Leaves(file) {
		fmt.Printf("What was built from %s in the service's directory stays broken until the next build.\n", file)
	}
	switch {
	case !r.Taken && r.Green:
		fmt.Printf("not tried: the suite does not load %s, or its harness knows no SPECRIG_BREAK\n", file)
	case !r.Taken:
		fmt.Printf("not tried: with %s the service does not build or start\n", other)
	case r.Green:
		fmt.Println("no case noticed")
	default:
		fmt.Println("a case noticed")
		return 0
	}
	return 1
}

// A file that is no code, a migration say, may be built into the service as well.
func languages(file string) []string {
	if of := cells.Language(file); of != "" {
		return []string{of}
	}
	return []string{"go", "cs"}
}

func rules(page, root string) {
	totals, changed, err := cells.WriteRules(page, root)
	if err != nil {
		fail(err)
	}
	mark := "="
	if changed {
		mark = "+"
	}
	fmt.Printf("%s %s: services %d, rules %d, agreed %d, decided %d, open %d\n", mark, page, totals.Services, totals.Rules, totals.Agreed, totals.Decided, totals.Open)
}

func report(r cells.Result, path string, named bool) (fails bool) {
	if named {
		fmt.Println(path)
	}
	switch {
	case r.Unwritten:
		fmt.Printf("not written to %s: %d cells to add, among the open below, and %d to take out, each after a -\n", path, len(r.Added), len(r.Dropped))
	case len(r.Added) > 0:
		fmt.Printf("+ %d cells of what the feature touches, with no answer yet, in %s\n", len(r.Added), path)
	}
	for _, n := range r.Dropped {
		fmt.Printf("- %s: %s\n", n.Cell, n.Text)
	}
	for _, entry := range r.New {
		fmt.Printf("new: %s — the service does not have it yet\n", entry)
	}
	if len(r.Open) > 0 {
		fmt.Printf("open: %d\n", len(r.Open))
		for _, n := range r.Open {
			fmt.Printf("  %s: %s\n", n.Cell, n.Text)
		}
	}
	if len(r.Questions) > 0 {
		fmt.Println("questions for the owner:")
		for _, n := range r.Questions {
			fmt.Printf("  %s: %s\n", n.Cell, n.Text)
		}
	}
	if len(r.Unagreed) > 0 {
		fmt.Println("rules nobody has agreed to:")
		for _, rule := range r.Unagreed {
			fmt.Printf("  %s\n", rule)
		}
	}
	if len(r.Awaited) > 0 {
		fmt.Println("awaited of neighbours:")
		for _, n := range r.Awaited {
			fmt.Printf("  %s: %s\n", n.Cell, n.Text)
		}
	}
	fmt.Println(cells.Summary(r))
	return r.Fails()
}
