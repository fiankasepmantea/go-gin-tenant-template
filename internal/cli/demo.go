package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/app"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
)

// demoGroup, demoUser and demoTenant describe the data of `tenantctl demo seed`.
type demoGroup struct {
	Name, Description, Visibility string
	All                           bool     // every endpoint that can be granted
	Endpoints                     []string // otherwise these, as "METHOD /route/pattern"
}

type demoUser struct {
	Username, Name, Group string
	Rank                  int // rank in the group: higher sees the lower ones
}

type demoTenant struct {
	Code, Name string
	Groups     []demoGroup
	Users      []demoUser
}

// The routes of the users module that the limited demo groups may call.
const (
	routeUsers    = "/api/v1/users"
	routeUserByID = "/api/v1/users/:id"
)

// demoPlan is what `demo seed` creates for the tenant code: a main tenant with an administrator and two limited
// groups, and a second tenant whose "kasir" group has the same name as the main one. It exists to show that
// users of another tenant are never visible, even in a group with the same name.
func demoPlan(code string) []demoTenant {
	return []demoTenant{
		{
			Code: code, Name: "Demo Store",
			Groups: []demoGroup{
				{Name: "admin", Description: "Full access", Visibility: group.VisibilityTenant, All: true},
				{Name: "supervisor", Description: "Reads, adds and edits users of the own group", Visibility: group.VisibilityGroup,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID, "POST " + routeUsers, "PATCH " + routeUserByID}},
				{Name: "kasir", Description: "Reads the users of the own group", Visibility: group.VisibilityGroup,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID}},
				{Name: "finansial", Description: "A manager sees the staff, the staff does not see the manager", Visibility: group.VisibilityGroup,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID, "PATCH " + routeUserByID}},
			},
			Users: []demoUser{
				{"admin", "Demo Admin", "admin", 0},
				{"supervisor", "Demo Supervisor", "supervisor", 0},
				{"kasir", "Demo Kasir", "kasir", 0},
				{"kasir2", "Demo Kasir Two", "kasir", 0},
				{"budi", "Budi (manager)", "finansial", 10},
				{"dedi", "Dedi (staff)", "finansial", 1},
				{"agus", "Agus (staff)", "finansial", 1},
				{"deni", "Deni (staff)", "finansial", 1},
			},
		},
		{
			Code: code + "-b", Name: "Demo Store B",
			Groups: []demoGroup{
				{Name: "kasir", Description: "Same name as in the main tenant", Visibility: group.VisibilityGroup,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID}},
			},
			Users: []demoUser{{"outsider", "Outsider Kasir", "kasir", 0}},
		},
	}
}

// SeedDemo creates the demo data of demoPlan, all users with the same password. It can run again: what exists
// is kept, and the visibility is set to the plan every time (grants are only added, never removed). The endpoints must exist already
// (`tenantctl endpoint sync`, which the command runs first).
func (p *Provisioner) SeedDemo(ctx context.Context, code, plainPassword string, out io.Writer) error {
	for _, t := range demoPlan(code) {
		if _, err := p.CreateTenant(ctx, t.Code, t.Name); err != nil && !errors.Is(err, ErrAlreadyExists) {
			return fmt.Errorf("tenant %s: %w", t.Code, err)
		}
		for _, g := range t.Groups {
			_, err := p.CreateGroupWith(ctx, t.Code, g.Name, g.Description, g.Visibility)
			if errors.Is(err, ErrAlreadyExists) {
				err = p.SetGroupVisibility(ctx, t.Code, g.Name, g.Visibility)
			}
			if err != nil {
				return fmt.Errorf("group %s/%s: %w", t.Code, g.Name, err)
			}
			if _, err := p.GrantEndpoints(ctx, t.Code, g.Name, g.All, g.Endpoints); err != nil {
				return fmt.Errorf("grants %s/%s: %w", t.Code, g.Name, err)
			}
		}
		for _, u := range t.Users {
			email := u.Username + "@" + t.Code + ".example.com"
			if _, err := p.CreateTenantUser(ctx, t.Code, u.Username, email, u.Name, plainPassword); err != nil && !errors.Is(err, ErrAlreadyExists) {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			if err := p.SetUserGroup(ctx, t.Code, u.Username, u.Group); err != nil {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			if err := p.SetUserRank(ctx, t.Code, u.Username, u.Rank); err != nil {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			_, _ = fmt.Fprintf(out, "  tenant=%-10s username=%-11s group=%-11s rank=%d\n", t.Code, u.Username, u.Group, u.Rank)
		}
	}
	return nil
}

func newDemoCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "demo", Short: "Demo data to show the template to a client"}

	var code string
	var stdin bool
	seed := &cobra.Command{
		Use:   "seed",
		Short: "Create demo tenants, groups and users (safe to run again)",
		Long: "Creates a demo tenant with an admin, a supervisor, two kasir users, a finance manager with three staff, and a second tenant with a kasir\n" +
			"of its own. The admin group sees every user of its tenant; supervisor and kasir see only their own group.\n" +
			"All demo users get the same password. Run it on a development database, not on production." +
			fmt.Sprintf(stdinHelp, "demo seed"),
		Args:    cobra.NoArgs,
		Example: "  tenantctl demo seed --tenant demo --password-stdin",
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
			ctx := context.Background()
			if _, err := p.SyncEndpoints(ctx, app.Routes(app.Modules(app.Deps{})), false); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintln(out, "demo accounts (all with the password you gave):")
			if err := p.SeedDemo(ctx, code, pw, out); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(out, "done: see docs/guides/demo.md for what to show")
			return nil
		},
	}
	seed.Flags().StringVar(&code, "tenant", "demo", "code of the main demo tenant (the second one is <code>-b)")
	seed.Flags().BoolVar(&stdin, "password-stdin", false, "read the password from stdin (required)")

	cmd.AddCommand(seed)
	return cmd
}
