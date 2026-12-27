package unit

import (
	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/crud"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
)

// createInput and updateInput are the only fields a client can set. A new code also changes the codes below.
type createInput struct {
	Code string `json:"code" binding:"required,number,max=30"` // digits only
	Name string `json:"name" binding:"required,max=150"`
}

type updateInput struct { // pointers: nil means "not sent"
	Code *string `json:"code" binding:"omitempty,number,max=30"` // digits only
	Name *string `json:"name" binding:"omitempty,min=1,max=150"`
}

// Handler serves /units with the standard endpoints of crud.Handler. Give these endpoints only to the
// administrators of the tenant: the list shows the whole tree.
type Handler struct {
	h  *crud.Handler[Unit, *Unit, createInput, updateInput]
	mw []gin.HandlerFunc
}

// NewHandler creates the handler. mw runs before every endpoint (Authenticate, TenantTx, Authorize).
func NewHandler(svc *Service, mw ...gin.HandlerFunc) *Handler {
	h := crud.New(crud.Config[Unit, *Unit, createInput, updateInput]{
		Store:      svc,
		Filterable: []string{"code", "name"},
		Contains:   []string{"name"},
		Sortable:   []string{"code", "name", "created_at"},
		Build: func(in createInput) *Unit {
			return &Unit{Code: in.Code, Name: in.Name}
		},
		Changes: func(in updateInput) map[string]any {
			m := map[string]any{}
			if in.Code != nil {
				m["code"] = *in.Code
			}
			if in.Name != nil {
				m["name"] = *in.Name
			}
			return m
		},
	})
	return &Handler{h: h, mw: mw}
}

// Document adds the endpoints to the OpenAPI document.
func (h *Handler) Document(d *openapi.Doc) { h.h.Document(d) }

// RegisterRoutes registers /units under rg (normally /api/v1).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	h.h.Register(rg.Group("/units"), h.mw...)
}
