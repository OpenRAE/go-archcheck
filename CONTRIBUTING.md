# Contribute to Starchart

Starchart holds the architecture of the projects that use it, so its behavior must stay exact and predictable.
Contributions are welcome when they keep the checker generic, tested and documented.

## Choose the route

- For a small documentation or test fix, open a pull request.
- For a change of behavior, of the model format or of the command, open an issue first.
- Keep unrelated work in separate pull requests.
- Base each pull request on `dev`. The `main` branch holds the releases.

## Set up the repository

1. Install [mise](https://mise.jdx.dev/getting-started.html) 2026.10.0 or newer.
2. Run `make tools`.
3. Run `mise exec -- uv run --locked --no-build pre-commit install` to install the hooks.
4. To use the shared `documentation` skill in Claude Code, trust the repository and install the `doc-tools` plugin when Claude Code asks.
   `.claude/settings.json` pins the doc-tools marketplace to the release that the `Makefile` uses.
   For other agents, follow the [doc-tools installation guide](https://github.com/OpenRAE/doc-tools/blob/v0.1.0/docs/how-to-install.md).

## Check a change

`make ci-check` runs these checks: lint, security, tests, fuzzing, regression proof, the self-check, prose and the configuration checks.
CI runs them for each pull request.

The race detector and mutation testing run in CI only for the pull request from `dev` to `main`. Their targets are `make race` and `make mutation`.

`make hygiene` runs the file hygiene, workflow and secret hooks on every file.
Run `make help` for the individual checks.

To check only the changed documents, give their paths: `make prose PROSE_PATHS="README.md docs/model.md"`.

## Follow the standards

- Write Go in the Google Go style. golangci-lint and the OpenRÆ `raesvet` analyzers enforce it.
- Keep statement coverage at or above 90% for each package.
- Keep the mutation test efficacy and the mutant coverage at or above 90%. `make mutation` checks them with Gremlins.
- Test the command contract with the testscript files in `cmd/starchart/testdata/script`, and give each new parser a fuzz target.
- Name a regression test `TestRegression...` in a `*_regression_test.go` file. It must fail on the base revision.
- Add a design record in `architecture/designs` for each structural change of `architecture/model.yaml`.
- Use the GitHub issue number as the number of each new design record. For example, issue 133 uses `0133-slug.md`.
  Add a maximum of one new design record for each issue. The record needs no tag and no token.
- Use a standard or widely used library before custom code, and record the reason for custom code.
- Write documentation in ASD-STE100 Simplified Technical English. `make prose` checks it with Vale and with the ste-cli checks of [doc-tools](https://github.com/OpenRAE/doc-tools).
  The `Makefile` pins the doc-tools release and its SHA-256. A passing check does not prove full ASD-STE100 conformance.
- Write each pull request title as a Conventional Commit, for example `fix: report a missing design record`.

## Open a pull request

Fill in each section of the pull request template.
A promotion from `dev` to `main`, a release pull request, and the sync pull request from `main` do not need the template.
CI must pass before a merge.

Release Please makes each release from the Conventional Commit history on `main`.
It writes the version and `CHANGELOG.md`, so do not edit them in a pull request.

## Merge a pull request

Pull requests to `dev` have no merge queue.
A pull request merges only when it is up to date with `dev` and each required check passes.

Decision record [0009](docs/decisions/0009-strict-dev-without-merge-queue.md) states the branch protection and its policy check.

Pull requests to `dev` merge with a squash merge.
A sync pull request from `main` is the exception.

Merge a sync pull request with "Create a merge commit".
Decision record [0010](docs/decisions/0010-sync-pull-requests-merge-commit.md) states this rule.

## Upstream jobs

These checks run only in `autarchy-ai/starchart`, because they need its secrets or its maintainer:

- The `SonarCloud` job analyzes the code and waits for the quality gate.
- The `GitGuardian Security Checks` job scans the commits of each pull request for secrets.
- The `maintainer-gate` job requires the maintainer as the author or an approver.

A fork skips these checks and the other upstream jobs.
Decision record [0006](docs/decisions/0006-optional-maintainer-workflows.md) lists each job.

The `Ground Control Phase E` workflow is private maintainer automation.
It runs only upstream, and contributors do not need it.
