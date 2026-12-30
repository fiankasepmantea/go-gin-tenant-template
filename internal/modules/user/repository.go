package user

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/idgen"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// Repository for tenant-scoped users. The built-in methods (Create, GetByID, List, ...) are always limited to
// the tenant in the context. Platform admins have their own methods below, which only work in a platform session.
type Repository struct {
	*core.Repository[User, *User]
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{Repository: core.NewRepository[User](db), db: db}
}

// FindByUsername looks up a user in the tenant from the context (case-insensitive).
func (r *Repository) FindByUsername(ctx context.Context, username string) (*User, error) {
	conn, err := r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	u := new(User)
	if err := conn.Where("lower(username) = lower(?)", username).Take(u).Error; err != nil {
		return nil, notFound(err)
	}
	return u, nil
}

// loginOrder prefers the user whose username equals the identifier over one whose e-mail does.
const loginOrder = "CASE WHEN lower(username) = lower(?) THEN 0 ELSE 1 END"

// FindByLogin looks up a user of the tenant in the context by username OR e-mail address (case-insensitive).
// It is used to find the account of someone who forgot their password. If a username of one user equals the
// e-mail of another, the username wins.
func (r *Repository) FindByLogin(ctx context.Context, identifier string) (*User, error) {
	conn, err := r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	u := new(User)
	err = conn.Where("lower(username) = lower(?) OR lower(email) = lower(?)", identifier, identifier).
		Order(gorm.Expr(loginOrder, identifier)).Take(u).Error
	if err != nil {
		return nil, notFound(err)
	}
	return u, nil
}

// FindPlatformByLogin is FindByLogin for platform admins. Same rules as FindPlatformByUsername.
func (r *Repository) FindPlatformByLogin(ctx context.Context, identifier string) (*User, error) {
	u := new(User)
	err := database.From(ctx, r.db).
		Where("tenant_id IS NULL AND (lower(username) = lower(?) OR lower(email) = lower(?))", identifier, identifier).
		Order(gorm.Expr(loginOrder, identifier)).Take(u).Error
	if err != nil {
		return nil, notFound(err)
	}
	return u, nil
}

// FindPlatformByUsername looks up a platform admin. Must be called inside a platform-level database.InTenantTx;
// in any other session RLS hides platform rows, so the result is ErrNotFound.
func (r *Repository) FindPlatformByUsername(ctx context.Context, username string) (*User, error) {
	u := new(User)
	err := database.From(ctx, r.db).
		Where("tenant_id IS NULL AND lower(username) = lower(?)", username).Take(u).Error
	if err != nil {
		return nil, notFound(err)
	}
	return u, nil
}

// FindPlatformByID looks up a platform admin by id. Same rules as FindPlatformByUsername.
func (r *Repository) FindPlatformByID(ctx context.Context, id string) (*User, error) {
	u := new(User)
	err := database.From(ctx, r.db).
		Where("tenant_id IS NULL AND user_id = ?", id).Take(u).Error
	if err != nil {
		return nil, notFound(err)
	}
	return u, nil
}

// SetPasswordHash replaces the password hash of a user (used to upgrade a hash to stronger parameters).
// A tenant user is updated inside the tenant from the context; a platform admin needs a platform-level session.
func (r *Repository) SetPasswordHash(ctx context.Context, u *User, hash string) error {
	if u.Level == auth.LevelPlatform {
		res := database.From(ctx, r.db).Model(&User{}).
			Where("tenant_id IS NULL AND user_id = ?", u.ID).Update("password_hash", hash)
		if res.Error != nil {
			return fmt.Errorf("users: set password hash: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return core.ErrNotFound
		}
		return nil
	}
	return r.Update(ctx, u.ID, map[string]any{"password_hash": hash})
}

// UpdateContact sets the e-mail address and/or the WhatsApp number of a tenant user (nil keeps the value). An address
// or number that another user has returns core.ErrConflict.
func (r *Repository) UpdateContact(ctx context.Context, userID string, email, phone *string) error {
	fields := map[string]any{}
	if email != nil {
		fields["email"] = *email
	}
	if phone != nil {
		fields["phone"] = *phone
	}
	return r.Update(ctx, userID, fields)
}

// CreatePlatform creates a platform admin. It only succeeds in a platform-level session (guarded by RLS and a database CHECK).
func (r *Repository) CreatePlatform(ctx context.Context, u *User) error {
	u.ID = idgen.New()
	u.TenantID, u.GroupID = nil, nil
	u.Level = auth.LevelPlatform
	if err := database.From(ctx, r.db).Create(u).Error; err != nil {
		return fmt.Errorf("users: create platform: %w", err)
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return core.ErrNotFound
	}
	return err
}

// Taken tells which of the given usernames and e-mail addresses (lower case) already belong to a user of the
// tenant in the context, deleted users excluded. The result maps are keyed by the lower-case value.
func (r *Repository) Taken(ctx context.Context, usernames, emails []string) (usernamesTaken, emailsTaken map[string]bool, err error) {
	usernamesTaken, emailsTaken = map[string]bool{}, map[string]bool{}
	if len(usernames) == 0 && len(emails) == 0 {
		return usernamesTaken, emailsTaken, nil
	}
	conn, err := r.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	var found []struct{ Username, Email string }
	err = conn.Select("lower(username) AS username, lower(email) AS email").
		Where("deleted_at IS NULL AND (lower(username) IN ? OR lower(email) IN ?)", usernames, emails).Find(&found).Error
	if err != nil {
		return nil, nil, fmt.Errorf("users: check taken: %w", err)
	}
	for _, f := range found {
		usernamesTaken[f.Username] = true
		emailsTaken[f.Email] = true
	}
	return usernamesTaken, emailsTaken, nil
}

// List is core.Repository.List plus the name of the group of every user.
func (r *Repository) List(ctx context.Context, p core.ListParams) (core.Page[User], error) {
	page, err := r.Repository.List(ctx, p)
	if err != nil {
		return page, err
	}
	ptrs := make([]*User, len(page.Items))
	for i := range page.Items {
		ptrs[i] = &page.Items[i]
	}
	if err := r.fillGroupNames(ctx, ptrs); err != nil {
		return page, err
	}
	if err := r.fillPositions(ctx, ptrs); err != nil {
		return page, err
	}
	if err := r.fillUnits(ctx, ptrs); err != nil {
		return page, err
	}
	if err := r.fillExtraGroups(ctx, ptrs); err != nil {
		return page, err
	}
	return page, nil
}

// GetByID is core.Repository.GetByID plus the name of the group of the user.
func (r *Repository) GetByID(ctx context.Context, id string) (*User, error) {
	u, err := r.Repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := r.fillGroupNames(ctx, []*User{u}); err != nil {
		return nil, err
	}
	if err := r.fillPositions(ctx, []*User{u}); err != nil {
		return nil, err
	}
	if err := r.fillUnits(ctx, []*User{u}); err != nil {
		return nil, err
	}
	if err := r.fillExtraGroups(ctx, []*User{u}); err != nil {
		return nil, err
	}
	return u, nil
}

// fillGroupNames sets GroupName on the users that have a group, with one query for all of them. Only groups of
// the tenant in the context are read.
func (r *Repository) fillGroupNames(ctx context.Context, users []*User) error {
	var ids []string
	seen := map[string]bool{}
	for _, u := range users {
		if u.GroupID != nil && !seen[*u.GroupID] {
			seen[*u.GroupID] = true
			ids = append(ids, *u.GroupID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	var rows []struct{ GroupID, Name string }
	err := database.From(ctx, r.db).Table("groups").
		Select("group_id::text AS group_id, name").
		Where("tenant_id = ? AND group_id IN ? AND deleted_at IS NULL", tid, ids).
		Find(&rows).Error
	if err != nil {
		return fmt.Errorf("users: read group names: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.GroupID] = row.Name
	}
	for _, u := range users {
		if u.GroupID == nil {
			continue
		}
		if name, ok := names[*u.GroupID]; ok {
			n := name
			u.GroupName = &n
		}
	}
	return nil
}

// fillPositions sets PositionName on the users that have a position, with one query for all of them. Only
// positions of the tenant in the context are read.
func (r *Repository) fillPositions(ctx context.Context, users []*User) error {
	var ids []string
	seen := map[string]bool{}
	for _, u := range users {
		if u.PositionID != nil && !seen[*u.PositionID] {
			seen[*u.PositionID] = true
			ids = append(ids, *u.PositionID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	var rows []struct{ PositionID, Name string }
	err := database.From(ctx, r.db).Table("positions").
		Select("position_id::text AS position_id, name").
		Where("tenant_id = ? AND position_id IN ? AND deleted_at IS NULL", tid, ids).
		Find(&rows).Error
	if err != nil {
		return fmt.Errorf("users: read positions: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.PositionID] = row.Name
	}
	for _, u := range users {
		if u.PositionID == nil {
			continue
		}
		if name, ok := names[*u.PositionID]; ok {
			n := name
			u.PositionName = &n
		}
	}
	return nil
}

// PositionLevelOf is the level of a position of the tenant in the context. A position that does not exist is an
// invalid input (the client sent a wrong id), not a missing resource.
func (r *Repository) PositionLevelOf(ctx context.Context, positionID string) (int, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return 0, core.ErrNoTenant
	}
	var rows []int
	err := database.From(ctx, r.db).Table("positions").
		Where("tenant_id = ? AND position_id = ? AND deleted_at IS NULL", tid, positionID).
		Limit(1).Pluck("level", &rows).Error
	if err != nil {
		return 0, fmt.Errorf("users: read position level: %w", err)
	}
	if len(rows) == 0 {
		return 0, fmt.Errorf("%w: unknown position", core.ErrInvalidInput)
	}
	return rows[0], nil
}

// fillUnits sets UnitCode and UnitName on the users that have a unit, with one query for all of them. Only
// units of the tenant in the context are read.
func (r *Repository) fillUnits(ctx context.Context, users []*User) error {
	var ids []string
	seen := map[string]bool{}
	for _, u := range users {
		if u.UnitID != nil && !seen[*u.UnitID] {
			seen[*u.UnitID] = true
			ids = append(ids, *u.UnitID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	var rows []struct{ UnitID, Code, Name string }
	err := database.From(ctx, r.db).Table("units").
		Select("unit_id::text AS unit_id, code, name").
		Where("tenant_id = ? AND unit_id IN ? AND deleted_at IS NULL", tid, ids).
		Find(&rows).Error
	if err != nil {
		return fmt.Errorf("users: read units: %w", err)
	}
	byID := make(map[string]int, len(rows))
	for i, row := range rows {
		byID[row.UnitID] = i
	}
	for _, u := range users {
		if u.UnitID == nil {
			continue
		}
		if i, ok := byID[*u.UnitID]; ok {
			code, name := rows[i].Code, rows[i].Name
			u.UnitCode, u.UnitName = &code, &name
		}
	}
	return nil
}

// userGroupRow is a row of user_groups.
type userGroupRow struct {
	ID       string `gorm:"column:user_group_id;primaryKey"`
	TenantID string `gorm:"column:tenant_id"`
	UserID   string `gorm:"column:user_id"`
	GroupID  string `gorm:"column:group_id"`
	// Unique is filled by the database (user_group_unique); a row never writes it.
	Unique    int64          `gorm:"column:user_group_unique;->"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at"`
}

func (userGroupRow) TableName() string { return "user_groups" }

// fillExtraGroups sets ExtraGroups (never nil) on the given users, with one query for all of them.
func (r *Repository) fillExtraGroups(ctx context.Context, users []*User) error {
	ids := make([]string, 0, len(users))
	byUser := make(map[string]*User, len(users))
	for _, u := range users {
		u.ExtraGroups = []GroupRef{}
		ids = append(ids, u.ID)
		byUser[u.ID] = u
	}
	if len(ids) == 0 {
		return nil
	}
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	var rows []struct{ UserID, GroupID, Name string }
	err := database.From(ctx, r.db).Raw(`
		SELECT ug.user_id::text AS user_id, g.group_id::text AS group_id, g.name AS name
		FROM user_groups ug
		JOIN groups g ON g.tenant_id = ug.tenant_id AND g.group_id = ug.group_id AND g.deleted_at IS NULL
		WHERE ug.tenant_id = ? AND ug.deleted_at IS NULL AND ug.user_id IN ?
		ORDER BY lower(g.name)`, tid, ids).Scan(&rows).Error
	if err != nil {
		return fmt.Errorf("users: read extra groups: %w", err)
	}
	for _, row := range rows {
		// A group that is also the primary group is not shown as an extra one.
		if u, ok := byUser[row.UserID]; ok && (u.GroupID == nil || *u.GroupID != row.GroupID) {
			u.ExtraGroups = append(u.ExtraGroups, GroupRef{ID: row.GroupID, Name: row.Name})
		}
	}
	return nil
}

// SetExtraGroups makes the extra groups of a user of the tenant exactly the given groups. Unknown or deleted
// groups are refused with core.ErrInvalidInput and nothing changes. It runs inside the request transaction.
func (r *Repository) SetExtraGroups(ctx context.Context, userID string, groupIDs []string) error {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	conn := database.From(ctx, r.db)
	if len(groupIDs) > 0 {
		var found int64
		err := conn.Table("groups").
			Where("tenant_id = ? AND group_id IN ? AND deleted_at IS NULL", tid, groupIDs).
			Count(&found).Error
		if err != nil {
			return fmt.Errorf("users: check groups: %w", err)
		}
		if int(found) != len(groupIDs) {
			return fmt.Errorf("%w: unknown group", core.ErrInvalidInput)
		}
	}
	var err error
	if len(groupIDs) == 0 {
		err = conn.Exec("UPDATE user_groups SET deleted_at = now(), updated_at = now() "+
			"WHERE tenant_id = ? AND user_id = ? AND deleted_at IS NULL", tid, userID).Error
	} else {
		err = conn.Exec("UPDATE user_groups SET deleted_at = now(), updated_at = now() "+
			"WHERE tenant_id = ? AND user_id = ? AND deleted_at IS NULL AND group_id NOT IN ?",
			tid, userID, groupIDs).Error
	}
	if err != nil {
		return fmt.Errorf("users: remove extra groups: %w", err)
	}
	if len(groupIDs) == 0 {
		return nil
	}
	rows := make([]userGroupRow, 0, len(groupIDs))
	for _, id := range groupIDs {
		rows = append(rows, userGroupRow{ID: idgen.New(), TenantID: tid, UserID: userID, GroupID: id})
	}
	// The partial unique index (rows that are not deleted) is the conflict target: a group the user keeps is left alone.
	err = conn.Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "tenant_id"}, {Name: "user_id"}, {Name: "group_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "deleted_at IS NULL"}}},
		DoNothing:   true,
	}).Create(&rows).Error
	if err != nil {
		return fmt.Errorf("users: add extra groups: %w", err)
	}
	return nil
}

// UnitCodeOf returns the code of a unit of the tenant in the context, or core.ErrNotFound.
func (r *Repository) UnitCodeOf(ctx context.Context, unitID string) (string, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return "", core.ErrNoTenant
	}
	var rows []string
	err := database.From(ctx, r.db).Table("units").
		Where("tenant_id = ? AND unit_id = ? AND deleted_at IS NULL", tid, unitID).
		Limit(1).Pluck("code", &rows).Error
	if err != nil {
		return "", fmt.Errorf("users: read unit: %w", err)
	}
	if len(rows) == 0 {
		return "", core.ErrNotFound
	}
	return rows[0], nil
}

// DefaultRankOf returns default_rank of a group of the tenant in the context. An unknown group gives 0: creating
// the user then fails on the group itself, which is the clearer error.
func (r *Repository) DefaultRankOf(ctx context.Context, groupID string) (int, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return 0, core.ErrNoTenant
	}
	var rows []int
	err := database.From(ctx, r.db).Table("groups").
		Where("tenant_id = ? AND group_id = ? AND deleted_at IS NULL", tid, groupID).
		Limit(1).Pluck("default_rank", &rows).Error
	if err != nil {
		return 0, fmt.Errorf("users: read default rank: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0], nil
}

// RecordTransfer stores one move of a user in the tenant of the context.
func (r *Repository) RecordTransfer(ctx context.Context, t *Transfer) error {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	t.ID = idgen.New()
	t.TenantID = tid
	if err := database.From(ctx, r.db).Create(t).Error; err != nil {
		return fmt.Errorf("users: record transfer: %w", err)
	}
	return nil
}

// PositionTaken tells whether the position has a limit per unit (positions.max_per_unit above 0) and the unit
// already has that many holders, not counting exceptUserID. A position that does not exist or has no limit is not
// taken.
func (r *Repository) PositionTaken(ctx context.Context, positionID, unitID, exceptUserID string) (bool, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return false, core.ErrNoTenant
	}
	var most int
	err := database.From(ctx, r.db).Table("positions").
		Where("tenant_id = ? AND position_id = ? AND deleted_at IS NULL", tid, positionID).
		Select("max_per_unit").Scan(&most).Error
	if err != nil {
		return false, fmt.Errorf("users: read the limit of a position: %w", err)
	}
	if most <= 0 {
		return false, nil
	}
	var n int64
	err = database.From(ctx, r.db).Table("users").
		Where("tenant_id = ? AND position_id = ? AND unit_id = ? AND deleted_at IS NULL AND user_id::text <> ?",
			tid, positionID, unitID, exceptUserID).
		Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("users: count the holders of a position: %w", err)
	}
	return n >= int64(most), nil
}

// ListTransfers lists the changes of a user, newest first (at most 200), with the name of who made each one.
func (r *Repository) ListTransfers(ctx context.Context, userID string) ([]Transfer, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return nil, core.ErrNoTenant
	}
	rows := []Transfer{}
	err := database.From(ctx, r.db).
		Where("tenant_id = ? AND user_id = ?", tid, userID).
		Order("created_at DESC, user_transfer_id DESC").Limit(200).Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("users: list transfers: %w", err)
	}
	if err := r.fillChangedBy(ctx, tid, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// ViewerOf tells what the user (the one making a request) may see in the user list: the group of the user and
// whether the group limits the list to its own members. Only a group that says "tenant" lifts the limit, so a
// user without a group, or with a group that is gone, sees only themselves. Same tenant as the context.
func (r *Repository) ViewerOf(ctx context.Context, userID string) (Viewer, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return Viewer{}, core.ErrNoTenant
	}
	var row struct {
		GroupID    *string
		GroupRank  int
		Visibility *string
		UnitID     *string
		UnitCode   *string
	}
	res := database.From(ctx, r.db).Table("users u").
		Select("CASE WHEN g.group_id IS NULL THEN NULL ELSE u.group_id::text END AS group_id, u.group_rank AS group_rank, g.user_visibility AS visibility, CASE WHEN un.unit_id IS NULL THEN NULL ELSE u.unit_id::text END AS unit_id, un.code AS unit_code").
		Joins("LEFT JOIN groups g ON g.group_id = u.group_id AND g.tenant_id = u.tenant_id AND g.deleted_at IS NULL").
		Joins("LEFT JOIN units un ON un.unit_id = u.unit_id AND un.tenant_id = u.tenant_id AND un.deleted_at IS NULL").
		Where("u.tenant_id = ? AND u.user_id = ? AND u.deleted_at IS NULL", tid, userID).
		Limit(1).Scan(&row)
	if res.Error != nil {
		return Viewer{}, fmt.Errorf("users: read viewer: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return Viewer{}, core.ErrNotFound
	}
	// The widest visibility of all groups of the user wins (a person with two roles).
	var visibilities []string
	if row.Visibility != nil {
		visibilities = append(visibilities, *row.Visibility)
	}
	var extra []struct {
		GroupID    string
		Visibility string
	}
	err := database.From(ctx, r.db).Raw(`
		SELECT g.group_id::text AS group_id, g.user_visibility AS visibility FROM user_groups ug
		JOIN groups g ON g.tenant_id = ug.tenant_id AND g.group_id = ug.group_id AND g.deleted_at IS NULL
		WHERE ug.tenant_id = ? AND ug.user_id = ? AND ug.deleted_at IS NULL`, tid, userID).Scan(&extra).Error
	if err != nil {
		return Viewer{}, fmt.Errorf("users: read viewer groups: %w", err)
	}
	var groupIDs []string
	if row.GroupID != nil {
		groupIDs = append(groupIDs, *row.GroupID)
	}
	for _, e := range extra {
		visibilities = append(visibilities, e.Visibility)
		groupIDs = append(groupIDs, e.GroupID)
	}
	limited, byUnit := widestVisibility(visibilities)
	v := Viewer{
		UserID:   userID,
		GroupID:  row.GroupID,
		GroupIDs: groupIDs,
		Rank:     row.GroupRank,
		Limited:  limited,
		ByUnit:   byUnit,
		UnitID:   row.UnitID,
	}
	if row.UnitCode != nil {
		v.UnitCode = *row.UnitCode
	}
	if v.Limited && v.ByUnit && v.Rank > 0 {
		// The groups below a superior: a default level above 0 (a group without a level is never below anyone,
		// that is how administrator groups stay out) and under the rank of the superior.
		err := database.From(ctx, r.db).Table("groups").
			Where("tenant_id = ? AND deleted_at IS NULL AND default_rank > 0 AND default_rank < ?", tid, v.Rank).
			Select("group_id::text").Scan(&v.LowerGroupIDs).Error
		if err != nil {
			return Viewer{}, fmt.Errorf("users: read lower groups: %w", err)
		}
	}
	return v, nil
}

// fillChangedBy sets ChangedByName on the entries of the history, with one query for all the people who changed.
func (r *Repository) fillChangedBy(ctx context.Context, tid string, rows []Transfer) error {
	var ids []string
	seen := map[string]bool{}
	for i := range rows {
		if id := rows[i].ChangedBy; id != nil && !seen[*id] {
			seen[*id] = true
			ids = append(ids, *id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var people []struct {
		UserID string
		Name   string
	}
	err := database.From(ctx, r.db).Table("users").Select("user_id::text AS user_id, name").
		Where("tenant_id = ? AND user_id IN ?", tid, ids).Scan(&people).Error
	if err != nil {
		return fmt.Errorf("users: read the names of the people who changed: %w", err)
	}
	names := make(map[string]string, len(people))
	for _, p := range people {
		names[p.UserID] = p.Name
	}
	for i := range rows {
		if rows[i].ChangedBy == nil {
			continue
		}
		if n, ok := names[*rows[i].ChangedBy]; ok {
			rows[i].ChangedByName = &n
		}
	}
	return nil
}
