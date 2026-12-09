package cache

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPackUnpackRoundTripAndExclusions(t *testing.T) {
	for _, comp := range []string{"zstd", "zstd-fast", "gzip", "none"} {
		t.Run(comp, func(t *testing.T) {
			src := t.TempDir()
			dst := t.TempDir()

			if err := os.MkdirAll(filepath.Join(src, ".cache", "models"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(src, ".cache", "models", "weights.bin"), []byte("hello-weights"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(src, ".cache", "models", "skip.tmp"), []byte("ignore-me"), 0o600); err != nil {
				t.Fatal(err)
			}

			var buf bytes.Buffer
			patterns := []string{
				".cache/models/**",
				"!.cache/models/*.tmp",
			}
			n, err := Pack(context.Background(), src, patterns, comp, &buf)
			if err != nil {
				t.Fatalf("Pack failed: %v", err)
			}
			if n == 0 {
				t.Fatalf("expected non-zero archived entries")
			}

			extracted, err := Unpack(context.Background(), dst, comp, &buf)
			if err != nil {
				t.Fatalf("Unpack failed: %v", err)
			}
			if extracted != n {
				t.Fatalf("extracted %d entries, want %d", extracted, n)
			}

			got, err := os.ReadFile(filepath.Join(dst, ".cache", "models", "weights.bin"))
			if err != nil {
				t.Fatalf("read restored file: %v", err)
			}
			if string(got) != "hello-weights" {
				t.Fatalf("restored content = %q, want %q", string(got), "hello-weights")
			}

			if _, err := os.Stat(filepath.Join(dst, ".cache", "models", "skip.tmp")); !os.IsNotExist(err) {
				t.Fatalf("excluded file skip.tmp should not have been restored")
			}
		})
	}
}

func TestUnpackRejectsPathTraversal(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	data := []byte("evil")
	if err := tw.WriteHeader(&tar.Header{
		Name: "../escape.txt",
		Mode: 0o644,
		Size: int64(len(data)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	_, err := Unpack(context.Background(), t.TempDir(), "none", &buf)
	if err == nil {
		t.Fatalf("expected zip-slip path traversal to fail")
	}
}
