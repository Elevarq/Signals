use pubs2
go
if object_id('meta_child') is not null drop table meta_child
go
if object_id('meta_parent') is not null drop table meta_parent
go
if object_id('meta_locked') is not null drop table meta_locked
go
create table meta_parent (k int primary key)
go
create table meta_child (
  k int not null,
  constraint fk_meta_parent foreign key (k) references meta_parent (k)
)
go
create table meta_locked (
  line_id int identity,
  tag varchar(10) null
) lock datarows
go
sp_chgattribute meta_locked, 'identity_gap', 250
go
create unique index ix_meta_dup on meta_locked (tag) with ignore_dup_key
go
create index ix_meta_plain on meta_locked (line_id)
go
select 'lock', lockscheme(object_id('meta_locked'))
go
select 'gap', identitygap from sysindexes where id = object_id('meta_locked') and indid <= 1
go
select 'idx', name, status from sysindexes where id = object_id('meta_locked') and indid between 1 and 250
go
