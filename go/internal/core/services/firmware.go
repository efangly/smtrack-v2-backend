package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path"

	"github.com/google/uuid"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Firmware is shared by every tenant.
type Firmware struct {
	Firmwares ports.Store[domain.Firmware]
	Files     ports.Files
	Bus       *Bus
}

func (s *Firmware) publish(ctx context.Context, action string, f domain.Firmware, actor *domain.Principal) {
	s.Bus.Publish(ctx, domain.Event{Kind: domain.FirmwareChanged, Action: action, EntityID: f.Id, Entity: f, Actor: actor})
}

// store uploads a file and returns the columns that describe it.
func (s *Firmware) store(ctx context.Context, file *ports.Upload) (string, domain.Patch, error) {
	key := "firmware/" + uuid.NewString() + path.Ext(file.Name)
	if err := s.Files.Put(ctx, key, file.Body, file.ContentType); err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(file.Body)
	return key, domain.Patch{
		"FileKey": key, "FileName": file.Name, "FileSize": len(file.Body), "Checksum": hex.EncodeToString(sum[:]),
	}, nil
}

func (s *Firmware) Create(ctx context.Context, in domain.Patch, file *ports.Upload, actor *domain.Principal) (domain.Firmware, error) {
	var f domain.Firmware
	key, columns, err := s.store(ctx, file)
	if err != nil {
		return f, err
	}
	for _, patch := range []domain.Patch{in, columns} {
		if err := domain.Apply(&f, patch); err != nil {
			return f, err
		}
	}
	if err := s.Firmwares.Create(ctx, &f); err != nil {
		s.Files.Delete(ctx, key)
		return f, err
	}
	s.publish(ctx, "created", f, actor)
	return f, nil
}

func (s *Firmware) List(ctx context.Context, p domain.PageRequest) (domain.Page[domain.Firmware], error) {
	return paginate(ctx, s.Firmwares, domain.Query{OrderBy: "CreateAt", Desc: true}, p)
}

func (s *Firmware) Get(ctx context.Context, id string) (domain.Firmware, error) {
	f, err := s.Firmwares.One(ctx, domain.Query{Where: []domain.Cond{byID(id)}})
	return f, named(err, "Firmware "+id+" not found")
}

func (s *Firmware) Latest(ctx context.Context) (domain.Firmware, error) {
	f, err := s.Firmwares.One(ctx, domain.Query{OrderBy: "CreateAt", Desc: true})
	return f, named(err, "No firmware available")
}

// Download returns a version and its file.
func (s *Firmware) Download(ctx context.Context, version string) (domain.Firmware, []byte, error) {
	f, err := s.Firmwares.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("Version", version)}})
	if err != nil {
		return f, nil, named(err, "Firmware "+version+" not found")
	}
	body, err := s.Files.Get(ctx, f.FileKey)
	return f, body, err
}

// Update never changes the version: that is a new upload.
func (s *Firmware) Update(ctx context.Context, id string, in domain.Patch, file *ports.Upload, actor *domain.Principal) (domain.Firmware, error) {
	var none domain.Firmware
	delete(in, "Version")
	var previous, uploaded string
	if file != nil {
		current, err := s.Get(ctx, id)
		if err != nil {
			return none, err
		}
		key, columns, err := s.store(ctx, file)
		if err != nil {
			return none, err
		}
		previous, uploaded = current.FileKey, key
		for k, v := range columns {
			in[k] = v
		}
	}
	f, err := s.Firmwares.Update(ctx, in, byID(id))
	if err != nil {
		if uploaded != "" {
			s.Files.Delete(ctx, uploaded)
		}
		return none, err
	}
	if previous != "" {
		s.Files.Delete(ctx, previous)
	}
	s.publish(ctx, "updated", f, actor)
	return f, nil
}

func (s *Firmware) Delete(ctx context.Context, id string, actor *domain.Principal) (domain.Firmware, error) {
	f, err := s.Firmwares.Delete(ctx, byID(id))
	if err != nil {
		return f, err
	}
	s.Files.Delete(ctx, f.FileKey)
	s.publish(ctx, "deleted", f, actor)
	return f, nil
}
