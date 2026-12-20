use pubs2
go
if not exists (select 1 from sysusers where name = 'accounting') exec sp_addgroup accounting
go
grant update on titles to accounting
go
grant select, insert on sales to accounting
go
grant execute on byroyalty to public
go
select u.name, u.uid, u.gid from sysusers u where u.name in ('dbo','public','accounting','guest')
go
select p.id, object_name(p.id), p.uid, user_name(p.uid), p.action, p.protecttype, p.grantor from sysprotects p where p.id in (object_id('titles'), object_id('sales'), object_id('byroyalty'))
go
