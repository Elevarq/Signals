-- #1132: upgrade-blocker fact fixtures (apply to the target database
-- as a superuser): matview, large object, reg*-typed column, event
-- trigger.
create materialized view if not exists blocker_mv as select 1 as one;
do $$ begin
  if not exists (select 1 from pg_largeobject_metadata) then perform lo_create(777001); end if;
end $$;
create table if not exists blocker_reg (target regclass);
create or replace function blocker_evt_fn() returns event_trigger language plpgsql as $$ begin null; end $$;
do $$ begin
  if not exists (select 1 from pg_event_trigger where evtname = 'blocker_evt') then
    create event trigger blocker_evt on ddl_command_end execute function blocker_evt_fn();
  end if;
end $$;
select 'BLOCKERS-FIXED';
