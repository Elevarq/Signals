-- #1077 increment 4 fixtures (apply as ELEVARQ_MIGRATION): mview,
-- synonym, comments.
declare n number; begin
  select count(*) into n from user_mviews where mview_name='WARD_CENSUS_MV';
  if n = 0 then execute immediate 'create materialized view ward_census_mv refresh complete on demand as select ward, count(*) n from admissions group by ward'; end if;
  select count(*) into n from user_synonyms where synonym_name='PATIENTS_SYN';
  if n = 0 then execute immediate 'create synonym patients_syn for patients'; end if;
end;
/
comment on table patients is 'Master patient index';
comment on column patients.mrn is 'Medical record number';
select 'FIXED' from dual;
exit
