# TimescaleDB × PostgreSQL support — qualification matrix + evidence (#895/#903/#912)

Authoritative record of which PostgreSQL majors the Signals TimescaleDB
collectors are qualified against, and why PG14/18/19 are included or excluded.
Nothing is silently omitted and no unqualified combination is claimed as
supported.

## Signals side — no version restriction beyond the extension gate
All 12 `timescaledb_*` collectors (`internal/pgqueries/catalog_timescaledb.go`)
are gated `MinPGVersion: 14` + `RequiresExtension: "timescaledb"`. So Signals
imposes **no** upper PostgreSQL bound and no lower bound above 14: the collectors
apply to **any PostgreSQL ≥ 14 that has the `timescaledb` extension installed**.
The qualification matrix is therefore bounded by **upstream TimescaleDB**
(which PG majors it supports + publishes a `timescale/timescaledb:<ver>-pg<major>`
image for), not by Signals.

## Upstream TimescaleDB ↔ PostgreSQL (evidence)
From the TimescaleDB release/compatibility matrix (sources below):
- **PG14:** supported only through TimescaleDB **2.19**; **dropped at 2.20.0**.
- **PG15:** supported through **2.28.x**; deprecated June 2026 (last cycle 2.28).
- **PG16/17:** supported (PG17 since 2.17).
- **PG18:** supported since TimescaleDB **2.23**.
- **PG19:** not applicable — PostgreSQL 19 is not a released/supported major for
  any TimescaleDB version in the evidence.

The repo pins **TimescaleDB 2.27.2** (in the 2.23–2.28 band), which therefore
supports **PG15, PG16, PG17, PG18** and publishes `2.27.2-pg15|pg16|pg17|pg18`.

## Qualification matrix (corrected) — PG15/16/17/18
`integration-timescaledb` (ci.yml), the G3 producer MATRIX
(`g3-produce-evidence.sh`), and the reviewer REQUIRED list
(`reviewer/g3_db_matrix.sh`) all qualify the candidate against **2.27.2-pg15,
-pg16, -pg17, and -pg18**, each asserting the extension installs, its version is
recorded, and a `timescaledb_*` collector executes (ordinary PostgreSQL can
never qualify as TimescaleDB).

## Explicit exclusions (documented, not silent)
| PG major | Status | Reason + evidence |
|---|---|---|
| **14** | Excluded | **Upstream limitation.** TimescaleDB dropped PG14 at **2.20.0**; the pinned 2.27.2 publishes no `-pg14` image. Signals' collector gate (`MinPGVersion:14`) would permit it, so if a TimescaleDB release that still supports PG14 (≤2.19) is ever qualified, PG14 can be added. Not an implementation gap. |
| **18** | **Now INCLUDED** (was wrongly omitted) | TimescaleDB **2.23+** supports PG18; 2.27.2 does. This was a missing acceptance combination (our gap), now added. |
| **19** | Excluded | PostgreSQL 19 is not a supported TimescaleDB target in the evidence. If/when a TimescaleDB release supports PG19 and publishes a `-pg19` image, add it then — do not claim it before it is qualified. |

## Previously-supported TimescaleDB versions
Earlier Signals lines qualified TimescaleDB only on pg17 (the #895 defect: a
single env-gated leg). The collector set + the `MinPGVersion:14`/extension gate
are unchanged, so earlier 2.x TimescaleDB releases on their supported PG majors
(e.g. 2.17–2.19 on PG14–17) remain collector-compatible; only the pinned
qualification image (2.27.2) determines which combinations CI executes.

## Sources
- [TimescaleDB releases](https://github.com/timescale/timescaledb/releases)
- [TimescaleDB CHANGELOG](https://github.com/timescale/timescaledb/blob/main/CHANGELOG.md)
- [TigerData — supported platforms](https://www.tigerdata.com/docs/get-started/timescaledb-supported-platforms)
- [TigerData — upgrade PostgreSQL (per-PG minimum TimescaleDB)](https://www.tigerdata.com/docs/deploy/self-hosted/upgrades/upgrade-pg)
