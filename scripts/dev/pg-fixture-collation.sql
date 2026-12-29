-- #1129: collation-dependency fixture (apply to the target database).
create table if not exists coll_fixture (name text collate "en_US.utf8", plain int);
create index if not exists coll_fixture_name_ix on coll_fixture (name);
select 'COLLATION-FIXED';
