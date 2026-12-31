// Package apps is the Connected Apps registry and read-only gateway
// (server-go/internal/apps):
//
//   - a registry of the bundled app packages (bundled-apps/<id>/app.json)
//     and the user's own packages (~/.config/alma/apps/<id>/app.json),
//     each declaring exactly one driver (single track, no fallback);
//   - the connection state (app_connections) and OAuth tokens kept under
//     the fixed primary key "app:<appId>" in mcp_oauth_tokens, sealed with
//     ALMA_SAFE_STORAGE_KEY (fail-closed: never a plaintext token);
//   - the /api/apps routes the `alma app` CLI calls: list, connect, doctor,
//     context and call. M1 is read-only: a call whose risk is not "read"
//     (or that no riskMap declares) answers 403 not_implemented_m1.
package apps

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Drivers is the closed driver enum. An app.json declares exactly one.
var Drivers = []string{"oauth-mcp", "stdio-mcp", "companion-ipc", "browser-iab", "macos-cu", "native-bridge"}

// ValidDriver reports whether d is one of the six drivers.
func ValidDriver(d string) bool {
	for _, x := range Drivers {
		if x == d {
			return true
		}
	}
	return false
}

// Risks is the closed risk enum of a verb in riskMap.
var Risks = []string{"read", "draft", "commit"}

// Fixed, visible error strings of the acceptance cards. They must stay
// word for word (review card A1/A2).
func missingFieldError(appID, field string) error {
	return fmt.Errorf("应用包声明缺失必需字段: %s.%s", appID, field)
}

func driverConflictError(appID, a, b string) error {
	return fmt.Errorf("驱动声明冲突: %s 同时声明 %s 与 %s", appID, a, b)
}

// Auth is app.json's auth block.
type Auth struct {
	Kind                string   `json:"kind"`
	ReadScopes          []string `json:"readScopes"`
	WriteScopes         []string `json:"writeScopes"`
	Resource            string   `json:"resource,omitempty"`
	AuthorizationServer string   `json:"authorizationServer,omitempty"`
	PKCE                string   `json:"pkce,omitempty"`
	TCC                 []string `json:"tcc,omitempty"`
}

// Endpoint is app.json's endpoint block: where the driver reaches the app.
type Endpoint struct {
	Kind       string   `json:"kind"`
	URL        string   `json:"url,omitempty"`
	Command    string   `json:"command,omitempty"`
	Args       []string `json:"args,omitempty"`
	BundleID   string   `json:"bundleId,omitempty"`
	SocketName string   `json:"socketName,omitempty"`
	Origin     string   `json:"origin,omitempty"`
	Bridge     string   `json:"bridge,omitempty"`
}

// Manifest is one parsed app.json.
type Manifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Icon          string            `json:"icon"`
	Group         string            `json:"group"` // local | cloud
	Driver        string            `json:"driver"`
	Auth          Auth              `json:"auth"`
	Endpoint      Endpoint          `json:"endpoint"`
	RiskMap       map[string]string `json:"riskMap"`
	Triggers      []json.RawMessage `json:"triggers,omitempty"`
	Intents       []json.RawMessage `json:"intents,omitempty"`
}

// IsCloud reports whether the app's driver is a cloud connector.
func (m Manifest) IsCloud() bool { return m.Driver == "oauth-mcp" }

// RiskOf is the risk of a verb. A verb riskMap does not declare is commit:
// an unknown action is never silently treated as read (Fail-Closed).
func (m Manifest) RiskOf(verb string) string {
	r, ok := m.RiskMap[verb]
	if !ok || r == "" {
		return "commit"
	}
	switch r {
	case "read", "draft", "commit":
		return r
	}
	return "commit"
}

// Verbs lists the verbs riskMap declares, sorted.
func (m Manifest) Verbs() []string {
	out := make([]string, 0, len(m.RiskMap))
	for k := range m.RiskMap {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// HasTCC reports whether the local app's auth block requires the named
// TCC permission ("accessibility", "screenCapture", "calendar", "automation").
func (m Manifest) HasTCC(name string) bool {
	for _, t := range m.Auth.TCC {
		if strings.EqualFold(t, name) {
			return true
		}
	}
	return false
}

// ParseManifest validates and decodes one app.json. dir names the package
// directory (its base name is the appId when id is absent, for the message).
func ParseManifest(dir string, raw []byte) (Manifest, error) {
	var m Manifest
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return m, fmt.Errorf("应用包声明无法解析: %s: %v", filepath.Base(dir), err)
	}
	appID := strings.TrimSpace(jsString(top["id"]))
	if appID == "" {
		appID = filepath.Base(dir)
	}
	for _, f := range []string{"id", "name"} {
		if strings.TrimSpace(jsString(top[f])) == "" {
			return m, missingFieldError(appID, f)
		}
	}
	driver, err := parseDriver(top, appID)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("应用包声明无法解析: %s: %v", appID, err)
	}
	m.ID = appID
	m.Driver = driver
	if m.Group == "" {
		if m.IsCloud() {
			m.Group = "cloud"
		} else {
			m.Group = "local"
		}
	}
	if m.Group != "local" && m.Group != "cloud" {
		return m, fmt.Errorf("应用包声明非法字段: %s.group", appID)
	}
	if m.RiskMap == nil {
		m.RiskMap = map[string]string{}
	}
	return m, nil
}

// parseDriver reads the single driver declaration. More than one value —
// a driver array, a second driver field, a fallback — is the conflict the
// review card A2 rejects.
func parseDriver(top map[string]json.RawMessage, appID string) (string, error) {
	rawDriver, ok := top["driver"]
	if !ok || string(rawDriver) == "null" {
		return "", missingFieldError(appID, "driver")
	}
	driver := strings.TrimSpace(jsString(rawDriver))
	if driver == "" {
		// Not a single string: an array or object declares several drivers.
		var arr []string
		if err := json.Unmarshal(rawDriver, &arr); err == nil && len(arr) > 0 {
			driver = strings.TrimSpace(arr[0])
			for _, x := range arr[1:] {
				if x = strings.TrimSpace(x); x != "" && x != driver {
					return "", driverConflictError(appID, driver, x)
				}
			}
		} else {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(rawDriver, &obj); err == nil {
				vals := make([]string, 0, len(obj))
				for _, k := range sortedKeys(obj) {
					if v := strings.TrimSpace(jsString(obj[k])); v != "" {
						vals = append(vals, v)
					}
				}
				if len(vals) > 0 {
					driver = vals[0]
					for _, x := range vals[1:] {
						if x != driver {
							return "", driverConflictError(appID, driver, x)
						}
					}
				}
			}
		}
	}
	if driver == "" {
		return "", fmt.Errorf("驱动声明非法: %s.driver", appID)
	}
	if !ValidDriver(driver) {
		return "", fmt.Errorf("驱动声明非法: %s.%s", appID, driver)
	}
	// A second driver field or a fallback list is a dual-track declaration.
	for _, alt := range []string{"fallback", "fallbackDriver", "secondaryDriver"} {
		if s := strings.TrimSpace(jsString(top[alt])); s != "" && s != driver {
			return "", driverConflictError(appID, driver, s)
		}
	}
	if raw, ok := top["drivers"]; ok {
		var arr []string
		if err := json.Unmarshal(raw, &arr); err == nil {
			for _, x := range arr {
				if x = strings.TrimSpace(x); x != "" && x != driver {
					return "", driverConflictError(appID, driver, x)
				}
				// A drivers list that repeats the same driver is fine; one
				// that adds another is caught above.
			}
		}
	}
	return driver, nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// jsString reads a JSON raw value as a string ("" for anything else).
func jsString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}
