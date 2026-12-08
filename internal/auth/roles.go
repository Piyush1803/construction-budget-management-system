package auth

// Role is a user's role on one project (project_members.role).
type Role string

const (
	RoleOwner      Role = "owner"      // owner / director
	RolePM         Role = "pm"         // project manager
	RoleSupervisor Role = "supervisor" // site supervisor
	RoleViewer     Role = "viewer"     // read-only
	// RoleAdmin is not stored on a project: org admins act with it on every
	// project in their org.
	RoleAdmin Role = "admin"
)

// Label is the display name.
func (r Role) Label() string {
	switch r {
	case RoleOwner:
		return "Owner"
	case RolePM:
		return "Project manager"
	case RoleSupervisor:
		return "Site supervisor"
	case RoleViewer:
		return "Viewer"
	case RoleAdmin:
		return "Admin"
	}
	return string(r)
}

// In reports whether r is one of allowed. Admin is always allowed.
func (r Role) In(allowed ...Role) bool {
	if r == RoleAdmin {
		return true
	}
	for _, a := range allowed {
		if r == a {
			return true
		}
	}
	return false
}

// Managers may see members, budgets and every report of a project.
var Managers = []Role{RoleOwner, RolePM}

// Approvers may approve the original budget and budget changes. A PM may
// request a change; the owner (or an org admin) decides it.
var Approvers = []Role{RoleOwner}

// Recorders may record bills, expenses and progress from site. Viewers only read.
var Recorders = []Role{RoleOwner, RolePM, RoleSupervisor}
