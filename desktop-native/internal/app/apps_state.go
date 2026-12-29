package app

import "runtime"

// appsUIState is the Connected Apps read-only UI state (g0-ui-spec.md):
// the open drawer, the composer context pill and the inline status card.
// It is per App and lives beside the settings page's own appsState.
type appsUIState struct {
	// paired window (mock until G3's gateway lands)
	paired   bool   // a paired host window is in front
	deviceID string // the paired host; empty: none (web needs one to show the pill)
	web      bool   // test seam: behave as the web build (GOOS=js)
	detached bool   // × detached this draft's context
	file     string // file name of the paired window
	lines    int    // selected lines; 0 shows "No selection"
	windowID string // the picked window in the Switch popover
	swOpen   bool   // the Switch popover is open

	// card is the open inline status card: "<code>|<appId>", empty: none.
	card string

	// Quick Chat edge latch (g0-ui-spec.md §6)
	qcSnap     *QcPeerSnapshot
	qcCaptures int      // how many times the snapshot was captured
	qcOrder    []string // "capture" / "focus", in order
}

var appsUIStores = map[*App]*appsUIState{}

func (a *App) appsUI() *appsUIState {
	st := appsUIStores[a]
	if st == nil {
		st = &appsUIState{}
		appsUIStores[a] = st
	}
	return st
}

// appsPairedWindows are the windows the Switch popover offers; the first
// row is always "This window".
var appsPairedWindows = []struct {
	ID    string
	Title string
	File  string
	Lines int
}{
	{"this", "This window", "", 0}, // filled from the current pill values
	{"code", "app.tsx · Editor", "app.tsx", 12},
	{"notes", "Today · Notes", "Today.md", 0},
}

// appsIsWeb reports whether this is the web build (GOOS=js); the test
// seam st.web stands in for it on a native test run.
func (a *App) appsIsWeb() bool {
	return a.appsUI().web || runtime.GOOS == "js"
}

// appsPillVisible is the one hidden branch shared by "no paired window"
// and "web build with no paired host" (spec §2).
func (a *App) appsPillVisible() bool {
	st := a.appsUI()
	hasWindow := st.paired && !st.detached && st.file != ""
	pairedHost := !a.appsIsWeb() || st.deviceID != ""
	return appPillShown(hasWindow, pairedHost)
}

// appsPairedHost says whether a paired host exists for the web build.
func (a *App) appsPairedHost() bool {
	st := a.appsUI()
	return !a.appsIsWeb() || st.deviceID != ""
}

// appsPillWindow is the file name and line count the pill shows.
func (a *App) appsPillWindow() (file string, lines int) {
	st := a.appsUI()
	if st.windowID == "code" {
		return "app.tsx", 12
	}
	if st.windowID == "notes" {
		return "Today.md", 0
	}
	return st.file, st.lines
}
