package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

const recentAttendance = 60

func newAttendanceForm(date string) views.AttendanceForm {
	return views.AttendanceForm{ClientUUID: uuid.NewString(), Date: date}
}

func (s *Server) renderAttendance(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Attendance)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	li, err := loadLabourInputs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	vendors, err := s.q.ListVendors(ctx, pa.Project.OrgID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows, err := s.q.ListAttendance(ctx, dbgen.ListAttendanceParams{ProjectID: pa.Project.ID, MaxRows: recentAttendance})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Attendance{
		Project: projectItem(pa.Project, pa.Role), CanDelete: canEdit(pa), Form: newAttendanceForm(today()),
		Areas: areaOptions(li.areas, -1),
	}
	for _, t := range li.trades {
		label := t.Name
		if t.NameHi != "" {
			label += " · " + t.NameHi
		}
		d.Trades = append(d.Trades, views.Option{Value: t.ID.String(), Label: label})
	}
	// Items that have a labour activity come first: they are what is planned.
	for _, planned := range []bool{true, false} {
		for _, it := range li.items {
			if it.ActivityCode.Valid == planned {
				d.Items = append(d.Items, views.Option{Value: it.ID.String(), Label: it.Code + " · " + truncate(it.Description, 50)})
			}
		}
	}
	for _, v := range vendors {
		if v.Type == "thekedar" || v.Type == "contractor" {
			d.Thekedars = append(d.Thekedars, views.Option{Value: v.ID.String(), Label: v.Name})
		}
	}
	for _, a := range rows {
		trade := a.TradeName
		if a.TradeNameHi != "" {
			trade += " (" + a.TradeNameHi + ")"
		}
		d.Rows = append(d.Rows, views.AttendanceRow{
			ID: a.ID.String(), Date: a.WorkDate.Format("02 Jan 2006"), Area: a.AreaName, Trade: trade, Item: a.ItemCode,
			Headcount: strconv.Itoa(int(a.Headcount)), Thekedar: a.ThekedarName, By: a.RecordedByName,
		})
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.AttendancePage(viewer(ctx), d), views.AttendanceSection(d), "/projects/"+d.Project.ID+"/attendance")
}

func (s *Server) handleAttendance(w http.ResponseWriter, r *http.Request) {
	s.renderAttendance(w, r, http.StatusOK, nil)
}

func (s *Server) handleCreateAttendance(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	f := views.AttendanceForm{
		ClientUUID: field(r, "client_uuid"), Date: field(r, "work_date"), AreaID: field(r, "area_id"),
		TradeID: field(r, "trade_id"), ItemID: field(r, "item_id"), Headcount: field(r, "headcount"),
		ThekedarID: field(r, "thekedar_id"), Errors: views.FormErrors{},
	}
	formState := func(d *views.Attendance) { d.Form = f }
	li, err := loadLabourInputs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	a := dbgen.CreateAttendanceParams{ProjectID: pa.Project.ID, RecordedBy: nullUUID(u.ID)}
	if a.ClientUuid, err = uuid.Parse(f.ClientUUID); err != nil {
		f.Errors[""] = "The form has expired. Reload the page and try again."
	}
	a.WorkDate = formDate(f.Date, "work_date", f.Errors)
	n, err := strconv.Atoi(f.Headcount)
	if err != nil || n < 1 || n > 2000 {
		f.Errors["headcount"] = "Enter the number of workers, from 1 to 2000."
	}
	a.Headcount = int32(n)
	area := optionalUUID(r, "area_id", f.Errors)
	if _, ok := li.areaName[area.UUID]; !area.Valid || !ok {
		f.Errors["area_id"] = "Choose the area."
	}
	a.AreaID = area.UUID
	trade := optionalUUID(r, "trade_id", f.Errors)
	if _, ok := li.tradeByID[trade.UUID]; !trade.Valid || !ok {
		f.Errors["trade_id"] = "Choose the trade."
	}
	a.TradeID = trade.UUID
	a.BoqItemID = optionalUUID(r, "item_id", f.Errors)
	if _, ok := li.itemByID[a.BoqItemID.UUID]; a.BoqItemID.Valid && !ok {
		f.Errors["item_id"] = "Choose the work from the list."
	}
	a.ThekedarVendorID = optionalUUID(r, "thekedar_id", f.Errors)
	if len(f.Errors) > 0 {
		s.renderAttendance(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		if a.ThekedarVendorID.Valid {
			if _, err := q.GetVendor(ctx, dbgen.GetVendorParams{OrgID: pa.Project.OrgID, ID: a.ThekedarVendorID.UUID}); err != nil {
				return invalid("Choose the thekedar from the list.")
			}
		}
		saved, err := q.CreateAttendance(ctx, a)
		if errors.Is(err, pgx.ErrNoRows) {
			return errDuplicate // the same form was already saved
		}
		if err != nil {
			return err
		}
		return audit(r, q, "attendance", saved.ID, "create", nil, saved)
	})
	switch {
	case errors.Is(err, errDuplicate):
		s.renderAttendance(w, r, http.StatusOK, nil)
	case err != nil:
		msg, ok := userMessage(err, "This attendance was already saved.", "Choose an area and work of this project.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderAttendance(w, r, http.StatusUnprocessableEntity, formState)
	default:
		s.renderAttendance(w, r, http.StatusOK, func(d *views.Attendance) {
			// Keep date and area: a supervisor enters every trade of one floor in a row.
			d.Form = newAttendanceForm(f.Date)
			d.Form.AreaID = f.AreaID
			d.Saved = fmt.Sprintf("Saved %d %s on %s.", n, li.tradeByID[trade.UUID].Name, li.areaName[area.UUID])
		})
	}
}

func (s *Server) handleDeleteAttendance(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "attendanceID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		a, err := q.DeleteAttendance(ctx, dbgen.DeleteAttendanceParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "attendance", id, "delete", a, nil)
	})
	afterSectionChange(s, w, r, err, "", s.renderAttendance, func(d *views.Attendance, msg string) { d.Error = msg })
}
