package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/app"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
)

// demoGroup, demoUser and demoTenant describe the data of `tenantctl demo seed`.
type demoGroup struct {
	Name, Description, Visibility string
	DefaultRank                   int      // rank a new member gets when none is given
	All                           bool     // every endpoint that can be granted
	Endpoints                     []string // otherwise these, as "METHOD /route/pattern"
}

type demoUser struct {
	Username, Name, Group string
	Rank                  int    // rank in the group: higher sees the lower ones
	UnitCode              string // code of the unit, "" for none
}

type demoUnit struct{ Code, Name string }

// demoPosition is a job of the tenant with its level; Holders are the usernames that hold it.
type demoPosition struct {
	Name        string
	Level       int
	Description string
	Holders     []string
}

type demoTenant struct {
	Code, Name string
	Groups     []demoGroup
	Users      []demoUser
	Units      []demoUnit
	Positions  []demoPosition
}

// demoMaxPerUnit is the most holders of a position in one unit: one head, at most two deputies. A position that is
// not listed (a member) has no limit.
var demoMaxPerUnit = map[string]int{"Kapolri": 1, "Kapolda": 1, "Kapolres": 1, "Kapolsek": 1,
	"Wakapolda": 2, "Wakapolres": 2, "Wakapolsek": 2}

// The routes of the users module that the limited demo groups may call.
const (
	routeUsers     = "/api/v1/users"
	routeUserByID  = "/api/v1/users/:id"
	routeGroups    = "/api/v1/groups"
	routeUnits     = "/api/v1/units"
	routeUnitByID  = "/api/v1/units/:id"
	routeGroupByID = "/api/v1/groups/:id"
	routePositions = "/api/v1/positions"
	routeImport    = "/api/v1/users/import"

	routeImportTemplate    = "/api/v1/users/import/template"
	routeUnitsTemplate     = "/api/v1/units/import/template"
	routeUnitsImport       = "/api/v1/units/import"
	routePositionsTemplate = "/api/v1/positions/import/template"
	routePositionsImport   = "/api/v1/positions/import"
	routePositionByID      = "/api/v1/positions/:id"
	routeGroupsTemplate    = "/api/v1/groups/import/template"
	routeGroupsImport      = "/api/v1/groups/import"

	routeTransfers = "/api/v1/users/:id/transfers"
	routeAvatar    = "/api/v1/users/:id/avatar"
	routeTransfer  = "/api/v1/users/:id/transfer"
	routePromote   = "/api/v1/users/:id/promote"
	routeDemote    = "/api/v1/users/:id/demote"
)

// demoPlan is what `demo seed` creates for the tenant code: a main tenant with an administrator and two limited
// groups, a second tenant whose "kasir" group has the same name as the main one (to show that users of another
// tenant are never visible, even in a group with the same name), and a third tenant that is one organisation
// with a tree of units: Mabes, Polda, Polres and Polsek (one tenant per organisation).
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
				{"admin", "Demo Admin", "admin", 0, ""},
				{"supervisor", "Demo Supervisor", "supervisor", 0, ""},
				{"kasir", "Demo Kasir", "kasir", 0, ""},
				{"kasir2", "Demo Kasir Two", "kasir", 0, ""},
				{"budi", "Budi (manager)", "finansial", 50, ""},
				{"dedi", "Dedi (staff)", "finansial", 10, ""},
				{"agus", "Agus (staff)", "finansial", 10, ""},
				{"deni", "Deni (staff)", "finansial", 10, ""},
			},
			Positions: []demoPosition{
				{"Manajer", 50, "Leads the finance team and sees the staff", []string{"budi"}},
				{"Staf", 10, "Finance staff; sees only the own group at the same level or below", []string{"dedi", "agus", "deni"}},
			},
		},
		{
			Code: code + "-b", Name: "Demo Store B",
			Groups: []demoGroup{
				{Name: "kasir", Description: "Same name as in the main tenant", Visibility: group.VisibilityGroup,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID}},
			},
			Users: []demoUser{{"outsider", "Outsider Kasir", "kasir", 0, ""}},
		},
		{
			Code: code + "-mabes", Name: "Demo Organisation",
			Groups: []demoGroup{
				{Name: "admin", Description: "Full access, including the units", Visibility: group.VisibilityTenant, All: true},
				// The ladder of the groups, highest first. A superior manages only the groups below the own level, so a
				// deputy always sits one step under the head of the same unit.
				{Name: "komando", Description: "Mabes: sees the own unit and every unit below, never above or beside", Visibility: group.VisibilityUnit, DefaultRank: 100,
					Endpoints: commanderEndpoints()},
				{Name: "kapolda", Description: "Head of a Polda: commands the Polda and every unit below", Visibility: group.VisibilityUnit, DefaultRank: 90,
					Endpoints: commanderEndpoints()},
				{Name: "wakapolda", Description: "Deputy of a Polda: reads and edits the people below, is managed by the Kapolda", Visibility: group.VisibilityUnit, DefaultRank: 80,
					Endpoints: deputyEndpoints()},
				{Name: "kapolres", Description: "Head of a Polres: commands the Polres and its Polsek", Visibility: group.VisibilityUnit, DefaultRank: 70,
					Endpoints: commanderEndpoints()},
				{Name: "wakapolres", Description: "Deputy of a Polres: reads and edits the people below, is managed by the Kapolres", Visibility: group.VisibilityUnit, DefaultRank: 60,
					Endpoints: deputyEndpoints()},
				{Name: "kapolsek", Description: "Commands a lowest unit: adds and manages the members below, changes nothing of the structure", Visibility: group.VisibilityUnit, DefaultRank: 50,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID, "POST " + routeUsers, "PATCH " + routeUserByID, "DELETE " + routeUserByID,
						"GET " + routeGroups, "GET " + routeUnits, "GET " + routeUnitByID, "GET " + routePositions, "GET " + routePositionByID,
						"GET " + routeTransfers, "PUT " + routeAvatar, "DELETE " + routeAvatar}},
				{Name: "wakapolsek", Description: "Deputy of a Polsek: reads the own branch and edits the members below, is managed by the Kapolsek", Visibility: group.VisibilityUnit, DefaultRank: 40,
					Endpoints: deputyEndpoints()},
				{Name: "anggota", Description: "A member: reads the users, units and positions of the own branch and cannot change anything", Visibility: group.VisibilityUnit, DefaultRank: 10,
					Endpoints: []string{"GET " + routeUsers, "GET " + routeUserByID, "GET " + routeGroups, "GET " + routeUnits, "GET " + routeUnitByID,
						"GET " + routePositions, "GET " + routePositionByID, "PUT " + routeAvatar}},
			},
			Units: []demoUnit{
				{"1", "Mabes"},
				{"123", "Polda Jabar"},
				{"124", "Polda Jateng"},
				{"12345", "Polres Bandung"},
				{"12456", "Polrestabes Semarang"},
				{"1234567", "Polsek Cibiru"},
				{"1234568", "Polsek Buahbatu"},
				{"1245678", "Polsek Banyumanik"},
			},
			Users: []demoUser{
				{"orgadmin", "Org Admin", "admin", 0, ""},
				{"mabes", "Kapolri (Mabes)", "komando", 100, "1"},
				{"poldajabar", "Kapolda Jabar", "kapolda", 90, "123"},
				{"wakapoldajabar", "Wakapolda Jabar", "wakapolda", 80, "123"},
				{"poldajateng", "Kapolda Jateng", "kapolda", 90, "124"},
				{"wakapoldajateng", "Wakapolda Jateng", "wakapolda", 80, "124"},
				{"polresbandung", "Kapolres Bandung", "kapolres", 70, "12345"},
				{"wakapolresbandung", "Wakapolres Bandung", "wakapolres", 60, "12345"},
				{"polrestabes", "Kapolrestabes Semarang", "kapolres", 70, "12456"},
				{"wakapolrestabes", "Wakapolrestabes Semarang", "wakapolres", 60, "12456"},
				{"polsekcibiru", "Kapolsek Cibiru", "kapolsek", 50, "1234567"},
				{"wakapolsekcibiru", "Wakapolsek Cibiru", "wakapolsek", 40, "1234567"},
				{"anggotacibiru", "Anggota Polsek Cibiru (A)", "anggota", 10, "1234567"},
				{"anggotacibiru2", "Anggota Polsek Cibiru (B)", "anggota", 10, "1234567"},
				{"polsekbuahbatu", "Kapolsek Buahbatu", "kapolsek", 50, "1234568"},
				{"wakapolsekbuahbatu", "Wakapolsek Buahbatu", "wakapolsek", 40, "1234568"},
				// a unit has one head but may have many deputies
				{"wakapolsekbuahbatu2", "Wakapolsek Buahbatu (2)", "wakapolsek", 40, "1234568"},
				{"anggotabuahbatu", "Anggota Polsek Buahbatu", "anggota", 10, "1234568"},
				{"polsekbanyumanik", "Kapolsek Banyumanik", "kapolsek", 50, "1245678"},
				{"wakapolsekbanyumanik", "Wakapolsek Banyumanik", "wakapolsek", 40, "1245678"},
			},
			// The level of a position equals the level of its group and of its holders: the three numbers agree.
			Positions: []demoPosition{
				{"Kapolri", 100, "Head of the organisation: commands every unit", []string{"mabes"}},
				{"Kapolda", 90, "Head of a Polda", []string{"poldajabar", "poldajateng"}},
				{"Wakapolda", 80, "Deputy of a Polda, below the Kapolda", []string{"wakapoldajabar", "wakapoldajateng"}},
				{"Kapolres", 70, "Head of a Polres", []string{"polresbandung", "polrestabes"}},
				{"Wakapolres", 60, "Deputy of a Polres, below the Kapolres", []string{"wakapolresbandung", "wakapolrestabes"}},
				{"Kapolsek", 50, "Head of a Polsek", []string{"polsekcibiru", "polsekbuahbatu", "polsekbanyumanik"}},
				{"Wakapolsek", 40, "Deputy of a Polsek, below the Kapolsek", []string{"wakapolsekcibiru", "wakapolsekbuahbatu", "wakapolsekbuahbatu2", "wakapolsekbanyumanik"}},
				{"Anggota", 10, "Member of a unit: reads only, sees the own branch of the tree", []string{"anggotacibiru", "anggotacibiru2", "anggotabuahbatu"}},
			},
		},
	}
}

// commanderEndpoints are the grants of a head of units (Mabes, Polda, Polres): the screens of users, groups below,
// units and positions, without the permissions of the groups (the job of the administrator).
func commanderEndpoints() []string {
	return []string{"GET " + routeUsers, "GET " + routeUserByID, "POST " + routeUsers, "PATCH " + routeUserByID,
		// deleting stays inside what the superior sees and manages (the own group, the own unit and below)
		"DELETE " + routeUserByID,
		// the groups below the own level: read, add, change, delete and import (their permissions stay with the
		// administrator); the lists also feed the pickers of the user form
		"GET " + routeGroups, "POST " + routeGroups, "PATCH " + routeGroupByID, "DELETE " + routeGroupByID,
		"GET " + routeGroupsTemplate, "POST " + routeGroupsImport, "GET " + routePositions,
		// the superiors build their own tree of units and bulk-import their people
		"GET " + routeUnits, "GET " + routeUnitByID, "POST " + routeUnits, "PATCH " + routeUnitByID, "DELETE " + routeUnitByID,
		"POST " + routeImport, "GET " + routeImportTemplate,
		// units and positions: the lists are limited to the own branch and the own level, and the screens
		// import below the own unit and the own level only
		"GET " + routeUnitsTemplate, "POST " + routeUnitsImport, "GET " + routePositionsTemplate, "POST " + routePositionsImport,
		"POST " + routePositions, "PATCH " + routePositionByID, "DELETE " + routePositionByID, "GET " + routePositionByID,
		// the history of moves and the picture of the users they manage
		"GET " + routeTransfers, "PUT " + routeAvatar, "DELETE " + routeAvatar,
		// only the heads of units that have units below them (Mabes, Polda, Polres) move people and change levels
		"POST " + routeTransfer, "POST " + routePromote, "POST " + routeDemote}
}

// deputyEndpoints are the grants of a deputy: reads the own branch, adds users below the own level and edits the
// people below; deletes nothing. The head of the unit decides more by granting more to this group in
// Groups → Permissions.
func deputyEndpoints() []string {
	return []string{"GET " + routeUsers, "GET " + routeUserByID, "POST " + routeUsers, "PATCH " + routeUserByID,
		"GET " + routeGroups, "GET " + routeUnits, "GET " + routeUnitByID, "GET " + routePositions, "GET " + routePositionByID,
		"GET " + routeTransfers, "PUT " + routeAvatar}
}

// DemoContact gives every demo user a real e-mail inbox and WhatsApp number, to try the one-time codes. Both may be
// empty. The e-mail address of user "alice" becomes local+alice@domain (plus addressing: Gmail and most providers
// deliver it to the inbox of local@domain, while each user keeps a different address, as the login requires). The
// WhatsApp number is the same for all users. Nothing of it is stored in the repository: it comes from the flags.
type DemoContact struct {
	Email string
	Phone string
}

func (c DemoContact) emailFor(username string) string {
	local, domain, ok := strings.Cut(strings.TrimSpace(c.Email), "@")
	if !ok || local == "" || domain == "" {
		return ""
	}
	return local + "+" + username + "@" + domain
}

// SeedDemo creates the demo data of demoPlan, all users with the same password. It can run again: what exists
// is kept, and the visibility is set to the plan every time (grants are only added, never removed). The endpoints must exist already
// (`tenantctl endpoint sync`, which the command runs first).
func (p *Provisioner) SeedDemo(ctx context.Context, code, plainPassword string, contact DemoContact, out io.Writer) error {
	for _, t := range demoPlan(code) {
		if _, err := p.CreateTenant(ctx, t.Code, t.Name); err != nil && !errors.Is(err, ErrAlreadyExists) {
			return fmt.Errorf("tenant %s: %w", t.Code, err)
		}
		for _, un := range t.Units {
			if _, err := p.CreateUnit(ctx, t.Code, un.Code, un.Name); err != nil && !errors.Is(err, ErrAlreadyExists) {
				return fmt.Errorf("unit %s/%s: %w", t.Code, un.Code, err)
			}
		}
		for _, ps := range t.Positions {
			_, err := p.CreatePosition(ctx, t.Code, ps.Name, ps.Level, ps.Description)
			if errors.Is(err, ErrAlreadyExists) {
				err = p.SetPositionDescription(ctx, t.Code, ps.Name, ps.Description)
			}
			if err != nil {
				return fmt.Errorf("position %s/%s: %w", t.Code, ps.Name, err)
			}
			if err := p.SetPositionMax(ctx, t.Code, ps.Name, demoMaxPerUnit[ps.Name]); err != nil {
				return fmt.Errorf("position %s/%s: %w", t.Code, ps.Name, err)
			}
		}
		for _, g := range t.Groups {
			_, err := p.CreateGroupWith(ctx, t.Code, g.Name, g.Description, g.Visibility)
			if errors.Is(err, ErrAlreadyExists) {
				err = p.SetGroupVisibility(ctx, t.Code, g.Name, g.Visibility)
			}
			if err != nil {
				return fmt.Errorf("group %s/%s: %w", t.Code, g.Name, err)
			}
			if err := p.SetGroupDefaultRank(ctx, t.Code, g.Name, g.DefaultRank); err != nil {
				return fmt.Errorf("default rank %s/%s: %w", t.Code, g.Name, err)
			}
			if _, err := p.GrantEndpoints(ctx, t.Code, g.Name, g.All, g.Endpoints); err != nil {
				return fmt.Errorf("grants %s/%s: %w", t.Code, g.Name, err)
			}
		}
		for _, u := range t.Users {
			email := demoEmail(u.Username, t.Code)
			if e := contact.emailFor(u.Username); e != "" {
				email = e
			}
			if _, err := p.CreateTenantUser(ctx, t.Code, u.Username, email, u.Name, plainPassword); err != nil && !errors.Is(err, ErrAlreadyExists) {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			if err := p.SetUserContact(ctx, t.Code, u.Username, contact.emailFor(u.Username), contact.Phone); err != nil {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			if err := p.SetUserGroup(ctx, t.Code, u.Username, u.Group); err != nil {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			if err := p.SetUserRank(ctx, t.Code, u.Username, u.Rank); err != nil {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			if u.UnitCode != "" {
				if err := p.SetUserUnit(ctx, t.Code, u.Username, u.UnitCode); err != nil {
					return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
				}
			}
			for _, ps := range t.Positions {
				if slices.Contains(ps.Holders, u.Username) {
					if err := p.SetUserPosition(ctx, t.Code, u.Username, ps.Name); err != nil {
						return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
					}
				}
			}
			_, _ = fmt.Fprintf(out, "  tenant=%-12s username=%-16s group=%-11s rank=%d unit=%s\n", t.Code, u.Username, u.Group, u.Rank, u.UnitCode)
		}
	}
	return nil
}

// demoEmail is the e-mail address a demo user gets when no inbox is given.
func demoEmail(username, tenantCode string) string {
	return username + "@" + tenantCode + ".example.com"
}

// RestoreDemoContact gives every demo user the default e-mail address (username@tenant.example.com) and no WhatsApp
// number, which undoes `demo seed --email/--phone`.
func (p *Provisioner) RestoreDemoContact(ctx context.Context, code string, out io.Writer) error {
	for _, t := range demoPlan(code) {
		for _, u := range t.Users {
			if err := p.ResetUserContact(ctx, t.Code, u.Username, demoEmail(u.Username, t.Code)); err != nil {
				return fmt.Errorf("user %s/%s: %w", t.Code, u.Username, err)
			}
			_, _ = fmt.Fprintf(out, "  tenant=%-12s username=%-16s email=%s\n", t.Code, u.Username, demoEmail(u.Username, t.Code))
		}
	}
	return nil
}

func newDemoCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "demo", Short: "Demo data to show the template to a client"}

	var code string
	var stdin bool
	var contact DemoContact
	seed := &cobra.Command{
		Use:   "seed",
		Short: "Create demo tenants, groups and users (safe to run again)",
		Long: "Creates a demo tenant with an admin, a supervisor, two kasir users, a finance manager with three staff, a second tenant with a kasir\n" +
			"of its own, and a third tenant that is one organisation with units (Mabes, Polda, Polres, Polsek). The admin group sees every user of its tenant; supervisor and kasir see only their own group.\n" +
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
			if err := p.SeedDemo(ctx, code, pw, contact, out); err != nil {
				return err
			}
			_, _ = fmt.Fprintln(out, "done: see docs/guides/demo.md for what to show")
			return nil
		},
	}
	seed.Flags().StringVar(&code, "tenant", "demo", "code of the main demo tenant (the second one is <code>-b)")
	seed.Flags().StringVar(&contact.Email, "email", "", "give every demo user this inbox as local+username@domain (to try e-mail codes); also updates existing users")
	seed.Flags().StringVar(&contact.Phone, "phone", "", "give every demo user this WhatsApp number (0812... or +62812...) (to try WhatsApp codes); also updates existing users")
	seed.Flags().BoolVar(&stdin, "password-stdin", false, "read the password from stdin (required)")

	restore := &cobra.Command{
		Use:   "restore-contact",
		Short: "Give the demo users their default e-mail address and no WhatsApp number again",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, closeFn, err := openProvisioner()
			if err != nil {
				return err
			}
			defer closeFn()
			out := cmd.OutOrStdout()
			_, _ = fmt.Fprintln(out, "demo accounts, contact restored:")
			return p.RestoreDemoContact(context.Background(), code, out)
		},
	}
	restore.Flags().StringVar(&code, "tenant", "demo", "code of the main demo tenant (the second one is <code>-b)")

	cmd.AddCommand(seed, restore)
	return cmd
}
