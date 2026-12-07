package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/cloudapp3/vmbench/history"
)

func TestShareAndScoreSupportLastHistoryFlag(t *testing.T) {
	histDir := t.TempDir()
	t.Setenv("VMBENCH_HISTORY_DIR", histDir)

	// Empty history returns exit 1
	if code := run([]string{"share", "--last"}); code != 1 {
		t.Fatalf("share --last on empty history = %d, want 1", code)
	}
	if code := run([]string{"score", "--last"}); code != 1 {
		t.Fatalf("score --last on empty history = %d, want 1", code)
	}

	// --last combined with path returns exit 2
	if code := run([]string{"share", "--last", "foo.json"}); code != 2 {
		t.Fatalf("share --last with path = %d, want 2", code)
	}
	if code := run([]string{"score", "--last", "foo.json"}); code != 2 {
		t.Fatalf("score --last with path = %d, want 2", code)
	}

	// Store a checkup fixture in history and verify dry-run share --last & score --last
	fixturePath := shareCheckupPath(t)
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := history.Open(histDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Add(raw, "latest-test"); err != nil {
		t.Fatal(err)
	}

	if code := run([]string{"share", "--last", "--dry-run"}); code != 0 {
		t.Fatalf("share --last --dry-run exit = %d, want 0", code)
	}
	if code := run([]string{"score", "--last", "--json"}); code != 0 {
		t.Fatalf("score --last --json exit = %d, want 0", code)
	}
}

func TestRootBenchmarkInlineShare(t *testing.T) {
	var uploaded string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		uploaded = string(b)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "https://bench.bestcheapvps.org/r/inline123456\n")
	}))
	defer srv.Close()

	origClient := shareUploadClient
	shareUploadClient = srv.Client()
	t.Cleanup(func() { shareUploadClient = origClient })

	code := run([]string{
		"--hardware-tool", "builtin",
		"--filter", "Single-Core",
		"--iterations", "1",
		"--quiet",
		"--share",
		"--share-provider", "custom",
		"--share-endpoint", srv.URL + "/api/v1/share",
	})
	if code != 0 {
		t.Fatalf("root --share exit = %d, want 0", code)
	}
	if !strings.Contains(uploaded, "CPU Single-Core (builtin-go)") {
		t.Fatalf("uploaded payload missing builtin-go metric:\n%s", uploaded)
	}
}
