-- Oracle security fixture (#1079). Apply as the ADMIN user (role/user DDL):
--   docker exec -i elevarq-oracle-free bash -c \
--     'P=$(cat /run/secrets/oracle_admin_password); sqlplus -s system/$P@FREEPDB1' \
--     < scripts/dev/oracle-fixture-security.sql
DECLARE
  n NUMBER;
BEGIN
  SELECT COUNT(*) INTO n FROM dba_roles WHERE role = 'ELEVARQ_APP_ROLE';
  IF n = 0 THEN EXECUTE IMMEDIATE 'CREATE ROLE elevarq_app_role'; END IF;
  SELECT COUNT(*) INTO n FROM dba_users WHERE username = 'ELEVARQ_READER';
  IF n = 0 THEN EXECUTE IMMEDIATE 'CREATE USER elevarq_reader IDENTIFIED BY "Fixture#Reader1" ACCOUNT LOCK'; END IF;
END;
/
GRANT elevarq_app_role TO elevarq_reader;
GRANT SELECT ON elevarq_migration.patients TO elevarq_app_role;
GRANT SELECT, INSERT ON elevarq_migration.admissions TO elevarq_app_role;
GRANT EXECUTE ON elevarq_migration.ward_census TO elevarq_app_role;
