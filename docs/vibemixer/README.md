# HyCanvas for Vibemixer

The public fork is [setatrail/HyCanvas](https://github.com/setatrail/HyCanvas). The named-template feature was added on December 9, 2026. It adds editor bindings, versioned REST discovery and rendering, a corresponding-source offer, and a Docker Hub release workflow. The upstream copyright and AGPL-3.0-only notices are in [LICENSE](../../LICENSE) and [NOTICE](../../NOTICE).

The [PRD](HyCanvas-Named-Template-Variables-PRD-v1.3.md) defines the feature. The [original handoff](HyCanvas-Vibemixer-Modification-and-Deployment-Handoff.md) documents the deployment architecture. This fork publishes to [Docker Hub](https://hub.docker.com/r/fmatuszewski/hycanvas). The original handoff's GHCR reference describes the initial proposal.

## Use the API

Keep the Vibemixer adapter server-side. Give the adapter a workspace API key with `read` for field and schema discovery, `export` for stateless rendering, and `write` if it creates designs or changes bindings. The adapter can use ordinary HTTPS, with its own tenant authorization and storage.

1. Select a node in the HyCanvas editor, enter a variable name such as `main.title` in Properties, and save the design. Save it as a new template to publish the changes to the template catalog. To edit a saved template in place through the API, read its fields and submit the full replacement array with the returned `ETag` as `If-Match`. Reload on a 409.
2. Get `/api/v2/templates/{id}/fillable-fields` and `/api/v2/templates/{id}/schema` using the bearer key. Validate input with the returned Draft 2020-12 schema.
3. Post the nested JSON object directly to `/api/v2/templates/{id}/render.pdf`. For example, send `{"main":{"title":{"text":"Annual conference"}}}`. Use `render.hyc` to preserve the interactive document. PDF accessibility and click behavior depend on the renderer.
4. To persist a design, POST `{"workspaceId":"…","data":{…}}` to the template's `/apply` route. The existing `/api/v1` endpoints continue to take legacy node-ID input.

Image replacement accepts an uploaded asset ID in the applicable workspace. Navigation numbers are one-based in the input data. The optional renderer `?page=` parameter is a zero-based output page index. Read the API response `Link` header with `rel="source"` and surface that download link wherever Vibemixer users interact with rendered HyCanvas content. See the instance's `/api/docs` for the HTTP contract.

## Publish and promote the image

The current public deployment at `canvas.vibemixer.app` reported `v0.3.28` on December 9, 2026. Upstream's corresponding baseline tag resolves to `a136745e98c8ff7a42d99c45eb21b28438580775`. Before promotion, confirm the exact running image digest and configuration in Dokploy and test a restore of its data.

1. Provision the public `fmatuszewski/hycanvas` Docker Hub repository and set a write-capable Docker Hub token as `DOCKERHUB_TOKEN` in the GitHub fork. Keep the token in GitHub Actions secrets.
2. Require review and all application CI checks on the `vibemixer-production` pull request. After merge, the image workflow publishes Linux amd64 and arm64 images tagged with the full Git SHA. Record the image digest, commit and exact source archive from the workflow summary. Verify that both the image and the source archive are publicly downloadable.
3. Export the existing Dokploy Compose configuration, storage mounts and secret references. Back up PostgreSQL and document or asset storage, then restore both into isolated staging. Preserve the existing production database and storage identity.
4. In staging, set the app image to `docker.io/fmatuszewski/hycanvas@sha256:<approved-digest>`. If the stack has a `storage-init` helper, use that same digest and ensure the image is pulled before the helper runs. Keep the existing database host, storage driver and OIDC settings configured for staging. The app serves port 8005 and exposes `/healthz`.
5. Check migrations, sign-in, existing designs and assets, v1 and v2 operations, and the source offer against staging. Configure TLS, DNS and OIDC redirects for `hycanvas.vibemixer.app`. Use secure cookies. Cut over production with the same tested digest after the staging checks pass, and preserve the original host until the migration is verified.

Keep the previous Compose configuration and image digest for rollback. If the rollback requires restoring data, account for writes made after the backup and use the tested restore procedure.
