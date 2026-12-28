use master
go
sp_dboption privtest, 'select into', true
go
sp_dboption privtest, 'ddl in tran', true
go
sp_dboption privtest, 'trunc log on chkpt', false
go
select 'OPT', name, status from master..sysdatabases where name = 'privtest'
go
