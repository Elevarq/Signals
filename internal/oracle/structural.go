package oracle

import (
	"database/sql"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// ParseDSN parses oracle://user:pass@host:port/service into a Config
// (schemas left empty).
func ParseDSN(dsn string) (Config, error) {
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme != "oracle" || u.User == nil {
		return Config{}, fmt.Errorf("%w: dsn must be oracle://user:pass@host:port/service", ErrInvalidConfig)
	}
	port := 1521
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil {
			return Config{}, fmt.Errorf("%w: port", ErrInvalidConfig)
		}
	}
	pass, _ := u.User.Password()
	return Config{
		Host: u.Hostname(), Port: port,
		Service: strings.TrimPrefix(u.Path, "/"),
		User:    u.User.Username(), Password: pass,
	}, nil
}

func validate(cfg Config) error {
	switch {
	case cfg.Host == "":
		return fmt.Errorf("%w: host is required", ErrInvalidConfig)
	case cfg.Service == "":
		return fmt.Errorf("%w: service is required", ErrInvalidConfig)
	case cfg.User == "":
		return fmt.Errorf("%w: user is required", ErrInvalidConfig)
	case len(cfg.Schemas) == 0:
		return fmt.Errorf("%w: schemas is required", ErrInvalidConfig)
	}
	return nil
}

// renderColumnType renders the dictionary-canonical declared type (B2).
func renderColumnType(r columnRow) string {
	switch r.DataType {
	case "NUMBER":
		switch {
		case r.Precision != nil && r.Scale != nil:
			return fmt.Sprintf("NUMBER(%d,%d)", *r.Precision, *r.Scale)
		case r.Precision != nil:
			return fmt.Sprintf("NUMBER(%d)", *r.Precision)
		case r.Scale != nil:
			return fmt.Sprintf("NUMBER(*,%d)", *r.Scale)
		default:
			return "NUMBER"
		}
	case "FLOAT":
		if r.Precision != nil {
			return fmt.Sprintf("FLOAT(%d)", *r.Precision)
		}
		return "FLOAT"
	case "VARCHAR2", "CHAR":
		unit := "BYTE"
		if r.CharUsed == "C" {
			unit = "CHAR"
		}
		return fmt.Sprintf("%s(%d %s)", r.DataType, r.CharLength, unit)
	case "NVARCHAR2", "NCHAR":
		return fmt.Sprintf("%s(%d)", r.DataType, r.CharLength)
	case "RAW":
		return fmt.Sprintf("RAW(%d)", r.DataLength)
	default:
		// DATE, TIMESTAMP(n) [WITH [LOCAL] TIME ZONE], INTERVAL..., CLOB,
		// BLOB, NCLOB, BFILE, LONG, XMLTYPE arrive pre-rendered by the
		// dictionary.
		return r.DataType
	}
}

// Collect gathers the structural-catalog area for the requested schemas
// (B1..B6, INV-OSC-01..03). Read-only dictionary access; identifier filters
// are bind-parameterized.
func Collect(cfg Config) (*migrationsnapshot.StructuralArea, Meta, error) {
	if err := validate(cfg); err != nil {
		return nil, Meta{}, err
	}
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		return nil, Meta{}, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return nil, Meta{}, fmt.Errorf("%w: %v", ErrConnect, err)
	}

	meta, err := collectMeta(db)
	if err != nil {
		return nil, Meta{}, err // charset unreadable refuses collection (spec)
	}

	area := &migrationsnapshot.StructuralArea{
		SchemaVersion:           migrationsnapshot.StructuralAreaSchemaVersion,
		Status:                  migrationsnapshot.StatusCollected,
		Databases:               []migrationsnapshot.Database{},
		ExcludedSystemDatabases: []string{},
	}

	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		var maintained string
		err := db.QueryRow(`select oracle_maintained from all_users where username = :1`, schema).Scan(&maintained)
		switch {
		case err == sql.ErrNoRows:
			area.Databases = append(area.Databases, migrationsnapshot.Database{
				Name: schema, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "schema does not exist",
				Tables:       []migrationsnapshot.Table{},
			})
			continue
		case err != nil:
			return nil, Meta{}, fmt.Errorf("oracle: all_users: %w", err)
		}
		if maintained == "Y" {
			area.ExcludedSystemDatabases = append(area.ExcludedSystemDatabases, schema)
			continue
		}
		scope, err := collectSchema(db, schema)
		if err != nil {
			return nil, Meta{}, err
		}
		if scope.Status == migrationsnapshot.StatusCollected {
			if err := enrichSchema(db, schema, &scope); err != nil {
				return nil, Meta{}, err
			}
			if err := enrichSchemaParity(db, schema, &scope); err != nil {
				return nil, Meta{}, err
			}
			if err := enrichSchemaTypes(db, schema, &scope); err != nil {
				return nil, Meta{}, err
			}
			// B7 (#1096): identity is supplementary — failures and
			// partial reads are NAMED gaps, never silent, never a
			// scope failure.
			if id, gap, err := readOracleIdentity(db); err != nil {
				scope.StatusDetail = "identity unavailable: " + err.Error()
			} else {
				scope.Identity = id
				if gap != "" {
					scope.StatusDetail = gap
				}
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	sort.Strings(area.ExcludedSystemDatabases)
	return area, meta, nil
}

func collectMeta(db *sql.DB) (Meta, error) {
	var m Meta
	if err := db.QueryRow(`select value from nls_database_parameters where parameter = 'NLS_CHARACTERSET'`).Scan(&m.Charset); err != nil {
		return m, fmt.Errorf("oracle: database character set unreadable — refusing unattributed text: %w", err)
	}
	if err := db.QueryRow(`select version_full from product_component_version where rownum = 1`).Scan(&m.ServerVersion); err != nil {
		// Older dictionaries carry VERSION only.
		if err2 := db.QueryRow(`select version from product_component_version where rownum = 1`).Scan(&m.ServerVersion); err2 != nil {
			return m, fmt.Errorf("oracle: server version unreadable: %w", err)
		}
	}
	return m, nil
}

func collectSchema(db *sql.DB, schema string) (migrationsnapshot.Database, error) {
	scope := migrationsnapshot.Database{
		Name: schema, Status: migrationsnapshot.StatusCollected,
		Tables: []migrationsnapshot.Table{},
	}

	external := map[string]bool{}
	rows, err := db.Query(`select table_name from all_external_tables where owner = :1`, schema)
	if err == nil {
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return scope, err
			}
			external[name] = true
		}
		rows.Close()
	}

	type tableRow struct {
		name      string
		temporary string
		iotType   sql.NullString
	}
	var tables []tableRow
	rows, err = db.Query(`select table_name, temporary, iot_type from all_tables where owner = :1 order by table_name`, schema)
	if err != nil {
		if isPrivilegeError(err) {
			scope.Status = migrationsnapshot.StatusInsufficientPrivileges
			scope.StatusDetail = err.Error()
			return scope, nil
		}
		return scope, fmt.Errorf("oracle: all_tables: %w", err)
	}
	for rows.Next() {
		var t tableRow
		if err := rows.Scan(&t.name, &t.temporary, &t.iotType); err != nil {
			rows.Close()
			return scope, err
		}
		// IOT overflow/mapping segments are not tables of their own (B1).
		if t.iotType.Valid && t.iotType.String != "IOT" {
			continue
		}
		tables = append(tables, t)
	}
	if err := rows.Close(); err != nil {
		return scope, err
	}

	for _, t := range tables {
		kind := "heap"
		switch {
		case external[t.name]:
			kind = "external"
		case t.temporary == "Y":
			kind = "temporary"
		case t.iotType.Valid && t.iotType.String == "IOT":
			kind = "index-organized"
		}
		cols, err := collectColumns(db, schema, t.name)
		if err != nil {
			return scope, err
		}
		scope.Tables = append(scope.Tables, migrationsnapshot.Table{
			Database: schema, SchemaOrOwner: schema, Name: t.name,
			Kind: kind, Columns: cols,
		})
	}
	return scope, nil
}

func collectColumns(db *sql.DB, schema, table string) ([]migrationsnapshot.Column, error) {
	rows, err := db.Query(`
		select column_name, data_type, data_precision, data_scale,
		       nvl(char_used, ' '), char_length, data_length, nullable,
		       data_default, hidden_column, virtual_column, identity_column
		from all_tab_cols
		where owner = :1 and table_name = :2 and user_generated = 'YES'
		order by internal_column_id`, schema, table)
	if err != nil {
		return nil, fmt.Errorf("oracle: all_tab_cols: %w", err)
	}
	defer rows.Close()

	var out []migrationsnapshot.Column
	pos := 0
	for rows.Next() {
		var (
			name, charUsed, nullable, hidden, virtual, identity string
			dataType                                            string
			precision, scale                                    sql.NullInt64
			charLen, dataLen                                    int
			dataDefault                                         sql.NullString
		)
		if err := rows.Scan(&name, &dataType, &precision, &scale, &charUsed,
			&charLen, &dataLen, &nullable, &dataDefault, &hidden, &virtual, &identity); err != nil {
			return nil, err
		}
		r := columnRow{DataType: dataType, CharUsed: strings.TrimSpace(charUsed), CharLength: charLen, DataLength: dataLen}
		if precision.Valid {
			p := int(precision.Int64)
			r.Precision = &p
		}
		if scale.Valid {
			s := int(scale.Int64)
			r.Scale = &s
		}
		pos++
		col := migrationsnapshot.Column{
			Name: name, Position: pos,
			DeclaredType:      renderColumnType(r),
			NullableDeclared:  "null",
			NullableEffective: true,
			Identity:          identity == "YES",
			Virtual:           virtual == "YES",
			Invisible:         hidden == "YES",
		}
		if nullable == "N" {
			col.NullableDeclared = "not-null"
			col.NullableEffective = false
		}
		if dataDefault.Valid && strings.TrimSpace(dataDefault.String) != "" {
			col.HasDefault = true
			col.DefaultExpression = strings.TrimRight(dataDefault.String, " \n\t")
		}
		out = append(out, col)
	}
	return out, rows.Err()
}

func isPrivilegeError(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "ORA-00942") || strings.Contains(msg, "ORA-01031")
}
