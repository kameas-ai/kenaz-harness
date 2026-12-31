# v0.108.6 upgrade snapshot — provenance

Hand-written per the release ritual. `scripts/ci/upgrade-snapshot.sh`
writes only `dump.sql`; this file is the human-authored part.

## How this file was produced

    HOME=$(mktemp -d) KENAZ_HARNESS_ENV=test bash scripts/ci/upgrade-snapshot.sh v0.108.6

Generated 2026-12-05 from the tagged commit, with `HOME` pointed at an empty
temporary directory, so no real `data.db` was in reach of the run.

- Tag: `v0.108.6` at `5d6c243` (#529).
- Changes since v0.108.5: #528 (the v0.108.5 upgrade snapshot), #529 (the
  served Harness reads the auth-broker tokens once, removes them and the
  session secrets from its environment, and gives every child process a
  filtered environment; a reasoning note for gpt-6-luna; the served Settings
  shortcut).
- Predecessor snapshot: `v0.108.5`
- dump.sql md5: `ea4d6478c3071bca355928ff19cbf216` (byte-identical to v0.108.5's)

## What changed on the upgrade path

Nothing in `data.db`. No migration landed between v0.108.5 and v0.108.6.
#529 changes process environments, a UI note and a shortcut; none of those
are rows written by a migration.
