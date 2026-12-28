package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// SecurityAreaSchemaVersion identifies the security-ownership area format
// (#1087/#1079/#1109): who exists, who belongs to what, who may do what,
// and who owns what — the documentation security matrix and the stage-7
// role-mapping evidence.
const SecurityAreaSchemaVersion = "security-ownership.v1"

// SecurityArea is the security-ownership area payload.
type SecurityArea struct {
	SchemaVersion string             `json:"schema_version"`
	Status        AreaStatus         `json:"status"`
	StatusDetail  string             `json:"status_detail,omitempty"`
	Databases     []SecurityDatabase `json:"databases"`
}

// SecurityDatabase is one database/schema scope.
type SecurityDatabase struct {
	Name         string       `json:"name"`
	Status       AreaStatus   `json:"status"`
	StatusDetail string       `json:"status_detail,omitempty"`
	Principals   []Principal  `json:"principals"`
	Memberships  []Membership `json:"memberships,omitempty"`
	Grants       []Grant      `json:"grants"`
	Ownership    []Ownership  `json:"ownership"`
	// Aliases are sp_addalias login->user mappings (#1098 parity);
	// names only, never credential material.
	Aliases []Alias `json:"aliases,omitempty"`
}

// Alias is one sysalternates mapping, name-resolved.
type Alias struct {
	Login string `json:"login"`
	User  string `json:"user"`
}

// Principal is a user, group, role, or login visible in the scope.
type Principal struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // user | group | role | login
}

// Membership records member-of edges (user->group, grantee->role).
type Membership struct {
	Member string `json:"member"`
	Role   string `json:"role"`
}

// Grant is one object-level permission row, verbatim semantics preserved:
// unknown engine action codes render as action-<n>, never dropped.
type Grant struct {
	Grantee    string `json:"grantee"`
	Privilege  string `json:"privilege"`
	ObjectType string `json:"object_type"`
	Object     string `json:"object"`
	Grantor    string `json:"grantor,omitempty"`
	WithGrant  bool   `json:"with_grant,omitempty"`
	State      string `json:"state"` // grant | deny
}

// Ownership records object ownership.
type Ownership struct {
	Object     string `json:"object"`
	ObjectType string `json:"object_type"`
	Owner      string `json:"owner"`
}

// ItemCount returns the number of grant rows across collected scopes.
func (a SecurityArea) ItemCount() int {
	n := 0
	for _, d := range a.Databases {
		n += len(d.Grants)
	}
	return n
}

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a SecurityArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Databases = make([]SecurityDatabase, len(a.Databases))
	copy(c.Databases, a.Databases)
	sort.Slice(c.Databases, func(i, j int) bool { return c.Databases[i].Name < c.Databases[j].Name })
	for di := range c.Databases {
		d := &c.Databases[di]
		sort.Slice(d.Principals, func(i, j int) bool {
			if d.Principals[i].Kind != d.Principals[j].Kind {
				return d.Principals[i].Kind < d.Principals[j].Kind
			}
			return d.Principals[i].Name < d.Principals[j].Name
		})
		sort.Slice(d.Memberships, func(i, j int) bool {
			if d.Memberships[i].Role != d.Memberships[j].Role {
				return d.Memberships[i].Role < d.Memberships[j].Role
			}
			return d.Memberships[i].Member < d.Memberships[j].Member
		})
		sort.Slice(d.Grants, func(i, j int) bool {
			a, b := d.Grants[i], d.Grants[j]
			if a.Object != b.Object {
				return a.Object < b.Object
			}
			if a.Grantee != b.Grantee {
				return a.Grantee < b.Grantee
			}
			return a.Privilege < b.Privilege
		})
		sort.Slice(d.Ownership, func(i, j int) bool {
			a, b := d.Ownership[i], d.Ownership[j]
			if a.ObjectType != b.ObjectType {
				return a.ObjectType < b.ObjectType
			}
			return a.Object < b.Object
		})
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
