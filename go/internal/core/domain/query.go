package domain

// Fields named below are entity field names.

type Op int

const (
	Eq Op = iota
	NotEq
	In
	IsNull
	Gte
	Lte
	// Contains is a case-insensitive substring match on any of Fields.
	Contains
	// Like is a case-sensitive substring match on Field.
	Like
	Gt
	NotNull
	// InScope keeps rows whose Field names a device the Value (a Scope) covers.
	InScope
)

type Cond struct {
	Field  string
	Op     Op
	Value  any
	Fields []string
}

func Is(field string, value any) Cond    { return Cond{Field: field, Op: Eq, Value: value} }
func Not(field string, value any) Cond   { return Cond{Field: field, Op: NotEq, Value: value} }
func OneOf(field string, value any) Cond { return Cond{Field: field, Op: In, Value: value} }
func Null(field string) Cond             { return Cond{Field: field, Op: IsNull} }
func AtLeast(field string, v any) Cond   { return Cond{Field: field, Op: Gte, Value: v} }
func AtMost(field string, v any) Cond    { return Cond{Field: field, Op: Lte, Value: v} }
func After(field string, v any) Cond     { return Cond{Field: field, Op: Gt, Value: v} }
func Present(field string) Cond          { return Cond{Field: field, Op: NotNull} }
func Includes(field, term string) Cond   { return Cond{Field: field, Op: Like, Value: term} }
func OnDevices(s Scope) Cond             { return Cond{Field: "DeviceId", Op: InScope, Value: s} }
func Search(term string, fields ...string) Cond {
	return Cond{Op: Contains, Value: term, Fields: fields}
}

// Query selects rows. All conditions must hold.
type Query struct {
	Where []Cond
	// OrderBy is a field name, empty for the database's own order.
	OrderBy       string
	Desc          bool
	Offset, Limit int
}

// Patch is a partial write: only the fields present change, nil clears one.
type Patch map[string]any

// PageRequest is a validated page and limit.
type PageRequest struct{ Page, Limit int }

func (p PageRequest) Offset() int { return (p.Page - 1) * p.Limit }

type Page[T any] struct {
	Data                           []T
	Page, Limit, Total, TotalPages int
}

func NewPage[T any](data []T, total int, p PageRequest) Page[T] {
	if data == nil {
		data = []T{}
	}
	return Page[T]{Data: data, Page: p.Page, Limit: p.Limit, Total: total, TotalPages: (total + p.Limit - 1) / p.Limit}
}
