package domain

import (
	"crypto/sha1"
	"encoding/hex"
	"slices"
	"strings"
)

const (
	RoleSuper       = "SUPER"
	RoleService     = "SERVICE"
	RoleAdmin       = "ADMIN"
	RoleUser        = "USER"
	RoleLegacyAdmin = "LEGACY_ADMIN"
	RoleLegacyUser  = "LEGACY_USER"
	RoleGuest       = "GUEST"
)

// Product is this service's name in the auth service's `products` claim (auth ADR 0008).
const Product = "smtrack"

// Scope is what a user may see (ADR 0004). The zero value sees nothing.
type Scope struct {
	// Global is SUPER and SERVICE: every tenant.
	Global   bool
	TenantID string
	// AllDepartments is the whole tenant; otherwise only Departments.
	AllDepartments bool
	Departments    []string
}

// SystemScope is for code not acting for a user, such as /adjust.
var SystemScope = Scope{Global: true}

// Location is where a piece of data sits. Empty = not known.
type Location struct{ TenantID, DepartmentID string }

func (s Scope) CanAccess(l Location) bool {
	if s.Global {
		return true
	}
	if s.TenantID == "" || l.TenantID != s.TenantID {
		return false
	}
	return s.AllDepartments || (l.DepartmentID != "" && slices.Contains(s.Departments, l.DepartmentID))
}

// Key stands for the scope in cache keys. It must match the NestJS scopeKey,
// because the legacy worker deletes those keys.
func (s Scope) Key() string {
	if s.Global {
		return "global"
	}
	if s.AllDepartments {
		return "t:" + s.TenantID + ":all"
	}
	ids := slices.Clone(s.Departments)
	slices.Sort(ids)
	sum := sha1.Sum([]byte(strings.Join(ids, ",")))
	return "t:" + s.TenantID + ":" + hex.EncodeToString(sum[:])[:16]
}

// ScopeClaims are the access token claims the scope is computed from.
type ScopeClaims struct {
	Role            string
	TenantID        string
	DepartmentIDs   []string
	DepartmentScope string
}

// ScopeFromClaims reports false when the role needs a tenant and there is none.
// The caller must then refuse, never widen.
func ScopeFromClaims(c ScopeClaims, guestTenantID string) (Scope, bool) {
	switch c.Role {
	case RoleGuest:
		// Guests sign themselves up, so their token's tenant is not trusted.
		if guestTenantID == "" {
			return Scope{}, false
		}
		return Scope{TenantID: guestTenantID, AllDepartments: true}, true
	case RoleSuper, RoleService:
		return Scope{Global: true}, true
	}
	if c.TenantID == "" {
		return Scope{}, false
	}
	if c.Role == RoleAdmin || c.Role == RoleLegacyAdmin || c.DepartmentScope == "ALL" {
		return Scope{TenantID: c.TenantID, AllDepartments: true}, true
	}
	return Scope{TenantID: c.TenantID, Departments: c.DepartmentIDs}, true
}

// Principal is the authenticated user.
type Principal struct {
	ID, Name, Role string
	Scope          Scope
}
