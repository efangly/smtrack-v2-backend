package database

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type txKey struct{}

// Tx runs functions in a transaction the stores join.
type Tx struct{ db *gorm.DB }

var _ ports.Tx = Tx{}

func NewTx(db *gorm.DB) Tx { return Tx{db} }

func (t Tx) InTx(ctx context.Context, fn func(context.Context) error) error {
	return session(ctx, t.db).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

func session(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}

// store maps one row type R to its entity E.
type store[E, R any] struct {
	db     *gorm.DB
	schema *schema.Schema
	toE    func(R) E
	toR    func(E) R
}

func newStore[E, R any](db *gorm.DB, toE func(R) E, toR func(E) R) ports.Store[E] {
	parsed, err := schema.Parse(new(R), &sync.Map{}, db.NamingStrategy)
	if err != nil {
		panic(err) // a model that cannot be parsed is a programming error
	}
	return &store[E, R]{db: db, schema: parsed, toE: toE, toR: toR}
}

func (s *store[E, R]) column(field string) (clause.Column, error) {
	f := s.schema.LookUpField(field)
	if f == nil {
		return clause.Column{}, fmt.Errorf("%s has no field %q", s.schema.Table, field)
	}
	return clause.Column{Name: f.DBName}, nil
}

var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (s *store[E, R]) where(ctx context.Context, conds []domain.Cond) (*gorm.DB, error) {
	tx := session(ctx, s.db).Model(new(R))
	for _, c := range conds {
		if c.Op == domain.Contains {
			var like []string
			var args []interface{}
			for _, field := range c.Fields {
				col, err := s.column(field)
				if err != nil {
					return nil, err
				}
				like = append(like, `"`+col.Name+`" ILIKE ?`)
				args = append(args, "%"+likeEscape.Replace(fmt.Sprint(c.Value))+"%")
			}
			tx = tx.Where("("+strings.Join(like, " OR ")+")", args...)
			continue
		}
		col, err := s.column(c.Field)
		if err != nil {
			return nil, err
		}
		name := `"` + col.Name + `"`
		switch c.Op {
		case domain.Eq:
			tx = tx.Where(name+" = ?", c.Value)
		case domain.NotEq:
			tx = tx.Where(name+" <> ?", c.Value)
		case domain.In:
			tx = tx.Where(name+" IN ?", c.Value)
		case domain.IsNull:
			tx = tx.Where(name + " IS NULL")
		case domain.Gte:
			tx = tx.Where(name+" >= ?", c.Value)
		case domain.Lte:
			tx = tx.Where(name+" <= ?", c.Value)
		case domain.Gt:
			tx = tx.Where(name+" > ?", c.Value)
		case domain.NotNull:
			tx = tx.Where(name + " IS NOT NULL")
		case domain.Like:
			tx = tx.Where(name+" LIKE ?", "%"+likeEscape.Replace(fmt.Sprint(c.Value))+"%")
		case domain.InScope:
			scope, ok := c.Value.(domain.Scope)
			if !ok {
				return nil, fmt.Errorf("%s: InScope needs a domain.Scope", s.schema.Table)
			}
			tx = tx.Where(name+" IN (?)", devicesIn(session(ctx, s.db), scope))
		}
	}
	return tx, nil
}

// devicesIn selects the ids of the devices a scope covers. An empty tenant
// means devices not yet assigned to one.
func devicesIn(db *gorm.DB, scope domain.Scope) *gorm.DB {
	q := db.Model(&DevicesRow{}).Select("id")
	if scope.Global {
		return q
	}
	if scope.TenantID == "" {
		q = q.Where("tenant_id IS NULL")
	} else {
		q = q.Where("tenant_id = ?", scope.TenantID)
	}
	if !scope.AllDepartments {
		departments := scope.Departments
		if departments == nil {
			departments = []string{}
		}
		q = q.Where("department_id IN ?", departments)
	}
	return q
}

func (s *store[E, R]) query(ctx context.Context, q domain.Query) (*gorm.DB, error) {
	tx, err := s.where(ctx, q.Where)
	if err != nil {
		return nil, err
	}
	if q.OrderBy != "" {
		col, err := s.column(q.OrderBy)
		if err != nil {
			return nil, err
		}
		tx = tx.Order(clause.OrderByColumn{Column: col, Desc: q.Desc})
	}
	if q.Offset > 0 {
		tx = tx.Offset(q.Offset)
	}
	if q.Limit > 0 {
		tx = tx.Limit(q.Limit)
	}
	return tx, nil
}

func (s *store[E, R]) entities(rows []R) []E {
	out := make([]E, len(rows))
	for i, r := range rows {
		out[i] = s.toE(r)
	}
	return out
}

func (s *store[E, R]) Find(ctx context.Context, q domain.Query) ([]E, error) {
	tx, err := s.query(ctx, q)
	if err != nil {
		return nil, err
	}
	var rows []R
	if err := tx.Find(&rows).Error; err != nil {
		return nil, TranslateError(err)
	}
	return s.entities(rows), nil
}

func (s *store[E, R]) Count(ctx context.Context, where ...domain.Cond) (int, error) {
	tx, err := s.where(ctx, where)
	if err != nil {
		return 0, err
	}
	var n int64
	err = tx.Count(&n).Error
	return int(n), TranslateError(err)
}

func (s *store[E, R]) One(ctx context.Context, q domain.Query) (E, error) {
	var none E
	q.Limit = 1
	found, err := s.Find(ctx, q)
	if err != nil {
		return none, err
	}
	if len(found) == 0 {
		return none, TranslateError(gorm.ErrRecordNotFound)
	}
	return found[0], nil
}

func (s *store[E, R]) Create(ctx context.Context, e *E) error {
	row := s.toR(*e)
	if err := session(ctx, s.db).Clauses(clause.Returning{}).Create(&row).Error; err != nil {
		return TranslateError(err)
	}
	*e = s.toE(row)
	return nil
}

// apply runs an update and returns the rows it changed.
func (s *store[E, R]) apply(ctx context.Context, patch domain.Patch, where []domain.Cond) ([]R, error) {
	tx, err := s.where(ctx, where)
	if err != nil {
		return nil, err
	}
	var rows []R
	err = tx.Model(&rows).Clauses(clause.Returning{}).Updates(map[string]any(patch)).Error
	return rows, TranslateError(err)
}

func (s *store[E, R]) Update(ctx context.Context, patch domain.Patch, where ...domain.Cond) (E, error) {
	var none E
	if len(patch) == 0 {
		return s.One(ctx, domain.Query{Where: where})
	}
	rows, err := s.apply(ctx, patch, where)
	if err != nil {
		return none, err
	}
	if len(rows) == 0 {
		return none, TranslateError(gorm.ErrRecordNotFound)
	}
	return s.toE(rows[0]), nil
}

func (s *store[E, R]) UpdateAll(ctx context.Context, patch domain.Patch, where ...domain.Cond) (int, error) {
	if len(patch) == 0 {
		return 0, nil
	}
	rows, err := s.apply(ctx, patch, where)
	return len(rows), err
}

func (s *store[E, R]) Delete(ctx context.Context, where ...domain.Cond) (E, error) {
	var none E
	tx, err := s.where(ctx, where)
	if err != nil {
		return none, err
	}
	var rows []R
	if err := tx.Clauses(clause.Returning{}).Delete(&rows).Error; err != nil {
		return none, TranslateError(err)
	}
	if len(rows) == 0 {
		return none, TranslateError(gorm.ErrRecordNotFound)
	}
	return s.toE(rows[0]), nil
}
