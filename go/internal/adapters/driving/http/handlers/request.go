package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/middleware"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/input"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

func asDomain(err error, into **domain.Error) bool { return errors.As(err, into) }

func actor(c fiber.Ctx) *domain.Principal {
	p := middleware.Principal(c)
	return &p
}

func scope(c fiber.Ctx) domain.Scope { return middleware.Principal(c).Scope }

func isMultipart(c fiber.Ctx) bool {
	return strings.HasPrefix(strings.ToLower(c.Get(fiber.HeaderContentType)), "multipart/form-data")
}

// values flattens form fields: a repeated one becomes a list.
func values(form map[string][]string) map[string]any {
	out := map[string]any{}
	for k, v := range form {
		if len(v) == 1 {
			out[k] = v[0]
			continue
		}
		items := make([]any, len(v))
		for i := range v {
			items[i] = v[i]
		}
		out[k] = items
	}
	return out
}

// body reads JSON or a form. No body is an empty object.
func body(c fiber.Ctx) (map[string]any, error) {
	contentType := strings.ToLower(c.Get(fiber.HeaderContentType))
	switch {
	case isMultipart(c):
		form, err := c.MultipartForm()
		if err != nil {
			return nil, domain.Invalid("Unexpected end of form")
		}
		return values(form.Value), nil
	case strings.HasPrefix(contentType, "application/x-www-form-urlencoded"):
		form := map[string][]string{}
		for k, v := range c.Request().PostArgs().All() {
			form[string(k)] = append(form[string(k)], string(v))
		}
		return values(form), nil
	case strings.Contains(contentType, "json") && len(bytes.TrimSpace(c.Body())) > 0:
		var v any
		if err := json.Unmarshal(c.Body(), &v); err != nil {
			return nil, domain.NewError(domain.KindInvalid, err.Error())
		}
		object, _ := v.(map[string]any)
		return object, nil
	}
	return nil, nil
}

// parse validates the body against a schema.
func parse(c fiber.Ctx, schema input.Schema) (domain.Patch, error) {
	b, err := body(c)
	if err != nil {
		return nil, err
	}
	return schema.Parse(b)
}

func page(c fiber.Ctx) (domain.PageRequest, error) {
	p, failures := input.PageRequest(c.Queries())
	if len(failures) > 0 {
		return p, domain.Invalid(failures...)
	}
	return p, nil
}

// upload returns the file sent as `field`, nil when there is none. It is read
// before validation, as multer did.
func upload(c fiber.Ctx, field string, limit int64) (*ports.Upload, error) {
	if !isMultipart(c) {
		return nil, nil
	}
	form, err := c.MultipartForm()
	if err != nil {
		return nil, domain.Invalid("Unexpected end of form")
	}
	var header *multipart.FileHeader
	for name, files := range form.File {
		if name != field || len(files) > 1 {
			return nil, domain.NewError(domain.KindInvalid, "Unexpected field")
		}
		header = files[0]
	}
	if header == nil {
		return nil, nil
	}
	if header.Size > limit {
		return nil, fiber.NewError(fiber.StatusRequestEntityTooLarge, "File too large")
	}
	f, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return &ports.Upload{Name: header.Filename, ContentType: header.Header.Get(fiber.HeaderContentType), Body: content}, nil
}
