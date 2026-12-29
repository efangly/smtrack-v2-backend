package database

import (
	"context"
	"os"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// TEST_DATABASE_URL must point at a throwaway database: see README.md.
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	_, err := Migrate(context.Background(), url)
	require.NoError(t, err)
	db, err := Open(url)
	require.NoError(t, err)
	return db
}

func TestModelsMatchSchema(t *testing.T) {
	db := testDB(t)
	for _, model := range Models() {
		parsed, err := schema.Parse(model, &sync.Map{}, db.NamingStrategy)
		require.NoError(t, err)

		type column struct {
			ColumnName string
			IsNullable string
		}
		var columns []column
		require.NoError(t, db.Raw(`SELECT column_name, is_nullable FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = ?`, parsed.Table).Scan(&columns).Error)
		var want, got []string
		nullable := map[string]bool{}
		for _, c := range columns {
			want = append(want, c.ColumnName)
			nullable[c.ColumnName] = c.IsNullable == "YES"
		}
		for _, f := range parsed.Fields {
			got = append(got, f.DBName)
			// A nil slice (json.RawMessage) writes NULL, so it fits either way.
			switch f.FieldType.Kind() {
			case reflect.Slice:
			case reflect.Pointer:
				assert.True(t, nullable[f.DBName], "%s.%s is not nullable", parsed.Table, f.DBName)
			default:
				assert.False(t, nullable[f.DBName], "%s.%s is nullable: use a pointer", parsed.Table, f.DBName)
			}
		}
		slices.Sort(want)
		slices.Sort(got)
		assert.Equal(t, want, got, parsed.Table)
	}
}

func TestMigrateTwiceAppliesNothing(t *testing.T) {
	testDB(t)
	applied, err := Migrate(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	require.NoError(t, err)
	assert.Empty(t, applied)
}

func TestTimesAreStoredAsUTC(t *testing.T) {
	db := testDB(t)
	bangkok := time.FixedZone("ICT", 7*3600)
	at := time.Date(2026, 1, 1, 7, 0, 0, 0, bangkok)

	tx := db.Begin()
	defer tx.Rollback()
	row := FirmwaresRow{Version: "utc-test", Name: "n", FileKey: "k", FileName: "f", CreateAt: at}
	require.NoError(t, tx.Create(&row).Error)
	assert.NotEmpty(t, row.Id)

	var stored string
	require.NoError(t, tx.Raw(`SELECT create_at::text FROM firmwares WHERE id = ?`, row.Id).Scan(&stored).Error)
	assert.Equal(t, "2026-01-01 00:00:00", stored)

	var read FirmwaresRow
	require.NoError(t, tx.First(&read, "id = ?", row.Id).Error)
	assert.True(t, read.CreateAt.Equal(at))
	assert.Equal(t, time.UTC, read.CreateAt.Location())
}

func TestDuplicateIsConflict(t *testing.T) {
	db := testDB(t)
	tx := db.Begin()
	defer tx.Rollback()
	require.NoError(t, tx.Create(&FirmwaresRow{Version: "dup", Name: "n", FileKey: "k", FileName: "f"}).Error)
	err := TranslateError(tx.Create(&FirmwaresRow{Version: "dup", Name: "n", FileKey: "k", FileName: "f"}).Error)

	var de *domain.Error
	require.ErrorAs(t, err, &de)
	assert.Equal(t, domain.KindConflict, de.Kind)
}
