package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// OperationalAreaSchemaVersion identifies the operational-surface area
// (#1091): remote-server dependencies and scheduled-work state — the
// operational surface a migration must re-home. No credential material
// ever appears (epic #1084; sysremotelogins is never read).
const OperationalAreaSchemaVersion = "operational-surface.v1"

// OperationalArea is the operational-surface area payload.
type OperationalArea struct {
	SchemaVersion string         `json:"schema_version"`
	Status        AreaStatus     `json:"status"`
	StatusDetail  string         `json:"status_detail,omitempty"`
	RemoteServers []RemoteServer `json:"remote_servers"`
	Jobs          JobsScope      `json:"jobs"`
}

// RemoteServer is one remote-server/db-link entry, verbatim,
// credential-free (ASE sysservers; Oracle ALL_DB_LINKS #1083).
type RemoteServer struct {
	Name    string `json:"name"`
	NetName string `json:"net_name"`
	// Class is the engine's server class as reported; absent when the
	// catalog reports null.
	Class *int `json:"class,omitempty"`
	// User is the link's connected username (Oracle; never a password).
	User string `json:"user,omitempty"`
}

// JobsScope is the scheduled-work state. For engines where component
// absence is detectable (ASE Job Scheduler), absence is a named gap,
// never an empty success (INV-AOP-03); for engines where jobs are
// first-class dictionary rows (Oracle #1083), Jobs enumerates them and
// an empty list under a collected status IS establishable.
type JobsScope struct {
	Status       AreaStatus     `json:"status"`
	StatusDetail string         `json:"status_detail,omitempty"`
	Jobs         []ScheduledJob `json:"jobs,omitempty"`
}

// ScheduledJob is one scheduler job with its verbatim action (#1083).
type ScheduledJob struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Enabled  bool   `json:"enabled"`
	Schedule string `json:"schedule,omitempty"`
	Action   string `json:"action,omitempty"`
}

// ItemCount returns the number of remote-server entries.
func (a OperationalArea) ItemCount() int { return len(a.RemoteServers) }

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a OperationalArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.RemoteServers = make([]RemoteServer, len(a.RemoteServers))
	copy(c.RemoteServers, a.RemoteServers)
	sort.Slice(c.RemoteServers, func(i, j int) bool { return c.RemoteServers[i].Name < c.RemoteServers[j].Name })
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
