package branding

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/middleware"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

const (
	logoMaxBytes      = 2 << 20  // the largest logo
	multipartOverhead = 64 << 10 // room for the multipart framing around the file
	logoMemory        = 1 << 20  // what ParseMultipartForm keeps in memory before it uses temporary files
)

// Handler serves the branding of tenants.
type Handler struct {
	svc  *Service
	mw   []gin.HandlerFunc
	base string
}

// NewHandler creates the handler. mw is the chain of the authenticated routes (authentication, tenant
// transaction, authorization); the public routes use none.
func NewHandler(svc *Service, mw ...gin.HandlerFunc) *Handler { return &Handler{svc: svc, mw: mw} }

// RegisterRoutes registers, under rg (normally /api/v1):
//
//	GET    /public/tenants/:code/branding   name and logo address of a tenant, no sign-in
//	GET    /public/tenants/:code/logo       the logo, no sign-in
//	GET    /tenant                          the own tenant
//	PUT    /tenant/logo                     set the logo of the own tenant (multipart, field file)
//	DELETE /tenant/logo                     remove it
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	h.base = rg.BasePath()
	p := rg.Group("/public/tenants/:code")
	p.GET("/branding", h.branding)
	p.GET("/logo", h.publicLogo)

	g := rg.Group("/tenant", h.mw...)
	g.GET("", h.current)
	g.PUT("/logo", h.putLogo)
	g.DELETE("/logo", h.deleteLogo)
}

// Document adds the endpoints to the OpenAPI document.
func (h *Handler) Document(d *openapi.Doc) {
	if h.base == "" {
		return
	}
	const tag = "tenant"
	var in Info
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/public/tenants/:code/branding", Tag: tag, Public: true, Result: in,
		Summary: "Name and logo address of a tenant, for the login page (no sign-in; 404 for an unknown or suspended tenant)"})
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/public/tenants/:code/logo", Tag: tag, Public: true, Binary: true,
		Summary: "The logo of a tenant (no sign-in; 404 when there is none)"})
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/tenant", Tag: tag, Result: in, Summary: "The own tenant: code, name and logo address"})
	d.Add(openapi.Op{Method: "PUT", Path: h.base + "/tenant/logo", Tag: tag, Result: in,
		Summary: "Set the logo of the own tenant (multipart/form-data, field file; PNG, JPEG, GIF or WebP, at most 2 MiB). The old logo is removed",
		Upload:  &openapi.Upload{File: "file"}})
	d.Add(openapi.Op{Method: "DELETE", Path: h.base + "/tenant/logo", Tag: tag, Result: in, Summary: "Remove the logo of the own tenant"})
}

func (h *Handler) fail(c *gin.Context, err error) {
	if errors.Is(err, ErrNotImage) {
		response.Fail(c, &response.Error{
			Code: response.CodeValidationFailed, Message: "The file must be an image (PNG, JPEG, GIF or WebP).",
			Details: []response.FieldError{{Field: "file", Rule: "type"}},
		})
		return
	}
	response.Fail(c, err)
}

func (h *Handler) branding(c *gin.Context) {
	in, err := h.svc.Branding(c.Request.Context(), c.Param("code"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=60")
	response.OK(c, in)
}

// publicLogo streams the logo. The type is the one detected at upload, with nosniff and a sandboxing CSP, so a
// browser never runs it as a page. The file id is the ETag: a new logo is a new file.
func (h *Handler) publicLogo(c *gin.Context) {
	l, err := h.svc.OpenPublicLogo(c.Request.Context(), c.Param("code"))
	if err != nil {
		h.fail(c, err)
		return
	}
	defer func() { _ = l.Content.Close() }()
	etag := `"` + l.FileID + `"`
	hd := c.Writer.Header()
	hd.Set("ETag", etag)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	hd.Set("Cache-Control", "public, max-age=300")
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return
	}
	hd.Set("Content-Type", l.ContentType)
	hd.Set("Content-Length", strconv.FormatInt(l.Size, 10))
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, l.Content); err != nil {
		_ = c.Error(err) // the status is sent already: the access log records the interrupted download
	}
}

func (h *Handler) current(c *gin.Context) {
	in, err := h.svc.Current(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, in)
}

func (h *Handler) putLogo(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, logoMaxBytes+multipartOverhead)
	if err := c.Request.ParseMultipartForm(logoMemory); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			response.Abort(c, response.CodePayloadTooLarge, "The logo is larger than "+strconv.Itoa(logoMaxBytes>>20)+" MiB.")
			return
		}
		response.Abort(c, response.CodeInvalidRequest, "Send the logo as multipart/form-data.")
		return
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	fh, err := c.FormFile("file")
	if err != nil {
		response.Abort(c, response.CodeInvalidRequest, "The file field is required.")
		return
	}
	if fh.Size > logoMaxBytes {
		response.Abort(c, response.CodePayloadTooLarge, "The logo is larger than "+strconv.Itoa(logoMaxBytes>>20)+" MiB.")
		return
	}
	src, err := fh.Open()
	if err != nil {
		response.Fail(c, err)
		return
	}
	defer func() { _ = src.Close() }()
	actor := ""
	if claims, ok := middleware.ClaimsFrom(c); ok {
		actor = claims.UserID
	}
	in, err := h.svc.SetLogo(c.Request.Context(), actor, fh.Filename, src)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, in)
}

func (h *Handler) deleteLogo(c *gin.Context) {
	in, err := h.svc.RemoveLogo(c.Request.Context())
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, in)
}
