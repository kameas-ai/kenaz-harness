# v0.108.5 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.108.5

Generated 2026-12-05 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.108.5` at `4c65634` (#527).
- Changes since v0.108.4: #526 (the v0.108.4 upgrade snapshot), #527
  (permission prompts no longer expire on clock skew, contained math output,
  gpt-6-luna as the OpenAI default with its request shape, working shortcuts
  and palette).
- Predecessor snapshot: `v0.108.4`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.4's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.4 and v0.108.5.
#527 changes prompt timing, output sanitising, model defaults in code and
embedded presets, and frontend shortcuts; none of those are rows written by
a migration.
