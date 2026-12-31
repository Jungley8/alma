package app

import "github.com/yetone/alma/desktop-native/internal/api"

type AppStatus string

type AppGroup string

const (
	appNotConnected    AppStatus = "not_connected"
	appConnected       AppStatus = "connected"
	appNeedsSignin     AppStatus = "needs_signin"
	appNeedsPermission AppStatus = "needs_permission"
	appUnavailable     AppStatus = "unavailable"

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
	ConnectedAt  string
	BundleID     string
}

func appStatusFromAPI(status, authState string) AppStatus {
	for _, raw := range []string{status, authState} {
		switch raw {
		case "connected":
			return appConnected
		case "needs_reauth", "reauth_required", "needs_signin":
			return appNeedsSignin
		case "needs_permission":
			return appNeedsPermission
		case "unavailable":
			return appUnavailable
		}
	}
	return appNotConnected
}

func appCardFromAPI(x api.ConnectedApp) AppCard {
	grp := appGroupLocal
	if x.Group == "cloud" {
		grp = appGroupCloud
	}
	st := appStatusFromAPI(x.Status, x.AuthState)
	sub := "Not connected"
	switch st {
	case appConnected:
		if x.Account != "" {
			sub = x.Account
		} else if grp == appGroupLocal {
			sub = "Ready on this Mac"
		} else {
			sub = "Connected"
		}
	case appNeedsSignin:
		sub = "Sign in again"
	case appNeedsPermission:
		sub = "Allow access to read the window"
	case appUnavailable:
		sub = "Available in a later release"
	}
	icon := x.Icon
	if icon == "" {
		icon = x.ID
	}
	return AppCard{
		ID:           x.ID,
		Name:         x.Name,
		Icon:         icon,
		Subtitle:     sub,
		Group:        grp,
		Status:       st,
		TriggerCount: x.Triggers,
		ConnectedAt:  x.ConnectedAt,
		BundleID:     x.BundleID,
	}
}
