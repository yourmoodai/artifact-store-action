#!/usr/bin/env bash
set -euo pipefail

REPO="${1:-yourmoodai/artifact-store-action}"

if ! command -v gh >/dev/null 2>&1; then
  echo "error: gh cli is required" >&2
  exit 1
fi

echo "Configuring merge-blocking GitHub Rulesets on ${REPO}..."

# 1. Protect main branch: block merges unless all security, lint, and test checks pass
gh api --method POST "repos/${REPO}/rulesets" --input - <<'EOF'
{
  "name": "protect-main-security-and-ci",
  "target": "branch",
  "enforcement": "active",
  "conditions": {
    "ref_name": {
      "include": ["refs/heads/main"],
      "exclude": []
    }
  },
  "rules": [
    { "type": "deletion" },
    { "type": "non_fast_forward" },
    { "type": "required_linear_history" },
    {
      "type": "pull_request",
      "parameters": {
        "required_approving_review_count": 1,
        "dismiss_stale_reviews_on_push": true,
        "require_code_owner_review": false,
        "require_last_push_approval": false,
        "required_review_thread_resolution": true
      }
    },
    {
      "type": "required_status_checks",
      "parameters": {
        "strict_required_status_checks_policy": true,
        "required_status_checks": [
          { "context": "test" },
          { "context": "lint" },
          { "context": "trivy-security" },
          { "context": "govulncheck" },
          { "context": "commit-lint" }
        ]
      }
    }
  ]
}
EOF

# 2. Protect immutable full SemVer tags (vX.Y.Z) from deletion or force-update
gh api --method POST "repos/${REPO}/rulesets" --input - <<'EOF'
{
  "name": "protect-semver-release-tags",
  "target": "tag",
  "enforcement": "active",
  "conditions": {
    "ref_name": {
      "include": ["refs/tags/v*.*.*"],
      "exclude": []
    }
  },
  "rules": [
    { "type": "deletion" },
    { "type": "update" },
    { "type": "non_fast_forward" }
  ]
}
EOF

echo "Rulesets configured on ${REPO}."
