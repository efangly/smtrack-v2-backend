package ports

// UserClaims is a verified access token, before any policy is applied.
type UserClaims struct {
	Type, ID, Name, Role      string
	TenantID, DepartmentScope string
	DepartmentIDs             []string
	// Products is nil when the token has no products list at all.
	Products []string
}

// TokenVerifier checks signatures and expiry only.
type TokenVerifier interface {
	VerifyUser(token string) (UserClaims, error)
	// VerifyDevice returns the box serial.
	VerifyDevice(token string) (serial string, err error)
}
