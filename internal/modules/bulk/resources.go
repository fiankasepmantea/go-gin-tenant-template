package bulk

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/position"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/unit"
)

var unitCodeRe = regexp.MustCompile(`^[0-9]{1,30}$`)

// level reads a whole number 0..max from a cell. An empty cell is def.
func level(s string, def, max int) (int, bool) {
	if s == "" {
		return def, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0 && n <= max
}

// nameProblems checks a name cell and finds duplicates inside the file (compared without case).
func nameProblems(field string, max int, seen map[string]bool, out *[]problem, r row) {
	n := utf8.RuneCountInString(r.V[field])
	switch {
	case n == 0:
		*out = append(*out, problem{r.Line, field, "required"})
	case n > max:
		*out = append(*out, problem{r.Line, field, "max"})
	default:
		k := strings.ToLower(r.V[field])
		if seen[k] {
			*out = append(*out, problem{r.Line, field, "duplicate"})
		}
		seen[k] = true
	}
}

func groupResource(svc *group.Service) resource {
	return resource{
		path: "groups", sheet: "Groups",
		required: []string{"name"},
		optional: []string{"description", "user_visibility", "default_rank"},
		help: []string{
			"Fill the Groups sheet, one group per row, then upload the file. Only the first sheet is read.",
			"name: up to 100 characters, unique in the tenant.",
			"description (optional): up to 500 characters.",
			"user_visibility (optional): tenant (sees everyone), unit (own unit and the units below) or group (own group only). Empty means tenant, or unit when you do not see the whole tenant.",
			"default_rank (optional): the level a new member gets, 0 to 1000. Empty means 0.",
			"You can add only groups with a default_rank above 0 and below your own level, that never show the whole tenant, unless you see the whole tenant.",
		},
		plan: func(rows []row) ([]func(context.Context) error, []problem) {
			var (
				problems []problem
				creates  []func(context.Context) error
				seen     = map[string]bool{}
			)
			for _, r := range rows {
				nameProblems("name", 100, seen, &problems, r)
				if utf8.RuneCountInString(r.V["description"]) > 500 {
					problems = append(problems, problem{r.Line, "description", "max"})
				}
				vis := strings.ToLower(r.V["user_visibility"])
				switch vis {
				case "": // the service decides: tenant, or unit for a commander
				case group.VisibilityTenant, group.VisibilityGroup, group.VisibilityUnit:
				default:
					problems = append(problems, problem{r.Line, "user_visibility", "format"})
				}
				rank, ok := level(r.V["default_rank"], 0, position.MaxLevel)
				if !ok {
					problems = append(problems, problem{r.Line, "default_rank", "format"})
				}
				g := &group.Group{Name: r.V["name"], Description: r.V["description"], UserVisibility: vis, DefaultRank: rank}
				creates = append(creates, func(ctx context.Context) error { return svc.Create(ctx, g) })
			}
			return creates, problems
		},
	}
}

func unitResource(svc *unit.Service) resource {
	return resource{
		path: "units", sheet: "Units",
		required: []string{"code", "name"},
		help: []string{
			"Fill the Units sheet, one unit per row, then upload the file. Only the first sheet is read.",
			"code: digits only, 1 to 30. The tree is made of the codes: 1 is the top, 11 is below 1, 111 is below 11.",
			"name: up to 100 characters.",
			"The order of the rows does not matter. A unit is added only below your own unit, unless you see the whole tenant.",
		},
		plan: func(rows []row) ([]func(context.Context) error, []problem) {
			var (
				problems []problem
				seen     = map[string]bool{}
				units    []*unit.Unit
			)
			for _, r := range rows {
				code := r.V["code"]
				switch {
				case code == "":
					problems = append(problems, problem{r.Line, "code", "required"})
				case !unitCodeRe.MatchString(code):
					problems = append(problems, problem{r.Line, "code", "format"})
				case seen[code]:
					problems = append(problems, problem{r.Line, "code", "duplicate"})
				}
				seen[code] = true
				switch n := utf8.RuneCountInString(r.V["name"]); {
				case n == 0:
					problems = append(problems, problem{r.Line, "name", "required"})
				case n > 100:
					problems = append(problems, problem{r.Line, "name", "max"})
				}
				units = append(units, &unit.Unit{Code: code, Name: r.V["name"]})
			}
			// A unit needs no parent row: the tree is made of the codes, so the order of the rows does not matter.
			creates := make([]func(context.Context) error, len(units))
			for i, u := range units {
				u := u
				creates[i] = func(ctx context.Context) error { return svc.Create(ctx, u) }
			}
			return creates, problems
		},
	}
}

func positionResource(svc *position.Service) resource {
	return resource{
		path: "positions", sheet: "Positions",
		required: []string{"name", "level"},
		optional: []string{"description"},
		help: []string{
			"Fill the Positions sheet, one position per row, then upload the file. Only the first sheet is read.",
			"name: up to 100 characters, unique in the tenant.",
			"level: a whole number 0 to 1000. A higher level is more senior; users with the position get this level.",
			"description (optional): up to 500 characters.",
			"You can add only positions below your own level, unless you see the whole tenant.",
		},
		plan: func(rows []row) ([]func(context.Context) error, []problem) {
			var (
				problems []problem
				creates  []func(context.Context) error
				seen     = map[string]bool{}
			)
			for _, r := range rows {
				nameProblems("name", 100, seen, &problems, r)
				lv, ok := level(r.V["level"], -1, position.MaxLevel)
				if r.V["level"] == "" {
					problems = append(problems, problem{r.Line, "level", "required"})
				} else if !ok {
					problems = append(problems, problem{r.Line, "level", "format"})
				}
				if utf8.RuneCountInString(r.V["description"]) > 500 {
					problems = append(problems, problem{r.Line, "description", "max"})
				}
				p := &position.Position{Name: r.V["name"], Level: lv, Description: r.V["description"]}
				creates = append(creates, func(ctx context.Context) error { return svc.Create(ctx, p) })
			}
			return creates, problems
		},
	}
}
