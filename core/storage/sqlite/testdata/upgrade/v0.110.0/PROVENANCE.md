# v0.110.0 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.110.0

Replay mode, `v0.109.1 -> v0.110.0`. Generated 2027-01-01 from
`chore/upgrade-snapshot-v0.110.0`.

- Tag: `v0.110.0`, cut by a manual `tag-on-merge` dispatch (bump=auto) at
  `019bb716` (PR #549). The minor bump comes from #548 (`feat:`).
- Changes since v0.109.1: #540, #543, #544, #464, #541, #542, #548, #549.
- Predecessor snapshot: `v0.109.1`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216`

## What changed on the upgrade path

**Zero-delta.** `dump.sql` is byte-identical to v0.109.1's (same md5).
#548 moved the ML store's migrations into `core/mlproducer/mlstore/mlstoremig`
and added `mlstore.EnsureSchema` for non-harness producers. The migration IDs
and SQL did not change, and the identical dump confirms that an upgraded
install's ledger and schema match what a fresh install produces.
No other release in the range touches a `data.db` migration.

## Checks run on this snapshot

- `go test -run TestUpgradePath ./core/storage/sqlite/`
- `check-upgrade-snapshot-present.sh`
- `check-upgrade-snapshots-locked.sh`
