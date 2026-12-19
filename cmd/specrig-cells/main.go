// Command specrig-cells fills the model of a feature with the cells of what it
// touches and checks that every cell has an answer, whatever stack the service is on.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/specrig/specrig-go/cells"
)

const usage = `usage: specrig-cells <service> <cells.yaml>

cells.yaml is the model of one feature, specrig: cells/1:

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

Every cell of an operation or event under touches the file lacks is added to it,
with no answer, from service/tests/surface.yaml. An entry the surface does not have
is named as new. It fails on a cell with no answer, a "says" that is empty and a
case — "<file>: <title>" — that no .feature below service/tests holds; otherwise it
lists the questions for the owner.`

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return
	}
	if len(args) != 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	r, err := cells.Check(args[0], args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	os.Exit(report(r, args[1]))
}

func report(r cells.Result, path string) int {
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
		return 1
	}
	var counts []string
	total := 0
	for _, a := range cells.Answers {
		total += r.Counts[a]
		counts = append(counts, fmt.Sprintf("%s %d", a, r.Counts[a]))
	}
	fmt.Printf("cells: %d — %s\n", total, strings.Join(counts, ", "))
	if len(r.Questions) > 0 {
		fmt.Println("questions for the owner:")
		for _, n := range r.Questions {
			fmt.Printf("  %s: %s\n", n.Cell, n.Text)
		}
	}
	return 0
}
