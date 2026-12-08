package web

import (
	"net/http"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r.Context())
	var items []views.ProjectItem
	if u.IsAdmin {
		ps, err := s.q.ListProjectsInOrg(r.Context(), u.OrgID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, p := range ps {
			items = append(items, projectItem(p, auth.RoleAdmin))
		}
	} else {
		rows, err := s.q.ListProjectsForMember(r.Context(), u.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, row := range rows {
			items = append(items, projectItem(projectFromListRow(row), auth.Role(row.Role)))
		}
	}
	render(w, r, views.Projects(viewer(r.Context()), items))
}

func (s *Server) handleProject(w http.ResponseWriter, r *http.Request) {
	pa := currentProject(r.Context())
	item := projectItem(pa.Project, pa.Role)
	if err := s.overviewCounts(r, &item); err != nil {
		s.serverError(w, r, err)
		return
	}
	render(w, r, views.ProjectOverview(viewer(r.Context()), item))
}

func (s *Server) handleMembers(w http.ResponseWriter, r *http.Request) {
	pa := currentProject(r.Context())
	rows, err := s.q.ListProjectMembers(r.Context(), pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	members := make([]views.Member, 0, len(rows))
	for _, m := range rows {
		members = append(members, views.Member{Name: m.Name, Email: m.Email, RoleLabel: auth.Role(m.Role).Label()})
	}
	render(w, r, views.ProjectMembers(viewer(r.Context()), projectItem(pa.Project, pa.Role), members))
}

func projectItem(p dbgen.Project, role auth.Role) views.ProjectItem {
	return views.ProjectItem{
		ID: p.ID.String(), Code: p.Code, Name: p.Name, Location: p.Location,
		Status: p.Status, BudgetBasis: p.BudgetBasis,
		RoleLabel: role.Label(), CanManage: role.In(auth.Managers...),
		CanRecord: role.In(auth.Recorders...),
	}
}

func projectFromListRow(r dbgen.ListProjectsForMemberRow) dbgen.Project {
	return dbgen.Project{
		ID: r.ID, OrgID: r.OrgID, Code: r.Code, Name: r.Name, Location: r.Location,
		StartDate: r.StartDate, EndDate: r.EndDate, BudgetBasis: r.BudgetBasis,
		Status: r.Status, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}
