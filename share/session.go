package share

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/internal/netx"
)

const sessionInitTimeout = 3500 * time.Millisecond

// SessionInitOptions configures the start-of-run live attestation handshake
// with VPSHub Bench (`POST /api/bench/init`).
type SessionInitOptions struct {
	Preset         string
	Sections       []string
	ReportEndpoint string // optional; defaults to ResolveBenchHubEndpoint
	UserAgent      string
	Client         *http.Client
}

// ResolveBenchHubInitURL derives the `/api/bench/init` handshake URL from a
// VPSHub Bench report upload URL.
func ResolveBenchHubInitURL(reportEndpoint string) (string, error) {
	ep := strings.TrimSpace(reportEndpoint)
	if ep == "" {
		ep = ResolveBenchHubEndpoint(UploadOptions{})
	}
	parsed, err := url.Parse(ep)
	if err != nil || parsed.Host == "" || parsed.Scheme != "https" {
		return "", fmt.Errorf("share: bench_hub init requires an https endpoint: %s", ep)
	}
	switch {
	case strings.HasSuffix(parsed.Path, "/api/bench/report"):
		parsed.Path = strings.TrimSuffix(parsed.Path, "/api/bench/report") + "/api/bench/init"
	case strings.HasSuffix(parsed.Path, "/api/v1/share"):
		parsed.Path = strings.TrimSuffix(parsed.Path, "/api/v1/share") + "/api/bench/init"
	default:
		parsed.Path = "/api/bench/init"
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

// StartLiveSession requests a single-use HMAC-signed session token from VPSHub
// Bench at the start of a live `vmbench --share` run, binding the server's
// true TCP peer IP hash and wall-clock execution floor. Failures are non-fatal
// to benchmark execution (upload falls back gracefully).
func StartLiveSession(ctx context.Context, opts SessionInitOptions) (string, error) {
	initURL, err := ResolveBenchHubInitURL(opts.ReportEndpoint)
	if err != nil {
		return "", err
	}
	client := opts.Client
	if client == nil {
		client = netx.NewHTTPClient(sessionInitTimeout)
	}
	ua := strings.TrimSpace(opts.UserAgent)
	if ua == "" {
		ua = "vmbench"
	}

	reqBody, err := json.Marshal(struct {
		Preset   string   `json:"preset,omitempty"`
		Sections []string `json:"sections,omitempty"`
	}{
		Preset:   strings.TrimSpace(opts.Preset),
		Sections: opts.Sections,
	})
	if err != nil {
		return "", err
	}

	reqCtx, cancel := context.WithTimeout(ctx, sessionInitTimeout)
	defer cancel()

	req, err := newUploadRequest(reqCtx, http.MethodPost, initURL, ua, "application/json; charset=utf-8", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	body, err := readResponse(resp)
	if err != nil {
		return "", err
	}
	var decoded struct {
		OK           bool   `json:"ok"`
		SessionToken string `json:"session_token"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", fmt.Errorf("share: decoding init session response: %w", err)
	}
	tok := strings.TrimSpace(decoded.SessionToken)
	if !decoded.OK || tok == "" {
		return "", fmt.Errorf("share: empty session_token from %s", initURL)
	}
	return tok, nil
}
