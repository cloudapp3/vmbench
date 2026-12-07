package toolbin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestFetchFallsBackAcrossMirrorBasesAndVerifiesChecksum(t *testing.T) {
	payload := []byte("#!/bin/sh\necho fake-fio\n")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	badMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream gateway timeout", http.StatusBadGateway)
	}))
	defer badMirror.Close()

	tamperedMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("corrupted-bytes"))
	}))
	defer tamperedMirror.Close()

	goodMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer goodMirror.Close()

	origMirrors := DefaultMirrorBases
	DefaultMirrorBases = badMirror.URL + " " + tamperedMirror.URL + " " + goodMirror.URL
	t.Cleanup(func() { DefaultMirrorBases = origMirrors })

	fakeTool := Tool{
		Name:    "fio",
		Version: "3.39-test",
		Sums: map[string]string{
			"linux/amd64": hexSum,
		},
	}

	dest := t.TempDir()
	res, err := Fetch(context.Background(), fakeTool, Options{
		Dest:   dest,
		GOOS:   "linux",
		GOARCH: "amd64",
		Client: goodMirror.Client(),
	})
	if err != nil {
		t.Fatalf("Fetch across mirror chain failed: %v", err)
	}
	gotBytes, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBytes) != string(payload) {
		t.Fatalf("installed payload mismatch")
	}
}
