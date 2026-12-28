use pubs2
go
if object_id('meta_keyless') is not null drop table meta_keyless
go
if object_id('meta_keyed') is not null drop table meta_keyed
go
create table meta_keyless (a int not null, b varchar(8) null)
go
create table meta_keyed (a int not null, b varchar(8) null)
go
create unique index ix_meta_keyed on meta_keyed (a)
go
insert meta_keyless values (1, 'x')
go
insert meta_keyed values (1, 'x')
go
select 'KL', name from sysobjects where name like 'meta_key%'
go
