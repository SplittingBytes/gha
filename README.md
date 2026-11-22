# gha

Shared CI for the `SplittingBytes/*` projects: Renovate preset, reusable workflows, one cache action.
Public on purpose: it holds no secrets. Jobs run in the *calling* repo, on its runner.

## Calling a workflow

```yaml
jobs:
  ci:
    uses: SplittingBytes/gha/.github/workflows/ci-node.yml@v1
    with:
      working-directory: frontend
      scripts: check build test
      playwright-browsers: chromium
      runner: ${{ inputs.runner || vars.RUNNER || '["self-hosted","macOS"]' }}
```

Pin `@v1` (moving major tag). Changing a workflow here = edit, test, move the tag; every repo picks it up.
Breaking change = `v2`. Pass secrets explicitly, never `secrets: inherit`.

## Runner: self-hosted by default, manual fallback

All workflows run on `["self-hosted","macOS"]` unless told otherwise.

- **Mac is down, everything:** set the org variable `RUNNER` to `["ubuntu-latest"]`
  (org Settings > Secrets and variables > Actions > Variables). Delete it to go back.
- **Mac is down, one run:** a caller with `workflow_dispatch: inputs: runner` can be run with
  `["ubuntu-latest"]` from the Actions tab.
- There is no automatic failover: a job queues while the runner is offline.

Self-hosted runners must only serve **private** repos (a fork PR on a public repo would run on the Mac).

## Caching

`.github/actions/setup-cache` pins npm / pnpm / Playwright / Go / Terraform-plugin caches under the runner's
persistent `$RUNNER_TOOL_CACHE`; the reusable workflows call it first. Caches are split into `trusted/` (main, non-PR) and `untrusted/` (PRs and other branches) as hygiene. They share one OS user, so this is not isolation: jobs holding write credentials (terraform apply) skip the persistent cache entirely. On GitHub-hosted runners it does nothing and
setup-node / setup-go built-in caching is used.

## Terraform

`terraform.yml` plans, and applies the saved plan when `apply: true` (only from `main`).
State is in S3 (`backend "s3"`, `use_lockfile`), tfvars at `s3://<state-bucket>/tfvars/<project>/<env>.tfvars`,
AWS access via OIDC (separate plan and apply roles). Typical caller:

```yaml
on:
  pull_request: { paths: ["infra/**"] }
  workflow_dispatch:
    inputs:
      apply: { type: boolean, default: false }
      runner: { type: string, default: "" }
permissions: { id-token: write, contents: read }
jobs:
  tf:
    uses: SplittingBytes/gha/.github/workflows/terraform.yml@v1
    with:
      terraform-version: "1.15.5"
      tfvars-s3-uri: s3://<state-bucket>/tfvars/<project>/prod.tfvars
      plan-role-arn: ${{ vars.TF_PLAN_ROLE_ARN }}
      apply-role-arn: ${{ vars.TF_APPLY_ROLE_ARN }}
      apply: ${{ inputs.apply || false }}
      runner: ${{ inputs.runner || vars.RUNNER || '["self-hosted","macOS"]' }}
```

If the plan reads files git does not hold (e.g. Lambda binaries zipped by `data.archive_file`), build them with
`prepare-command` (run from the repo root) and, for Go, `go-version` (exact, e.g. `1.27.3`). It runs before AWS
credentials are configured, but that is not isolation on a persistent self-hosted runner: see the comment on the
Prepare step.

The Free plan has no required-reviewer approvals, so the manual `workflow_dispatch` is the apply gate, and the apply
role's OIDC trust must be limited to `ref:refs/heads/main`.

## Other workflows

- `security-scan.yml`: govulncheck + osv-scanner, call from a weekly `schedule:` workflow.
- `quarterly-reminders.yml`: opens a checklist issue per quarter for runtime settings Renovate can't see.

## Renovate preset

`default.json`. Repos extend it with `{ "extends": ["github>SplittingBytes/gha"] }`.
- 5-day minimum release age for all updates, including security fixes. Security PRs open immediately, labelled `security`, and automerge once the fix is 5 days old and CI is green.
- Patch/minor/digest automerge. Majors batch monthly and never automerge. Terraform, Dockerfiles: PR only.
