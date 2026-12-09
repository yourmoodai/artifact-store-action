package cache

import (
	"testing"
)

func TestBuildRestorePlanBranchFallback(t *testing.T) {
	plan, err := BuildRestorePlan(KeyOptions{
		Repository:    "yourmoodai/savior",
		KeyVersion:    "v2",
		Scope:         ScopeBranchFallback,
		CurrentRef:    "refs/heads/feat/cache",
		DefaultBranch: "main",
		PrimaryKey:    "cargo-linux-abc123",
		RestoreKeys:   []string{"cargo-linux-", "cargo-"},
		Compression:   "zstd",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantKeys := []string{
		"savior/v2/feat__cache/cargo-linux-abc123.tar.zst",
		"savior/v2/main/cargo-linux-abc123.tar.zst",
		"savior/v2/feat__cache/cargo-linux-",
		"savior/v2/main/cargo-linux-",
		"savior/v2/feat__cache/cargo-",
		"savior/v2/main/cargo-",
	}
	if len(plan) != len(wantKeys) {
		t.Fatalf("got %d candidates, want %d", len(plan), len(wantKeys))
	}
	for i, want := range wantKeys {
		if plan[i].ObjectKey != want {
			t.Errorf("plan[%d].ObjectKey = %q, want %q", i, plan[i].ObjectKey, want)
		}
	}
	if !plan[0].Exact || plan[0].FromDefault {
		t.Errorf("plan[0] should be exact from current scope")
	}
	if !plan[1].Exact || !plan[1].FromDefault {
		t.Errorf("plan[1] should be exact from default branch")
	}
	if plan[2].Exact {
		t.Errorf("plan[2] should be prefix fallback")
	}
}

func TestSaveObjectKeyScopes(t *testing.T) {
	cases := []struct {
		name string
		opts KeyOptions
		want string
	}{
		{
			name: "branch-fallback writes only to current branch",
			opts: KeyOptions{
				Repository:  "yourmoodai/savior",
				Scope:       ScopeBranchFallback,
				CurrentRef:  "refs/pull/42/merge",
				PrimaryKey:  "model-v1",
				Compression: "gzip",
			},
			want: "savior/v1/refs__pull__42__merge/model-v1.tar.gz",
		},
		{
			name: "repo scope uses shared namespace",
			opts: KeyOptions{
				Repository:  "yourmoodai/savior",
				Scope:       ScopeRepo,
				PrimaryKey:  "model-v1",
				Compression: "zstd",
			},
			want: "savior/v1/shared/model-v1.tar.zst",
		},
		{
			name: "custom scope uses raw key-prefix",
			opts: KeyOptions{
				Repository:  "yourmoodai/savior",
				Scope:       ScopeCustom,
				KeyPrefix:   "org-shared/models",
				PrimaryKey:  "mudes-en",
				Compression: "none",
			},
			want: "org-shared/models/mudes-en.tar",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := SaveObjectKey(tc.opts)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
