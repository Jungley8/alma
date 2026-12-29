package computeruse

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// ProbePermissions is the Connected Apps doctor probe: the daemon's
// non-blocking permission bits (AXBridge.isTrusted(prompt: false),
// SCPermissionProbe.check()). It never prompts for TCC permission. code is
// the daemon error code when the daemon did not answer ("" on success).
func (d *Driver) ProbePermissions(ctx context.Context) (map[string]any, string) {
	timeout := 2 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if left := time.Until(dl); left > 0 && left < timeout {
			timeout = left
		}
	}
	res, deferred := d.call(ctx, "permissions", jsonx.NewObject(), timeout)
	if deferred || res.err != nil {
		return nil, probeErrorCode(res)
	}
	return probeMap(res.data), ""
}

// ProbeActiveContext is the Connected Apps read-only context probe: the
// daemon's active_context command (AXDocument / selection / terminal tail),
// which reads the named bundle's window without activating it. Never steals
// focus. code is the daemon error code on failure ("" on success).
func (d *Driver) ProbeActiveContext(ctx context.Context, bundleID string) (map[string]any, string) {
	timeout := 500 * time.Millisecond
	if dl, ok := ctx.Deadline(); ok {
		if left := time.Until(dl); left > 0 && left < timeout {
			timeout = left
		}
	}
	args := jsonx.NewObject()
	if bundleID != "" {
		args.Set("bundleId", bundleID)
	}
	res, deferred := d.call(ctx, "active_context", args, timeout)
	if deferred || res.err != nil {
		return nil, probeErrorCode(res)
	}
	return probeMap(res.data), ""
}

func probeErrorCode(res result) string {
	if res.err != nil && res.err.HasCode {
		if s, ok := res.err.Code.(string); ok && s != "" {
			return s
		}
	}
	return "host_offline"
}

func probeMap(v any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	if m, ok := v.(map[string]any); ok {
		return m
	}
	b := jsonx.Marshal(v)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}
