package branding

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	tenantctx "github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

type fakeTenants struct{ byID map[string]*tenant.Tenant }

func (f *fakeTenants) FindByCode(_ context.Context, code string) (*tenant.Tenant, error) {
	for _, t := range f.byID {
		if t.Code == code {
			c := *t
			return &c, nil
		}
	}
	return nil, core.ErrNotFound
}

func (f *fakeTenants) GetByID(_ context.Context, id string) (*tenant.Tenant, error) {
	t, ok := f.byID[id]
	if !ok {
		return nil, core.ErrNotFound
	}
	c := *t
	return &c, nil
}

func (f *fakeTenants) SetLogo(_ context.Context, id string, fileID *string) error {
	t, ok := f.byID[id]
	if !ok {
		return core.ErrNotFound
	}
	t.LogoFileID = fileID
	return nil
}

type fakeLogos struct {
	files     map[string]bool
	next      int
	storeErr  error
	openedFor string // tenant of the context in the last Open
}

func (l *fakeLogos) Store(_ context.Context, _, _ string, _ io.Reader) (string, error) {
	if l.storeErr != nil {
		return "", l.storeErr
	}
	l.next++
	id := "f" + string(rune('0'+l.next))
	l.files[id] = true
	return id, nil
}

func (l *fakeLogos) Open(ctx context.Context, id string) (string, int64, io.ReadCloser, error) {
	l.openedFor, _ = tenantctx.IDFrom(ctx)
	if !l.files[id] {
		return "", 0, nil, core.ErrNotFound
	}
	return "image/png", 3, io.NopCloser(strings.NewReader("png")), nil
}

func (l *fakeLogos) Remove(_ context.Context, id string) error { delete(l.files, id); return nil }

func newFixture() (*Service, *fakeTenants, *fakeLogos) {
	ts := &fakeTenants{byID: map[string]*tenant.Tenant{
		"t1": {ID: "t1", Code: "demo", Name: "Demo", Status: tenant.StatusActive},
		"t2": {ID: "t2", Code: "gone", Name: "Gone", Status: tenant.StatusSuspended},
	}}
	ls := &fakeLogos{files: map[string]bool{}}
	tx := func(ctx context.Context, level string, fn func(context.Context) error) error {
		if level != auth.LevelTenant {
			return errors.New("level must be tenant")
		}
		return fn(ctx)
	}
	return NewService(ts, ls, tx), ts, ls
}

func TestBranding_Public(t *testing.T) {
	svc, ts, _ := newFixture()
	ts.byID["t1"].LogoFileID = ptr("f9")
	tests := []struct {
		name, code string
		wantErr    error
		wantLogo   bool
	}{
		{"active tenant with a logo", "demo", nil, true},
		{"the code is normalized", " DEMO ", nil, true},
		{"unknown", "nobody", core.ErrNotFound, false},
		{"suspended looks the same as unknown", "gone", core.ErrNotFound, false},
		{"badly written", "../x", core.ErrNotFound, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, err := svc.Branding(context.Background(), tt.code)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && (in.HasLogo != tt.wantLogo || in.LogoURL != LogoPath("demo")) {
				t.Errorf("info = %+v", in)
			}
		})
	}
}

func TestOpenPublicLogo(t *testing.T) {
	svc, ts, ls := newFixture()
	if _, err := svc.OpenPublicLogo(context.Background(), "demo"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("no logo: err = %v", err)
	}
	ls.files["f9"] = true
	ts.byID["t1"].LogoFileID = ptr("f9")
	l, err := svc.OpenPublicLogo(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Content.Close() }()
	if l.ContentType != "image/png" || ls.openedFor != "t1" {
		t.Errorf("logo = %+v, opened for tenant %q (want t1: the file is read as the tenant)", l, ls.openedFor)
	}
	// a logo file that is gone is a 404, not a 500
	delete(ls.files, "f9")
	if _, err := svc.OpenPublicLogo(context.Background(), "demo"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("missing file: err = %v", err)
	}
}

func TestSetAndRemoveLogo(t *testing.T) {
	svc, ts, ls := newFixture()
	ctx := tenantctx.WithID(context.Background(), "t1")

	in, err := svc.SetLogo(ctx, "u1", "a.png", strings.NewReader("x"))
	if err != nil || !in.HasLogo || *ts.byID["t1"].LogoFileID != "f1" {
		t.Fatalf("first logo: %+v, %v", in, err)
	}
	if _, err := svc.SetLogo(ctx, "u1", "b.png", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	if ls.files["f1"] || !ls.files["f2"] || *ts.byID["t1"].LogoFileID != "f2" {
		t.Errorf("the old logo must be removed and the new one set: files=%v", ls.files)
	}

	ls.storeErr = ErrNotImage
	if _, err := svc.SetLogo(ctx, "u1", "c.pdf", strings.NewReader("x")); !errors.Is(err, ErrNotImage) || *ts.byID["t1"].LogoFileID != "f2" {
		t.Errorf("a refused file must change nothing: %v", err)
	}
	ls.storeErr = nil

	in, err = svc.RemoveLogo(ctx)
	if err != nil || in.HasLogo || ts.byID["t1"].LogoFileID != nil || ls.files["f2"] {
		t.Errorf("remove: %+v, %v, files=%v", in, err, ls.files)
	}
	if _, err := svc.RemoveLogo(ctx); err != nil {
		t.Errorf("removing when there is none is not an error: %v", err)
	}
}

func TestOwnTenantNeedsTenantContext(t *testing.T) {
	svc, _, _ := newFixture()
	ctx := context.Background() // a platform token has no tenant
	if _, err := svc.Current(ctx); !errors.Is(err, core.ErrNoTenant) {
		t.Errorf("Current: %v", err)
	}
	if _, err := svc.SetLogo(ctx, "u", "a.png", strings.NewReader("x")); !errors.Is(err, core.ErrNoTenant) {
		t.Errorf("SetLogo: %v", err)
	}
	if _, err := svc.RemoveLogo(ctx); !errors.Is(err, core.ErrNoTenant) {
		t.Errorf("RemoveLogo: %v", err)
	}
}

func ptr(s string) *string { return &s }
