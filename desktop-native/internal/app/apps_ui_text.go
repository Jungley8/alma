package app

import (
	"strconv"
	"strings"
	"time"
)

// Text for the Connected Apps screens (design/connected-apps/g0-ui-spec.md).
// Kept free of ui so the wording can be asserted without a window.

const (
	appTextConnected       = "Connected"
	appTextSignInAgain     = "Sign in again"
	appTextPermNeeded      = "Permission needed"
	appTextNotAvailableYet = "Not available yet"
	appTextConnect         = "Connect"
	appTextDisconnect      = "Disconnect"
	appTextSignIn          = "Sign in"
	appTextOpenSettings    = "Open Settings"
	// The conversation card names the system pane it opens (spec §4).
	appTextOpenSystemSettings = "Open System Settings"
	appTextOK                 = "OK"
)

func appBadgeText(st AppStatus) string {
	switch st {
	case appConnected:
		return appTextConnected
	case appNeedsSignin:
		return appTextSignInAgain
	case appNeedsPermission:
		return appTextPermNeeded
	case appUnavailable:
		return appTextNotAvailableYet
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
	case appUnavailable:
		return ""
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
// "not available yet" card that stands in for a refused write or an
// unavailable app. It never returns text with a status code or a stack
// trace in it.
func appStatusCardFor(code, appName string) (title, body, button string) {
	if appName == "" {
		appName = "this app"
	}
	switch code {
	case "needs_signin", "reauth_required", "unauthorized":
		return "Connect " + appName, "Alma needs your sign-in to read this app.", appTextSignIn
	case "needs_permission", "ax_not_granted", "sc_not_granted", "automation_denied":
		return "Allow access to " + appName, "Alma needs permission to read this window.", appTextOpenSystemSettings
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

// appCanRead is the drawer's "What Alma can read" sentence: plain words,
// one short sentence.
func appCanRead(id string) string {
	switch id {
	case "vscode", "editor":
		return "Alma reads the file you are working on."
	case "apple-notes", "notes":
		return "Alma reads the note you have open."
	case "apple-calendar":
		return "Alma reads your calendars and upcoming events."
	case "terminal":
		return "Alma reads the text you select in the terminal."
	case "github":
		return "Alma reads issues and pull requests you can see."
	case "linear":
		return "Alma reads issues in your workspace."
	case "slack":
		return "Alma reads messages in the channels you pick."
	}
	return "Alma reads the content you pick."
}

// appAccessLine is the drawer's Details access line, in plain words —
// never a raw scope string.
func appAccessLine(id string) string {
	switch id {
	case "vscode", "editor":
		return "Read the active editor window"
	case "apple-notes", "notes":
		return "Read the open note"
	case "apple-calendar":
		return "Read calendars and events"
	case "terminal":
		return "Read the window you pick"
	case "github":
		return "Read issues and pull requests"
	case "linear":
		return "Read issues and projects"
	case "slack":
		return "Read channels and messages"
	}
	return "Read only"
}

// appConnectedOn formats the real connection timestamp when present.
// When there is no timestamp it returns empty so the drawer omits the row.
func appConnectedOn(card AppCard) string {
	if card.Status != appConnected || card.ConnectedAt == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, card.ConnectedAt); err == nil {
			return "Connected " + t.Local().Format("Jan 2, 15:04")
		}
	}
	return ""
}

// appAtMenuTail is the @ menu row's trailing hint: Connect… for an app
// that is not connected yet, empty for connected or disabled rows.
func appAtMenuTail(st AppStatus) string {
	if st == appNotConnected || st == appNeedsSignin {
		return "Connect…"
	}
	return ""
}

// appAtMenuDisabled marks the rows the @ menu greys out: permission-gated
// and unavailable apps cannot be picked directly.
func appAtMenuDisabled(st AppStatus) bool {
	return st == appNeedsPermission || st == appUnavailable
}
