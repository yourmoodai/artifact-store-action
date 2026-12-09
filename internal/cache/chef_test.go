package cache

import "testing"

func TestComputeChefKeyDeterminism(t *testing.T) {
	base := ChefKeyInput{
		OS:           "Linux",
		Arch:         "X64",
		Profile:      "release",
		Features:     "savior-review/judge,savior-review/inspector",
		RustcVersion: "rustc 1.100.0 (abc 2026-01-01)",
		RecipeJSON:   []byte(`{"skeleton":{},"lock_file":"lock-v1"}`),
	}

	k1 := ComputeChefKey(base)
	k2 := ComputeChefKey(base)
	if k1 != k2 {
		t.Fatalf("expected identical keys, got %q vs %q", k1, k2)
	}

	changedLock := base
	changedLock.RecipeJSON = []byte(`{"skeleton":{},"lock_file":"lock-v2"}`)
	if k3 := ComputeChefKey(changedLock); k3 == k1 {
		t.Fatalf("expected different key when recipe.json changes")
	}

	changedFeatures := base
	changedFeatures.Features = ""
	if k4 := ComputeChefKey(changedFeatures); k4 == k1 {
		t.Fatalf("expected different key when features change")
	}
}
