# v0.108.7 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.108.7

Generated 2026-12-06 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.108.7` at `1cba5f6` (#532).
- Changes since v0.108.6: #531 (why the fleet chip reads default-deny),
  #532 (model_prefs credential fields mirrored so Fleet-signed bundles keep
  verifying).
- Predecessor snapshot: `v0.108.6`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.6's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.6 and v0.108.7.
