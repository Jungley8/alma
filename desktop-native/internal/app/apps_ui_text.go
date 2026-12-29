package app

import (
	"strconv"
	"strings"
)

// Text for the Connected Apps screens (design/connected-apps/g0-ui-spec.md).
// Kept free of ui so the wording can be asserted without a window.

const (
	appTextConnected    = "Connected"
	appTextSignInAgain  = "Sign in again"
	appTextPermNeeded   = "Permission needed"
	appTextConnect      = "Connect"
	appTextDisconnect   = "Disconnect"
	appTextSignIn       = "Sign in"
	appTextOpenSettings = "Open Settings"
	appTextOK           = "OK"
)

func appBadgeText(st AppStatus) string {
	switch st {
	case appConnected:
		return appTextConnected
	case appNeedsSignin:
		return appTextSignInAgain
	case appNeedsPermission:
		return appTextPermNeeded
	}
	return ""
}

func appActionLabel(st AppStatus) string {
	switch st {
	case appConnected:
		return appTextDisconnect
	case appNeedsSignin:
		return appTextSignIn
	case appNeedsPermission:
		return appTextOpenSettings
	}
	return appTextConnect
}

// appPillShown is the one hidden branch shared by "no paired window" and
// "web build with no paired host": both draw nothing at all.
func appPillShown(hasWindow, pairedHost bool) bool {
	return hasWindow && pairedHost
}

// appPillText is the pill's line: selection count, or No selection at 0.
func appPillText(fileName string, lines int) string {
	sel := "No selection"
	if lines > 0 {
		sel = "Selected " + strconv.Itoa(lines) + " lines"
	}
	if lines == 1 {
		sel = "Selected 1 line"
	}
	if fileName == "" {
		fileName = "Window"
	}
	return fileName + " · " + sel
}

// appAtMenuGroups is the @ menu's group order: connected apps first.
var appAtMenuGroups = []string{"Connected apps", "References"}

// appStatusCardFor picks one of the three M1 status cards, or the
// "not available yet" card that stands in for a refused write. It never
// returns text with a status code or a stack trace in it.
func appStatusCardFor(code, appName string) (title, body, button string) {
	if appName == "" {
		appName = "this app"
	}
	switch code {
	case "needs_signin", "reauth_required", "unauthorized":
		return "Connect " + appName, "Alma needs your sign-in to read this app.", appTextSignIn
	case "needs_permission", "ax_not_granted", "sc_not_granted", "automation_denied":
		return "Allow access to " + appName, "Alma needs permission to read this window.", appTextOpenSettings
	case "host_offline":
		return appName + " is not available", "Open Alma on the Mac you paired to use this app.", appTextOK
	}
	return "This action is not available yet.", "Alma cannot do this yet.", appTextOK
}

var appForbiddenWords = []string{"driver", "scope", "token", "mcp", "provider", "endpoint", "403", "error", "not_implemented_m1"}

// appHasForbiddenWord reports whether s says something a person should
// not see on these screens.
func appHasForbiddenWord(s string) bool {
	low := strings.ToLower(s)
	for _, w := range appForbiddenWords {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}
