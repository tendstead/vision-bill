# Manual releases to GHCR

After merging this workflow, open **Actions → Release → Run workflow**, select the
repository's default branch, and choose `patch`, `minor`, or `major`. Merging a PR
or adding a label never publishes a release. Only users with repository write
access can dispatch workflows; protect the default branch and workflow changes
with the repository's usual review rules.

The workflow verifies the dispatch commit by calling this repository’s CI workflow in read-only
jobs (Go lint and tests, frontend verification, and backend/frontend E2E suites).
A separate job reserves an annotated `vX.Y.Z` Git tag, builds the Dockerfile
for Linux AMD64, pushes `ghcr.io/<owner>/<repository>:X.Y.Z`, and creates a GitHub
release containing the image digest and commit SHA. Repository names are
lowercased for GHCR. The baseline is the greatest stable SemVer tag, or `0.0.0`
when none exists. A first patch is `0.0.1`; a first minor is `0.1.0`.

No Docker Hub account, personal access token, custom publishing secret, local
configuration, database, or deployment access is used. The only publishing
credential is GitHub's short-lived `GITHUB_TOKEN`, scoped to `contents: write`
and `packages: write` in the publishing job. Checkouts do not persist credentials;
checkout and Docker publishing actions are pinned to commit SHAs. The Docker build receives no GitHub API
token or secret build arguments. OCI metadata contains only the repository URL,
version and commit. The Dockerfile copies application sources and build outputs;
`.dockerignore` excludes local environment files, credentials, backups and Git data.
This reduces exposure; it cannot protect secrets deliberately committed into
application sources. Review workflow, Dockerfile and dependency changes as code.

## Unit price precision migration

Migration `008_unit_price_precision.sql` widens `line_items.unit_price` to
`NUMERIC(16,4)`. Existing prices and the integer range are preserved. Back up
the database before upgrading. An older image rounds unit prices to cents when
saving receipts, so restoring the backup is the supported rollback path.

## Repository setup

- Allow GitHub Actions and organization package creation for this repository.
- Permit the workflow token to create release tags, releases and GHCR packages;
  repository/organization rulesets may restrict these operations.
- For an existing package, grant this repository Actions write access.
- Check the package visibility after the first publication. Repository visibility
  does not guarantee the desired package visibility. Set the package public if
  unauthenticated pulls are intended. The workflow does not change visibility.

See GitHub's [container registry documentation](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)
and [manual workflow documentation](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow).

## Recovery and version identity

Each reservation records the workflow run ID, bump and exact dispatch SHA. A rerun
reuses that reservation, even after the default branch moves. **Rerun the original
failed workflow**, rather than starting a new dispatch, to recover a failed
publication. Do not delete reservation tags. Starting a new run intentionally
allocates a new version. Unpublished reservations remain part of version history.

Release runs are serialized without canceling a running release. GitHub's default
concurrency behavior retains only one pending run; a newer dispatch can replace a
pending one. Avoid queuing releases and rerun canceled requests when needed.
Atomic tag creation also prevents version collisions. If an image already exists,
its OCI source/revision/version annotations must match before it is reused.
Transient API failures and delayed registry visibility are retried within a
bounded window. An existing matching image is never rebuilt. Existing mismatched
GitHub releases cause failure.

Git tags, registry pushes and GitHub releases are separate operations; a failed run
can leave a tag or image without a release. A GitHub release is created only after
successful image publication and digest validation. No mutable `latest`, major or
minor image aliases are published, and rerunning an older release does not mark
it as GitHub's latest release. Deployments should use the exact version or digest.
Publishing never restarts the application or changes its database.

## Reuse and validation

The release workflow pins the shared [Tendstead GHCR Action](https://github.com/tendstead/build-tools)
to a commit SHA. The Action derives release identity from this repository's
workflow context and builds for Linux AMD64. Update its pin through a reviewed PR.

The shared Action's CI covers version allocation, retries, reruns, and registry
verification. Vision Bill still runs its complete application CI workflow against
the release commit. A manual release from the default branch verifies live
publishing through the shared Action.

## Photo processing on TrueNAS

The release job builds and health-checks the Linux AMD64 worker before
publishing it to the same GHCR package under `photo-worker-<full commit SHA>`.
The shared release action publishes the versioned app. Use a completed
release and take both references from its workflow summary. A worker tag
alone does not indicate a successful app release.

For an image-based Compose stack with a `vision_bill` service and explicit
networks, apply `docker-compose.photos.yml` after your existing file.
Set `VB_IMAGE_TAG` to the app version without the v prefix and `VB_RELEASE_SHA`
to the full release commit. Check the merged configuration before starting it.

For the TrueNAS single YAML editor, merge the service and network entries
into the existing stack and replace the image expressions with the published
references. Keep all existing app networks, including `default` if previously
implicit, so the app still reaches PostgreSQL and the inference endpoint.
Preserve existing data mounts, database settings, secrets and ports.
Only the app and worker should join the internal photos network.
