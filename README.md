# artifact-store-action

Fast, cross-platform GitHub Actions artifact caching written in Go and backed by AWS S3 via keyless GitHub OIDC (`AssumeRoleWithWebIdentity`).

Use the `restore` action before the build and the `save` action after it succeeds. Both run the Go client through Python on Linux, macOS and Windows. Pin both actions to the same full commit. Workflows upgrading from the v1 root action must add the explicit save step.

## Cache a build directory

```yaml
permissions:
  contents: read
  id-token: write

steps:
  - id: restore
    uses: yourmoodai/artifact-store-action/restore@<pinned-sha>
    with:
      bucket: ${{ vars.ARTIFACT_STORE_BUCKET }}
      role-to-assume: ${{ vars.ARTIFACT_STORE_ROLE_ARN }}
      path: .cache/models
      key: models-v1-${{ runner.os }}-${{ hashFiles('models/catalog.json') }}

  - run: make models

  - if: success() && steps.restore.outputs.cache-hit != 'true'
    uses: yourmoodai/artifact-store-action/save@<pinned-sha>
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

## Cache infrastructure

Provision a private bucket and repository-scoped GitHub OIDC roles with the [OpenTofu module](deploy/README.md).

## License

The cache client and actions use Apache-2.0. The infrastructure module in `deploy/` uses AGPL-3.0-or-later.
