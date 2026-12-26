# Laravel for Go Application

This is a full-stack Laravel for Go application with an Inertia + React + TypeScript + Tailwind frontend.

## Project Layout

- `bootstrap/app.go` — Application options (`bootstrap.Options()`), routes, middleware, database drivers, migrations, seeders, commands, schedule, listeners, jobs, and services.
- `routes/` — Route definitions (`web.go`, `api.go`, `channels.go`).
- `handlers/` — Request handler packages organized by resource.
- `models/` — Database models (and `CurrentUser`).
- `services/` — Application services built in `services.New` and accessed via `services.From(ctx)`.
- `commands/` — Console commands and scheduled tasks.
- `jobs/` — Queued jobs.
- `events/` & `listeners/` — Application events and listeners.
- `database/` — Migrations, seeders, and factories.
- `resources/js/pages/` — Inertia React page components.
- `tests/feature/` — Feature and direct component tests using `tests.New(t)`.

## Commands

- Run tests: `go test ./...` (filter by name, e.g. `go test ./tests/feature -run Posts`)
- Run app commands: `laravel <command>` (e.g. `laravel route:list`, `laravel list`, `laravel migrate`), or `go run . <command>` if the `laravel` CLI is not installed
- Vet Go: `go vet ./...`
- Format Go: `gofmt -w .`
- Typecheck frontend: `npm run types:check`
- Lint/format frontend: `npm run check` / `npm run check:fix`
- Build frontend assets: `npm run build` (or `npm run build:ssr` for SSR)

## Conventions

- Check the installed framework docs first. Never guess Laravel for Go APIs from Laravel PHP or other Go frameworks—use the `writing-laravel-go-apps` skill to locate and read the exact Markdown docs for the installed `go.laravel.com` version.
- Check sibling files before adding new code and match the application's existing patterns. Be disciplined about creating new folders—organize cleanly by domain, keep a model's authorization policy alongside the model (or in `policies/` if the project uses one), and group small sets of events or listeners together rather than splitting every type into its own file.
- Keep handlers lean and resource-oriented, using standard CRUD actions (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`). When an operation doesn't fit those verbs, create a focused sub-resource handler package rather than adding custom verb functions to an existing resource.
- Write expressive, direct, idiomatic Go. Favor clear domain names, short cohesive functions, and shallow structure over layers of indirection (no speculative repositories or abstract wrappers). Use comments sparingly—only for a non-obvious *why*, never to narrate what the code does.
- Keep tests straightforward and focused on app behavior. Write HTTP feature tests (`client.Get`, `client.Post`, etc.) with subsystem fakes (`queuetest.New`, `mailtest.New`, etc.), and test jobs, listeners, and scheduled logic directly in their own test files. Verify changes with real tests rather than throwaway scripts, and do not test framework behavior itself.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas:

- `writing-laravel-go-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Go style.
- `database-and-models` — Models, queries, relationships, forward-only migrations, schema builder, and factories.
- `validation-and-input` — Typed request bodies (`r.Validate`), query structs (`r.Query`), `validation.For` rules, and custom rules.
- `auth-and-authorization` — Session/request authentication, `models.CurrentUser`, `auth.Ability` policies, and permission checks.
- `queues-and-workflows` — Queued jobs, durable workflows, events, listeners, and scheduled tasks.
- `testing-laravel-go-apps` — Writing feature tests, database/factory/seeder setup, faking subsystems, and testing jobs and scheduled code directly.
- `inertia-frontend` — Building Inertia v3 + React + TypeScript pages, forms, shared props, and Vite Plus assets.
- `upgrading-laravel-go` — Upgrading `go.laravel.com` to the latest release and applying applicable changes from the bundled `docs/upgrade.md`.

## AI development and review

One continuing owner session handles implementation, debugging, tests and PR preparation. Check the branch, worktree, remote and open PRs first. Keep one writer per branch and preserve unrelated work.

| Task | Model or owner | Budget |
|---|---|---|
| Implementation and fixes | GPT-6.1 Terra, medium | One owner per repository |
| Independent small check, fixture or documentation task | Luna low or Terra low | Optional, one helper at a time |
| Independent review of a ready code PR | Manager assigns GPT-6.2 Sol, high | One read-only pass per PR |
| Final review, merge and verification | Manager | Documentation-only PRs go directly to Manager |

Select models explicitly. Use ordinary tools for deterministic checks. Skip helpers when direct work is cheaper. No Astra, recursive delegation, competing implementations, automatic upgrades or model calls from CI. If a helper is unavailable, continue on Terra. Report an unavailable reviewer to Manager. These are workflow instructions, not an enforced quota.

### From task to handoff

1. State one observable outcome, acceptance test, files in scope and stopping point. Reuse existing plans. Work on a short-lived branch from current main.
2. For behavior changes, demonstrate the failure first. Make the smallest change and run focused checks. After two unsuccessful attempts at the same blocker, send Manager the failure and a specific question. Avoid repeated full suites and unnecessary context.
3. Use synthetic or redistributable fixtures with documented provenance. Keep private research content, identifying paths, credentials and local binaries out of Git, model prompts and CI logs. Stage explicit paths and inspect the staged diff.
4. Run the applicable repository checks before handoff. Report actual commands, results and skipped checks. With authorization, push only the feature branch and open a focused PR. The implementing session cannot approve, merge, publish a release or push directly to main.
5. Send Manager the PR URL, base and head SHAs, scope, tests, CI link, remaining risks and requested decision. Use the authorized Manager thread when available. Otherwise leave the handoff in the session's final response. Avoid repeated polling.

For application changes, check review authorization, provenance, snapshot and screening integrity. Use isolated workspaces and stub external services. Run Go tests and vet, plus TypeScript, regression and browser checks for affected workflows.

### Decision

Manager checks the scope, head and CI before assigning the independent code review. Supply the diff, relevant contract and test evidence. Request a recommendation and reproducible findings with severity, file and line, impact and the smallest regression test. The reviewer cannot edit or publish.

Terra fixes confirmed issues on the same branch. Manager reviews the delta and fresh checks at the new head. Do not reuse stale approval or repeat the larger-model review. Escalate unresolved risks to Manager. For documentation-only changes, Manager reviews the diff and checks links.

Manager alone makes the final review and merge decision. Verify the exact PR head, required checks and unresolved findings before merging. Verify main afterwards and report the merge SHA and any failures. Consult Mouadh before changing product scope, licensing, public visibility or destructive data behavior.
