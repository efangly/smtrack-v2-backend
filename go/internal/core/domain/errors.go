package domain

// Kind classifies an error; the HTTP adapter turns it into a status.
type Kind int

const (
	KindInternal Kind = iota
	KindInvalid
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
	KindUnavailable
)

// Error is a failure the client is told about.
type Error struct {
	Kind    Kind
	Message string
	// Details replaces Message in the response when set: validation answers
	// with a list of messages.
	Details []string
	cause   error
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.cause }

func NewError(kind Kind, message string) *Error { return &Error{Kind: kind, Message: message} }

func WrapError(kind Kind, message string, cause error) *Error {
	return &Error{Kind: kind, Message: message, cause: cause}
}

func Invalid(details ...string) *Error {
	e := &Error{Kind: KindInvalid, Message: "Bad Request", Details: details}
	if len(details) > 0 {
		e.Message = details[0]
	}
	return e
}

func Unauthorized(message string) *Error { return NewError(KindUnauthorized, message) }
func Forbidden(message string) *Error    { return NewError(KindForbidden, message) }
func NotFound(message string) *Error     { return NewError(KindNotFound, message) }
