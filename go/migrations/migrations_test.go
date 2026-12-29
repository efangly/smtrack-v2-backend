package migrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Both services share one database until cutover, so a Prisma migration without
// its goose copy (or an edited one) would split the schema in two.
func TestMirrorsPrismaMigrations(t *testing.T) {
	root := filepath.Join("..", "..", "prisma", "migrations")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		t.Skip("prisma migrations are gone: the TypeScript service has been deleted")
	}
	require.NoError(t, err)

	want := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		want++
		original, err := os.ReadFile(filepath.Join(root, entry.Name(), "migration.sql"))
		require.NoError(t, err)
		copied, err := FS.ReadFile(entry.Name() + ".sql")
		require.NoError(t, err, "missing goose file for %s", entry.Name())
		body := strings.TrimPrefix(string(copied), "-- +goose Up\n-- +goose StatementBegin\n")
		body = strings.TrimSuffix(body, "\n-- +goose StatementEnd\n")
		assert.Equal(t, string(original), body, entry.Name())
	}

	files, err := FS.ReadDir(".")
	require.NoError(t, err)
	assert.Len(t, files, want)
}
