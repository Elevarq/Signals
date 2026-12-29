-- #1130: extension-inventory fixture (apply to the target database).
create extension if not exists pg_stat_statements;
select 'EXTENSIONS-FIXED';
