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
      runner: ${{ inputs.runner || vars.RUNNER || '["self-hosted","linux","x64","proxmox"]' }}
```

`v1` is a moving major tag, but callers pin a **commit SHA** with a `# v1` comment
(`uses: SplittingBytes/gha/.github/workflows/ci-node.yml@<sha> # v1`) and Renovate bumps the SHA when `v1`
moves. Breaking change = `v2`. Pass secrets explicitly, never `secrets: inherit`.

### Releasing a change

1. Open a PR. `ci.yml` smoke-calls `ci-go`, `ci-node` (npm and pnpm) and `security-scan` against the
   fixtures in `testdata/`, validates `default.json` with `--strict`, and runs `actionlint` over every
   workflow. `terraform.yml` (needs AWS credentials) and `quarterly-reminders.yml` (opens a real issue) get
   the lint only; their first real run is a consumer's next Terraform run or the next quarter.
2. Merge. When `ci.yml` passes on the merge commit, `release.yml` moves `v1` to it by itself, forward only
   (it never drags `v1` back if runs finish out of order). If `ci.yml` fails on `main`, `v1` stays where it was.
3. Renovate then opens a SHA bump in each caller; check what changed in the workflows before merging it.
   To roll back, move the tag by hand: `git tag -f v1 <good-sha> && git push -f origin refs/tags/v1`.

Tools run as `go run ...@vX` (govulncheck, osv-scanner, actionlint) are pinned in the workflow files and tracked by
custom managers in `default.json`; a version that predates the Go in use can crash (both did on Go 1.27.5).

## Runner: self-hosted by default, manual fallback

All workflows run on `["self-hosted","linux","x64","proxmox"]` unless told otherwise: ephemeral
Ubuntu VMs on Proxmox, one per job (image build files in the private `SplittingBytes/runner` repo).

- **Runners are down, everything:** set the org variable `RUNNER` to `["ubuntu-latest"]`
  (org Settings > Secrets and variables > Actions > Variables). Delete it to go back.
- **Runners are down, one run:** a caller with `workflow_dispatch: inputs: runner` can be run with
  `["ubuntu-latest"]` from the Actions tab.
- There is no automatic failover: a job queues while the runners are offline.

Self-hosted runners must only serve **private** repos (a fork PR on a public repo would run on the LAN).

## Toolchain: use what the image ships

The runner image pre-installs the org's common runtimes, so the setup-* actions find them instead of
downloading. To benefit, pin versions the image has (`SplittingBytes/runner` `toolchain/toolchain.env`):

| Tool | In the image | How workflows pick it up |
|---|---|---|
| Node | 26, 24 (`/opt/hostedtoolcache`) | `actions/setup-node` with `node-version: "26"` |
| Go | 1.27.x, 1.26.x (`/opt/hostedtoolcache`) | `actions/setup-go` |
| Terraform | the version every state uses | `terraform.yml` skips setup-terraform when it matches `terraform-version` |
| Playwright browsers | the version the repos pin (`/opt/ms-playwright`) | `npx playwright install` finds them |
| AWS CLI v2, jq, curl, unzip, python3 | `/usr/local/bin`, `/usr/bin` | on `PATH` |

A version the image doesn't have still works; it is just downloaded, as on a bare runner.

## Caching

npm / pnpm / yarn go through a LAN registry cache configured by the image. `.github/actions/setup-cache`
is a no-op there (`RUNNER_EPHEMERAL_IMAGE=1`) and on GitHub-hosted runners. On any other, persistent
self-hosted runner it pins npm / pnpm / Playwright / Go / Terraform-plugin caches under `$RUNNER_TOOL_CACHE`,
split into `trusted/` (main, non-PR) and `untrusted/` (PRs and other branches) as hygiene. They share one
OS user, so this is not isolation: jobs holding write credentials (terraform apply) skip it entirely.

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
      runner: ${{ inputs.runner || vars.RUNNER || '["self-hosted","linux","x64","proxmox"]' }}
```

If the plan reads files git does not hold (e.g. Lambda binaries zipped by `data.archive_file`), build them with
`prepare-command` (run from the repo root) and, for Go, `go-version` (exact, e.g. `1.27.3`). It runs before AWS
credentials are configured, but that is not isolation on a persistent self-hosted runner: see the comment on the
Prepare step.

The Free plan has no required-reviewer approvals, so the manual `workflow_dispatch` is the apply gate, and the apply
role's OIDC trust must be limited to `ref:refs/heads/main`.

## Other workflows

- `security-scan.yml`: govulncheck + osv-scanner, called from a weekly `schedule:` workflow. Callers today:
  mailsrv, ll and knull (Mondays). It compiles with the latest stable Go, so it finds vulnerable
  dependencies but not an outdated pinned toolchain; check shipped binaries with
  `govulncheck -mode=binary` for that. `go-modules` is a space-separated list the caller writes out.
- `quarterly-reminders.yml`: opens a checklist issue per quarter for runtime settings Renovate can't see.

## Renovate preset

`default.json`. Repos extend it with `{ "extends": ["github>SplittingBytes/gha"] }`.
- 3-day minimum release age for all updates, except security fixes, which wait 1 day. Security PRs open immediately, labelled `security`, and **never automerge**: a person reviews and merges them once the fix is 1 day old and CI is green. (They used to wait the full 5 days and automerge, which left a known-vulnerable dependency or Go toolchain in production for about a week longer than needed.)
- Patch/minor/digest automerge. Majors batch monthly and never automerge. Terraform, Dockerfiles: PR only.
