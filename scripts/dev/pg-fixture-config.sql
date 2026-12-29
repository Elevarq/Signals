-- #1131: config-surface fixture (apply to the target database): one
-- per-database override.
alter database sybase_target set work_mem = '32MB';
select 'CONFIG-FIXED';
