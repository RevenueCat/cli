# AGENTS.md

Instructions for AI coding assistants (Claude Code, Cursor, Aider, Codex, etc.)
working in this repository. Humans should read this too — it documents the
non-obvious conventions.

## Key documents

- **[docs/command-surface.md](./docs/command-surface.md)** — the full
  command tree, naming decisions, and build order. Read before adding,
  renaming, or removing a command. Update it *before* the code.
- **[docs/design-system.md](./docs/design-system.md)** — tokens, output and
  interaction primitives, guided-flow patterns, and the tests that enforce
  the boundaries. Read before writing any user-facing output.
- **README.md** — user-facing pitch + install + global flags.
- This file — agent + contributor conventions.

## What this project is

`rc` is the RevenueCat command line interface, written in Go. It wraps the
[RevenueCat v2 REST API](https://www.revenuecat.com/docs/api-v2) and is
designed to be driven equally well by humans and by LLM agents.

This is a standalone Go project. Don't try to "harmonize" it with other
codebases or conventions — its independence is the point.

## The one rule that matters: two layers, hard separation

```
internal/api/   ← typed REST client, 1:1 with API endpoints. NO CLI concepts.
internal/cli/   ← user-intent commands. Composes api/ calls into UX.
```

**The CLI shape is not the API shape.** `rc customers show` calls three
endpoints to build one composite view; the `api/` package never knows that
command exists.

Choose the user intent and command path first. Reuse the typed service
in `internal/api` when it exists. For simple operations, opt in through
`codegen/bindings.txt` and `make gen`. Use `fromAPI` for cursor lists,
`apiShow` for single reads and `catalogDelete` for confirmed deletes.
Override Cobra help, examples and rendering in the resource constructor.
The generator never registers commands or chooses their names.

**Keep the DSL small.** Use it to bind one API operation and choose its flags.
Keep business rules, conditionals, value transformations and multi-endpoint
workflows in ordinary Go. If a command needs any of these, use a Go callback
or a handwritten Cobra action instead of extending the DSL.

**Choose each generated flag deliberately.** Start with the flags the task
needs and preserve existing names and help. Set every field in `...Flags`
before calling `.Binding()` or `.Register(cmd)`. For a handwritten workflow,
bind typed variables with Cobra. Choose `Handwritten("flag-name")` for those
flags or `Ignore()` for unused optional inputs. Use `Handwritten()` only
when you can point to the Go code that supplies the value. Test the outgoing
request. Registration checks flag names only. Never fill in `Default()` just
to pass lint.
Use it when the generated name fits. Use `Ignore()` for new optional fields
outside the task. Flag any new required field that would break existing usage.
Check `--help`, `rc schema` and the `TestBoundCommandFlags` snapshot diff
against the intended changes. See [flag choices](./CONTRIBUTING.md#choose-which-api-fields-become-flags).

If you find yourself naming a command after the HTTP verb + path
(`rc post-customer-entitlement`), stop. The right name is the user's intent
(`rc customers grant`).

## Dual-mode contract (humans + agents)

Every command must support both:

| | Human (TTY) | Agent / script |
|---|---|---|
| Output | pretty default | `--json` (envelope: `{data, schema_version}`) |
| Missing input | `huh` prompt | error listing missing flags |
| Confirmations | inline prompt | required `--yes` |
| Errors | red + hint on stderr | `{error: {type, message, exit_code}, schema_version}` on stderr |

API errors can also include `http_status`, `request_id`, `doc_url` and `param`.

**Hard rules:**
- Every interactive prompt MUST also be a flag and SHOULD also be an env var.
- stdout is data. stderr is chatter (spinners, hints, success messages).
- Never auto-switch output mode based on pipe detection. `--json` is opt-in.
- Confirmations under `--no-input` or non-TTY must fail with a clear "pass
  `--yes`" message, never silently proceed.
- Exit codes are stable and documented in README. Don't invent new ones without
  updating the table and `runtime.go`'s `ExitCodeFor`.

## Adding a new command

1. Check [docs/command-surface.md](./docs/command-surface.md). If the command
   is already designed, follow it. If not, update that doc first and get
   alignment before writing code.
2. New commands appear in help by default. For an experimental command,
   set `annotationSurface: surfaceExperimental` in its Cobra annotations.
   Use `--all` to include it in help. `rc commands --schemas --json` marks
   it `"experimental": true` and excludes it from inferred capabilities.
3. If it asks consent, use `confirmOrAbort`, annotate it with
   `requiresConfirmation()` (or `requiresConfirmationWhen(reason)` for a
   conditional gate), and add a row to `consentGuardCases` in
   `internal/cli/destructive_guard_test.go`.
4. Test the command against an HTTP fixture. Check its request, JSON result,
   help and schema. For generated bindings, run the flag and route tests in
   [CONTRIBUTING.md](./CONTRIBUTING.md#choose-which-api-fields-become-flags).

## Adding a new resource

1. Check `rc api search` and `rc api describe <operation-id>` for the synced
   operation. Follow the [OpenAPI workflow](./CONTRIBUTING.md#api-discovery-and-command-coverage)
   if it is missing. Use the generated models and client in `internal/api`.
2. Reuse a service method or add one when needed. See
   [OfferingsService](./internal/api/offerings.go) for cursor pagination with
   `ListOptions`. Wire a new service into `Client` and `NewClient`.
3. Register the command under its parent in `internal/cli`. Register a new
   top-level resource in `root.go`.

## Don'ts

- Don't add comments that explain *what* the code does. Names should do that.
  Comments are for *why* (non-obvious constraint, surprising decision).
- Don't add error handling for scenarios that can't happen. Trust internal
  callers; validate at boundaries.
- Don't introduce premature abstractions. Three similar commands is fine; wait
  for the fourth before extracting.
- Don't add a dependency without checking if `stdlib` covers it.
- Don't auto-generate commands. `make gen` updates `internal/api/types_gen.go`,
  `internal/api/client_gen.go`, the opted-in bindings in `internal/cli/api_operations_gen.go`
  and the offline catalog in `internal/apispec/catalog.json.gz`. CI checks all four files.
- Don't put CLI concerns (flags, prompts, color) in `internal/api/`.
- Don't put HTTP concerns (URLs, headers, retries) in `internal/cli/`.

## Conventions

- **Module path**: `github.com/revenuecat/cli`
- **Go version**: `mise install` reads the version from `go.mod`.
- **Formatting**: `gofmt` / `go vet` clean. CI enforces.
- **Output style**: use the semantic helpers on the renderer — `Success` (result), `Info` (progress, dim `·`), `Warn`, `Error`, `Hint` (dimmed next-step guidance), `Title` (brand-red section bar), `Blank` (breathing room), `Notice` (blue-bar callout for trust/safety statements at the moment they matter — never dim these). Colors come from `internal/output/brand.go` and follow the terminal color standard: ANSI semantics carry meaning (green ok, amber warn, deep red errors — red text is danger, regardless of brand), RC violet is the single interaction accent (focus, selection, cursors), and brand red appears only at landmarks (section `Title` bars and card titles). Field labels and static text stay neutral. Voice: short, verb-first, say the outcome not the mechanism ("Saving to RevenueCat…" not "Uploading configuration to the v2 endpoint…"); next-step commands go in a `Hint`, not prose.
- **OpenAPI adapters**: `make gen` generates typed CLI adapters from `codegen/bindings.txt` and the synced CLI spec. Keep arguments, flag metadata and consent in `internal/cli`. Reuse existing service methods for requests and pagination. For a simple action with no query or existing service, use the operation ID alone. Command paths, interaction and multi-step workflows stay handwritten. See CONTRIBUTING.md.
- **Pagination**: every command that renders an API page takes `--limit`/`--cursor` via `addListFlags` and renders through `renderList`, which adds `pagination: {has_more, next_cursor}` to the `--json` envelope and the resume hint. Pickers fetch `Limit: api.MaxListLimit` (`pickerPage` degrades past it); correctness lookups (name→ID resolution, inspect/validate scans) use `All: true`. Never call generated `List*` methods from `internal/cli`, and never hand-roll limit/cursor flags. `TestListCommandsHavePaginationFlags` lists every page-rendering command.
- **Output snapshots**: human-mode output of representative commands is locked in `internal/cli/testdata/snapshots/*.golden` (TestOutputSnapshots). Any layout/copy change fails CI until regenerated with `UPDATE_SNAPSHOTS=1 go test ./internal/cli/ -run TestOutputSnapshots`; run `make preview` to render the goldens as SVGs in docs/previews/ and review them before committing both. Add a scenario when introducing a new output shape.
- **Guided commands** (multi-step, consequential flows — apple setup, signup, store sync): follow the five-phase pattern. (1) *State*: `Title("<Thing> — <name>")`, then one short `Lead` line saying what the flow does, then `Field(key, value, note)` lines showing what exists now — the note is a dim per-row annotation carrying the education ("validates App Store purchases"), so meaning sits next to each fact instead of in a paragraph nobody reads. (2) *Decisions*: per-item prompts under TTY (`tui.ConfirmDefault`; create defaults yes, replace defaults no); flags drive non-interactive runs. Every answered prompt is echoed with `Answer(key, value)` — forms erase themselves, so the receipt is the only durable record of what the user chose. (3) *Plan*: `Plan(steps)` — terse, state-aware, only what will happen this run; one privacy/impact `Hint` if needed, never repeated per step. Any branching choice (N options with side effects) goes through `decide(rt, title, presetFromFlag, choices)`, never a hand-rolled `tui.Select` — decide() owns the three modes (flag preset, TTY picker, `--no-input` error naming every flag) so a decision cannot ship reachable by humans but not agents. Entity pickers use `requireID`. Both are enforced by TestDesignSystemBoundaries.

(4) *Consent*: exactly one `tui.Confirm` ("<Verb> now?"). Prompt spacing is owned by the tui primitives (every form/confirm prints its own leading blank line) — never add manual blank lines before prompts. (5) *Execute + result*: `Info` per step start, `Success` per milestone, `RenderCard` for the outcome, `Hint` for next steps. Nothing mutates before phase 4. This pattern is for consequential flows (external accounts, store mutations, multi-resource setup) — simple single-entity creates stay promptless beyond their input form; a confirm on `rc offerings create` would be noise.
- **Errors**: return typed `*api.APIError` from the API layer. CLI layer maps to
  exit codes via `runtime.go:ExitCodeFor`. Use `errors.As`, never string match.
- **Context**: every API method takes `ctx context.Context` first. Pass
  `cmd.Context()` through.
- **Config**: lives in `~/.config/revenuecat/<profile>.json`. Env vars
  (`RC_API_KEY`, `RC_PROJECT_ID`, `RC_BASE_URL`, `RC_PROFILE`) override file.
  Flags override env. OAuth fields (`access_token`, `refresh_token`,
  `token_expires_at`) live alongside `api_key` in the same file; `BearerToken()`
  picks the right one. Tokens are silently refreshed by `Runtime.API()` when
  within 5 minutes of expiry.
- **Time**: preserve the API format. For example, `CustomerEvent.CreatedAt`
  uses Unix milliseconds. Convert it for display in the CLI.
- **No globals.** State flows through `cli.Runtime` on `cmd.Context()`.

## Local development

```bash
brew install mise            # only needed once
mise install                 # installs the pinned tools
go mod tidy
go run ./cmd/rc --help
go test ./...
go vet ./...
```

For LLM-driven exploration of the surface:

```bash
go run ./cmd/rc commands --schemas --json    # full tree with flags and examples
go run ./cmd/rc schema auth login --json    # one command
go run ./cmd/rc api list --unmapped --json  # operations without stable command coverage
```

## Release

See [Cutting a release](./CONTRIBUTING.md#cutting-a-release).

## Where things live

| Thing | File |
|---|---|
| Synced API operations | `docs/specs/openapi-cli.yaml` (synced from Khepri) |
| Typed service methods | `internal/api/<resource>.go` |
| Generated command bindings | Edit `codegen/bindings.txt` and run `make gen` |
| New command | `internal/cli/<resource>.go` (register in `root.go`) |
| New global flag | `internal/cli/root.go` (`Globals` struct + `pf.*Var` block) |
| Exit code mapping | `internal/cli/runtime.go:ExitCodeFor` |
| Output rendering | `internal/output/output.go` |
| Interactive prompts | use `internal/tui/prompt.go` (don't call `huh` directly) |
| Interactive chart TUI | `internal/tui/chartview.go` — BubbleTea model; inject data + fetchFn |
| OAuth token flow | `internal/api/oauth.go` — PKCE helpers, token exchange, refresh |
| Profile / config | `internal/config/config.go` |
| HTTP behavior (retry, timeout, headers) | `internal/api/client.go` only |
| Release / distribution | `.goreleaser.yaml`, `.github/workflows/release.yml` |

## When in doubt

Read `README.md` for the user-facing pitch, then re-read the "two layers" rule
at the top of this file. Most design questions resolve to "which layer does
this belong in?"
