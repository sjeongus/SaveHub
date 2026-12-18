package syncthing

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// PendingDevice is a remote device that tried to connect but is not configured.
type PendingDevice struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Address string    `json:"address"`
	Time    time.Time `json:"time"`
}

// PendingDevices lists devices waiting to be accepted (/rest/cluster/pending/devices).
func (c *Client) PendingDevices(ctx context.Context) ([]PendingDevice, error) {
	var m map[string]struct {
		Time    time.Time `json:"time"`
		Name    string    `json:"name"`
		Address string    `json:"address"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/cluster/pending/devices", nil, &m); err != nil {
		return nil, err
	}
	out := []PendingDevice{}
	for id, v := range m {
		out = append(out, PendingDevice{ID: id, Name: v.Name, Address: v.Address, Time: v.Time})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

// PendingFolder is a folder a remote device offers that is not configured here.
type PendingFolder struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	OfferedBy string    `json:"offered_by"`
	Time      time.Time `json:"time"`
}

// PendingFolders lists folder offers (/rest/cluster/pending/folders).
func (c *Client) PendingFolders(ctx context.Context) ([]PendingFolder, error) {
	var m map[string]struct {
		OfferedBy map[string]struct {
			Time  time.Time `json:"time"`
			Label string    `json:"label"`
		} `json:"offeredBy"`
	}
	if err := c.do(ctx, http.MethodGet, "/rest/cluster/pending/folders", nil, &m); err != nil {
		return nil, err
	}
	out := []PendingFolder{}
	for id, v := range m {
		for dev, o := range v.OfferedBy {
			out = append(out, PendingFolder{ID: id, Label: o.Label, OfferedBy: dev, Time: o.Time})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out, nil
}

// DismissPendingDevice forgets a connection attempt (it reappears if the device retries).
func (c *Client) DismissPendingDevice(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/rest/cluster/pending/devices", url.Values{"device": {id}}, nil)
}

// AddDevice configures a remote device, starting from Syncthing's device
// defaults. Adding an already configured device only renames it.
func (c *Client) AddDevice(ctx context.Context, id, name string) error {
	devs, err := c.Devices(ctx)
	if err != nil {
		return err
	}
	for _, d := range devs {
		if d.DeviceID == id {
			if name == "" || d.Name == name {
				return nil
			}
			return c.send(ctx, http.MethodPatch, "/rest/config/devices/"+url.PathEscape(id), map[string]any{"name": name})
		}
	}
	var def map[string]any
	if err := c.do(ctx, http.MethodGet, "/rest/config/defaults/device", nil, &def); err != nil {
		return err
	}
	def["deviceID"], def["name"] = id, name
	if _, ok := def["addresses"]; !ok {
		def["addresses"] = []string{"dynamic"}
	}
	return c.send(ctx, http.MethodPost, "/rest/config/devices", def)
}

// Connection is the hub's view of one remote device's connection.
type Connection struct {
	Connected     bool   `json:"connected"`
	Address       string `json:"address"`
	ClientVersion string `json:"clientVersion"`
}

// Connections returns live connection state per remote device ID.
func (c *Client) Connections(ctx context.Context) (map[string]Connection, error) {
	var r struct {
		Connections map[string]Connection `json:"connections"`
	}
	err := c.do(ctx, http.MethodGet, "/rest/system/connections", nil, &r)
	return r.Connections, err
}

// Browse lists directories matching a path prefix as Syncthing sees them
// (/rest/system/browse).
func (c *Client) Browse(ctx context.Context, current string) ([]string, error) {
	var out []string
	err := c.do(ctx, http.MethodGet, "/rest/system/browse", url.Values{"current": {current}}, &out)
	return out, err
}

// DeviceName returns the configured name of a device ID ("" if unknown).
func (c *Client) DeviceName(ctx context.Context, id string) string {
	devs, err := c.Devices(ctx)
	if err != nil {
		return ""
	}
	for _, d := range devs {
		if d.DeviceID == id {
			return d.Name
		}
	}
	return ""
}
