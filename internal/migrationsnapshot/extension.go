package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// ExtensionAreaSchemaVersion identifies the extension-inventory area
// (#1130): installed extensions, their upgrade headroom on the source,
// and inter-extension dependencies. Target availability is evaluated
// downstream (epic #1128 boundary; managed-PG epics consume this).
const ExtensionAreaSchemaVersion = "extension-inventory.v1"

// ExtensionArea is the extension-inventory area payload.
type ExtensionArea struct {
	SchemaVersion string          `json:"schema_version"`
	Status        AreaStatus      `json:"status"`
	StatusDetail  string          `json:"status_detail,omitempty"`
	Extensions    []ExtensionFact `json:"extensions"`
	Requires      []ExtensionDep  `json:"requires"`
}

// ExtensionFact is one installed extension.
type ExtensionFact struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Schema      string `json:"schema"`
	Relocatable bool   `json:"relocatable"`
	// Available is the source's default (available) version for the
	// extension; absent when the catalog carries none (never
	// fabricated).
	Available string `json:"available,omitempty"`
}

// ExtensionDep is one requires-edge between extensions.
type ExtensionDep struct {
	Extension string `json:"extension"`
	Requires  string `json:"requires"`
}

// ItemCount returns the number of installed extensions.
func (a ExtensionArea) ItemCount() int { return len(a.Extensions) }

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a ExtensionArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Extensions = make([]ExtensionFact, len(a.Extensions))
	copy(c.Extensions, a.Extensions)
	sort.Slice(c.Extensions, func(i, j int) bool { return c.Extensions[i].Name < c.Extensions[j].Name })
	c.Requires = make([]ExtensionDep, len(a.Requires))
	copy(c.Requires, a.Requires)
	sort.Slice(c.Requires, func(i, j int) bool {
		if c.Requires[i].Extension != c.Requires[j].Extension {
			return c.Requires[i].Extension < c.Requires[j].Extension
		}
		return c.Requires[i].Requires < c.Requires[j].Requires
	})
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
