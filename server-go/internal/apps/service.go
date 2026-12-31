package apps

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// Group is the route group's kill-switch name (ALMA_GO_ROUTES).
const Group = "apps"

// Companion is the local macOS companion probe: the computer-use daemon's
// non-blocking permission check and read-only active-window context. It
// never prompts for TCC permission (doctor) and never steals focus.
type Companion interface {
	// ProbePermissions answers the daemon's permissions payload
	// (accessibility, screen_recording). code is the daemon's error code
	// when the probe did not answer ("" with the payload on success).
	ProbePermissions(ctx context.Context) (checks map[string]any, code string)
	// ProbeActiveContext answers the daemon's active_context payload for a
	// bundle id. Never activates a window.
	ProbeActiveContext(ctx context.Context, bundleID string) (data map[string]any, code string)
}

// Service serves the /api/apps routes.
type Service struct {
	// DB returns the open database (nil until it is open).
	DB func() *sql.DB
	// Key is ALMA_SAFE_STORAGE_KEY's 32-byte key; nil without one, which
	// makes every credential write fail closed.
	Key func() []byte
	// BundledDir and UserDir name the package directories; nil picks the
	// defaults (ResolveBundledDir, UserAppsDir).
	BundledDir func() string
	UserDir    func() string
	// Companion is the local macOS probe (nil: every local probe is
	// host_offline).
	Companion Companion
	// Now is the clock (tests set it).
	Now func() time.Time
	// HTTP is the client used for OAuth discovery and token calls.
	HTTP *http.Client
	// Getenv reads an environment override (tests set it).
	Getenv func(string) string
	// RedirectURI is the OAuth redirect (default the local server route).
	RedirectURI string
	// LocalURL returns the server's base URL when a request has no Host.
	LocalURL func() string
	// LocalDeviceID is this host's device id: a doctor/context request
	// naming another device gets host_offline (M1 has no remote host for
	// apps).
	LocalDeviceID string
	// ProbeTimeout bounds a companion probe (default 500ms: card A3).
	ProbeTimeout time.Duration

	refMu   sync.Mutex
	flights map[string]*refreshFlight
}

// StorageKey is set by the server (ALMA_SAFE_STORAGE_KEY), like
// mcpoauth.StorageKey.
func getenv(k string) string { return os.Getenv(k) }

func (s *Service) bundledDir() string {
	if s.BundledDir != nil {
		return s.BundledDir()
	}
	return ResolveBundledDir()
}

func (s *Service) userDir() string {
	if s.UserDir != nil {
		return s.UserDir()
	}
	return UserAppsDir()
}

func (s *Service) getenvOr(k string) string {
	if s.Getenv != nil {
		return s.Getenv(k)
	}
	return getenv(k)
}

// LoadRegistry reads the bundled and user packages fresh: the registry is
// tiny (a handful of app.json files) and a package edit takes effect
// without a restart.
func (s *Service) LoadRegistry() Registry {
	return LoadRegistry(s.bundledDir(), s.userDir())
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "appc_" + hex.EncodeToString(b)
}

// m1DriverAvailable reports whether a driver has a live bridge in M1.
// companion-ipc (VS Code) and native-bridge (caltool) are deferred to M1.5/M2.
func m1DriverAvailable(a App) bool {
	switch a.Driver {
	case "oauth-mcp", "macos-cu":
		return true
	}
	return false
}

// Register adds the group's routes.
func (s *Service) Register(r *router.Registry) {
	r.Handle(http.MethodGet, "/api/apps", Group, false, s.list)
	r.Handle(http.MethodGet, "/api/apps/context", Group, false, s.contextAny)
	r.Handle(http.MethodGet, "/api/apps/oauth/callback", Group, false, s.oauthCallbackGet)
	r.Handle(http.MethodPost, "/api/apps/:id/connect", Group, true, s.connect)
	r.Handle(http.MethodPost, "/api/apps/:id/disconnect", Group, true, s.disconnect)
	r.Handle(http.MethodPost, "/api/apps/:id/oauth/callback", Group, true, s.oauthCallback)
	r.Handle(http.MethodGet, "/api/apps/:id/doctor", Group, false, s.doctor)
	r.Handle(http.MethodGet, "/api/apps/:id/context", Group, false, s.context)
	r.Handle(http.MethodPost, "/api/apps/:id/call", Group, true, s.call)
}

// appView is one app in GET /api/apps.
type appView struct {
	App         App
	Connected   bool
	AuthState   string // not_connected | connected | reauth_required | needs_permission | unavailable
	Health      string // ok | needs_permission | host_offline | unavailable
	Status      string // connected | not_connected | needs_reauth | needs_permission | unavailable
	Account     string
	ConnectedAt string
}

// describe computes an app's connection state from the manifest and the
// stored connection/token (never a network call: GET /api/apps is fast).
func (s *Service) describe(a App) appView {
	if !m1DriverAvailable(a) {
		return appView{App: a, Connected: false, AuthState: "unavailable", Health: "unavailable", Status: "unavailable"}
	}
	v := appView{App: a, AuthState: "not_connected", Health: "ok", Status: "not_connected"}
	conn := s.getConnection(a.ID)
	if conn != nil {
		v.Account = conn.Account
		v.ConnectedAt = conn.ConnectedAt
		switch conn.Health {
		case "needs_permission", "host_offline", "unavailable":
			v.Health = conn.Health
		}
		switch conn.Status {
		case "reauth_required":
			v.AuthState, v.Status, v.Connected = "reauth_required", "needs_reauth", false
		case "needs_permission":
			v.AuthState, v.Status, v.Connected = "needs_permission", "needs_permission", false
			if v.Health == "ok" {
				v.Health = "needs_permission"
			}
		case "unavailable":
			v.AuthState, v.Status, v.Connected = "unavailable", "unavailable", false
			if v.Health == "ok" {
				v.Health = "unavailable"
			}
		}
	}
	if a.IsCloud() {
		if v.AuthState != "reauth_required" {
			if tok := s.loadToken(a.ID); tok != nil && tok.AccessToken != "" {
				v.Connected, v.AuthState, v.Status = true, "connected", "connected"
			}
		}
		return v
	}
	// Local companion: granted permissions make it connected.
	if conn != nil && conn.Status == "connected" {
		v.Connected, v.AuthState, v.Status = true, "connected", "connected"
	}
	return v
}

func (v appView) object() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("id", v.App.ID)
	o.Set("name", v.App.Name)
	o.Set("icon", v.App.Icon)
	if v.App.Description != "" {
		o.Set("description", v.App.Description)
	}
	o.Set("group", v.App.Group)
	o.Set("driver", v.App.Driver)
	if v.App.Endpoint.BundleID != "" {
		o.Set("bundleId", v.App.Endpoint.BundleID)
	}
	o.Set("connected", v.Connected)
	o.Set("authState", v.AuthState)
	o.Set("health", v.Health)
	o.Set("status", v.Status)
	if v.Account != "" {
		o.Set("account", v.Account)
	}
	if v.Connected && v.ConnectedAt != "" {
		o.Set("connectedAt", v.ConnectedAt)
	}
	actions := v.App.Verbs()
	if actions == nil {
		actions = []string{}
	}
	o.Set("actions", actions)
	o.Set("triggers", len(v.App.Triggers))
	return o
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	reg := s.LoadRegistry()
	onlyConnected := false
	switch strings.ToLower(r.URL.Query().Get("connected")) {
	case "1", "true", "yes":
		onlyConnected = true
	}
	list := make([]any, 0, len(reg.Apps))
	for _, a := range reg.Apps {
		v := s.describe(a)
		if onlyConnected && !v.Connected {
			continue
		}
		list = append(list, v.object())
	}
	errs := make([]any, 0, len(reg.Errors))
	for _, e := range reg.Errors {
		errs = append(errs, e)
	}
	out := jsonx.NewObject()
	out.Set("apps", list)
	out.Set("errors", errs)
	httpx.JSON(w, r, 200, out)
	return nil
}

// find returns the registered app by id, or answers 404 and false.
func (s *Service) find(w http.ResponseWriter, r *http.Request) (App, bool) {
	id := router.Param(r, "id")
	reg := s.LoadRegistry()
	if a, ok := reg.Find(id); ok {
		return a, true
	}
	// A package that failed validation keeps its fixed error text.
	for _, e := range reg.Errors {
		if strings.HasPrefix(e, "应用包声明缺失必需字段: "+id+".") || strings.HasPrefix(e, "驱动声明冲突: "+id+" ") {
			writeErr(w, r, 400, "invalid_app_manifest", e)
			return App{}, false
		}
	}
	writeErr(w, r, 404, "app_not_found", "应用不存在: "+id)
	return App{}, false
}

func writeErr(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	o := jsonx.NewObject()
	o.Set("error", msg)
	o.Set("code", code)
	httpx.JSON(w, r, status, o)
}
