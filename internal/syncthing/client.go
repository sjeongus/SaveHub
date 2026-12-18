// Package syncthing is a minimal client for the Syncthing REST API.
package syncthing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client talks to one Syncthing instance.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New creates a client. Event long-polls use their own timeout.
func New(baseURL, apiKey string) *Client {
	return &Client{BaseURL: baseURL, APIKey: apiKey, HTTP: &http.Client{Timeout: 90 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, out any) error {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("syncthing %s %s: %s: %s", method, path, resp.Status, body)
	}
	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Ping checks /rest/system/ping.
func (c *Client) Ping(ctx context.Context) error {
	var r struct {
		Ping string `json:"ping"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/system/ping", nil, &r); err != nil {
		return err
	}
	if r.Ping != "pong" {
		return fmt.Errorf("unexpected ping response %q", r.Ping)
	}
	return nil
}

// Folder is a subset of a Syncthing folder config.
type Folder struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path"`
}

// Folders lists configured folders (/rest/config/folders).
func (c *Client) Folders(ctx context.Context) ([]Folder, error) {
	var f []Folder
	err := c.do(ctx, http.MethodGet, "/rest/config/folders", nil, &f)
	return f, err
}

// Scan asks Syncthing to rescan a folder (optionally a sub path) so pushed files
// propagate immediately instead of waiting for the periodic scan / watcher.
func (c *Client) Scan(ctx context.Context, folderID, sub string) error {
	q := url.Values{"folder": {folderID}}
	if sub != "" {
		q.Set("sub", sub)
	}
	return c.do(ctx, http.MethodPost, "/rest/db/scan", q, nil)
}

// Event is a Syncthing event.
type Event struct {
	ID   int             `json:"id"`
	Type string          `json:"type"`
	Time time.Time       `json:"time"`
	Data json.RawMessage `json:"data"`
}

// ItemFinishedData is the payload of ItemFinished.
type ItemFinishedData struct {
	Folder string  `json:"folder"`
	Item   string  `json:"item"`
	Type   string  `json:"type"`
	Action string  `json:"action"`
	Error  *string `json:"error"`
}

// FolderEventData covers FolderSummary/StateChanged/LocalIndexUpdated (folder only).
type FolderEventData struct {
	Folder string `json:"folder"`
	To     string `json:"to"`
}

// Events long-polls /rest/events once.
func (c *Client) Events(ctx context.Context, since int, types []string, timeout time.Duration) ([]Event, error) {
	q := url.Values{"since": {strconv.Itoa(since)}, "timeout": {strconv.Itoa(int(timeout.Seconds()))}}
	for _, t := range types {
		if q.Has("events") {
			q.Set("events", q.Get("events")+","+t)
		} else {
			q.Set("events", t)
		}
	}
	var ev []Event
	err := c.do(ctx, http.MethodGet, "/rest/events", q, &ev)
	return ev, err
}

// Handler receives a finished item: folder ID + folder-relative path, or an
// empty item meaning "something in this folder changed, rescan it".
type Handler func(folderID, item string)

// Subscribe runs until ctx is done, delivering ItemFinished items and folder
// idle transitions to h. It reconnects with backoff on errors.
func (c *Client) Subscribe(ctx context.Context, log *slog.Logger, h Handler) {
	since := 0
	// Skip historic events: start from the latest id.
	if ev, err := c.Events(ctx, 0, []string{"ItemFinished"}, 0); err == nil && len(ev) > 0 {
		since = ev[len(ev)-1].ID
	}
	backoff := time.Second
	types := []string{"ItemFinished", "StateChanged", "FolderSummary"}
	for ctx.Err() == nil {
		ev, err := c.Events(ctx, since, types, 60*time.Second)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Warn("syncthing events", "err", err, "retry_in", backoff)
			// Syncthing may have restarted, which resets event IDs; start over
			// (replayed events are harmless: ingestion is idempotent).
			since = 0
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < time.Minute {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		for _, e := range ev {
			if e.ID < since {
				since = 0 // syncthing restarted; ids reset
			}
			since = e.ID
			switch e.Type {
			case "ItemFinished":
				var d ItemFinishedData
				if json.Unmarshal(e.Data, &d) == nil && d.Error == nil && d.Type == "file" {
					h(d.Folder, d.Item)
				}
			case "StateChanged":
				var d FolderEventData
				if json.Unmarshal(e.Data, &d) == nil && d.To == "idle" {
					h(d.Folder, "")
				}
			}
		}
	}
}

// FolderConfig is the subset of /rest/config/folders/{id} SaveHub inspects.
type FolderConfig struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Path    string `json:"path"`
	Type    string `json:"type"` // sendreceive | sendonly | receiveonly | receiveencrypted
	Paused  bool   `json:"paused"`
	Devices []struct {
		DeviceID string `json:"deviceID"`
	} `json:"devices"`
}

// ErrFolderNotFound means Syncthing has no folder with that ID.
var ErrFolderNotFound = fmt.Errorf("folder not configured in syncthing")

// FolderConfig fetches one folder's configuration.
func (c *Client) FolderConfig(ctx context.Context, id string) (FolderConfig, error) {
	var f FolderConfig
	err := c.do(ctx, http.MethodGet, "/rest/config/folders/"+url.PathEscape(id), nil, &f)
	if err != nil && strings.Contains(err.Error(), "404") {
		return f, ErrFolderNotFound
	}
	return f, err
}

// MyID returns this Syncthing instance's device ID.
func (c *Client) MyID(ctx context.Context) (string, error) {
	var s struct {
		MyID string `json:"myID"`
	}
	err := c.do(ctx, http.MethodGet, "/rest/system/status", nil, &s)
	return s.MyID, err
}

// FolderStatus is the subset of /rest/db/status SaveHub inspects.
type FolderStatus struct {
	State          string `json:"state"`
	NeedTotalItems int    `json:"needTotalItems"`
	Errors         int    `json:"errors"`
}

// FolderStatus fetches the hub-side state of a folder.
func (c *Client) FolderStatus(ctx context.Context, id string) (FolderStatus, error) {
	var s FolderStatus
	err := c.do(ctx, http.MethodGet, "/rest/db/status", url.Values{"folder": {id}}, &s)
	return s, err
}

// Completion is the subset of /rest/db/completion SaveHub inspects.
type Completion struct {
	Completion  float64 `json:"completion"`
	NeedItems   int     `json:"needItems"`
	RemoteState string  `json:"remoteState"` // valid | unknown | notSharing | paused (Syncthing >= 1.21)
}

// Completion reports how far a remote device is with a folder.
func (c *Client) Completion(ctx context.Context, folder, device string) (Completion, error) {
	var r Completion
	err := c.do(ctx, http.MethodGet, "/rest/db/completion", url.Values{"folder": {folder}, "device": {device}}, &r)
	return r, err
}

// Readiness decides whether SaveHub may write into a device folder now.
// A folder is ready only when:
//   - Syncthing knows the folder and it is not paused,
//   - its type lets hub-side writes reach the device (sendreceive or sendonly),
//   - every remote device sharing it has sent its index (remoteState "valid"),
//     so the hub knows what the device already has, and
//   - the hub is idle and needs nothing from the remote (no pending uploads
//     from the device that a push could collide with).
//
// This protects migrations: SaveHub never pushes into a folder whose initial
// Syncthing sync with the device has not finished, which would otherwise make
// Syncthing turn the device's own save into a conflict copy.
func (c *Client) Readiness(ctx context.Context, folderID string) (bool, string) {
	f, err := c.FolderConfig(ctx, folderID)
	if err != nil {
		return false, err.Error()
	}
	if f.Paused {
		return false, "folder is paused"
	}
	if f.Type != "sendreceive" && f.Type != "sendonly" {
		return false, fmt.Sprintf("folder type %q cannot send hub writes (use Send & Receive)", f.Type)
	}
	my, err := c.MyID(ctx)
	if err != nil {
		return false, err.Error()
	}
	remotes := 0
	for _, d := range f.Devices {
		if d.DeviceID == my {
			continue
		}
		remotes++
		comp, err := c.Completion(ctx, folderID, d.DeviceID)
		if err != nil {
			return false, err.Error()
		}
		if comp.RemoteState != "" && comp.RemoteState != "valid" {
			return false, fmt.Sprintf("remote %s has not completed its index exchange (state %s)", shortID(d.DeviceID), comp.RemoteState)
		}
	}
	if remotes == 0 {
		return false, "folder is not shared with any remote device yet"
	}
	st, err := c.FolderStatus(ctx, folderID)
	if err != nil {
		return false, err.Error()
	}
	if st.State != "idle" {
		return false, "folder state is " + st.State
	}
	if st.NeedTotalItems > 0 {
		return false, fmt.Sprintf("hub still needs %d item(s) from the device", st.NeedTotalItems)
	}
	return true, ""
}

func shortID(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// ---------- configuration writes (used only by explicit, previewed migration steps) ----------

// DeviceConfig is a remote device as configured in Syncthing.
type DeviceConfig struct {
	DeviceID string `json:"deviceID"`
	Name     string `json:"name"`
}

// Devices lists configured devices (/rest/config/devices).
func (c *Client) Devices(ctx context.Context) ([]DeviceConfig, error) {
	var d []DeviceConfig
	err := c.do(ctx, http.MethodGet, "/rest/config/devices", nil, &d)
	return d, err
}

func (c *Client) send(ctx context.Context, method, path string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("syncthing %s %s: %s: %s", method, path, resp.Status, msg)
	}
	return nil
}

// NewFolder describes a folder SaveHub asks Syncthing to create.
type NewFolder struct {
	ID, Label, Path string
	DeviceIDs       []string // remote devices to share with (this instance is added automatically)
}

// AddFolder creates a Send & Receive folder starting from Syncthing's own
// folder defaults (so every unspecified option keeps the user's defaults).
func (c *Client) AddFolder(ctx context.Context, f NewFolder) error {
	var def map[string]any
	if err := c.do(ctx, http.MethodGet, "/rest/config/defaults/folder", nil, &def); err != nil {
		return fmt.Errorf("read folder defaults: %w", err)
	}
	my, err := c.MyID(ctx)
	if err != nil {
		return err
	}
	devs := []map[string]any{{"deviceID": my}}
	for _, d := range f.DeviceIDs {
		devs = append(devs, map[string]any{"deviceID": d})
	}
	def["id"], def["label"], def["path"], def["type"], def["devices"], def["paused"] = f.ID, f.Label, f.Path, "sendreceive", devs, false
	return c.send(ctx, http.MethodPost, "/rest/config/folders", def)
}

// SetFolderDevices replaces the device list of a folder with PATCH, leaving
// every other folder setting untouched.
func (c *Client) SetFolderDevices(ctx context.Context, folderID string, deviceIDs []string) error {
	devs := []map[string]any{}
	for _, d := range deviceIDs {
		devs = append(devs, map[string]any{"deviceID": d})
	}
	return c.send(ctx, http.MethodPatch, "/rest/config/folders/"+url.PathEscape(folderID), map[string]any{"devices": devs})
}

// ReadinessShared is Readiness for a folder deliberately shared by several
// devices (an adopted mesh folder): offline members are normal, so only the
// hub side must be idle with nothing pending.
func (c *Client) ReadinessShared(ctx context.Context, folderID string) (bool, string) {
	f, err := c.FolderConfig(ctx, folderID)
	if err != nil {
		return false, err.Error()
	}
	if f.Paused {
		return false, "folder is paused"
	}
	if f.Type != "sendreceive" && f.Type != "sendonly" {
		return false, fmt.Sprintf("folder type %q cannot send hub writes", f.Type)
	}
	st, err := c.FolderStatus(ctx, folderID)
	if err != nil {
		return false, err.Error()
	}
	if st.State != "idle" {
		return false, "folder state is " + st.State
	}
	if st.NeedTotalItems > 0 {
		return false, fmt.Sprintf("hub still needs %d item(s) from members", st.NeedTotalItems)
	}
	return true, ""
}

// Raw fetches any GET endpoint as raw JSON.
func (c *Client) Raw(ctx context.Context, path string) (json.RawMessage, error) {
	var m json.RawMessage
	err := c.do(ctx, http.MethodGet, path, nil, &m)
	return m, err
}

// Send issues a JSON request (PATCH/PUT/POST) against the REST API.
func (c *Client) Send(ctx context.Context, method, path string, body any) error {
	return c.send(ctx, method, path, body)
}
