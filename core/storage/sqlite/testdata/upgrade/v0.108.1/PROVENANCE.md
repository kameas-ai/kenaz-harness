# v0.108.1 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    bash scripts/ci/upgrade-snapshot.sh v0.108.1

Replay mode, `v0.108.0 -> v0.108.1`. Generated 2026-11-29 from
`test/upgrade-snapshot-v0.108.1` (branched at `c1ff955`, the tagged
commit) in a throwaway cloud workspace with no Kenaz profile on it, so no
real `data.db` was in reach of the run.

- Tag: `v0.108.1` at `c1ff955` (#514).
- Changes since v0.108.0: #514 only (the design-system token fix in the
  default-policy heading, plus the v0.108.0 snapshot itself).
- Predecessor snapshot: `v0.108.0`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.0's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.0 and v0.108.1;
#514 touches a frontend style token and test data only.

## Why this arrived late

v0.108.1 was tagged without its snapshot, so
`check-upgrade-snapshot-present.sh` failed the required "Go lint + vet +
codegen drift" job on every PR opened afterwards. This commit closes that
gap; it was written by an agent session while getting #516 to green, not
as part of the release itself.
