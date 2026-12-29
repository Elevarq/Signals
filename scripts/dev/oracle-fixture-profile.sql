-- #1082: data-profile fixture tables (apply as ELEVARQ_MIGRATION):
-- profile_keyless (no PK, no unique index) and profile_uqix (unique
-- index only), one row each.
declare n number; begin
  select count(*) into n from user_tables where table_name='PROFILE_KEYLESS';
  if n = 0 then execute immediate 'create table profile_keyless (a number not null, b varchar2(8))'; end if;
  select count(*) into n from user_tables where table_name='PROFILE_UQIX';
  if n = 0 then
    execute immediate 'create table profile_uqix (a number not null, b varchar2(8))';
    execute immediate 'create unique index profile_uqix_ix on profile_uqix (a)';
  end if;
end;
/
insert into profile_keyless select 1, 'x' from dual where not exists (select 1 from profile_keyless);
insert into profile_uqix select 1, 'x' from dual where not exists (select 1 from profile_uqix);
commit;
select 'FIXED' from dual;
exit
