package api

import (
	"context"
	"net/url"
)

type ConnectedApp struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Icon        string   `json:"icon"`
	Description string   `json:"description,omitempty"`
	Group       string   `json:"group"`
	Driver      string   `json:"driver"`
	BundleID    string   `json:"bundleId,omitempty"`
	Connected   bool     `json:"connected"`
	AuthState   string   `json:"authState"`
	Health      string   `json:"health"`
	Status      string   `json:"status"`
	Account     string   `json:"account,omitempty"`
	ConnectedAt string   `json:"connectedAt,omitempty"`
	Actions     []string `json:"actions"`
	Triggers    int      `json:"triggers"`
}

type ConnectedAppsResponse struct {
	Apps   []ConnectedApp `json:"apps"`
	Errors []string       `json:"errors"`
}

type ConnectedAppConnectResponse struct {
	AppID            string `json:"appId"`
	AuthorizationURL string `json:"authorizationUrl,omitempty"`
	State            string `json:"state,omitempty"`
	RedirectURI      string `json:"redirectUri,omitempty"`
	OK               bool   `json:"ok,omitempty"`
	Code             string `json:"code,omitempty"`
	AuthState        string `json:"authState,omitempty"`
	Health           string `json:"health,omitempty"`
	Error            string `json:"error,omitempty"`
}

type ConnectedAppDisconnectResponse struct {
	AppID     string `json:"appId"`
	Connected bool   `json:"connected"`
	AuthState string `json:"authState"`
	Status    string `json:"status"`
	Health    string `json:"health"`
}

type ConnectedAppDoctorResponse struct {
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

type ConnectedAppContext struct {
	AppID          string `json:"appId"`
	Available      bool   `json:"available"`
	Code           string `json:"code"`
	Error          string `json:"error,omitempty"`
	BundleID       string `json:"bundleId,omitempty"`
	AppName        string `json:"appName,omitempty"`
	WindowTitle    string `json:"windowTitle,omitempty"`
	FilePath       string `json:"filePath,omitempty"`
	Selection      string `json:"selection,omitempty"`
	LineRange      []int  `json:"lineRange,omitempty"`
	SnapshotSha256 string `json:"snapshotSha256,omitempty"`
	CGWindowID     int    `json:"cgWindowId,omitempty"`
}

func (c *Client) AppsList(ctx context.Context) ([]ConnectedApp, error) {
	var out ConnectedAppsResponse
	if err := c.do(ctx, "GET", "/api/apps", nil, &out); err != nil {
		return nil, err
	}
	return out.Apps, nil
}

func (c *Client) AppConnect(ctx context.Context, id string) (ConnectedAppConnectResponse, error) {
	var out ConnectedAppConnectResponse
	err := c.do(ctx, "POST", "/api/apps/"+url.PathEscape(id)+"/connect", map[string]any{}, &out)
	return out, err
}

func (c *Client) AppDisconnect(ctx context.Context, id string) (ConnectedAppDisconnectResponse, error) {
	var out ConnectedAppDisconnectResponse
	err := c.do(ctx, "POST", "/api/apps/"+url.PathEscape(id)+"/disconnect", map[string]any{}, &out)
	return out, err
}

func (c *Client) AppDoctor(ctx context.Context, id string) (ConnectedAppDoctorResponse, error) {
	var out ConnectedAppDoctorResponse
	err := c.do(ctx, "GET", "/api/apps/"+url.PathEscape(id)+"/doctor", nil, &out)
	return out, err
}

func (c *Client) AppContext(ctx context.Context, appOrBundle string) (ConnectedAppContext, error) {
	path := "/api/apps/context"
	if appOrBundle != "" {
		path += "?app=" + url.QueryEscape(appOrBundle)
	}
	var out ConnectedAppContext
	err := c.do(ctx, "GET", path, nil, &out)
	return out, err
}
