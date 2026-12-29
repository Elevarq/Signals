# Oracle Backend Parity Matrix (#1098)

## Status

ACTIVE

Regenerate whenever the conversion-backend pin changes (Migrator
RISK-016). Ground truth: the installed credativ-pg-migrator source
(connectors/oracle_connector.py), read — not guessed — on 2026-12-28.
The Ora2Pg surface receives the same extraction when its adapter is
pinned (it is expected to be a superset; its rows join this matrix
then).

Binding rule (user direction 2026-12-19): Signals' migration evidence
is a verified superset of the source-catalog surface the qualified
backend consumes. A `MISSING` row is an open obligation with its owner
issue; this matrix ships with red rows deliberately — the audit record
is the point, and rows flip as increments land.

Extraction notes: the connector's `fetch_user_defined_types` is a
Python function name, not a view (the type reads are ALL_TYPES/
ALL_TYPE_ATTRS/ALL_COLL_TYPES); the connector contains ZERO
partitioning reads (verified case-insensitively), so partitioning is
superset territory, not backend parity.

| Backend read | Contract area / field | Status |
|---|---|---|
| ALL_TABLES | structural tables (+temporary/iot/external kinds) | collected (#1077 i1) |
| ALL_TAB_COLS / ALL_TAB_COLUMNS | structural columns (types, char semantics, identity/virtual/invisible flags, defaults) | collected (#1077 i1) |
| ALL_CONSTRAINTS + ALL_CONS_COLUMNS | structural primary_key/foreign_keys/checks | collected (#1077 i2) |
| ALL_INDEXES + ALL_IND_COLUMNS | structural indexes | collected (#1077 i2) |
| ALL_VIEWS | structural views (verbatim + digest) | collected (#1077 i2) |
| ALL_SEQUENCES | structural sequences (full state) | collected (#1077 i2) |
| ALL_SOURCE (procedures/functions/packages/bodies) | procedural-source objects (verbatim, wrapped classified) | collected (#1078 i1) |
| ALL_TRIGGERS | procedural-source triggers (body, events, table) | collected (#1078 i1) |
| ALL_OBJECTS | security ownership + object-type joins | collected (#1079 i1) |
| V$VERSION | configuration-environment version banner | collected (#1080 i1) |
| ALL_MVIEWS | structural materialized_views (verbatim query + digest + refresh facts) | collected (#1077 i4) |
| ALL_SYNONYMS | structural synonyms (target owner/table/db_link) | collected (#1077 i4) |
| ALL_TAB_COMMENTS + ALL_COL_COMMENTS | structural Table.Comment / Column.Comment (verbatim) | collected (#1077 i4) |
| ALL_TYPES + ALL_TYPE_ATTRS + ALL_COLL_TYPES | structural object_types/collection_types (facts) + procedural type/type-body DDL verbatim | collected (#1077 i5 / procedural i2) |
| ALL_DOMAINS + ALL_DOMAIN_COLS (23ai) | structural domains (column structure; display only when declared) | collected (#1077 i5) |
| ALL_TAB_IDENTITY_COLS (generation detail) | structural Column.identity_generation + verbatim identity_options | collected (#1077 i6) |
| DBA_SEGMENTS (cross-schema sizes) | data-profile size_bytes (DBA_SEGMENTS under the ceremony grant; USER_SEGMENTS is the NAMED own-schema fallback) | collected (#1077 parity completion) |
| DBA_DATA_FILES | configuration-environment devices (tablespace, path, size_bytes) | collected (#1077 parity completion) |
| DBA_INDEXES (index sizes) | data-profile index sizes | MISSING (#1082 later increments) |
