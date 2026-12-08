package web

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

const recentMeasurements = 50

// qtyPct is done/qty as a percentage with one decimal.
func qtyPct(done, qty decimal.Decimal) string {
	if qty.Sign() <= 0 {
		return "—"
	}
	return done.Mul(decimal.NewFromInt(100)).Div(qty).StringFixed(1) + "%"
}

func newMeasurementForm(date string) views.MeasurementForm {
	return views.MeasurementForm{ClientUUID: uuid.NewString(), Date: date}
}

func (s *Server) renderProgress(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Progress)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	refs, err := loadCostRefs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	items, err := s.q.ItemProgress(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	ms, err := s.q.ListMeasurements(ctx, dbgen.ListMeasurementsParams{ProjectID: pa.Project.ID, MaxRows: recentMeasurements})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Progress{
		Project: projectItem(pa.Project, pa.Role), CanDelete: canEdit(pa), Form: newMeasurementForm(today()),
		ItemOpts: refs.itemOptions(), Areas: areaOptions(refs.areas, -1),
	}
	for _, it := range items {
		if it.QtyDone.Sign() == 0 {
			continue
		}
		d.Items = append(d.Items, views.ItemDoneRow{
			Code: it.Code, Description: truncate(it.Description, 60), Unit: it.Unit,
			Qty: qtyString(it.Qty), Done: qtyString(it.QtyDone), Pct: qtyPct(it.QtyDone, it.Qty),
		})
	}
	for _, m := range ms {
		d.Rows = append(d.Rows, views.MeasurementRow{
			ID: m.ID.String(), Date: m.MeasuredOn.Format("02 Jan 2006"), Item: m.ItemCode, Area: m.AreaName,
			Qty: qtyString(m.QtyDone) + " " + m.ItemUnit, Note: m.Note, By: m.RecordedByName,
		})
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.ProgressPage(viewer(ctx), d), views.ProgressSection(d), "/projects/"+d.Project.ID+"/progress")
}

func (s *Server) handleProgress(w http.ResponseWriter, r *http.Request) {
	s.renderProgress(w, r, http.StatusOK, nil)
}

func (s *Server) handleCreateMeasurement(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	f := views.MeasurementForm{
		ClientUUID: field(r, "client_uuid"), ItemID: field(r, "item_id"), AreaID: field(r, "area_id"),
		Date: field(r, "measured_on"), Qty: field(r, "qty"), Note: field(r, "note"), Errors: views.FormErrors{},
	}
	formState := func(d *views.Progress) { d.Form = f }
	refs, err := loadCostRefs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	m := dbgen.CreateMeasurementParams{ProjectID: pa.Project.ID, Note: f.Note, RecordedBy: nullUUID(u.ID)}
	if m.ClientUuid, err = uuid.Parse(f.ClientUUID); err != nil {
		f.Errors[""] = "The form has expired. Reload the page and try again."
	}
	item := optionalUUID(r, "item_id", f.Errors)
	it, ok := refs.itemByID[item.UUID]
	if !item.Valid || !ok {
		f.Errors["item_id"] = "Choose the BOQ item."
	}
	m.BoqItemID = item.UUID
	m.AreaID = optionalUUID(r, "area_id", f.Errors)
	if !m.AreaID.Valid {
		m.AreaID = it.AreaID // the item's own area, if it has one
	}
	m.MeasuredOn = formDate(f.Date, "measured_on", f.Errors)
	if m.QtyDone, err = domain.ParseQty(f.Qty); err != nil || m.QtyDone.Sign() <= 0 {
		f.Errors["qty"] = "Enter the quantity done since the last measurement, like 30 or 12.5."
	}
	if len(f.Note) > 300 {
		f.Errors["note"] = "Keep the note under 300 characters."
	}
	if len(f.Errors) > 0 {
		s.renderProgress(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		saved, err := q.CreateMeasurement(ctx, m)
		if errors.Is(err, pgx.ErrNoRows) {
			return errDuplicate
		}
		if err != nil {
			return err
		}
		return audit(r, q, "progress", saved.ID, "create", nil, saved)
	})
	switch {
	case errors.Is(err, errDuplicate):
		s.renderProgress(w, r, http.StatusOK, nil)
	case err != nil:
		msg, ok := userMessage(err, "This measurement was already saved.", "Choose a BOQ item and area of this project.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderProgress(w, r, http.StatusUnprocessableEntity, formState)
	default:
		s.renderProgress(w, r, http.StatusOK, func(d *views.Progress) {
			d.Form = newMeasurementForm(f.Date)
			d.Saved = "Saved " + qtyString(m.QtyDone) + " " + it.Unit + " on " + it.Code + "."
		})
	}
}

func (s *Server) handleDeleteMeasurement(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "measurementID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		m, err := q.DeleteMeasurement(ctx, dbgen.DeleteMeasurementParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "progress", id, "delete", m, nil)
	})
	afterSectionChange(s, w, r, err, "", s.renderProgress, func(d *views.Progress, msg string) { d.Error = msg })
}
