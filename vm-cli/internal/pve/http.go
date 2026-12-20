package pve

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// HTTP calls the Proxmox REST API with an API token.
//
// Create a token in the web UI (Datacenter > Permissions > API Tokens) and
// give it the roles the commands need (e.g. PVEVMAdmin + PVEDatastoreUser).
type HTTP struct {
	// BaseURL is "https://host:8006". A bare host gets https:// and :8006.
	BaseURL string
	// TokenID is "user@realm!tokenname".
	TokenID string
	// Secret is the token UUID.
	Secret string
	// Insecure skips TLS verification (self-signed node certificates).
	Insecure bool

	client *http.Client
}

// NewHTTP checks the settings and builds the HTTP backend.
func NewHTTP(host, tokenID, secret string, insecure bool) (*HTTP, error) {
	if tokenID == "" || secret == "" {
		return nil, fmt.Errorf("API access needs PVE_TOKEN_ID and PVE_TOKEN_SECRET (or --token-id / --token-secret)")
	}
	base := strings.TrimRight(host, "/")
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid PVE host %q", host)
	}
	if u.Port() == "" {
		u.Host += ":8006"
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecure {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // asked for by the user
	}
	return &HTTP{
		BaseURL:  u.Scheme + "://" + u.Host,
		TokenID:  tokenID,
		Secret:   secret,
		Insecure: insecure,
		client:   &http.Client{Transport: tr, Timeout: 60 * time.Second},
	}, nil
}

// Local is false: pct and qm are not available remotely.
func (h *HTTP) Local() bool { return false }

// Do sends the request and unwraps {"data": ...}.
func (h *HTTP) Do(ctx context.Context, method, path string, params url.Values) (json.RawMessage, error) {
	u, err := url.Parse(h.BaseURL)
	if err != nil {
		return nil, err
	}
	u.Path = "/api2/json" + path

	var body io.Reader
	switch method {
	case "GET", "DELETE":
		u.RawQuery = params.Encode()
	default:
		body = strings.NewReader(params.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+h.TokenID+"="+h.Secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var env struct {
		Data   json.RawMessage   `json:"data"`
		Errors map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(data, &env)

	if resp.StatusCode >= 300 {
		msg := resp.Status
		if len(env.Errors) > 0 {
			parts := make([]string, 0, len(env.Errors))
			for k, v := range env.Errors {
				parts = append(parts, k+": "+strings.TrimSpace(v))
			}
			msg += " (" + strings.Join(parts, "; ") + ")"
		}
		return nil, fmt.Errorf("%s %s: %s", method, path, msg)
	}
	return env.Data, nil
}
