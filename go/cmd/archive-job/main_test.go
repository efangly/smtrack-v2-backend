package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	command, o, err := parse([]string{"backfill", "--from=2026-01", "--to=2026-06", "--table=log_days,user_audit", "--dry-run"})
	require.NoError(t, err)
	assert.Equal(t, "backfill", command)
	assert.True(t, o.DryRun)
	assert.Equal(t, "2026-01", o.From)
	require.Len(t, o.Tables, 2)

	for want, args := range map[string][]string{
		"unknown command: ":                                   {},
		"unknown command: bogus":                              {"bogus"},
		"unknown option: --force":                             {"export-and-drop", "--force"},
		"unknown table: users":                                {"export-and-drop", "--table=users"},
		"--table is not valid for cleanup-restored":           {"cleanup-restored", "--table=log_days"},
		"--from is only valid for backfill and verify":        {"export-and-drop", "--from=2026-01"},
		`--from must be YYYY-MM, got "2026-13"`:               {"backfill", "--from=2026-13"},
		"--from (2026-06) is after --to (2026-01)":            {"backfill", "--from=2026-06", "--to=2026-01"},
		"--dry-run is not valid for verify (it never writes)": {"verify", "--dry-run"},
	} {
		_, _, err := parse(args)
		assert.EqualError(t, err, want)
	}
}
