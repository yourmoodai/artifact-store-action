# artifact-store-action

Fast, cross-platform GitHub Actions artifact caching written in Go and backed by AWS S3 via keyless GitHub OIDC (`AssumeRoleWithWebIdentity`).

Designed as a drop-in replacement for `actions/cache`, `actions/cache/restore`, and `actions/cache/save` across **Linux, macOS, and Windows**, with customizable cache key strategies, `zstd` streaming compression, and graceful degradation on fork PRs.

## Quick Start

```yaml
permissions:
  contents: read
  id-token: write

steps:
  - uses: yourmoodai/artifact-store-action@<pinned-sha> # v1.0.0
    with:
      bucket: ${{ vars.ARTIFACT_STORE_BUCKET }}
      role-to-assume: ${{ vars.ARTIFACT_STORE_ROLE_ARN }}
      path: |
        .cache/models
        ~/.cargo/registry
      key: ${{ runner.os }}-build-${{ hashFiles('Cargo.lock') }}
      restore-keys: |
        ${{ runner.os }}-build-
```

## Split Restore / Save Mode

```yaml
  - id: restore
    uses: yourmoodai/artifact-store-action/restore@<pinned-sha> # v1.0.0
    with:
      bucket: ${{ vars.ARTIFACT_STORE_BUCKET }}
      role-to-assume: ${{ vars.ARTIFACT_STORE_ROLE_ARN }}
      path: .cache/models
      key: models-v1-${{ runner.os }}-${{ hashFiles('models/catalog.json') }}

  - if: steps.restore.outputs.cache-hit != 'true'
    uses: yourmoodai/artifact-store-action/save@<pinned-sha> # v1.0.0
    with:
      bucket: ${{ vars.ARTIFACT_STORE_BUCKET }}
      role-to-assume: ${{ vars.ARTIFACT_STORE_ROLE_ARN }}
      path: .cache/models
      key: ${{ steps.restore.outputs.cache-primary-key }}
```

## Key Strategies (`scope`)

| Scope | Restore Order | Save Target |
| :--- | :--- | :--- |
| `branch-fallback` *(default)* | Current branch -> Default branch (exact, then `restore-keys`) | Current branch only |
| `branch` | Current branch only | Current branch only |
| `repo` | Shared repository namespace (`<repo>/<ver>/shared/...`) | Shared repository namespace |
| `custom` | Raw `key-prefix` | Raw `key-prefix` |

## License

Apache-2.0
