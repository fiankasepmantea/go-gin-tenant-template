package position

import (
	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/crud"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
)

type createInput struct {
	Name        string `json:"name" binding:"required,max=100"`
	Level       int    `json:"level" binding:"min=0,max=1000"` // higher is more senior
	Description string `json:"description" binding:"max=300"`
	// MaxPerUnit: the most holders in one unit (1 for the head of a unit); 0: no limit (a member).
	MaxPerUnit int `json:"max_per_unit" binding:"min=0,max=1000"`
}

type updateInput struct { // pointers: nil means "not sent"
	Name        *string `json:"name" binding:"omitempty,min=1,max=100"`
	Level       *int    `json:"level" binding:"omitempty,min=0,max=1000"`
	Description *string `json:"description" binding:"omitempty,max=300"`
	MaxPerUnit  *int    `json:"max_per_unit" binding:"omitempty,min=0,max=1000"`
}

// Handler serves /positions with the standard endpoints of crud.Handler. Reading is safe to give to everyone who
// adds users (the form lists the positions); writing is for the administrators.
type Handler struct {
	h  *crud.Handler[Position, *Position, createInput, updateInput]
	mw []gin.HandlerFunc
}

// NewHandler creates the handler. mw runs before every endpoint (Authenticate, TenantTx, Authorize).
func NewHandler(svc *Service, mw ...gin.HandlerFunc) *Handler {
	h := crud.New(crud.Config[Position, *Position, createInput, updateInput]{
		Store:      svc,
		Filterable: []string{"level"},
		Contains:   []string{"name"},
		Sortable:   []string{"level", "name", "created_at"},
		Build: func(in createInput) *Position {
			return &Position{Name: in.Name, Level: in.Level, Description: in.Description, MaxPerUnit: in.MaxPerUnit}
		},
		Changes: func(in updateInput) map[string]any {
			m := map[string]any{}
			if in.Name != nil {
				m["name"] = *in.Name
			}
			if in.Level != nil {
				m["level"] = *in.Level
			}
			if in.Description != nil {
				m["description"] = *in.Description
			}
			if in.MaxPerUnit != nil {
				m["max_per_unit"] = *in.MaxPerUnit
			}
			return m
		},
	})
	return &Handler{h: h, mw: mw}
}

// Document adds the endpoints to the OpenAPI document.
func (h *Handler) Document(d *openapi.Doc) { h.h.Document(d) }

// RegisterRoutes registers /positions under rg (normally /api/v1).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	h.h.Register(rg.Group("/positions"), h.mw...)
}
