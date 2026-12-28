package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// ProceduralAreaSchemaVersion identifies the procedural-source area format.
const ProceduralAreaSchemaVersion = "procedural-source.v1"

// ProceduralArea is the procedural-source area: verbatim routine/trigger
// source with dependencies, in per-database scopes mirroring the structural
// area's classification envelope.
type ProceduralArea struct {
	SchemaVersion string               `json:"schema_version"`
	Status        AreaStatus           `json:"status"`
	StatusDetail  string               `json:"status_detail,omitempty"`
	Databases     []ProceduralDatabase `json:"databases"`
}

// ProceduralDatabase is one database scope.
type ProceduralDatabase struct {
	Name         string             `json:"name"`
	Status       AreaStatus         `json:"status"`
	StatusDetail string             `json:"status_detail,omitempty"`
	Objects      []ProceduralObject `json:"objects"`
	Dependencies []DependencyEdge   `json:"dependencies"`
}

// ProceduralObject is one routine or trigger with verbatim source.
type ProceduralObject struct {
	Database      string   `json:"database"`
	SchemaOrOwner string   `json:"schema_or_owner"`
	Name          string   `json:"name"`
	ObjectType    string   `json:"object_type"`             // procedure | trigger | function | rule | default
	GroupOrdinal  int      `json:"group_ordinal,omitempty"` // ASE procedure groups
	Source        string   `json:"source"`
	SourceDigest  string   `json:"source_digest"`
	Hidden        bool     `json:"hidden"`
	HiddenReason  string   `json:"hidden_reason,omitempty"`
	TriggerTable  string   `json:"trigger_table,omitempty"`
	TriggerEvents []string `json:"trigger_events,omitempty"` // insert|update|delete, sorted
	// Bindings lists where a rule/default object is bound (#1086
	// increment 3, B7); deterministically ordered, absent when unbound.
	Bindings []RuleBinding `json:"bindings,omitempty"`
}

// RuleBinding is one binding edge of a rule or default object.
type RuleBinding struct {
	Kind     string `json:"kind"` // column | user_type
	Table    string `json:"table,omitempty"`
	Column   string `json:"column,omitempty"`
	UserType string `json:"user_type,omitempty"`
}

// DependencyEdge is one declared dependency.
type DependencyEdge struct {
	FromDatabase string `json:"from_database"`
	FromOwner    string `json:"from_owner"`
	From         string `json:"from"`
	ToDatabase   string `json:"to_database"`
	ToOwner      string `json:"to_owner"`
	To           string `json:"to"`
	Reliability  string `json:"reliability"` // declared | resolved | unresolved
}

// ItemCount returns the number of objects across collected scopes.
func (a ProceduralArea) ItemCount() int {
	n := 0
	for _, d := range a.Databases {
		n += len(d.Objects)
	}
	return n
}

// MarshalDeterministic renders the area as canonical bytes with a SHA-256 hex
// digest (contract B5/MES-R003). Ordering: databases by name, objects by
// (database, owner, name, group ordinal), dependencies by all fields, trigger
// events sorted. The receiver is not mutated.
func (a ProceduralArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Databases = make([]ProceduralDatabase, len(a.Databases))
	copy(c.Databases, a.Databases)
	sort.Slice(c.Databases, func(i, j int) bool { return c.Databases[i].Name < c.Databases[j].Name })
	for di := range c.Databases {
		objs := make([]ProceduralObject, len(c.Databases[di].Objects))
		copy(objs, c.Databases[di].Objects)
		for oi := range objs {
			if len(objs[oi].TriggerEvents) > 0 {
				ev := make([]string, len(objs[oi].TriggerEvents))
				copy(ev, objs[oi].TriggerEvents)
				sort.Strings(ev)
				objs[oi].TriggerEvents = ev
			}
		}
		sort.Slice(objs, func(i, j int) bool {
			x, y := objs[i], objs[j]
			if x.Database != y.Database {
				return x.Database < y.Database
			}
			if x.SchemaOrOwner != y.SchemaOrOwner {
				return x.SchemaOrOwner < y.SchemaOrOwner
			}
			if x.Name != y.Name {
				return x.Name < y.Name
			}
			return x.GroupOrdinal < y.GroupOrdinal
		})
		c.Databases[di].Objects = objs
		deps := make([]DependencyEdge, len(c.Databases[di].Dependencies))
		copy(deps, c.Databases[di].Dependencies)
		sort.Slice(deps, func(i, j int) bool {
			x, y := deps[i], deps[j]
			if x.FromDatabase != y.FromDatabase {
				return x.FromDatabase < y.FromDatabase
			}
			if x.FromOwner != y.FromOwner {
				return x.FromOwner < y.FromOwner
			}
			if x.From != y.From {
				return x.From < y.From
			}
			if x.ToDatabase != y.ToDatabase {
				return x.ToDatabase < y.ToDatabase
			}
			if x.ToOwner != y.ToOwner {
				return x.ToOwner < y.ToOwner
			}
			if x.To != y.To {
				return x.To < y.To
			}
			return x.Reliability < y.Reliability
		})
		c.Databases[di].Dependencies = deps
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), nil
}
