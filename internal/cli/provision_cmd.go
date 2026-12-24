package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/app"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/config"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/operator"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/storage"
)

// openProvisioner connects to the database from the active .env file. Tests replace it.
var openProvisioner = func() (*Provisioner, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	db, err := connectControl(cfg)
	if err != nil {
		return nil, nil, err
	}
	hasher, err := password.New(password.DefaultParams())
	if err != nil {
		closeDB(db)
		return nil, nil, err
	}
	router := newRouter(cfg, db)
	return NewProvisionerWithRouter(router, hasher, migrationsDir), func() { router.Close(); closeDB(db) }, nil
}

// migrationsDir is where the up files are, relative to the directory the command runs in (the project root).
const migrationsDir = "migrations"

func newRouter(cfg *config.Config, control *gorm.DB) *database.Router {
	return database.NewRouter(database.RouterConfig{
		Control: control, URLs: cfg.TenantDB.URLs, Production: cfg.IsProduction(),
		Pool: database.Pool{MaxOpen: cfg.TenantDB.MaxOpenConns, MaxIdle: cfg.TenantDB.MaxIdleConns, MaxLifetime: cfg.DB.ConnMaxLifetime, Quiet: true},
	})
}

// connectControl opens the shared database for a CLI command, without the statement log of development mode.
func connectControl(cfg *config.Config) (*gorm.DB, error) {
	return database.ConnectURL(database.DSN(cfg.DB), database.Pool{
		MaxOpen: cfg.DB.MaxOpenConns, MaxIdle: cfg.DB.MaxIdleConns, MaxLifetime: cfg.DB.ConnMaxLifetime, Quiet: true,
	}, cfg.IsProduction())
}

func closeDB(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

// readPassword reads the password from the first line of stdin. Passwords are never taken from flags:
// flags end up in shell history and in the process list.
func readPassword(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password: %w", err)
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		return "", errors.New("no password on stdin (pipe it in, see --help)")
	}
	return pw, nil
}

const stdinHelp = `
The password is read from stdin, never from a flag. Examples:

  read -rsp "Password: " PW; echo; printf '%%s\n' "$PW" | tenantctl %s ... --password-stdin; unset PW
`

func newTenantCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "tenant", Short: "Manage tenants"}

	var code, name, dbRef string
	create := &cobra.Command{
		Use:   "create",
		Short: "Create a tenant",
		Long: "Create a tenant. By default its data lives in the shared database. With --db-ref it gets a dedicated\n" +
			"database: set TENANT_DB_URL_<REF> and run `tenantctl migrate up --ref <ref>` first. Only new tenants can\n" +
			"be placed in a dedicated database (see docs/database-per-tenant.md).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			t, err := p.CreateTenantIn(context.Background(), code, name, dbRef)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "tenant created: code=%s id=%s\n", t.Code, t.ID)
			return nil
		},
	}
	create.Flags().StringVar(&code, "code", "", "tenant code used at login, e.g. acme (required)")
	create.Flags().StringVar(&name, "name", "", "display name (required)")
	create.Flags().StringVar(&dbRef, "db-ref", "", "reference of a dedicated database (TENANT_DB_URL_<REF>); empty: shared database")
	_ = create.MarkFlagRequired("code")
	_ = create.MarkFlagRequired("name")

	cmd.AddCommand(create)
	for _, a := range []struct{ use, short, status, done string }{
		{"suspend", "Suspend a tenant: nobody can log in or refresh, the data is kept", tenant.StatusSuspended, "suspended"},
		{"resume", "Resume a suspended tenant", tenant.StatusActive, "resumed"},
	} {
		a := a
		var code string
		c := &cobra.Command{
			Use:   a.use,
			Short: a.short,
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				p, closeFn, err := openProvisioner()
				if err != nil {
					return err
				}
				defer closeFn()
				if err := p.SetTenantStatus(context.Background(), code, a.status); err != nil {
					return err
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "tenant %s: %s\n", code, a.done)
				return nil
			},
		}
		c.Flags().StringVar(&code, "code", "", "tenant code (required)")
		_ = c.MarkFlagRequired("code")
		cmd.AddCommand(c)
	}

	cmd.AddCommand(newContractCmd(), newDueCmd(), newEnforceCmd())

	var exCode, exOut string
	export := &cobra.Command{
		Use:   "export",
		Short: "Export all data and files of a tenant to a zip archive",
		Long: "Writes data/<table>.jsonl for every table of the tenant, files/<file_id> for the uploaded files and\n" +
			"manifest.json. Password and token hashes are left out. The archive is created with mode 0600 and an\n" +
			"existing file is never overwritten. Hand it to the client over a secure channel.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			store, closeStore, err := openStorage()
			if err != nil {
				return err
			}
			defer closeStore()
			m, err := p.ExportTenant(context.Background(), exCode, exOut, store)
			if err != nil {
				return err
			}
			rows := 0
			for _, n := range m.Tables {
				rows += n
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "exported %d rows from %d tables and %d files to %s\n", rows, len(m.Tables), m.Files, exOut)
			if len(m.MissingFiles) > 0 {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %d files are listed in the database but missing from storage (see manifest.json)\n", len(m.MissingFiles))
			}
			return nil
		},
	}
	export.Flags().StringVar(&exCode, "code", "", "tenant code (required)")
	export.Flags().StringVar(&exOut, "out", "", "path of the zip archive to create (required)")
	_ = export.MarkFlagRequired("code")
	_ = export.MarkFlagRequired("out")
	cmd.AddCommand(export)

	var delCode, delConfirm string
	del := &cobra.Command{
		Use:   "delete",
		Short: "Permanently delete a suspended tenant with all its data and files",
		Long: "Cannot be undone. The tenant must be suspended first, and --confirm must repeat the tenant code.\n" +
			"Export the data first (tenantctl tenant export). A dedicated database is not dropped: do that yourself.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			store, closeStore, err := openStorage()
			if err != nil {
				return err
			}
			defer closeStore()
			res, err := p.DeleteTenant(context.Background(), delCode, delConfirm, store)
			if res != nil {
				var rows int64
				for _, n := range res.Rows {
					rows += n
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "deleted %d rows from %d tables and %d files\n", rows, len(res.Rows), res.Files)
				if res.DedicatedRef != "" {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), "the dedicated database %s is untouched: drop it and remove TENANT_DB_URL_%s yourself\n", res.DedicatedRef, strings.ToUpper(res.DedicatedRef))
				}
				for _, fe := range res.FileErrors {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: file not deleted: %v\n", fe)
				}
			}
			return err
		},
	}
	del.Flags().StringVar(&delCode, "code", "", "tenant code (required)")
	del.Flags().StringVar(&delConfirm, "confirm", "", "repeat the tenant code to confirm (required)")
	_ = del.MarkFlagRequired("code")
	_ = del.MarkFlagRequired("confirm")
	cmd.AddCommand(del)
	return cmd
}

// openStorage opens the file storage from the active .env file. Tests replace it.
var openStorage = func() (storage.Store, func(), error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	l, err := storage.NewLocal(cfg.Storage.LocalDir)
	if err != nil {
		return nil, nil, err
	}
	return l, func() { _ = l.Close() }, nil
}

func newUserCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "user", Short: "Manage tenant users"}

	var tenantCode, username, email, name, groupName string
	var stdin bool
	create := &cobra.Command{
		Use:     "create",
		Short:   "Create a user in a tenant",
		Long:    "Create an active user in an existing tenant." + fmt.Sprintf(stdinHelp, "user create"),
		Args:    cobra.NoArgs,
		Example: "  tenantctl user create --tenant acme --username admin --email admin@acme.test --name \"Acme Admin\" --password-stdin",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !stdin {
				return errors.New("--password-stdin is required")
			}
			pw, err := readPassword(cmd.InOrStdin())
			if err != nil {
				return err
			}
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			u, err := p.CreateTenantUser(context.Background(), tenantCode, username, email, name, pw)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "user created: tenant=%s username=%s id=%s\n", tenantCode, u.Username, u.ID)
			if groupName != "" {
				if err := p.SetUserGroup(context.Background(), tenantCode, u.Username, groupName); err != nil {
					return fmt.Errorf("the user was created, but putting it in the group failed: %w", err)
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "user %s is now in group %s\n", u.Username, groupName)
			}
			return nil
		},
	}
	create.Flags().StringVar(&tenantCode, "tenant", "", "tenant code (required)")
	create.Flags().StringVar(&username, "username", "", "login name (required)")
	create.Flags().StringVar(&email, "email", "", "email address (required)")
	create.Flags().StringVar(&name, "name", "", "display name (required)")
	create.Flags().StringVar(&groupName, "group", "", "put the user in this group (it must exist, see `group create`)")
	create.Flags().BoolVar(&stdin, "password-stdin", false, "read the password from stdin (required)")
	for _, f := range []string{"tenant", "username", "email", "name"} {
		_ = create.MarkFlagRequired(f)
	}

	var setTenant, setUser, setGroup string
	setGroupCmd := &cobra.Command{
		Use:     "set-group",
		Short:   "Put an existing user into a group",
		Args:    cobra.NoArgs,
		Example: "  tenantctl user set-group --tenant acme --username admin --group admin",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := p.SetUserGroup(context.Background(), setTenant, setUser, setGroup); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "user %s is now in group %s\n", setUser, setGroup)
			return nil
		},
	}
	setGroupCmd.Flags().StringVar(&setTenant, "tenant", "", "tenant code (required)")
	setGroupCmd.Flags().StringVar(&setUser, "username", "", "login name (required)")
	setGroupCmd.Flags().StringVar(&setGroup, "group", "", "group name (required)")
	for _, f := range []string{"tenant", "username", "group"} {
		_ = setGroupCmd.MarkFlagRequired(f)
	}

	var rankTenant, rankUser string
	var rank int
	setRank := &cobra.Command{
		Use:     "set-rank",
		Short:   "Set the rank of a user in the group (0-1000): users see the users of the group of lower or equal rank",
		Args:    cobra.NoArgs,
		Example: "  tenantctl user set-rank --tenant acme --username budi --rank 10",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := p.SetUserRank(context.Background(), rankTenant, rankUser, rank); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "user %s now has rank %d\n", rankUser, rank)
			return nil
		},
	}
	setRank.Flags().StringVar(&rankTenant, "tenant", "", "tenant code (required)")
	setRank.Flags().StringVar(&rankUser, "username", "", "login name (required)")
	setRank.Flags().IntVar(&rank, "rank", 0, "rank in the group, 0-1000 (required)")
	for _, f := range []string{"tenant", "username", "rank"} {
		_ = setRank.MarkFlagRequired(f)
	}

	var unitTenant, unitUser, unitCode string
	setUnit := &cobra.Command{
		Use:     "set-unit",
		Short:   "Put an existing user into a unit (see `tenantctl unit create`)",
		Args:    cobra.NoArgs,
		Example: "  tenantctl user set-unit --tenant mabes --username poldajabar --unit-code 123",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := p.SetUserUnit(context.Background(), unitTenant, unitUser, unitCode); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "user %s is now in unit %s\n", unitUser, unitCode)
			return nil
		},
	}
	setUnit.Flags().StringVar(&unitTenant, "tenant", "", "tenant code (required)")
	setUnit.Flags().StringVar(&unitUser, "username", "", "login name (required)")
	setUnit.Flags().StringVar(&unitCode, "unit-code", "", "code of the unit (required)")
	for _, f := range []string{"tenant", "username", "unit-code"} {
		_ = setUnit.MarkFlagRequired(f)
	}

	var egTenant, egUser, egGroup string
	extraGroup := func(use, short string, run func(*Provisioner, context.Context, string, string, string) error, done string) *cobra.Command {
		cmd := &cobra.Command{
			Use:     use,
			Short:   short,
			Args:    cobra.NoArgs,
			Example: "  tenantctl user " + use + " --tenant acme --username budi --group gudang",
			RunE: func(cmd *cobra.Command, _ []string) error {
				p, closeFn, err := openProvisioner()
				if err != nil {
					return err
				}
				defer closeFn()
				if err := run(p, context.Background(), egTenant, egUser, egGroup); err != nil {
					return err
				}
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), done+"\n", egUser, egGroup)
				return nil
			},
		}
		cmd.Flags().StringVar(&egTenant, "tenant", "", "tenant code (required)")
		cmd.Flags().StringVar(&egUser, "username", "", "login name (required)")
		cmd.Flags().StringVar(&egGroup, "group", "", "group name (required)")
		for _, f := range []string{"tenant", "username", "group"} {
			_ = cmd.MarkFlagRequired(f)
		}
		return cmd
	}
	addGroup := extraGroup("add-group", "Give a user one more group (two roles); the permissions of all groups add up",
		(*Provisioner).AddUserGroup, "user %s now also has the group %s")
	removeGroup := extraGroup("remove-group", "Take an extra group away from a user (the primary group stays)",
		(*Provisioner).RemoveUserGroup, "user %s no longer has the extra group %s")

	cmd.AddCommand(create, setGroupCmd, setRank, setUnit, addGroup, removeGroup)
	return cmd
}

func newUnitCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "unit", Short: "Manage the units (organisation tree) of a tenant"}

	var tenantCode, code, name string
	create := &cobra.Command{
		Use:   "create",
		Short: "Create a unit; its code puts it in the tree",
		Long: "Create a unit in a tenant. The code is 1 to 30 digits and builds the tree: 123 is below 1, and 12345 is below 123.\n" +
			"Members of a group whose visibility is \"unit\" see their own unit and every unit below, never above or beside.",
		Args:    cobra.NoArgs,
		Example: "  tenantctl unit create --tenant mabes --code 123 --name \"Polda Jabar\"",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			u, err := p.CreateUnit(context.Background(), tenantCode, code, name)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "unit created: tenant=%s code=%s name=%s id=%s\n", tenantCode, u.Code, u.Name, u.ID)
			return nil
		},
	}
	create.Flags().StringVar(&tenantCode, "tenant", "", "tenant code (required)")
	create.Flags().StringVar(&code, "code", "", "digits only, 1-30 (required)")
	create.Flags().StringVar(&name, "name", "", "unit name (required)")
	for _, f := range []string{"tenant", "code", "name"} {
		_ = create.MarkFlagRequired(f)
	}

	cmd.AddCommand(create)
	return cmd
}

func newGroupCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "group", Short: "Manage groups (roles) and their permissions"}

	var tenantCode, name, description, visibility string
	create := &cobra.Command{
		Use:     "create",
		Short:   "Create a group in a tenant (it starts without permissions)",
		Args:    cobra.NoArgs,
		Example: "  tenantctl group create --tenant acme --name admin --description \"Full access\"\n  tenantctl group create --tenant acme --name kasir --visibility group",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			g, err := p.CreateGroupWith(context.Background(), tenantCode, name, description, visibility)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "group created: tenant=%s name=%s id=%s\n", tenantCode, g.Name, g.ID)
			return nil
		},
	}
	create.Flags().StringVar(&tenantCode, "tenant", "", "tenant code (required)")
	create.Flags().StringVar(&name, "name", "", "group name (required)")
	create.Flags().StringVar(&description, "description", "", "what the group is for")
	create.Flags().StringVar(&visibility, "visibility", "tenant", "users the members see: tenant (all users of the tenant), group (only their own group) or unit (their own unit and the units below)")
	_ = create.MarkFlagRequired("tenant")
	_ = create.MarkFlagRequired("name")

	var gTenant, gGroup string
	var all bool
	var specs []string
	grant := &cobra.Command{
		Use:   "grant",
		Short: "Grant endpoints to a group (adds to what the group already has)",
		Long: "Grant endpoints to a group. Run `tenantctl endpoint sync` first so that the endpoints exist.\n" +
			"Use --all for every endpoint that can be granted, or --endpoint \"METHOD /route/pattern\" (repeatable).",
		Args:    cobra.NoArgs,
		Example: "  tenantctl group grant --tenant acme --group admin --all\n  tenantctl group grant --tenant acme --group viewer --endpoint \"GET /api/v1/groups\"",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			n, err := p.GrantEndpoints(context.Background(), gTenant, gGroup, all, specs)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "group %s now has %d endpoints (a running server sees this within the cache time, about 30 seconds)\n", gGroup, n)
			return nil
		},
	}
	grant.Flags().StringVar(&gTenant, "tenant", "", "tenant code (required)")
	grant.Flags().StringVar(&gGroup, "group", "", "group name (required)")
	grant.Flags().BoolVar(&all, "all", false, "grant every endpoint that can be granted")
	grant.Flags().StringArrayVar(&specs, "endpoint", nil, "\"METHOD /route/pattern\" to grant (repeatable)")
	_ = grant.MarkFlagRequired("tenant")
	_ = grant.MarkFlagRequired("group")

	var vTenant, vGroup, vValue string
	setVisibility := &cobra.Command{
		Use:     "set-visibility",
		Short:   "Change which users the members of a group see in the user list",
		Args:    cobra.NoArgs,
		Example: "  tenantctl group set-visibility --tenant acme --group kasir --visibility group",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := p.SetGroupVisibility(context.Background(), vTenant, vGroup, vValue); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "group %s: user visibility is now %s\n", vGroup, vValue)
			return nil
		},
	}
	setVisibility.Flags().StringVar(&vTenant, "tenant", "", "tenant code (required)")
	setVisibility.Flags().StringVar(&vGroup, "group", "", "group name (required)")
	setVisibility.Flags().StringVar(&vValue, "visibility", "", "tenant, group or unit (required)")
	for _, f := range []string{"tenant", "group", "visibility"} {
		_ = setVisibility.MarkFlagRequired(f)
	}

	var dTenant, dGroup string
	var dRank int
	setDefaultRank := &cobra.Command{
		Use:     "set-default-rank",
		Short:   "Set the rank a new user gets in the group when no rank is given (0-1000)",
		Args:    cobra.NoArgs,
		Example: "  tenantctl group set-default-rank --tenant acme --group komando --rank 30",
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			if err := p.SetGroupDefaultRank(context.Background(), dTenant, dGroup, dRank); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "group %s: default rank is now %d\n", dGroup, dRank)
			return nil
		},
	}
	setDefaultRank.Flags().StringVar(&dTenant, "tenant", "", "tenant code (required)")
	setDefaultRank.Flags().StringVar(&dGroup, "group", "", "group name (required)")
	setDefaultRank.Flags().IntVar(&dRank, "rank", 0, "default rank, 0-1000 (required)")
	for _, f := range []string{"tenant", "group", "rank"} {
		_ = setDefaultRank.MarkFlagRequired(f)
	}

	cmd.AddCommand(create, grant, setVisibility, setDefaultRank)
	return cmd
}

func newEndpointCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "endpoint", Short: "Manage the endpoint whitelist"}

	var prune bool
	sync := &cobra.Command{
		Use:   "sync",
		Short: "Make the endpoints table match the routes of the server",
		Long: "Reads the routes of the API from the code and adds the missing ones to the endpoints table, without any\n" +
			"grants (a new route is refused until a group is granted it). Run it after every deploy that adds or\n" +
			"changes routes, before the new version takes traffic.\n" +
			"Rows whose route no longer exists are reported; --prune soft-deletes them.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			routes := app.Routes(app.Modules(app.Deps{}))
			res, err := p.SyncEndpoints(context.Background(), routes, prune)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintf(out, "endpoints: %d routes, %d added, %d updated\n", res.Total, res.Inserted, res.Updated)
			for _, s := range res.Stale {
				_, _ = fmt.Fprintf(out, "no longer in the code: %s\n", s)
			}
			if prune {
				_, _ = fmt.Fprintf(out, "pruned: %d\n", res.Pruned)
			} else if len(res.Stale) > 0 {
				_, _ = fmt.Fprintln(out, "(kept; run with --prune to remove them)")
			}
			return nil
		},
	}
	sync.Flags().BoolVar(&prune, "prune", false, "soft-delete endpoints whose route no longer exists")

	cmd.AddCommand(sync)
	return cmd
}

func newAdminCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "admin", Short: "Manage platform admins (the \"building owners\")"}

	var username, email, name string
	var stdin bool
	create := &cobra.Command{
		Use:     "create",
		Short:   "Create a platform admin",
		Long:    "Create a platform admin, who belongs to no tenant and logs in at /api/v1/auth/platform/login." + fmt.Sprintf(stdinHelp, "admin create"),
		Args:    cobra.NoArgs,
		Example: "  tenantctl admin create --username root --email root@example.test --name \"Platform Admin\" --password-stdin",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !stdin {
				return errors.New("--password-stdin is required")
			}
			pw, err := readPassword(cmd.InOrStdin())
			if err != nil {
				return err
			}
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			u, err := p.CreatePlatformAdmin(context.Background(), username, email, name, pw)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "platform admin created: username=%s id=%s\n", u.Username, u.ID)
			return nil
		},
	}
	create.Flags().StringVar(&username, "username", "", "login name (required)")
	create.Flags().StringVar(&email, "email", "", "email address (required)")
	create.Flags().StringVar(&name, "name", "", "display name (required)")
	create.Flags().BoolVar(&stdin, "password-stdin", false, "read the password from stdin (required)")
	for _, f := range []string{"username", "email", "name"} {
		_ = create.MarkFlagRequired(f)
	}

	cmd.AddCommand(create)
	return cmd
}

func newContractCmd() *cobra.Command {
	var code, starts, ends, note string
	var amount int64
	var grace int
	c := &cobra.Command{
		Use:   "contract",
		Short: "Set the contract of a tenant: period, grace days, amount and a note",
		Long: "Only the flags you pass are changed. Dates are YYYY-MM-DD; pass an empty value (--ends \"\") to clear one.\n" +
			"When the end date plus the grace days has passed, `tenantctl tenant enforce` suspends the tenant and its\n" +
			"users see \"subscription ended\" at login. Paying again: set the new end date, then `tenant resume`.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			in := operator.ContractInput{}
			f := cmd.Flags()
			if f.Changed("amount") {
				in.Amount = &amount
			}
			if f.Changed("starts") {
				in.StartsOn = &starts
			}
			if f.Changed("ends") {
				in.EndsOn = &ends
			}
			if f.Changed("grace") {
				in.GraceDays = &grace
			}
			if f.Changed("note") {
				in.Note = &note
			}
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			v, err := p.Operator().SetContract(context.Background(), code, in)
			if err != nil {
				return err
			}
			printViews(cmd.OutOrStdout(), []operator.View{*v})
			return nil
		},
	}
	c.Flags().StringVar(&code, "code", "", "tenant code (required)")
	c.Flags().StringVar(&starts, "starts", "", "first day of the contract (YYYY-MM-DD)")
	c.Flags().StringVar(&ends, "ends", "", "last day of the contract (YYYY-MM-DD)")
	c.Flags().IntVar(&grace, "grace", 7, "days after the end date before the tenant is suspended")
	c.Flags().Int64Var(&amount, "amount", 0, "contract amount in rupiah")
	c.Flags().StringVar(&note, "note", "", "free note, e.g. invoice number")
	_ = c.MarkFlagRequired("code")
	return c
}

func newDueCmd() *cobra.Command {
	var within int
	c := &cobra.Command{
		Use:   "due",
		Short: "List active tenants whose contract ends soon or already ended",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			vs, err := p.Operator().Due(context.Background(), within)
			if err != nil {
				return err
			}
			if len(vs) == 0 {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "no tenant is due within %d days\n", within)
				return nil
			}
			printViews(cmd.OutOrStdout(), vs)
			return nil
		},
	}
	c.Flags().IntVar(&within, "within", 30, "list tenants whose contract ends within this many days")
	return c
}

func newEnforceCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "enforce",
		Short: "Suspend every tenant whose contract and grace days have run out",
		Long: "Safe to run again and again (run it daily from cron). The server also does this every hour unless\n" +
			"CONTRACT_ENFORCE_INTERVAL=0.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			done, err := p.Operator().Enforce(context.Background())
			for _, code := range done {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "suspended: %s\n", code)
			}
			if len(done) == 0 && err == nil {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "nothing to suspend")
			}
			return err
		},
	}
}

func printViews(w io.Writer, vs []operator.View) {
	_, _ = fmt.Fprintf(w, "%-16s %-10s %-12s %-12s %-6s %-9s %s\n", "CODE", "STATUS", "STARTS", "ENDS", "GRACE", "DAYS LEFT", "AMOUNT")
	for _, v := range vs {
		days, amt := "-", "-"
		if v.DaysLeft != nil {
			days = fmt.Sprint(*v.DaysLeft)
		}
		if v.ContractAmount != nil {
			amt = fmt.Sprint(*v.ContractAmount)
		}
		_, _ = fmt.Fprintf(w, "%-16s %-10s %-12s %-12s %-6d %-9s %s\n", v.Code, v.Status, dash(v.ContractStarts), dash(v.ContractEnds), v.GraceDays, days, amt)
	}
}

func dash(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}
