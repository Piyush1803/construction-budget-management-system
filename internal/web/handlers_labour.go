package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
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

// labourInputs is everything the labour plan is computed from.
type labourInputs struct {
	trades     []dbgen.Trade
	tradeByID  map[uuid.UUID]dbgen.Trade
	tradeOrder map[string]int // by name
	norms      []dbgen.ListNormsRow
	wages      []dbgen.ListWageRatesRow
	rates      map[uuid.UUID][]domain.WageRate
	items      []dbgen.BoqItem
	itemByID   map[uuid.UUID]dbgen.BoqItem
	areas      []dbgen.Area
	areaName   map[uuid.UUID]string
	splits     map[uuid.UUID][]dbgen.BoqItemArea // by BOQ item
}

func loadLabourInputs(ctx context.Context, q *dbgen.Queries, p dbgen.Project) (labourInputs, error) {
	var li labourInputs
	var err error
	if li.trades, err = q.ListTrades(ctx, p.OrgID); err != nil {
		return li, err
	}
	if li.norms, err = q.ListNorms(ctx, p.OrgID); err != nil {
		return li, err
	}
	if li.wages, err = q.ListWageRates(ctx, p.ID); err != nil {
		return li, err
	}
	if li.items, err = q.ListBOQItems(ctx, p.ID); err != nil {
		return li, err
	}
	if li.areas, err = q.ListAreas(ctx, p.ID); err != nil {
		return li, err
	}
	splits, err := q.ListBOQItemAreas(ctx, p.ID)
	if err != nil {
		return li, err
	}
	li.tradeByID, li.tradeOrder = map[uuid.UUID]dbgen.Trade{}, map[string]int{}
	for i, t := range li.trades {
		li.tradeByID[t.ID] = t
		li.tradeOrder[t.Name] = i
	}
	li.rates = map[uuid.UUID][]domain.WageRate{}
	for _, w := range li.wages {
		li.rates[w.TradeID] = append(li.rates[w.TradeID], domain.WageRate{From: w.EffectiveFrom, Daily: domain.Paise(w.DailyPaise)})
	}
	li.itemByID = map[uuid.UUID]dbgen.BoqItem{}
	for _, it := range li.items {
		li.itemByID[it.ID] = it
	}
	li.areaName = map[uuid.UUID]string{}
	for _, a := range li.areas {
		li.areaName[a.ID] = a.Name
	}
	li.splits = map[uuid.UUID][]dbgen.BoqItemArea{}
	for _, s := range splits {
		li.splits[s.BoqItemID] = append(li.splits[s.BoqItemID], s)
	}
	return li, nil
}

// computedLine is a plan line with database ids.
type computedLine struct {
	area  uuid.NullUUID
	item  uuid.UUID
	trade uuid.UUID
	qty   decimal.Decimal
	md    decimal.Decimal
	cost  int64
}

// plan computes the labour plan from the current inputs, priced at the
// wage rates in force on day.
func (li labourInputs) plan(day time.Time) ([]computedLine, []string) {
	norms := map[string][]domain.Norm{}
	tradeByName := map[string]uuid.UUID{}
	for _, n := range li.norms {
		norms[n.ActivityCode] = append(norms[n.ActivityCode], domain.Norm{Trade: n.TradeName, Unit: n.Unit, PerUnit: n.MandaysPerUnit})
		tradeByName[n.TradeName] = n.TradeID
	}
	wages := map[string]domain.Paise{}
	for id, rs := range li.rates {
		if w, ok := domain.WageOn(rs, day); ok {
			wages[li.tradeByID[id].Name] = w
		}
	}
	items := make([]domain.PlanItem, 0, len(li.items))
	itemByCode := map[string]uuid.UUID{}
	itemOrder := map[string]int{}
	for i, it := range li.items {
		pi := domain.PlanItem{ID: it.Code, Activity: it.ActivityCode.String, Unit: it.Unit, Qty: it.Qty}
		if it.AreaID.Valid {
			pi.Area = it.AreaID.UUID.String()
		}
		for _, s := range li.splits[it.ID] {
			pi.Splits = append(pi.Splits, domain.AreaQty{Area: s.AreaID.String(), Qty: s.Qty})
		}
		items = append(items, pi)
		itemByCode[it.Code] = it.ID
		itemOrder[it.Code] = i
	}
	lines, issues := domain.BuildLabourPlan(items, norms, wages)
	domain.SortPlanLines(lines, itemOrder, li.tradeOrder)
	out := make([]computedLine, 0, len(lines))
	for _, l := range lines {
		c := computedLine{item: itemByCode[l.Item], trade: tradeByName[l.Trade], qty: l.Qty, md: l.Mandays, cost: int64(l.Cost)}
		if l.Area != "" {
			if id, err := uuid.Parse(l.Area); err == nil {
				c.area = nullUUID(id)
			}
		}
		out = append(out, c)
	}
	msgs := make([]string, 0, len(issues))
	for _, is := range issues {
		msgs = append(msgs, is.Item+": "+is.Message+".")
	}
	return out, msgs
}

func lineKey(area uuid.NullUUID, item, trade uuid.UUID, qty, md decimal.Decimal, cost int64) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%d", parentKey(area), item, trade, qty.String(), md.String(), cost)
}

// planStatus describes the stored plan and whether the inputs have moved
// on since it was generated.
func planStatus(stored []dbgen.LabourPlanLine, computed []computedLine, issues []string, users map[uuid.UUID]string) views.PlanStatus {
	st := views.PlanStatus{Lines: len(stored), Issues: issues}
	if len(stored) == 0 {
		return st
	}
	var at time.Time
	var by uuid.NullUUID
	a := make([]string, 0, len(stored))
	for _, l := range stored {
		a = append(a, lineKey(l.AreaID, l.BoqItemID, l.TradeID, l.PlannedQty, l.PlannedMandays, l.PlannedCostPaise))
		if l.GeneratedAt.After(at) {
			at, by = l.GeneratedAt, l.GeneratedBy
		}
	}
	b := make([]string, 0, len(computed))
	for _, l := range computed {
		b = append(b, lineKey(l.area, l.item, l.trade, l.qty, l.md, l.cost))
	}
	sort.Strings(a)
	sort.Strings(b)
	st.Stale = strings.Join(a, "\n") != strings.Join(b, "\n")
	st.Info = fmt.Sprintf("Plan generated on %s", at.In(ist).Format("02 Jan 2006, 15:04"))
	if name := users[by.UUID]; by.Valid && name != "" {
		st.Info += " by " + name
	}
	st.Info += fmt.Sprintf(": %d lines.", len(stored))
	return st
}

func (s *Server) userNames(ctx context.Context, orgID uuid.UUID) (map[uuid.UUID]string, error) {
	us, err := s.q.ListOrgUsers(ctx, orgID)
	if err != nil {
		return nil, err
	}
	m := map[uuid.UUID]string{}
	for _, u := range us {
		m[u.ID] = u.Name
	}
	return m, nil
}

// ---- Labour setup ----

func (s *Server) renderLabourSetup(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.LabourSetup)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	li, err := loadLabourInputs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	stored, err := s.q.ListPlanLines(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	users, err := s.userNames(ctx, pa.Project.OrgID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	now := time.Now().In(ist)
	computed, issues := li.plan(now)
	d := views.LabourSetup{
		Project:   projectItem(pa.Project, pa.Role),
		Plan:      planStatus(stored, computed, issues, users),
		WageForm:  views.WageForm{From: today()},
		TradeForm: views.TradeForm{Skill: "skilled"},
	}
	for _, t := range li.trades {
		d.Trades = append(d.Trades, views.TradeRow{ID: t.ID.String(), Name: t.Name, NameHi: t.NameHi, Skill: t.Skill})
		d.TradeOpts = append(d.TradeOpts, views.Option{Value: t.ID.String(), Label: t.Name})
	}
	// The current rate of a trade is its latest one that has started.
	current := map[uuid.UUID]dbgen.ListWageRatesRow{}
	for _, wr := range li.wages {
		if c, ok := current[wr.TradeID]; !wr.EffectiveFrom.After(now) && (!ok || wr.EffectiveFrom.After(c.EffectiveFrom)) {
			current[wr.TradeID] = wr
		}
	}
	for _, wr := range li.wages {
		d.Wages = append(d.Wages, views.WageRow{
			ID: wr.ID.String(), Trade: wr.TradeName, Daily: inr(wr.DailyPaise), From: wr.EffectiveFrom.Format("02 Jan 2006"),
			Current: current[wr.TradeID].ID == wr.ID,
		})
	}
	activities := map[string]string{}
	for _, n := range li.norms {
		d.Norms = append(d.Norms, views.NormRow{
			ID: n.ID.String(), Activity: n.ActivityCode, Description: n.Description, Unit: n.Unit, Trade: n.TradeName,
			PerUnit: n.MandaysPerUnit.String(), Source: n.Source,
		})
		if _, ok := activities[n.ActivityCode]; !ok {
			activities[n.ActivityCode] = n.ActivityCode + " · " + truncate(n.Description, 40) + " (" + n.Unit + ")"
			d.ActivityOpts = append(d.ActivityOpts, views.Option{Value: n.ActivityCode, Label: activities[n.ActivityCode]})
		}
	}
	for _, it := range li.items {
		row := views.ActivityRow{
			ItemID: it.ID.String(), Code: it.Code, Description: truncate(it.Description, 60), Unit: it.Unit,
			Qty: qtyString(it.Qty), Activity: it.ActivityCode.String, CanSplit: !it.AreaID.Valid,
		}
		if it.AreaID.Valid {
			row.Area = li.areaName[it.AreaID.UUID]
		}
		var parts []string
		for _, sp := range li.splits[it.ID] {
			parts = append(parts, li.areaName[sp.AreaID]+": "+qtyString(sp.Qty))
		}
		row.Splits = strings.Join(parts, " · ")
		d.Items = append(d.Items, row)
	}
	if id, err := uuid.Parse(r.URL.Query().Get("split")); err == nil && r.Method == http.MethodGet {
		if it, ok := li.itemByID[id]; ok && !it.AreaID.Valid {
			d.SplitItem, d.SplitLabel = it.ID.String(), it.Code+" ("+qtyString(it.Qty)+" "+it.Unit+")"
			d.Splits = splitFields(li, it.ID, nil)
		}
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.LabourSetupPage(viewer(ctx), d), views.LabourSetupSection(d), "/projects/"+d.Project.ID+"/labour/setup")
}

// splitFields lists every area with the item's quantity there (or the
// posted values when re-showing a form with errors).
func splitFields(li labourInputs, item uuid.UUID, posted map[string]string) []views.SplitField {
	have := map[uuid.UUID]string{}
	for _, sp := range li.splits[item] {
		have[sp.AreaID] = qtyString(sp.Qty)
	}
	var out []views.SplitField
	for _, o := range areaOptions(li.areas, -1) {
		id, _ := uuid.Parse(o.Value)
		f := views.SplitField{AreaID: o.Value, Area: o.Label, Qty: have[id]}
		if posted != nil {
			f.Qty = posted[o.Value]
		}
		out = append(out, f)
	}
	return out
}

func (s *Server) handleLabourSetup(w http.ResponseWriter, r *http.Request) {
	s.renderLabourSetup(w, r, http.StatusOK, nil)
}

func (s *Server) labourSetupDone(w http.ResponseWriter, r *http.Request, err error, saved string) {
	if err == nil {
		s.renderLabourSetup(w, r, http.StatusOK, func(d *views.LabourSetup) { d.Saved = saved })
		return
	}
	msg, ok := userMessage(err, "That already exists.", "It is still in use, or belongs to another project.")
	if !ok {
		s.serverError(w, r, err)
		return
	}
	s.renderLabourSetup(w, r, http.StatusConflict, func(d *views.LabourSetup) { d.Error = msg })
}

// handleLoadLabourDefaults adds the default trades and norms that are
// missing; it never changes ones already there.
func (s *Server) handleLoadLabourDefaults(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	trades, norms := domain.DefaultLabourLibrary()
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		for _, t := range trades {
			if _, err := q.AddTrade(ctx, dbgen.AddTradeParams{OrgID: pa.Project.OrgID, Name: t.Name, NameHi: t.NameHi, Skill: t.Skill}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		all, err := q.ListTrades(ctx, pa.Project.OrgID)
		if err != nil {
			return err
		}
		byName := map[string]uuid.UUID{}
		for _, t := range all {
			byName[t.Name] = t.ID
		}
		for _, n := range norms {
			if err := q.AddNormIfMissing(ctx, dbgen.AddNormIfMissingParams{
				OrgID: pa.Project.OrgID, ActivityCode: n.Activity, Description: n.Description, Unit: n.Unit,
				TradeID: byName[n.Trade], MandaysPerUnit: n.PerUnit, Source: n.Source,
			}); err != nil {
				return err
			}
		}
		return audit(r, q, "labour_library", pa.Project.OrgID, "create", nil, map[string]any{"trades": len(trades), "norms": len(norms), "defaults": true})
	})
	s.labourSetupDone(w, r, err, "Default trades and norms loaded. They are illustrative: check them before relying on them.")
}

func (s *Server) handleCreateTrade(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	f := views.TradeForm{Name: field(r, "name"), NameHi: field(r, "name_hi"), Skill: field(r, "skill"), Errors: views.FormErrors{}}
	if f.Name == "" || len(f.Name) > 60 {
		f.Errors["name"] = "Enter the trade's name (up to 60 characters)."
	}
	if len(f.NameHi) > 180 {
		f.Errors["name_hi"] = "Keep the Hindi name short."
	}
	if f.Skill != "skilled" && f.Skill != "semi" && f.Skill != "unskilled" {
		f.Errors["skill"] = "Choose a skill level."
	}
	if len(f.Errors) == 0 {
		err := s.inTx(ctx, func(q *dbgen.Queries) error {
			t, err := q.AddTrade(ctx, dbgen.AddTradeParams{OrgID: pa.Project.OrgID, Name: f.Name, NameHi: f.NameHi, Skill: f.Skill})
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid("A trade with this name already exists.")
			}
			if err != nil {
				return err
			}
			return audit(r, q, "trade", t.ID, "create", nil, t)
		})
		if err == nil {
			s.renderLabourSetup(w, r, http.StatusOK, func(d *views.LabourSetup) { d.Saved = "Trade " + f.Name + " added." })
			return
		}
		msg, ok := userMessage(err, "A trade with this name already exists.", "")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
	}
	s.renderLabourSetup(w, r, http.StatusUnprocessableEntity, func(d *views.LabourSetup) { d.TradeForm = f })
}

func (s *Server) handleSaveNorm(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	f := views.NormForm{
		Activity: strings.ToUpper(field(r, "activity")), Description: field(r, "description"), Unit: field(r, "unit"),
		TradeID: field(r, "trade_id"), PerUnit: field(r, "per_unit"), Source: field(r, "source"), Errors: views.FormErrors{},
	}
	if f.Activity == "" || len(f.Activity) > 20 || strings.ContainsAny(f.Activity, " \t") {
		f.Errors["activity"] = "Enter a short code without spaces, like BRICK."
	}
	if f.Description == "" || len(f.Description) > 200 {
		f.Errors["description"] = "Describe the activity (up to 200 characters)."
	}
	if f.Unit == "" || len(f.Unit) > 12 {
		f.Errors["unit"] = "Enter the unit, like cum or sqm."
	}
	if f.Source == "" || len(f.Source) > 200 {
		f.Errors["source"] = "Say where the constant comes from, e.g. DAR 2023 item 6.1, or your own records."
	}
	trade := optionalUUID(r, "trade_id", f.Errors)
	if !trade.Valid {
		f.Errors["trade_id"] = "Choose the trade."
	}
	per, err := decimal.NewFromString(f.PerUnit)
	if err != nil || per.Sign() < 0 || per.GreaterThanOrEqual(decimal.NewFromInt(10000)) || per.Exponent() < -4 {
		f.Errors["per_unit"] = "Enter man-days per unit with up to 4 decimals, like 0.70."
	}
	if len(f.Errors) == 0 {
		err = s.inTx(ctx, func(q *dbgen.Queries) error {
			if _, err := q.GetTrade(ctx, dbgen.GetTradeParams{OrgID: pa.Project.OrgID, ID: trade.UUID}); err != nil {
				return err
			}
			// All norms of an activity must use one unit.
			norms, err := q.ListNorms(ctx, pa.Project.OrgID)
			if err != nil {
				return err
			}
			for _, n := range norms {
				if n.ActivityCode == f.Activity && n.TradeID != trade.UUID && !strings.EqualFold(n.Unit, f.Unit) {
					return invalid(fmt.Sprintf("Activity %s is measured in %s; use the same unit for every trade.", f.Activity, n.Unit))
				}
			}
			n, err := q.UpsertNorm(ctx, dbgen.UpsertNormParams{
				OrgID: pa.Project.OrgID, ActivityCode: f.Activity, Description: f.Description, Unit: f.Unit,
				TradeID: trade.UUID, MandaysPerUnit: per, Source: f.Source,
			})
			if err != nil {
				return err
			}
			return audit(r, q, "labour_norm", n.ID, "update", nil, n)
		})
		if err == nil {
			s.renderLabourSetup(w, r, http.StatusOK, func(d *views.LabourSetup) { d.Saved = "Norm " + f.Activity + " saved." })
			return
		}
		msg, ok := userMessage(err, "", "Choose a trade from the list.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
	}
	s.renderLabourSetup(w, r, http.StatusUnprocessableEntity, func(d *views.LabourSetup) { d.NormForm = f })
}

func (s *Server) handleDeleteNorm(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "normID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		n, err := q.DeleteNorm(ctx, dbgen.DeleteNormParams{OrgID: pa.Project.OrgID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "labour_norm", id, "delete", n, nil)
	})
	s.labourSetupDone(w, r, err, "Norm deleted.")
}

func (s *Server) handleCreateWage(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	f := views.WageForm{TradeID: field(r, "trade_id"), Daily: field(r, "daily"), From: field(r, "effective_from"), Errors: views.FormErrors{}}
	trade := optionalUUID(r, "trade_id", f.Errors)
	if !trade.Valid {
		f.Errors["trade_id"] = "Choose the trade."
	}
	daily, err := domain.ParseRupees(f.Daily)
	if err != nil || daily <= 0 || daily > 10000000 {
		f.Errors["daily"] = "Enter the daily wage in rupees, like 1,000."
	}
	from, err := time.Parse(time.DateOnly, f.From)
	if err != nil || from.Year() < 2000 || from.Year() > 2100 {
		f.Errors["effective_from"] = "Enter the date the rate starts, like 2026-10-01."
	}
	if len(f.Errors) == 0 {
		err = s.inTx(ctx, func(q *dbgen.Queries) error {
			t, err := q.GetTrade(ctx, dbgen.GetTradeParams{OrgID: pa.Project.OrgID, ID: trade.UUID})
			if err != nil {
				return err
			}
			wr, err := q.CreateWageRate(ctx, dbgen.CreateWageRateParams{ProjectID: pa.Project.ID, TradeID: t.ID, DailyPaise: int64(daily), EffectiveFrom: from})
			if err != nil {
				return err
			}
			return audit(r, q, "wage_rate", wr.ID, "create", nil, wr)
		})
		if err == nil {
			s.renderLabourSetup(w, r, http.StatusOK, func(d *views.LabourSetup) { d.Saved = "Wage rate added." })
			return
		}
		msg, ok := userMessage(err, "This trade already has a rate starting on that date. Delete it first to change it.", "Choose a trade from the list.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
	}
	s.renderLabourSetup(w, r, http.StatusUnprocessableEntity, func(d *views.LabourSetup) { d.WageForm = f })
}

func (s *Server) handleDeleteWage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "wageID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		wr, err := q.DeleteWageRate(ctx, dbgen.DeleteWageRateParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "wage_rate", id, "delete", wr, nil)
	})
	s.labourSetupDone(w, r, err, "Wage rate deleted.")
}

func (s *Server) handleSetItemActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "itemID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	act := field(r, "activity")
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if act != "" {
			norms, err := q.ListNorms(ctx, pa.Project.OrgID)
			if err != nil {
				return err
			}
			found := false
			for _, n := range norms {
				found = found || n.ActivityCode == act
			}
			if !found {
				return invalid("Choose an activity from the list.")
			}
		}
		before, err := q.GetBOQItem(ctx, dbgen.GetBOQItemParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		after, err := q.SetBOQItemActivity(ctx, dbgen.SetBOQItemActivityParams{
			ActivityCode: pgtype.Text{String: act, Valid: act != ""}, ProjectID: pa.Project.ID, ID: id,
		})
		if err != nil {
			return err
		}
		return audit(r, q, "boq_item", id, "update", map[string]any{"activity_code": before.ActivityCode.String}, map[string]any{"activity_code": after.ActivityCode.String})
	})
	s.labourSetupDone(w, r, err, "Activity saved. Generate the plan again to use it.")
}

func (s *Server) handleSetItemAreas(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "itemID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	li, err := loadLabourInputs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	it, ok := li.itemByID[id]
	if !ok || it.AreaID.Valid {
		s.handleNotFound(w, r)
		return
	}
	errs := views.FormErrors{}
	posted := map[string]string{}
	type part struct {
		area uuid.UUID
		qty  decimal.Decimal
	}
	var parts []part
	var sum decimal.Decimal
	for _, a := range li.areas {
		v := field(r, "area_"+a.ID.String())
		posted[a.ID.String()] = v
		if v == "" || v == "0" {
			continue
		}
		q, err := domain.ParseQty(v)
		if err != nil {
			errs[""] = "Enter quantities like 130 or 12.5 (up to 3 decimals)."
			continue
		}
		if q.Sign() > 0 {
			parts = append(parts, part{a.ID, q})
			sum = sum.Add(q)
		}
	}
	if sum.GreaterThan(it.Qty) {
		errs[""] = fmt.Sprintf("The areas add up to %s %s, more than the BOQ quantity %s.", sum, it.Unit, qtyString(it.Qty))
	}
	if len(errs) > 0 {
		s.renderLabourSetup(w, r, http.StatusUnprocessableEntity, func(d *views.LabourSetup) {
			d.SplitItem, d.SplitLabel = it.ID.String(), it.Code+" ("+qtyString(it.Qty)+" "+it.Unit+")"
			d.Splits, d.SplitErrors = splitFields(li, it.ID, posted), errs
		})
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := q.ClearBOQItemAreas(ctx, dbgen.ClearBOQItemAreasParams{ProjectID: pa.Project.ID, BoqItemID: id}); err != nil {
			return err
		}
		after := map[string]string{}
		for _, p := range parts {
			if err := q.AddBOQItemArea(ctx, dbgen.AddBOQItemAreaParams{ProjectID: pa.Project.ID, BoqItemID: id, AreaID: p.area, Qty: p.qty}); err != nil {
				return err
			}
			after[li.areaName[p.area]] = p.qty.String()
		}
		return audit(r, q, "boq_item", id, "update", nil, map[string]any{"quantity_by_area": after})
	})
	s.labourSetupDone(w, r, err, "Quantities by area saved for "+it.Code+". Generate the plan again to use them.")
}

// handleGeneratePlan replaces the project's labour plan with one computed
// from the current inputs and today's wage rates.
func (s *Server) handleGeneratePlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	var n int
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := q.LockProject(ctx, pa.Project.ID); err != nil {
			return err
		}
		li, err := loadLabourInputs(ctx, q, pa.Project)
		if err != nil {
			return err
		}
		lines, issues := li.plan(time.Now().In(ist))
		if len(lines) == 0 {
			return invalid("Nothing to plan: give BOQ items a labour activity first.")
		}
		if err := q.ClearPlanLines(ctx, pa.Project.ID); err != nil {
			return err
		}
		rows := make([]dbgen.InsertPlanLinesParams, 0, len(lines))
		var md decimal.Decimal
		var cost int64
		for _, l := range lines {
			rows = append(rows, dbgen.InsertPlanLinesParams{
				ProjectID: pa.Project.ID, AreaID: l.area, BoqItemID: l.item, TradeID: l.trade, PlannedQty: l.qty,
				PlannedMandays: l.md, PlannedCostPaise: l.cost, GeneratedBy: nullUUID(u.ID),
			})
			md, cost = md.Add(l.md), cost+l.cost
		}
		if _, err := q.InsertPlanLines(ctx, rows); err != nil {
			return err
		}
		n = len(lines)
		return audit(r, q, "labour_plan", pa.Project.ID, "create", nil, map[string]any{
			"lines": n, "planned_mandays": md.String(), "planned_cost_paise": cost, "issues": issues,
		})
	})
	s.labourSetupDone(w, r, err, fmt.Sprintf("Labour plan generated: %d lines.", n))
}

// ---- Planned vs actual ----

type labourKey struct {
	area  uuid.NullUUID
	item  uuid.NullUUID
	trade uuid.UUID
}

type labourAgg struct {
	plannedQty, planned, actual decimal.Decimal
	plannedCost                 int64
	hasPlan                     bool
	days                        []domain.Headcount
	done, earned                decimal.Decimal // set when hasPlan
}

// aggregateLabour sums the stored plan and the attendance by area × item ×
// trade, and works out the plan for the work done. The labour report and
// the labour-overrun alert both use it.
func aggregateLabour(stored []dbgen.LabourPlanLine, att []dbgen.AttendanceByDayRow, prog []dbgen.ProgressByItemAreaRow) map[labourKey]*labourAgg {
	agg := map[labourKey]*labourAgg{}
	get := func(k labourKey) *labourAgg {
		if agg[k] == nil {
			agg[k] = &labourAgg{}
		}
		return agg[k]
	}
	for _, l := range stored {
		a := get(labourKey{l.AreaID, nullUUID(l.BoqItemID), l.TradeID})
		a.hasPlan = true
		a.plannedQty, a.planned = a.plannedQty.Add(l.PlannedQty), a.planned.Add(l.PlannedMandays)
		a.plannedCost += l.PlannedCostPaise
	}
	for _, x := range att {
		a := get(labourKey{nullUUID(x.AreaID), x.BoqItemID, x.TradeID})
		a.actual = a.actual.Add(decimal.NewFromInt(x.Headcount))
		a.days = append(a.days, domain.Headcount{Day: x.WorkDate, Count: x.Headcount})
	}
	type itemArea struct{ item, area uuid.NullUUID }
	done := map[itemArea]decimal.Decimal{}
	for _, p := range prog {
		done[itemArea{nullUUID(p.BoqItemID), p.AreaID}] = p.QtyDone
	}
	for k, a := range agg {
		if a.hasPlan {
			a.done = done[itemArea{k.item, k.area}]
			a.earned = domain.EarnedMandays(a.planned, a.plannedQty, a.done)
		}
	}
	return agg
}

func (s *Server) handleLabour(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	li, err := loadLabourInputs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	stored, err := s.q.ListPlanLines(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	att, err := s.q.AttendanceByDay(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	prog, err := s.q.ProgressByItemArea(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	users, err := s.userNames(ctx, pa.Project.OrgID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	computed, issues := li.plan(time.Now().In(ist))
	d := views.Labour{Project: projectItem(pa.Project, pa.Role), ShowMoney: canEdit(pa), Plan: planStatus(stored, computed, issues, users)}

	agg := aggregateLabour(stored, att, prog)

	// Areas in tree order, then "Area not set".
	areaOrder := map[uuid.NullUUID]int{}
	for i, o := range areaOptions(li.areas, -1) {
		id, _ := uuid.Parse(o.Value)
		areaOrder[nullUUID(id)] = i
	}
	areaOrder[uuid.NullUUID{}] = len(areaOrder) + 1
	itemOrder := map[uuid.NullUUID]int{{}: len(li.items) + 1}
	for i, it := range li.items {
		itemOrder[nullUUID(it.ID)] = i
	}
	keys := make([]labourKey, 0, len(agg))
	for k := range agg {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if areaOrder[a.area] != areaOrder[b.area] {
			return areaOrder[a.area] < areaOrder[b.area]
		}
		if itemOrder[a.item] != itemOrder[b.item] {
			return itemOrder[a.item] < itemOrder[b.item]
		}
		return li.tradeOrder[li.tradeByID[a.trade].Name] < li.tradeOrder[li.tradeByID[b.trade].Name]
	})

	type sums struct {
		planned, earned, actual             decimal.Decimal
		plannedCost, earnedCost, actualCost int64
	}
	add := func(t *sums, o sums) {
		t.planned, t.earned, t.actual = t.planned.Add(o.planned), t.earned.Add(o.earned), t.actual.Add(o.actual)
		t.plannedCost, t.earnedCost, t.actualCost = t.plannedCost+o.plannedCost, t.earnedCost+o.earnedCost, t.actualCost+o.actualCost
	}
	totalRow := func(t sums) views.LabourRow {
		return views.LabourRow{
			Planned: t.planned.String(), Earned: t.earned.String(), Actual: t.actual.String(),
			Over: domain.PercentOver(t.actual, t.earned), OverBad: overBad(t.actual, t.earned),
			PlannedCost: inr(t.plannedCost), EarnedCost: inr(t.earnedCost), ActualCost: inr(t.actualCost),
		}
	}
	var project sums
	var unpriced int64
	var cur *views.LabourArea
	var curSums sums
	flush := func() {
		if cur != nil {
			cur.Total = totalRow(curSums)
			d.Areas = append(d.Areas, *cur)
		}
	}
	for i, k := range keys {
		if i == 0 || k.area != keys[i-1].area {
			flush()
			name := "Area not set"
			if k.area.Valid {
				name = li.areaName[k.area.UUID]
			}
			cur, curSums = &views.LabourArea{Area: name}, sums{}
		}
		a := agg[k]
		cost, un := domain.LabourCost(a.days, li.rates[k.trade])
		unpriced += un
		row := views.LabourRow{Trade: li.tradeByID[k.trade].Name, Actual: a.actual.String(), ActualCost: inr(int64(cost)), Over: "—"}
		row.Item = "General (no BOQ item)"
		if k.item.Valid {
			it := li.itemByID[k.item.UUID]
			row.Item = it.Code + " " + truncate(it.Description, 40)
		}
		rs := sums{actual: a.actual, actualCost: int64(cost)}
		if a.hasPlan {
			dn, earned := a.done, a.earned
			earnedCost := int64(0)
			if a.planned.Sign() > 0 {
				earnedCost = decimal.NewFromInt(a.plannedCost).Mul(earned).Div(a.planned).Round(0).IntPart()
			}
			row.PlannedQty, row.Done, row.DonePct = qtyString(a.plannedQty), qtyString(dn), qtyPct(dn, a.plannedQty)
			row.Planned, row.Earned, row.PlannedCost, row.EarnedCost = a.planned.String(), earned.String(), inr(a.plannedCost), inr(earnedCost)
			row.Over, row.OverBad = domain.PercentOver(a.actual, earned), overBad(a.actual, earned)
			rs.planned, rs.earned, rs.plannedCost, rs.earnedCost = a.planned, earned, a.plannedCost, earnedCost
		}
		cur.Rows = append(cur.Rows, row)
		add(&curSums, rs)
		add(&project, rs)
	}
	flush()
	d.Total = totalRow(project)
	if unpriced > 0 {
		d.Unpriced = fmt.Sprintf("%d man-days fall on days with no wage rate for their trade, so they are not priced. Add the rates on Labour setup.", unpriced)
	}
	render(w, r, views.LabourPage(viewer(ctx), d))
}

// overBad is the labour-overrun rule (§2.3 rule 5): actual man-days more
// than 10% above the plan for the work done.
func overBad(actual, earned decimal.Decimal) bool {
	return earned.Sign() > 0 && actual.GreaterThan(earned.Mul(decimal.RequireFromString("1.1")))
}
