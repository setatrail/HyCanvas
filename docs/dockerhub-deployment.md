# Deploying HyCanvas via Docker Hub

This guide covers building, publishing, and running a self-contained HyCanvas container image through Docker Hub. The image embeds the compiled frontend inside the Go binary, serves both UI and API on port `8005`, exposes `/healthz`, and runs as non-root UID `10001` (group `0`).

> **License note (`AGPL-3.0-only`):** Whenever you deploy a modified HyCanvas image for remote users, publish the complete corresponding source for that exact Git revision and pass its public archive URL via `SOURCE_URL` so both the web UI and API `Link` (`rel="source"`) header advertise it.

## Prerequisites

- A Docker Hub account and repository (for example, `docker.io/<dockerhub-user>/hycanvas`).
- A Docker Hub Personal Access Token with **Read & Write** scope for that repository.
- External PostgreSQL database (HyCanvas runs SQL migrations automatically on startup when `DB_AUTO_MIGRATE=true`).

Never commit Docker Hub tokens, database passwords, JWT secrets, or `.env` files to Git. Store them in your CI secret manager or deployment platform's secret store.

## 1. Build and push from CI (GitHub Actions)

Publishing multi-architecture images (`linux/amd64` and `linux/arm64`) from CI avoids compiling Node and Go on production servers and produces reproducible, digest-pinned releases.

1. Add your Docker Hub token as a repository secret named `DOCKERHUB_TOKEN`.
2. Add a workflow that builds and pushes on your release branch, tagging with the full Git SHA and recording the immutable image digest:

```yaml
name: Publish Docker Hub image

on:
  push:
    branches: [main]
  workflow_dispatch:

permissions:
  contents: read

env:
  IMAGE: docker.io/<dockerhub-user>/hycanvas

jobs:
  publish:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: docker/setup-qemu-action@v3
      - uses: docker/setup-buildx-action@v3
      - name: Log in to Docker Hub
        env:
          DOCKERHUB_TOKEN: ${{ secrets.DOCKERHUB_TOKEN }}
        run: |
          test -n "$DOCKERHUB_TOKEN" || { echo "::error::Set DOCKERHUB_TOKEN secret"; exit 1; }
          docker login docker.io --username "<dockerhub-user>" --password-stdin <<< "$DOCKERHUB_TOKEN"
      - name: Build and push
        run: |
          SOURCE="${GITHUB_SERVER_URL}/${GITHUB_REPOSITORY}"
          ARCHIVE="${SOURCE}/archive/${GITHUB_SHA}.tar.gz"
          docker buildx build --push \
            --platform linux/amd64,linux/arm64 \
            --build-arg "VERSION=$GITHUB_SHA" \
            --build-arg "SOURCE_URL=$ARCHIVE" \
            --label "org.opencontainers.image.source=$SOURCE" \
            --label "org.opencontainers.image.revision=$GITHUB_SHA" \
            --label "org.opencontainers.image.licenses=AGPL-3.0-only" \
            --tag "$IMAGE:$GITHUB_SHA" \
            --metadata-file "$RUNNER_TEMP/image.json" .
          DIGEST=$(jq -er '."containerimage.digest"' "$RUNNER_TEMP/image.json")
          echo "Published $IMAGE@$DIGEST (source: $ARCHIVE)" >> "$GITHUB_STEP_SUMMARY"
```

After the workflow finishes, record:
- The immutable image reference: `docker.io/<dockerhub-user>/hycanvas@sha256:<DIGEST>`
- The full Git SHA and public corresponding-source archive URL (`https://github.com/<owner>/<repo>/archive/<SHA>.tar.gz`)

## 2. Build and push manually (local Buildx)

To publish from a local machine with Docker Buildx enabled:

```bash
SHA="$(git rev-parse HEAD)"
REPO_URL="https://github.com/<owner>/<repo>"
SOURCE_URL="${REPO_URL}/archive/${SHA}.tar.gz"
IMAGE="docker.io/<dockerhub-user>/hycanvas"

docker login docker.io --username "<dockerhub-user>"

docker buildx build --push \
  --platform linux/amd64,linux/arm64 \
  --build-arg "VERSION=${SHA}" \
  --build-arg "SOURCE_URL=${SOURCE_URL}" \
  --label "org.opencontainers.image.source=${REPO_URL}" \
  --label "org.opencontainers.image.revision=${SHA}" \
  --label "org.opencontainers.image.licenses=AGPL-3.0-only" \
  --tag "${IMAGE}:${SHA}" \
  --metadata-file /tmp/hycanvas-image.json .
```

Read the resulting manifest digest from `/tmp/hycanvas-image.json` (`containerimage.digest`).

## 3. Run the published image

Pin deployments to the immutable `@sha256:<DIGEST>` reference rather than `:latest` so upgrades and rollbacks are deterministic.

Minimal `docker-compose.yml` example (provide real values via your environment or secret store):

```yaml
services:
  hycanvas:
    image: docker.io/<dockerhub-user>/hycanvas@sha256:<DIGEST>
    restart: unless-stopped
    ports:
      - "8005:8005"
    environment:
      PORT: "8005"
      DATABASE_URL: "${DATABASE_URL}"
      JWT_SECRET: "${JWT_SECRET}"
      DB_AUTO_MIGRATE: "true"
      STORAGE_DRIVER: "local"
      LOCAL_STORAGE_PATH: "/app/.data/storage"
      COOKIE_SECURE: "true"
    volumes:
      - hycanvas-storage:/app/.data/storage
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://localhost:8005/healthz"]
      interval: 30s
      timeout: 10s
      retries: 3
      start_period: 40s

volumes:
  hycanvas-storage:
```

See [Self-hosting](self-hosting.md#environment-variables) for the full list of environment variables (OIDC, S3 storage, Redis, SMTP, and reverse proxy headers).

## 4. Verification and rollback

1. **Back up first:** Always back up PostgreSQL and `/app/.data/storage` (or your S3 bucket) before rolling out a new digest.
2. **Check health and version:**
   ```bash
   curl -fsS https://<your-host>/healthz
   ```
   Confirm `status: "ok"` and the expected `version`.
3. **Verify corresponding-source offer:** Confirm the UI source link and the API `Link: <...>; rel="source"` response header point to your public archive URL and return HTTP 200.
4. **Rollback:** Revert the image reference to the previous `@sha256:<DIGEST>` and redeploy. If the release included non-backward-compatible database migrations, restore the matching pre-upgrade database and storage backups.
