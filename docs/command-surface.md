# Command surface

The full `rc` command tree, design rationale, and build order. Source of truth
for what the CLI should look like. Verified against the real v2 API via
captured fixtures in `internal/api/testdata/v2/`. Update this file *before*
the code when adding/renaming a command.

## Design principles

1. **Resource grouping ≠ endpoint grouping.** Where multiple API resources are
   the same user concept, they collapse under one noun. The CLI tree reflects
   how humans think, not how the API is laid out.
2. **`/actions/foo` endpoints become verbs**, not subcommands of an `actions`
   group. `POST /customers/{id}/actions/grant_entitlement` → `rc customers grant`.
3. **Archive/unarchive collapses** to `archive` + `restore` (or one verb +
   flag) — don't expose REST's symmetry as user-facing symmetry when one verb
   is the common case.
4. **Cross-resource search is top-level**, not nested under a resource group.
5. **Tail / live commands are first-class** for the observability story.
6. **Implicit project context.** `--project-id` is global, defaults to the
   profile's project, so most commands take just a resource ID.
7. **Composite views are explicit.** `rc customers show` already gets active
   entitlements for free (embedded in API response).
8. **Don't invent verbs the API can't fulfill.** Verified against fixtures.
9. **Surface tiers scope who sees what, not who can run what.** Every command
   is one of two tiers (set via the `surface` annotation, enforced in
   `internal/cli/surface.go`):
   - **default** — shown in `rc --help`, in `rc commands`/`rc schema`, and runnable.
   - **experimental** (`surface: "experimental"` annotation) — hidden from `--help`
     until the feature ships (revealed by `rc --all` / `RC_SURFACE=full`), but
     still present in `rc commands` / `rc schema` marked `"experimental": true`
     so agents can detect it and choose to skip it. Still runnable.
   Hidden never means disabled — a skill naming an experimental command still works.
10. **Consent is discoverable before running.** Every command that asks
    through `confirmOrAbort` carries the `requires_confirmation` annotation,
    shown in `rc commands --json` / `rc schema` as `"requires_confirmation":
    true`. It means the command *may* stop at the consent gate: under
    `--no-input`, or `--json` without `--yes`, it refuses before acting. Get
    human approval, then re-run with `--yes`. Commands that ask only in some
    cases also carry `"requires_confirmation_reason"` saying when. The name is
    deliberately not "destructive": publishing and granting are gated too.
    `TestConfirmationAnnotationMatchesInventory` keeps the annotated set equal
    to the consent inventory in `destructive_guard_test.go`, and under
    `go test` `confirmOrAbort` fails any command that reaches it without the
    annotation.

## Verified API truths (from `internal/api/testdata/v2/`)

- **List envelope**: `{items: [...], next_page: string|null, object: "list", url: string}` — `next_page` is a full URL (Stripe-style), nullable when exhausted.
- **Error envelope**: `{type, message, doc_url, retryable, object: "error", param?: string}` — `parameter_error` includes a `param` field.
- **Object discriminator**: every object has an `object` field (`"project"`, `"app"`, `"customer"`, `"offering"`, `"package"`, `"product"`, `"paywall"`, `"customer.alias"`, `"audit_log"`, `"chart_data"`, `"overview_metric"`, `"chart_filter_option"`, `"error"`, `"list"`).
- **Timestamps**: **unix milliseconds** for most resources (`created_at`, `first_seen_at`, `expires_at`, etc.). **Unix seconds** on chart data (`start_date`, `end_date`, `cohort`). Audit logs include `*_iso8601` companion fields.
- **Pagination param**: `?limit=N&starting_after=<id>` (from the `next_page` URL).
- **Auth**: `Authorization: Bearer sk_...`.

## Pagination

Every command that renders an API page (`list` commands and sub-lists such as `customers aliases`, `entitlements products`, `subscriptions transactions`) takes the same two flags:

- `--limit N`: total items to return, 1–1000, default 100. The CLI fetches 100 per request until it has N. Outside 1–1000 is a usage error (exit 2), never clamped.
- `--cursor ID`: resume after this item ID. Pass the previous call's `next_cursor`.

`--json` output carries a top-level `pagination` object next to `data`, always present: `{"has_more": true, "next_cursor": "it_100"}`, or `{"has_more": false, "next_cursor": null}` when exhausted. `data` is the API page verbatim. Human output prints `More results — add --cursor <id> to continue` on stderr (the cursor is shell-quoted when needed). `rc audiences list` (the endpoint returns everything) and `rc ads rewards list` (at most 100 per project) are the lists without flags, but they still emit `pagination`. `rc apps list --all-projects` sweeps every project and takes neither flag.

## The 16 documented resources (sidebar order)

App · Audit Log · Charts & Metrics · Collaborator · Customer · Entitlement ·
Offering · Package · Product · Virtual Currency (product name: In-App Currency) · Purchase · Subscription ·
Invoice · Paywall · Integration · Project

## Charts: fixed enum from the spec

Valid `chart_name` values are the `chart_name` enum of `get-chart-data` in
`docs/specs/openapi-cli.yaml`, mirrored in `api.ValidChartNames` (a test keeps
them equal). That includes the ad charts (`ad_revenue`, `ad_impressions`, …).

CLI surface: `rc charts <name>` should validate against this enum and offer
shell completion. `rc charts list` is a static command that prints these
names; there's no list endpoint.

## API-backed commands

Opt in by operation ID and choose a command path explicitly. Flat request
fields become flags. Handwritten Cobra commands retain ownership of UX,
validation, consent, pickers and rendering. Write commands declare a consent
policy before they can run. Entitlement create, show, update and delete keep their existing forms,
picker, browser, and reward-aware confirmation. Catalog deletes preserve the
`{ok, id}` result. Existing offering, webhook, entitlement, subscription and purchase show
commands retain their interactive browsers. Package show always expands
the product. These commands keep the API's expand parameter private.
The CLI reports spec quality separately from endpoint coverage.

## API-backed lists

CLI code opts in to a generated, typed list operation. The command owns naming,
aliases, examples, pickers, filters and terminal rendering. Pagination, project
selection and JSON use the same helpers as handwritten commands. Each generated
input needs an explicit flag choice in the command constructor. Spec changes
must preserve existing flag names, help and requiredness unless the CLI change
is intentional. Generating a binding does not register
a command. Offering, entitlement, webhook and product lists still open
their interactive tables under a TTY. Related lists retain ID pickers.
Flow, ad unit and integration filters retain their existing flag names and
repeat behavior. The combined `packages list` workflow remains handwritten.

Both `rc schema` and `rc commands --schemas` mark flags required by Cobra
with `required: true`. Optional flags omit the field.

## The tree

```
# Onboarding entry points (the two scoped npx surfaces)
rc setup                                                 # one-shot agent-driven bootstrap; featured in --help/home/README, runs non-interactively for the prompt
rc setup google [app-id]                                 # experimental (hidden from --help until the Google OAuth consent screen is verified): local Google sign-in, bootstrap the Play service-account credential, grant package-scoped access, upload to RC
rc setup apple [app-id]                                  # interactive: App Store Connect sign-in + 2FA, create/upload IAP & ASC keys, vendor number (rc apps apple setup is a hidden alias)
rc                                                       # bare rc -> getting-started help; --all reveals experimental commands

# Auth / meta
rc auth login                                            # browser OAuth or API key; offers MCP-token import on npx runs; rc login is a hidden alias
rc auth signup                                           # browserless signup; create/generate password; optional macOS Keychain save; returns agent next steps
rc auth logout                                           # clears credentials from profile
rc auth status                                           # show auth state plus cached account identity; auth whoami and root rc whoami are aliases
rc commands                                              # agent discovery (tree)
rc schema <cmd>                                          # agent discovery (flags)
rc skills install                                        # install the core skills globally for RC-supported agents without a picker; --agent overrides
rc skills prompts                                        # show copy-ready starter prompts; --json returns prompts for agent UIs
rc open [section] [id]                                   # open the dashboard deep-linked to the active project (uses existing browser session)
rc version
rc update [--check] [--yes] [--json]                      # check the current install channel; upgrade Homebrew or global npm with consent
rc completion <shell>

# API v2
# Search matches all words, including words in mapped command names. Quotes and the leading `rc` are optional.
# --unmapped includes experimental and interactive-only operations.
rc api <method> <path> [--body <json|@file|@->]          # raw request, including paths outside the bundled spec
rc api list [--tag <tag>] [--unmapped]                  # offline operation index and command mappings
rc api search <term...>                                 # search operation IDs, paths, tags, summaries and CLI commands
rc api describe <operation-id>                          # parameters, permissions, request and response models
rc api models                                           # offline component schema index
rc api model <name>                                     # full OpenAPI component schema
rc api example <operation-id> [--variant <name>]        # JSON request example or named request variant

# Project / workspace
rc projects                                              # alias: list
rc projects list
rc projects show [id]
rc projects create                                      # create a project; --use saves it as active
rc projects use <id>                                     # switch profile default (interactive picker if no arg)
rc browse                                                # interactive project hub TUI (customers, offerings, apps, ...)

# Profiles (workspace switching)
rc profiles list                                         # list configured profiles (API key + default project + base URL)
rc profiles show [name]                                  # show the resolved active or named profile
rc profiles use <name>                                   # switch the active profile
rc profiles delete <name>                                # remove a profile

# Apps (per-project)
rc apps list [--bundle-id <id>] [--package-name <name>] [--all-projects]   # --all-projects + a filter: locate an app org-wide by store identifier
rc apps show <id>
rc apps create
rc apps update <id>
rc apps delete <id>
rc apps keys <app-id>                                    # typed public SDK keys for app integration
rc apps storekit-config <app-id>                         # store_kit_config; optionally writes .storekit JSON
rc apps server-notifications [app-id] --environment sandbox|production [--overwrite]   # point Apple server notifications at RevenueCat; --overwrite requires confirmation
rc apps apple check [app-id]                             # validate Apple login, 2FA, team, and key access (read-only)
rc apps apple setup [app-id]                             # hidden alias of rc setup apple (kept for back-compat)

# Customers — busiest noun
rc customers show [id]                                    # embeds active_entitlements
rc customers list [--search <email-or-id>]
rc customers blocked                                     # all blocked App User IDs in the project
rc customers block <id>                                  # permanently deletes an existing customer and prevents recreation, requires confirmation
rc customers unblock <id>                                # creates a customer if missing, cannot recover deleted data, requires confirmation
rc customers events <id> [--sandbox]                     # production event history by default, --json includes event bodies
rc customers aliases <id>
rc customers attributes <id>                              # GET all subscriber attributes
rc customers set-attribute <id> <key> <value>            # set a single subscriber attribute
rc customers grant <id> <entitlement> [--duration ...]
rc customers revoke <id> <entitlement>
rc customers transfer <from> --to <id>
rc customers override-offering <id> --offering <id>
rc customers clear-override <id>
rc customers restore-google <id> --order-id <id>
rc customers simulate-purchase                            # Test Store only; --app-id/--product/--app-user-id + confirmation/--yes
rc customers balances <id>                                # per-customer In-App Currency balances (virtual_currencies endpoint); wallet is kept as an alias
rc customers ads <id> [--sandbox]                         # composite: lifetime ad stats + latest 20 ad reward grants + currency ad rewards in the latest 100 events (stats and currency: production unless --sandbox); a section that fails says why (<section>_error in --json)

# Audiences (saved customer segments used by targeting and experiments)
# Preview and create accept the same JSON. Preview ignores the name.
# {"name":"Germany","rules":{"groups":[{"conditions":[{"field":"country","operator":"is","value":"DE"}]}]}}
rc audiences list
rc audiences filters <field>...                          # option IDs for fields such as mediaSource or customAttribute:plan
rc audiences preview --config <path|-> [--sort-by <field>] [--sort-direction asc|desc]  # stats and a customer sample for unsaved rules
rc audiences create --config <path|->                    # name and rules
rc audiences update [id] --config <path|-> [--yes]       # name or replacement rules, confirms
rc audiences show [id] [--stats] [--sample] [--usage]     # membership rules; flags expand size/revenue, a customer sample, and what uses it

# Entitlements (project catalog)
rc entitlements list
rc entitlements show <id>
rc entitlements create
rc entitlements update <id>
rc entitlements delete <id>                               # the confirmation names the ad rewards deleted with it
rc entitlements archive <id>
rc entitlements restore <id>
rc entitlements products <id>
rc entitlements attach <id> <product-id> [...]
rc entitlements detach <id> <product-id> [...]

# In-App Currency catalog (customer balances are under rc customers balances)
rc virtual-currencies list [--limit N] [--cursor CODE]
rc virtual-currencies show [code]
rc virtual-currencies create --config <file|->             # code, name, optional description and product_grants
rc virtual-currencies update [code] --config <file|-> [--yes]
# Replacing product_grants resets custom schedules. Use [] or null to remove all grants.
rc virtual-currencies archive [code] [--yes]
rc virtual-currencies restore [code] [--yes]
rc virtual-currencies delete [code] [--yes]                # permanent, only unused currencies can be deleted

# Offerings + packages
rc offerings list
rc offerings show <id>
rc offerings verify [id]                                 # graph: packages → products/prices → entitlements + paywall state
rc offerings preview [app-id]                           # SDK-eye v1 offerings response; --app-user-id/--public-api-key
rc offerings create [--metadata-file <path|->]
rc offerings duplicate <id>                              # server-side copy: packages, plus the paywall draft or the whole default Flow; --no-paywall for packages only
rc offerings update <id> [--metadata-file <path|->]      # replaces metadata, {} clears it
rc offerings set-current <id>                            # make this the SDK's current offering; confirmation/--yes
rc offerings delete <id>
rc offerings archive <id>
rc offerings restore <id>
rc offerings packages <offering-id>                      # nested resource
rc packages show <package-id>
rc packages create <offering-id> [--position N]          # 1 is first, omit to append
rc packages update <package-id> [--position N]           # 1 is first, omit to keep current position
rc packages delete <package-id>
rc packages products <package-id>                       # list attached products and eligibility criteria
rc packages attach <package-id> <product-id> [...] [--eligibility <product-id>=<criterion> ...]
# Repeat --eligibility for SDK-specific products. Each unspecified product defaults to all.
# Example: rc packages attach pkg_x prod_old prod_new --eligibility prod_old=google_sdk_lt_6 --eligibility prod_new=google_sdk_ge_6
rc packages detach <package-id> <product-id> [...]

# Products
rc products list
rc products show <id>
rc products create                                        # --title supports required Test Store product titles
rc products update <id>
rc products delete <id>
rc products archive <id>
rc products restore <id>
rc products push <id>                                    # push to store
rc products prices [product-id]                         # list Test Store / Web Billing prices
rc products prices set [product-id] --price USD=9.99    # idempotently create or update Test Store prices
rc products store sync [app-id]                          # human flow: input → plan → review → confirm → apply
rc products store plan [app-id]                          # persist desired state + diff on the backend; accepts --file <path|->
rc products store list                                   # list persisted store plans
rc products store show <plan-id>                         # inspect the exact persisted plan from any process
rc products store apply <plan-id>                        # apply that same reviewed plan; requires confirmation/--yes
rc products store discard <plan-id>                      # discard without applying; requires confirmation/--yes
rc products store screenshot <product-id>                # attach an App Review screenshot through a store plan; requires confirmation/--yes
rc products store operation <product-id> <operation-id>  # async operation status

# Checkpoints (points in the app where Checkpoint rules choose which Flow to show)
rc checkpoints list                                      # experimental (hidden from --help until Checkpoint rules roll out)
rc checkpoints create --identifier <identifier>          # register a checkpoint before the SDK encounters it; does not attach or activate a Flow
rc checkpoints reorder [checkpoint-id] --rule-ids <id,...>  # set the evaluation order (first match wins); must list every assigned rule exactly once; shows both orders; confirmation/--yes

# Flows (paywalls, web funnels, and multi-step experiences)
rc flows list [--type paywall|web-funnel|general] [--exclude-type ...]   # repeatable; shows type and publish state
rc flows show [id]                                      # editable draft, including steps and screen content (GET /flows/{id}?expand=steps)
rc flows export [id] --output <path>                     # save an update request containing the current revision and all steps
rc flows update [id] --config <path|->                   # save the exported JSON or a partial update; only deleted_step_ids removes steps (PATCH /flows/{id})
rc flows create --config <path|->                       # create an unpublished paywall, web-funnel or general flow (type is required); a paywall flow needs single_step_fallback_id to publish
rc flows duplicate [id] [--name <name>] # create an unpublished copy of the draft
rc flows validate [id] [--revision <revision>]           # return saved-draft validation issues
rc flows publish [id] [--revision <revision>]            # publish the saved draft and show any step warnings; a stale --revision publishes nothing; confirmation/--yes
rc flows unpublish [id]                                   # take a published Flow offline, keeping the draft; refused while a Checkpoint rule or experiment uses it; confirmation/--yes
rc flows discard-draft [id] [--revision <revision>]       # put the draft's steps and screens back to the published ones; can't be undone; name, metadata, custom parameters and max width are not reverted; confirmation/--yes
rc flows versions list [flow-id]                          # saved versions, newest first; each publish saves one named Published
rc flows versions save [flow-id] --name <name>            # save the current draft as a named version
rc flows versions restore [flow-id] [version-id] [--revision <revision>]  # overwrite the draft with a saved version, without a backup; screens change for customers at the next publish, but a published Flow's name, metadata and max width can change right away; confirmation/--yes
rc flows delete [id] [--force]                            # permanently delete a Flow; a published Flow refuses without --force; refused while a Checkpoint rule or experiment uses it; confirmation/--yes
rc flows attach [flow-id] [offering-id] [--step-id <id>]  # set the Offering on the draft's fallback or named screen; claimed if free, otherwise referenced; applies on publish; a published paywall Flow must be unpublished first
rc flows detach [flow-id] [--step-id <id>]               # remove that screen's Offering; a published Flow must be unpublished first
rc flows edit <flow-id> --prompt [--step-ids <id,...>]  # AI-edit a flow's draft; one editor session per flow in the CLI data dir; --step-ids scopes one run to those screens (default: whole flow, same session)
# Experiments — development v2 endpoints, normal discoverable CLI surface
rc experiments list [--status <status>]
rc experiments show <id> [--iteration <iteration-id>]  # human detail view shows variants, targeting, placements, and chronological timeline
rc experiments results <id> [--iteration <iteration-id>] [--platform <p>] [--country <code>] [--exposure-status exposed|not_exposed] [--currency <code>]  # human totals and decision signals; unknown platforms warn before passing through
rc experiments iterations <id> [--limit <n>] [--cursor <id>]  # newest first: number, ID, dates, and changes from the previous iteration
# Enrollment is 1–100 in the development API and backend validator; the dashboard guide currently says 10% minimum.
rc experiments create (--name <name> --control <offering-id> --treatment <offering-id> --enrollment <percent> --primary-metric <metric> | --config <json-file>)
rc experiments duplicate <id> [--name <name>] [--audience-id <id>] [--primary-metric <metric>] # copy configuration into a new draft; never copies results or status
rc experiments update <id> --config <json-file>         # partial update; file or - for stdin
rc experiments delete <id>                              # draft only; confirmation/--yes
rc experiments start <id>                               # approval gate: confirmation/--yes; shows current configuration first
rc experiments pause <id>                              # pauses enrollment; configuration review + confirmation/--yes
rc experiments resume <id>                             # resumes enrollment; configuration review + confirmation/--yes
rc experiments stop <id>                                # permanent; confirmation/--yes

# Targeting rules — development v2 endpoints
rc targeting list [--state <state>]
rc targeting show <id>                                 # human detail view shows audience, placements, schedule, and checkpoints
rc targeting create (--name <name> --offering <offering-id> [--state inactive|active] | --config <json-file>)  # initially inactive
rc targeting duplicate [id] [--name <name>]             # copy an Offering or checkpoint rule; a scheduled rule requires confirmation/--yes
rc targeting update <id> --config <json-file>           # partial update of an Offering or checkpoint rule
rc targeting delete <id> [--force]                      # active or scheduled rules require --force; confirmation/--yes

Legacy Offering rules use `state: "active"` with a future `schedule.start_date` to
start serving later. The API reports their state as `active` before that date,
but targeting skips them until the scheduled window. The `scheduled` state is
only for checkpoint rules. Checkpoint updates accept state, display_name,
audience_id, audience_rules, flow_id, checkpoints (1 to 50), schedule,
frequency_cap, and discard_draft. A Dashboard draft that conflicts with an update
makes the API refuse it, unless `discard_draft` is true, which discards the whole
draft. Updates to active or scheduled rules, transitions into those states, and
updates with `discard_draft` require confirmation/--yes. Checkpoint updates
cannot clear audience_id or set Offering fields or position.

An Offering rule targets a saved audience (`audience_id`), custom filters
(`audience_rules`), or legacy `conditions`, and a config sends only one of them.
On update, `audience_rules` replaces the current audience or conditions.
`{"groups": []}` means every customer. A checkpoint rule needs either
`audience_id` or `audience_rules`, takes no `conditions`, and can also filter on
custom variables (`customVariable:<key>`). The API returns a hidden `audience_id`
next to `audience_rules`. The human view shows the filters as `custom rules`
and leaves that ID out, because the user cannot look it up. `--json` keeps both.

`frequency_cap` limits how often a checkpoint rule delivers its Flow. It holds
exactly one cap: `period` (`max` per rolling `window_seconds`, a multiple of
60), `session` (`max` per app session), or `ever` (`max` since install). Only
`period` takes `window_seconds`. On update, null clears the cap.

`duplicate` copies the Offering, audience, schedule, and placements of an
Offering rule, or the checkpoints, frequency cap, and audience of a checkpoint
rule. A checkpoint copy goes last at each checkpoint and serves the same Flow. If
that Flow only serves an Offering, the copy gets its own published Flow instead.
The API refuses a rule with an experiment between Flows.

The copy is inactive, also when the source is active. Only the copy of a
checkpoint rule that is scheduled to start later is scheduled too, for the same
dates, so duplicating a scheduled rule requires confirmation/--yes. The default
name is `<source name> (copy)`.

# Subscriptions
rc subscriptions show <id>
rc subscriptions cancel <id>                             # Web Billing only
rc subscriptions extend <id> --days <n>
rc subscriptions refund <id>                             # Web Billing only
rc subscriptions transactions <id>
rc subscriptions entitlements <id>
rc subscriptions management-url <id>

# Purchases
rc purchases show <id>
rc purchases entitlements <id>
rc purchases refund <id>                                 # Web Billing only

# Invoices
rc invoices show <id>
rc invoices for <customer-id>                            # list a customer's invoices

# Customer Center (one configuration document per project)
rc customer-center show [--locale <l>...]               # the configuration; strings in the default locale unless --locale lists others
rc customer-center update --config <path|->             # send changed sections; each replaces the stored one, strings merge by key and locale; fields rc doesn't know are rejected; confirmation/--yes

# UI config (fonts, presets and custom variables; one document per project)
rc ui-config show                                       # the configuration
rc ui-config update --config <path|->                   # send changed sections; each replaces the whole stored one, so entries left out are removed; confirmation/--yes

# Media Assets
rc media-assets list                                    # list images in the project Media Gallery
rc media-assets upload <file>                            # upload an image (jpg/png/webp/avif/heic/heif, ≤2 MiB) to the project Media Gallery

# Integrations (experimental)
rc integrations list [--vendor <vendor>]
rc integrations show <id>                               # app scope, status, settings and events returned by the API
rc integrations create --config <path|->                # vendor and settings, active by default
rc integrations update <id> --config <path|->           # vendor and changed fields only
rc integrations delete <id>
# Confirm all three writes or pass --yes. Use stdin for local credentials.
# Dashboard links support initial secret setup on disabled integrations and OAuth connection or reconnection.
rc integrations deliveries list <id> [--status <status>] [--event-id <uuid>] [--template <name>] [--start-date <date>] [--end-date <date>]
rc integrations deliveries show <id> <event-id> [--include-response-body]  # vendor replies may contain sensitive data
rc integrations vendors list
rc integrations vendors show <vendor>                   # settings schema for this project

# Fonts
rc fonts list                                            # list fonts uploaded to the project
rc fonts upload <file>                                   # upload a font (ttf/otf, ≤5 MiB) to the project for use in Flows

# Web Billing discounts (agent surface)
rc discounts list
rc discounts show [discount-id]
rc discounts create --config <file|->                  # percentage or fixed amount
rc discounts update [discount-id] --config <file|-> [--yes]
rc discounts enable [discount-id] [--yes]
rc discounts disable [discount-id] [--yes]
rc discounts codes list [discount-id]
rc discounts codes create [discount-id] (--code <value> ... | --config <file|->) [--yes]
rc discounts codes delete <discount-id> <code> [--yes]

# Webhooks (under /integrations/webhooks)
rc webhooks list
rc webhooks show <id>
rc webhooks create --name <name> --url <url> [--app-id <id>] [--environment sandbox|production] [--event-type <type>|recommended] [--status active|disabled]
rc webhooks update <id> [--name <name>] [--url <url>] [--app-id <id>|all] [--environment sandbox|production|all] [--event-type <type>|recommended] [--status active|disabled]
# Repeat --event-type to replace the event list. Use recommended for the default set, which excludes experiment events.
# On update, omit a filter to preserve it. Use all to clear the app or environment filter.
# Changing status asks for confirmation (--yes in scripts). Disabled webhooks skip events without replay.
rc webhooks delete <id>

# Charts & metrics
rc metrics                                               # overview (project-wide KPIs)
rc charts list                                           # static enum, prints the chart names
rc charts show <name> [--filter k=v --segment ...]      # interactive TUI in TTY; --json for raw data
rc charts options <name>                                # GET /charts/{name}/options
rc charts export <chart-name> [--config <path|->] --yes # experimental, queue a subscriber CSV and email the link to the authenticated developer or, for project credentials, the project owner
rc charts export-status <chart-name> <export-id> [--wait <duration>] [--show-url] # experimental, poll the job and optionally reveal its private download URL
rc charts annotations list [--start-date YYYY-MM-DD] [--end-date YYYY-MM-DD]
rc charts annotations create --description <text> --start-date YYYY-MM-DD [--end-date YYYY-MM-DD]
rc charts annotations update <id> --description <text> --start-date YYYY-MM-DD [--end-date YYYY-MM-DD]  # replaces all fields
rc charts annotations delete <id> [--yes]

# Ads (RevenueCat Ads: ad tracking and rewarded ads)
rc ads status                                            # composite: ad setup per app, AdMob connection + SSV callback URL, integration warnings, latest 10 sandbox events; a section that fails says why (<section>_error in --json); rc open ads opens the dashboard page
rc ads units list [--name <text>] [--ad-format <f>]... [--mediator admob]   # ad units from the connected mediation platform; --name matches part of the name, ignoring case
rc ads units refresh                                     # sync ad units from AdMob now; the API says when AdMob isn't connected
rc ads rewards list                                      # entitlement and in-app currency ad rewards in one table; a project has at most 100, so no pagination
rc ads rewards show [id]                                 # one ad reward; the ID prefix (adrwent / adrwvc) picks the kind
rc ads rewards create --ad-unit <id> (--entitlement <id> --duration 1h | --currency <code> --amount <n>)   # pickers for a missing ad unit, entitlement or currency in a TTY
rc ads rewards update <id> [--entitlement --duration | --currency --amount]   # only the passed flags change; confirms (customers get the new reward right away)
rc ads rewards delete <id>                               # confirms

# Cross-resource
rc audit [--start-date YYYY-MM-DD] [--end-date YYYY-MM-DD]  # inclusive, paginated
rc collaborators list                                    # people with access, the owner included; an invitation not yet accepted shows as pending
rc collaborators invite --email <email> --role <role>    # emails an invitation; confirms; a pending address gets it again and keeps its role, and the output says so if you asked for another
rc collaborators update [id] --role <role>               # also works on a pending invitation; confirms, naming the person; your own role is refused
rc collaborators remove [id]                             # ends access or cancels a pending invitation; confirms, naming the person
```

Experiment results accept both the legacy labels (`Control`, `Treatment`,
`TreatmentC`, `TreatmentD`) and the planned keys (`a`, `b`, `c`, `d`) in
`sections[].values[].variant` and `statistics[].variants[].name`. Human output
uses `control_variant` to identify the control, defaulting to `a` when that
field is absent in legacy responses. JSON preserves variant values as
returned by the API and includes `control_variant` when provided. This is CLI
compatibility support; the API rollout and support for older CLI releases are
separate decisions.

Human result tables discover variant keys from total-segment values rather than
assuming a fixed A–D set. Keys are opaque and retain their case. The control
column comes first; other columns sort lexicographically by key for a stable
presentation. This is display order, not experiment iteration order. Labels
include the key (`CONTROL (a)`, `VARIANT b`), so a key has no implied role beyond
`control_variant`. The legacy label mapping remains only for compatibility.

`rc experiments list`, `show`, and the lifecycle reviews read the experiment's
`variants` list, not `offering_a` to `offering_d`, so they show every variant
key. The control comes from `is_control`. Labels follow the results tables
(`Control (a)`, `Variant b`). In `list`, the variant columns are the union of the
page's non-control keys, sorted for display; keys of different experiments are
unrelated. Placements come from each variant's `placements`, with every variant
in each line. The fallback offering shows last, as `All other cases` like the
dashboard. An empty offering shows `No offering`: the SDK returns no offering
there.

`show` and the lifecycle reviews show the audience that enrollment uses. When
the experiment has a `pinned_audience` (a copy of the audience taken when
enrollment started), they show its name, its rules (one line per OR'd group),
the date it was pinned as `Version` (like the dashboard), and the saved
`audience_id`. Custom rules have a null name: they show as `custom rules`, and
their `audience_id` is a hidden audience, so it is not shown. A saved audience
with a blank name (from before names were required) shows as
`unnamed saved audience` with its `audience_id`. Without a pinned audience,
an experiment with `audience_rules` shows as `custom rules` with its rules.
In all other cases they show the `audience_id`, the targeting conditions, or
`All eligible customers`.

The API returns the current iteration of an experiment by default: its
variants, audience, enrollment and placements, and an `iteration` object
(`id`, `iteration_number`, `started_at`, `ended_at`, `is_current`). Experiment
results also include the `iteration` that they cover. JSON output keeps
`iteration` as the API returns it. Human output shows it when it is not `null`
(`null` before the experiment starts, or when the experiment has no
iterations): `show` has an `Iteration` section with the number, ID and dates,
`results` has an `Iteration` field, `list` has an `ITERATION` column with the
number (empty for a draft, `—` for a started experiment without iterations),
and the lifecycle reviews have an `Iteration` line. When the current iteration
number is more than 1, `results` adds a hint that each iteration has its own
results, and `show` a hint that each iteration has its own variants, audience
and results. Both hints name `rc experiments iterations <id>`. For an earlier
iteration, they instead say that the results (or the variants, audience,
enrollment and placements) are from that iteration, and that removing
`--iteration` shows the current one.

`show` and `results` take `--iteration <iteration-id>` to select an earlier
iteration (the API's `iteration_id`). It takes the ID only, not the iteration
number, so the CLI never needs an extra call to resolve it. For an earlier
iteration, `show` shows that iteration's variants, audience, enrollment and
placements; status, metrics, timeline and conflicts stay the experiment's. Write
commands (`update`, the lifecycle commands, `duplicate`) have no
`--iteration`: they always act on the current iteration, like the dashboard.

`rc experiments iterations <id>` lists an experiment's iterations newest first,
one page at a time like `list`. Each row shows the number (`2 (current)`), the
ID to pass to `--iteration`, the start and end dates, and the changes from the
previous iteration: variants added or removed (`added e (ofrng_x)`,
`removed c (ofrng_c)`), and a changed audience
(`audience: All eligible customers → US users`). A pinned audience with a null
name is custom rules and shows as `custom rules`. A saved audience with a blank
name (from before names were required) shows as `unnamed saved audience`. No
audience shows as `All eligible customers`. When the audience keeps its name
but its rules change, the change shows as `audience: US users (rules changed)`. Iteration 1 has no changes (`—`). A later
iteration always starts with a change, so a later iteration without changes
shows `unknown`: the API could not compare its setup with the previous one.
An experiment without iterations has an empty list; human output says "This
experiment has no iterations." `--iteration` on such an experiment, or with an
unknown ID, is the API's not-found error ("Experiment not found" or
"Experiment iteration not found"). Both have the same error type, so the hint
covers both: check the experiment ID with `rc experiments list`, then list its
iteration IDs with `rc experiments iterations <id>`.

## What's intentionally NOT here

- **No `update` on `projects`** — API doesn't expose it. Paywall draft update is
  deferred because its component schema needs a purpose-built editing UX.
- **No plugin system.** YAGNI; oclif model is a Node bet, not a Go one.
- **No `--account` flag.** Account is implicit in the API key.
- **No bulk-import** until there's a concrete ask.

## Build order

1. **`projects`** (list, show, use, create) — create is required for zero-to-project setup.
2. **`customers`** ✅ — list, composite show, grant, revoke, aliases, attributes (+ set-attribute), transfer, override-offering, clear-override, restore-google, balances.
3. **Catalog CRUD** ✅ — entitlements (+ archive/restore/products/attach/detach), offerings (+ archive/restore), products (+ update/archive/restore/push), packages (show/create/update/delete/products/attach/detach). No `crud` helper extracted — readable enough inline.
4. **Support toolkit**: `subscriptions` ✅ (show/transactions/entitlements/management-url/cancel/extend/refund), `purchases` ✅, `invoices` ✅, `customers balances` ✅.
5. **Long tail**: `webhooks` ✅ (under `/integrations/webhooks`), `paywalls` (removed in favor of `flows`).
6. **Cross-resource utilities**: `metrics` ✅, `charts list/show/options` ✅ (with client-side enum validation + shell completion), `audit` ✅.
7. **Apps** ✅ — list/show/create/update/delete/keys/storekit-config.
8. **Product store-state sync** — `products store sync` is the one-process
   human flow: gather desired state in memory (interactive input, a file, or
   stdin), create a server-side plan, review its diffs and warnings, then apply
   only after confirmation. Agents use the explicit `plan` → `show` → `apply`
   lifecycle so a later CLI process applies the exact backend-persisted plan ID
   it reviewed; `discard` abandons it. `--file - --input-format csv|json` avoids
   any filesystem requirement. A future `.revenuecat` workspace may provide
   optional defaults, but is never a prerequisite and desired state is never
   stored globally. These commands are in the default surface. Let the API
   decide whether the active credential can use them; an API-key feature-gate
   rejection gets a targeted hint only after the request fails.
9. **Apple credential setup** — `apps apple check` validates App Store
   Connect login, trusted-device/SMS 2FA, team selection, and read-only key
   access. `apps apple setup` shows the app's current configuration, asks per
   key before creating or replacing (never silently), can create a missing App
   Store Connect app record (Developer Portal bundle ID + ASC app, like
   fastlane produce), fetches the sales-report vendor number from the Apple
   session with confirmation before setting it, and uploads everything through
   the public v2 app update endpoint. Both commands are marked
   `requires_human` in `rc schema`/`rc commands` because Apple sign-in needs a
   person with 2FA. Small Business Program dates remain out of scope because
   the public RevenueCat v2 app update schema does not expose them.

## Process

- Update this file before writing code for a new command. If a verb doesn't
  fit cleanly, the design is what needs revisiting first.
