package postgres

import (
	"database/sql"
	"fmt"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectSecurity collects the security-ownership area for the requested
// schemas (specifications/postgres-security-collector.md). Read-only
// catalog access (INV-PGS-02): aclexplode over stored ACLs and
// pg_get_userbyid lookups only.
func CollectSecurity(cfg Config) (*migrationsnapshot.SecurityArea, error) {
	if err := validate(cfg); err != nil {
		return nil, err
	}
	db, err := openDB(cfg)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	area := &migrationsnapshot.SecurityArea{
		SchemaVersion: migrationsnapshot.SecurityAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
		Databases:     []migrationsnapshot.SecurityDatabase{},
	}
	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		if isSystemSchema(schema) {
			continue
		}
		var exists bool
		if err := db.QueryRow(`select exists (select 1 from pg_namespace where nspname = $1)`, schema).Scan(&exists); err != nil {
			return nil, fmt.Errorf("postgres: pg_namespace: %w", err)
		}
		if !exists {
			area.Databases = append(area.Databases, migrationsnapshot.SecurityDatabase{
				Name: schema, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "schema does not exist",
				Principals:   []migrationsnapshot.Principal{},
				Grants:       []migrationsnapshot.Grant{},
				Ownership:    []migrationsnapshot.Ownership{},
			})
			continue
		}
		scope, err := collectSecuritySchema(db, schema)
		if err != nil {
			return nil, err
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

func collectSecuritySchema(db *sql.DB, schema string) (migrationsnapshot.SecurityDatabase, error) {
	scope := migrationsnapshot.SecurityDatabase{
		Name: schema, Status: migrationsnapshot.StatusCollected,
		Principals: []migrationsnapshot.Principal{},
		Grants:     []migrationsnapshot.Grant{},
		Ownership:  []migrationsnapshot.Ownership{},
	}
	referenced := map[string]bool{}

	// Relation grants (tables, views) + routine grants, one union:
	// aclexplode yields no rows for NULL ACLs — PostgreSQL semantics.
	rows, err := db.Query(`
		select c.relname,
		       case c.relkind when 'v' then 'view' else 'table' end,
		       pg_get_userbyid(a.grantee), a.privilege_type,
		       pg_get_userbyid(a.grantor), a.is_grantable
		from pg_class c
		join pg_namespace n on n.oid = c.relnamespace,
		lateral aclexplode(c.relacl) a
		where n.nspname = $1 and c.relkind in ('r','p','f','v')
		union all
		select p.proname,
		       case p.prokind when 'p' then 'procedure' else 'function' end,
		       pg_get_userbyid(a.grantee), a.privilege_type,
		       pg_get_userbyid(a.grantor), a.is_grantable
		from pg_proc p
		join pg_namespace n on n.oid = p.pronamespace,
		lateral aclexplode(p.proacl) a
		where n.nspname = $1 and p.prokind in ('f','p')
		order by 1, 3, 4`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: acl: %w", err)
	}
	for rows.Next() {
		var object, otype, grantee, priv, grantor string
		var grantable bool
		if err := rows.Scan(&object, &otype, &grantee, &priv, &grantor, &grantable); err != nil {
			rows.Close()
			return scope, err
		}
		scope.Grants = append(scope.Grants, migrationsnapshot.Grant{
			Grantee: grantee, Privilege: lower(priv),
			ObjectType: otype, Object: object,
			Grantor: grantor, WithGrant: grantable, State: "grant",
		})
		referenced[grantee] = true
		referenced[grantor] = true
	}
	if err := rows.Close(); err != nil {
		return scope, err
	}

	orows, err := db.Query(`
		select c.relname,
		       case c.relkind when 'v' then 'view' else 'table' end,
		       pg_get_userbyid(c.relowner)
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and c.relkind in ('r','p','f','v')
		union all
		select p.proname,
		       case p.prokind when 'p' then 'procedure' else 'function' end,
		       pg_get_userbyid(p.proowner)
		from pg_proc p join pg_namespace n on n.oid = p.pronamespace
		where n.nspname = $1 and p.prokind in ('f','p')
		order by 2, 1`, schema)
	if err != nil {
		return scope, fmt.Errorf("postgres: ownership: %w", err)
	}
	for orows.Next() {
		var object, otype, owner string
		if err := orows.Scan(&object, &otype, &owner); err != nil {
			orows.Close()
			return scope, err
		}
		scope.Ownership = append(scope.Ownership, migrationsnapshot.Ownership{
			Object: object, ObjectType: otype, Owner: owner,
		})
		referenced[owner] = true
	}
	if err := orows.Close(); err != nil {
		return scope, err
	}

	// Membership edges touching the referenced set; members of referenced
	// roles are transitive privilege holders and join the principal set.
	mrows, err := db.Query(`
		select m.rolname, r.rolname
		from pg_auth_members am
		join pg_roles m on m.oid = am.member
		join pg_roles r on r.oid = am.roleid
		order by r.rolname, m.rolname`)
	if err != nil {
		return scope, fmt.Errorf("postgres: pg_auth_members: %w", err)
	}
	for mrows.Next() {
		var member, role string
		if err := mrows.Scan(&member, &role); err != nil {
			mrows.Close()
			return scope, err
		}
		if referenced[member] || referenced[role] {
			scope.Memberships = append(scope.Memberships, migrationsnapshot.Membership{Member: member, Role: role})
			referenced[member] = true
			referenced[role] = true
		}
	}
	if err := mrows.Close(); err != nil {
		return scope, err
	}

	// Principals: the roles the scope's evidence touches, kind-classified.
	names := make([]string, 0, len(referenced))
	for n := range referenced {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		var canLogin bool
		err := db.QueryRow(`select rolcanlogin from pg_roles where rolname = $1`, name).Scan(&canLogin)
		if err == sql.ErrNoRows {
			continue // dropped role rendered by id; skip
		}
		if err != nil {
			return scope, fmt.Errorf("postgres: pg_roles: %w", err)
		}
		kind := "role"
		if canLogin {
			kind = "login"
		}
		scope.Principals = append(scope.Principals, migrationsnapshot.Principal{Name: name, Kind: kind})
	}
	return scope, nil
}

func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
