-- #1083 operational-surface fixtures (apply as ELEVARQ_MIGRATION; the
-- ceremony grants create database link / create job): one disabled
-- scheduler job and one db link. The link's fixture password is fake
-- and committed on purpose — the credential-needle test proves it
-- never reaches a snapshot payload.
declare n number; begin
  select count(*) into n from user_scheduler_jobs where job_name='NIGHTLY_CENSUS_JOB';
  if n = 0 then
    dbms_scheduler.create_job(job_name => 'NIGHTLY_CENSUS_JOB', job_type => 'PLSQL_BLOCK',
      job_action => 'begin null; end;', repeat_interval => 'FREQ=DAILY;BYHOUR=2', enabled => false);
  end if;
  select count(*) into n from user_db_links where db_link like 'SELFLOOP%';
  if n = 0 then
    execute immediate 'create database link selfloop connect to elevarq_migration identified by "LinkFixture_1" using ''FREEPDB1''';
  end if;
end;
/
select 'OPERATIONAL-FIXED' from dual;
exit
