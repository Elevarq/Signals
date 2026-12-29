-- #1080/#1096: documented grants for the configuration-environment
-- collector and the source-identity block (umbrella decision 4). The
-- v_$ objects are SYS-owned: apply AS SYSDBA
-- (docker exec -i elevarq-oracle-free sqlplus -s / as sysdba < this).
alter session set container = FREEPDB1;
grant select on sys.v_$database to ELEVARQ_MIGRATION;
grant select on sys.v_$instance to ELEVARQ_MIGRATION;
grant select on sys.v_$parameter to ELEVARQ_MIGRATION;
-- #1096 Oracle identity: the PDB GUID read.
grant select on sys.v_$pdbs to ELEVARQ_MIGRATION;
select 'GRANTED' from dual;
exit
