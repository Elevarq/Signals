-- #1133: replication-posture fixture (apply to the target database):
-- one table publication (wal_level stays replica — the mismatch itself
-- is the evidence).
do $$ begin
  if not exists (select 1 from pg_publication where pubname = 'blocker_pub') then
    create publication blocker_pub for table coll_fixture;
  end if;
end $$;
select 'REPLICATION-FIXED';
