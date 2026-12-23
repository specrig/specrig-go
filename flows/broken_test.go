package flows

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/specrig/specrig-go/trace"
)

func TestWhatABrokenServiceSendsIsWrittenBesideTheBreak(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "flows.yaml")
	if err := os.WriteFile(path, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPECRIG_BREAK", dir)

	for _, c := range []struct {
		flags string
		taken bool
	}{{"-mod=mod", false}, {"-mod=mod -overlay=" + filepath.Join(dir, "overlay.json"), true}} {
		t.Setenv("GOFLAGS", c.flags)
		trace.Enable("shop")
		if _, err := os.Stat(filepath.Join(dir, "taken")); (err == nil) != c.taken {
			t.Errorf("GOFLAGS=%s: %v, want taken %v", c.flags, err, c.taken)
		}
	}
	if err := Write("flows.yaml", "shop", nil); err != nil {
		t.Fatal(err)
	}

	if body, _ := os.ReadFile(path); string(body) == "old\n" {
		t.Error("nothing is written beside the break")
	}
	if _, err := os.Stat("flows.yaml"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the service's own record: %v", err)
	}
}
