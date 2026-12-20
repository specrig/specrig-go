// Command specrig-cells fills the models of a service's features with the cells of
// what they touch and checks that every cell has an answer, whatever stack the
// service is on.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/specrig/specrig-go/cells"
)

const usage = `usage: specrig-cells <service> [<cells.yaml>]

With no file, every .yaml in service/tests/cells/ is checked: the model of one
feature each, committed with the cases, specrig: cells/1:

  specrig: cells/1
  service: shop
  feature: A customer pays for an order
  touches:            # the operations and events of the feature, as in surface/1
    serves: [POST /orders/{id}/payments]
    calls: [POST /payments]
    consumes: []
    publishes: []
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

Every cell of an operation or event under touches the file lacks is added to it,
with no answer, from service/tests/surface.yaml. An entry the surface does not have
is named as new. Named as open: a cell with no answer, a "says" that is empty, a
case — "<file>: <title>", nothing after the title — that no .feature below
service/tests holds, an as naming neither another cell of the file nor such a case,
and an out with no whose. The questions for the owner are listed. It fails while a
cell is open or a question is.`

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return
	}
	if len(args) < 1 || len(args) > 2 || strings.HasPrefix(args[0], "-") || (len(args) == 2 && strings.HasPrefix(args[1], "-")) {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	files := args[1:]
	if len(files) == 0 {
		found, err := cells.Models(args[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if len(found) == 0 {
			fmt.Printf("no models in %s\n", cells.Dir)
			return
		}
		files = found
	}
	code := 0
	for _, path := range files {
		r, err := cells.Check(args[0], path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if report(r, path, len(files) > 1) {
			code = 1
		}
	}
	os.Exit(code)
}

func report(r cells.Result, path string, named bool) (fails bool) {
	if named {
		fmt.Println(path)
	}
	if len(r.Added) > 0 {
		fmt.Printf("+ %d cells of what the feature touches, with no answer yet, in %s\n", len(r.Added), path)
	}
	for _, entry := range r.New {
		fmt.Printf("new: %s — the surface does not have it yet\n", entry)
	}
	if len(r.Open) > 0 {
		fmt.Printf("open: %d\n", len(r.Open))
		for _, n := range r.Open {
			fmt.Printf("  %s: %s\n", n.Cell, n.Text)
		}
	} else {
		var counts []string
		total := 0
		for _, a := range cells.Answers {
			total += r.Counts[a]
			counts = append(counts, fmt.Sprintf("%s %d", a, r.Counts[a]))
		}
		fmt.Printf("cells: %d — %s\n", total, strings.Join(counts, ", "))
	}
	if len(r.Questions) > 0 {
		fmt.Println("questions for the owner:")
		for _, n := range r.Questions {
			fmt.Printf("  %s: %s\n", n.Cell, n.Text)
		}
	}
	return r.Fails()
}
