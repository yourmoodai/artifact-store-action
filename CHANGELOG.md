# Changelog

## [2.1.0](https://github.com/yourmoodai/artifact-store-action/compare/v2.0.0...v2.1.0) (2026-12-10)


### Features

* own the encrypted cache infrastructure ([590bc49](https://github.com/yourmoodai/artifact-store-action/commit/590bc49a5bb0afa63d04d61357cb68add2156fce))

## [2.0.0](https://github.com/yourmoodai/artifact-store-action/compare/v1.1.0...v2.0.0) (2026-12-10)


### ⚠ BREAKING CHANGES

* replace the root action with the restore and save actions. Run save after a successful build when restore reports a miss.

### Features

* use explicit cache restore and save ([#14](https://github.com/yourmoodai/artifact-store-action/issues/14)) ([06ea7c7](https://github.com/yourmoodai/artifact-store-action/commit/06ea7c79872beb007e3807649c4512dcb43c330c))


### Bug Fixes

* recognize cache misses with scoped listing ([371e672](https://github.com/yourmoodai/artifact-store-action/commit/371e6728205a79967c7301b966bbb47743267480))

## [1.1.0](https://github.com/yourmoodai/artifact-store-action/compare/v1.0.0...v1.1.0) (2026-12-09)


### Features

* initial artifact-store-action implementation ([3196e11](https://github.com/yourmoodai/artifact-store-action/commit/3196e116584521c2749d0887c60c4d372aca805a))
* **rust:** add cargo-chef sub-action, parallel zstd-fast, and sccache OIDC export ([#13](https://github.com/yourmoodai/artifact-store-action/issues/13)) ([34c5c39](https://github.com/yourmoodai/artifact-store-action/commit/34c5c3906de83cef08851c197c6acbc0dd3b29db))


### Bug Fixes

* upgrade Go 1.27.5, patch klauspost/compress CVE, and resolve lint findings ([#12](https://github.com/yourmoodai/artifact-store-action/issues/12)) ([a2e96f1](https://github.com/yourmoodai/artifact-store-action/commit/a2e96f146c62960787c4ee5035401e380655561d))
