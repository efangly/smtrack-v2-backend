package services

import (
	"errors"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

func isKind(err error, kind domain.Kind) bool {
	var de *domain.Error
	return errors.As(err, &de) && de.Kind == kind
}

// named replaces the generic not-found message.
func named(err error, message string) error {
	if isKind(err, domain.KindNotFound) {
		return domain.NotFound(message)
	}
	return err
}

func byID(id string) domain.Cond { return domain.Is("Id", id) }

func list[E any](find []E) []E {
	if find == nil {
		return []E{}
	}
	return find
}
