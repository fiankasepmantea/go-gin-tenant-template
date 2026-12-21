// Package core holds the generic building blocks shared by all modules.
package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/idgen"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// Repository is a generic repository with automatic tenant isolation (application layer).
// The second layer is RLS in PostgreSQL; both are deliberately applied together.
//
// Modules use it through embedding and add their own custom queries:
//
//	type Repository struct{ *core.Repository[Group, *Group] }
type Repository[T any, P Entity[T]] struct {
	db *gorm.DB
}

// NewRepository creates a repository for model T. P is inferred automatically: core.NewRepository[Group](db).
func NewRepository[T any, P Entity[T]](db *gorm.DB) *Repository[T, P] {
	return &Repository[T, P]{db: db}
}

func isTenantOwned[T any, P Entity[T]]() bool {
	_, ok := any(P(new(T))).(TenantOwned)
	return ok
}

// Conn returns the connection/transaction for this request, already scoped to the table and tenant.
// Modules use it to write custom queries without skipping the tenant filter.
func (r *Repository[T, P]) Conn(ctx context.Context) (*gorm.DB, error) {
	e := P(new(T))
	conn := database.From(ctx, r.db).Table(e.TableName())
	if isTenantOwned[T, P]() {
		id, ok := tenant.IDFrom(ctx)
		if !ok {
			return nil, ErrNoTenant
		}
		conn = conn.Where(e.TableName()+".tenant_id = ?", id)
	}
	return conn, nil
}

// Create stores a new record. The ID is generated automatically (UUID v7) if empty, and tenant_id is filled from the context.
func (r *Repository[T, P]) Create(ctx context.Context, e P) error {
	if e.GetID() == "" {
		e.SetID(idgen.New())
	}
	if owned, ok := any(e).(TenantOwned); ok {
		id, ok := tenant.IDFrom(ctx)
		if !ok {
			return ErrNoTenant
		}
		owned.SetTenantID(id) // always overwrites: values from the client are not trusted
	}
	// RETURNING *: columns the database fills (the identity column xxx_unique, defaults) come back in the model
	if err := database.From(ctx, r.db).Clauses(clause.Returning{}).Create(e).Error; err != nil {
		return mapErr(e.TableName(), "create", err)
	}
	return nil
}

// GetByID fetches a single record. A record belonging to another tenant returns ErrNotFound.
func (r *Repository[T, P]) GetByID(ctx context.Context, id string) (P, error) {
	conn, err := r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	e := P(new(T))
	if err := conn.Where(e.PrimaryKey()+" = ?", id).Take(e).Error; err != nil {
		return nil, mapErr(e.TableName(), "get", err)
	}
	return e, nil
}

// Filter is a condition on one column: equality, "at most" when AtMost is set, or "contains the text, ignoring
// case" when Like is set (Value must then be a string; % and _ in it are plain characters). All filters of a
// query are combined with AND. The HTTP layer builds equality and Like filters; AtMost is for code that limits
// a list.
type Filter struct {
	Column string
	Value  any
	AtMost bool
	Like   bool
}

// likePattern turns text into a pattern for "contains": the characters that mean something to LIKE (\, % and _)
// are escaped with a backslash.
func likePattern(text string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(text) + "%"
}

// LikePattern is the pattern for a case-insensitive "contains" ILIKE ... ESCAPE '\\' of text. For server code that
// builds a Condition (for example a search over several columns).
func LikePattern(text string) string { return likePattern(text) }

// Condition is a raw SQL condition with placeholders, for limits a plain column filter cannot express (for
// example "the user is in this unit or in a unit below it"). It is written by server code only: never build
// SQL or arguments from client input.
type Condition struct {
	SQL  string
	Args []any
}

// Sort orders the result by one column.
type Sort struct {
	Column string
	Desc   bool
}

// ListParams controls pagination, filtering and ordering of List.
//
// Column names are checked to be plain identifiers and are always quoted, but whether a client may use a
// column at all is a decision for the caller (the HTTP layer keeps a whitelist per resource).
type ListParams struct {
	Page    int // starts at 1
	PerPage int // default 20, maximum 100

	Filters []Filter
	// Conditions are extra raw conditions, combined with AND. Server code only, see Condition.
	Conditions []Condition
	Sort       []Sort // the primary key is always added last, so paging is stable
	// Search is the free text of ?q=. The repository ignores it: the module that offers a search turns it into a
	// Condition (it knows which columns and joined names to look in).
	Search string

	// CreatedFrom (inclusive) and CreatedBefore (exclusive) bound the created_at column. Zero means unbounded.
	CreatedFrom   time.Time
	CreatedBefore time.Time
}

func (p ListParams) normalize() (limit, offset int) {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PerPage < 1 {
		p.PerPage = 20
	}
	if p.PerPage > 100 {
		p.PerPage = 100
	}
	return p.PerPage, (p.Page - 1) * p.PerPage
}

// identRe is what a column name must look like. Table columns in this project are lower snake case.
var identRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

func checkColumn(name string) error {
	if !identRe.MatchString(name) {
		return fmt.Errorf("%w: %q", ErrInvalidColumn, name)
	}
	return nil
}

// Page is the result of List.
type Page[T any] struct {
	Items   []T
	Total   int64
	Page    int
	PerPage int
}

// scope applies the filters and the created_at range of p to conn.
func scope(conn *gorm.DB, table string, p ListParams) (*gorm.DB, error) {
	for _, f := range p.Filters {
		if err := checkColumn(f.Column); err != nil {
			return nil, err
		}
		col := clause.Column{Table: table, Name: f.Column}
		if f.Like {
			text, ok := f.Value.(string)
			if !ok {
				return nil, fmt.Errorf("%w: %q needs a text value", ErrInvalidColumn, f.Column)
			}
			conn = conn.Where(clause.Expr{SQL: "? ILIKE ? ESCAPE '\\'", Vars: []any{col, likePattern(text)}})
			continue
		}
		if f.AtMost {
			conn = conn.Where(clause.Lte{Column: col, Value: f.Value})
		} else {
			conn = conn.Where(clause.Eq{Column: col, Value: f.Value})
		}
	}
	for _, c := range p.Conditions {
		conn = conn.Where(c.SQL, c.Args...)
	}
	if !p.CreatedFrom.IsZero() {
		conn = conn.Where(table+".created_at >= ?", p.CreatedFrom)
	}
	if !p.CreatedBefore.IsZero() {
		conn = conn.Where(table+".created_at < ?", p.CreatedBefore)
	}
	return conn, nil
}

// List fetches records. Without Sort the order is oldest to newest: UUID v7 is time-ordered, so primary key
// order = creation order.
func (r *Repository[T, P]) List(ctx context.Context, p ListParams) (Page[T], error) {
	limit, offset := p.normalize()
	out := Page[T]{Items: []T{}, Page: offset/limit + 1, PerPage: limit}
	e := P(new(T))
	table := e.TableName()

	// Two separate connections from Conn: a gorm chain must not be reused after a finisher.
	countConn, err := r.Conn(ctx)
	if err != nil {
		return out, err
	}
	countConn, err = scope(countConn, table, p)
	if err != nil {
		return out, err
	}
	if err := countConn.Model(e).Count(&out.Total).Error; err != nil {
		return out, mapErr(table, "count", err)
	}

	conn, err := r.Conn(ctx)
	if err != nil {
		return out, err
	}
	conn, err = scope(conn, table, p)
	if err != nil {
		return out, err
	}
	pk := e.PrimaryKey()
	hasPK := false
	for _, s := range p.Sort {
		if err := checkColumn(s.Column); err != nil {
			return out, err
		}
		hasPK = hasPK || s.Column == pk
		conn = conn.Order(clause.OrderByColumn{Column: clause.Column{Table: table, Name: s.Column}, Desc: s.Desc})
	}
	if !hasPK {
		conn = conn.Order(clause.OrderByColumn{Column: clause.Column{Table: table, Name: pk}})
	}
	if err := conn.Limit(limit).Offset(offset).Find(&out.Items).Error; err != nil {
		return out, mapErr(table, "list", err)
	}
	return out, nil
}

// protected lists the columns that must not be changed through Update.
var protected = []string{"tenant_id", "created_at", "deleted_at"}

// Update changes specific columns (database column names). The primary key, *_unique, tenant_id,
// created_at, and deleted_at columns are rejected. updated_at is set by a database trigger.
func (r *Repository[T, P]) Update(ctx context.Context, id string, fields map[string]any) error {
	if len(fields) == 0 {
		return ErrNoFields
	}
	e := P(new(T))
	for k := range fields {
		if k == e.PrimaryKey() || slices.Contains(protected, k) || k == uniqueColumn(e.PrimaryKey()) {
			return fmt.Errorf("%w: %s", ErrProtectedField, k)
		}
	}
	conn, err := r.Conn(ctx)
	if err != nil {
		return err
	}
	res := conn.Where(e.PrimaryKey()+" = ?", id).Updates(fields)
	if res.Error != nil {
		return mapErr(e.TableName(), "update", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete soft-deletes (sets deleted_at). The model must have a gorm.DeletedAt field.
func (r *Repository[T, P]) Delete(ctx context.Context, id string) error {
	conn, err := r.Conn(ctx)
	if err != nil {
		return err
	}
	e := P(new(T))
	res := conn.Where(e.PrimaryKey()+" = ?", id).Delete(e)
	if res.Error != nil {
		return mapErr(e.TableName(), "delete", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// uniqueColumn: by convention the identity column is "<t>_unique" for primary key "<t>_id".
func uniqueColumn(pk string) string {
	if base, ok := strings.CutSuffix(pk, "_id"); ok {
		return base + "_unique"
	}
	return ""
}

// mapErr turns database errors into the sentinel errors of this package, so callers never depend on a driver.
// Unknown errors are wrapped and returned as they are.
func mapErr(table, op string, err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == "23505": // unique_violation
			return fmt.Errorf("%s: %s: %w: %w", table, op, ErrConflict, err) // keeps the driver error for callers that need it
		case pgErr.Code == "23503": // foreign_key_violation
			return fmt.Errorf("%s: %s: %w: %w", table, op, ErrReference, err) // keeps the driver error for callers that need it
		case pgErr.Code == "23502", pgErr.Code == "23514", strings.HasPrefix(pgErr.Code, "22"):
			// not_null_violation, check_violation, data exception (e.g. invalid input syntax for type uuid)
			return fmt.Errorf("%s: %s: %w: %w", table, op, ErrInvalidInput, err) // keeps the driver error for callers that need it
		}
	}
	return fmt.Errorf("%s: %s: %w", table, op, err)
}

// MapError translates a PostgreSQL error (unique, foreign key, not null, check, bad input) into the errors of
// this package, for modules that run their own queries. table and op only decorate the message.
func MapError(table, op string, err error) error { return mapErr(table, op, err) }
