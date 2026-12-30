package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

type testAppsGateway struct {
	mu          sync.Mutex
	srv         *httptest.Server
	apps        []api.ConnectedApp
	ctxResp     api.ConnectedAppContext
	connects    []string
	disconnects []string
	doctors     []string
}

func newTestAppsGateway(t *testing.T) *testAppsGateway {
	t.Helper()
	gw := &testAppsGateway{
		apps: []api.ConnectedApp{
			{ID: "apple-notes", Name: "Apple Notes", Icon: "sf:note.text", Group: "local", Driver: "macos-cu", BundleID: "com.apple.Notes", Status: "needs_permission", AuthState: "needs_permission", Health: "needs_permission"},
			{ID: "apple-calendar", Name: "Apple Calendar", Icon: "sf:calendar", Group: "local", Driver: "native-bridge", BundleID: "com.apple.iCal", Status: "unavailable", AuthState: "unavailable", Health: "unavailable", Triggers: 1},
			{ID: "vscode", Name: "Visual Studio Code", Icon: "sf:curlybraces", Group: "local", Driver: "companion-ipc", BundleID: "com.microsoft.VSCode", Status: "unavailable", AuthState: "unavailable", Health: "unavailable"},
			{ID: "github", Name: "GitHub", Icon: "sf:chevron.left.forwardslash.chevron.right", Group: "cloud", Driver: "oauth-mcp", Connected: true, Status: "connected", AuthState: "connected", Health: "ok", Account: "octarq", ConnectedAt: "2026-12-30T06:00:00.000Z", Triggers: 2},
			{ID: "linear", Name: "Linear", Icon: "sf:circle.hexagongrid", Group: "cloud", Driver: "oauth-mcp", Status: "needs_reauth", AuthState: "reauth_required", Health: "unavailable", Triggers: 1},
			{ID: "slack", Name: "Slack", Icon: "sf:number", Group: "cloud", Driver: "oauth-mcp", Status: "not_connected", AuthState: "not_connected", Health: "ok", Triggers: 1},
		},
		ctxResp: api.ConnectedAppContext{
			AppID: "apple-notes", Available: true, Code: "ok", BundleID: "com.apple.Notes",
			AppName: "Notes", WindowTitle: "Roadmap", FilePath: "/tmp/roadmap.md",
			Selection: "line1\nline2\nline3", LineRange: []int{10, 12},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/apps", func(w http.ResponseWriter, r *http.Request) {
		gw.mu.Lock()
		defer gw.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.ConnectedAppsResponse{Apps: gw.apps, Errors: []string{}})
	})
	mux.HandleFunc("GET /api/apps/context", func(w http.ResponseWriter, r *http.Request) {
		gw.mu.Lock()
		defer gw.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(gw.ctxResp)
	})
	mux.HandleFunc("POST /api/apps/{id}/connect", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		gw.mu.Lock()
		defer gw.mu.Unlock()
		gw.connects = append(gw.connects, id)
		w.Header().Set("Content-Type", "application/json")
		for _, a := range gw.apps {
			if a.ID == id && a.Group == "cloud" {
				_ = json.NewEncoder(w).Encode(api.ConnectedAppConnectResponse{AppID: id, AuthorizationURL: "https://auth.example.test/" + id})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(api.ConnectedAppConnectResponse{AppID: id, OK: false, Code: "ax_not_granted", AuthState: "needs_permission", Health: "needs_permission"})
	})
	mux.HandleFunc("POST /api/apps/{id}/disconnect", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		gw.mu.Lock()
		defer gw.mu.Unlock()
		gw.disconnects = append(gw.disconnects, id)
		for i := range gw.apps {
			if gw.apps[i].ID == id {
				gw.apps[i].Connected = false
				gw.apps[i].Status = "not_connected"
				gw.apps[i].AuthState = "not_connected"
				gw.apps[i].Account = ""
				gw.apps[i].ConnectedAt = ""
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.ConnectedAppDisconnectResponse{AppID: id, Connected: false, AuthState: "not_connected", Status: "not_connected", Health: "ok"})
	})
	mux.HandleFunc("GET /api/apps/{id}/doctor", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		gw.mu.Lock()
		defer gw.mu.Unlock()
		gw.doctors = append(gw.doctors, id)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(api.ConnectedAppDoctorResponse{AppID: id, Driver: "macos-cu", OK: false, Code: "ax_not_granted", AuthState: "needs_permission", Health: "needs_permission"})
	})
	gw.srv = httptest.NewServer(mux)
	t.Cleanup(gw.srv.Close)
	return gw
}

func newAppsTestApp(t *testing.T, gw *testAppsGateway) *App {
	t.Helper()
	a := New()
	if a.ctx == nil {
		a.ctx = context.Background()
	}
	a.client = api.NewClient(gw.srv.URL)
	a.connected = true
	a.appsLoad(true)
	waitAppsCondition(t, func() bool { return a.appsUI().loaded })
	return a
}

func waitAppsCondition(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for apps gateway state")
}

func appUIDraw(tt *ui.Tester) {
	for i := 0; i < 10; i++ {
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
	}
}

func appUIHas(tt *ui.Tester, s string) bool { return tt.HasText(s) }

// TestConnectedAppsStates draws screen A backed by the real /api/apps shape:
// all 6 bundled apps, all 5 states (including unavailable with no button),
// and the drawer with real connection timestamps only.
func TestConnectedAppsStates(t *testing.T) {
	gw := newTestAppsGateway(t)
	a := newAppsTestApp(t, gw)
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) { a.settingsApps(c, p) }, 980, 720)
	appUIDraw(tt)
	for _, want := range []string{
		"Connected Apps",
		"Connect the apps you use. Alma asks before it changes anything.",
		"Apps on this computer", "Cloud services",
		"Apple Notes", "Apple Calendar", "Visual Studio Code", "GitHub", "Linear", "Slack",
		"Connected", "Disconnect", "Sign in again", "Sign in",
		"Permission needed", "Open Settings", "Connect",
		"Not available yet", "Available in a later release",
	} {
		if !appUIHas(tt, want) {
			t.Errorf("screen A missing %q; texts %q", want, tt.Texts())
		}
	}

	// Drawer of a connected app shows real timestamp and human-readable access.
	a.sw.pages = map[string]any{"apps": &appsState{sel: "github"}}
	td := ui.NewTester(func(c *ui.Context) { a.settingsApps(c, p) }, 980, 720)
	appUIDraw(td)
	for _, want := range []string{"What Alma can read", "App events", "Events (2)", "Available in a later release", "Details", "Read issues and pull requests"} {
		if !appUIHas(td, want) {
			t.Errorf("drawer missing %q; texts %q", want, td.Texts())
		}
	}
	if got := appConnectedOn(AppCard{ID: "github", Status: appConnected, ConnectedAt: "2026-12-30T06:00:00.000Z"}); !strings.HasPrefix(got, "Connected ") {
		t.Errorf("connected timestamp = %q", got)
	}
	if got := appConnectedOn(AppCard{ID: "slack", Status: appNotConnected}); got != "" {
		t.Errorf("unconnected timestamp = %q, want empty", got)
	}
	if got := appConnectedOn(AppCard{ID: "github", Status: appConnected}); got != "" {
		t.Errorf("missing ConnectedAt timestamp = %q, want empty", got)
	}

	// Drawer of unavailable app omits the main action button and shows spec copy.
	a.sw.pages = map[string]any{"apps": &appsState{sel: "apple-calendar"}}
	tu := ui.NewTester(func(c *ui.Context) { a.settingsApps(c, p) }, 980, 720)
	appUIDraw(tu)
	for _, want := range []string{"Alma reads your calendars and upcoming events.", "Read calendars and events", "Not available yet"} {
		if !appUIHas(tu, want) {
			t.Errorf("calendar drawer missing %q; texts %q", want, tu.Texts())
		}
	}

	want := map[AppStatus]struct{ badge, action string }{
		appNotConnected:    {"", "Connect"},
		appConnected:       {"Connected", "Disconnect"},
		appNeedsSignin:     {"Sign in again", "Sign in"},
		appNeedsPermission: {"Permission needed", "Open Settings"},
		appUnavailable:     {"Not available yet", ""},
	}
	for st, w := range want {
		if appBadgeText(st) != w.badge {
			t.Errorf("%s badge = %q, want %q", st, appBadgeText(st), w.badge)
		}
		if appActionLabel(st) != w.action {
			t.Errorf("%s action = %q, want %q", st, appActionLabel(st), w.action)
		}
	}
}

func TestConnectedAppsGatewayActions(t *testing.T) {
	gw := newTestAppsGateway(t)
	a := newAppsTestApp(t, gw)
	p := theme.Light()

	var opened []string
	var openMu sync.Mutex
	oldOpen := appsOpenExternal
	appsOpenExternal = func(u string) {
		openMu.Lock()
		opened = append(opened, u)
		openMu.Unlock()
	}
	defer func() { appsOpenExternal = oldOpen }()

	tt := ui.NewTester(func(c *ui.Context) { a.settingsApps(c, p) }, 980, 720)
	appUIDraw(tt)

	// Connect (cloud: Slack) calls POST /api/apps/slack/connect and opens authorizationUrl.
	if err := tt.Click("Connect"); err != nil {
		t.Fatal(err)
	}
	waitAppsCondition(t, func() bool {
		openMu.Lock()
		defer openMu.Unlock()
		return len(opened) >= 1
	})
	gw.mu.Lock()
	connects := append([]string(nil), gw.connects...)
	gw.mu.Unlock()
	if len(connects) == 0 || connects[0] != "slack" {
		t.Fatalf("connect calls = %v, want slack", connects)
	}
	openMu.Lock()
	firstURL := opened[0]
	openMu.Unlock()
	if firstURL != "https://auth.example.test/slack" {
		t.Fatalf("opened url = %q", firstURL)
	}

	// Open Settings (local: Apple Notes) opens System Settings and runs doctor.
	if err := tt.Click("Open Settings"); err != nil {
		t.Fatal(err)
	}
	waitAppsCondition(t, func() bool {
		openMu.Lock()
		n := len(opened)
		openMu.Unlock()
		gw.mu.Lock()
		d := len(gw.doctors)
		gw.mu.Unlock()
		return n >= 2 && d >= 1
	})
	openMu.Lock()
	permURL := opened[1]
	openMu.Unlock()
	if !strings.HasPrefix(permURL, "x-apple.systempreferences:") {
		t.Fatalf("permission url = %q", permURL)
	}

	// Disconnect (GitHub) calls POST /api/apps/github/disconnect and updates state.
	if err := tt.Click("Disconnect"); err != nil {
		t.Fatal(err)
	}
	waitAppsCondition(t, func() bool {
		c, ok := a.appsFindCard("github")
		return ok && c.Status == appNotConnected
	})
	gw.mu.Lock()
	discs := append([]string(nil), gw.disconnects...)
	gw.mu.Unlock()
	if len(discs) == 0 || discs[0] != "github" {
		t.Fatalf("disconnect calls = %v, want github", discs)
	}

	// Pill loads live context from GET /api/apps/context.
	tp := appPillProbe(a, p)
	waitAppsCondition(t, func() bool { return a.appsUI().paired })
	appUIDraw(tp)
	if !appUIHas(tp, "roadmap.md · Selected 3 lines") {
		t.Fatalf("pill missing live context: %q", tp.Texts())
	}
}

// appPillProbe draws the pill over a labelled body; the body's top is
// the pill's height.
func appPillProbe(a *App, p *theme.Palette) *ui.Tester {
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			a.appsPill(c, p, "k")
			ui.Box(c.Key("apps-body")).Label("composer body").Height(20)
		})
	}, 420, 120)
	appUIDraw(tt)
	return tt
}

// TestPillHiddenWithoutWindow: with no paired window the pill takes no
// height at all, and with one it shows the file and the line count.
func TestPillHiddenWithoutWindow(t *testing.T) {
	a := New()
	p := theme.Light()
	tt := appPillProbe(a, p)
	if _, ok := tt.Find("App context pill"); ok {
		t.Error("pill drawn with no paired window")
	}
	if body, ok := tt.Find("composer body"); !ok || body.Y != 0 {
		t.Errorf("hidden pill still takes space: body at %v (ok=%v)", body, ok)
	}

	a.appsUI().paired = true
	a.appsUI().file = "app.tsx"
	a.appsUI().lines = 12
	t2 := appPillProbe(a, p)
	if _, ok := t2.Find("App context pill"); !ok {
		t.Fatalf("paired pill not drawn: %q", t2.Texts())
	}
	if body, ok := t2.Find("composer body"); !ok || body.Y < appsPillH {
		t.Errorf("shown pill takes %v, want >= %d", body.Y, appsPillH)
	}
	for _, want := range []string{"app.tsx · Selected 12 lines", "Switch"} {
		if !appUIHas(t2, want) {
			t.Errorf("pill missing %q: %q", want, t2.Texts())
		}
	}
	a.appsUI().lines = 0
	if t3 := appPillProbe(a, p); !appUIHas(t3, "app.tsx · No selection") {
		t.Errorf("0 lines: %q", t3.Texts())
	}
	a.appsUI().detached = true
	t4 := appPillProbe(a, p)
	if _, ok := t4.Find("App context pill"); ok {
		t.Error("detached pill still drawn")
	}
	if body, ok := t4.Find("composer body"); !ok || body.Y != 0 {
		t.Errorf("detached pill still takes space: %v", body)
	}
}

// TestPillHiddenOnWeb: on the web build with no paired host the pill is
// the same hidden row; with a paired host it shows.
func TestPillHiddenOnWeb(t *testing.T) {
	a := New()
	p := theme.Light()
	a.appsUI().paired = true
	a.appsUI().file = "app.tsx"
	a.appsUI().lines = 3
	a.appsUI().web = true
	tt := appPillProbe(a, p)
	if _, ok := tt.Find("App context pill"); ok {
		t.Error("pill drawn on the web build with no paired host")
	}
	if body, ok := tt.Find("composer body"); !ok || body.Y != 0 {
		t.Errorf("hidden pill still takes space: %v", body)
	}
	a.appsUI().deviceID = "host-1"
	t2 := appPillProbe(a, p)
	if _, ok := t2.Find("App context pill"); !ok {
		t.Fatal("pill hidden on the web build with a paired host")
	}
}

// TestAtMenuGroupsOrder: the @ menu lists the Connected apps group
// first, with a Connect… tail on the apps that are not connected.
func TestAtMenuGroupsOrder(t *testing.T) {
	if len(appAtMenuGroups) < 2 || appAtMenuGroups[0] != "Connected apps" || appAtMenuGroups[1] != "References" {
		t.Fatalf("group order = %v", appAtMenuGroups)
	}
	gw := newTestAppsGateway(t)
	a := newAppsTestApp(t, gw)
	p := theme.Light()
	s := &cmpRefState{apps: a.appsCards()}
	text := "@"
	tt := ui.NewTester(func(c *ui.Context) {
		a.appsAtMenuSection(c, p, s, "k", &text, func(string, int, bool) {})
	}, 400, 320)
	appUIDraw(tt)
	texts := tt.Texts()
	if len(texts) == 0 || texts[0] != "Connected apps" {
		t.Fatalf("first group = %q, want Connected apps (%q)", firstOrEmpty(texts), texts)
	}
	for _, want := range []string{"Apple Notes", "Apple Calendar", "Visual Studio Code", "GitHub", "Linear", "Slack", "Connect…"} {
		if !appUIHas(tt, want) {
			t.Errorf("@ menu missing %q: %q", want, texts)
		}
	}
	if appAtMenuTail(appUnavailable) != "" || !appAtMenuDisabled(appUnavailable) {
		t.Errorf("unavailable menu row must be greyed without Connect… tail")
	}
}

func firstOrEmpty(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// TestStatusCardsNoRawError: each of the three M1 status cards draws
// its title, its one button, and no internal word.
func TestStatusCardsNoRawError(t *testing.T) {
	cases := map[string]string{
		"needs_signin":     "Sign in",
		"reauth_required":  "Sign in",
		"needs_permission": "Open System Settings",
		"ax_not_granted":   "Open System Settings",
		"host_offline":     "OK",
		"unavailable":      "OK",
	}
	for code, button := range cases {
		a := New()
		p := theme.Light()
		tt := ui.NewTester(func(c *ui.Context) { a.appsStatusCard(c, p, code, "GitHub") }, 420, 200)
		appUIDraw(tt)
		if !appUIHas(tt, button) {
			t.Errorf("%s card missing button %q: %q", code, button, tt.Texts())
		}
		for _, tx := range tt.Texts() {
			if appHasForbiddenWord(tx) {
				t.Errorf("%s card shows %q", code, tx)
			}
		}
		_, _, b := appStatusCardFor(code, "GitHub")
		if b != button {
			t.Errorf("%s button = %q, want %q", code, b, button)
		}
	}
}

// TestNoWriteApprovalCardInM1: M1 has no write-approval card; a refused
// write renders the "not available" style and never says 403.
func TestNoWriteApprovalCardInM1(t *testing.T) {
	a := New()
	p := theme.Light()
	for _, code := range []string{"needs_signin", "needs_permission", "host_offline"} {
		tt := ui.NewTester(func(c *ui.Context) { a.appsStatusCard(c, p, code, "Notes") }, 420, 200)
		appUIDraw(tt)
		if appUIHas(tt, "Confirm this change") {
			t.Errorf("%s card is the write approval card", code)
		}
	}
	tt := ui.NewTester(func(c *ui.Context) { a.appsStatusCard(c, p, "not_implemented_m1", "Notes") }, 420, 200)
	appUIDraw(tt)
	if !appUIHas(tt, "This action is not available yet.") || !appUIHas(tt, "OK") {
		t.Errorf("not available card: %q", tt.Texts())
	}
	for _, tx := range tt.Texts() {
		if strings.Contains(tx, "403") || strings.Contains(tx, "not_implemented_m1") || appHasForbiddenWord(tx) {
			t.Errorf("not available card leaks %q", tx)
		}
	}
}

// TestNoForbiddenWords draws every screen and checks none of their
// text says an internal word.
func TestNoForbiddenWords(t *testing.T) {
	gw := newTestAppsGateway(t)
	a := newAppsTestApp(t, gw)
	p := theme.Light()
	a.appsUI().paired = true
	a.appsUI().file = "app.tsx"
	a.appsUI().lines = 2

	var all []string
	ts := ui.NewTester(func(c *ui.Context) { a.settingsApps(c, p) }, 980, 720)
	appUIDraw(ts)
	all = append(all, ts.Texts()...)
	all = append(all, appPillProbe(a, p).Texts()...)
	s := &cmpRefState{apps: a.appsCards()}
	text := "@"
	ta := ui.NewTester(func(c *ui.Context) { a.appsAtMenuSection(c, p, s, "k", &text, func(string, int, bool) {}) }, 400, 320)
	appUIDraw(ta)
	all = append(all, ta.Texts()...)
	for _, code := range []string{"needs_signin", "needs_permission", "host_offline", "unavailable", "not_implemented_m1"} {
		tc := ui.NewTester(func(c *ui.Context) { a.appsStatusCard(c, p, code, "GitHub") }, 420, 200)
		appUIDraw(tc)
		all = append(all, tc.Texts()...)
	}
	for _, tx := range all {
		if appHasForbiddenWord(tx) {
			t.Errorf("rendered text %q has a forbidden word", tx)
		}
	}
	for _, card := range a.appsCards() {
		for _, str := range []string{card.Name, card.Subtitle, appBadgeText(card.Status), appActionLabel(card.Status), appCanRead(card.ID), appAccessLine(card.ID), appConnectedOn(card), appAtMenuTail(card.Status)} {
			if appHasForbiddenWord(str) {
				t.Errorf("card %s text %q has a forbidden word", card.ID, str)
			}
		}
	}
}

func TestQcCapturePopulatesWindowIDAndHashWithoutSelection(t *testing.T) {
	pid := 4242
	bundle := "com.microsoft.edgemac"
	appName := "Microsoft Edge"
	appPath := "/Applications/Microsoft Edge.app"
	docPath := "/tmp/notes.md"
	title := "notes.md"

	old := hbFrontFn
	hbFrontFn = func(int) *hbFrontApp {
		return &hbFrontApp{
			Pid:            &pid,
			BundleID:       &bundle,
			AppName:        &appName,
			AppPath:        &appPath,
			DocumentPath:   &docPath,
			WindowTitle:    &title,
			CGWindowID:     888,
			FocusedElement: nil,
		}
	}
	defer func() { hbFrontFn = old }()

	s1 := qcCapturePeerOS()
	s2 := qcCapturePeerOS()
	if s1 == nil || s2 == nil {
		t.Fatal("expected snapshot")
	}
	if s1.CGWindowID != 888 {
		t.Fatalf("CGWindowID = %d, want 888", s1.CGWindowID)
	}
	if s1.FilePath != docPath {
		t.Fatalf("FilePath = %q, want %q", s1.FilePath, docPath)
	}
	if s1.SnapshotSha256 == "" || s1.SnapshotSha256 != s2.SnapshotSha256 {
		t.Fatalf("SnapshotSha256 not stable non-empty: %q vs %q", s1.SnapshotSha256, s2.SnapshotSha256)
	}
}

// TestQcCapturesBeforeFocus: the hotkey edge latches the external window
// snapshot before Quick Chat takes the Key Window, and never latches
// Alma itself.
func TestQcCapturesBeforeFocus(t *testing.T) {
	a := New()
	calls := 0
	old := qcCapturePeer
	qcCapturePeer = func() *QcPeerSnapshot {
		calls++
		return &QcPeerSnapshot{DeviceID: "dev-1", BundleID: "com.microsoft.VSCode", PID: 4321,
			CGWindowID: 99, WindowTitle: "main.go", FilePath: "/src/main.go",
			SnapshotSha256: "9f2c", CapturedAt: time.Now(), AppName: "Code"}
	}
	defer func() { qcCapturePeer = old }()

	a.qcHotkeyEdge(func() {})
	if calls != 1 {
		t.Fatalf("capture calls = %d, want 1", calls)
	}
	ord := a.appsUI().qcOrder
	if len(ord) != 2 || ord[0] != "capture" || ord[1] != "focus" {
		t.Fatalf("order = %v, want [capture focus]", ord)
	}
	snap := a.qcSnapshot()
	if snap == nil || snap.BundleID == "" || snap.BundleID == qcAlmaBundle {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.SnapshotSha256 == "" {
		t.Error("snapshot has no snapshotSha256")
	}
}

// TestQcNoRecaptureOnRender: rendering Quick Chat's UI reads the latched
// snapshot and never captures again.
func TestQcNoRecaptureOnRender(t *testing.T) {
	a := New()
	calls := 0
	old := qcCapturePeer
	qcCapturePeer = func() *QcPeerSnapshot {
		calls++
		return &QcPeerSnapshot{BundleID: "com.tinyspeck.slackmacgap", AppName: "Slack", WindowTitle: "general", SnapshotSha256: "aa11", CapturedAt: time.Now()}
	}
	defer func() { qcCapturePeer = old }()
	a.qcHotkeyEdge(func() {})

	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() {
			ui.Text(c, a.qcPeerTitle())
			a.appsPill(c, p, "k")
			a.appsStatusCard(c, p, "host_offline", "Slack")
		})
	}, 420, 160)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if calls != 1 {
		t.Fatalf("capture calls after 3 renders = %d, want 1", calls)
	}
	if got := a.qcSnapshot().SnapshotSha256; got != "aa11" {
		t.Fatalf("snapshot changed on render: %q", got)
	}
	a.appsUI().qcSnap.Closed = true
	if got := a.qcPeerTitle(); got != "Slack · Window closed" {
		t.Errorf("closed title = %q", got)
	}
	if calls != 1 {
		t.Errorf("closed recaptured: calls %d", calls)
	}
}
