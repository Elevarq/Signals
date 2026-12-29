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
-- #1077 parity completion: cross-schema sizes and datafile layout.
grant select on sys.dba_segments to ELEVARQ_MIGRATION;
grant select on sys.dba_data_files to ELEVARQ_MIGRATION;
-- #1081 workload test fixture: flush of DML monitoring info (the TEST
-- flushes after its own fixture DML; the collector never does).
grant analyze any to ELEVARQ_MIGRATION;
-- #1083 operational fixtures: the job and db-link creation privileges.
grant create job to ELEVARQ_MIGRATION;
grant create database link to ELEVARQ_MIGRATION;
-- #1077 parity: cross-schema sizing fixture (locked aux schema with
-- one sized table visible to the collection user).
declare n number; begin
  select count(*) into n from dba_users where username = 'ELEVARQ_AUX';
  if n = 0 then
    execute immediate 'create user elevarq_aux identified by "AuxFixture_1" quota 10m on users account lock';
    execute immediate 'create table elevarq_aux.aux_sized (a number)';
    execute immediate 'insert into elevarq_aux.aux_sized values (1)';
    execute immediate 'grant select on elevarq_aux.aux_sized to elevarq_migration';
  end if;
end;
/
commit;
select 'GRANTED' from dual;
exit
