// Package security verifies the tokens of the auth service and of devices.
package security

import (
	"errors"

	"github.com/golang-jwt/jwt/v5"

	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type JWT struct{ userSecret, deviceSecret []byte }

var _ ports.TokenVerifier = (*JWT)(nil)

func NewJWT(userSecret, deviceSecret string) *JWT {
	return &JWT{userSecret: []byte(userSecret), deviceSecret: []byte(deviceSecret)}
}

func parse(token string, secret []byte) (jwt.MapClaims, error) {
	if len(secret) == 0 {
		return nil, errors.New("no secret configured")
	}
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims,
		func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{"HS256", "HS384", "HS512"}))
	return claims, err
}

func (j *JWT) VerifyUser(token string) (ports.UserClaims, error) {
	c, err := parse(token, j.userSecret)
	if err != nil {
		return ports.UserClaims{}, err
	}
	return ports.UserClaims{
		Type:            str(c["typ"]),
		ID:              str(c["id"]),
		Name:            str(c["name"]),
		Role:            str(c["role"]),
		TenantID:        str(c["tenantId"]),
		DepartmentScope: str(c["departmentScope"]),
		DepartmentIDs:   strs(c["departmentIds"]),
		Products:        strs(c["products"]),
	}, nil
}

func (j *JWT) VerifyDevice(token string) (string, error) {
	c, err := parse(token, j.deviceSecret)
	if err != nil {
		return "", err
	}
	return str(c["sn"]), nil
}

func str(v any) string { s, _ := v.(string); return s }

// strs returns nil unless v is a list, keeping only its strings.
func strs(v any) []string {
	items, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
