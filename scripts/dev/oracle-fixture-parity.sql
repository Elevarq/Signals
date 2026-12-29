-- #1077 increment 4+5 fixtures (apply as ELEVARQ_MIGRATION): mview,
-- synonym, comments, object/collection types, 23ai domain, type body.
declare n number; begin
  select count(*) into n from user_mviews where mview_name='WARD_CENSUS_MV';
  if n = 0 then execute immediate 'create materialized view ward_census_mv refresh complete on demand as select ward, count(*) n from admissions group by ward'; end if;
  select count(*) into n from user_synonyms where synonym_name='PATIENTS_SYN';
  if n = 0 then execute immediate 'create synonym patients_syn for patients'; end if;
  select count(*) into n from user_types where type_name='ADDRESS_T';
  if n = 0 then execute immediate 'create type address_t as object (street varchar2(60), city varchar2(40))'; end if;
  select count(*) into n from user_types where type_name='TAG_LIST_T';
  if n = 0 then execute immediate 'create type tag_list_t as varray(10) of varchar2(20)'; end if;
  select count(*) into n from user_objects where object_type='DOMAIN' and object_name='MRN_D';
  if n = 0 then execute immediate 'create domain mrn_d as varchar2(12) constraint mrn_d_chk check (regexp_like(mrn_d, ''^MRN''))'; end if;
  select count(*) into n from user_types where type_name='MEASURED_T';
  if n = 0 then
    execute immediate 'create type measured_t as object (val number, member function doubled return number)';
    execute immediate 'create type body measured_t as member function doubled return number is begin return val * 2; end; end;';
  end if;
end;
/
comment on table patients is 'Master patient index';
comment on column patients.mrn is 'Medical record number';
select 'FIXED' from dual;
exit
