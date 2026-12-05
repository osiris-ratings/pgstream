# Changelog

Changes the Baselayer fork ([osiris-ratings/pgstream](https://github.com/osiris-ratings/pgstream))
makes on top of upstream [xataio/pgstream](https://github.com/xataio/pgstream).
Upstream's own changes are in its
[release notes](https://github.com/xataio/pgstream/releases).

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versions are `<upstream version>-baselayer.<n>`: the upstream release the fork
is built on, then the fork's own release number.

## [Unreleased]

## [1.6.0-baselayer.2] - 2026-12-05

### Fixed

- **A `CREATE TABLE ... AS` that cannot be replayed no longer leaves the target
  without the table.** The statement is replayed from its text, and the text
  is not always enough: sent with bind parameters it holds `$1` where the
  source had a value, and its query may read tables the target does not have.
  The replay failed, the statement was dropped, and so was every statement
  that needed the table, such as the `CREATE INDEX` after it. When the replay
  fails the table is now created from the columns the DDL event carries, and a
  warning is logged in place of a dropped query. The same goes for
  `SELECT ... INTO`. The table then holds only the rows replicated into it
  afterwards: the rows the statement itself wrote reach the target before the
  table does, and are still dropped and counted.
- **A table created that way is unlogged when the source's is.** The DDL event
  did not say, so the table was always created permanent. The event's table
  metadata now carries `persistence`. It comes from a new migration on the
  source, applied by `pgstream init`; until that has run, events lack the
  field and the table is created permanent as before.

## [1.6.0-baselayer.1] - 2026-12-04

### Fixed

- **An insert into a table with a deferrable unique constraint no longer stops
  replication.** With `on_conflict_action: "nothing"` the Postgres writer
  emitted a targetless `ON CONFLICT DO NOTHING`, which Postgres refuses on such
  a table (SQLSTATE 55000), and the retrier retried the refusal without end.
  The insert now names the primary key as its conflict target, and a failed
  precondition is dropped instead of retried. An insert that conflicts on a
  unique index other than the primary key is now a constraint violation,
  dropped and logged, where it was skipped silently before.
- **Each DDL statement is replayed once per source transaction.** The event
  trigger emits a migration's whole multi-statement body once per DDL command
  it runs; every copy was replayed, each in its own transaction. Copies are now
  recognized by the source transaction id, which needs wal2json's
  `include_xids`. Proposed upstream as
  [xataio/pgstream#1273](https://github.com/xataio/pgstream/pull/1273).

### Added

- **Release packaging for the fork.** `task release` cuts
  `v<upstream>-baselayer.<n>`; the release workflow publishes archives and a
  `.deb` that installs `/usr/bin/pgstream` and `/usr/bin/pgstream-update`.
