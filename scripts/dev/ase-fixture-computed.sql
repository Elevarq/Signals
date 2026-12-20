use pubs2
go
if object_id('order_lines') is not null drop table order_lines
go
create table order_lines (
  line_id int identity,
  qty int not null,
  unit_price money not null,
  descr varchar(40) null,
  line_total as qty * unit_price materialized,
  descr_upper as upper(descr)
)
go
select c.name, c.computedcol from syscolumns c where c.id = object_id('order_lines') and c.computedcol is not null
go
select m.text from syscomments m where m.id in (select computedcol from syscolumns where id = object_id('order_lines'))
go
