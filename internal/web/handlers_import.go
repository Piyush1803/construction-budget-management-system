package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/importer"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

func (s *Server) renderImportUpload(w http.ResponseWriter, r *http.Request, status int, errMsg string) {
	ctx := r.Context()
	pa := currentProject(ctx)
	lock, err := boqLockMessage(ctx, s.q, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows, err := s.q.ListBOQImports(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.ImportUpload{Project: projectItem(pa.Project, pa.Role), Locked: lock, Error: errMsg}
	for _, i := range rows {
		by := i.CreatedByName
		if by == "" {
			by = "Unknown"
		}
		d.Recent = append(d.Recent, views.ImportSummary{
			ID: i.ID.String(), FileName: i.FileName, Status: i.Status, By: by,
			At: i.CreatedAt.In(ist).Format("02 Jan 2006, 15:04"), Imported: int(i.RowsImported),
			Rejected: int(i.RowsRejected), Total: domain.FormatINR(domain.Paise(i.TotalPaise)),
		})
	}
	renderStatus(w, r, status, views.ImportUploadPage(viewer(ctx), d))
}

func (s *Server) handleImportForm(w http.ResponseWriter, r *http.Request) {
	s.renderImportUpload(w, r, http.StatusOK, "")
}

// handleImportUpload stores the uploaded workbook after checking it opens.
func (s *Server) handleImportUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	r.Body = http.MaxBytesReader(w, r.Body, importer.MaxFileBytes+64<<10)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		s.renderImportUpload(w, r, http.StatusRequestEntityTooLarge, "The file is larger than 5 MB. Remove extra sheets or pictures and try again.")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, hdr, err := r.FormFile("file")
	if err != nil {
		s.renderImportUpload(w, r, http.StatusUnprocessableEntity, "Choose an .xlsx file to upload.")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, importer.MaxFileBytes+1))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if len(data) > importer.MaxFileBytes {
		s.renderImportUpload(w, r, http.StatusRequestEntityTooLarge, "The file is larger than 5 MB.")
		return
	}
	if _, err := importer.Read(bytes.NewReader(data)); err != nil {
		s.renderImportUpload(w, r, http.StatusUnprocessableEntity, err.Error()+" Older .xls files must be saved as .xlsx first.")
		return
	}
	name := filepath.Base(strings.ReplaceAll(hdr.Filename, "\\", "/"))
	if name == "" || name == "." || len(name) > 200 {
		name = "upload.xlsx"
	}
	sum := sha256.Sum256(data)
	var id uuid.UUID
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := lockedBOQ(ctx, q, pa.Project.ID); err != nil {
			return err
		}
		id, err = q.CreateBOQImport(ctx, dbgen.CreateBOQImportParams{
			ProjectID: pa.Project.ID, FileName: name, FileSha256: hex.EncodeToString(sum[:]),
			File: data, CreatedBy: nullUUID(currentUser(ctx).ID),
		})
		return err
	})
	if err != nil {
		if msg, ok := userMessage(err, "", ""); ok {
			s.renderImportUpload(w, r, http.StatusConflict, msg)
			return
		}
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/projects/"+pa.Project.ID.String()+"/boq/import/"+id.String(), http.StatusSeeOther)
}

// importContext is what checking an import needs from the database.
type importContext struct {
	imp      dbgen.BoqImport
	sheets   []importer.Sheet
	heads    []dbgen.CostHead
	existing map[string]bool
	lock     string
}

func loadImport(ctx context.Context, q *dbgen.Queries, projectID, id uuid.UUID) (importContext, error) {
	var ic importContext
	var err error
	if ic.imp, err = q.GetBOQImport(ctx, dbgen.GetBOQImportParams{ProjectID: projectID, ID: id}); err != nil {
		return ic, err
	}
	if ic.imp.Status == "uploaded" {
		if ic.sheets, err = importer.Read(bytes.NewReader(ic.imp.File)); err != nil {
			return ic, err
		}
	}
	if ic.heads, err = q.ListCostHeads(ctx, projectID); err != nil {
		return ic, err
	}
	items, err := q.ListBOQItems(ctx, projectID)
	if err != nil {
		return ic, err
	}
	ic.existing = make(map[string]bool, len(items))
	for _, it := range items {
		ic.existing[strings.ToUpper(it.Code)] = true
	}
	ic.lock, err = boqLockMessage(ctx, q, projectID)
	return ic, err
}

// resolver matches the cost-head column against head codes, then names.
func (ic importContext) resolver() importer.Resolver {
	byKey := map[string]string{}
	for _, h := range ic.heads {
		byKey[strings.ToUpper(h.Code)] = h.ID.String()
	}
	for _, h := range ic.heads {
		if k := strings.ToUpper(strings.TrimSpace(h.Name)); byKey[k] == "" {
			byKey[k] = h.ID.String()
		}
	}
	return func(s string) (string, bool) {
		id, ok := byKey[strings.ToUpper(strings.TrimSpace(s))]
		return id, ok
	}
}

func (ic importContext) sheet(name string) importer.Sheet {
	for _, sh := range ic.sheets {
		if sh.Name == name {
			return sh
		}
	}
	return ic.sheets[0]
}

// mappingFrom reads a mapping from query or form values. Without any, it
// uses the saved mapping, or a suggestion from the first sheet.
func (ic importContext) mappingFrom(vals map[string][]string) importer.Mapping {
	get := func(k string) string {
		if v := vals[k]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	if _, given := vals["header_row"]; !given {
		var m importer.Mapping
		if len(ic.imp.Mapping) > 0 && json.Unmarshal(ic.imp.Mapping, &m) == nil && m.Cols != nil {
			return m
		}
		sh := ic.sheets[0]
		m.Sheet = sh.Name
		m.HeaderRow, m.Cols = importer.Suggest(sh.Rows)
		return m
	}
	m := importer.Mapping{Sheet: ic.sheet(get("sheet")).Name, Cols: map[importer.Field]int{}, DefaultHead: get("default_head")}
	if n, err := strconv.Atoi(get("header_row")); err == nil && n >= 0 && n <= importer.MaxRows {
		m.HeaderRow = n
	}
	for _, f := range importer.Fields {
		if c, err := strconv.Atoi(get("col_" + string(f.Field))); err == nil && c >= 0 && c < importer.MaxCols {
			m.Cols[f.Field] = c
		}
	}
	if m.DefaultHead != "" {
		valid := false
		for _, h := range ic.heads {
			valid = valid || h.ID.String() == m.DefaultHead
		}
		if !valid {
			m.DefaultHead = ""
		}
	}
	return m
}

func missingFields(m importer.Mapping) []string {
	var out []string
	for _, f := range importer.Fields {
		if _, ok := m.Cols[f.Field]; f.Required && !ok {
			out = append(out, f.Label)
		}
	}
	return out
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request) {
	s.renderImportPreview(w, r, http.StatusOK, nil, "")
}

func (s *Server) renderImportPreview(w http.ResponseWriter, r *http.Request, status int, vals map[string][]string, errMsg string) {
	id, ok := pathID(r, "importID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	ic, err := loadImport(ctx, s.q, pa.Project.ID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		s.handleNotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.ImportPreview{
		Project: projectItem(pa.Project, pa.Role), ImportID: id.String(), FileName: ic.imp.FileName,
		Status: ic.imp.Status, Locked: ic.lock, Error: errMsg,
	}
	if ic.imp.Status != "uploaded" {
		respond(w, r, status, views.ImportPreviewPage(viewer(ctx), d), views.ImportPreviewSection(d), "")
		return
	}
	if vals == nil {
		vals = r.URL.Query()
	}
	m := ic.mappingFrom(vals)
	sh := ic.sheet(m.Sheet)
	for _, x := range ic.sheets {
		d.Sheets = append(d.Sheets, x.Name)
	}
	d.Sheet, d.HeaderRow, d.DefaultHead = sh.Name, m.HeaderRow, m.DefaultHead

	// Column choices are labelled with the header row's text.
	width := 0
	for _, row := range sh.Rows {
		width = max(width, len(row))
	}
	for c := 0; c < width; c++ {
		label := importer.ColName(c)
		if m.HeaderRow > 0 && m.HeaderRow <= len(sh.Rows) && c < len(sh.Rows[m.HeaderRow-1]) {
			if t := strings.TrimSpace(sh.Rows[m.HeaderRow-1][c]); t != "" {
				label += " · " + truncate(t, 40)
			}
		}
		d.Columns = append(d.Columns, views.Option{Value: strconv.Itoa(c), Label: label})
	}
	for _, f := range importer.Fields {
		mf := views.MapField{Field: string(f.Field), Label: f.Label, Required: f.Required}
		if c, ok := m.Cols[f.Field]; ok {
			mf.Col = strconv.Itoa(c)
		}
		d.Fields = append(d.Fields, mf)
	}
	headLabel := map[string]string{}
	for _, h := range ic.heads {
		d.Heads = append(d.Heads, views.Option{Value: h.ID.String(), Label: h.Code + " " + h.Name})
		headLabel[h.ID.String()] = h.Code
	}
	d.Missing = missingFields(m)
	if len(d.Missing) == 0 {
		res := importer.Parse(sh.Rows, m, ic.resolver(), ic.existing)
		d.Good, d.Bad, d.Skip = len(res.Rows), len(res.Errors), res.Skipped
		d.Total, d.FileTotal = domain.FormatINR(res.Total), domain.FormatINR(res.FileTotal)
		_, d.HasAmount = m.Cols[importer.FAmount]
		d.TotalsMatch = res.Total == res.FileTotal
		for _, e := range res.Errors {
			d.Errors = append(d.Errors, views.ImportRowError{
				Line: e.Line, Code: e.Code, Description: e.Description, Problems: strings.Join(e.Problems, "; "),
			})
		}
		for i, row := range res.Rows {
			if i == 20 {
				break
			}
			d.Sample = append(d.Sample, views.BOQRow{
				Code: row.Code, Description: row.Description, Unit: row.Unit, Qty: row.Qty.String(),
				Rate: domain.FormatINR(row.Rate), Amount: domain.FormatINR(row.Amount), Area: headLabel[row.HeadID],
			})
		}
		if mj, err := json.Marshal(m); err == nil && r.Method == http.MethodGet {
			_ = s.q.SetBOQImportMapping(ctx, dbgen.SetBOQImportMappingParams{ProjectID: pa.Project.ID, ID: id, Mapping: mj})
		}
	}
	respond(w, r, status, views.ImportPreviewPage(viewer(ctx), d), views.ImportPreviewSection(d), "")
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// handleImportCommit re-reads the stored file with the posted mapping and
// inserts the good rows in one transaction. Committing twice is harmless:
// the second attempt finds the import already committed.
func (s *Server) handleImportCommit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "importID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	boqURL := "/projects/" + pa.Project.ID.String() + "/boq"
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := lockedBOQ(ctx, q, pa.Project.ID); err != nil {
			return err
		}
		ic, err := loadImport(ctx, q, pa.Project.ID, id)
		if err != nil {
			return err
		}
		if ic.imp.Status != "uploaded" {
			return errAlreadyDone
		}
		m := ic.mappingFrom(r.PostForm)
		if missing := missingFields(m); len(missing) > 0 {
			return invalid("Choose the column for: " + strings.Join(missing, ", ") + ".")
		}
		res := importer.Parse(ic.sheet(m.Sheet).Rows, m, ic.resolver(), ic.existing)
		if len(res.Rows) == 0 {
			return invalid("No row can be imported. Check the column mapping and the errors listed.")
		}
		params := make([]dbgen.InsertImportedBOQItemsParams, len(res.Rows))
		for i, row := range res.Rows {
			params[i] = dbgen.InsertImportedBOQItemsParams{
				ProjectID: pa.Project.ID, CostHeadID: uuid.MustParse(row.HeadID), Code: row.Code,
				Description: row.Description, Unit: row.Unit, Qty: row.Qty, RatePaise: int64(row.Rate),
				AmountPaise: int64(row.Amount), DsrRef: pgtype.Text{String: row.DSR, Valid: row.DSR != ""},
				Sort: int32(row.Line * 10), SourceImportID: nullUUID(id),
			}
		}
		n, err := q.InsertImportedBOQItems(ctx, params)
		if err != nil {
			return err
		}
		if int(n) != len(params) {
			return fmt.Errorf("import inserted %d of %d rows", n, len(params))
		}
		mj, err := json.Marshal(m)
		if err != nil {
			return err
		}
		if _, err := q.CommitBOQImport(ctx, dbgen.CommitBOQImportParams{
			ProjectID: pa.Project.ID, ID: id, Mapping: mj, RowsImported: int32(len(res.Rows)),
			RowsRejected: int32(len(res.Errors)), TotalPaise: int64(res.Total),
		}); err != nil {
			return err
		}
		// One audit row for the whole import; the items point back to it
		// through source_import_id.
		return audit(r, q, "boq_import", id, "import", nil, map[string]any{
			"file_name": ic.imp.FileName, "rows_imported": len(res.Rows), "rows_rejected": len(res.Errors),
			"total_paise": int64(res.Total), "sha256": ic.imp.FileSha256,
		})
	})
	switch {
	case err == nil, errors.Is(err, errAlreadyDone):
		http.Redirect(w, r, boqURL, http.StatusSeeOther)
	case errors.Is(err, pgx.ErrNoRows):
		s.handleNotFound(w, r)
	default:
		msg, ok := userMessage(err, "Some item numbers were added to the BOQ meanwhile. Check the preview again.", "A cost head was removed meanwhile. Check the preview again.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		s.renderImportPreview(w, r, http.StatusConflict, r.PostForm, msg)
	}
}

var errAlreadyDone = errors.New("already done")

func (s *Server) handleImportCancel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "importID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	if err := s.q.CancelBOQImport(r.Context(), dbgen.CancelBOQImportParams{ProjectID: pa.Project.ID, ID: id}); err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/projects/"+pa.Project.ID.String()+"/boq/import", http.StatusSeeOther)
}

// handleBOQExport downloads the BOQ (or, for template.xlsx, an empty one)
// in the layout the importer reads.
func (s *Server) handleBOQExport(template bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		pa := currentProject(ctx)
		heads, err := s.q.ListCostHeads(ctx, pa.Project.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		code := map[uuid.UUID]string{}
		refs := make([]importer.HeadRef, 0, len(heads))
		for _, h := range heads {
			code[h.ID] = h.Code
			refs = append(refs, importer.HeadRef{Code: h.Code, Name: h.Name})
		}
		var items []importer.ExportItem
		title, name := pa.Project.Name+" · BOQ import template", pa.Project.Code+"-boq-template.xlsx"
		if !template {
			title, name = pa.Project.Name+" · Bill of quantities", pa.Project.Code+"-boq.xlsx"
			rows, err := s.q.ListBOQItems(ctx, pa.Project.ID)
			if err != nil {
				s.serverError(w, r, err)
				return
			}
			for _, it := range rows {
				items = append(items, importer.ExportItem{
					Code: it.Code, Description: it.Description, Unit: it.Unit, CostHead: code[it.CostHeadID],
					DSR: it.DsrRef.String, Qty: it.Qty, Rate: domain.Paise(it.RatePaise), Amount: domain.Paise(it.AmountPaise),
				})
			}
		}
		var buf bytes.Buffer
		if err := importer.WriteBOQ(&buf, title, refs, items); err != nil {
			s.serverError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+safeFileName(name)+`"`)
		_, _ = w.Write(buf.Bytes())
	}
}

// safeFileName keeps letters, digits, dot, dash and underscore.
func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		}
		return '_'
	}, s)
}
