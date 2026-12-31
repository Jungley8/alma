package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Fixed visible strings of the acceptance cards (word for word).
const (
	MsgNoPermission    = "缺少 macOS 辅助功能/自动化权限"
	MsgContextTimeout  = "上下文采集超时（>500ms）· 已中止"
	MsgNotImplemented  = "not_implemented_m1"
	MsgNotConnectedApp = "应用未连接"
)

func (s *Service) probeTimeout() time.Duration {
	if s.ProbeTimeout > 0 {
		return s.ProbeTimeout
	}
	return 450 * time.Millisecond
}

func (s *Service) localDevice() string {
	if s.LocalDeviceID != "" {
		return s.LocalDeviceID
	}
	return ""
}

// deviceOffline reports whether a request for outDevice must be answered
// host_offline because it names another Mac (M1 has no remote app host).
func (s *Service) deviceOffline(outDevice string) bool {
	if outDevice == "" {
		return false
	}
	local := s.localDevice()
	return local != "" && outDevice != local
}

// parseBody is express.json() for an optional body: empty is {}.
func parseBody(r *http.Request, body []byte, over bool) (*jsonx.Object, bool) {
	if len(body) == 0 {
		return jsonx.NewObject(), true
	}
	if o, ok := httpx.JSONBody(r, body, over); ok {
		return o, true
	}
	return jsonx.NewObject(), true
}

// ---- POST /api/apps/:id/connect ----

func (s *Service) connect(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	app, ok := s.find(w, r)
	if !ok {
		return nil
	}
	in, _ := parseBody(r, body, over)
	if app.Driver != "oauth-mcp" {
		// A local companion connects by being granted its TCC permissions:
		// answer with the doctor result (the same non-blocking probe).
		res := s.runDoctor(r.Context(), app, r.URL.Query().Get("deviceId"))
		o := res.object()
		o.Set("appId", app.ID)
		httpx.JSON(w, r, 200, o)
		return nil
	}
	redirect := strings.TrimSpace(jsStringFromAny(in.Val("redirectUri")))
	if redirect == "" {
		redirect = s.redirectURIForRequest(r)
	}
	st, err := s.startConnect(r.Context(), app.Manifest, redirect)
	if err != nil {
		writeErr(w, r, 502, "oauth_discovery_failed", err.Error())
		return nil
	}
	o := jsonx.NewObject()
	o.Set("appId", st.AppID)
	o.Set("authorizationUrl", st.AuthorizationURL)
	o.Set("state", st.State)
	o.Set("redirectUri", st.RedirectURI)
	if st.Resource != "" {
		o.Set("resource", st.Resource)
	}
	o.Set("expiresAt", st.ExpiresAt)
	httpx.JSON(w, r, 200, o)
	return nil
}

func jsStringFromAny(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// ---- POST /api/apps/:id/disconnect ----

func (s *Service) disconnect(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	app, ok := s.find(w, r)
	if !ok {
		return nil
	}
	s.deleteToken(app.ID)
	s.deleteOAuthStates(app.ID)
	s.saveConnection(app.ID, map[string]any{
		"status":       "not_connected",
		"account":      nil,
		"scopes":       nil,
		"last_error":   nil,
		"health":       "ok",
		"health_code":  nil,
		"connected_at": nil,
	})
	v := s.describe(app)
	o := jsonx.NewObject()
	o.Set("appId", app.ID)
	o.Set("connected", v.Connected)
	o.Set("authState", v.AuthState)
	o.Set("status", v.Status)
	o.Set("health", v.Health)
	httpx.JSON(w, r, 200, o)
	return nil
}

// ---- GET /api/apps/oauth/callback ----

func wantsJSON(r *http.Request) bool {
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

func sendOAuthPage(w http.ResponseWriter, r *http.Request, status int, ok bool, title, msg string) {
	accent := "#dc6b6b"
	if ok {
		accent = "#5ba692"
	}
	closeScript := ""
	if ok {
		closeScript = `<script>setTimeout(() => window.close(), 2500);</script>`
	}
	page := `<!DOCTYPE html><html><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>Alma - ` +
		html.EscapeString(title) +
		`</title><style>:root{--bg:#fff;--fg:#1a1a1a;--card:#fff;--bd:#e2e8f0;--muted:#64748b}@media(prefers-color-scheme:dark){:root{--bg:#282c34;--fg:#dcdfe4;--card:#21252b;--bd:#3e4451;--muted:#8b92a4}}*{margin:0;padding:0;box-sizing:border-box}body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;display:flex;justify-content:center;align-items:center;min-height:100vh;background:var(--bg);color:var(--fg)}.card{text-align:center;padding:44px 48px;background:var(--card);border:1px solid var(--bd);border-radius:16px;max-width:420px;box-shadow:0 4px 24px rgba(0,0,0,.06)}h1{font-size:20px;font-weight:600;margin-bottom:8px;color:` +
		accent +
		`}p{font-size:14px;color:var(--muted);line-height:1.5}</style></head><body><div class="card"><h1>` +
		html.EscapeString(title) + `</h1><p>` + html.EscapeString(msg) + `</p></div>` + closeScript + `</body></html>`
	httpx.Send(w, r, status, "text/html; charset=utf-8", []byte(page))
}

func (s *Service) oauthCallbackGet(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q := r.URL.Query()
	state := strings.TrimSpace(q.Get("state"))
	code := strings.TrimSpace(q.Get("code"))
	oauthErr := strings.TrimSpace(q.Get("error"))
	oauthErrDesc := strings.TrimSpace(q.Get("error_description"))
	jsonReply := wantsJSON(r)
	failCB := func(status int, errCode, msg string) {
		if jsonReply {
			writeErr(w, r, status, errCode, msg)
			return
		}
		sendOAuthPage(w, r, status, false, "Sign-in failed", msg)
	}
	if state == "" {
		failCB(400, "invalid_state", "Missing state parameter.")
		return nil
	}
	if oauthErr != "" {
		if st := s.takeOAuthState(state); st != nil {
			s.saveConnection(st.AppID, map[string]any{"last_error": "oauth_error"})
		}
		msg := "Authorization was not completed. Return to Alma and try again."
		if oauthErrDesc != "" && len(oauthErrDesc) <= 160 && !strings.ContainsAny(oauthErrDesc, "\r\n<>") {
			msg = oauthErrDesc
		}
		failCB(400, "oauth_error", msg)
		return nil
	}
	if code == "" {
		failCB(400, "invalid_argument", "Missing authorization code.")
		return nil
	}
	st := s.takeOAuthState(state)
	if st == nil {
		failCB(400, "invalid_state", "This sign-in link has expired or was already used. Return to Alma and try again.")
		return nil
	}
	app, ok := s.LoadRegistry().Find(st.AppID)
	if !ok {
		failCB(404, "app_not_found", "This app is no longer available.")
		return nil
	}
	if app.Driver != "oauth-mcp" {
		failCB(400, "not_oauth", "This app does not support browser sign-in.")
		return nil
	}
	tok, errCode, err := s.completeConnectWithState(r.Context(), app.Manifest, code, st)
	if err != nil {
		switch errCode {
		case "reauth_required":
			failCB(403, "reauth_required", "Sign-in was refused. Return to Alma and try again.")
		case "no_secret_store":
			failCB(500, "no_secret_store", ErrNoStorageKey.Error())
		case "invalid_state":
			failCB(400, "invalid_state", "This sign-in link has expired or was already used. Return to Alma and try again.")
		default:
			failCB(502, errCode, "Could not finish signing in. Return to Alma and try again.")
		}
		return nil
	}
	if jsonReply {
		o := jsonx.NewObject()
		o.Set("appId", app.ID)
		o.Set("connected", true)
		o.Set("authState", "connected")
		o.Set("status", "connected")
		o.Set("scopes", strings.Fields(tok.Scope))
		httpx.JSON(w, r, 200, o)
		return nil
	}
	sendOAuthPage(w, r, 200, true, "Connected", "Connected "+app.Name+". You can close this window and return to Alma.")
	return nil
}

// ---- POST /api/apps/:id/oauth/callback ----

func (s *Service) oauthCallback(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	app, ok := s.find(w, r)
	if !ok {
		return nil
	}
	if app.Driver != "oauth-mcp" {
		writeErr(w, r, 400, "not_oauth", "应用不是 OAuth 连接器")
		return nil
	}
	in, _ := parseBody(r, body, over)
	code := strings.TrimSpace(jsStringFromAny(in.Val("code")))
	state := strings.TrimSpace(jsStringFromAny(in.Val("state")))
	if code == "" || state == "" {
		writeErr(w, r, 400, "invalid_argument", "缺少 code 或 state")
		return nil
	}
	tok, errCode, err := s.completeConnect(r.Context(), app.Manifest, code, state)
	if err != nil {
		switch errCode {
		case "reauth_required":
			writeErr(w, r, 403, "reauth_required", err.Error())
		case "no_secret_store":
			writeErr(w, r, 500, "no_secret_store", ErrNoStorageKey.Error())
		case "invalid_state":
			writeErr(w, r, 400, "invalid_state", err.Error())
		default:
			writeErr(w, r, 502, errCode, err.Error())
		}
		return nil
	}
	o := jsonx.NewObject()
	o.Set("appId", app.ID)
	o.Set("connected", true)
	o.Set("authState", "connected")
	o.Set("status", "connected")
	o.Set("scopes", strings.Fields(tok.Scope))
	httpx.JSON(w, r, 200, o)
	return nil
}

// ---- GET /api/apps/:id/doctor ----

// DoctorResult is what GET /api/apps/:id/doctor answers. code is one of the
// fixed codes: ok | ax_not_granted | sc_not_granted | automation_denied |
// host_offline (local), or ok | needs_signin | reauth_required (cloud).
type DoctorResult struct {
	AppID     string         `json:"appId"`
	Driver    string         `json:"driver"`
	OK        bool           `json:"ok"`
	Code      string         `json:"code"`
	AuthState string         `json:"authState"`
	Health    string         `json:"health"`
	DeviceID  string         `json:"deviceId"`
	Checks    map[string]any `json:"checks"`
	Error     string         `json:"error,omitempty"`
}

func (d DoctorResult) object() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("appId", d.AppID)
	o.Set("driver", d.Driver)
	o.Set("ok", d.OK)
	o.Set("code", d.Code)
	o.Set("authState", d.AuthState)
	o.Set("health", d.Health)
	o.Set("deviceId", d.DeviceID)
	if d.Checks == nil {
		o.Set("checks", jsonx.NewObject())
	} else {
		o.Set("checks", d.Checks)
	}
	if d.Error != "" {
		o.Set("error", d.Error)
	}
	return o
}

func (s *Service) doctor(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	app, ok := s.find(w, r)
	if !ok {
		return nil
	}
	res := s.runDoctor(r.Context(), app, r.URL.Query().Get("deviceId"))
	httpx.JSON(w, r, 200, res.object())
	return nil
}

// runDoctor probes the app's health without prompting for anything: the
// local companion's TCC bits (non-blocking), or a cloud app's stored token.
// The result is also written to app_connections so the list stays current.
func (s *Service) runDoctor(ctx context.Context, app App, deviceID string) DoctorResult {
	res := DoctorResult{AppID: app.ID, Driver: app.Driver, DeviceID: deviceID, Checks: map[string]any{}}
	if res.DeviceID == "" {
		res.DeviceID = s.localDevice()
	}
	if s.deviceOffline(deviceID) {
		res.Code, res.AuthState, res.Health = "host_offline", "unavailable", "host_offline"
		return res
	}
	if !m1DriverAvailable(app) {
		res.OK, res.Code, res.AuthState, res.Health = false, "unavailable", "unavailable", "unavailable"
		s.saveConnection(app.ID, map[string]any{"status": "unavailable", "health": "unavailable", "health_code": "unavailable"})
		return res
	}
	if app.IsCloud() {
		v := s.describe(app)
		switch {
		case v.Connected:
			res.OK, res.Code, res.AuthState, res.Health = true, "ok", "connected", "ok"
		case v.AuthState == "reauth_required":
			res.Code, res.AuthState, res.Health = "reauth_required", "reauth_required", "unavailable"
		default:
			res.Code, res.AuthState, res.Health = "needs_signin", "not_connected", "ok"
		}
		return res
	}
	// Local companion: ask the daemon for its non-blocking permission bits.
	var checks map[string]any
	code := ""
	if s.Companion == nil {
		code = "host_offline"
	} else {
		pctx, cancel := context.WithTimeout(ctx, s.probeTimeout())
		checks, code = s.Companion.ProbePermissions(pctx)
		cancel()
	}
	if checks != nil {
		res.Checks = checks
	}
	if code != "" {
		// The daemon is not reachable (or does not run here): host_offline.
		res.Code, res.AuthState, res.Health = "host_offline", "unavailable", "host_offline"
		s.saveConnection(app.ID, map[string]any{"status": "unavailable", "health": "host_offline", "health_code": "host_offline"})
		return res
	}
	// Required TCC bits come from app.json auth.tcc; a local app without a
	// declared list only needs the daemon answering.
	want := app.Auth.TCC
	missing := ""
	if app.HasTCC("accessibility") && !truthy(checks["accessibility"]) {
		missing = "ax_not_granted"
	} else if app.HasTCC("screenCapture") && !truthy(checks["screen_recording"]) {
		missing = "sc_not_granted"
	} else if (app.HasTCC("automation") || app.HasTCC("calendar")) && !truthy(checks["automation"]) && !truthy(checks["calendar"]) && !truthy(checks["eventkit"]) {
		missing = "automation_denied"
	}
	_ = want
	if missing != "" {
		res.OK = false
		res.Code = missing
		res.AuthState = "needs_permission"
		res.Health = "needs_permission"
		res.Error = MsgNoPermission
		s.saveConnection(app.ID, map[string]any{"status": "needs_permission", "health": "needs_permission", "health_code": missing})
		return res
	}
	res.OK, res.Code, res.AuthState, res.Health = true, "ok", "connected", "ok"
	s.saveConnection(app.ID, map[string]any{
		"status": "connected", "health": "ok", "health_code": nil,
		"last_error": nil, "connected_at": s.nowISO(),
	})
	return res
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1"
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	}
	return false
}

// ---- GET /api/apps/:id/context ----

func (s *Service) context(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	app, ok := s.find(w, r)
	if !ok {
		return nil
	}
	o := s.contextFor(r.Context(), app, r.URL.Query().Get("deviceId"))
	httpx.JSON(w, r, 200, o)
	return nil
}

// contextAny answers GET /api/apps/context: the context of whatever window
// is frontmost (no app id). The companion names the bundle it read; the
// registry maps that bundle to a registered app when one declares it.
func (s *Service) contextAny(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	q := r.URL.Query()
	bundleID := strings.TrimSpace(q.Get("bundleId"))
	if bundleID == "" {
		bundleID = strings.TrimSpace(q.Get("app"))
	}
	reg := s.LoadRegistry()
	if bundleID != "" {
		if a, ok := findByIdOrBundle(reg, bundleID); ok {
			httpx.JSON(w, r, 200, s.contextFor(r.Context(), a, q.Get("deviceId")))
			return nil
		}
	}
	o := jsonx.NewObject()
	o.Set("appId", "")
	o.Set("available", false)
	if s.deviceOffline(q.Get("deviceId")) {
		o.Set("code", "host_offline")
		httpx.JSON(w, r, 200, o)
		return nil
	}
	if s.Companion == nil {
		o.Set("code", "host_offline")
		httpx.JSON(w, r, 200, o)
		return nil
	}
	pctx, cancel := context.WithTimeout(r.Context(), s.probeTimeout())
	data, code := s.Companion.ProbeActiveContext(pctx, bundleID)
	cancel()
	if code != "" {
		o.Set("code", contextErrorCode(code))
		if ce := contextErrorMessage(code); ce != "" {
			o.Set("error", ce)
		}
		httpx.JSON(w, r, 200, o)
		return nil
	}
	for k, v := range data {
		if k == "appId" || k == "available" || k == "code" {
			continue
		}
		o.Set(k, v)
	}
	if bid, ok := data["bundleId"].(string); ok {
		if a, found := findByIdOrBundle(reg, bid); found {
			o.Set("appId", a.ID)
		}
	}
	o.Set("available", true)
	o.Set("code", "ok")
	httpx.JSON(w, r, 200, o)
	return nil
}

// findByIdOrBundle finds an app by id, or one whose endpoint declares the
// bundle id.
func findByIdOrBundle(reg Registry, idOrBundle string) (App, bool) {
	if a, ok := reg.Find(idOrBundle); ok {
		return a, true
	}
	for _, a := range reg.Apps {
		if a.Endpoint.BundleID != "" && strings.EqualFold(a.Endpoint.BundleID, idOrBundle) {
			return a, true
		}
	}
	return App{}, false
}

func contextErrorCode(code string) string {
	switch code {
	case "timeout", "deadline_exceeded", "context_timeout":
		return "context_timeout"
	case "ax_not_granted", "sc_not_granted", "automation_denied":
		return code
	}
	return "host_offline"
}

func contextErrorMessage(code string) string {
	switch contextErrorCode(code) {
	case "context_timeout":
		return MsgContextTimeout
	case "ax_not_granted", "sc_not_granted", "automation_denied":
		return MsgNoPermission
	}
	return ""
}

// contextFor gathers the app's read-only context (active window, file path,
// selection …) within the 500ms budget. A failure is a structured answer,
// not an error status: available=false plus the fixed code.
func (s *Service) contextFor(ctx context.Context, app App, deviceID string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("appId", app.ID)
	o.Set("available", false)
	if s.deviceOffline(deviceID) {
		o.Set("code", "host_offline")
		return o
	}
	if app.IsCloud() {
		o.Set("code", "unsupported_driver")
		return o
	}
	if app.Driver != "macos-cu" {
		o.Set("code", "unavailable")
		return o
	}
	if s.Companion == nil {
		o.Set("code", "host_offline")
		return o
	}
	start := s.now()
	pctx, cancel := context.WithTimeout(ctx, s.probeTimeout())
	data, code := s.Companion.ProbeActiveContext(pctx, app.Endpoint.BundleID)
	cancel()
	elapsed := s.now().Sub(start)
	o.Set("elapsedMs", elapsed.Milliseconds())
	if code != "" {
		o.Set("code", contextErrorCode(code))
		if msg := contextErrorMessage(code); msg != "" {
			o.Set("error", msg)
		}
		return o
	}
	for k, v := range data {
		if k == "appId" || k == "available" || k == "code" {
			continue
		}
		o.Set(k, v)
	}
	o.Set("available", true)
	o.Set("code", "ok")
	return o
}

// ---- POST /api/apps/:id/call ----

func (s *Service) call(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	app, ok := s.find(w, r)
	if !ok {
		return nil
	}
	in, ok := httpx.JSONBody(r, body, over)
	if !ok {
		writeErr(w, r, 400, "invalid_argument", "请求体必须是 JSON 对象")
		return nil
	}
	verb := strings.TrimSpace(jsStringFromAny(in.Val("verb")))
	if verb == "" {
		verb = strings.TrimSpace(jsStringFromAny(in.Val("action")))
	}
	if verb == "" {
		writeErr(w, r, 400, "invalid_argument", "缺少 verb")
		return nil
	}
	caller := "api"
	if r.Header.Get("X-Alma-Thread-Id") != "" || r.Header.Get("X-Alma-Turn-Token") != "" {
		caller = "chat"
	}
	risk := app.RiskOf(verb)
	if risk != "read" {
		// M1 is read-only: draft/commit — and any undeclared verb — stop here.
		s.audit(app.ID, verb, risk, "denied_not_implemented_m1", caller)
		writeErr(w, r, 403, MsgNotImplemented, MsgNotImplemented)
		return nil
	}
	if app.IsCloud() {
		s.callCloud(w, r, app, verb, in, caller)
		return nil
	}
	if !m1DriverAvailable(app) {
		s.audit(app.ID, verb, risk, "unavailable", caller)
		writeErr(w, r, 501, "unavailable", MsgNotImplemented)
		return nil
	}
	// Local companion read: the same active-window context bridge.
	if s.Companion == nil {
		s.audit(app.ID, verb, risk, "host_offline", caller)
		writeErr(w, r, 503, "host_offline", "宿主离线")
		return nil
	}
	pctx, cancel := context.WithTimeout(r.Context(), s.probeTimeout())
	data, code := s.Companion.ProbeActiveContext(pctx, app.Endpoint.BundleID)
	cancel()
	if code != "" {
		outcome := "host_offline"
		status, msg := 503, "宿主离线"
		switch code {
		case "timeout", "deadline_exceeded", "context_timeout":
			outcome, status, msg = "context_timeout", 504, MsgContextTimeout
		case "ax_not_granted", "sc_not_granted", "automation_denied":
			outcome, status, msg = code, 403, MsgNoPermission
		}
		s.audit(app.ID, verb, risk, outcome, caller)
		writeErr(w, r, status, codeOr(code, "host_offline"), msg)
		return nil
	}
	s.audit(app.ID, verb, risk, "ok", caller)
	o := jsonx.NewObject()
	o.Set("appId", app.ID)
	o.Set("verb", verb)
	o.Set("risk", "read")
	o.Set("ok", true)
	o.Set("result", data)
	httpx.JSON(w, r, 200, o)
	return nil
}

func codeOr(code, fallback string) string {
	switch code {
	case "timeout", "deadline_exceeded":
		return fallback
	}
	if code == "" {
		return fallback
	}
	return code
}

// callCloud runs one read verb of a cloud (oauth-mcp) app: the access token
// is refreshed first when expired (singleflight), then a JSON-RPC
// tools/call goes to the app's remote MCP endpoint. 401/403 marks the
// connection reauth_required and is not retried.
func (s *Service) callCloud(w http.ResponseWriter, r *http.Request, app App, verb string, in *jsonx.Object, caller string) {
	token, errCode := s.freshAccessToken(r.Context(), app)
	if errCode != "" || token == "" {
		status := 401
		if errCode == "refresh_failed" || errCode == "timeout" {
			status = 502
		}
		s.audit(app.ID, verb, "read", errCode, caller)
		writeErr(w, r, status, errCode, MsgNotConnectedApp)
		return
	}
	endpoint := app.Endpoint.URL
	if endpoint == "" {
		s.audit(app.ID, verb, "read", "no_endpoint", caller)
		writeErr(w, r, 502, "no_endpoint", "应用未声明 endpoint")
		return
	}
	args := in.Val("input")
	if args == nil {
		args = jsonx.NewObject()
	}
	payload := jsonx.NewObject()
	payload.Set("jsonrpc", "2.0")
	payload.Set("id", 1)
	payload.Set("method", "tools/call")
	params := jsonx.NewObject()
	params.Set("name", verb)
	params.Set("arguments", args)
	payload.Set("payload", nil)
	payload.Delete("payload")
	payload.Set("params", params)
	b := jsonx.Marshal(payload)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		writeErr(w, r, 502, "upstream_error", err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.httpClient().Do(req)
	if err != nil {
		s.audit(app.ID, verb, "read", "upstream_error", caller)
		writeErr(w, r, 502, "upstream_error", "远端应用不可达")
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		s.saveConnection(app.ID, map[string]any{"status": "reauth_required", "last_error": "reauth_required", "health": "unavailable", "health_code": "reauth_required"})
		s.audit(app.ID, verb, "read", "reauth_required", caller)
		writeErr(w, r, 401, "reauth_required", "需要重新登录")
		return
	}
	if resp.StatusCode != 200 {
		s.audit(app.ID, verb, "read", "upstream_error", caller)
		writeErr(w, r, 502, "upstream_error", "远端应用返回错误")
		return
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		writeErr(w, r, 502, "upstream_error", "远端应用返回了无效 JSON")
		return
	}
	if e, has := parsed["error"]; has && e != nil {
		writeErr(w, r, 502, "upstream_error", "远端应用拒绝了调用")
		return
	}
	s.audit(app.ID, verb, "read", "ok", caller)
	o := jsonx.NewObject()
	o.Set("appId", app.ID)
	o.Set("verb", verb)
	o.Set("risk", "read")
	o.Set("ok", true)
	if result, has := parsed["result"]; has {
		o.Set("result", result)
	}
	httpx.JSON(w, r, 200, o)
}
