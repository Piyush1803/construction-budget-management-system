package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// maxAreaDepth: tower/block (0) -> floor (1) -> zone (2).
const maxAreaDepth = 2

const (
	areaInUse   = "This area still has sub-areas or is used by BOQ items or entries. Move or remove them first."
	areaTooDeep = "Areas have three levels (tower → floor → zone): a zone cannot contain another area."
)

// areaTree returns areas in display order with their depths.
func areaTree(areas []dbgen.Area) ([]domain.FlatNode, []domain.TreeNode) {
	nodes := make([]domain.TreeNode, len(areas))
	for i, a := range areas {
		nodes[i] = domain.TreeNode{ID: a.ID.String(), Parent: parentKey(a.ParentID)}
	}
	return domain.FlattenTree(nodes), nodes
}

// areaOptions lists areas as select options, indented by depth. maxDepth
// limits which areas are offered (-1 for all).
func areaOptions(areas []dbgen.Area, maxDepth int) []views.Option {
	flat, _ := areaTree(areas)
	var out []views.Option
	for _, fn := range flat {
		if maxDepth >= 0 && fn.Depth > maxDepth {
			continue
		}
		label := areas[fn.Index].Name
		for range fn.Depth {
			label = "— " + label
		}
		out = append(out, views.Option{Value: areas[fn.Index].ID.String(), Label: label})
	}
	return out
}

func (s *Server) renderAreas(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Areas)) {
	pa := currentProject(r.Context())
	areas, err := s.q.ListAreas(r.Context(), pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Areas{Project: projectItem(pa.Project, pa.Role), CanEdit: canEdit(pa)}
	flat, nodes := areaTree(areas)
	ids, parents := make([]string, len(flat)), make([]string, len(flat))
	for k, fn := range flat {
		ids[k], parents[k] = nodes[fn.Index].ID, nodes[fn.Index].Parent
	}
	first, last := siblingEnds(ids, parents)
	for _, fn := range flat {
		a := areas[fn.Index]
		id := a.ID.String()
		d.Rows = append(d.Rows, views.AreaRow{ID: id, Name: a.Name, Depth: fn.Depth, First: first[id], Last: last[id]})
	}
	d.Parents = areaOptions(areas, maxAreaDepth-1)
	if id := r.URL.Query().Get("edit"); id != "" && r.Method == http.MethodGet {
		for _, a := range areas {
			if a.ID.String() == id {
				d.EditID, d.Edit = id, views.AreaForm{Name: a.Name}
			}
		}
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.AreasPage(viewer(r.Context()), d), views.AreasSection(d), "/projects/"+d.Project.ID+"/areas")
}

func (s *Server) handleAreas(w http.ResponseWriter, r *http.Request) {
	s.renderAreas(w, r, http.StatusOK, nil)
}

func readAreaName(r *http.Request, f *views.AreaForm) {
	f.Name = field(r, "name")
	if f.Name == "" || len(f.Name) > 80 {
		f.Errors["name"] = "Enter a name of up to 80 characters."
	}
}

func (s *Server) handleCreateArea(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	pa := currentProject(r.Context())
	f := views.AreaForm{ParentID: field(r, "parent_id"), Errors: views.FormErrors{}}
	readAreaName(r, &f)
	parent, ok := formUUID(r, "parent_id")
	if !ok {
		f.Errors["parent_id"] = "Choose a parent from the list."
	}
	if len(f.Errors) > 0 {
		s.renderAreas(w, r, http.StatusUnprocessableEntity, func(d *views.Areas) { d.New = f })
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		if parent.Valid {
			areas, err := q.ListAreas(r.Context(), pa.Project.ID)
			if err != nil {
				return err
			}
			flat, nodes := areaTree(areas)
			found := false
			for _, fn := range flat {
				if nodes[fn.Index].ID == parent.UUID.String() {
					found = true
					if fn.Depth >= maxAreaDepth {
						return invalid(areaTooDeep)
					}
				}
			}
			if !found {
				return invalid("That parent area does not exist.")
			}
		}
		a, err := q.CreateArea(r.Context(), dbgen.CreateAreaParams{ProjectID: pa.Project.ID, ParentID: parent, Name: f.Name})
		if err != nil {
			return err
		}
		return audit(r, q, "area", a.ID, "create", nil, a)
	})
	if err != nil {
		msg, ok := userMessage(err, "", areaInUse)
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderAreas(w, r, http.StatusUnprocessableEntity, func(d *views.Areas) { d.New = f })
		return
	}
	s.renderAreas(w, r, http.StatusOK, nil)
}

func (s *Server) handleRenameArea(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "areaID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	f := views.AreaForm{Errors: views.FormErrors{}}
	readAreaName(r, &f)
	editState := func(d *views.Areas) { d.EditID, d.Edit = id.String(), f }
	if len(f.Errors) > 0 {
		s.renderAreas(w, r, http.StatusUnprocessableEntity, editState)
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		before, err := q.GetArea(r.Context(), dbgen.GetAreaParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		after, err := q.RenameArea(r.Context(), dbgen.RenameAreaParams{ProjectID: pa.Project.ID, ID: id, Name: f.Name})
		if err != nil {
			return err
		}
		return audit(r, q, "area", id, "update", before, after)
	})
	if err != nil {
		msg, ok := userMessage(err, "", areaInUse)
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderAreas(w, r, http.StatusUnprocessableEntity, editState)
		return
	}
	s.renderAreas(w, r, http.StatusOK, nil)
}

func (s *Server) handleMoveArea(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "areaID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	up := r.PostFormValue("dir") == "up"
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		areas, err := q.ListAreas(r.Context(), pa.Project.ID)
		if err != nil {
			return err
		}
		var moved *dbgen.Area
		for i := range areas {
			if areas[i].ID == id {
				moved = &areas[i]
			}
		}
		if moved == nil {
			return invalid("That area no longer exists. Reload the page.")
		}
		var ids []string
		for _, a := range areas {
			if a.ParentID == moved.ParentID {
				ids = append(ids, a.ID.String())
			}
		}
		order, changed := domain.MoveSibling(ids, id.String(), up)
		if !changed {
			return nil
		}
		before := *moved
		for i, sid := range order {
			sort := int32((i + 1) * 10)
			if err := q.SetAreaSort(r.Context(), dbgen.SetAreaSortParams{ProjectID: pa.Project.ID, ID: uuid.MustParse(sid), Sort: sort}); err != nil {
				return err
			}
			if sid == id.String() {
				moved.Sort = sort
			}
		}
		return auditMove(r, q, "area", id, up, before, *moved)
	})
	afterSectionChange(s, w, r, err, areaInUse, s.renderAreas, func(d *views.Areas, msg string) { d.Error = msg })
}

func (s *Server) handleDeleteArea(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "areaID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		a, err := q.DeleteArea(r.Context(), dbgen.DeleteAreaParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "area", id, "delete", a, nil)
	})
	afterSectionChange(s, w, r, err, areaInUse, s.renderAreas, func(d *views.Areas, msg string) { d.Error = msg })
}
