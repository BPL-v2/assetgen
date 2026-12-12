# assetgen

One CLI for the generated assets the BPL repos consume. Each consumer repo lists what it needs in an
`assets.yaml`. A scheduled workflow regenerates those assets and opens a PR when upstream data changed,
so builds keep using committed files and stay deterministic.

## Targets

| Target  | Output | Upstream |
|---------|--------|----------|
| `trees` | `svg/{atlas,passives,poe2passives}/<version>.svg`, `json/…/<version>.json` | GGG's `atlastree-export`, `skilltree-export` and `poe2-skilltree-export` tags |

`assetgen list` prints the targets this build knows.

## Usage

```sh
go install github.com/BPL-v2/assetgen/cmd/assetgen@latest

assetgen trees --out public/assets/trees   # one target into a directory
assetgen sync                              # every target in ./assets.yaml
assetgen check                             # report drift, exit 1 if any
```

A target **owns its output directory**: `sync` deletes files in it that the target no longer produces.

Common flags:

- `--cache DIR` holds raw upstream downloads between runs, so only new data is fetched. The default is `$ASSETGEN_CACHE`, or the user cache dir (`~/.cache/assetgen`).
- `--offline` generates from the cache only, with no network access.
- `--workers N` sets the number of parallel downloads (default 8).

## Using it in a repo

`assets.yaml` at the repo root. Paths are relative to the file:

```yaml
targets:
  trees:
    out: public/assets/trees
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
    uses: BPL-v2/assetgen/.github/workflows/sync.yml@v0.1.0
    with:
      version: v0.1.0
    permissions:
      contents: write
      pull-requests: write
```

The repo (or org) needs **Settings → Actions → General → "Allow GitHub Actions to create and approve
pull requests"** turned on. PRs opened with the default `GITHUB_TOKEN` don't trigger the repo's own CI.
If you want CI on those PRs, pass a GitHub App or fine-grained token as `secrets: { token: ... }`.

## Adding a target

1. Put the generator in `internal/<name>`. It writes its files into the directory it is given and keeps
   raw downloads under `env.CacheDir/<name>`.
2. Register it in `internal/target/target.go`.
3. Its output must be deterministic (same input, same bytes), or `check` and the sync PRs will be noisy.

## History

This repo started as `BPL-v2/tree-gen`. Its history is kept: the old generated `json/`, `svg/` and
`passives/` folders were dropped from the tree, but they remain in earlier commits.
