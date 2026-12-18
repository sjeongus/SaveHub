// Package syncthing is a minimal client for the Syncthing REST API.
package syncthing

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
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
