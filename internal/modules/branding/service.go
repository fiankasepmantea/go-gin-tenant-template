// Package branding is how a tenant looks to its people before and after they sign in: its name and its logo.
//
// The tenants table has no row level security (the login has to find a tenant from its code before any tenant
// is known), and the logo is a file of the tenant, which has. So there are two paths:
//
//   - public: anybody who knows the code of a tenant may read its name and its logo (the login page shows them).
//     The service looks the tenant up by code and opens exactly the file the tenants row points to, in a
//     transaction bound to that tenant. A client never names a file.
//   - own: a signed-in administrator of the tenant sets or removes the logo of the own tenant (the tenant comes
//     from the token, never from the request).
package branding

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	tenantctx "github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// ErrNotImage: the file sent as the logo is not an image.
var ErrNotImage = errors.New("branding: the logo is not an image")

// Tenants is what the service needs from the tenants table. *tenant.Repository satisfies it.
type Tenants interface {
	FindByCode(ctx context.Context, code string) (*tenant.Tenant, error)
	GetByID(ctx context.Context, id string) (*tenant.Tenant, error)
	SetLogo(ctx context.Context, tenantID string, fileID *string) error
}

// Logos keeps the logo files. The application adapts the file module to it.
type Logos interface {
	// Store saves an image of the tenant in the context and returns its file id (ErrNotImage for a non-image).
	Store(ctx context.Context, name, uploadedBy string, content io.Reader) (string, error)
	// Open returns the content type, the size and the content; core.ErrNotFound when it is gone.
	Open(ctx context.Context, id string) (contentType string, size int64, content io.ReadCloser, err error)
	// Remove deletes a logo file. One that is gone already is not an error.
	Remove(ctx context.Context, id string) error
}

// Tx runs fn inside a transaction with the row level security variables set (database.InTenantTx, or the
// router's when tenants may have their own database).
type Tx func(ctx context.Context, level string, fn func(ctx context.Context) error) error

// Service holds the rules of branding.
type Service struct {
	tenants Tenants
	logos   Logos
	tx      Tx
}

// NewService creates the service.
func NewService(t Tenants, l Logos, tx Tx) *Service { return &Service{tenants: t, logos: l, tx: tx} }

// Info is what anybody may know about a tenant: who it is and whether it has a logo.
type Info struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	HasLogo bool   `json:"has_logo"`
	// LogoURL is where the logo can be read without signing in; empty when there is none.
	LogoURL string `json:"logo_url"`
}

// LogoPath is the public path of the logo of the tenant with the code.
func LogoPath(code string) string { return "/api/v1/public/tenants/" + code + "/logo" }

func infoOf(t *tenant.Tenant) *Info {
	in := &Info{Code: t.Code, Name: t.Name, HasLogo: t.LogoFileID != nil}
	if in.HasLogo {
		in.LogoURL = LogoPath(t.Code)
	}
	return in
}

// public finds an active tenant by the code. A code that is unknown, badly written or suspended is the same
// answer, core.ErrNotFound, so the endpoint does not tell which codes exist.
func (s *Service) public(ctx context.Context, code string) (*tenant.Tenant, error) {
	code, ok := tenantctx.NormalizeCode(code)
	if !ok {
		return nil, core.ErrNotFound
	}
	t, err := s.tenants.FindByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if t.Status != tenant.StatusActive {
		return nil, core.ErrNotFound
	}
	return t, nil
}

// Branding returns the public information of the tenant with the code.
func (s *Service) Branding(ctx context.Context, code string) (*Info, error) {
	t, err := s.public(ctx, code)
	if err != nil {
		return nil, err
	}
	return infoOf(t), nil
}

// Logo is an opened logo.
type Logo struct {
	FileID      string
	ContentType string
	Size        int64
	Content     io.ReadCloser
}

// OpenPublicLogo opens the logo of the tenant with the code, for anybody. core.ErrNotFound when there is none.
func (s *Service) OpenPublicLogo(ctx context.Context, code string) (*Logo, error) {
	t, err := s.public(ctx, code)
	if err != nil {
		return nil, err
	}
	if t.LogoFileID == nil {
		return nil, core.ErrNotFound
	}
	var out *Logo
	tctx := tenantctx.WithID(ctx, t.ID)
	err = s.tx(tctx, auth.LevelTenant, func(ctx context.Context) error {
		ct, size, rc, err := s.logos.Open(ctx, *t.LogoFileID)
		if err != nil {
			return err
		}
		out = &Logo{FileID: *t.LogoFileID, ContentType: ct, Size: size, Content: rc}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Current returns the own tenant of the signed-in user (the tenant of the context).
func (s *Service) Current(ctx context.Context) (*Info, error) {
	id, ok := tenantctx.IDFrom(ctx)
	if !ok {
		return nil, core.ErrNoTenant
	}
	t, err := s.tenants.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return infoOf(t), nil
}

// SetLogo stores content as the logo of the own tenant and removes the old one.
func (s *Service) SetLogo(ctx context.Context, actorID, name string, content io.Reader) (*Info, error) {
	id, ok := tenantctx.IDFrom(ctx)
	if !ok {
		return nil, core.ErrNoTenant
	}
	t, err := s.tenants.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	fileID, err := s.logos.Store(ctx, name, actorID, content)
	if err != nil {
		return nil, err
	}
	if err := s.tenants.SetLogo(ctx, id, &fileID); err != nil {
		_ = s.logos.Remove(ctx, fileID) // do not leave a logo nobody points to
		return nil, fmt.Errorf("branding: set logo: %w", err)
	}
	if t.LogoFileID != nil {
		_ = s.logos.Remove(ctx, *t.LogoFileID) // an orphan is only wasted space; the new logo is set
	}
	t.LogoFileID = &fileID
	return infoOf(t), nil
}

// RemoveLogo removes the logo of the own tenant.
func (s *Service) RemoveLogo(ctx context.Context) (*Info, error) {
	id, ok := tenantctx.IDFrom(ctx)
	if !ok {
		return nil, core.ErrNoTenant
	}
	t, err := s.tenants.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.LogoFileID == nil {
		return infoOf(t), nil
	}
	if err := s.tenants.SetLogo(ctx, id, nil); err != nil {
		return nil, fmt.Errorf("branding: clear logo: %w", err)
	}
	_ = s.logos.Remove(ctx, *t.LogoFileID)
	t.LogoFileID = nil
	return infoOf(t), nil
}
