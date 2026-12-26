// Package pve talks to the Proxmox VE API.
//
// Two transports implement the same Backend interface:
//   - Pvesh runs the `pvesh` binary and only works on a Proxmox node, as root.
//   - HTTP calls the REST API with an API token, from any machine.
//
// Everything above the Backend (guests, tasks, backups) is shared, so the
// commands do not know which transport they use.
package pve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Backend sends one API request and returns the content of the "data" field.
type Backend interface {
	// Do calls method (GET, POST, PUT, DELETE) on path, e.g. "/cluster/resources".
	Do(ctx context.Context, method, path string, params url.Values) (json.RawMessage, error)
	// Local reports whether the CLI runs on a Proxmox node, where pct/qm exist.
	Local() bool
}

// Client is the typed API used by the commands.
type Client struct {
	b Backend
}

// New wraps a Backend.
func New(b Backend) *Client { return &Client{b: b} }

// Local reports whether the CLI runs on a Proxmox node.
func (c *Client) Local() bool { return c.b.Local() }

func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	return c.call(ctx, "GET", path, params, out)
}

func (c *Client) call(ctx context.Context, method, path string, params url.Values, out any) error {
	raw, err := c.b.Do(ctx, method, path, params)
	if err != nil {
		return err
	}
	if out == nil || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s %s: decode response: %w", method, path, err)
	}
	return nil
}

// task calls an endpoint that starts a worker task and returns its UPID.
func (c *Client) task(ctx context.Context, method, path string, params url.Values) (string, error) {
	var upid string
	if err := c.call(ctx, method, path, params, &upid); err != nil {
		return "", err
	}
	if !strings.HasPrefix(upid, "UPID:") {
		return "", fmt.Errorf("%s %s: expected a task id, got %q", method, path, upid)
	}
	return upid, nil
}

// boolParam is how the API expects booleans.
func boolParam(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// flexInt decodes a number the API sends as a JSON number, a string or a boolean.
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	switch s {
	case "true":
		*f = 1
		return nil
	case "false":
		*f = 0
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexInt(n)
	return nil
}
