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

## Commits and Pull Requests

Follow recent Git subjects with a short area prefix and a concrete change, for example `Share dialog: keep the Create link and Invite rows inside the dialog`. Target `development`, explain what changed and why, link the issue, and complete the PR checklist. Run lint and tests, plus the dist build for build-affecting changes. Attach a PNG export of every page for new built-in templates. Sign the CLA when prompted.

## Change Logs

Commit each completed change request separately. Include `log/<timestamp>_<snake_case_commit_subject>.log` in the same commit. Use UTC timestamps such as `20261209T143000Z`. Summarize the changes and describe each modified file by repository-relative path. Stage the specific log with `git add -f -- <log-file>` because `*.log` is ignored.
