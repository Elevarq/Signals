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

// RemoteServer is one sysservers entry, verbatim, credential-free.
type RemoteServer struct {
	Name    string `json:"name"`
	NetName string `json:"net_name"`
	// Class is the engine's server class as reported; absent when the
	// catalog reports null.
	Class *int `json:"class,omitempty"`
}

// JobsScope is the Job Scheduler state. Component absence is a named
// gap, never an empty success (INV-AOP-03).
type JobsScope struct {
	Status       AreaStatus `json:"status"`
	StatusDetail string     `json:"status_detail,omitempty"`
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
