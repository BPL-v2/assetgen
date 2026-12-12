# assetgen

One CLI for the generated assets the BPL repos consume. Each consumer repo lists what it needs in an
`assets.yaml`. A scheduled workflow regenerates those assets and opens a PR when upstream data changed,
so builds keep using committed files and stay deterministic.

## Targets

| Target  | Owns (under `out`) | Files | Upstream |
|---------|--------------------|-------|----------|
| `trees` | `poe1/trees`, `poe2/trees` | `<game>/trees/{svg,json}/{atlas,passives}/<version>.{svg,json}` | GGG's `atlastree-export`, `skilltree-export` and `poe2-skilltree-export` tags |
| `poe-client` | `generated-types.go` | Go models, with `binding:"required"` on required fields | [poe-openapi](https://github.com/Liberatorist/poe-openapi) spec, via oapi-codegen |

Targets can take options, set in `assets.yaml` next to `out` or as CLI flags (`assetgen <target> -h`):

| Target | Option | Default |
|--------|--------|---------|
| `poe-client` | `spec`: spec URL or file | `https://liberatorist.github.io/poe-openapi/out/openapi-poe1.json` |
| `poe-client` | `package`: Go package name | `client` |

`assetgen list` prints the targets this build knows.

## Usage

In a consumer repo, run `scripts/sync-assets.sh` (or `npm run sync-assets`). It runs the Docker image
pinned in `assets.yaml`, so you don't need Go installed. Without the script:

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/work" -v ~/.cache/assetgen:/cache \
  ghcr.io/bpl-v2/assetgen:v0.2.0 sync
```

Or install the binary directly:

```sh
go install github.com/BPL-v2/assetgen/cmd/assetgen@latest

assetgen trees --out public/assets         # one target into a directory
assetgen sync                              # every target in ./assets.yaml
assetgen check                             # report drift, exit 1 if any
```

A target **owns its paths** under `out` (the "Owns" column: folders or single files). `sync` deletes files there that the
target no longer produces, and never touches anything else in `out`, so several targets can share
one output directory such as `public/assets`.

Common flags:

- `--cache DIR` holds raw upstream downloads between runs, so only new data is fetched. The default is `$ASSETGEN_CACHE`, or the user cache dir (`~/.cache/assetgen`).
- `--offline` generates from the cache only, with no network access.
- `--workers N` sets the number of parallel downloads (default 8).

## Using it in a repo

`assets.yaml` at the repo root. `version` pins the image that the workflow and the script use.
Paths are relative to the file:

```yaml
version: v0.2.0
targets:
  trees:
    out: public/assets
```

`.github/workflows/assets.yaml`:

```yaml
name: Sync generated assets
on:
  schedule:
    - cron: "0 7 * * *"
  workflow_dispatch:
jobs:
  sync:
    uses: BPL-v2/assetgen/.github/workflows/sync.yml@main
    permissions:
      contents: write
      pull-requests: write
```

The repo (or org) needs **Settings → Actions → General → "Allow GitHub Actions to create and approve
pull requests"** turned on. PRs opened with the default `GITHUB_TOKEN` don't trigger the repo's own CI.
If you want CI on those PRs, pass a GitHub App or fine-grained token as `secrets: { token: ... }`.

Copy [`scripts/sync-assets.sh`](scripts/sync-assets.sh) into the repo for local runs.
`ASSETGEN_IMAGE=assetgen:local` points it at a local `docker build -t assetgen:local .`.

## Releasing

Push a `vX.Y.Z` tag. `release.yml` publishes `ghcr.io/bpl-v2/assetgen:vX.Y.Z`, `:vX.Y` and `:latest`
for amd64 and arm64. Consumers upgrade by bumping `version` in their `assets.yaml`.

## Adding a target

1. Put the generator in `internal/<name>`. It writes its files into the directory it is given and keeps
   raw downloads under `env.CacheDir/<name>`.
2. Register it in `internal/target/target.go`, with `Owns` set to the paths it writes and any `Options`.
3. Its output must be deterministic (same input, same bytes), or `check` and the sync PRs will be noisy.

## History

This repo started as `BPL-v2/tree-gen`. Its history is kept: the old generated `json/`, `svg/` and
`passives/` folders were dropped from the tree, but they remain in earlier commits.
