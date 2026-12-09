# LLM Handoff for HyCanvas Named Template Variables

Status verified on December 9, 2026.

## Starting Point

- Repository is `setatrail/HyCanvas`. Work is on `feature/named-template-variables` and targets `vibemixer-production`, based on upstream `v0.3.28` at `a136745e`. The last verified implementation commit is `552bb4fc`. The PR is open and ready for review. [PR #1](https://github.com/setatrail/HyCanvas/pull/1)
- Use the named-template PRD as the feature contract and the Vibemixer runbook as the deployment procedure. The original deployment handoff refers to GHCR. The configured destination is Docker Hub at `docker.io/fmatuszewski/hycanvas`. [PRD v1.3](HyCanvas-Named-Template-Variables-PRD-v1.3.md) · [Vibemixer runbook](../docs/vibemixer/README.md)
- Follow the root contributor guide for commits and per-request logs. Preserve existing workspace edits and untracked PRDs when staging. [Repository guidelines](../AGENTS.md)

## Implemented

- The Properties panel assigns a variable namespace to the selected node. The server registry defines supported properties and generates Draft 2020-12 JSON Schema.
- `/api/v2` supports field discovery, revision-checked assignment updates, autofill, bulk creation, template application, and stateless HYC, PDF, SVG, PNG, and JPG rendering. The legacy `/api/v1` node-ID contract and custom-template discovery behavior are preserved.
- Template copies preserve variable names and remap node and page references. Full-file saves validate bindings. Autosaves must include pending API edits before replacing a saved snapshot, and live replay preserves conflicting collaborator changes.
- The release workflow builds Linux amd64 and arm64 images, tags each with the full Git SHA, and records the image digest and immutable corresponding-source archive. The packaged app and API advertise that source archive. [Release workflow](../.github/workflows/vibemixer-image.yml)

## Verification

Go tests against PostgreSQL, Go vet, frontend tests, the production dist build, and Chromium smoke tests passed. Chromium verified assignment, autosave, strict Ajv schema validation, live replay, and presentation playback. The export fixture retained clickable links in HYC and alt text in PDF. The tested PDF and SVG omitted clickable links, and SVG omitted the fixture's alt text. [GitHub CI at 552bb4fc](https://github.com/setatrail/HyCanvas/actions/runs/48319795793)

## Resume Here

1. Confirm PR #1 and its current head checks. Configure branch protection and the write-capable `DOCKERHUB_TOKEN` GitHub Actions secret, then obtain review before merging. The public Docker Hub repository exists and had zero image tags at handoff. [Docker Hub repository](https://hub.docker.com/r/fmatuszewski/hycanvas)
2. After merge, verify the release workflow and record the published image digest, full Git SHA, and public source archive URL. Use that digest in Dokploy staging with restored PostgreSQL and asset storage. Verify sign-in, existing designs, API v1 and v2, and rollback before production promotion. The existing `canvas.vibemixer.app` deployment reported `v0.3.28` at handoff. [Deployment runbook](../docs/vibemixer/README.md#publish-and-promote-the-image)
3. Connect the private Vibemixer server adapter using a workspace-scoped key and the documented v2 contract. Publishing, Dokploy rollout, and adapter integration are pending. Treat external authorization and workspace synchronization as a separate PRD. [External authorization PRD](HyCanvas-External-Authorization-And-Workspace-Synchronization-PRD.md)
