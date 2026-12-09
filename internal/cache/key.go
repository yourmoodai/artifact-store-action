package cache

import (
	"fmt"
	"path"
	"strings"
)

const (
	ScopeBranchFallback = "branch-fallback"
	ScopeBranch         = "branch"
	ScopeRepo           = "repo"
	ScopeCustom         = "custom"
)

type KeyOptions struct {
	Repository    string // e.g. "yourmoodai/savior" or "savior"
	KeyVersion    string // e.g. "v1"
	Scope         string // branch-fallback | branch | repo | custom
	KeyPrefix     string // used when Scope == custom
	CurrentRef    string // e.g. "refs/heads/feat/x" or "refs/pull/42/merge"
	DefaultBranch string // e.g. "main"
	PrimaryKey    string
	RestoreKeys   []string
	Compression   string // zstd | gzip | none
}

type LookupCandidate struct {
	Exact       bool
	Scope       string
	ObjectKey   string // full key when Exact, prefix when !Exact
	LogicalKey  string // key or restore-key prefix without namespace/ext
	FromDefault bool
}

// ArchiveExtension returns the archive extension for the configured compression.
func ArchiveExtension(compression string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(compression)) {
	case "", "zstd", "zstd-fast":
		return "tar.zst", nil
	case "gzip", "gz":
		return "tar.gz", nil
	case "none", "tar":
		return "tar", nil
	default:
		return "", fmt.Errorf("unsupported compression %q (expected zstd, zstd-fast, gzip, or none)", compression)
	}
}

// RepoName extracts the short repository name from "owner/repo".
func RepoName(repository string) string {
	trimmed := strings.Trim(strings.TrimSpace(repository), "/")
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		return trimmed[idx+1:]
	}
	if trimmed == "" {
		return "default"
	}
	return trimmed
}

// SanitizeSegment converts an arbitrary branch/ref/key segment into a safe S3 key component.
func SanitizeSegment(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "refs/heads/")
	s = strings.TrimPrefix(s, "refs/tags/")
	s = strings.ReplaceAll(s, "\\", "/")
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == ':' || r == '+':
			b.WriteRune(r)
		case r == '/':
			b.WriteString("__")
		default:
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_.")
	if out == "" {
		return "default"
	}
	return out
}

// SaveObjectKey returns the S3 object key where a save operation writes.
func SaveObjectKey(opts KeyOptions) (string, string, error) {
	ext, err := ArchiveExtension(opts.Compression)
	if err != nil {
		return "", "", err
	}
	if strings.TrimSpace(opts.PrimaryKey) == "" {
		return "", "", fmt.Errorf("primary key must not be empty")
	}
	scopeSeg, err := primaryScopeSegment(opts)
	if err != nil {
		return "", "", err
	}
	ns := namespacePrefix(opts, scopeSeg)
	objKey := path.Join(ns, SanitizeSegment(opts.PrimaryKey)+"."+ext)
	return objKey, scopeSeg, nil
}

// BuildRestorePlan returns the ordered list of exact lookups and prefix fallbacks.
func BuildRestorePlan(opts KeyOptions) ([]LookupCandidate, error) {
	ext, err := ArchiveExtension(opts.Compression)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.PrimaryKey) == "" {
		return nil, fmt.Errorf("primary key must not be empty")
	}

	scopes, err := restoreScopes(opts)
	if err != nil {
		return nil, err
	}

	primarySanitized := SanitizeSegment(opts.PrimaryKey)
	var plan []LookupCandidate

	// 1. Exact primary key checks in scope priority order.
	for _, sc := range scopes {
		ns := namespacePrefix(opts, sc.segment)
		plan = append(plan, LookupCandidate{
			Exact:       true,
			Scope:       sc.segment,
			ObjectKey:   path.Join(ns, primarySanitized+"."+ext),
			LogicalKey:  opts.PrimaryKey,
			FromDefault: sc.fromDefault,
		})
	}

	// 2. Ordered restore-keys prefix fallbacks across scopes.
	for _, rk := range opts.RestoreKeys {
		rk = strings.TrimSpace(rk)
		if rk == "" {
			continue
		}
		rkSanitized := SanitizeSegment(rk)
		for _, sc := range scopes {
			ns := namespacePrefix(opts, sc.segment)
			plan = append(plan, LookupCandidate{
				Exact:       false,
				Scope:       sc.segment,
				ObjectKey:   path.Join(ns, rkSanitized),
				LogicalKey:  rk,
				FromDefault: sc.fromDefault,
			})
		}
	}

	return plan, nil
}

type resolvedScope struct {
	segment     string
	fromDefault bool
}

func primaryScopeSegment(opts KeyOptions) (string, error) {
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = ScopeBranchFallback
	}
	switch scope {
	case ScopeBranchFallback, ScopeBranch:
		return SanitizeSegment(opts.CurrentRef), nil
	case ScopeRepo:
		return "shared", nil
	case ScopeCustom:
		prefix := strings.Trim(strings.TrimSpace(opts.KeyPrefix), "/")
		if prefix == "" {
			return "custom", nil
		}
		return prefix, nil
	default:
		return "", fmt.Errorf("unsupported scope %q (expected branch-fallback, branch, repo, or custom)", opts.Scope)
	}
}

func restoreScopes(opts KeyOptions) ([]resolvedScope, error) {
	primary, err := primaryScopeSegment(opts)
	if err != nil {
		return nil, err
	}
	scopes := []resolvedScope{{segment: primary, fromDefault: false}}

	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == "" {
		scope = ScopeBranchFallback
	}
	if scope == ScopeBranchFallback {
		defBranch := opts.DefaultBranch
		if defBranch == "" {
			defBranch = "main"
		}
		defSeg := SanitizeSegment(defBranch)
		if defSeg != primary {
			scopes = append(scopes, resolvedScope{segment: defSeg, fromDefault: true})
		}
	}
	return scopes, nil
}

func namespacePrefix(opts KeyOptions, scopeSegment string) string {
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope == ScopeCustom && strings.TrimSpace(opts.KeyPrefix) != "" {
		return strings.Trim(strings.TrimSpace(opts.KeyPrefix), "/")
	}
	repo := RepoName(opts.Repository)
	ver := strings.TrimSpace(opts.KeyVersion)
	if ver == "" {
		ver = "v1"
	}
	return path.Join(repo, SanitizeSegment(ver), scopeSegment)
}
