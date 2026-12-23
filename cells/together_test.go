//go:build !windows

package cells

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestASuiteThatIsLateStopsTheServersItStarted(t *testing.T) {
	dir := t.TempDir()
	s := Suite{Dir: dir, Command: []string{"/bin/sh", "-c", `set -m; sleep 60 & echo $! >server; trap 'kill $!; exit 130' INT; wait`}}

	r, err := s.Run(context.Background(), "", "", nil, time.Second, io.Discard)

	if err != nil || !r.Late || r.Took > 5*time.Second {
		t.Fatalf("%+v, %v", r, err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "server"))
	pid, err := strconv.Atoi(strings.TrimSpace(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	if syscall.Kill(pid, 0) == nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Error("the server is still there")
	}
}
