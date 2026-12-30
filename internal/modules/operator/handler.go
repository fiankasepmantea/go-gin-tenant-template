package operator

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/ratelimit"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

const (
	maxBody       = 8 << 10
	failedLimit   = 10
	failedWindow  = 15 * time.Minute
	defaultWithin = 30
)

// KeyHash returns the hex SHA-256 of an operator key: the value of OPERATOR_KEY_SHA256.
func KeyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// ValidKeyHash reports whether s looks like a hex SHA-256.
func ValidKeyHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Handler serves /operator/*. It is not a tenant route: the caller is the operator of the installation, known by a
// secret key (Authorization: Bearer <key>) of which only the SHA-256 is configured. Wrong keys are counted per
// address and, after too many, refused for a while.
type Handler struct {
	svc     *Service
	hash    []byte // the decoded SHA-256 of the key
	limiter *ratelimit.Limiter
	base    string
}

// NewHandler creates the handler. keyHash is OPERATOR_KEY_SHA256 (hex). limiter may be nil.
func NewHandler(svc *Service, keyHash string, limiter *ratelimit.Limiter) (*Handler, error) {
	if !ValidKeyHash(keyHash) {
		return nil, errors.New("operator: the key hash must be 64 hex characters")
	}
	h, _ := hex.DecodeString(keyHash)
	return &Handler{svc: svc, hash: h, limiter: limiter}, nil
}

// RegisterRoutes registers, under rg (normally /api/v1):
//
//	GET  /operator/tenants                  every tenant with its contract
//	GET  /operator/tenants/due?within=30    active tenants whose contract ends within N days
//	POST /operator/tenants                  create a tenant with its first administrator
//	PATCH /operator/tenants/:code           rename a tenant
//	PUT  /operator/tenants/:code/contract   set the contract
//	POST /operator/tenants/:code/suspend    suspend
//	POST /operator/tenants/:code/resume     resume
//	POST /operator/enforce                  suspend every tenant whose contract ran out
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	h.base = rg.BasePath()
	g := rg.Group("/operator", h.authenticate)
	g.GET("/tenants", h.list)
	g.GET("/tenants/due", h.due)
	g.POST("/tenants", h.create)
	g.PATCH("/tenants/:code", h.rename)
	g.PUT("/tenants/:code/contract", h.setContract)
	g.POST("/tenants/:code/suspend", h.suspend)
	g.POST("/tenants/:code/resume", h.resume)
	g.POST("/enforce", h.enforce)
}

type enforceResult struct {
	Suspended []string `json:"suspended"`
}

type createRequest struct {
	Code  string     `json:"code" binding:"required,min=2,max=63"`
	Name  string     `json:"name" binding:"required,max=200"`
	Admin AdminInput `json:"admin" binding:"required"`
}

type renameRequest struct {
	Name string `json:"name" binding:"required,max=200"`
}

type suspendRequest struct {
	Reason string `json:"reason" binding:"max=200"`
}

// Document adds the endpoints to the OpenAPI document.
func (h *Handler) Document(d *openapi.Doc) {
	if h.base == "" {
		return
	}
	const tag = "operator"
	const auth = "Needs the operator key as Authorization: Bearer <key>, not a user token. "
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/operator/tenants", Tag: tag, Result: View{}, Kind: openapi.List,
		Summary: auth + "Every tenant with its contract, the ones that need attention first"})
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/operator/tenants/due", Tag: tag, Result: View{}, Kind: openapi.List,
		Query:   []openapi.Param{{Name: "within", Description: "days (default 30)"}},
		Summary: auth + "Active tenants whose contract ends within N days or already ended"})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/operator/tenants", Tag: tag, Body: createRequest{}, Result: View{}, Status: 201,
		Summary: auth + "Create a tenant with its first administrator (group admin with full access); the tenant starts without a contract end"})
	d.Add(openapi.Op{Method: "PATCH", Path: h.base + "/operator/tenants/:code", Tag: tag, Body: renameRequest{}, Result: View{},
		Summary: auth + "Rename a tenant"})
	d.Add(openapi.Op{Method: "PUT", Path: h.base + "/operator/tenants/:code/contract", Tag: tag, Body: ContractInput{}, Result: View{},
		Summary: auth + "Set the contract of a tenant; fields left out are kept, an empty date clears it"})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/operator/tenants/:code/suspend", Tag: tag, Body: suspendRequest{}, Kind: openapi.Message,
		Summary: auth + "Suspend a tenant: nobody can sign in and every refresh token is revoked"})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/operator/tenants/:code/resume", Tag: tag, Kind: openapi.Message,
		Summary: auth + "Resume a suspended tenant"})
	d.Add(openapi.Op{Method: "POST", Path: h.base + "/operator/enforce", Tag: tag, Result: enforceResult{},
		Summary: auth + "Suspend every tenant whose contract and grace days ran out"})
}

func (h *Handler) authenticate(c *gin.Context) {
	ctx := c.Request.Context()
	checks := []ratelimit.Check{{Key: "operator:ip:" + c.ClientIP(), Limit: failedLimit, Window: failedWindow}}
	if h.limiter != nil {
		if wait, blocked := h.limiter.Blocked(ctx, checks); blocked {
			secs := int64(wait.Seconds()) + 1
			c.Header("Retry-After", strconv.FormatInt(secs, 10))
			response.Abort(c, response.CodeRateLimited, "Too many attempts. Please try again later.")
			return
		}
	}
	key, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	if !ok || subtle.ConstantTimeCompare(sum[:], h.hash) != 1 {
		if h.limiter != nil {
			h.limiter.Hit(ctx, checks)
		}
		response.Abort(c, response.CodeUnauthorized, "")
		return
	}
	c.Next()
}

func (h *Handler) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrInvalid):
		response.Abort(c, response.CodeValidationFailed, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
	case errors.Is(err, ErrOnboardingOff):
		response.Abort(c, response.CodeNotFound, "Creating tenants is not enabled.")
	case errors.Is(err, core.ErrNotFound):
		response.Abort(c, response.CodeNotFound, "")
	case errors.Is(err, core.ErrConflict):
		response.Abort(c, response.CodeConflict, "A tenant with this code, or this username or e-mail address, already exists.")
	default:
		response.Fail(c, err)
	}
}

func bind(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
	if err := c.ShouldBindJSON(dst); err != nil {
		response.Abort(c, response.CodeInvalidRequest, "The request body is invalid.")
		return false
	}
	return true
}

func page(c *gin.Context, vs []View) { response.Paginated(c, vs, int64(len(vs)), 1, max(len(vs), 1)) }

func (h *Handler) list(c *gin.Context) {
	vs, err := h.svc.List(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	page(c, vs)
}

func (h *Handler) due(c *gin.Context) {
	within := defaultWithin
	if raw := c.Query("within"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 3650 {
			response.Abort(c, response.CodeInvalidRequest, "within must be a number of days between 0 and 3650.")
			return
		}
		within = n
	}
	vs, err := h.svc.Due(c.Request.Context(), within)
	if err != nil {
		h.fail(c, err)
		return
	}
	page(c, vs)
}

func (h *Handler) setContract(c *gin.Context) {
	var in ContractInput
	if !bind(c, &in) {
		return
	}
	v, err := h.svc.SetContract(c.Request.Context(), c.Param("code"), in)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, v)
}

func (h *Handler) suspend(c *gin.Context) {
	var in suspendRequest
	if c.Request.ContentLength != 0 && !bind(c, &in) {
		return
	}
	if err := h.svc.Suspend(c.Request.Context(), c.Param("code"), strings.TrimSpace(in.Reason)); err != nil {
		h.fail(c, err)
		return
	}
	response.Message(c, "Tenant suspended.")
}

func (h *Handler) resume(c *gin.Context) {
	if err := h.svc.Resume(c.Request.Context(), c.Param("code")); err != nil {
		h.fail(c, err)
		return
	}
	response.Message(c, "Tenant resumed.")
}

func (h *Handler) enforce(c *gin.Context) {
	done, err := h.svc.Enforce(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	if done == nil {
		done = []string{}
	}
	response.OK(c, enforceResult{Suspended: done})
}

func (h *Handler) create(c *gin.Context) {
	var req createRequest
	if !bind(c, &req) {
		return
	}
	v, err := h.svc.Create(c.Request.Context(), req.Code, req.Name, req.Admin)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Created(c, v)
}

func (h *Handler) rename(c *gin.Context) {
	var req renameRequest
	if !bind(c, &req) {
		return
	}
	v, err := h.svc.Rename(c.Request.Context(), c.Param("code"), req.Name)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, v)
}
