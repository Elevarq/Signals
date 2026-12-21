package oracle

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectSecurity collects the security-ownership area for the requested
// schemas (specifications/oracle-security-collector.md). Read-only
// dictionary access (INV-OSEC-02).
func CollectSecurity(cfg Config) (*migrationsnapshot.SecurityArea, error) {
	if err := validate(cfg); err != nil {
		return nil, err
	}
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConnect, err)
	}

	area := &migrationsnapshot.SecurityArea{
		SchemaVersion: migrationsnapshot.SecurityAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
		Databases:     []migrationsnapshot.SecurityDatabase{},
	}
	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		var maintained string
		err := db.QueryRow(`select oracle_maintained from all_users where username = :1`, schema).Scan(&maintained)
		switch {
		case err == sql.ErrNoRows:
			area.Databases = append(area.Databases, migrationsnapshot.SecurityDatabase{
				Name: schema, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "schema does not exist",
				Principals:   []migrationsnapshot.Principal{},
				Grants:       []migrationsnapshot.Grant{},
				Ownership:    []migrationsnapshot.Ownership{},
			})
			continue
		case err != nil:
			return nil, fmt.Errorf("oracle: all_users: %w", err)
		}
		if maintained == "Y" {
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

var objTypeNames = map[string]string{
	"TABLE": "table", "VIEW": "view", "FUNCTION": "function",
	"PROCEDURE": "procedure", "PACKAGE": "package", "TRIGGER": "trigger",
}

func collectSecuritySchema(db *sql.DB, schema string) (migrationsnapshot.SecurityDatabase, error) {
	scope := migrationsnapshot.SecurityDatabase{
		Name: schema, Status: migrationsnapshot.StatusCollected,
		Principals: []migrationsnapshot.Principal{},
		Grants:     []migrationsnapshot.Grant{},
		Ownership:  []migrationsnapshot.Ownership{},
	}
	referenced := map[string]bool{schema: true}

	rows, err := db.Query(`
		select p.grantee, p.privilege, p.table_name, p.grantor, p.grantable,
		       coalesce(o.object_type, 'TABLE')
		from all_tab_privs p
		left join all_objects o
		  on o.owner = p.table_schema and o.object_name = p.table_name
		 and o.object_type in ('TABLE','VIEW','FUNCTION','PROCEDURE','PACKAGE')
		where p.table_schema = :1
		order by p.table_name, p.grantee, p.privilege`, schema)
	if err != nil {
		return scope, fmt.Errorf("oracle: all_tab_privs: %w", err)
	}
	for rows.Next() {
		var grantee, priv, object, grantor, grantable, otype string
		if err := rows.Scan(&grantee, &priv, &object, &grantor, &grantable, &otype); err != nil {
			rows.Close()
			return scope, err
		}
		name := objTypeNames[otype]
		if name == "" {
			name = strings.ToLower(otype)
		}
		scope.Grants = append(scope.Grants, migrationsnapshot.Grant{
			Grantee: grantee, Privilege: strings.ToLower(priv),
			ObjectType: name, Object: object,
			Grantor: grantor, WithGrant: grantable == "YES", State: "grant",
		})
		referenced[grantee] = true
		referenced[grantor] = true
	}
	if err := rows.Close(); err != nil {
		return scope, err
	}

	orows, err := db.Query(`
		select object_name, object_type, owner from all_objects
		where owner = :1
		  and object_type in ('TABLE','VIEW','FUNCTION','PROCEDURE','PACKAGE','TRIGGER')
		order by object_type, object_name`, schema)
	if err != nil {
		return scope, fmt.Errorf("oracle: all_objects: %w", err)
	}
	for orows.Next() {
		var object, otype, owner string
		if err := orows.Scan(&object, &otype, &owner); err != nil {
			orows.Close()
			return scope, err
		}
		scope.Ownership = append(scope.Ownership, migrationsnapshot.Ownership{
			Object: object, ObjectType: objTypeNames[otype], Owner: owner,
		})
		referenced[owner] = true
	}
	if err := orows.Close(); err != nil {
		return scope, err
	}

	// Memberships only when the dictionary grants visibility; otherwise the
	// limitation is named, never silently omitted (AC-OSEC-02).
	mrows, err := db.Query(`select grantee, granted_role from dba_role_privs order by granted_role, grantee`)
	if err != nil {
		scope.StatusDetail = "role memberships unavailable to this login (DBA_ROLE_PRIVS not readable): " + firstLine(err.Error())
	} else {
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
	}

	// Principals: evidence-bounded, kind user (ALL_USERS) vs role.
	names := make([]string, 0, len(referenced))
	for n := range referenced {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		var cnt int
		if err := db.QueryRow(`select count(*) from all_users where username = :1`, name).Scan(&cnt); err != nil {
			return scope, fmt.Errorf("oracle: all_users: %w", err)
		}
		kind := "role"
		if cnt > 0 {
			kind = "user"
		}
		scope.Principals = append(scope.Principals, migrationsnapshot.Principal{Name: name, Kind: kind})
	}
	return scope, nil
}
