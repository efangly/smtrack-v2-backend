// Package services holds the use cases.
package services

import (
	"slices"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type Auth struct {
	tokens        ports.TokenVerifier
	guestTenantID string
}

func NewAuth(tokens ports.TokenVerifier, guestTenantID string) *Auth {
	return &Auth{tokens: tokens, guestTenantID: guestTenantID}
}

// User authenticates an access token. readOnly tells whether the request only
// reads, which is all a guest may do.
func (a *Auth) User(token string, readOnly bool) (domain.Principal, error) {
	var none domain.Principal
	c, err := a.tokens.VerifyUser(token)
	if err != nil {
		return none, domain.Unauthorized("Unauthorized")
	}
	if c.Type != "access" {
		return none, domain.Unauthorized("invalid token type")
	}
	// No claim is an old token: 401 makes the client refresh. A claim without
	// this product is 403, or the client would refresh in a loop and log out.
	if c.Products == nil {
		return none, domain.Unauthorized("token has no products")
	}
	if !slices.Contains(c.Products, domain.Product) {
		return none, domain.Forbidden("product is not enabled for this tenant")
	}
	guest := c.Role == domain.RoleGuest
	if guest && !readOnly {
		return none, domain.Forbidden("guest is read-only")
	}
	scope, ok := domain.ScopeFromClaims(domain.ScopeClaims{
		Role: c.Role, TenantID: c.TenantID,
		DepartmentIDs: c.DepartmentIDs, DepartmentScope: c.DepartmentScope,
	}, a.guestTenantID)
	if !ok {
		if guest {
			return none, domain.Forbidden("guest access is not available")
		}
		return none, domain.Unauthorized("token has no tenant")
	}
	return domain.Principal{ID: c.ID, Name: c.Name, Role: c.Role, Scope: scope}, nil
}

// Device authenticates a box and returns its serial.
func (a *Auth) Device(token string) (string, error) {
	serial, err := a.tokens.VerifyDevice(token)
	if err != nil {
		return "", domain.Unauthorized("Unauthorized")
	}
	return serial, nil
}
