# v0.108.2 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.108.2

Generated 2026-11-30 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.108.2` at `36c6792` (#513).
- Changes since v0.108.1: #516 (bash permission prompt shows the whole
  command line), #512 (one-time notice of the corrected memory-sync
  disclosure; re-acknowledgement sent to Fleet), #513 (no-follow I/O on every
  component of a checked path).
- Predecessor snapshot: `v0.108.1`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.1's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.1 and v0.108.2.
#512 adds two fields to `<dataDir>/fleet/memory_sync.json`
(`disclosure_ack`, `disclosure_reack_pending`), which is a JSON state file,
not part of the database; both are optional and absent on older installs.
