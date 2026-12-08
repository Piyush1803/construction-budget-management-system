package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

const (
	maxAttachment  = 10 << 20 // a phone photo of a bill is 2–5 MB
	maxEntryUpload = maxAttachment + 1<<20
	recentEntries  = 50
)

// Only types a browser shows safely; the type is sniffed, not taken from the upload.
var attachmentExt = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "application/pdf": ".pdf",
}

var costKinds = map[string]string{
	"bill": "Bill", "ra_bill": "RA bill", "expense": "Expense", "wages": "Wages", "cess": "Cess",
}

// errDuplicate rolls back a transaction whose form was already saved.
var errDuplicate = errors.New("already saved")

func (s *Server) newCostForm(kind, date string) views.CostEntryForm {
	return views.CostEntryForm{ClientUUID: uuid.NewString(), Kind: kind, Date: date, GSTRate: "18", TDSRate: "0", Retention: "0"}
}

func (s *Server) renderCosts(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.CostEntries)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	refs, err := loadCostRefs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	commitments, err := s.q.ListCommitments(ctx, dbgen.ListCommitmentsParams{IncludeGst: gstInclusive(pa.Project), ProjectID: pa.Project.ID})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	entries, err := s.q.ListCostEntries(ctx, dbgen.ListCostEntriesParams{ProjectID: pa.Project.ID, MaxRows: recentEntries})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.CostEntries{
		Project: projectItem(pa.Project, pa.Role), CanDelete: canEdit(pa), Basis: basisLabel(pa.Project),
		Form: s.newCostForm("bill", today()), Heads: refs.headOptions(), Items: refs.itemOptions(),
		Areas: areaOptions(refs.areas, -1), Vendors: refs.vendorOptions(),
	}
	for _, c := range commitments {
		if c.Status == domain.CommitCancelled {
			continue
		}
		d.Commitments = append(d.Commitments, views.Option{Value: c.ID.String(), Label: c.RefNo + " · " + c.VendorName})
	}
	for _, e := range entries {
		d.Rows = append(d.Rows, costEntryRow(pa.Project.ID, e))
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.CostsPage(viewer(ctx), d), views.CostsSection(d), "/projects/"+d.Project.ID+"/costs")
}

func costEntryRow(projectID uuid.UUID, e dbgen.ListCostEntriesRow) views.CostEntryRow {
	row := views.CostEntryRow{
		ID: e.ID.String(), Date: e.EntryDate.Format("02 Jan 2006"), Kind: e.Kind, Ref: e.RefNo,
		Vendor: e.VendorName, Head: e.HeadCode + " " + e.HeadName, Item: e.ItemCode, Area: e.AreaName,
		Commitment: e.CommitmentRef, Description: e.Description,
		Taxable: inr(e.TaxablePaise), GST: inr(e.GstPaise), TDS: moneyOrBlank(e.TdsPaise),
		Retention: moneyOrBlank(e.RetentionPaise), Other: moneyOrBlank(e.OtherDeductionsPaise),
		Net: inr(e.NetPayablePaise), Paid: moneyOrBlank(e.PaidPaise), By: e.CreatedByName,
	}
	if e.Kind == "ra_bill" && e.RaBillNo.Valid {
		row.Ref = strings.TrimSpace(fmt.Sprintf("RA %d %s", e.RaBillNo.Int32, e.RefNo))
	}
	if e.AttachmentID.Valid {
		row.AttachmentURL = "/projects/" + projectID.String() + "/attachments/" + e.AttachmentID.UUID.String()
	}
	return row
}

func (s *Server) handleCosts(w http.ResponseWriter, r *http.Request) {
	s.renderCosts(w, r, http.StatusOK, nil)
}

// pctField reads an optional percentage (blank = 0).
func pctField(f string, name string, errs views.FormErrors) decimal.Decimal {
	if f == "" {
		return decimal.Zero
	}
	p, err := domain.ParsePct(f)
	if err != nil {
		errs[name] = "Enter a percentage from 0 to 100."
	}
	return p
}

// rupeeField reads an optional non-negative amount (blank = 0).
func rupeeField(f string, name string, errs views.FormErrors) domain.Paise {
	if f == "" {
		return 0
	}
	p, err := domain.ParseRupees(f)
	if err != nil || p < 0 {
		errs[name] = "Enter an amount in rupees, like 25,000."
		return 0
	}
	return p
}

// parseEntryForm accepts the multipart form (with a bill photo) or a plain one.
func parseEntryForm(w http.ResponseWriter, r *http.Request) error {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "multipart/form-data" {
		if !parseForm(w, r) {
			return errors.New("bad form")
		}
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxEntryUpload)
	return r.ParseMultipartForm(1 << 20)
}

func (s *Server) handleCreateCostEntry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	if err := parseEntryForm(w, r); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.renderCosts(w, r, http.StatusRequestEntityTooLarge, func(d *views.CostEntries) {
				d.Error = "The file is too large: send a photo or PDF up to 10 MB."
			})
			return
		}
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	f := views.CostEntryForm{
		ClientUUID: field(r, "client_uuid"), Kind: field(r, "kind"), RefNo: field(r, "ref_no"), RANo: field(r, "ra_no"),
		Date: field(r, "entry_date"), HeadID: field(r, "head_id"), ItemID: field(r, "item_id"), AreaID: field(r, "area_id"),
		CommitmentID: field(r, "commitment_id"), VendorID: field(r, "vendor_id"), Description: field(r, "description"),
		Taxable: field(r, "taxable"), GSTRate: field(r, "gst_rate"), TDSRate: field(r, "tds_rate"),
		Retention: field(r, "retention_pct"), Other: field(r, "other"), Paid: field(r, "paid"), Errors: views.FormErrors{},
	}
	formState := func(d *views.CostEntries) { d.Form = f }
	refs, err := loadCostRefs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	e := dbgen.CreateCostEntryParams{ProjectID: pa.Project.ID, Kind: f.Kind, RefNo: f.RefNo, Description: f.Description, CreatedBy: nullUUID(u.ID)}
	if e.ClientUuid, err = uuid.Parse(f.ClientUUID); err != nil {
		f.Errors[""] = "The form has expired. Reload the page and try again."
	}
	if _, ok := costKinds[f.Kind]; !ok {
		f.Errors["kind"] = "Choose a type."
	}
	e.EntryDate = formDate(f.Date, "entry_date", f.Errors)
	if len(f.RefNo) > 40 {
		f.Errors["ref_no"] = "Keep the bill number under 40 characters."
	}
	if len(f.Description) > 300 {
		f.Errors["description"] = "Keep the description under 300 characters."
	}
	switch n, err := strconv.Atoi(f.RANo); {
	case f.Kind == "ra_bill" && (err != nil || n < 1 || n > 9999):
		f.Errors["ra_no"] = "Enter the RA bill number: 1 for the first running bill, 2 for the next…"
	case f.Kind == "ra_bill":
		e.RaBillNo = pgtype.Int4{Int32: int32(n), Valid: true}
	case f.RANo != "":
		f.Errors["ra_no"] = "Only an RA bill has an RA number. Leave it empty or choose RA bill."
	}

	// Where the cost goes: an order decides its head, BOQ item and vendor.
	headID, itemID := optionalUUID(r, "head_id", f.Errors), optionalUUID(r, "item_id", f.Errors)
	e.VendorID = optionalUUID(r, "vendor_id", f.Errors)
	e.AreaID = optionalUUID(r, "area_id", f.Errors)
	e.CommitmentID = optionalUUID(r, "commitment_id", f.Errors)
	var order *dbgen.Commitment
	if e.CommitmentID.Valid {
		c, err := s.q.GetCommitment(ctx, dbgen.GetCommitmentParams{ProjectID: pa.Project.ID, ID: e.CommitmentID.UUID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			f.Errors["commitment_id"] = "Choose an order from the list."
		case err != nil:
			s.serverError(w, r, err)
			return
		case c.Status == domain.CommitCancelled:
			f.Errors["commitment_id"] = "This order is cancelled. Reopen it on the Commitments page first."
		default:
			order = &c
		}
	}
	if order != nil {
		switch {
		case !itemID.Valid && order.BoqItemID.Valid:
			itemID = order.BoqItemID
		case itemID.Valid && order.BoqItemID.Valid && itemID.UUID != order.BoqItemID.UUID:
			f.Errors["item_id"] = "Order " + order.RefNo + " is for BOQ item " + refs.itemByID[order.BoqItemID.UUID].Code + "."
		}
		if !itemID.Valid && !headID.Valid {
			headID = nullUUID(order.CostHeadID)
		}
		if !e.VendorID.Valid {
			e.VendorID = nullUUID(order.VendorID)
		} else if e.VendorID.UUID != order.VendorID {
			f.Errors["vendor_id"] = "Order " + order.RefNo + " is with " + refs.vendorMap[order.VendorID].Name + "."
		}
	}
	t := refs.resolveTarget(headID, itemID, f.Errors)
	if order != nil && t.head != uuid.Nil && t.head != order.CostHeadID {
		f.Errors["commitment_id"] = "Order " + order.RefNo + " is booked on " + refs.headLabel(order.CostHeadID) + "."
	}
	e.CostHeadID, e.BoqItemID = t.head, t.item
	if _, ok := refs.vendorMap[e.VendorID.UUID]; e.VendorID.Valid && !ok {
		f.Errors["vendor_id"] = "Choose a vendor from the list."
	}

	// Amounts.
	taxable, err := domain.ParseRupees(f.Taxable)
	if err != nil {
		f.Errors["taxable"] = "Enter the taxable value in rupees, like 23,40,000 (minus for a credit note)."
	}
	e.GstRate = pctField(f.GSTRate, "gst_rate", f.Errors)
	e.TdsRate = pctField(f.TDSRate, "tds_rate", f.Errors)
	retention := pctField(f.Retention, "retention_pct", f.Errors)
	other := rupeeField(f.Other, "other", f.Errors)
	paid := rupeeField(f.Paid, "paid", f.Errors)
	if len(f.Errors) == 0 {
		b, err := domain.ComputeBill(taxable, e.GstRate, e.TdsRate, retention, other)
		switch {
		case err != nil:
			f.Errors["taxable"] = "Check the amounts: " + err.Error() + "."
		case paid > max(b.Net, 0):
			f.Errors["paid"] = "Paid cannot be more than the net payable, " + domain.FormatINR(b.Net) + "."
		default:
			e.TaxablePaise, e.GstPaise, e.TdsPaise = int64(b.Taxable), int64(b.GST), int64(b.TDS)
			e.RetentionPaise, e.OtherDeductionsPaise, e.NetPayablePaise = int64(b.Retention), int64(b.Other), int64(b.Net)
			e.PaidPaise = int64(paid)
		}
	}
	if len(f.Errors) > 0 {
		s.renderCosts(w, r, http.StatusUnprocessableEntity, formState)
		return
	}

	file, msg, err := s.saveAttachment(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if msg != "" {
		f.Errors["attachment"] = msg
		s.renderCosts(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		if file != nil {
			a, err := q.CreateAttachment(ctx, dbgen.CreateAttachmentParams{
				OrgID: pa.Project.OrgID, Path: file.rel, OriginalName: file.name, Mime: file.mime,
				SizeBytes: file.size, Sha256: file.sha, UploadedBy: nullUUID(u.ID),
			})
			if err != nil {
				return err
			}
			e.AttachmentID = nullUUID(a.ID)
		}
		saved, err := q.CreateCostEntry(ctx, e)
		if errors.Is(err, pgx.ErrNoRows) {
			return errDuplicate // the same form was already saved: keep nothing from this one
		}
		if err != nil {
			return err
		}
		return audit(r, q, "cost_entry", saved.ID, "create", nil, saved)
	})
	if err != nil && file != nil {
		_ = os.Remove(file.abs)
	}
	switch {
	case errors.Is(err, errDuplicate):
		s.renderCosts(w, r, http.StatusOK, nil)
	case err != nil:
		msg, ok := userMessage(err, "This entry was already saved.", "Choose a cost head, BOQ item, area and order of this project.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderCosts(w, r, http.StatusUnprocessableEntity, formState)
	default:
		s.renderCosts(w, r, http.StatusOK, func(d *views.CostEntries) {
			// Keep the type and date: bills are often entered in a batch.
			d.Form = s.newCostForm(f.Kind, f.Date)
			d.Saved = fmt.Sprintf("Saved %s %s on %s: net payable %s.", strings.ToLower(costKinds[f.Kind]), f.RefNo,
				refs.headLabel(e.CostHeadID), domain.FormatINR(domain.Paise(e.NetPayablePaise)))
		})
	}
}

func (s *Server) handleDeleteCostEntry(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "entryID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	// The attachment row and file stay: the audit log refers to them.
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		e, err := q.DeleteCostEntry(ctx, dbgen.DeleteCostEntryParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "cost_entry", id, "delete", e, nil)
	})
	afterSectionChange(s, w, r, err, "", s.renderCosts, func(d *views.CostEntries, msg string) { d.Error = msg })
}

// ---- Attachments ----

type storedFile struct {
	rel, abs, name, mime, sha string
	size                      int64
}

// saveAttachment stores the uploaded bill copy, if any. msg is a problem
// with the file to show the user.
func (s *Server) saveAttachment(r *http.Request) (f *storedFile, msg string, err error) {
	if r.MultipartForm == nil {
		return nil, "", nil
	}
	in, hdr, err := r.FormFile("attachment")
	if errors.Is(err, http.ErrMissingFile) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, maxAttachment+1))
	if err != nil {
		return nil, "", err
	}
	switch {
	case len(data) == 0:
		return nil, "", nil
	case len(data) > maxAttachment:
		return nil, "The file is too large: send a photo or PDF up to 10 MB.", nil
	}
	mt, _, _ := mime.ParseMediaType(http.DetectContentType(data))
	ext, ok := attachmentExt[mt]
	if !ok {
		return nil, "Send a photo (JPEG, PNG or WebP) or a PDF.", nil
	}
	sum := sha256.Sum256(data)
	f = &storedFile{
		rel:  time.Now().In(ist).Format("2006/01") + "/" + uuid.NewString() + ext,
		name: truncate(filepath.Base(hdr.Filename), 200), mime: mt, sha: hex.EncodeToString(sum[:]), size: int64(len(data)),
	}
	if f.name == "" || f.name == "." {
		f.name = "bill" + ext
	}
	f.abs = filepath.Join(s.files, filepath.FromSlash(f.rel))
	if err := os.MkdirAll(filepath.Dir(f.abs), 0o750); err != nil {
		return nil, "", err
	}
	out, err := os.OpenFile(f.abs, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return nil, "", err
	}
	if _, err := io.Copy(out, bytes.NewReader(data)); err != nil {
		_ = out.Close()
		_ = os.Remove(f.abs)
		return nil, "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(f.abs)
		return nil, "", err
	}
	return f, "", nil
}

// handleAttachment serves a bill copy to members of the project it belongs to.
func (s *Server) handleAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "attachmentID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	a, err := s.q.GetProjectAttachment(ctx, dbgen.GetProjectAttachmentParams{ID: id, ProjectID: pa.Project.ID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !filepath.IsLocal(filepath.FromSlash(a.Path))) {
		s.handleNotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	file, err := os.Open(filepath.Join(s.files, filepath.FromSlash(a.Path)))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	defer file.Close()
	h := w.Header()
	h.Set("Content-Type", a.Mime)
	h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": a.OriginalName}))
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", a.CreatedAt, file)
}
