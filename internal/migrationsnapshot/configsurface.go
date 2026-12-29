package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// ConfigSurfaceAreaSchemaVersion identifies the config-surface area
// (#1131): the non-default configuration surface with source
// attribution — the inputs for evaluating removed/renamed/
// default-changed parameters against any target major (downstream,
// epic #1128 boundary).
const ConfigSurfaceAreaSchemaVersion = "config-surface.v1"

// ConfigSurfaceArea is the config-surface area payload.
type ConfigSurfaceArea struct {
	SchemaVersion string         `json:"schema_version"`
	Status        AreaStatus     `json:"status"`
	StatusDetail  string         `json:"status_detail,omitempty"`
	Settings      []SettingFact  `json:"settings"`
	Overrides     []SettingScope `json:"overrides"`
	// Preload is shared_preload_libraries, ALWAYS recorded (B4).
	Preload SettingFact `json:"preload"`
}

// SettingFact is one setting with verbatim value and attribution.
type SettingFact struct {
	Name           string `json:"name"`
	Setting        string `json:"setting"`
	Unit           string `json:"unit,omitempty"`
	Source         string `json:"source"`
	BootVal        string `json:"boot_val,omitempty"`
	PendingRestart bool   `json:"pending_restart,omitempty"`
	SourceFile     string `json:"source_file,omitempty"`
	SourceLine     int    `json:"source_line,omitempty"`
	Applied        *bool  `json:"applied,omitempty"`
}

// SettingScope is one per-database/per-role override.
type SettingScope struct {
	Database  string   `json:"database,omitempty"` // "" = all
	Role      string   `json:"role,omitempty"`     // "" = all
	SetConfig []string `json:"setconfig"`
}

// ItemCount returns the number of non-default settings.
func (a ConfigSurfaceArea) ItemCount() int { return len(a.Settings) }

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a ConfigSurfaceArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Settings = make([]SettingFact, len(a.Settings))
	copy(c.Settings, a.Settings)
	sort.Slice(c.Settings, func(i, j int) bool { return c.Settings[i].Name < c.Settings[j].Name })
	c.Overrides = make([]SettingScope, len(a.Overrides))
	copy(c.Overrides, a.Overrides)
	sort.Slice(c.Overrides, func(i, j int) bool {
		if c.Overrides[i].Database != c.Overrides[j].Database {
			return c.Overrides[i].Database < c.Overrides[j].Database
		}
		return c.Overrides[i].Role < c.Overrides[j].Role
	})
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
