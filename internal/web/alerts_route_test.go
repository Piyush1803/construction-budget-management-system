package web

import (
	"testing"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
)

func TestAlertRoute(t *testing.T) {
	for _, tc := range []struct {
		role         auth.Role
		rule, level  string
		inapp, email bool
	}{
		{auth.RolePM, domain.RuleConsumption, domain.LevelWarn, true, true},
		{auth.RoleOwner, domain.RuleConsumption, domain.LevelHigh, false, false},
		{auth.RoleOwner, domain.RuleConsumption, domain.LevelCritical, true, true},
		{auth.RoleOwner, domain.RuleForecastOverrun, domain.LevelHigh, true, true},
		{auth.RoleSupervisor, domain.RuleLabourOverrun, domain.LevelWarn, true, false},
		{auth.RoleSupervisor, domain.RuleForecastOverrun, domain.LevelCritical, false, false},
		{auth.RoleViewer, domain.RuleForecastOverrun, domain.LevelCritical, false, false},
	} {
		inapp, email := alertRoute(tc.role, tc.rule, tc.level)
		if inapp != tc.inapp || email != tc.email {
			t.Errorf("alertRoute(%s, %s, %s) = %v, %v; want %v, %v", tc.role, tc.rule, tc.level, inapp, email, tc.inapp, tc.email)
		}
	}
}
