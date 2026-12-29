package internal

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The hexagonal rule, as in ../auth: core knows nothing about frameworks,
// drivers or adapters, and dependencies point inward.
func TestCoreImportsNoInfrastructure(t *testing.T) {
	const module = "github.com/efangly/smtrack-backend"
	forbidden := []string{
		module + "/internal/adapters", module + "/config",
		"github.com/gofiber/", "gorm.io/", "github.com/jackc/", "github.com/golang-jwt/",
		"github.com/redis/", "github.com/rabbitmq/", "github.com/eclipse/", "github.com/minio/",
		"net/http", "mime/multipart", "database/sql",
	}
	inward := map[string][]string{
		module + "/internal/core/domain": {module + "/internal/core/ports", module + "/internal/core/services"},
		module + "/internal/core/ports":  {module + "/internal/core/services"},
	}

	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}{{range .Imports}} {{.}}{{end}}`,
		module+"/internal/core/...").Output()
	require.NoError(t, err)
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		pkg := fields[0]
		for _, imp := range fields[1:] {
			for _, bad := range append(forbidden, inward[pkg]...) {
				if strings.HasPrefix(imp, bad) {
					t.Errorf("%s imports %s", pkg, imp)
				}
			}
		}
	}
}

// As in ../auth, persistence and transport shapes stay in the adapters.
func TestDomainHasNoStructTags(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("core", "domain", "*.go"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		require.NoError(t, err)
		ast.Inspect(parsed, func(n ast.Node) bool {
			if field, ok := n.(*ast.Field); ok && field.Tag != nil {
				t.Errorf("%s has a struct tag %s", file, field.Tag.Value)
			}
			return true
		})
	}
}
