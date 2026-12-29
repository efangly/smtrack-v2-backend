package database

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// TranslateError gives database failures the answers the API gave under Prisma.
func TranslateError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.WrapError(domain.KindNotFound, "The requested resource was not found", err)
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			// "undefined" is what clients receive today: Prisma with a driver
			// adapter reports no target field.
			return domain.WrapError(domain.KindConflict, "The value for field 'undefined' already exists", err)
		case "23503":
			return domain.WrapError(domain.KindInvalid, "Foreign key constraint failed", err)
		}
	}
	return err
}
