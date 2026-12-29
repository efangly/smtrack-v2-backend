package input

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

func messages(t *testing.T, err error) []string {
	t.Helper()
	var de *domain.Error
	require.ErrorAs(t, err, &de)
	return de.Details
}

// The exact list NestJS answers for an empty device.
func TestCreateDeviceEmpty(t *testing.T) {
	_, err := CreateDevice.Parse(map[string]any{})
	assert.Equal(t, []string{
		"serial should not be empty", "serial must be a string",
		"tenantId should not be empty", "tenantId must be a string",
		"departmentId should not be empty", "departmentId must be a string",
		"staticName should not be empty", "staticName must be a string",
		"status must be a boolean value", "seq must be an integer number",
		"firmware should not be empty", "firmware must be a string",
	}, messages(t, err))
}

func TestPatchKeepsOnlyWhatWasSent(t *testing.T) {
	patch, err := UpdateDevice.Parse(map[string]any{"name": nil, "seq": "4", "status": "false", "bogus": 1.0})
	require.NoError(t, err)
	assert.Equal(t, domain.Patch{"Name": nil, "Seq": 4, "Status": false}, patch)

	_, err = UpdateDevice.Parse(map[string]any{"staticName": ""})
	assert.Equal(t, []string{"staticName should not be empty"}, messages(t, err))
}

func TestPageRequest(t *testing.T) {
	p, failures := PageRequest(map[string]string{})
	assert.Empty(t, failures)
	assert.Equal(t, domain.PageRequest{Page: 1, Limit: 20}, p)

	_, failures = PageRequest(map[string]string{"limit": "0"})
	assert.Equal(t, []string{"limit must not be less than 1"}, failures)
}
