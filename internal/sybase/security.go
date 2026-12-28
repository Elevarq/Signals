//go:build ase_freetds

package sybase

import (
	"context"
	"fmt"
	"sort"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// actionNames maps the sysprotects action codes this increment names;
// anything else renders verbatim as action-<n> (INV-SEC-02).
var actionNames = map[int]string{
	151: "references",
	193: "select",
	195: "insert",
	196: "delete",
	197: "update",
	224: "execute",
}

// CollectSecurity collects the security-ownership area
// (specifications/sybase-ase-security-collector.md): principals,
// memberships, object grants, and ownership per database. Read-only
// catalog access (INV-SEC-03).
func CollectSecurity(ctx context.Context, cfg Config) (*migrationsnapshot.SecurityArea, error) {
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" || len(cfg.Databases) == 0 {
		return nil, fmt.Errorf("%w: host/port/user and at least one database are required", ErrInvalidConfig)
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()
	_ = ctx

	area := &migrationsnapshot.SecurityArea{
		SchemaVersion: migrationsnapshot.SecurityAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
		Databases:     []migrationsnapshot.SecurityDatabase{},
	}
	dbs := append([]string{}, cfg.Databases...)
	sort.Strings(dbs)
	for _, db := range dbs {
		scope, err := collectSecurityDB(conn, db)
		if err != nil {
			return nil, err
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

func collectSecurityDB(conn *freetds.Conn, db string) (migrationsnapshot.SecurityDatabase, error) {
	scope := migrationsnapshot.SecurityDatabase{
		Name: db, Status: migrationsnapshot.StatusCollected,
		Principals: []migrationsnapshot.Principal{},
		Grants:     []migrationsnapshot.Grant{},
		Ownership:  []migrationsnapshot.Ownership{},
	}
	if !identName.MatchString(db) {
		scope.Status = migrationsnapshot.StatusUnavailable
		scope.StatusDetail = "unsupported database identifier"
		return scope, nil
	}
	if _, err := conn.Exec("use " + db); err != nil {
		scope.Status = migrationsnapshot.StatusInsufficientPrivileges
		scope.StatusDetail = err.Error()
		return scope, nil
	}

	// Principals: users and groups from sysusers (a group's gid equals its
	// uid; the user->group edge is the member's gid).
	rs, err := conn.Exec(`select u.name, u.uid, u.gid, g.name
from sysusers u left join sysusers g on g.uid = u.gid and g.uid != u.uid
where u.uid >= 0 order by u.name`)
	if err != nil {
		return scope, fmt.Errorf("sysusers: %w", err)
	}
	for rs[0].Next() {
		var name string
		var uid, gid int
		var group *string
		if err := rs[0].Scan(&name, &uid, &gid, &group); err != nil {
			return scope, err
		}
		kind := "user"
		if uid == gid {
			kind = "group"
		}
		scope.Principals = append(scope.Principals, migrationsnapshot.Principal{Name: name, Kind: kind})
		if group != nil && *group != "" {
			scope.Memberships = append(scope.Memberships, migrationsnapshot.Membership{Member: name, Role: *group})
		}
	}

	// Object grants from sysprotects (known codes named; unknown verbatim).
	rs, err = conn.Exec(`
select user_name(p.uid), p.action, p.protecttype, o.name, o.type, user_name(p.grantor)
from sysprotects p, sysobjects o
where o.id = p.id
order by o.name, p.uid, p.action`)
	if err != nil {
		return scope, fmt.Errorf("sysprotects: %w", err)
	}
	for rs[0].Next() {
		var grantee, object, otype, grantor string
		var action, protecttype int
		if err := rs[0].Scan(&grantee, &action, &protecttype, &object, &otype, &grantor); err != nil {
			return scope, err
		}
		priv, ok := actionNames[action]
		if !ok {
			priv = fmt.Sprintf("action-%d", action)
		}
		g := migrationsnapshot.Grant{
			Grantee: grantee, Privilege: priv,
			ObjectType: objectTypeName(otype), Object: object,
			Grantor: grantor, State: "grant",
		}
		switch protecttype {
		case 0:
			g.WithGrant = true
		case 2:
			g.State = "deny"
		}
		scope.Grants = append(scope.Grants, g)
	}

	// Ownership of user objects.
	rs, err = conn.Exec(`
select o.name, o.type, user_name(o.uid)
from sysobjects o
where o.type in ('U','V','P','SF','TR')
order by o.type, o.name`)
	if err != nil {
		return scope, fmt.Errorf("ownership: %w", err)
	}
	for rs[0].Next() {
		var name, otype, owner string
		if err := rs[0].Scan(&name, &otype, &owner); err != nil {
			return scope, err
		}
		scope.Ownership = append(scope.Ownership, migrationsnapshot.Ownership{
			Object: name, ObjectType: objectTypeName(otype), Owner: owner,
		})
	}

	// Aliases (#1098 parity): sysalternates name-resolved; names only,
	// never credential material.
	rs, err = conn.Exec(`select suser_name(a.suid), user_name(a.altsuid) from sysalternates a`)
	if err != nil {
		return scope, fmt.Errorf("aliases: %w", err)
	}
	for rs[0].Next() {
		var login, user *string
		if err := rs[0].Scan(&login, &user); err != nil {
			return scope, fmt.Errorf("aliases scan: %w", err)
		}
		if login == nil || user == nil {
			continue // dangling suid after a dropped login: no names to report
		}
		scope.Aliases = append(scope.Aliases, migrationsnapshot.Alias{Login: *login, User: *user})
	}
	sort.Slice(scope.Aliases, func(i, j int) bool { return scope.Aliases[i].Login < scope.Aliases[j].Login })
	return scope, nil
}

func objectTypeName(t string) string {
	switch t {
	case "U":
		return "table"
	case "V":
		return "view"
	case "P":
		return "procedure"
	case "SF":
		return "function"
	case "TR":
		return "trigger"
	default:
		return t
	}
}
