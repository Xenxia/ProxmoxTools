package pve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"sort"
	"strings"
)

// Pvesh runs the local `pvesh` command. It needs root on a Proxmox node.
type Pvesh struct {
	// Bin is the pvesh binary, "pvesh" by default.
	Bin string
}

var pveshVerbs = map[string]string{
	"GET":    "get",
	"POST":   "create",
	"PUT":    "set",
	"DELETE": "delete",
}

// Local is always true: pvesh only exists on a node.
func (p Pvesh) Local() bool { return true }

// Args builds the pvesh command line for a request (exported for tests).
func (p Pvesh) Args(method, path string, params url.Values) ([]string, error) {
	verb, ok := pveshVerbs[method]
	if !ok {
		return nil, fmt.Errorf("pvesh: unsupported method %s", method)
	}
	args := []string{verb, path, "--output-format", "json"}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range params[k] {
			args = append(args, "--"+k, v)
		}
	}
	return args, nil
}

// Do runs pvesh and returns its JSON output.
func (p Pvesh) Do(ctx context.Context, method, path string, params url.Values) (json.RawMessage, error) {
	bin := p.Bin
	if bin == "" {
		bin = "pvesh"
	}
	args, err := p.Args(method, path, params)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("pvesh not found: run vm on a Proxmox node, or set PVE_HOST to use the API")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s %s: %s", method, path, msg)
	}
	raw, err := ParsePveshOutput(stdout.Bytes())
	if err != nil && method == "PUT" {
		// Updates may return nothing and still print progress lines.
		return nil, nil
	}
	return raw, err
}

// ParsePveshOutput extracts the JSON document from pvesh output.
//
// Some endpoints (qmcreate, clone, ...) print progress lines on stdout
// before the JSON result, so when the whole output is not valid JSON we take
// the last line that is.
func ParsePveshOutput(out []byte) (json.RawMessage, error) {
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return nil, nil
	}
	if json.Valid(out) {
		return json.RawMessage(out), nil
	}
	lines := bytes.Split(out, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		l := bytes.TrimSpace(lines[i])
		if len(l) > 0 && json.Valid(l) {
			return json.RawMessage(l), nil
		}
	}
	return nil, fmt.Errorf("pvesh: unexpected output: %s", firstLine(out))
}

func firstLine(b []byte) string {
	s := string(b)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
