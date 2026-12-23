// Package bulk imports groups, units and positions from an .xlsx file, the same way users are imported
// (see the user module). Each resource has a template to download and an import endpoint:
//
//	GET  /groups/import/template   POST /groups/import
//	GET  /units/import/template    POST /units/import
//	GET  /positions/import/template POST /positions/import
//
// The import is all or nothing. Rows go through the services of the modules, so the rules are the ones of
// adding one record by hand, including the limits of the user who imports (see the scope package): a user who
// only sees a branch of the tree adds units only below their own unit and positions only below their own level,
// and cannot import groups at all.
package bulk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/position"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/unit"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/xlsx"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/openapi"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

// Limits of an import file.
const (
	MaxBytes        = 2 << 20
	MaxRows         = 500
	maxScannedLines = 2000
	xlsxType        = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	multipartMargin = 64 << 10
	memoryLimit     = 1 << 20
)

// Result is the outcome of an import. With DryRun the file was only checked.
type Result struct {
	Rows    int  `json:"rows"`
	Created int  `json:"created"`
	DryRun  bool `json:"dry_run"`
}

type row struct {
	Line int
	V    map[string]string
}

type problem struct {
	Line        int
	Field, Rule string
}

// resource describes one importable thing.
type resource struct {
	path     string // "groups"
	sheet    string // name of the sheet in the template
	required []string
	optional []string
	help     []string
	// plan checks the rows and returns what creating them does. Problems found in the rows come back together.
	plan func(rows []row) ([]func(ctx context.Context) error, []problem)
}

// Handler serves the three imports.
type Handler struct {
	res []resource
	mw  []gin.HandlerFunc
}

// NewHandler creates the handler. mw is the middleware chain of the other structure modules (authentication,
// tenant transaction, permissions, scope).
func NewHandler(groups *group.Service, units *unit.Service, positions *position.Service, mw ...gin.HandlerFunc) *Handler {
	return &Handler{res: []resource{groupResource(groups), unitResource(units), positionResource(positions)}, mw: mw}
}

// RegisterRoutes registers the endpoints under rg (normally /api/v1).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	for _, r := range h.res {
		r := r
		g := rg.Group("/"+r.path, h.mw...)
		g.GET("/import/template", func(c *gin.Context) { h.template(c, r) })
		g.POST("/import", func(c *gin.Context) { h.importFile(c, r) })
	}
}

// Document adds the endpoints to the OpenAPI document.
func (h *Handler) Document(d *openapi.Doc) {
	for _, r := range h.res {
		base := "/api/v1/" + r.path
		d.Add(openapi.Op{Method: "GET", Path: base + "/import/template", Summary: "Download the .xlsx template for importing " + r.path, Tag: r.path, Binary: true})
		d.Add(openapi.Op{Method: "POST", Path: base + "/import", Tag: r.path, Result: Result{}, Status: 200,
			Summary: "Import " + r.path + " from an .xlsx file (multipart/form-data: file, optional dry_run=true to only check)"})
	}
}

func (r resource) template() ([]byte, error) {
	head := append(append([]string{}, r.required...), r.optional...)
	widths := make([]float64, len(head))
	for i := range widths {
		widths[i] = 24
	}
	help := make([][]string, len(r.help)+1)
	for i, l := range r.help {
		help[i] = []string{l}
	}
	help[len(r.help)] = []string{fmt.Sprintf("At most %d rows per file. If one row is wrong, nothing is imported.", MaxRows)}
	return xlsx.Write(
		xlsx.Sheet{Name: r.sheet, Header: true, Widths: widths, Rows: [][]string{head}},
		xlsx.Sheet{Name: "Help", Widths: []float64{110}, Rows: help},
	)
}

func (h *Handler) template(c *gin.Context, r resource) {
	data, err := r.template()
	if err != nil {
		response.Fail(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+r.path+`-template.xlsx"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, xlsxType, data)
}

var (
	errNotSpreadsheet = errors.New("bulk: not an .xlsx file")
	errNoRows         = errors.New("bulk: the sheet has no rows")
	errTooManyRows    = errors.New("bulk: too many rows")
)

type missingColumns struct{ cols []string }

func (e *missingColumns) Error() string {
	return "bulk: missing columns: " + strings.Join(e.cols, ", ")
}

// read reads the first sheet. The header names the columns in any order; blank rows are skipped.
func (r resource) read(data []byte) ([]row, error) {
	var (
		index map[string]int
		rows  []row
	)
	lim := xlsx.Limits{MaxLines: maxScannedLines, MaxColumns: 16, MaxUnzipped: 20 << 20, MaxPart: 8 << 20}
	err := xlsx.ReadFirstSheet(data, lim, func(line int, cells []string) error {
		if index == nil {
			index = map[string]int{}
			for i, c := range cells {
				name := strings.ToLower(strings.TrimSpace(c))
				if _, dup := index[name]; name != "" && !dup {
					index[name] = i
				}
			}
			var missing []string
			for _, c := range r.required {
				if _, ok := index[c]; !ok {
					missing = append(missing, c)
				}
			}
			if len(missing) > 0 {
				return &missingColumns{cols: missing}
			}
			return nil
		}
		v := map[string]string{}
		blank := true
		for _, c := range append(append([]string{}, r.required...), r.optional...) {
			if i, ok := index[c]; ok && i < len(cells) {
				v[c] = strings.TrimSpace(cells[i])
				if v[c] != "" {
					blank = false
				}
			}
		}
		if blank {
			return nil
		}
		if len(rows) == MaxRows {
			return errTooManyRows
		}
		rows = append(rows, row{Line: line, V: v})
		return nil
	})
	switch {
	case errors.Is(err, xlsx.ErrFormat):
		return nil, fmt.Errorf("%w: %w", errNotSpreadsheet, err)
	case errors.Is(err, xlsx.ErrTooManyLines):
		return nil, errTooManyRows
	case err != nil:
		return nil, err
	}
	if index == nil {
		return nil, &missingColumns{cols: r.required}
	}
	if len(rows) == 0 {
		return nil, errNoRows
	}
	return rows, nil
}

func (h *Handler) importFile(c *gin.Context, r resource) {
	dry := false
	for _, v := range []string{c.Query("dry_run"), c.PostForm("dry_run")} {
		if v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				response.Fail(c, bad("dry_run", "format", "dry_run must be true or false."))
				return
			}
			dry = b
			break
		}
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, MaxBytes+multipartMargin)
	if err := c.Request.ParseMultipartForm(memoryLimit); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			response.Fail(c, err)
			return
		}
		response.Abort(c, response.CodeInvalidRequest, "Send the file as multipart/form-data.")
		return
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	fh, err := c.FormFile("file")
	if err != nil {
		response.Fail(c, bad("file", "required", "The file field is required."))
		return
	}
	if fh.Size > MaxBytes {
		response.Fail(c, &http.MaxBytesError{Limit: MaxBytes})
		return
	}
	src, err := fh.Open()
	if err != nil {
		response.Fail(c, err)
		return
	}
	defer func() { _ = src.Close() }()
	data, err := io.ReadAll(io.LimitReader(src, MaxBytes+1))
	if err != nil {
		response.Fail(c, err)
		return
	}

	rows, err := r.read(data)
	if err != nil {
		h.failRead(c, err)
		return
	}
	creates, problems := r.plan(rows)
	if len(problems) > 0 {
		failProblems(c, problems)
		return
	}
	res := Result{Rows: len(rows), DryRun: dry}
	if !dry {
		ctx := c.Request.Context()
		for i, create := range creates {
			if err := ctx.Err(); err != nil {
				response.Fail(c, err)
				return
			}
			if err := create(ctx); err != nil {
				if errors.Is(err, core.ErrConflict) {
					failProblems(c, []problem{{Line: rows[i].Line, Field: "name", Rule: "taken"}})
					return
				}
				response.Fail(c, err) // forbidden, invalid input, ...: the request transaction rolls everything back
				return
			}
			res.Created++
		}
	}
	response.OK(c, res)
}

func (h *Handler) failRead(c *gin.Context, err error) {
	var mc *missingColumns
	switch {
	case errors.As(err, &mc):
		response.Fail(c, bad("header", "missing", "Missing columns in the first row: "+strings.Join(mc.cols, ", ")+"."))
	case errors.Is(err, errNotSpreadsheet):
		response.Fail(c, bad("file", "format", "The file is not a valid .xlsx workbook."))
	case errors.Is(err, errNoRows):
		response.Fail(c, bad("file", "empty", "The sheet has no rows below the header row."))
	case errors.Is(err, errTooManyRows):
		response.Fail(c, bad("file", "max", "A file can have at most "+strconv.Itoa(MaxRows)+" rows."))
	default:
		response.Fail(c, err)
	}
}

func failProblems(c *gin.Context, all []problem) {
	shown := all
	if len(shown) > 100 {
		shown = shown[:100]
	}
	details := make([]response.FieldError, len(shown))
	for i, p := range shown {
		details[i] = response.FieldError{Field: "row " + strconv.Itoa(p.Line) + " " + p.Field, Rule: p.Rule}
	}
	response.Fail(c, &response.Error{Code: response.CodeValidationFailed,
		Message: "The file has " + strconv.Itoa(len(all)) + " problems. Nothing was imported.", Details: details})
}

func bad(field, rule, msg string) *response.Error {
	return &response.Error{Code: response.CodeValidationFailed, Message: msg,
		Details: []response.FieldError{{Field: field, Rule: rule}}}
}
