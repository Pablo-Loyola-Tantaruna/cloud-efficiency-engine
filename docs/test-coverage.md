# Local Go test coverage

From the repository root, using the Go version pinned by CI, run this
credential-free, offline test scope (the API, demo and preflight tests use
synthetic or loopback fixtures). Dependencies must already be available
locally or be downloaded normally by Go; no real cloud account is required.

```sh
coverage_dir="$(mktemp -d)"
go test -count=1 -covermode=atomic -coverprofile="$coverage_dir/coverage.out" \
  ./internal/analysis/... ./internal/cost ./internal/api ./cmd/demo ./cmd/preflight \
  ./internal/domain ./internal/metrics/... ./internal/pricing ./internal/billing \
  ./internal/observability/... ./internal/security/... &&
go tool cover -func="$coverage_dir/coverage.out" &&
printf 'Coverage profile: %s\n' "$coverage_dir/coverage.out"
```

If the test command fails, discard its potentially incomplete coverage profile.
The final percentage is a weighted **Go statement coverage** measure for the
selected packages, not an average of package percentages, not a line coverage
measure, and not a project-wide claim. Packages without tests may produce no
coverage blocks. The profile lives outside the repository and must not be
committed.

This scope deliberately excludes the full cloud-provider SDK/tagged contract
suites and database/Redis service-backed integration tests. It is not a
replacement for the CI matrix, race tests, vet, build, security checks or
provider-specific validation. A full project coverage report would require the
appropriate CI test services and provider variants; do not use live cloud
credentials or production services to generate it.

## Why the hosted coverage metric may be absent

A successful Go test run alone does not upload coverage to SonarQube Cloud.
[Sonar's coverage documentation](https://docs.sonarsource.com/sonarqube-cloud/analyzing-source-code/test-coverage/overview)
explains that CI must produce and import a test coverage report; the automatic
analysis mode cannot import one. A missing measure is not proof of 0% test
coverage. Overall statement coverage above and new-code line coverage in a
quality gate answer distinct questions and have distinct denominators.

Before any owner-approved integration, verify the analysis mode, source branch
and PR comparison baseline (the code developed on `develop` may differ from
`master`). Confirm available plan features and costs. Use the maintained CI
tests to generate a complete coverage report before the scanner, preserve
existing quality gates and branch protections, and verify the imported measure
against the actual analyzed commit. The local procedure does not alter the
hosted analysis configuration or require a scanner, token or hosted service.
