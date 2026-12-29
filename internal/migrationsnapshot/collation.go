package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// CollationAreaSchemaVersion identifies the collation-locale area
// (#1129): the database's locale posture, versioned collations, and the
// objects depending on them — the REINDEX-decision inputs for
// PostgreSQL upgrades and OS moves. Facts only; the N->M evaluation is
// downstream (epic #1128 boundary).
const CollationAreaSchemaVersion = "collation-locale.v1"

// CollationArea is the collation-locale area payload.
type CollationArea struct {
	SchemaVersion string          `json:"schema_version"`
	Status        AreaStatus      `json:"status"`
	StatusDetail  string          `json:"status_detail,omitempty"`
	Posture       LocalePosture   `json:"posture"`
	Collations    []CollationFact `json:"collations"`
	// UnversionedCount keeps completeness honest without enumerating
	// the unversioned bulk (B2).
	UnversionedCount int               `json:"unversioned_count"`
	DependentIndexes []CollationDepend `json:"dependent_indexes"`
}

// LocalePosture is the database-level locale identity.
type LocalePosture struct {
	Collate     string `json:"collate"`
	Ctype       string `json:"ctype"`
	Provider    string `json:"provider"` // libc | icu | builtin
	ICULocale   string `json:"icu_locale,omitempty"`
	CollVersion string `json:"collversion,omitempty"`
}

// CollationFact is one versioned pg_collation row.
type CollationFact struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Version  string `json:"version"`
}

// CollationDepend is one collation-dependent index.
type CollationDepend struct {
	Index     string `json:"index"`
	Collation string `json:"collation"`
	Version   string `json:"version,omitempty"`
}

// ItemCount returns the number of dependent-index entries.
func (a CollationArea) ItemCount() int { return len(a.DependentIndexes) }

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a CollationArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Collations = make([]CollationFact, len(a.Collations))
	copy(c.Collations, a.Collations)
	sort.Slice(c.Collations, func(i, j int) bool { return c.Collations[i].Name < c.Collations[j].Name })
	c.DependentIndexes = make([]CollationDepend, len(a.DependentIndexes))
	copy(c.DependentIndexes, a.DependentIndexes)
	sort.Slice(c.DependentIndexes, func(i, j int) bool {
		if c.DependentIndexes[i].Index != c.DependentIndexes[j].Index {
			return c.DependentIndexes[i].Index < c.DependentIndexes[j].Index
		}
		return c.DependentIndexes[i].Collation < c.DependentIndexes[j].Collation
	})
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
