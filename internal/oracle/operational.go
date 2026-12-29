// Operational-surface collector for Oracle (#1083, B1-B2 of
// specifications/oracle-operational-collector.md). Superset territory
// per the parity matrix; credential material never appears
// (INV-OOP-01, needle-tested incl. the committed fixture password).

package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectOperational collects the operational-surface area.
func CollectOperational(ctx context.Context, cfg Config) (*migrationsnapshot.OperationalArea, error) {
	if cfg.Host == "" || cfg.Service == "" || cfg.User == "" || len(cfg.Schemas) == 0 {
		return nil, fmt.Errorf("%w: host, service, user and at least one schema are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.OperationalArea{
		SchemaVersion: migrationsnapshot.OperationalAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		return area, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = db.Close() }()

	schema := cfg.Schemas[0]

	// B2 — db links as remote servers, credential-free (ALL_DB_LINKS
	// never exposes passwords).
	rows, err := db.QueryContext(ctx,
		`select db_link, host, username from all_db_links where owner = :1 order by db_link`, schema)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("all_db_links: %v", err)
		return area, nil
	}
	for rows.Next() {
		var s migrationsnapshot.RemoteServer
		var host, user *string
		if err := rows.Scan(&s.Name, &host, &user); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("all_db_links scan: %v", err)
			area.RemoteServers = nil
			return area, nil
		}
		if host != nil {
			s.NetName = *host
		}
		if user != nil {
			s.User = *user
		}
		area.RemoteServers = append(area.RemoteServers, s)
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("all_db_links close: %v", err)
		return area, nil
	}
	sort.Slice(area.RemoteServers, func(i, j int) bool {
		return area.RemoteServers[i].Name < area.RemoteServers[j].Name
	})

	// B1 — scheduler jobs with verbatim action; an empty list under a
	// collected status IS establishable on Oracle.
	area.Jobs = migrationsnapshot.JobsScope{Status: migrationsnapshot.StatusCollected}
	jrows, err := db.QueryContext(ctx, `
select job_name, job_type, enabled, repeat_interval, job_action
from all_scheduler_jobs where owner = :1 order by job_name`, schema)
	if err != nil {
		area.Jobs = migrationsnapshot.JobsScope{
			Status:       migrationsnapshot.StatusUnavailable,
			StatusDetail: fmt.Sprintf("all_scheduler_jobs: %v", err),
		}
		return area, nil
	}
	for jrows.Next() {
		var j migrationsnapshot.ScheduledJob
		var typ, enabled, interval, action *string
		if err := jrows.Scan(&j.Name, &typ, &enabled, &interval, &action); err != nil {
			_ = jrows.Close()
			area.Jobs = migrationsnapshot.JobsScope{
				Status:       migrationsnapshot.StatusUnavailable,
				StatusDetail: fmt.Sprintf("all_scheduler_jobs scan: %v", err),
			}
			return area, nil
		}
		if typ != nil {
			j.Type = *typ
		}
		j.Enabled = enabled != nil && *enabled == "TRUE"
		if interval != nil {
			j.Schedule = *interval
		}
		if action != nil {
			j.Action = *action
		}
		area.Jobs.Jobs = append(area.Jobs.Jobs, j)
	}
	if err := jrows.Close(); err != nil {
		area.Jobs = migrationsnapshot.JobsScope{
			Status:       migrationsnapshot.StatusUnavailable,
			StatusDetail: fmt.Sprintf("all_scheduler_jobs close: %v", err),
		}
		return area, nil
	}
	sort.Slice(area.Jobs.Jobs, func(i, j int) bool { return area.Jobs.Jobs[i].Name < area.Jobs.Jobs[j].Name })
	return area, nil
}
