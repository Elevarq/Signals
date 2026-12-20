-- ASE scalar-function fixture (increment 2, #1086). Apply to pubs2:
--   tsql -H localhost -p 5100 -U sa -P <pwd> < scripts/dev/ase-fixture-functions.sql
use pubs2
go
if object_id('full_title') is not null drop function full_title
go
create function full_title(@title_id varchar(6))
returns varchar(140)
as
begin
  declare @t varchar(140)
  select @t = title from titles where title_id = @title_id
  return @t
end
go
