package views

// Alerts is the alert centre of one project.
type Alerts struct {
	Project     ProjectItem
	Open        []AlertRow // open and acknowledged
	Resolved    []AlertRow // resolved in the last 30 days
	CanAck      bool
	EmailAlerts bool // the viewer's own setting
	Saved       string
	Error       string
}

// AlertRow is one alert with its explanation.
type AlertRow struct {
	ID, Level, Rule, Title, Why string
	Link                        string // the page with the figures
	Status, When                string
}

func (d Alerts) url(suffix string) string {
	return "/projects/" + d.Project.ID + "/alerts" + suffix
}

func levelClass(level string) string {
	switch level {
	case "critical":
		return "bg-red-700 text-white"
	case "high":
		return "bg-orange-100 text-orange-900"
	}
	return "bg-amber-50 text-amber-900"
}
