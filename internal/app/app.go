// Package app wires the HTTP modules together. The server uses it with real dependencies; the CLI uses it with
// none, only to learn which routes exist (`tenantctl endpoint sync`). Keeping the wiring in one place means the
// list of routes that is synchronized into the endpoints table is, by construction, the list the server serves.
package app

import (
	"context"
	"log/slog"
	"slices"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/appversion"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/branding"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/bulk"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/endpoint"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/file"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/operator"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/position"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/rbac"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/session"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/unit"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/user"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/ratelimit"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/storage"
	tenantctx "github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/middleware"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
)

// Deps are the things the modules need. For listing routes every field may be left empty.
type Deps struct {
	Log      *slog.Logger
	DB       *gorm.DB
	Router   *database.Router // nil: every tenant is in DB
	Tokens   *auth.Manager
	Sessions *session.Service
	Account  *session.Account // nil: no password endpoints
	Resolver tenantctx.Resolver
	// TenantGate refuses the requests of a suspended tenant or one whose contract ended, also with access tokens that
	// are still valid. nil: no check (listing routes, tests).
	TenantGate middleware.TenantGate
	RBAC       rbac.Options
	Hasher     *password.Hasher // hashes the passwords of users created through the API
	Storage    storage.Store    // content of uploaded files (nil: only listing routes)
	MaxUpload  int64            // largest upload in bytes (0: file.DefaultMaxBytes)
	MaxAPK     int64            // largest app package in bytes (0: appversion.DefaultMaxPackageBytes)

	// Operator is the platform API (/operator/*). It is registered only when both are set.
	Operator        *operator.Service
	OperatorKeyHash string // hex SHA-256 of the operator key
	OperatorLimiter *ratelimit.Limiter
}

// Modules creates every module of the API. Routes of tenant data share one middleware chain, in this order:
//
//	Authenticate  verifies the token and puts the tenant of the token in the context
//	TenantTx      opens the database transaction with the row level security variables
//	Authorize     refuses everything the caller's group was not granted (default deny)
//
// To add a module: `tenantctl make:module <name>` does it; by hand, create the handler with `chain...` as the
// middleware and append it below.
func Modules(d Deps) []rest.Module {
	authn := middleware.Authenticate(d.Tokens)
	if d.TenantGate != nil {
		authn = middleware.Then(authn, middleware.TenantActive(d.TenantGate))
	}
	rbacSvc := rbac.NewService(endpoint.NewRepository(d.DB), rbac.NewRepository(d.DB), d.RBAC)
	chain := []gin.HandlerFunc{authn, tenantTx(d), middleware.Authorize(rbacSvc, d.Log)}

	files := file.NewService(file.NewRepository(d.DB), d.Storage, file.Options{MaxBytes: d.MaxUpload, Log: d.Log})

	// /auth/*: public login endpoints; they authenticate themselves and are not decided by RBAC.
	auth := session.NewHandler(d.Sessions, d.Resolver, authn, d.Log)
	if d.Account != nil {
		auth.WithAccount(d.Account)
	}

	users, usersSelf, scoped := userModule(d, chain, files)
	groups := group.NewService(group.NewRepository(d.DB))
	units := unit.NewService(unit.NewRepository(d.DB))
	positions := position.NewService(position.NewRepository(d.DB))

	mods := []rest.Module{
		auth,
		group.NewHandler(groups, scoped...),
		users,
		usersSelf,
		unit.NewHandler(units, scoped...),
		position.NewHandler(positions, scoped...),
		bulk.NewHandler(groups, units, positions, scoped...),
		rbac.NewHandler(rbacSvc, group.NewRepository(d.DB), rbac.NewRepository(d.DB), scoped...),
		rbac.NewMyPermissionsHandler(rbacSvc, chain[:2]...),
		file.NewHandler(files, chain...),
		branding.NewHandler(branding.NewService(tenant.NewRepository(d.DB), logos{files: files}, tenantRun(d)), chain...),
		appversion.NewHandler(appversion.NewService(appversion.NewRepository(d.DB), d.Storage, appversion.Options{MaxPackageBytes: d.MaxAPK, Log: d.Log}), chain...),
		// tenantctl:modules (`tenantctl make:module` adds new modules above this line; keep it)
	}
	if d.Operator != nil && d.OperatorKeyHash != "" {
		if h, err := operator.NewHandler(d.Operator, d.OperatorKeyHash, d.OperatorLimiter); err == nil {
			mods = append(mods, h)
		} else if d.Log != nil {
			d.Log.Error("operator API is off", "error", err)
		}
	}
	return mods
}

// tenantRun opens a transaction bound to a tenant on the database of the tenant: through the router when there is
// one. The public routes of branding use it to read a logo before anybody has signed in.
func tenantRun(d Deps) branding.Tx {
	if d.Router != nil {
		return d.Router.InTenantTx
	}
	return func(ctx context.Context, level string, fn func(ctx context.Context) error) error {
		return database.InTenantTx(ctx, d.DB, level, fn)
	}
}

// tenantTx opens the transaction on the database of the tenant: through the router when there is one.
func tenantTx(d Deps) gin.HandlerFunc {
	if d.Router != nil {
		return middleware.TenantTxWith(d.Router.InTenantTx)
	}
	return middleware.TenantTx(d.DB)
}

// Spec builds the OpenAPI document of the API: the routes of the modules, described by the modules that
// implement openapi.Documenter, plain entries for the rest.
func Spec(modules []rest.Module, title, version string) *openapi.Doc {
	prev := gin.Mode()
	gin.SetMode(gin.ReleaseMode)
	defer gin.SetMode(prev)

	r := gin.New()
	api := r.Group("/api/v1")
	for _, m := range modules {
		m.RegisterRoutes(api)
	}
	d := openapi.New(title, version)
	for _, m := range modules {
		if doc, ok := m.(openapi.Documenter); ok {
			doc.Document(d)
		}
	}
	d.FillRoutes(r.Routes())
	return d
}

// Routes lists the method and route pattern of every route the modules register under /api/v1.
// It needs no database and no keys.
func Routes(modules []rest.Module) []endpoint.Route {
	prev := gin.Mode()
	gin.SetMode(gin.ReleaseMode) // no route table printed to stdout
	defer gin.SetMode(prev)

	r := gin.New()
	api := r.Group("/api/v1")
	for _, m := range modules {
		m.RegisterRoutes(api)
	}
	infos := r.Routes()
	out := make([]endpoint.Route, 0, len(infos))
	for _, ri := range infos {
		out = append(out, endpoint.Route{Method: ri.Method, Path: ri.Path})
	}
	return out
}

// userModule wires /users with its importer. The importer finds groups by name through the group repository.
// It also returns the chain with the scope middleware added, for the modules of the structure.
func userModule(d Deps, chain []gin.HandlerFunc, files *file.Service) (*user.Handler, *user.SelfHandler, []gin.HandlerFunc) {
	users := user.NewRepository(d.DB)
	svc := user.NewService(users, session.NewRepository(d.DB), d.Hasher).WithPictures(pictures{files: files}).WithPasswordLog(session.NewChangeRepository(d.DB))
	groups := group.NewRepository(d.DB)
	lookup := func(ctx context.Context, name string) (string, error) {
		g, err := groups.FindByName(ctx, name)
		if err != nil {
			return "", err
		}
		return g.ID, nil
	}
	units := unit.NewRepository(d.DB)
	positions := position.NewRepository(d.DB)
	unitByCode := func(ctx context.Context, code string) (string, error) {
		u, err := units.FindByCode(ctx, code)
		if err != nil {
			return "", err
		}
		return u.ID, nil
	}
	positionByName := func(ctx context.Context, name string) (string, error) {
		p, err := positions.FindByName(ctx, name)
		if err != nil {
			return "", err
		}
		return p.ID, nil
	}
	// /auth/profile and the pictures need a login and the tenant transaction, but no grant (authn, tenantTx).
	scoped := append(slices.Clone(chain), scope.Middleware(svc.ScopeOf))
	return user.NewHandler(svc, user.NewImporter(svc, users, lookup).WithRefs(unitByCode, positionByName), chain...), user.NewSelfHandler(svc, chain[:2]...), scoped
}
