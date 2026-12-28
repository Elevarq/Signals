use pubs2
go
if not exists (select 1 from sysusermessages where error = 20001)
  exec sp_addmessage 20001, 'test message for parity'
go
if not exists (select 1 from sysalternates)
  exec sp_addalias lowpriv, dbo
go
select 'MSG', error, description from sysusermessages
go
select 'AL', suser_name(suid), user_name(altsuid) from sysalternates
go
if not exists (select 1 from master..syslogins where name = 'aliastwo')
  exec sp_addlogin aliastwo, 'aliastwo123'
go
if not exists (select 1 from sysalternates a, master..syslogins l where a.suid = l.suid and l.name = 'aliastwo')
  exec sp_addalias aliastwo, dbo
go
select 'AL2', suser_name(suid), user_name(altsuid) from sysalternates
go
