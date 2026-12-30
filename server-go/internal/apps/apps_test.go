package apps

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func doReq(t *testing.T, reg *router.Registry, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rt := reg.Lookup(req)
	if rt == nil {
		t.Fatalf("no route for %s %s", req.Method, req.URL.Path)
	}
	b, over, err := httpx.ReadBody(req, httpx.BodyLimit)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	if err := rt.Handler(w, req, b, over); err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL.Path, err)
	}
	return w
}

const testSchema = `
CREATE TABLE mcp_oauth_tokens (
	id TEXT PRIMARY KEY, server_id TEXT NOT NULL, authorization_server_url TEXT, resource_url TEXT,
	client_id TEXT, client_secret TEXT, client_id_issued_at INTEGER, client_secret_expires_at INTEGER,
	access_token TEXT, refresh_token TEXT, token_type TEXT, expires_at INTEGER, scope TEXT,
	code_verifier TEXT, last_refresh_at TEXT, last_error_at TEXT, last_error TEXT,
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE app_connections (
	app_id TEXT PRIMARY KEY, status TEXT NOT NULL DEFAULT 'not_connected', account TEXT, scopes TEXT,
	last_error TEXT, health TEXT NOT NULL DEFAULT 'ok', health_code TEXT, connected_at TEXT, updated_at TEXT NOT NULL);
CREATE TABLE app_oauth_states (
	state TEXT PRIMARY KEY, app_id TEXT NOT NULL, code_verifier TEXT NOT NULL, redirect_uri TEXT NOT NULL,
	resource TEXT, token_endpoint TEXT, created_at TEXT NOT NULL, expires_at TEXT NOT NULL);
CREATE TABLE app_call_audit (
	id TEXT PRIMARY KEY, app_id TEXT NOT NULL, verb TEXT NOT NULL, risk TEXT NOT NULL,
	outcome TEXT NOT NULL, caller TEXT, created_at TEXT NOT NULL);`

// testKey is a 32-byte ALMA_SAFE_STORAGE_KEY stand-in.
func testKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i + 7)
	}
	return k
}

type fakeCompanion struct {
	mu         sync.Mutex
	perms      map[string]any
	permsCode  string
	ctxData    map[string]any
	ctxCode    string
	calls      int
	lastBundle string
}

func (f *fakeCompanion) ProbePermissions(ctx context.Context) (map[string]any, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.perms, f.permsCode
}

func (f *fakeCompanion) ProbeActiveContext(ctx context.Context, bundleID string) (map[string]any, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastBundle = bundleID
	return f.ctxData, f.ctxCode
}

func setup(t *testing.T) (*router.Registry, *Service, *sql.DB, *fakeCompanion) {
	t.Helper()
	db := routetest.DB(t, testSchema)
	comp := &fakeCompanion{perms: map[string]any{"accessibility": true, "screen_recording": true}}
	svc := &Service{
		DB:            func() *sql.DB { return db },
		Key:           testKey,
		BundledDir:    func() string { return filepath.Join("testdata", "bundled") },
		UserDir:       func() string { return filepath.Join(t.TempDir(), "apps") },
		Companion:     comp,
		LocalDeviceID: "local-mac",
		Now:           func() time.Time { return time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC) },
	}
	reg := router.New("")
	svc.Register(reg)
	return reg, svc, db, comp
}

// decode turns a jsonx value (response body) into plain Go maps.
func decode(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func listApps(t *testing.T, reg *router.Registry, query string) []map[string]any {
	t.Helper()
	o := routetest.Obj(t, reg, "GET", "/api/apps"+query, "", 200)
	b, _ := json.Marshal(o)
	var out struct {
		Apps   []map[string]any `json:"apps"`
		Errors []string         `json:"errors"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Errors) != 0 {
		t.Fatalf("registry errors: %v", out.Errors)
	}
	return out.Apps
}

func findApp(t *testing.T, apps []map[string]any, id string) map[string]any {
	t.Helper()
	for _, a := range apps {
		if a["id"] == id {
			return a
		}
	}
	t.Fatalf("app %s not listed", id)
	return nil
}

func TestParseManifestMissingField(t *testing.T) {
	_, err := ParseManifest("foo", []byte(`{"id":"foo","driver":"macos-cu"}`))
	if err == nil || err.Error() != "应用包声明缺失必需字段: foo.name" {
		t.Fatalf("got %v", err)
	}
	_, err = ParseManifest("foo", []byte(`{"name":"Foo"}`))
	if err == nil || err.Error() != "应用包声明缺失必需字段: foo.id" {
		t.Fatalf("id: %v", err)
	}
	_, err = ParseManifest("foo", []byte(`{"id":"foo","name":"Foo"}`))
	if err == nil || err.Error() != "应用包声明缺失必需字段: foo.driver" {
		t.Fatalf("driver: %v", err)
	}
}

func TestParseManifestDriverConflict(t *testing.T) {
	_, err := ParseManifest("foo", []byte(`{"id":"foo","name":"Foo","driver":["macos-cu","native-bridge"]}`))
	if err == nil || err.Error() != "驱动声明冲突: foo 同时声明 macos-cu 与 native-bridge" {
		t.Fatalf("got %v", err)
	}
	_, err = ParseManifest("foo", []byte(`{"id":"foo","name":"Foo","driver":"macos-cu","fallbackDriver":"native-bridge"}`))
	if err == nil || err.Error() != "驱动声明冲突: foo 同时声明 macos-cu 与 native-bridge" {
		t.Fatalf("fallback: %v", err)
	}
	if _, err = ParseManifest("foo", []byte(`{"id":"foo","name":"Foo","driver":"caltool"}`)); err == nil {
		t.Fatal("unknown driver must fail")
	}
}

func TestRiskOfDefaultsCommit(t *testing.T) {
	m := Manifest{RiskMap: map[string]string{"a": "read", "b": "draft", "c": "commit", "d": "weird"}}
	for verb, want := range map[string]string{"a": "read", "b": "draft", "c": "commit", "d": "commit", "undeclared": "commit"} {
		if got := m.RiskOf(verb); got != want {
			t.Errorf("RiskOf(%q) = %q, want %q", verb, got, want)
		}
	}
}

func TestListHasRequiredFields(t *testing.T) {
	reg, _, _, _ := setup(t)
	apps := listApps(t, reg, "")
	if len(apps) != 2 {
		t.Fatalf("apps: %v", apps)
	}
	local := findApp(t, apps, "demo-local")
	for _, k := range []string{"id", "driver", "connected", "authState", "health", "status", "group"} {
		if _, ok := local[k]; !ok {
			t.Fatalf("missing %s: %v", k, local)
		}
	}
	if local["driver"] != "macos-cu" || local["group"] != "local" || local["connected"] != false || local["authState"] != "not_connected" {
		t.Fatalf("local: %v", local)
	}
	cloud := findApp(t, apps, "demo-cloud")
	if cloud["driver"] != "oauth-mcp" || cloud["group"] != "cloud" || cloud["status"] != "not_connected" {
		t.Fatalf("cloud: %v", cloud)
	}
}

func TestDoctorProbesPermissionsAndListReflects(t *testing.T) {
	reg, _, _, comp := setup(t)
	comp.perms = map[string]any{"accessibility": false, "screen_recording": true}
	d := decode(t, routetest.Want(t, reg, "GET", "/api/apps/demo-local/doctor", "", 200))
	if d["ok"] != false || d["code"] != "ax_not_granted" || d["error"] != MsgNoPermission {
		t.Fatalf("doctor: %v", d)
	}
	if d["authState"] != "needs_permission" || d["health"] != "needs_permission" {
		t.Fatalf("doctor state: %v", d)
	}
	a := findApp(t, listApps(t, reg, ""), "demo-local")
	if a["status"] != "needs_permission" || a["health"] != "needs_permission" || a["connected"] != false {
		t.Fatalf("list after failed doctor: %v", a)
	}
	comp.perms = map[string]any{"accessibility": true, "screen_recording": true}
	d = decode(t, routetest.Want(t, reg, "GET", "/api/apps/demo-local/doctor", "", 200))
	if d["ok"] != true || d["code"] != "ok" {
		t.Fatalf("doctor ok: %v", d)
	}
	a = findApp(t, listApps(t, reg, ""), "demo-local")
	if a["connected"] != true || a["authState"] != "connected" || a["status"] != "connected" || a["health"] != "ok" {
		t.Fatalf("list after ok doctor: %v", a)
	}
	// Another device routes host_offline.
	d = decode(t, routetest.Want(t, reg, "GET", "/api/apps/demo-local/doctor?deviceId=other-mac", "", 200))
	if d["code"] != "host_offline" {
		t.Fatalf("device routing: %v", d)
	}
}

func TestDoctorHostOfflineWhenDaemonDown(t *testing.T) {
	reg, _, _, comp := setup(t)
	comp.permsCode = "helper_unreachable"
	d := decode(t, routetest.Want(t, reg, "GET", "/api/apps/demo-local/doctor", "", 200))
	if d["ok"] != false || d["code"] != "host_offline" {
		t.Fatalf("doctor: %v", d)
	}
}

func TestContextReturnsSelectionWithinBudget(t *testing.T) {
	reg, _, _, comp := setup(t)
	comp.ctxData = map[string]any{
		"bundleId": "com.example.Demo", "windowTitle": "notes.txt", "filePath": "/tmp/notes.txt",
		"lineRange": []any{3.0, 7.0}, "selection": "hello world", "terminalTail": "",
	}
	o := decode(t, routetest.Want(t, reg, "GET", "/api/apps/demo-local/context", "", 200))
	if o["available"] != true || o["selection"] != "hello world" || o["filePath"] != "/tmp/notes.txt" {
		t.Fatalf("context: %v", o)
	}
	if comp.lastBundle != "com.example.Demo" {
		t.Fatalf("bundle passed: %q", comp.lastBundle)
	}
}

func TestContextTimeoutUsesFixedMessage(t *testing.T) {
	reg, _, _, comp := setup(t)
	comp.ctxCode = "timeout"
	o := decode(t, routetest.Want(t, reg, "GET", "/api/apps/demo-local/context", "", 200))
	if o["available"] != false || o["code"] != "context_timeout" || o["error"] != MsgContextTimeout {
		t.Fatalf("context timeout: %v", o)
	}
}

func TestCallWriteVerbsAre403NotImplementedM1(t *testing.T) {
	reg, _, _, comp := setup(t)
	for _, verb := range []string{"edit_note", "items.create", "items.draft", "never.declared"} {
		app := "demo-local"
		if strings.HasPrefix(verb, "items.") || verb == "never.declared" {
			app = "demo-cloud"
		}
		w, err := routetest.Do(t, reg, "POST", "/api/apps/"+app+"/call", fmt.Sprintf(`{"verb":%q,"input":{}}`, verb))
		if err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		if w.Code != 403 || !strings.Contains(w.Body.String(), "not_implemented_m1") {
			t.Fatalf("%s: %d %s", verb, w.Code, w.Body.String())
		}
	}
	if comp.calls != 0 {
		t.Fatalf("a denied call must not reach the companion (%d calls)", comp.calls)
	}
}

func TestCallReadLocalReturnsContext(t *testing.T) {
	reg, _, _, comp := setup(t)
	comp.ctxData = map[string]any{"selection": "selected text"}
	o := decode(t, routetest.Want(t, reg, "POST", "/api/apps/demo-local/call", `{"verb":"active_context","input":{}}`, 200))
	if o["ok"] != true || o["risk"] != "read" {
		t.Fatalf("call: %v", o)
	}
	if res, _ := o["result"].(map[string]any); res["selection"] != "selected text" {
		t.Fatalf("result: %v", o)
	}
}

func TestCallUnknownApp404(t *testing.T) {
	reg, _, _, _ := setup(t)
	routetest.Obj(t, reg, "POST", "/api/apps/nope/call", `{"verb":"active_context"}`, 404)
}

func TestSealFailClosedAndSealedAtRest(t *testing.T) {
	_, svc, db, _ := setup(t)
	tok := &tokenRow{AccessToken: "at-secret", RefreshToken: "rt-secret", TokenType: "Bearer"}
	svc.Key = func() []byte { return nil }
	if err := svc.saveToken("demo-cloud", tok); err != ErrNoStorageKey {
		t.Fatalf("without key: %v", err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM mcp_oauth_tokens`).Scan(&n)
	if n != 0 {
		t.Fatalf("a token was written without a key: %d rows", n)
	}
	svc.Key = testKey
	if err := svc.saveToken("demo-cloud", tok); err != nil {
		t.Fatalf("with key: %v", err)
	}
	var at, rt string
	db.QueryRow(`SELECT access_token, refresh_token FROM mcp_oauth_tokens WHERE server_id = ?`, TokenKey("demo-cloud")).Scan(&at, &rt)
	if !strings.HasPrefix(at, "enc:") || !strings.HasPrefix(rt, "enc:") || strings.Contains(at, "at-secret") || strings.Contains(rt, "rt-secret") {
		t.Fatalf("stored in clear: %q %q", at, rt)
	}
	got := svc.loadToken("demo-cloud")
	if got == nil || got.AccessToken != "at-secret" || got.RefreshToken != "rt-secret" {
		t.Fatalf("load: %+v", got)
	}
	// Re-keying hides it (fail-closed, not garbage).
	svc.Key = func() []byte { return make([]byte, 32) }
	if got := svc.loadToken("demo-cloud"); got == nil || got.AccessToken != "" {
		t.Fatalf("wrong key must not open: %+v", got)
	}
}

func TestSingleflightRefresh(t *testing.T) {
	var hits int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q}`, srv.URL+"/authorize", srv.URL+"/token")
		case "/token":
			atomic.AddInt32(&hits, 1)
			time.Sleep(20 * time.Millisecond)
			fmt.Fprint(w, `{"access_token":"at-new","refresh_token":"rt-rotated","expires_in":3600,"token_type":"Bearer"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	_, svc, _, _ := setup(t)
	now := time.Now()
	svc.Now = func() time.Time { return now }
	app := App{Manifest: Manifest{ID: "demo-cloud", Driver: "oauth-mcp", Auth: Auth{AuthorizationServer: srv.URL}}}
	if err := svc.saveToken(app.ID, &tokenRow{AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: float64(now.Unix() - 10), HasExpires: true, AuthorizationServer: srv.URL}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make([]string, 8)
	errs := make([]string, 8)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = svc.freshAccessToken(context.Background(), app)
		}(i)
	}
	wg.Wait()
	if hits != 1 {
		t.Fatalf("token endpoint hit %d times, want 1 (singleflight)", hits)
	}
	for i := range results {
		if results[i] != "at-new" || errs[i] != "" {
			t.Fatalf("caller %d: %q %q", i, results[i], errs[i])
		}
	}
	got := svc.loadToken(app.ID)
	if got.AccessToken != "at-new" || got.RefreshToken != "rt-rotated" {
		t.Fatalf("rotated token not saved: %+v", got)
	}
}

func TestRefresh401StopsAndMarksReauth(t *testing.T) {
	var hits int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q}`, srv.URL+"/authorize", srv.URL+"/token")
		default:
			atomic.AddInt32(&hits, 1)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	_, svc, _, _ := setup(t)
	now := time.Now()
	svc.Now = func() time.Time { return now }
	app := App{Manifest: Manifest{ID: "demo-cloud", Driver: "oauth-mcp", Auth: Auth{AuthorizationServer: srv.URL}}}
	if err := svc.saveToken(app.ID, &tokenRow{AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: float64(now.Unix() - 10), HasExpires: true, AuthorizationServer: srv.URL}); err != nil {
		t.Fatal(err)
	}
	if _, code := svc.freshAccessToken(context.Background(), app); code != "reauth_required" {
		t.Fatalf("code %q", code)
	}
	if hits != 1 {
		t.Fatalf("401 retried: %d hits", hits)
	}
	// The next call does not touch the endpoint again and the state sticks.
	if _, code := svc.freshAccessToken(context.Background(), app); code != "reauth_required" {
		t.Fatalf("second code %q", code)
	}
	if hits != 1 {
		t.Fatalf("retried after reauth_required: %d hits", hits)
	}
	c := svc.getConnection(app.ID)
	if c == nil || c.Status != "reauth_required" {
		t.Fatalf("connection: %+v", c)
	}
}

func TestConnectPKCEAndCallback(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q}`, srv.URL+"/authorize", srv.URL+"/token")
		case "/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "the-code" || r.Form.Get("code_verifier") == "" {
				http.Error(w, "bad exchange", 400)
				return
			}
			fmt.Fprint(w, `{"access_token":"at-1","refresh_token":"rt-1","expires_in":3600,"token_type":"Bearer","scope":"repo.read"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	_, svc, db, _ := setup(t)
	app := App{Manifest: Manifest{
		ID: "demo-cloud", Name: "Demo", Driver: "oauth-mcp", Group: "cloud",
		Auth:     Auth{Kind: "oauth", ReadScopes: []string{"repo.read"}, WriteScopes: []string{"repo.write"}, AuthorizationServer: srv.URL},
		Endpoint: Endpoint{Kind: "remote-mcp", URL: "https://mcp.example.test/mcp"},
		RiskMap:  map[string]string{"items.list": "read"},
	}}
	st, err := svc.startConnect(context.Background(), app.Manifest, "")
	if err != nil {
		t.Fatal(err)
	}
	u := st.AuthorizationURL
	for _, want := range []string{"response_type=code", "code_challenge_method=S256", "code_challenge=", "state=", "scope=repo.read"} {
		if !strings.Contains(u, want) {
			t.Fatalf("authorization URL lacks %s: %s", want, u)
		}
	}
	if strings.Contains(u, "write") || strings.Contains(u, "offline_access") {
		t.Fatalf("authorization URL asks for more than readScopes: %s", u)
	}
	var verifier string
	db.QueryRow(`SELECT code_verifier FROM app_oauth_states WHERE state = ?`, st.State).Scan(&verifier)
	if len(verifier) < 43 {
		t.Fatalf("code_verifier too short: %d", len(verifier))
	}
	tok, code, err := svc.completeConnect(context.Background(), app.Manifest, "the-code", st.State)
	if err != nil || code != "" {
		t.Fatalf("callback: %s %v", code, err)
	}
	if tok.AccessToken != "at-1" {
		t.Fatalf("token: %+v", tok)
	}
	var stored string
	db.QueryRow(`SELECT access_token FROM mcp_oauth_tokens WHERE server_id = ?`, TokenKey("demo-cloud")).Scan(&stored)
	if !strings.HasPrefix(stored, "enc:") || strings.Contains(stored, "at-1") {
		t.Fatalf("token at rest: %q", stored)
	}
	// The state is one-time.
	if _, code, _ := svc.completeConnect(context.Background(), app.Manifest, "the-code", st.State); code != "invalid_state" {
		t.Fatalf("state reused: %q", code)
	}
}

func TestOAuthCallbackGetAndDynamicRedirectURI(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"authorization_endpoint":%q,"token_endpoint":%q}`, srv.URL+"/authorize", srv.URL+"/token")
		case "/token":
			fmt.Fprint(w, `{"access_token":"at-get","refresh_token":"rt-get","expires_in":3600,"token_type":"Bearer","scope":"repo.read"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "demo-cloud")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`{"schemaVersion":1,"id":"demo-cloud","name":"Demo Cloud","driver":"oauth-mcp","group":"cloud","auth":{"kind":"oauth","readScopes":["repo.read"],"writeScopes":[],"authorizationServer":%q,"pkce":"S256"},"endpoint":{"kind":"remote-mcp","url":"https://mcp.example.test/mcp"},"riskMap":{"items.list":"read"}}`, srv.URL)
	if err := os.WriteFile(filepath.Join(pkgDir, "app.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	reg, svc, db, _ := setup(t)
	svc.BundledDir = func() string { return dir }

	req := httptest.NewRequest("POST", "/api/apps/demo-cloud/connect", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:34567"
	req.Header.Set("Content-Type", "application/json")
	rec := doReq(t, reg, req)
	if rec.Code != 200 {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	var start map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	if start["redirectUri"] != "http://127.0.0.1:34567/api/apps/oauth/callback" {
		t.Fatalf("redirectUri = %v", start["redirectUri"])
	}
	state, _ := start["state"].(string)
	if state == "" {
		t.Fatal("missing state")
	}

	cbReq := httptest.NewRequest("GET", "/api/apps/oauth/callback?code=the-code&state="+state, nil)
	cbRec := doReq(t, reg, cbReq)
	if cbRec.Code != 200 || !strings.Contains(cbRec.Header().Get("Content-Type"), "text/html") || !strings.Contains(cbRec.Body.String(), "Connected Demo Cloud") {
		t.Fatalf("callback html: %d %s %s", cbRec.Code, cbRec.Header().Get("Content-Type"), cbRec.Body)
	}
	var stored string
	if err := db.QueryRow(`SELECT access_token FROM mcp_oauth_tokens WHERE server_id = ?`, TokenKey("demo-cloud")).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "enc:") || strings.Contains(stored, "at-get") {
		t.Fatalf("token not sealed: %q", stored)
	}
	app := findApp(t, listApps(t, reg, ""), "demo-cloud")
	if app["connected"] != true || app["connectedAt"] == "" {
		t.Fatalf("list after callback: %v", app)
	}

	// Replayed state is rejected.
	replayReq := httptest.NewRequest("GET", "/api/apps/oauth/callback?code=the-code&state="+state, nil)
	replayReq.Header.Set("Accept", "application/json")
	replayRec := doReq(t, reg, replayReq)
	if replayRec.Code != 400 || !strings.Contains(replayRec.Body.String(), "invalid_state") {
		t.Fatalf("replay: %d %s", replayRec.Code, replayRec.Body)
	}

	// Error query consumes state and responds 400.
	req2 := httptest.NewRequest("POST", "/api/apps/demo-cloud/connect", strings.NewReader(`{}`))
	req2.Host = "127.0.0.1:34567"
	req2.Header.Set("Content-Type", "application/json")
	rec2 := doReq(t, reg, req2)
	var start2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &start2)
	errReq := httptest.NewRequest("GET", "/api/apps/oauth/callback?error=access_denied&state="+start2["state"].(string), nil)
	errReq.Header.Set("Accept", "application/json")
	errRec := doReq(t, reg, errReq)
	if errRec.Code != 400 || !strings.Contains(errRec.Body.String(), "oauth_error") {
		t.Fatalf("oauth error: %d %s", errRec.Code, errRec.Body)
	}

	// JSON callback success path.
	req3 := httptest.NewRequest("POST", "/api/apps/demo-cloud/connect", strings.NewReader(`{}`))
	req3.Host = "127.0.0.1:34567"
	req3.Header.Set("Content-Type", "application/json")
	rec3 := doReq(t, reg, req3)
	var start3 map[string]any
	_ = json.Unmarshal(rec3.Body.Bytes(), &start3)
	jsonReq := httptest.NewRequest("GET", "/api/apps/oauth/callback?code=the-code&state="+start3["state"].(string), nil)
	jsonReq.Header.Set("Accept", "application/json")
	jsonRec := doReq(t, reg, jsonReq)
	if jsonRec.Code != 200 || !strings.Contains(jsonRec.Body.String(), `"connected":true`) {
		t.Fatalf("json callback: %d %s", jsonRec.Code, jsonRec.Body)
	}
}

func TestDisconnectClearsTokenAndConnection(t *testing.T) {
	reg, svc, db, _ := setup(t)
	if err := svc.saveToken("demo-cloud", &tokenRow{AccessToken: "at-1", TokenType: "Bearer"}); err != nil {
		t.Fatal(err)
	}
	svc.saveConnection("demo-cloud", map[string]any{"status": "connected", "connected_at": svc.nowISO()})
	if app := findApp(t, listApps(t, reg, ""), "demo-cloud"); app["connected"] != true {
		t.Fatalf("expected connected before disconnect: %v", app)
	}
	d := decode(t, routetest.Want(t, reg, "POST", "/api/apps/demo-cloud/disconnect", `{}`, 200))
	if d["connected"] != false || d["status"] != "not_connected" {
		t.Fatalf("disconnect: %v", d)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM mcp_oauth_tokens WHERE server_id = ?`, TokenKey("demo-cloud")).Scan(&n)
	if n != 0 {
		t.Fatalf("token not deleted: %d rows", n)
	}
	if app := findApp(t, listApps(t, reg, ""), "demo-cloud"); app["connected"] != false || app["status"] != "not_connected" {
		t.Fatalf("list after disconnect: %v", app)
	}
}

func TestUnavailableLocalDriversAreHonest(t *testing.T) {
	dir := t.TempDir()
	for id, body := range map[string]string{
		"vscode":         `{"schemaVersion":1,"id":"vscode","name":"VS Code","driver":"companion-ipc","group":"local","auth":{"kind":"local","readScopes":[],"writeScopes":[],"tcc":[]},"endpoint":{"kind":"ide-ipc","bundleId":"com.microsoft.VSCode","socketName":"alma-companion-vscode"},"riskMap":{"active_context":"read","apply_edit":"commit"}}`,
		"apple-calendar": `{"schemaVersion":1,"id":"apple-calendar","name":"Apple Calendar","driver":"native-bridge","group":"local","auth":{"kind":"local","readScopes":[],"writeScopes":[],"tcc":["calendar"]},"endpoint":{"kind":"native-bridge","bundleId":"com.apple.iCal","bridge":"caltool"},"riskMap":{"list_calendars":"read"}}`,
	} {
		p := filepath.Join(dir, id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "app.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg, svc, _, _ := setup(t)
	svc.BundledDir = func() string { return dir }
	svc.saveConnection("vscode", map[string]any{"status": "connected", "health": "ok"})

	apps := listApps(t, reg, "")
	for _, id := range []string{"vscode", "apple-calendar"} {
		a := findApp(t, apps, id)
		if a["connected"] != false || a["status"] != "unavailable" || a["authState"] != "unavailable" || a["health"] != "unavailable" {
			t.Fatalf("%s list: %v", id, a)
		}
		d := decode(t, routetest.Want(t, reg, "GET", "/api/apps/"+id+"/doctor", "", 200))
		if d["ok"] != false || d["code"] != "unavailable" || d["authState"] != "unavailable" || d["health"] != "unavailable" {
			t.Fatalf("%s doctor: %v", id, d)
		}
		c := decode(t, routetest.Want(t, reg, "GET", "/api/apps/"+id+"/context", "", 200))
		if c["available"] != false || c["code"] != "unavailable" {
			t.Fatalf("%s context: %v", id, c)
		}
	}
	w, err := routetest.Do(t, reg, "POST", "/api/apps/vscode/call", `{"verb":"active_context","input":{}}`)
	if err != nil || w.Code != 501 || !strings.Contains(w.Body.String(), "unavailable") {
		t.Fatalf("vscode read call: %d %s (%v)", w.Code, w.Body.String(), err)
	}
	w2, err := routetest.Do(t, reg, "POST", "/api/apps/vscode/call", `{"verb":"apply_edit","input":{}}`)
	if err != nil || w2.Code != 403 || !strings.Contains(w2.Body.String(), "not_implemented_m1") {
		t.Fatalf("vscode write call: %d %s (%v)", w2.Code, w2.Body.String(), err)
	}
}
