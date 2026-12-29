package app

type AppStatus string

type AppGroup string

const (
	appNotConnected    AppStatus = "not_connected"
	appConnected       AppStatus = "connected"
	appNeedsSignin     AppStatus = "needs_signin"
	appNeedsPermission AppStatus = "needs_permission"

	appGroupLocal AppGroup = "local"
	appGroupCloud AppGroup = "cloud"
)

type AppCard struct {
	ID           string
	Name         string
	Icon         string
	Subtitle     string
	Group        AppGroup
	Status       AppStatus
	TriggerCount int
}

type appsSource interface {
	Cards() []AppCard
}

type appsMock struct{}

func appsMockSource() appsSource {
	return appsMock{}
}

func (appsMock) Cards() []AppCard {
	return []AppCard{
		{ID: "editor", Name: "Editor", Icon: "editor", Subtitle: "No window paired", Group: appGroupLocal, Status: appConnected, TriggerCount: 0},
		{ID: "terminal", Name: "Terminal", Icon: "terminal", Subtitle: "Allow access to read the window", Group: appGroupLocal, Status: appNeedsPermission, TriggerCount: 1},
		{ID: "notes", Name: "Notes", Icon: "notes", Subtitle: "Not connected", Group: appGroupLocal, Status: appNotConnected, TriggerCount: 0},
		{ID: "github", Name: "GitHub", Icon: "github", Subtitle: "octarq", Group: appGroupCloud, Status: appConnected, TriggerCount: 3},
		{ID: "linear", Name: "Linear", Icon: "linear", Subtitle: "Sign in to read your issues", Group: appGroupCloud, Status: appNeedsSignin, TriggerCount: 2},
		{ID: "slack", Name: "Slack", Icon: "slack", Subtitle: "Not connected", Group: appGroupCloud, Status: appNotConnected, TriggerCount: 0},
	}
}
