package session

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/middleware"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

// otpService is what the handler needs for one-time codes. *Account implements it; when the account service of a
// handler does not, the routes are not registered.
type otpService interface {
	RequestOTP(ctx context.Context, in OTPRequest) error
	ResetWithOTP(ctx context.Context, in OTPReset) error
	RequestChangeOTP(ctx context.Context, who Actor, channel, ip string) error
	RequestContactOTP(ctx context.Context, who Actor, channel, contact, ip string) error
	ChangeContact(ctx context.Context, who Actor, in ContactInput) error
}

// registerOTP adds the routes of the one-time codes (the group is /auth):
//
//	POST /password/otp/request            {tenant_code?, identifier, channel}            always 202
//	POST /platform/password/otp/request   {identifier, channel}                          always 202
//	POST /password/otp/reset              {tenant_code?, identifier, code, new_password} 204
//	POST /platform/password/otp/reset     {identifier, code, new_password}               204
//	POST /password/change/otp             {channel}                  202, needs a token
//	POST /account/contact/otp             {channel, contact}         202, needs a token: the code goes to the NEW contact
//	PUT  /account/contact                 {channel, contact, code}   204, needs a token
//
// channel is "email" or "whatsapp".
func (h *Handler) registerOTP(g *gin.RouterGroup) {
	o, ok := h.account.(otpService)
	if !ok {
		return
	}
	h.otp = o
	g.POST("/password/otp/request", h.otpRequest(false))
	g.POST("/platform/password/otp/request", h.otpRequest(true))
	g.POST("/password/otp/reset", h.otpReset(false))
	g.POST("/platform/password/otp/reset", h.otpReset(true))
	g.POST("/password/change/otp", h.authenticate, h.changeOTP)
	g.POST("/account/contact/otp", h.authenticate, h.contactOTP)
	g.PUT("/account/contact", h.authenticate, h.contactChange)
}

type otpRequestBody struct {
	TenantCode string `json:"tenant_code" binding:"max=63"`
	Identifier string `json:"identifier" binding:"required,max=255"`
	Channel    string `json:"channel" binding:"required,oneof=email whatsapp"`
}

type otpResetBody struct {
	TenantCode  string `json:"tenant_code" binding:"max=63"`
	Identifier  string `json:"identifier" binding:"required,max=255"`
	Code        string `json:"code" binding:"required,max=16"`
	NewPassword string `json:"new_password" binding:"required,max=1024"`
}

type channelBody struct {
	Channel string `json:"channel" binding:"required,oneof=email whatsapp"`
}

type contactBody struct {
	Channel string `json:"channel" binding:"required,oneof=email whatsapp"`
	Contact string `json:"contact" binding:"required,max=254"`
}

type contactChangeBody struct {
	contactBody
	Code string `json:"code" binding:"required,max=16"`
}

func (h *Handler) tenantCodeOf(c *gin.Context, platform bool, fromBody string) string {
	if platform || h.resolver == nil {
		return fromBody
	}
	if resolved, ok := h.resolver.Resolve(c.Request); ok {
		return resolved
	}
	return fromBody
}

func (h *Handler) actorOf(c *gin.Context) (Actor, bool) {
	claims, ok := middleware.ClaimsFrom(c)
	if !ok {
		response.Abort(c, response.CodeUnauthorized, "Authentication is required.")
		return Actor{}, false
	}
	return Actor{UserID: claims.UserID, TenantID: claims.TenantID, Level: claims.Level}, true
}

func (h *Handler) accepted(c *gin.Context, msg string) {
	c.JSON(http.StatusAccepted, response.SuccessBody{Success: true, Code: http.StatusAccepted, Message: msg})
}

func (h *Handler) otpRequest(platform bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req otpRequestBody
		if !bind(c, &req) {
			return
		}
		err := h.otp.RequestOTP(c.Request.Context(), OTPRequest{
			TenantCode: h.tenantCodeOf(c, platform, req.TenantCode), Platform: platform,
			Identifier: req.Identifier, Channel: req.Channel, IP: c.ClientIP(),
		})
		if err != nil {
			h.fail(c, err)
			return
		}
		h.accepted(c, "If the account exists and has that e-mail address or number, a code was sent.")
	}
}

func (h *Handler) otpReset(platform bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req otpResetBody
		if !bind(c, &req) {
			return
		}
		err := h.otp.ResetWithOTP(c.Request.Context(), OTPReset{
			TenantCode: h.tenantCodeOf(c, platform, req.TenantCode), Platform: platform,
			Identifier: req.Identifier, Code: req.Code, NewPassword: req.NewPassword, IP: c.ClientIP(),
		})
		if err != nil {
			h.fail(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func (h *Handler) changeOTP(c *gin.Context) {
	who, ok := h.actorOf(c)
	if !ok {
		return
	}
	var req channelBody
	if !bind(c, &req) {
		return
	}
	if err := h.otp.RequestChangeOTP(c.Request.Context(), who, req.Channel, c.ClientIP()); err != nil {
		h.fail(c, err)
		return
	}
	h.accepted(c, "A code was sent.")
}

func (h *Handler) contactOTP(c *gin.Context) {
	who, ok := h.actorOf(c)
	if !ok {
		return
	}
	var req contactBody
	if !bind(c, &req) {
		return
	}
	if err := h.otp.RequestContactOTP(c.Request.Context(), who, req.Channel, req.Contact, c.ClientIP()); err != nil {
		h.fail(c, err)
		return
	}
	h.accepted(c, "A code was sent to the new e-mail address or number.")
}

func (h *Handler) contactChange(c *gin.Context) {
	who, ok := h.actorOf(c)
	if !ok {
		return
	}
	var req contactChangeBody
	if !bind(c, &req) {
		return
	}
	err := h.otp.ChangeContact(c.Request.Context(), who, ContactInput{
		Channel: req.Channel, Contact: req.Contact, Code: strings.TrimSpace(req.Code), IP: c.ClientIP(),
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// failOTP answers the errors of the one-time codes; it reports whether it did.
func failOTP(c *gin.Context, err error) bool {
	field := func(f, rule, msg string) {
		response.Fail(c, &response.Error{
			Code: response.CodeValidationFailed, Message: msg, Details: []response.FieldError{{Field: f, Rule: rule}},
		})
	}
	switch {
	case errors.Is(err, ErrInvalidOTP):
		field("code", "invalid", "The code is invalid or has expired. Please ask for a new one.")
	case errors.Is(err, ErrNoDestination):
		field("channel", "no_destination", "The account has no e-mail address or WhatsApp number for this channel.")
	case errors.Is(err, ErrBadChannel):
		field("channel", "oneof", "The channel must be email or whatsapp.")
	case errors.Is(err, ErrBadContact):
		field("contact", "invalid", "The e-mail address or number is not valid.")
	case errors.Is(err, ErrOTPOff):
		response.Abort(c, response.CodeNotFound, "One-time codes are not enabled.")
	case errors.Is(err, core.ErrConflict):
		response.Abort(c, response.CodeConflict, "Another account already uses this e-mail address or number.")
	default:
		return false
	}
	return true
}
