# HyCanvas–Vibemixer modification and deployment handoff

Version: 1.0 | Date: 2026-12-09 | Status: implementation instructions, not executed

## 1. Objective and architecture

Implement `HyCanvas-Named-Template-Variables-PRD-v1.3.md` in a public fork of HyCanvas. Keep Vibemixer proprietary and independently deployable. Integrate the services over documented HTTPS REST endpoints using JSON request bodies and rendered document responses.

```mermaid
flowchart LR
    U[Official HyCanvas] --> F[Public HyCanvas fork]
    F --> CI[GitHub Actions]
    CI --> R[Public GHCR image]
    R --> H[Dokploy: hycanvas.vibemixer.app]
    H --> HD[(HyCanvas database and storage)]
    V[Private Vibemixer repository] --> D[dashboard.vibemixer.app]
    D --> VD[(Vibemixer database and storage)]
    D <-->|HTTPS REST / JSON| H
```

The domains above are target domains specified by the owner; do not assume DNS, TLS or routing already exists. The existing HyCanvas deployment may use `canvas.vibemixer.app`; preserve that deployment until the migration is verified. Supabase OIDC may be retained as a common identity provider with separate OAuth clients and appropriate audiences.

## 2. License and integration boundary

HyCanvas releases from v0.3.17 onward use AGPL-3.0-only. The upstream `development` branch LICENSE was inspected on the date above and contains GNU AGPL v3. Earlier releases used Elastic License 2.0; do not base the public fork on an older differently licensed release without a separate review.

**Assessment:** a public, AGPL-compliant HyCanvas fork plus a separately developed proprietary Vibemixer application using an ordinary REST API is generally a permissible architecture. AGPL section 13 requires the modified HyCanvas to offer corresponding source to its remote users, not automatically the source of every independent application that communicates with it. Separate processes, repositories, databases and documented APIs support independence. They do not conclusively determine whether two programs are a single combined work; that depends on the actual technical and copyright relationship.

### Required HyCanvas compliance

- Retain the AGPL license, copyright and applicable legal notices; prominently document modifications and their dates.
- Publish the complete corresponding source of each deployed HyCanvas build, including the modified editor, backend, relevant interfaces, required components, and scripts needed to generate, install and run it. Do not rely solely on publishing patch files or an upstream link.
- Add a prominent, no-charge source-code offer in the modified HyCanvas UI. Link to the exact deployed commit or immutable release source archive. Also provide a discoverable source link to API users, e.g. API documentation and a `Link` response header; surface it in Vibemixer wherever users indirectly interact with HyCanvas. A public repository alone does not ensure the required prominent offer.
- Preserve user rights under AGPL, including redistribution and modification. Apply relevant source distribution obligations to published images and delivered frontend code as well as network access obligations.
- Keep secrets, live customer data and private templates out of the public repository. Supply sanitized configuration examples and necessary build/install scripts instead. A secret-free source release must still be complete enough to build and run the covered work.
- Review upstream trademark policy independently of the copyright license; do not imply official endorsement. If contributing upstream, inspect the current CLA and contribution terms first.

### Proprietary Vibemixer boundary

| Allowed/recommended architecture | Avoid without further legal review |
|---|---|
| Independent REST client written against public API docs | Copying AGPL implementation code into Vibemixer |
| Separate applications, processes and deployable artifacts | Linking or bundling AGPL packages in proprietary frontend/backend |
| Standard OIDC/OAuth identity federation | Private code designed as an in-process HyCanvas extension |
| JSON schema, template input data, rendered PDF/PNG output | Shared internal CRDT state, direct access to private HyCanvas database tables, tightly coupled internal control flows |
| HyCanvas usable without Vibemixer; Vibemixer can use an alternative rendering provider | Treating separate domains or containers alone as a legal exemption |

Use a small independently written HTTP adapter in Vibemixer; check the license of any SDK or code generator before importing it. Keep HyCanvas-specific server integration logic in the public fork. Charge for Vibemixer or hosted services if desired, without restricting recipients' AGPL rights to HyCanvas. If actual integration becomes a combined work, obtain specialist open-source licensing advice or negotiate a commercial HyCanvas license before launch. This assessment is technical licensing guidance, not a binding legal opinion; no source-code audit of Vibemixer was performed.

## 3. Fork and establish a reproducible baseline

Upstream: https://github.com/hyscaler/HyCanvas

1. Fork https://github.com/hyscaler/HyCanvas/fork into the owner's GitHub account or organization. Use a public repository and include the desired upstream branch (disable the default-branch-only restriction if necessary).
2. Record the version and commit currently deployed. Choose an AGPL-licensed baseline compatible with its data and migrations; do not blindly deploy a moving development branch.
3. Create a feature branch and a production branch from the selected baseline. The `development` branch of the public fork should track upstream without custom commits.

```bash
git clone https://github.com/<GITHUB_OWNER>/HyCanvas.git
cd HyCanvas
git remote add upstream https://github.com/hyscaler/HyCanvas.git
git fetch upstream --tags
# Replace with the reviewed AGPL-licensed tag or SHA.
git switch -c vibemixer-production <BASELINE_REF>
git push -u origin vibemixer-production
git switch -c feature/named-template-variables
```

The upstream development branch inspected for this handoff was `e3852a72f6c51c387b0d41377e8952084834af8c`. This is evidence of the inspected source, not a recommendation to deploy that exact commit without checking the current production baseline.

Copy the existing PRD v1.3 into `docs/vibemixer/HyCanvas-Named-Template-Variables-PRD-v1.3.md`. Add this handoff alongside it. Do not duplicate the PRD as a new implementation specification. If production already includes custom changes, reconcile them before branching.

## 4. Instructions for the implementing developer or LLM

Follow the PRD as the authoritative feature specification. Inspect `CLAUDE.md` and existing contribution instructions before editing; preserve repository conventions. Implement incrementally, with tests and focused commits. No new database tables or independent template engine are planned.

| Work item | Existing integration points |
|---|---|
| Versioned DTOs, metadata and named property registry | `packages/templates/src/fillable.ts`, `backend/internal/persistence/brandmeta.go`, `backend/internal/bulkcreate/` |
| Selected-node Variable field | `frontend/src/components/editor/PropertiesPanel.tsx`, `frontend/src/store/editor.ts` |
| Template metadata retrieval and ID remapping | `backend/internal/templates/repository.go`, `templates.go`, `transform.go` |
| REST v2 routes, validation and permissions | `backend/internal/httpapi/`, including `templates.go`, `bulkcreate.go`, `apikeyauth.go`, `render.go` |
| Schema generation and client documentation | Existing merge package, API docs and `packages/sdk/` |

- Preserve the exact existing v1 contracts, legacy metadata behavior and node-ID requests; do not make a breaking change to old clients. Use v2 for named fields, JSON Schema and property updates. Keep v1's known database-template field discovery bug unchanged as specified in PRD v1.3 unless a separate fix is approved.
- Generate `/fillable-fields` property paths and `/schema` from one allowlisted registry. Respect reserved names, fixed node kinds, nested path validation, optional-value semantics and workspace authorization.
- Update interaction and legacy hyperlink properties together, remap copied page and node references, and validate assets and navigation. Do not expose arbitrary property patching.
- Reuse existing storage/rendering services; ensure stateless template rendering does not create persisted designs. Add scoped API-key authorization for supported v2 operations.
- Add license/source-offer UI and API documentation. Include an immutable build revision in source links.

Test both v1 and v2, including legacy CSV, duplicate templates, permissions, schema conformance, missing/empty values, interaction behavior and concurrent editor changes. Verify rendering against real examples. Do not call incomplete or untested work production-ready.

The inspected repository uses npm workspaces, Node 24 and Go 1.26 in its Dockerfile. Existing scripts include `npm run test:packages`, `npm run test:frontend`, `npm run test:backend`, `npm run lint`, and `npm run build:packages`. Run tests using the repository's existing CI setup, including required generated artifacts, dependency setup, and test environment. Use the complete Docker build as a packaging smoke test:

```bash
docker build --build-arg VERSION="$(git rev-parse --short HEAD)" -t hycanvas:local .
```

Commit and open a PR against `vibemixer-production`. Require passing checks and review before merge.

## 5. Build and publish the custom image

Recommended: GitHub Actions builds on merge to `vibemixer-production`, publishes to a public GHCR package, and records the image digest and corresponding source revision. This avoids compiling the large frontend/Go application on the shared VPS.

Proposed workflow file: `.github/workflows/vibemixer-image.yml`. Adapt any existing upstream build workflow rather than duplicating it if practical. Inspect inherited workflows so they do not publish to upstream packages, run unwanted release automation, or access unavailable secrets. Example workflow to be reviewed and tested (not installed):

```yaml
name: Vibemixer HyCanvas image
on:
  push:
    branches: [vibemixer-production]
  workflow_dispatch:
permissions:
  contents: read
  packages: write
jobs:
  publish:
    if: github.ref == 'refs/heads/vibemixer-production'
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Set image name
        id: image
        shell: bash
        run: echo "name=ghcr.io/${GITHUB_REPOSITORY_OWNER,,}/hycanvas" >> "$GITHUB_OUTPUT"
      - name: Login to GHCR
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: echo "$GH_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
      - name: Build and publish
        env:
          IMAGE: ${{ steps.image.outputs.name }}
        run: |
          docker build \
            --build-arg VERSION="$GITHUB_SHA" \
            --label "org.opencontainers.image.source=$GITHUB_SERVER_URL/$GITHUB_REPOSITORY" \
            --label "org.opencontainers.image.revision=$GITHUB_SHA" \
            --label "org.opencontainers.image.licenses=AGPL-3.0-only" \
            -t "$IMAGE:$GITHUB_SHA" .
          docker push "$IMAGE:$GITHUB_SHA"
```

Require the existing application CI checks before merging. Review action versions and pin approved actions by full SHA for production. The example uses the hosted runner's native architecture; verify compatibility with the VPS or add an explicit multi-platform build. Confirm package visibility separately in GHCR. Use immutable image digests for production deployments, not `latest`. Keep a mapping of digest, commit and source archive. Do not publish production credentials or configuration containing them.

## 6. Redeploy via Dokploy without losing data

The upstream `Dockerfile` builds one self-contained image with the frontend embedded in the Go binary. The verified source-build Compose file is `docker-compose.prod.yml`; internal port is 8005 and health endpoint is `/healthz`. For GHCR use the existing production Dokploy stack rather than replacing it with upstream defaults.

1. Export the existing Dokploy Compose configuration, environment and current image tag/digest. Store secrets securely outside the public fork.
2. Back up PostgreSQL and all document/asset storage; test restoration. Check migration compatibility with the new image. Record existing storage mounts, ownership, database URL, JWT secret, OIDC settings and S3 configuration if applicable.
3. Deploy staging with a separate restored database and isolated storage. Do not run staging migrations against production. Test sign-in, existing documents, v1/v2, asset retrieval and rendering.
4. In the existing production Compose configuration change the application image to `ghcr.io/<github-owner>/hycanvas@sha256:<approved-digest>`. If using the upstream `storage-init` helper, update its image as well and remove `pull_policy: never` or explicitly pull the exact image before startup. Keep storage mounts and named volume identity unchanged.
5. Keep existing DB service/database, storage and secret configuration. Upstream production Compose defaults can override `DATABASE_URL`, `COOKIE_SECURE`, and `REDIS_URL`; verify effective configuration before deployment. Ensure secure cookies under HTTPS. Do not start a second bundled database unintentionally.
6. Configure Dokploy routing to `hycanvas.vibemixer.app`, internal port 8005, with valid TLS. Configure DNS and OIDC redirect URLs for the intended host. Keep `canvas.vibemixer.app` running or redirect it only after confirming OAuth and existing clients work on the new host.
7. Deploy, inspect migration output and health, test authenticated operations and source offer. Monitor errors and disk usage. Automate promotion by updating the image digest in a private deployment configuration and triggering Dokploy through its supported deployment mechanism after staging passes. Do not commit deployment tokens to public Git.

Alternative: configure Dokploy Git source to the public fork, select `vibemixer-production`, and use an adapted `docker-compose.prod.yml` with the original database/storage settings. This builds on the VPS; allocate adequate resources. GHCR remains the preferred approach.

Rollback: restore the previous image and configuration. If migrations are not backward compatible, restore the matching pre-upgrade DB and storage snapshot using the tested recovery procedure. Account for writes since the backup; never blindly restore over new production data.

## 7. Connect proprietary Vibemixer

Use a server-side adapter in `dashboard.vibemixer.app` with a dedicated least-privilege HyCanvas API credential. Never expose a long-lived API key in browser code. Enforce tenant authorization independently in both applications and avoid shared database credentials. Shared SSO identity does not replace authorization or tenant mapping.

Example sequence after v2 is implemented:

```http
GET https://hycanvas.vibemixer.app/api/v2/templates/{id}/fillable-fields
GET https://hycanvas.vibemixer.app/api/v2/templates/{id}/schema
POST https://hycanvas.vibemixer.app/api/v2/templates/{id}/render.pdf
```

Validate inputs using the returned JSON Schema; follow the PRD's request envelope for each endpoint. Existing v1 clients continue using `/api/v1`. Keep all HyCanvas API definitions and source required to implement the modified service public. No proprietary Vibemixer implementation code should be necessary to run HyCanvas independently.

## 8. Acceptance and maintenance

- Public fork builds independently and exposes complete corresponding source for the deployed version.
- License notices, source offer and AGPL obligations reviewed; Vibemixer remains a separate work in actual implementation, not just repository layout.
- Existing designs, users, assets and OIDC login remain functional.
- Legacy v1 contract tests pass and v2 PRD tests pass.
- Staging, image digest tracking, backups and rollback verified before production promotion.
- Periodically fetch upstream, merge reviewed upstream changes into a dedicated integration branch, resolve conflicts and repeat CI/staging checks. Never force-sync over custom production commits.

## 9. References and limitations

- [HyCanvas upstream](https://github.com/hyscaler/HyCanvas)
- [HyCanvas LICENSE](https://github.com/hyscaler/HyCanvas/blob/development/LICENSE)
- [HyCanvas commercial licensing](https://github.com/hyscaler/HyCanvas/blob/development/COMMERCIAL.md)
- [AGPL v3 license text — sections 1, 4–6, 13](https://www.gnu.org/licenses/agpl-3.0.en.html); [SPDX copy of AGPL-3.0-only](https://spdx.org/licenses/AGPL-3.0-only.html)
- [GNU FAQ — boundary between separate programs](https://www.gnu.org/licenses/gpl-faq.html#MereAggregation)
- [Upstream Dockerfile](https://github.com/hyscaler/HyCanvas/blob/development/Dockerfile)
- [Upstream production Compose](https://github.com/hyscaler/HyCanvas/blob/development/docker-compose.prod.yml)
- [Dokploy Docker Compose documentation](https://docs.dokploy.com/docs/core/docker-compose)
- Companion PRD: `HyCanvas-Named-Template-Variables-PRD-v1.3.md`.

Verified: upstream license text, production Compose, Dockerfile and package scripts. GNU site was inaccessible to the research tool; the license text was checked through upstream and SPDX sources, and the separation analysis uses FSF FAQ guidance available in indexed copies. Not verified: current live Dokploy configuration, deployed revision, GitHub owner, registry permissions, DNS or the proprietary Vibemixer source. No fork, commits, workflow runs, configuration changes or deployments have been performed. All example commands and workflows require substitution and testing. The licensing boundary should be reviewed by counsel before commercial rollout if material uncertainty remains.
