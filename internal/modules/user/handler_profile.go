package user

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/request"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

const (
	pictureMaxBytes   = 5 << 20  // the largest picture of a user
	multipartOverhead = 64 << 10 // room for the multipart framing around the file
	pictureMemory     = 1 << 20  // what ParseMultipartForm keeps in memory before it uses temporary files
)

// putPicture stores the uploaded image as the picture of the user.
func (h *Handler) putPicture(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, pictureMaxBytes+multipartOverhead)
	if err := c.Request.ParseMultipartForm(pictureMemory); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			response.Abort(c, response.CodePayloadTooLarge, "The picture is larger than "+strconv.Itoa(pictureMaxBytes>>20)+" MiB.")
			return
		}
		response.Abort(c, response.CodeInvalidRequest, "Send the picture as multipart/form-data.")
		return
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	fh, err := c.FormFile("file")
	if err != nil {
		response.Abort(c, response.CodeInvalidRequest, "The file field is required.")
		return
	}
	if fh.Size > pictureMaxBytes {
		response.Abort(c, response.CodePayloadTooLarge, "The picture is larger than "+strconv.Itoa(pictureMaxBytes>>20)+" MiB.")
		return
	}
	src, err := fh.Open()
	if err != nil {
		response.Fail(c, err)
		return
	}
	defer func() { _ = src.Close() }()
	u, err := h.svc.SetPictureAs(c.Request.Context(), h.actor(c), id, fh.Filename, src)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, u)
}

// deletePicture removes the picture of the user.
func (h *Handler) deletePicture(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	u, err := h.svc.RemovePictureAs(c.Request.Context(), h.actor(c), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, u)
}

// transfers lists the moves of the user between units and groups, newest first.
func (h *Handler) transfers(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	list, err := h.svc.TransfersAs(c.Request.Context(), h.actor(c), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	response.OK(c, list)
}

// documentProfile adds the picture and history endpoints of /users to the OpenAPI document.
func (h *Handler) documentProfile(d *openapi.Doc) {
	const tag = "users"
	var u User
	d.Add(openapi.Op{Method: "PUT", Path: h.base + "/:id/avatar", Tag: tag, Result: u,
		Summary: "Set the picture of a user (multipart/form-data, field file; PNG, JPEG, GIF or WebP, at most 5 MiB). The old picture is removed",
		Upload:  &openapi.Upload{File: "file"}})
	d.Add(openapi.Op{Method: "DELETE", Path: h.base + "/:id/avatar", Summary: "Remove the picture of a user", Tag: tag, Result: u})
	d.Add(openapi.Op{Method: "GET", Path: h.base + "/:id/transfers", Tag: tag, Result: []Transfer{},
		Summary: "The moves of a user between units and groups, newest first (at most 200)"})
}

// SelfHandler serves what every signed-in user may read without being granted an endpoint: their own profile
// and the pictures of the users they can see. It is under /auth, which RBAC never decides (what a user sees is
// decided by the user visibility of their group).
type SelfHandler struct {
	svc *Service
	mw  []gin.HandlerFunc
}

// NewSelfHandler creates the handler. mw is the authentication and the tenant transaction, without Authorize.
func NewSelfHandler(svc *Service, mw ...gin.HandlerFunc) *SelfHandler {
	return &SelfHandler{svc: svc, mw: mw}
}

// RegisterRoutes registers /auth/profile and /auth/users/:id/avatar under rg (normally /api/v1).
func (h *SelfHandler) RegisterRoutes(rg *gin.RouterGroup) {
	g := rg.Group("/auth", h.mw...)
	g.GET("/profile", h.profile)
	g.GET("/users/:id/avatar", h.picture)
}

// Document adds the endpoints to the OpenAPI document.
func (h *SelfHandler) Document(d *openapi.Doc) {
	var u User
	d.Add(openapi.Op{Method: "GET", Path: "/api/v1/auth/profile", Tag: "auth", Result: u,
		Summary: "Who the signed-in user is: name, email, group, level, unit and picture"})
	d.Add(openapi.Op{Method: "GET", Path: "/api/v1/auth/users/:id/avatar", Tag: "auth", Binary: true,
		Summary: "The picture of a user the signed-in user can see (404 when there is none)"})
}

func (h *SelfHandler) profile(c *gin.Context) {
	u, err := h.svc.Profile(c.Request.Context(), actorOf(c))
	if err != nil {
		failUser(c, err)
		return
	}
	response.OK(c, u)
}

// picture streams the picture. The type is the one detected at upload, with nosniff and a sandboxing CSP, so a
// browser never runs it as a page.
func (h *SelfHandler) picture(c *gin.Context) {
	id, ok := request.UUIDParam(c, "id")
	if !ok {
		return
	}
	p, err := h.svc.OpenPictureAs(c.Request.Context(), actorOf(c), id)
	if err != nil {
		failUser(c, err)
		return
	}
	defer func() { _ = p.Content.Close() }()
	hd := c.Writer.Header()
	hd.Set("Content-Type", p.ContentType)
	hd.Set("Content-Length", strconv.FormatInt(p.Size, 10))
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	hd.Set("Cache-Control", "private, max-age=300")
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, p.Content); err != nil {
		_ = c.Error(err) // the status is sent already: the access log records the interrupted download
	}
}
