//go:build ase_freetds

package sybase

// Operational-surface collector (#1091, B1-B2 of
// specifications/sybase-ase-operational-collector.md). Credential
// material is NEVER collected: sysremotelogins is not read anywhere in
// this file (INV-AOP-01).

import (
	"context"
	"fmt"
	"sort"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectOperational collects the operational-surface area.
func CollectOperational(ctx context.Context, cfg Config) (*migrationsnapshot.OperationalArea, error) {
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" {
		return nil, fmt.Errorf("%w: host/port/user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.OperationalArea{
		SchemaVersion: migrationsnapshot.OperationalAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return area, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()

	// B1 — remote servers verbatim, credential-free.
	rs, err := conn.Exec(`select srvname, srvnetname, srvclass from master..sysservers`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("sysservers: %v", err)
		return area, nil
	}
	for rs[0].Next() {
		var s migrationsnapshot.RemoteServer
		if err := rs[0].Scan(&s.Name, &s.NetName, &s.Class); err != nil {
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("sysservers scan: %v", err)
			area.RemoteServers = nil
			return area, nil
		}
		area.RemoteServers = append(area.RemoteServers, s)
	}
	sort.Slice(area.RemoteServers, func(i, j int) bool {
		return area.RemoteServers[i].Name < area.RemoteServers[j].Name
	})

	// B2 — Job Scheduler presence: component absence is a named gap,
	// never an empty "no jobs" claim (INV-AOP-03).
	rs, err = conn.Exec(`select count(*) from master..sysdatabases where name = 'sybmgmtdb'`)
	if err != nil {
		area.Jobs = migrationsnapshot.JobsScope{
			Status:       migrationsnapshot.StatusUnavailable,
			StatusDetail: fmt.Sprintf("Job Scheduler presence check: %v", err),
		}
		return area, nil
	}
	present := 0
	if rs[0].Next() {
		if err := rs[0].Scan(&present); err != nil {
			area.Jobs = migrationsnapshot.JobsScope{
				Status:       migrationsnapshot.StatusUnavailable,
				StatusDetail: fmt.Sprintf("Job Scheduler presence scan: %v", err),
			}
			return area, nil
		}
	}
	if present == 0 {
		area.Jobs = migrationsnapshot.JobsScope{
			Status:       migrationsnapshot.StatusUnavailable,
			StatusDetail: "Job Scheduler component not installed (no sybmgmtdb)",
		}
	} else {
		// Enumeration is the next increment; an installed component is
		// classified explicitly, never silently claimed collected.
		area.Jobs = migrationsnapshot.JobsScope{
			Status:       migrationsnapshot.StatusUnavailable,
			StatusDetail: "Job Scheduler installed; jobs enumeration not yet collected (next increment)",
		}
	}
	return area, nil
}
