package oracle

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// wrappedHeader matches the first line of DBMS_DDL/wrap-obfuscated source
// ("procedure secret_billing_adjustment wrapped ...").
var wrappedHeader = regexp.MustCompile(`(?i)^\s*\w+(\s+\S+)?\s+wrapped\b`)

// CollectProcedural gathers the procedural-source area for the requested
// schemas (specifications/oracle-procedural-collector.md B1..B6).
func CollectProcedural(cfg Config) (*migrationsnapshot.ProceduralArea, error) {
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

	area := &migrationsnapshot.ProceduralArea{
		SchemaVersion: migrationsnapshot.ProceduralAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
		Databases:     []migrationsnapshot.ProceduralDatabase{},
	}
	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		var maintained string
		err := db.QueryRow(`select oracle_maintained from all_users where username = :1`, schema).Scan(&maintained)
		switch {
		case err == sql.ErrNoRows:
			area.Databases = append(area.Databases, migrationsnapshot.ProceduralDatabase{
				Name: schema, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "schema does not exist",
				Objects:      []migrationsnapshot.ProceduralObject{},
				Dependencies: []migrationsnapshot.DependencyEdge{},
			})
			continue
		case err != nil:
			return nil, fmt.Errorf("oracle: all_users: %w", err)
		}
		if maintained == "Y" {
			continue // system content, mirrored from the structural collector
		}
		scope, err := collectProceduralSchema(db, schema)
		if err != nil {
			return nil, err
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

func collectProceduralSchema(db *sql.DB, schema string) (migrationsnapshot.ProceduralDatabase, error) {
	scope := migrationsnapshot.ProceduralDatabase{
		Name: schema, Status: migrationsnapshot.StatusCollected,
		Objects:      []migrationsnapshot.ProceduralObject{},
		Dependencies: []migrationsnapshot.DependencyEdge{},
	}

	// B1/B2: verbatim ALL_SOURCE lines per (name, type), in line order.
	rows, err := db.Query(`
		select name, type, text from all_source
		where owner = :1 and type in ('PROCEDURE','FUNCTION','PACKAGE','PACKAGE BODY','TYPE','TYPE BODY')
		order by name, type, line`, schema)
	if err != nil {
		if isPrivilegeError(err) {
			scope.Status = migrationsnapshot.StatusInsufficientPrivileges
			scope.StatusDetail = err.Error()
			return scope, nil
		}
		return scope, fmt.Errorf("oracle: all_source: %w", err)
	}
	type key struct{ name, typ string }
	sources := map[key]*strings.Builder{}
	var order []key
	for rows.Next() {
		var name, typ string
		var text sql.NullString
		if err := rows.Scan(&name, &typ, &text); err != nil {
			rows.Close()
			return scope, err
		}
		k := key{name, strings.ToLower(typ)}
		if _, ok := sources[k]; !ok {
			sources[k] = &strings.Builder{}
			order = append(order, k)
		}
		sources[k].WriteString(text.String)
	}
	if err := rows.Close(); err != nil {
		return scope, err
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].name != order[j].name {
			return order[i].name < order[j].name
		}
		return order[i].typ < order[j].typ
	})
	for _, k := range order {
		src := sources[k].String()
		obj := migrationsnapshot.ProceduralObject{
			Database: schema, SchemaOrOwner: schema,
			Name: k.name, ObjectType: k.typ,
		}
		if wrappedHeader.MatchString(firstLine(src)) {
			// B3: Oracle's hidden-source analog — classified, never dropped.
			obj.Hidden = true
			obj.HiddenReason = "wrapped"
		} else {
			obj.Source = src
		}
		obj.SourceDigest = digestOf(obj.Source)
		scope.Objects = append(scope.Objects, obj)
	}

	// B4: triggers with table bindings and events.
	trows, err := db.Query(`
		select trigger_name, table_name, triggering_event, trigger_body
		from all_triggers where owner = :1 order by trigger_name`, schema)
	if err != nil {
		return scope, fmt.Errorf("oracle: all_triggers: %w", err)
	}
	for trows.Next() {
		var name, table, event string
		var body sql.NullString
		if err := trows.Scan(&name, &table, &event, &body); err != nil {
			trows.Close()
			return scope, err
		}
		var events []string
		for _, e := range strings.Split(event, " OR ") {
			if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
				events = append(events, e)
			}
		}
		sort.Strings(events)
		scope.Objects = append(scope.Objects, migrationsnapshot.ProceduralObject{
			Database: schema, SchemaOrOwner: schema,
			Name: name, ObjectType: "trigger",
			Source: body.String, SourceDigest: digestOf(body.String),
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

	// B5: declared dependency edges within the requested schema.
	drows, err := db.Query(`
		select name, referenced_name from all_dependencies
		where owner = :1 and referenced_owner = :1
		order by name, referenced_name`, schema)
	if err != nil {
		return scope, fmt.Errorf("oracle: all_dependencies: %w", err)
	}
	seen := map[string]bool{}
	for drows.Next() {
		var from, to string
		if err := drows.Scan(&from, &to); err != nil {
			drows.Close()
			return scope, err
		}
		k := from + "\x00" + to
		if seen[k] || from == to {
			continue
		}
		seen[k] = true
		scope.Dependencies = append(scope.Dependencies, migrationsnapshot.DependencyEdge{
			FromDatabase: schema, FromOwner: schema, From: from,
			ToDatabase: schema, ToOwner: schema, To: to,
			Reliability: "declared",
		})
	}
	if err := drows.Close(); err != nil {
		return scope, err
	}
	return scope, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
