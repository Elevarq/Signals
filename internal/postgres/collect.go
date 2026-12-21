package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// ParseDSN parses postgres://user:pass@host:port/dbname into a Config
// (schemas left empty).
func ParseDSN(dsn string) (Config, error) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.User == nil {
		return Config{}, fmt.Errorf("%w: dsn must be postgres://user:pass@host:port/dbname", ErrInvalidConfig)
	}
	port := 5432
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil {
			return Config{}, fmt.Errorf("%w: port", ErrInvalidConfig)
		}
	}
	pass, _ := u.User.Password()
	return Config{
		Host: u.Hostname(), Port: port,
		DBName: strings.TrimPrefix(u.Path, "/"),
		User:   u.User.Username(), Password: pass,
	}, nil
}

// openDB opens and verifies one connection (shared by the collectors).
func openDB(cfg Config) (*sql.DB, error) {
	dsn := fmt.Sprintf("postgres://%s:%s@%s:%d/%s",
		url.QueryEscape(cfg.User), url.QueryEscape(cfg.Password), cfg.Host, cfg.Port, url.PathEscape(cfg.DBName))
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	if err := db.PingContext(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	return db, nil
}

func validate(cfg Config) error {
	switch {
	case cfg.Host == "":
		return fmt.Errorf("%w: host is required", ErrInvalidConfig)
	case cfg.DBName == "":
		return fmt.Errorf("%w: dbname is required", ErrInvalidConfig)
	case cfg.User == "":
		return fmt.Errorf("%w: user is required", ErrInvalidConfig)
	case len(cfg.Schemas) == 0:
		return fmt.Errorf("%w: schemas is required", ErrInvalidConfig)
	}
	return nil
}

func isSystemSchema(name string) bool {
	return name == "pg_catalog" || name == "information_schema" || strings.HasPrefix(name, "pg_toast")
}

// Collect gathers both contract areas over one connection
// (specifications/postgres-structural-collector.md). Catalog and definition
// functions only — no customer rows (INV-PGC-03).
func Collect(cfg Config) (*migrationsnapshot.StructuralArea, *migrationsnapshot.ProceduralArea, Meta, error) {
	if err := validate(cfg); err != nil {
		return nil, nil, Meta{}, err
	}
	db, err := openDB(cfg)
	if err != nil {
		return nil, nil, Meta{}, err
	}
	defer db.Close()

	var meta Meta
	if err := db.QueryRow(`show server_version`).Scan(&meta.ServerVersion); err != nil {
		return nil, nil, Meta{}, fmt.Errorf("postgres: server version unreadable: %w", err)
	}
	if err := db.QueryRow(`show server_encoding`).Scan(&meta.Encoding); err != nil {
		return nil, nil, Meta{}, fmt.Errorf("postgres: server encoding unreadable — refusing unattributed text: %w", err)
	}

	st := &migrationsnapshot.StructuralArea{
		SchemaVersion:           migrationsnapshot.StructuralAreaSchemaVersion,
		Status:                  migrationsnapshot.StatusCollected,
		Databases:               []migrationsnapshot.Database{},
		ExcludedSystemDatabases: []string{},
	}
	pr := &migrationsnapshot.ProceduralArea{
		SchemaVersion: migrationsnapshot.ProceduralAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
		Databases:     []migrationsnapshot.ProceduralDatabase{},
	}

	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		if isSystemSchema(schema) {
			st.ExcludedSystemDatabases = append(st.ExcludedSystemDatabases, schema)
			continue
		}
		var exists bool
		if err := db.QueryRow(`select exists (select 1 from pg_namespace where nspname = $1)`, schema).Scan(&exists); err != nil {
			return nil, nil, Meta{}, fmt.Errorf("postgres: pg_namespace: %w", err)
		}
		if !exists {
			st.Databases = append(st.Databases, migrationsnapshot.Database{
				Name: schema, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "schema does not exist",
				Tables:       []migrationsnapshot.Table{},
			})
			pr.Databases = append(pr.Databases, migrationsnapshot.ProceduralDatabase{
				Name: schema, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "schema does not exist",
				Objects:      []migrationsnapshot.ProceduralObject{},
				Dependencies: []migrationsnapshot.DependencyEdge{},
			})
			continue
		}
		stScope, err := collectStructuralSchema(db, schema)
		if err != nil {
			return nil, nil, Meta{}, err
		}
		prScope, err := collectProceduralSchema(db, schema)
		if err != nil {
			return nil, nil, Meta{}, err
		}
		st.Databases = append(st.Databases, stScope)
		pr.Databases = append(pr.Databases, prScope)
	}
	sort.Strings(st.ExcludedSystemDatabases)
	return st, pr, meta, nil
}

func collectStructuralSchema(db *sql.DB, schema string) (migrationsnapshot.Database, error) {
	scope := migrationsnapshot.Database{
		Name: schema, Status: migrationsnapshot.StatusCollected,
		Tables: []migrationsnapshot.Table{},
	}

	rows, err := db.Query(`
		select c.relname, c.relkind::text, c.oid
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and c.relkind in ('r','p','f')
		order by c.relname`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: pg_class: %w", err)
	}
	type rel struct {
		name, kind string
		oid        uint32
	}
	var rels []rel
	for rows.Next() {
		var r rel
		if err := rows.Scan(&r.name, &r.kind, &r.oid); err != nil {
			rows.Close()
			return scope, err
		}
		rels = append(rels, r)
	}
	if err := rows.Close(); err != nil {
		return scope, err
	}

	for _, r := range rels {
		kind := map[string]string{"r": "heap", "p": "partitioned", "f": "foreign"}[r.kind]
		tbl := migrationsnapshot.Table{
			Database: schema, SchemaOrOwner: schema, Name: r.name, Kind: kind,
		}
		if err := collectColumns(db, r.oid, &tbl); err != nil {
			return scope, err
		}
		if err := collectConstraints(db, r.oid, &tbl); err != nil {
			return scope, err
		}
		if err := collectIndexes(db, r.oid, &tbl); err != nil {
			return scope, err
		}
		scope.Tables = append(scope.Tables, tbl)
	}

	vrows, err := db.Query(`
		select c.relname, pg_get_viewdef(c.oid, true)
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and c.relkind = 'v'
		order by c.relname`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: views: %w", err)
	}
	for vrows.Next() {
		var name, def string
		if err := vrows.Scan(&name, &def); err != nil {
			vrows.Close()
			return scope, err
		}
		scope.Views = append(scope.Views, migrationsnapshot.View{
			Database: schema, SchemaOrOwner: schema, Name: name,
			Definition: def, SourceDigest: digestOf(def),
		})
	}
	return scope, vrows.Close()
}

func collectColumns(db *sql.DB, oid uint32, tbl *migrationsnapshot.Table) error {
	rows, err := db.Query(`
		select a.attname, a.attnum,
		       format_type(a.atttypid, a.atttypmod),
		       a.attnotnull, a.attidentity::text, a.attgenerated::text,
		       coalesce(pg_get_expr(d.adbin, d.adrelid), '')
		from pg_attribute a
		left join pg_attrdef d on d.adrelid = a.attrelid and d.adnum = a.attnum
		where a.attrelid = $1 and a.attnum > 0 and not a.attisdropped
		order by a.attnum`, oid)
	if err != nil {
		return fmt.Errorf("postgres: pg_attribute: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, typ, identity, generated, def string
		var num int
		var notNull bool
		if err := rows.Scan(&name, &num, &typ, &notNull, &identity, &generated, &def); err != nil {
			return err
		}
		col := migrationsnapshot.Column{
			Name: name, Position: num, DeclaredType: typ,
			NullableDeclared:  "null",
			NullableEffective: true,
			Identity:          identity == "a" || identity == "d",
		}
		if notNull {
			col.NullableDeclared, col.NullableEffective = "not-null", false
		}
		if def != "" {
			col.HasDefault = true
			col.DefaultExpression = def
		}
		if generated == "s" {
			col.Virtual = true // generated column: expression travels as default
			col.HasDefault = true
		}
		tbl.Columns = append(tbl.Columns, col)
	}
	return rows.Err()
}

func collectConstraints(db *sql.DB, oid uint32, tbl *migrationsnapshot.Table) error {
	rows, err := db.Query(`
		select con.conname, con.contype::text,
		       coalesce((select array_agg(a.attname order by k.ord)
		                 from unnest(con.conkey) with ordinality k(attnum, ord)
		                 join pg_attribute a on a.attrelid = con.conrelid and a.attnum = k.attnum), '{}'),
		       coalesce(ref.relname, ''), coalesce(refns.nspname, ''),
		       coalesce((select array_agg(a.attname order by k.ord)
		                 from unnest(con.confkey) with ordinality k(attnum, ord)
		                 join pg_attribute a on a.attrelid = con.confrelid and a.attnum = k.attnum), '{}'),
		       pg_get_constraintdef(con.oid)
		from pg_constraint con
		left join pg_class ref on ref.oid = con.confrelid
		left join pg_namespace refns on refns.oid = ref.relnamespace
		where con.conrelid = $1
		order by con.conname`, oid)
	if err != nil {
		return fmt.Errorf("postgres: pg_constraint: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, ctype, refTable, refSchema, def string
		var cols, refCols []string
		if err := rows.Scan(&name, &ctype, pgArray(&cols), &refTable, &refSchema, pgArray(&refCols), &def); err != nil {
			return err
		}
		switch ctype {
		case "p":
			tbl.PrimaryKey = &migrationsnapshot.Key{Name: name, Columns: cols}
		case "f":
			tbl.ForeignKeys = append(tbl.ForeignKeys, migrationsnapshot.ForeignKey{
				Name: name, Columns: cols,
				RefDatabase: refSchema, RefOwner: refSchema, RefTable: refTable, RefColumns: refCols,
			})
		case "c":
			tbl.Checks = append(tbl.Checks, migrationsnapshot.Check{Name: name, Expression: def})
		case "u":
			tbl.Indexes = append(tbl.Indexes, migrationsnapshot.Index{Name: name, Unique: true, Columns: cols})
		}
	}
	return rows.Err()
}

func collectIndexes(db *sql.DB, oid uint32, tbl *migrationsnapshot.Table) error {
	rows, err := db.Query(`
		select ic.relname, ix.indisunique,
		       coalesce((select array_agg(a.attname order by k.ord)
		                 from unnest(ix.indkey::int2[]) with ordinality k(attnum, ord)
		                 join pg_attribute a on a.attrelid = ix.indrelid and a.attnum = k.attnum
		                 where k.attnum > 0), '{}')
		from pg_index ix
		join pg_class ic on ic.oid = ix.indexrelid
		where ix.indrelid = $1 and not ix.indisprimary
		  and not exists (select 1 from pg_constraint c where c.conindid = ix.indexrelid)
		order by ic.relname`, oid)
	if err != nil {
		return fmt.Errorf("postgres: pg_index: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var unique bool
		var cols []string
		if err := rows.Scan(&name, &unique, pgArray(&cols)); err != nil {
			return err
		}
		tbl.Indexes = append(tbl.Indexes, migrationsnapshot.Index{Name: name, Unique: unique, Columns: cols})
	}
	return rows.Err()
}

func collectProceduralSchema(db *sql.DB, schema string) (migrationsnapshot.ProceduralDatabase, error) {
	scope := migrationsnapshot.ProceduralDatabase{
		Name: schema, Status: migrationsnapshot.StatusCollected,
		Objects:      []migrationsnapshot.ProceduralObject{},
		Dependencies: []migrationsnapshot.DependencyEdge{},
	}

	rows, err := db.Query(`
		select p.proname, p.prokind::text, pg_get_functiondef(p.oid)
		from pg_proc p join pg_namespace n on n.oid = p.pronamespace
		where n.nspname = $1 and p.prokind in ('f','p')
		order by p.proname, p.oid`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: pg_proc: %w", err)
	}
	for rows.Next() {
		var name, kind, src string
		if err := rows.Scan(&name, &kind, &src); err != nil {
			rows.Close()
			return scope, err
		}
		objType := "function"
		if kind == "p" {
			objType = "procedure"
		}
		scope.Objects = append(scope.Objects, migrationsnapshot.ProceduralObject{
			Database: schema, SchemaOrOwner: schema, Name: name, ObjectType: objType,
			Source: src, SourceDigest: digestOf(src),
		})
	}
	if err := rows.Close(); err != nil {
		return scope, err
	}

	trows, err := db.Query(`
		select t.tgname, c.relname, pg_get_triggerdef(t.oid), t.tgtype
		from pg_trigger t
		join pg_class c on c.oid = t.tgrelid
		join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and not t.tgisinternal
		order by t.tgname`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: pg_trigger: %w", err)
	}
	for trows.Next() {
		var name, table, def string
		var tgtype int
		if err := trows.Scan(&name, &table, &def, &tgtype); err != nil {
			trows.Close()
			return scope, err
		}
		var events []string
		if tgtype&4 != 0 {
			events = append(events, "insert")
		}
		if tgtype&8 != 0 {
			events = append(events, "delete")
		}
		if tgtype&16 != 0 {
			events = append(events, "update")
		}
		sort.Strings(events)
		scope.Objects = append(scope.Objects, migrationsnapshot.ProceduralObject{
			Database: schema, SchemaOrOwner: schema, Name: name, ObjectType: "trigger",
			Source: def, SourceDigest: digestOf(def),
			TriggerTable: table, TriggerEvents: events,
		})
	}
	if err := trows.Close(); err != nil {
		return scope, err
	}
	sort.Slice(scope.Objects, func(i, j int) bool {
		a, b := scope.Objects[i], scope.Objects[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ObjectType < b.ObjectType
	})

	// Edges PostgreSQL records (spec: views via rewrite; SQL-body functions):
	// both land in pg_depend against pg_class/pg_proc entries of this schema.
	drows, err := db.Query(`
		select distinct src.relname, ref.relname
		from pg_depend d
		join pg_rewrite rw on rw.oid = d.objid and d.classid = 'pg_rewrite'::regclass
		join pg_class src on src.oid = rw.ev_class
		join pg_class ref on ref.oid = d.refobjid and d.refclassid = 'pg_class'::regclass
		join pg_namespace n on n.oid = src.relnamespace
		where n.nspname = $1 and src.relkind = 'v' and ref.relkind in ('r','p','f') and src.oid <> ref.oid
		union
		select distinct p.proname, ref.relname
		from pg_depend d
		join pg_proc p on p.oid = d.objid and d.classid = 'pg_proc'::regclass
		join pg_class ref on ref.oid = d.refobjid and d.refclassid = 'pg_class'::regclass
		join pg_namespace n on n.oid = p.pronamespace
		where n.nspname = $1 and ref.relkind in ('r','p','f')
		order by 1, 2`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: pg_depend: %w", err)
	}
	for drows.Next() {
		var from, to string
		if err := drows.Scan(&from, &to); err != nil {
			drows.Close()
			return scope, err
		}
		scope.Dependencies = append(scope.Dependencies, migrationsnapshot.DependencyEdge{
			FromDatabase: schema, FromOwner: schema, From: from,
			ToDatabase: schema, ToOwner: schema, To: to,
			Reliability: "declared",
		})
	}
	return scope, drows.Close()
}

// pgArray scans a text[] column into a []string via pgx's text protocol.
type pgArrayScanner struct{ dst *[]string }

func pgArray(dst *[]string) *pgArrayScanner { return &pgArrayScanner{dst} }

func (s *pgArrayScanner) Scan(v any) error {
	switch t := v.(type) {
	case nil:
		*s.dst = nil
		return nil
	case string:
		return s.parse(t)
	case []byte:
		return s.parse(string(t))
	default:
		return fmt.Errorf("postgres: unexpected array type %T", v)
	}
}

func (s *pgArrayScanner) parse(raw string) error {
	raw = strings.TrimPrefix(strings.TrimSuffix(raw, "}"), "{")
	if raw == "" {
		*s.dst = nil
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.Trim(p, `"`))
	}
	*s.dst = out
	return nil
}

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
