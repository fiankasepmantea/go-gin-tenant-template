package user

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/middleware"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/request"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

type createInput struct {
	Username  string  `json:"username" binding:"required,min=3,max=64"`
	Email     string  `json:"email" binding:"required,email,max=254"`
	Phone     string  `json:"phone" binding:"max=32"` // WhatsApp number; 0812... or +62812...; saved as +62812...
	Name      string  `json:"name" binding:"required,max=100"`
	Password  string  `json:"password" binding:"required"`
	GroupID   *string `json:"group_id" binding:"omitempty,uuid"`
	GroupRank *int    `json:"group_rank" binding:"omitempty,min=0,max=1000"` // default 0
	UnitID    *string `json:"unit_id" binding:"omitempty,uuid"`
	// PositionID is the job of the user (see the position module). Without group_rank, the level of the user is the
	// level of the position.
	PositionID *string `json:"position_id" binding:"omitempty,uuid"`
	// ExtraGroupIDs: more groups for a person with two roles (their permissions add up). At most 20.
	ExtraGroupIDs []string `json:"extra_group_ids" binding:"omitempty,max=20,dive,uuid"`
	IsActive      *bool    `json:"is_active"` // default true
}

type updateInput struct { // pointers: nil means "not sent"
	Email     *string `json:"email" binding:"omitempty,email,max=254"`
	Phone     *string `json:"phone" binding:"omitempty,max=32"` // "" removes the number
	Name      *string `json:"name" binding:"omitempty,min=1,max=100"`
	GroupID   *string `json:"group_id" binding:"omitempty,uuid|eq="` // "" removes the user from the group
	GroupRank *int    `json:"group_rank" binding:"omitempty,min=0,max=1000"`
	UnitID    *string `json:"unit_id" binding:"omitempty,uuid|eq="` // "" removes the user from the unit
	// PositionID "" removes the position. A new position sets the level too, unless group_rank is sent.
	PositionID *string `json:"position_id" binding:"omitempty,uuid|eq="`
	// ExtraGroupIDs replaces the extra groups; absent leaves them as they are, [] removes them all.
	ExtraGroupIDs []string `json:"extra_group_ids" binding:"omitempty,max=20,dive,uuid"`
	IsActive      *bool    `json:"is_active"`
}

type passwordInput struct {
	Password string `json:"password" binding:"required"`
}

// Handler serves /users: the tenant administrator manages the users of the own tenant. It reads the request and
// writes the response; the rules are in the Service. Passwords never leave the server (User.PasswordHash has no
// JSON tag).
type Handler struct {
	svc  *Service
	imp  *Importer
	mw   []gin.HandlerFunc
	base string
}

// NewHandler creates the handler. mw runs before every endpoint (Authenticate, TenantTx, Authorize).
func NewHandler(svc *Service, imp *Importer, mw ...gin.HandlerFunc) *Handler {
	return &Handler{svc: svc, imp: imp, mw: mw}
}

var userPolicy = request.ListPolicy{
	Filterable: []string{"is_active", "group_id", "unit_id", "position_id"},
	Contains:   []string{"username", "email", "name"},
	Sortable:   []string{"username", "email", "name", "created_at"},
	Search:     true, // ?q=: name, username, email, and the name of the unit or group
}

// RegisterRoutes registers /users under rg (normally /api/v1).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	h.base = rg.BasePath() + "/users"
	g := rg.Group("/users", h.mw...)
	g.GET("", h.list)
	g.GET("/import/template", h.importTemplate)
	g.POST("/import", h.importUsers)
	g.GET("/:id", h.get)
	g.POST("", h.create)
	g.PATCH("/:id", h.update)
	g.DELETE("/:id", h.remove)
	g.POST("/:id/transfer", h.transfer)
	g.POST("/:id/promote", h.promote)
	g.POST("/:id/demote", h.demote)
	g.POST("/:id/password", h.setPassword)
	g.PUT("/:id/avatar", h.putPicture)
	g.DELETE("/:id/avatar", h.deletePicture)
	g.GET("/:id/transfers", h.transfers)
}

// Document adds the endpoints to the OpenAPI document.
func (h *Handler) Document(d *openapi.Doc) {
	if h.base == "" {
		return
	}
	const tag = "users"
	var u User
	q := []openapi.Param{
		{Name: "page", Description: "page number, from 1"}, {Name: "per_page", Description: "items per page (at most 100)"},
		{Name: "sort", Description: "columns, a leading - means descending. Allowed: " + strings.Join(userPolicy.Sortable, ", ")},
		{Name: "from", Description: "created_at from"}, {Name: "to", Description: "created_at until, inclusive"},
	}
	for _, c := range userPolicy.Filterable {
		q = append(q, openapi.Param{Name: c, Description: "equality filter"})
	}
	q = append(q, openapi.Param{Name: "q", Description: "search: the text is in the name, username, email, unit name or group name, ignoring case"})
	for _, c := range userPolicy.Contains {
		q = append(q, openapi.Param{Name: c, Description: "contains the text, ignoring case"})
	}
	d.Add(openapi.Op{Method: "GET", Path: h.base, Summary: "List users of the tenant", Tag: tag, Result: u, Kind: openapi.List, Query: q})
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/:id", Summary: "Get a user", Tag: tag, Result: u})
	d.Add(openapi.Op{Method: "POST", Path: h.base, Summary: "Create a user in the tenant", Tag: tag, Body: createInput{}, Result: u, Status: 201})
	d.Add(openapi.Op{Method: "PATCH", Path: h.base + "/:id", Summary: "Change a user (send only what changes; group_id \"\" removes the group; group_rank is 0-1000; unit_id \"\" removes the unit; position_id \"\" removes the position and a new position sets group_rank unless it is sent; extra_group_ids replaces the extra groups of a person with two roles). Deactivating ends the sessions", Tag: tag, Body: updateInput{}, Result: u})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/:id/transfer", Summary: "Transfer (Mutasi): move a user to another unit and/or group; the level stays", Tag: tag, Body: transferInput{}, Result: u})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/:id/promote", Summary: "Promote (Naik jabatan): a position with a higher level than the user has now; the level follows the position", Tag: tag, Body: levelInput{}, Result: u})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/:id/demote", Summary: "Demote (Turun jabatan): a position with a lower level than the user has now; the level follows the position", Tag: tag, Body: levelInput{}, Result: u})
	d.Add(openapi.Op{Method: "DELETE", Path: h.base + "/:id", Summary: "Delete a user and end the sessions", Tag: tag, Kind: openapi.Message})
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/import/template", Summary: "Download the .xlsx template for importing users", Tag: tag, Binary: true})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/import", Tag: tag, Result: ImportResult{}, Status: 200,
		Summary: "Create many users from an .xlsx file (multipart/form-data, field file; dry_run=true only checks). All or nothing: any invalid row, nothing is created",
		Upload:  &openapi.Upload{File: "file", Fields: []openapi.Param{{Name: "dry_run", Description: "true: check the file, create nothing"}}}})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/:id/password", Summary: "Set a new password for a user and end the sessions", Tag: tag, Body: passwordInput{}, Kind: openapi.Message})
	h.documentProfile(d)
}

func (h *Handler) list(c *gin.Context) {
	params, err := request.ParseList(c, userPolicy)
	if err != nil {
		response.Fail(c, err)
		return
	}
	page, err := h.svc.ListVisible(c.Request.Context(), h.actor(c), params)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Paginated(c, page.Items, page.Total, page.Page, page.PerPage)
}

func (h *Handler) get(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	u, err := h.svc.GetVisible(c.Request.Context(), h.actor(c), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, u)
}

func (h *Handler) create(c *gin.Context) {
	var in createInput
	if !request.BindJSON(c, &in, 0) {
		return
	}
	ctx := c.Request.Context()
	u, err := h.svc.CreateAs(ctx, h.actor(c), CreateInput(in))
	if err != nil {
		h.fail(c, err)
		return
	}
	if u.GroupID != nil || u.UnitID != nil || u.PositionID != nil || len(in.ExtraGroupIDs) > 0 { // the response carries group_name and unit_name, like the list
		if full, err := h.svc.GetByID(ctx, u.ID); err == nil {
			u = full
		}
	}
	response.Created(c, u)
}

func (h *Handler) update(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	var in updateInput
	if !request.BindJSON(c, &in, 0) {
		return
	}
	u, err := h.svc.UpdateProfile(c.Request.Context(), h.actor(c), id, Changes(in))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, u)
}

type transferInput struct {
	UnitID  *string `json:"unit_id" binding:"omitempty,uuid"`
	GroupID *string `json:"group_id" binding:"omitempty,uuid"`
}

type levelInput struct {
	PositionID string  `json:"position_id" binding:"required,uuid"`
	GroupID    *string `json:"group_id" binding:"omitempty,uuid"`
}

// transfer moves a user to another unit and/or group (the action Mutasi).
func (h *Handler) transfer(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	var in transferInput
	if !request.BindJSON(c, &in, 0) {
		return
	}
	u, err := h.svc.Move(c.Request.Context(), h.actor(c), id, in.UnitID, in.GroupID)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, u)
}

func (h *Handler) promote(c *gin.Context) { h.level(c, true) }
func (h *Handler) demote(c *gin.Context)  { h.level(c, false) }

// level gives a user a position with a higher (promote) or lower (demote) level.
func (h *Handler) level(c *gin.Context, up bool) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	var in levelInput
	if !request.BindJSON(c, &in, 0) {
		return
	}
	u, err := h.svc.ChangeLevel(c.Request.Context(), h.actor(c), id, in.PositionID, in.GroupID, up)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, u)
}

func (h *Handler) remove(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Delete(c.Request.Context(), h.actor(c), id); err != nil {
		h.fail(c, err)
		return
	}
	response.Message(c, "Deleted.")
}

func (h *Handler) setPassword(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	var in passwordInput
	if !request.BindJSON(c, &in, 0) {
		return
	}
	if err := h.svc.SetPasswordAs(c.Request.Context(), h.actor(c), id, in.Password); err != nil {
		h.fail(c, err)
		return
	}
	response.Message(c, "Password changed.")
}

// actor is the id of the user who makes the request.
func (h *Handler) actor(c *gin.Context) string { return actorOf(c) }

func actorOf(c *gin.Context) string {
	if claims, ok := middleware.ClaimsFrom(c); ok {
		return claims.UserID
	}
	return ""
}

// fail turns the errors of the service into responses; everything else goes through response.Fail.
func (h *Handler) fail(c *gin.Context, err error) { failUser(c, err) }

func failUser(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrNotImage):
		response.Fail(c, &response.Error{
			Code: response.CodeValidationFailed, Message: "The file must be an image (PNG, JPEG, GIF or WebP).",
			Details: []response.FieldError{{Field: "file", Rule: "type"}},
		})
	case errors.Is(err, ErrNoPictures):
		response.Abort(c, response.CodeNotFound, "Pictures are not available.")
	case errors.Is(err, ErrOwnAccount):
		response.Abort(c, response.CodeForbidden, "You cannot deactivate or delete your own account.")
	case errors.Is(err, ErrOutsideGroup):
		response.Abort(c, response.CodeForbidden, "You can only manage users of your own group.")
	case errors.Is(err, ErrOutsideUnit):
		response.Abort(c, response.CodeForbidden, "You can only manage users of your own unit and the units below it.")
	case errors.Is(err, ErrAboveRank):
		response.Abort(c, response.CodeAboveRank, "The level of the user must be below your own level (the level of the position, or of the group, is above it).")
	case errors.Is(err, ErrUseCareerAction):
		response.Abort(c, response.CodeForbidden, "Moving a user or changing the level is done with Transfer, Promote or Demote, which need their own permission.")
	case errors.Is(err, ErrWrongDirection):
		response.Fail(c, &response.Error{
			Code: response.CodeValidationFailed, Message: "A promotion needs a higher level than the user has now, a demotion a lower one.",
			Details: []response.FieldError{{Field: "position_id", Rule: "direction"}},
		})
	case errors.Is(err, ErrPositionTaken):
		response.Abort(c, response.CodePositionTaken, "The unit already has the most users this position allows.")
	case errors.Is(err, ErrInvalidPhone):
		response.Fail(c, &response.Error{
			Code: response.CodeValidationFailed, Message: "The WhatsApp number is not valid.",
			Details: []response.FieldError{{Field: "phone", Rule: "phone"}},
		})
	case errors.Is(err, ErrWeakPassword):
		rule, msg := "min", "The password is too short."
		if errors.Is(err, password.ErrTooLong) {
			rule, msg = "max", "The password is too long."
		}
		response.Fail(c, &response.Error{
			Code: response.CodeValidationFailed, Message: msg,
			Details: []response.FieldError{{Field: "password", Rule: rule}},
		})
	default:
		response.Fail(c, err)
	}
}
