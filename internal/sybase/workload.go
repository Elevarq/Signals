//go:build ase_freetds

package sybase

// Workload-usage collector (#1089, B1-B3 of
// specifications/sybase-ase-workload-collector.md). Capability-gated:
// the mon tables are never queried when the gate fails (INV-AWC-02);
// read-only throughout (INV-AWC-03).

import (
	"context"
	"fmt"
	"sort"
	"strings"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// requiredMonitoringOptions is the exact option set the server names in
// Msg 12052 when refusing monOpenObjectActivity (live-verified).
var requiredMonitoringOptions = []string{
	"enable monitoring",
	"per object statistics active",
	"object lockwait timing",
}

// CollectWorkload collects the workload-usage area.
func CollectWorkload(ctx context.Context, cfg Config) (*migrationsnapshot.WorkloadArea, error) {
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" || len(cfg.Databases) == 0 {
		return nil, fmt.Errorf("%w: host/port/user and at least one database are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.WorkloadArea{
		SchemaVersion: migrationsnapshot.WorkloadAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return area, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()

	// B1 — the capability state is recorded on every outcome.
	var missing []string
	for _, opt := range requiredMonitoringOptions {
		rs, err := conn.Exec(fmt.Sprintf(`
select cu.value from master..sysconfigures co, master..syscurconfigs cu
where co.config = cu.config and co.name = '%s'`, opt))
		if err != nil {
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("monitoring option %s unreadable: %v", opt, err)
			return area, nil
		}
		v := 0
		if rs[0].Next() {
			if err := rs[0].Scan(&v); err != nil {
				area.Status = migrationsnapshot.StatusUnavailable
				area.StatusDetail = fmt.Sprintf("monitoring option %s scan: %v", opt, err)
				return area, nil
			}
		}
		area.MonitoringConfig = append(area.MonitoringConfig, migrationsnapshot.ConfigParameter{Name: opt, Value: v})
		if v != 1 {
			missing = append(missing, opt)
		}
	}

	// B3 — a failed gate is an honest, named gap; no mon table is
	// queried blind.
	if len(missing) > 0 {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = "monitoring disabled; required options off: " + strings.Join(missing, ", ")
		return area, nil
	}

	// B2 — usage evidence per requested database.
	for _, db := range cfg.Databases {
		scope := migrationsnapshot.WorkloadDatabase{Name: db, Status: migrationsnapshot.StatusCollected}
		switch {
		case !identName.MatchString(db):
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "unsupported database identifier"
		default:
			rows, err := collectObjectUsage(conn, db)
			if err != nil {
				// mon_role denial is the expected privilege failure.
				scope.Status = migrationsnapshot.StatusInsufficientPrivileges
				scope.StatusDetail = err.Error()
			} else {
				scope.ObjectUsage = rows
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

// collectObjectUsage reads monOpenObjectActivity for one database.
func collectObjectUsage(conn *freetds.Conn, db string) ([]migrationsnapshot.UsageEntry, error) {
	// db passed identName; counters are volatile MDA values (B2).
	rs, err := conn.Exec(fmt.Sprintf(`
select ObjectName, IndexID, LogicalReads, PhysicalReads, Operations, UsedCount, RowsInserted
from master..monOpenObjectActivity where DBName = '%s'`, db))
	if err != nil {
		return nil, fmt.Errorf("monOpenObjectActivity: %w", err)
	}
	var out []migrationsnapshot.UsageEntry
	for rs[0].Next() {
		var e migrationsnapshot.UsageEntry
		if err := rs[0].Scan(&e.Object, &e.IndexID, &e.LogicalReads, &e.PhysicalReads, &e.Operations, &e.UsedCount, &e.RowsInserted); err != nil {
			return nil, fmt.Errorf("monOpenObjectActivity scan: %w", err)
		}
		e.Object = strings.TrimSpace(e.Object)
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Object != out[j].Object {
			return out[i].Object < out[j].Object
		}
		return out[i].IndexID < out[j].IndexID
	})
	return out, nil
}
