package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memObject struct {
	data    []byte
	modTime time.Time
}

type memBackend struct {
	mu      sync.Mutex
	objects map[string]memObject
}

func newMemBackend() *memBackend {
	return &memBackend{objects: make(map[string]memObject)}
}

func (m *memBackend) Head(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.objects[key]
	return ok, nil
}

func (m *memBackend) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	obj, ok := m.objects[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(obj.data)), nil
}

func (m *memBackend) FindLatestByPrefix(_ context.Context, prefix string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var bestKey string
	var bestTime time.Time
	found := false
	for k, v := range m.objects {
		if strings.HasPrefix(k, prefix) {
			if !found || v.modTime.After(bestTime) {
				bestKey = k
				bestTime = v.modTime
				found = true
			}
		}
	}
	return bestKey, found, nil
}

func (m *memBackend) PutIfAbsent(_ context.Context, key string, body io.Reader) (bool, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.objects[key]; exists {
		return false, nil
	}
	m.objects[key] = memObject{data: data, modTime: time.Now()}
	return true, nil
}

func TestEndToEndSaveRestoreAndFallback(t *testing.T) {
	backend := newMemBackend()
	ctx := context.Background()

	// 1. Save on main branch
	ws1 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws1, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws1, "build", "artifact.txt"), []byte("main-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	mainCfg := actionConfig{
		Bucket:        "test-bucket",
		Paths:         []string{"build"},
		Key:           "linux-hash1",
		Scope:         "branch-fallback",
		KeyVersion:    "v1",
		Compression:   "zstd",
		Workspace:     ws1,
		Repository:    "yourmoodai/savior",
		CurrentRef:    "refs/heads/main",
		DefaultBranch: "main",
	}
	if err := saveWithBackend(ctx, mainCfg, backend); err != nil {
		t.Fatalf("save on main failed: %v", err)
	}

	// 2. Restore on feature branch with different hash via restore-keys fallback to main
	ws2 := t.TempDir()
	outFile := filepath.Join(t.TempDir(), "gh-output")
	t.Setenv("GITHUB_OUTPUT", outFile)

	featCfg := mainCfg
	featCfg.Workspace = ws2
	featCfg.CurrentRef = "refs/heads/feat/new"
	featCfg.Key = "linux-hash2"
	featCfg.RestoreKeys = []string{"linux-"}

	if err := restoreWithBackend(ctx, featCfg, backend); err != nil {
		t.Fatalf("restore fallback failed: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(ws2, "build", "artifact.txt"))
	if err != nil {
		t.Fatalf("expected restored artifact on feature branch: %v", err)
	}
	if string(got) != "main-v1" {
		t.Fatalf("got %q, want %q", string(got), "main-v1")
	}

	outBytes, _ := os.ReadFile(outFile)
	if !strings.Contains(string(outBytes), "cache-hit=false") {
		t.Fatalf("expected cache-hit=false on prefix fallback, got:\n%s", string(outBytes))
	}

	// 3. Save on feature branch writes only to feature scope, never clobbering main
	if err := os.WriteFile(filepath.Join(ws2, "build", "artifact.txt"), []byte("feat-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveWithBackend(ctx, featCfg, backend); err != nil {
		t.Fatalf("save on feature branch failed: %v", err)
	}
	if len(backend.objects) != 2 {
		t.Fatalf("expected 2 isolated objects (main + feat), got %d", len(backend.objects))
	}
}
