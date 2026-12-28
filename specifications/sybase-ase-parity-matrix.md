# Sybase ASE Backend Parity Matrix (#1098)

## Status

ACTIVE

Regenerate whenever the conversion-backend pin changes
(Migrator RISK-016). Ground truth: the installed credativ-pg-migrator
source (sybase_ase_connector.py + tsql_parser.py), read — not guessed —
on 2026-12-19 and re-verified 2026-12-28.

Binding rule (user direction 2026-12-19): Signals' migration evidence
is a verified superset of the source-catalog surface the qualified
backend consumes.

| Backend read | Contract area / field | Status |
|---|---|---|
| sysobjects (tables) | structural-catalog tables | collected (#1085 i1) |
| syscolumns (types/nullability/identity/defaults) | structural columns | collected (#1085 i1/i3) |
| systypes (UDT lineage) | structural user_types + bound sources | collected (#1085 i2) |
| syscomments (view/proc/trigger/rule/default source) | structural views + procedural-source objects | collected (#1085 i2, #1086 i1-i3) |
| sysconstraints + sysreferences (checks, FKs) | structural checks + foreign_keys (+ referential_action) | collected (#1085 i2/i4) |
| sysindexes (indexes, PK, ignore_dup_key) | structural primary_key + indexes | collected (#1085 i2/i4) |
| sysdepends (dependencies) | procedural-source dependencies | collected (#1086 i1) |
| sysusers (owners/principals) | security-ownership principals/ownership | collected (#1087 i1) |
| sp_spaceused-class sizes | data-profile pages + avg_row_length | collected (#1090 i1) |
| row counts | data-profile row_count (exact count(*)) | collected (#1090 i1) |
| next_identity('owner.table') (connector:5323) | data-profile next_identity | collected (#1098, this increment) |
| sysusermessages (error, description ORDER BY error, langid) (connector:1620) | structural user_messages | collected (#1098, this increment) |
| aliases: capability hook only — get_aliases is an unimplemented stub in the pinned ASE connector (connector:1537, `return {}`); Signals collects sysalternates as superset evidence | security-ownership aliases | collected (#1098, this increment; superset, not a backend read) |
| lock scheme / identity gap (ASE semantics) | structural lock_scheme / identity_gap | collected (#1085 i4) |
| server charset/sort order (meaning of text) | configuration-environment | collected (#1088 i1) |

Oracle matrix: produced with the Oracle phase (#1076 children) against
the pinned backend's ALL_* reads; Ora2Pg audited the same way when its
adapter is pinned.
