# v0.109.0 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.109.0

Generated 2026-12-07 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.109.0` at `575d3ab` (#534).
- Changes since v0.108.7: #426 (config bundles verified over the exact
  signed bytes, v2 envelope), #534 (approval dialog never hides arguments
  past the cap; invisible characters shown), plus the v0.108.7 snapshot
  (#533).
- Predecessor snapshot: `v0.108.7`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.7's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.7 and v0.109.0.
#426 changes what `<dataDir>/fleet/bundle.json` holds (the response body as
received, which is a v2 envelope once Fleet serves one). That's a file, not
part of the database, and a legacy body cached by an older build is still
read and re-verified.
