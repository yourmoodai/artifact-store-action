package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type ChefKeyInput struct {
	OS           string
	Arch         string
	Target       string
	Profile      string
	Features     string
	AllFeatures  bool
	RustcVersion string
	Rustflags    string
	CookArgs     string
	RecipeJSON   []byte
}

// ComputeChefKey produces a deterministic primary cache key for cargo-chef
// cooked dependencies. Because it hashes recipe.json (not .rs source files),
// edits to workspace Rust source code yield an exact cache hit.
func ComputeChefKey(in ChefKeyInput) string {
	osName := SanitizeSegment(in.OS)
	arch := SanitizeSegment(in.Arch)
	profile := SanitizeSegment(in.Profile)
	if profile == "default" || profile == "" {
		profile = "release"
	}

	h := sha256.New()
	writePart := func(label, val string) {
		_, _ = h.Write([]byte(label))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(strings.TrimSpace(val)))
		_, _ = h.Write([]byte{0})
	}

	writePart("os", osName)
	writePart("arch", arch)
	writePart("target", in.Target)
	writePart("profile", profile)
	writePart("features", in.Features)
	if in.AllFeatures {
		writePart("all-features", "true")
	} else {
		writePart("all-features", "false")
	}
	writePart("rustc", in.RustcVersion)
	writePart("rustflags", in.Rustflags)
	writePart("cook-args", in.CookArgs)
	_, _ = h.Write([]byte("recipe"))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(in.RecipeJSON)

	digest := hex.EncodeToString(h.Sum(nil))[:24]
	if in.Target != "" {
		return fmt.Sprintf("cargo-chef-%s-%s-%s-%s-%s", osName, arch, SanitizeSegment(in.Target), profile, digest)
	}
	return fmt.Sprintf("cargo-chef-%s-%s-%s-%s", osName, arch, profile, digest)
}
