# G3 genuine-evidence replay regression fixtures (#996 / #912)

GENUINE preserved G3 evidence packages from qualify-candidate run **49074002587**
(candidate #9, image `sha256:97b4791668…`), copied VERBATIM. These are NOT
re-signed or modified. `g3-replay-regression-test.sh` replays them through the
real `g3-verify.py` + `g3-matrix.sh` and asserts the EXACT verdicts:

- `postgresql-16/` -> PASS (expected documented skips `pg_hba_file_rules_v1`/
  `pg_statistic_ext_data_v1` matched; mandatory collectors success).
- `mysql-8.0/`     -> PASS (no expected skips; all mandatory success).
- `clickhouse-24.8/` -> REJECT (single-node binding lacks the required signed
  `fixture_id` — must remain rejected; historical evidence is never re-signed).

Prevention for the #912 process failure (qualification infra vendored without a
demonstrated run against genuine product evidence): this regression is a MANDATORY
ci-gate dependency, so the verifier can never again land green without proving
correct behaviour against real preserved evidence.
