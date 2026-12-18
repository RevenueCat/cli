# Contributing

Contributions are welcome! Here's how to get going.

## Setup

```bash
brew install mise
git clone https://github.com/RevenueCat/cli && cd cli
mise install          # installs Go and the pinned lint tools
go mod tidy
make install-hooks    # runs make check on commit and validates commit messages
make check            # verify everything passes clean
```

## Dev loop

```bash
go run ./cmd/rc --help
go run ./cmd/rc commands --schemas --json | jq  # all commands with schemas
go run ./cmd/rc schema customers grant --json   # one command
```

Build a local binary:

```bash
go build -o /tmp/rc ./cmd/rc
/tmp/rc --version
```

## API discovery and command coverage

`make gen` reads `docs/specs/openapi-cli.yaml` for both the Go client and
CLI command adapters, and builds the offline API catalog. Khepri's existing spec sync selects operations via
`cli_operations.txt`. To include a missing operation, add its ID there and
let the sync regenerate the CLI spec. The CLI's `codegen/bindings.txt` maps opted-in
operation IDs to existing Go service methods. For example,
`list-offerings Offerings.List` generates a typed list adapter. Use `custom`
for a list with handwritten filters, `filters` for generated cursor-list query flags,
or `error` for a delete method returning only an error. Request bodies with named properties
and opted-in filters get typed flag choices. A non-list query with required fields needs a
handwritten command. Optional expansions stay in the service. For a direct
action with no query, supply just its ID to select the matching generated
client method. Read services must use Get methods.
Run `make gen` and review the adapter diff. Commands still opt in separately.

Run `make api-coverage` after regeneration to see unmapped operations and
contract changes since HEAD. Use `make api-coverage BASE=origin/main` for
a branch comparison. The PR summary compares against the first parent of the
PR merge commit. The first run on a base without a catalog reports coverage
only. Later comparisons follow referenced schemas, including changes to
fields named `description` or `example`, and skip documentation-only edits. An unmapped operation is a review candidate.
A mapping means a command uses the operation, possibly inside a workflow.
It does not guarantee that every request variant or option is available.

Run `make api-quality` on either a spec change or a CLI change.
`make api-quality FORMAT=json` emits one row per synced operation. Shape
checks use the same field rules as the generator. `make test-spec` compiles
selected bindings and every other eligible direct action against the synced Go
client using a temporary build overlay. Lists and queries require service methods.
Handwritten request models in `oapi-codegen.yaml` stay custom.
A flat shape can still need handwritten validation, consent or orchestration.
A `partial` shape has optional inputs that the generator can't expose.
The `unsupportedInputs` list also covers unsupported cursor filters.
Use `Ignore()` for those inputs or handle the request in Go. A `custom` shape
requires a handwritten adapter. Findings are advisory in the CLI
PR summary. A missing default request example can still have named variants.
Review response codes without a body and numeric precision with the API owner.

### Register a binding

For a project-scoped cursor list, register a generated binding explicitly.
For example, `cmd := fromAPI(ListDiscountsBinding)` supplies project
resolution, cursor flags, typed fetching and JSON pagination. Set Cobra help
and examples on `cmd.Command`, then return `cmd.Command`. Use `cmd.SetRows` to format one
row per item, as in `newCustomerAliasesCmd`. For a custom empty state or a
renderer that can fail, set `cmd.Table` directly. The default human view
prints a count. `cmd.Browser` supplies a separate interactive table for
terminal users. Use `filteredList` for typed query values
and `cmd.WithPicker("list [id]", resolve)` for a picker. See `newCustomerEventsCmd` for a flag
override. These commands register their operation ID automatically.

For a supported operation in the synced spec, add its operation ID and service method to
`codegen/bindings.txt` and run `make gen`. Register
the binding explicitly, for example `apiRead("operation", GetProductStoreStateOperationBinding)`.
The CLI derives required flags,
dates, enum choices and positional IDs from the generated binding.
For writes, `apiCommand` takes an explicit consent policy. Deletes always
require a confirmation prompt. Add each gate to `consentGuardCases`.
See `chart_annotations.go` for help overrides and write policies.

### Choose which API fields become flags

Start with the flags a user needs for the task. A spec sync alone is no reason
to add a public flag. Keep existing names and help stable when migrating a
command. For example, the chart annotation list keeps both date flags.

```go
op := ListChartAnnotationsFlags{
    StartDate: Default().Help("first day (YYYY-MM-DD)"),
    EndDate:   Default().Help("last day (YYYY-MM-DD)"),
}.Binding()
list := fromAPI(op)
```

- `Default()` uses the API field name in kebab case and the spec description.
- `Rename("from")` changes the CLI spelling. The API still receives `start_date`.
- Chain `.Help("...")` on either choice to pin the help text.
- `Ignore()` skips an optional field. An unsupported optional field such
  as a nested object requires this choice. If the command needs to expose
  that object, build the request in Go. Unsupported required inputs still
  stop generation.
- `Custom(func(cmd *cobra.Command) { ... })` registers a Cobra flag during
  construction. Use the default name and expected flag type. Mark required
  flags with `cmd.MarkFlagRequired`.

Invalid choices fail during command construction. User input is validated at
execution time.

Suppose a spec sync adds two optional fields to `create-chart-annotation`,
`annotation_color` and `internal_source`. If the task is to let users pick
a color with `--color`, add these two lines to `CreateChartAnnotationFlags`.

```go
AnnotationColor: Rename("color").Help("Color to display"),
InternalSource:  Ignore(),
```

Only `--color` should appear as a new flag in `rc charts annotations create --help`
and `rc schema charts annotations create --json`. Check that `--color purple`
sends `"annotation_color":"purple"` and omitting the flag omits the field.

After `make gen`, `make lint` names missing choices. Go catches stale field
names. Run `go test ./internal/cli -run TestBoundCommand` to check flags and
routes. Choosing `Default()` everywhere and refreshing the snapshot can pass
both checks. Review the diff in `internal/cli/testdata/api_flags.golden`
and keep only intended changes.

### Choose flags for a handwritten workflow

Append `workflow` to the operation in `codegen/bindings.txt` and run `make gen`.
For example, `create-offering workflow` keeps the existing prompts and metadata
file parsing. Register the choices after defining the file flag.

```go
CreateOfferingFlags{
    LookupKey:   Default().Help("identifier apps use to fetch the Offering; unique, can't be changed (required)"),
    DisplayName: Default().Help("label shown in the dashboard; unique (required)"),
    Metadata:    Handwritten("metadata-file"),
}.Register(cmd)
```

`.Register(cmd)` adds generated flags and checks that named handwritten flags
exist. The command still reads the flags, validates input, prompts for missing
values and builds the request. Test the outgoing data, including omitted
flags. Use `Handwritten()` for values supplied in Go, such as positional IDs
or results of an earlier request. Use `Ignore()` for unused optional fields.
Required API fields cannot be ignored, even when Cobra can prompt for them.

For a service that already handles optional query parameters, keep the
method before `workflow`, as in `get-flow Flows.GetWithSteps workflow`.
Use `.Binding()` when the generated adapter can read and send the flags itself.

### When to use ordinary Go

Keep the binding DSL limited to selecting one API operation and choosing
its flags. Keep business rules, conditional behavior, value transformations
and multi-endpoint workflows in Go.

- **Use a callback** when the binding still fits. [Chart annotations](./internal/cli/chart_annotations.go)
  use `op.Validate` to check that the end date doesn't precede the start date.
- **Write a Cobra action** when the command needs to build a different
  request or coordinate multiple calls. [`rc offerings duplicate`](./internal/cli/offerings.go)
  translates `--no-paywall` into `include_paywall: false`. `Rename()` alone
  would send the opposite value.

### Pickers, rendering and handwritten workflows

For optional resource IDs, `bindOperation(...).WithPicker(...)` accepts a
picker that can resolve an omitted ID. Use a handwritten action for interactive forms. A typed `Render` callback controls the response.
See `entitlements.go` for a mix of bindings and handwritten actions. For deletes that return
`{ok, id}`, use `catalogDelete` with the resource picker and an optional
custom question. The default question includes the resolved ID.

Keep complex requests and workflows in ordinary Cobra commands. Record
their primary operation IDs on the command, e.g. `Annotations: withOperations(nil, "update-offering")`.
Pass any existing annotations in place of `nil` to preserve consent. Only stable,
non-interactive mappings count toward agent coverage. `experimentalCommands`
and `interactiveCommands` are reported separately. Tests check command paths and operation IDs. Add an HTTP fixture
test to verify the actual request and output.

## Running against the real API

Use env vars and an isolated config dir so dev runs don't touch your real profile:

```bash
export RC_API_KEY="sk_..."
export RC_PROJECT_ID="proj_..."
export RC_CONFIG_DIR="$(mktemp -d)"

go run ./cmd/rc projects list
go run ./cmd/rc customers show cus_abc
```

When done, run `unset RC_API_KEY RC_PROJECT_ID RC_CONFIG_DIR` and revoke the test key in the dashboard.

## Running tests

```bash
make test       # go test -race ./...
make cover      # coverage report
make check      # formatting check, vet, race tests and lint when installed
```

Tests use scrubbed fixtures from `internal/api/testdata/v2/` and need no API key.
If `TestFormScriptedIO_DrivesSelect` fails in a shell with `TERM=dumb`, run
`TERM=xterm-256color make check`. The prompt library uses a different input
mode for `dumb` terminals.

## Capturing new fixtures

When the API surface changes, capture and scrub new responses:

```bash
# 1. Capture with curl
fixtures=$(mktemp -d)
curl -fsS -H "Authorization: Bearer $RC_API_KEY" \
  "https://api.revenuecat.com/v2/projects/$RC_PROJECT_ID/offerings" \
  > "$fixtures/projects_PROJ_offerings.json"

# 2. Replace IDs, emails and IPs with deterministic fakes
go run ./internal/api/testdata/scrub -in "$fixtures" -out internal/api/testdata/v2

# 3. Review the scrubbed response for sensitive values before committing
git diff internal/api/testdata/v2/
git status --short internal/api/testdata/v2/
```

## Make targets

| Target | What it does |
|---|---|
| `make build` | `go build ./...` |
| `make test` | `go test -race ./...` |
| `make cover` | Coverage report |
| `make fmt` | `gofmt -w` |
| `make fmt-check` | Fails if anything's unformatted (CI parity) |
| `make vet` | `go vet` |
| `make lint` | Run golangci-lint, including the check for missing flag choices |
| `make check` | Check formatting, run vet and race tests, then lint if installed |
| `make gen` | Regenerate Go types, the API client, CLI bindings and the offline catalog |
| `make api-coverage` | Report unmapped operations and compare contracts with `BASE` (default `HEAD`) |
| `make test-spec` | Run the Python tests for generation, quality and coverage |
| `make api-quality` | Report spec documentation gaps and binding limitations |
| `make tidy` | `go mod tidy` |

## Cutting a release

Once CI passes on `main`, tag the release commit with the next [semantic version](https://semver.org)
prefixed by `v` and push that tag. The [release workflow](./.github/workflows/release.yml)
publishes binaries and checksums, updates the Homebrew tap and publishes the npm packages.

The workflow uses `HOMEBREW_TAP_GITHUB_TOKEN` for write access to
`RevenueCat/homebrew-tap` and requires `GOOGLE_OAUTH_CLIENT_ID` and
`GOOGLE_OAUTH_CLIENT_SECRET` for Google setup.

## Commit messages

This repo uses [Conventional Commits](https://www.conventionalcommits.org). The `commit-msg` hook enforces it automatically after `make install-hooks`.

```
<type>(<scope>): <description>

Types: feat  fix  docs  style  refactor  perf  test  chore  ci  build  revert
```

Examples:
```
feat(auth): add OAuth browser login
fix(charts): filter future cohort periods
docs: update README quick start
```

GoReleaser groups `feat`, `fix` and `perf` commits in the release notes. See the [changelog filters](./.goreleaser.yaml) for exclusions.

## Sending a PR

1. Check [AGENTS.md](./AGENTS.md) — it documents the architecture and conventions.
2. Check [docs/command-surface.md](./docs/command-surface.md) before adding or renaming a command.
3. Open an issue first if you're unsure whether something's in scope.
4. Make sure `make check` passes before pushing.
5. Use conventional commit messages — the hook will tell you if the format is wrong.
6. Open a PR with a clear description of what changed and why.

## Architecture overview

```
cmd/rc/          entry point
internal/
  api/           generated REST client and models, handwritten services
  apispec/       offline API catalog used by rc api
  cli/           user-intent commands — composes api/ calls into UX
  config/        profile + env layering (~/.config/revenuecat/*.json)
  output/        TTY pretty-print vs --json renderer
  tui/           interactive prompts (huh) and chart viewer (BubbleTea)
```

The key rule: **`internal/api/` knows nothing about the CLI. `internal/cli/` owns all UX.** See [AGENTS.md](./AGENTS.md) for the full conventions.
