# v0.108.3 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.108.3

Generated 2026-12-04 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.108.3` at `a8c9020` (#520).
- Changes since v0.108.2: #519 (the v0.108.2 upgrade snapshot), #520 (move
  onboarding presets, bundled agents and default model IDs off the retired
  Sonnet 4.5).
- Predecessor snapshot: `v0.108.2`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.2's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.2 and v0.108.3.
#520 changes model IDs in embedded presets, bundled agent definitions and
code defaults; none of those are rows written by a migration.
