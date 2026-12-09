# Repository Guidelines

## Project Structure

- `frontend/src/pages/` contains Next.js Pages Router routes. Components, utilities, and state live under `frontend/src/`. Static assets and locales live in `frontend/public/`.
- `backend/cmd/api/` is the Go API entry point. Features live in `backend/internal/` and PostgreSQL migrations in `backend/internal/migrations/sql/`.
- `packages/*` contains shared `@hc/*` npm workspaces such as schema, rendering engine, and SDK. Built-in template specs live in `scripts/templates/`. Read the relevant `docs/roadmap/` spec before working on an unshipped feature.

## Build, Test, and Development

Run commands from the repository root.

- `docker compose -f docker-compose.dev.yml up --build` starts PostgreSQL, the UI on port 3000, and the API on port 8005.
- For native development, use Node 24, Go 1.26, and PostgreSQL. Copy `.env.example` to `.env`, set `DATABASE_URL` and `JWT_SECRET`, then run `npm ci`, `npm run build:packages`, `npm run db:migrate`, and `npm run dev` in order. Rebuild packages after editing their source because the frontend imports their compiled output.
- `npm run lint` runs Go vet, frontend ESLint, and theme checks. `npm test` runs the package, frontend, and Go suites. `npm run build:dist` embeds the frontend in `dist/hycanvas`.

## Coding Style and Naming

Use strict TypeScript and match surrounding code, typically two-space indentation and PascalCase React component names. Format Go with `gofmt`. Keep `@hc/engine` framework-agnostic and use Tailwind for UI controls and panels. Preserve existing designs through additive schema changes and forward migrations. Keep secrets in the gitignored `.env`.

## Testing

Use Vitest for `*.test.ts` and frontend `*.test.tsx` files and Go's testing package for colocated `*_test.go` files. Run a focused suite with `npm test -w @hc/formula` or `(cd backend && go test ./internal/httpapi)`. Database integration tests require a configured test database and applied migrations.

## Public Repository Safety and Pre-Push Checks

This is a **public repository** that can be read by anybody.

- **Never publish private or downstream deployment instructions** in this repository (no private VPS/orchestrator topology, internal hostnames or domains, container/volume/project IDs, private rollout runbooks, or proprietary downstream product names/architecture). Keep generic container/Docker Hub documentation in `docs/`, and keep private deployment runbooks in the separate private repository.
- **Never commit passwords, tokens, API keys, JWT/OIDC secrets, database credentials, private keys, or `.env` files**, even in examples, logs, or docs. Use placeholders only.
- **Always check for problems before every `git push`**:
  1. Review all staged and unpushed changes (`git status`, `git diff`, and `git log -p origin/<branch>..HEAD`) for secrets, passwords, private deployment details, downstream product names, internal infrastructure references, or unintended files.
  2. Verify markdown links, formatting, and change-log entries are accurate.
  3. Run `npm run lint` and relevant test suites (plus `npm run build:dist` for build-affecting changes) and resolve any issues before pushing.

## Commits and Pull Requests

Follow recent Git subjects with a short area prefix and a concrete change, for example `Share dialog: keep the Create link and Invite rows inside the dialog`. Target `development`, explain what changed and why, link the issue, and complete the PR checklist. Run lint and tests, plus the dist build for build-affecting changes. Attach a PNG export of every page for new built-in templates. Sign the CLA when prompted.

## Change Logs

Commit each completed change request separately. Include `log/<timestamp>_<snake_case_commit_subject>.log` in the same commit. Use UTC timestamps such as `20261209T143000Z`. Summarize the changes and describe each modified file by repository-relative path. Stage the specific log with `git add -f -- <log-file>` because `*.log` is ignored.
