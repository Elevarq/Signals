use pubs2
go
if exists (select 1 from systypes where name = 'meta_code')
begin
  exec sp_unbindrule meta_code
  exec sp_unbindefault meta_code
end
go
if object_id('meta_code_rule') is not null drop rule meta_code_rule
go
if object_id('meta_code_dflt') is not null drop default meta_code_dflt
go
sp_addtype meta_code, 'varchar(8)', 'null'
go
create rule meta_code_rule as @v like '[A-Z]%'
go
create default meta_code_dflt as 'X0000000'
go
sp_bindrule meta_code_rule, meta_code
go
sp_bindefault meta_code_dflt, meta_code
go
select 'UT', ut.name, object_name(ut.domain), object_name(ut.tdefault) from systypes ut where ut.name = 'meta_code'
go
if object_id('meta_unbound_dflt') is not null drop default meta_unbound_dflt
go
create default meta_unbound_dflt as 0
go
