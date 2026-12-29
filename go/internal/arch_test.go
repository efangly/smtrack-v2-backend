package internal

import (
	"os/exec"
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
