//go:build contract

package contract

import (
	"testing"
)

// Connected Apps (M1) routes are Go-only: the Node server has no /api/apps
// group, so the suite skips them for node and go-proxy runs.
func appsGo(t *testing.T) {
	t.Helper()
	if ctServer() != "go" {
		t.Skip("connected-apps routes are served by the Go server only (ctServer != go)")
	}
}

var appShape = obj{
	"id": "string", "name": "string", "icon": "string|null", "group": "string",
	"driver": "string", "connected": "bool", "authState": "string", "health": "string",
	"status": "string", "actions": arr{"string"}, "triggers": "number",
}

var builtinAppIDs = []string{"apple-notes", "apple-calendar", "vscode", "github", "linear", "slack"}

var validDrivers = map[string]bool{
	"oauth-mcp": true, "stdio-mcp": true, "companion-ipc": true,
	"browser-iab": true, "macos-cu": true, "native-bridge": true,
}

func ctApps(t *testing.T, c *ctClient) []any {
	t.Helper()
	// Go-only route: GET /api/apps
	res := c.get("/api/apps").Want(200).Obj()
	assertShape(t, "GET /api/apps", res, obj{"apps": arr{appShape}, "errors": arr{"string"}})
	if errs, _ := res["errors"].([]any); len(errs) != 0 {
		t.Fatalf("registry errors: %v", errs)
	}
	list, _ := res["apps"].([]any)
	return list
}

func TestCtAppsCatalog(t *testing.T) {
	appsGo(t)
	c := newClient(t)
	list := ctApps(t, c)
	if len(list) != len(builtinAppIDs) {
		t.Fatalf("got %d apps, want %d: %v", len(list), len(builtinAppIDs), list)
	}
	byID := map[string]map[string]any{}
	for _, x := range list {
		a := x.(map[string]any)
		byID[str(a["id"])] = a
	}
	for _, id := range builtinAppIDs {
		a, ok := byID[id]
		if !ok {
			t.Fatalf("built-in app %s missing: %v", id, byID)
		}
		d := str(a["driver"])
		if !validDrivers[d] {
			t.Errorf("%s: driver %q is not one of the six", id, d)
		}
		if g := str(a["group"]); g != "local" && g != "cloud" {
			t.Errorf("%s: group %q", id, g)
		}
		for _, f := range []string{"id", "driver", "connected", "authState", "health"} {
			if _, has := a[f]; !has {
				t.Errorf("%s: missing field %s", id, f)
			}
		}
	}
	// A2: apple-notes is bound to macos-cu only.
	if d := str(byID["apple-notes"]["driver"]); d != "macos-cu" {
		t.Errorf("apple-notes driver = %q, want macos-cu", d)
	}
	// The --connected filter answers a list (empty on a fresh profile), never
	// an error, and only ever holds connected apps.
	connected := c.get("/api/apps?connected=1").Want(200).Obj()
	capps, _ := connected["apps"].([]any)
	anyConnected := false
	for _, x := range list {
		if on, _ := x.(map[string]any)["connected"].(bool); on {
			anyConnected = true
		}
	}
	if !anyConnected && len(capps) != 0 {
		t.Fatalf("/api/apps?connected=1 with nothing connected: %v", connected["apps"])
	}
	for _, x := range capps {
		if on, _ := x.(map[string]any)["connected"].(bool); !on {
			t.Fatalf("/api/apps?connected=1 returned an unconnected app: %v", x)
		}
	}
}

func TestCtAppsUnknownApp404(t *testing.T) {
	appsGo(t)
	c := newClient(t)
	for _, path := range []string{
		"/api/apps/no-such-app/doctor",
		"/api/apps/no-such-app/context",
	} {
		if r := c.get(path); r.Status != 404 {
			t.Errorf("GET %s: %d %s", path, r.Status, r.Body)
		}
	}
	// Go-only route: POST /api/apps/:id/call
	if r := c.post("/api/apps/no-such-app/call", map[string]any{"verb": "x"}); r.Status != 404 {
		t.Errorf("POST call unknown app: %d %s", r.Status, r.Body)
	}
}

func TestCtAppsCallWriteIs403NotImplementedM1(t *testing.T) {
	appsGo(t)
	c := newClient(t)
	// Go-only route: POST /api/apps/:id/call
	cases := []struct {
		app  string
		verb string
	}{
		{"github", "issues.create"},  // commit
		{"github", "issues.comment"}, // draft
		{"github", "no.such.verb"},   // undeclared defaults to commit (Fail-Closed)
		{"apple-notes", "no.such.verb"},
	}
	for _, tc := range cases {
		r := c.post("/api/apps/"+tc.app+"/call", map[string]any{"verb": tc.verb, "input": map[string]any{}})
		if r.Status != 403 {
			t.Errorf("%s/%s: status %d, want 403: %s", tc.app, tc.verb, r.Status, r.Body)
			continue
		}
		o := r.Obj()
		if str(o["code"]) != "not_implemented_m1" || str(o["error"]) != "not_implemented_m1" {
			t.Errorf("%s/%s: body %s", tc.app, tc.verb, r.Body)
		}
	}
}

func TestCtAppsCallReadUnconnectedCloud(t *testing.T) {
	appsGo(t)
	c := newClient(t)
	// Go-only route: POST /api/apps/:id/call
	r := c.post("/api/apps/github/call", map[string]any{"verb": "issues.get", "input": map[string]any{}})
	if r.Status != 401 {
		t.Fatalf("unconnected read: %d %s", r.Status, r.Body)
	}
	if code := str(r.Obj()["code"]); code != "needs_signin" {
		t.Fatalf("code %s, want needs_signin", code)
	}
}

func TestCtAppsDoctorAndContext(t *testing.T) {
	appsGo(t)
	c := newClient(t)
	// Go-only route: GET /api/apps/:id/doctor
	d := c.get("/api/apps/apple-notes/doctor").Want(200).Obj()
	assertShape(t, "GET /api/apps/apple-notes/doctor", d, obj{
		"appId": "apple-notes", "driver": "macos-cu", "ok": "bool", "code": "string",
		"authState": "string", "health": "string", "checks": "object",
	})
	code := str(d["code"])
	switch code {
	case "ok", "ax_not_granted", "sc_not_granted", "automation_denied", "host_offline":
	default:
		t.Fatalf("doctor code %q is not one of the fixed codes", code)
	}
	if ok, _ := d["ok"].(bool); ok != (code == "ok") {
		t.Fatalf("ok=%v with code %q", d["ok"], code)
	}
	// A cloud app that was never connected needs a sign-in.
	dc := c.get("/api/apps/github/doctor").Want(200).Obj()
	if str(dc["code"]) != "needs_signin" {
		t.Fatalf("cloud doctor: %s", dc)
	}
	// Deferred M1 local bridges report unavailable instead of fake green.
	for _, id := range []string{"vscode", "apple-calendar"} {
		du := c.get("/api/apps/" + id + "/doctor").Want(200).Obj()
		if ok, _ := du["ok"].(bool); ok || str(du["code"]) != "unavailable" {
			t.Fatalf("%s doctor: %s", id, du)
		}
	}
	// Disconnect is idempotent and answers not_connected.
	disc := c.post("/api/apps/github/disconnect", map[string]any{}).Want(200).Obj()
	if conn, _ := disc["connected"].(bool); conn || str(disc["status"]) != "not_connected" {
		t.Fatalf("github disconnect: %s", disc)
	}
	// Go-only route: GET /api/apps/:id/context
	ctx := c.get("/api/apps/apple-notes/context").Want(200).Obj()
	assertShape(t, "GET /api/apps/apple-notes/context", ctx, obj{
		"appId": "apple-notes", "available": "bool", "code": "string",
	})
	if avail, _ := ctx["available"].(bool); avail {
		// A real active window must name its bundle and selection fields.
		assertShape(t, "context payload", ctx, obj{"bundleId": "string|null", "selection": "string|null"})
	}
	// Go-only route: GET /api/apps/context
	any := c.get("/api/apps/context").Want(200).Obj()
	assertShape(t, "GET /api/apps/context", any, obj{"appId": "string", "available": "bool", "code": "string"})
}
