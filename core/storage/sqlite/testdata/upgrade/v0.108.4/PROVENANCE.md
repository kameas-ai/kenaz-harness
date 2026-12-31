# v0.108.4 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.108.4

Generated 2026-12-05 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.108.4` at `d550ec3` (#523).
- Changes since v0.108.3: #522 (the v0.108.3 upgrade snapshot), #524 (served
  mode: the token is no longer handed to local peers; Host / Origin /
  Content-Type checks; secrets bound to hosts), #525 (safe model-output
  rendering, approvals that show what they approve, no invented onboarding
  data), #523 (docs and download links point at kenaz.kameas.ai).
- Predecessor snapshot: `v0.108.3`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.3's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.3 and v0.108.4.
#524 changes the served-mode HTTP surface and how secrets are scoped at
runtime, and #525 is frontend rendering; neither writes rows through a
migration.
