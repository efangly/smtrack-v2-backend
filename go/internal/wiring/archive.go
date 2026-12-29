// Package wiring builds what more than one command needs.
package wiring

import (
	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/database"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/storage"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

// Archive assembles the archive use cases.
func Archive(cfg config.Config, db *gorm.DB) (*services.ArchiveJob, error) {
	bucket, err := storage.New(cfg.Archive)
	if err != nil {
		return nil, err
	}
	archive := &services.Archive{
		DB: database.NewArchive(db), Objects: bucket,
		Exports: database.NewArchiveExports(db), Restores: database.NewArchiveRestores(db),
		Windows: database.NewRestoredWindows(db),
	}
	return &services.ArchiveJob{Archive: archive, Restored: services.NewRestored(archive), Runs: database.NewArchiveRuns(db)}, nil
}
