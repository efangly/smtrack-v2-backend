package services

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/adapters/driven/security"
	"github.com/efangly/smtrack-backend/internal/core/domain"
)

func sign(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	require.NoError(t, err)
	return token
}

func access(overrides jwt.MapClaims) jwt.MapClaims {
	c := jwt.MapClaims{"typ": "access", "id": "u1", "name": "n", "role": "USER",
		"tenantId": "t1", "departmentIds": []string{"OPD"}, "products": []string{"smtrack"}}
	for k, v := range overrides {
		if v == nil {
			delete(c, k)
		} else {
			c[k] = v
		}
	}
	return c
}

func TestUser(t *testing.T) {
	auth := NewAuth(security.NewJWT("user-secret", "device-secret"), "demo")
	cases := []struct {
		name     string
		claims   jwt.MapClaims
		write    bool
		kind     domain.Kind
		message  string
		scopeKey string
	}{
		{name: "user sees its departments", claims: access(nil), scopeKey: "t:t1:790cf98517bd5c6f"},
		{name: "admin sees the tenant", claims: access(jwt.MapClaims{"role": "ADMIN"}), scopeKey: "t:t1:all"},
		{name: "service sees everything", claims: access(jwt.MapClaims{"role": "SERVICE", "tenantId": nil}), scopeKey: "global"},
		{name: "guest is pinned to the demo tenant", claims: access(jwt.MapClaims{"role": "GUEST"}), scopeKey: "t:demo:all"},
		{name: "guest cannot write", claims: access(jwt.MapClaims{"role": "GUEST"}), write: true, kind: domain.KindForbidden, message: "guest is read-only"},
		{name: "refresh token", claims: access(jwt.MapClaims{"typ": "refresh"}), kind: domain.KindUnauthorized, message: "invalid token type"},
		{name: "old token", claims: access(jwt.MapClaims{"products": nil}), kind: domain.KindUnauthorized, message: "token has no products"},
		{name: "other product", claims: access(jwt.MapClaims{"products": []string{}}), kind: domain.KindForbidden, message: "product is not enabled for this tenant"},
		{name: "no tenant", claims: access(jwt.MapClaims{"tenantId": nil}), kind: domain.KindUnauthorized, message: "token has no tenant"},
		{name: "expired", claims: access(jwt.MapClaims{"exp": time.Now().Add(-time.Minute).Unix()}), kind: domain.KindUnauthorized, message: "Unauthorized"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := auth.User(sign(t, "user-secret", tc.claims), !tc.write)
			if tc.message == "" {
				require.NoError(t, err)
				assert.Equal(t, tc.scopeKey, p.Scope.Key())
				return
			}
			var de *domain.Error
			require.ErrorAs(t, err, &de)
			assert.Equal(t, tc.kind, de.Kind)
			assert.Equal(t, tc.message, de.Message)
		})
	}
}

func TestSecretsAreNotInterchangeable(t *testing.T) {
	auth := NewAuth(security.NewJWT("user-secret", "device-secret"), "")
	_, err := auth.User(sign(t, "device-secret", access(nil)), true)
	assert.Error(t, err)
	_, err = auth.Device(sign(t, "user-secret", jwt.MapClaims{"sn": "A"}))
	assert.Error(t, err)

	serial, err := auth.Device(sign(t, "device-secret", jwt.MapClaims{"sn": "A"}))
	require.NoError(t, err)
	assert.Equal(t, "A", serial)
}

func TestScopeCanAccess(t *testing.T) {
	scope := domain.Scope{TenantID: "t1", Departments: []string{"OPD"}}
	assert.True(t, scope.CanAccess(domain.Location{TenantID: "t1", DepartmentID: "OPD"}))
	assert.False(t, scope.CanAccess(domain.Location{TenantID: "t1", DepartmentID: "ICU"}))
	assert.False(t, scope.CanAccess(domain.Location{TenantID: "t2", DepartmentID: "OPD"}))
	assert.False(t, domain.Scope{}.CanAccess(domain.Location{}))
}
