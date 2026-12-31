package app

import (
	"testing"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestAppsStatusMappingAndIcons(t *testing.T) {
	cases := []struct {
		status, authState string
		want              AppStatus
	}{
		{"connected", "connected", appConnected},
		{"needs_reauth", "reauth_required", appNeedsSignin},
		{"", "reauth_required", appNeedsSignin},
		{"needs_signin", "not_connected", appNeedsSignin},
		{"needs_permission", "needs_permission", appNeedsPermission},
		{"unavailable", "unavailable", appUnavailable},
		{"not_connected", "not_connected", appNotConnected},
	}
	for _, tc := range cases {
		if got := appStatusFromAPI(tc.status, tc.authState); got != tc.want {
			t.Errorf("appStatusFromAPI(%q, %q) = %q, want %q", tc.status, tc.authState, got, tc.want)
		}
	}

	unavail := appCardFromAPI(api.ConnectedApp{
		ID: "vscode", Name: "Visual Studio Code", Icon: "sf:curlybraces",
		Group: "local", Status: "unavailable", AuthState: "unavailable",
	})
	if unavail.Status != appUnavailable || unavail.Subtitle != "Available in a later release" || appBadgeText(unavail.Status) != "Not available yet" || appActionLabel(unavail.Status) != "" {
		t.Fatalf("unavailable card = %+v", unavail)
	}

	reauth := appCardFromAPI(api.ConnectedApp{
		ID: "linear", Name: "Linear", Icon: "sf:circle.hexagongrid",
		Group: "cloud", Status: "needs_reauth", AuthState: "reauth_required",
	})
	if reauth.Status != appNeedsSignin || appBadgeText(reauth.Status) != "Sign in again" || appActionLabel(reauth.Status) != "Sign in" {
		t.Fatalf("reauth card = %+v", reauth)
	}

	for _, icon := range []string{
		"sf:note.text",
		"sf:calendar",
		"sf:curlybraces",
		"sf:chevron.left.forwardslash.chevron.right",
		"sf:circle.hexagongrid",
		"sf:number",
	} {
		if appIcon(icon) == snPlug {
			t.Errorf("icon %q fell back to default snPlug", icon)
		}
	}
}
