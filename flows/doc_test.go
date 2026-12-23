package flows

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	shop  = "specrig: flows/1\nservice: shop\ninputs:\n  - message: http POST /orders\n    branches:\n      - sends: [grpc /stock.S/Reserve]\n        cases: [a]\n"
	stock = "specrig: flows/1\nservice: stock\ninputs:\n  - message: grpc /stock.S/Reserve\n    branches:\n      - cases: [b]\n"
)

func TestAServiceIsFoundByItsRecordAndAFileOnlyAtItsPathIsNamed(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "shop", "tests", "flows.yaml"), shop)
	writeFile(t, filepath.Join(root, "stock", "tests", "flows.yaml"), stock)
	writeFile(t, filepath.Join(root, "testdata", "ghost", "tests", "flows.yaml"),
		"specrig: flows/1\nservice: ghost\ninputs:\n  - message: http GET /ghost\n    branches:\n      - sends: [grpc /stock.S/Reserve]\n        cases: [g]\n")
	foreign := filepath.Join(root, "editor", "tests", "flows.yaml")
	writeFile(t, foreign, "nodes: []\n")

	files, skipped, err := Assemble(root, filepath.Join(root, "docs", "flows.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pages := slices.Sorted(maps.Keys(files))
	if !slices.Contains(pages, filepath.Join(root, "docs", "shop-http-post-orders.md")) || slices.Contains(pages, filepath.Join(root, "docs", "ghost-http-get-ghost.md")) {
		t.Errorf("want shop's flow and not testdata's: %v", pages)
	}
	if want := []string{foreign}; !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped %v, want %v", skipped, want)
	}
}

func TestACaseShowsItsCommentWhereverItsStackKeepsTheFeatures(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "stock", "tests", "flows.yaml"), stock)
	writeFile(t, filepath.Join(root, "shop", "tests", "features", "a.feature"),
		"Feature: Orders\n\n  # The stock is held before the order is taken.\n  Scenario: Placing\n    When it is sent\n")
	writeFile(t, filepath.Join(root, "shop", "tests", "flows.yaml"), strings.Replace(shop, "cases: [a]", `cases: ["a.feature: Placing"]`, 1))
	index := filepath.Join(root, "docs", "flows.yaml")

	files, _, err := Assemble(root, index)
	if err != nil {
		t.Fatal(err)
	}
	if page := string(files[filepath.Join(root, "docs", "shop-http-post-orders.md")]); !strings.Contains(page, "The stock is held before the order is taken.") {
		t.Errorf("the case's comment is not on its page:\n%s", page)
	}
}

func TestAnOutlineRowShowsTheOutlinesComment(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "stock", "tests", "flows.yaml"), stock)
	writeFile(t, filepath.Join(root, "shop", "tests", "features", "a.feature"), "Feature: Orders\n\n"+
		"  # The stock is held before the order is taken.\n  Scenario Outline: Placing <what>\n    When <what> is sent\n\n"+
		"    Examples:\n      | what   |\n      | a book |\n")
	writeFile(t, filepath.Join(root, "shop", "tests", "flows.yaml"), strings.Replace(shop, "cases: [a]", `cases: ["a.feature: Placing a book"]`, 1))

	files, _, err := Assemble(root, filepath.Join(root, "docs", "flows.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if page := string(files[filepath.Join(root, "docs", "shop-http-post-orders.md")]); !strings.Contains(page, "The stock is held before the order is taken.") {
		t.Errorf("the row's comment is not on its page:\n%s", page)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
