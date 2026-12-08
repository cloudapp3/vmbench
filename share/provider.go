package share

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/cloudapp3/vmbench/internal/netx"
)

// Provider names accepted by --provider.
const (
	ProviderBenchHub = "bench_hub"
	ProviderDpaste   = "dpaste"
	ProviderZerox0   = "0x0"
	ProviderPasteRS  = "paste_rs"
	ProviderCustom   = "custom"
	// DefaultBenchHubEndpoint is the official VPSHub Bench report ingestion endpoint.
	DefaultBenchHubEndpoint = "https://vpshub.bestcheapvps.org/api/bench/report"
	// EnvBenchHubURL and EnvShareURL override the default VPSHub Bench upload URL.
	EnvBenchHubURL = "VMBENCH_HUB_URL"
	EnvShareURL    = "VMBENCH_SHARE_URL"
	// DefaultProviders tries the VPSHub Bench report viewer & lossless share-card
	// generator first and gracefully falls back to dpaste -> 0x0 -> paste.rs.
	DefaultProviders = ProviderBenchHub + "," + ProviderDpaste + "," + ProviderZerox0 + "," + ProviderPasteRS
)

// uploadTimeout bounds a single provider attempt.
const uploadTimeout = 30 * time.Second

// maxResponseBytes caps how much of a provider response is read.
const maxResponseBytes = 1024 * 1024

// uploadFilename is the filename used by multipart providers.
const uploadFilename = "vmbench-report.txt"

// UploadReceipt captures rich metadata returned by VPSHub Bench (share card PNG/SVG URLs
// and 4-layer anti-tampering verification tier) as well as plain paste URLs.
type UploadReceipt struct {
	Provider     string   `json:"provider,omitempty"`
	ID           string   `json:"id,omitempty"`
	URL          string   `json:"url"`
	ZhURL        string   `json:"zh_url,omitempty"`
	ImageURL     string   `json:"image_url,omitempty"`
	DarkImageURL string   `json:"dark_image_url,omitempty"`
	SVGURL       string   `json:"svg_url,omitempty"`
	VerifyTier   string   `json:"verify_tier,omitempty"`
	VerifyNotes  []string `json:"verify_notes,omitempty"`
}

// providerSpec describes one paste provider adapter.
type providerSpec struct {
	endpoint string
	upload   func(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte, opts UploadOptions) (UploadReceipt, error)
}

var providerSpecs = map[string]providerSpec{
	ProviderBenchHub: {endpoint: DefaultBenchHubEndpoint, upload: uploadBenchHub},
	ProviderDpaste:   {endpoint: "https://dpaste.org/api/", upload: wrapPlainUpload(uploadDpaste)},
	ProviderZerox0:   {endpoint: "https://0x0.st", upload: wrapPlainUpload(uploadMultipart)},
	ProviderPasteRS:  {endpoint: "https://paste.rs", upload: wrapPlainUpload(uploadRawBodyURL)},
	ProviderCustom:   {endpoint: "", upload: wrapPlainUpload(uploadRawBodyURL)},
}

func wrapPlainUpload(
	fn func(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte) (string, error),
) func(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte, opts UploadOptions) (UploadReceipt, error) {
	return func(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte, _ UploadOptions) (UploadReceipt, error) {
		u, err := fn(ctx, client, endpoint, userAgent, payload)
		if err != nil {
			return UploadReceipt{}, err
		}
		return UploadReceipt{URL: u}, nil
	}
}

// ParseProviders splits a comma-separated provider chain and validates every
// name plus the custom endpoint rule before anything is uploaded.
func ParseProviders(value, customEndpoint string) ([]string, error) {
	names := []string{}
	for _, field := range strings.Split(value, ",") {
		name := strings.ToLower(strings.TrimSpace(field))
		if name == "" {
			continue
		}
		if _, ok := providerSpecs[name]; !ok {
			return nil, fmt.Errorf("invalid share provider %q (available: %s, %s, %s, %s, %s)",
				name, ProviderBenchHub, ProviderDpaste, ProviderZerox0, ProviderPasteRS, ProviderCustom)
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return ParseProviders(DefaultProviders, customEndpoint)
	}
	for _, name := range names {
		if name == ProviderCustom && strings.TrimSpace(customEndpoint) == "" {
			return nil, fmt.Errorf("share provider %q requires --share-endpoint", ProviderCustom)
		}
	}
	return names, nil
}

// UploadOptions configures one Upload call.
type UploadOptions struct {
	Providers    []string     // ordered fallback chain; empty means DefaultProviders
	Endpoint     string       // upload URL for the "custom" provider
	UserAgent    string       // sent to every provider
	Client       *http.Client // injectable for tests; default has uploadTimeout
	Endpoints    map[string]string
	BenchHubJSON []byte // optional structured payload used only by bench_hub
	SessionToken string // optional live HMAC session token from StartLiveSession
	Tag          string // optional plan/SKU display label (e.g. "DMIT LAX.Pro.MALIBU")
}

// Attempt records one failed provider try, for stderr reporting.
type Attempt struct {
	Provider string
	Err      error
}

// ResolveBenchHubEndpoint determines the active VPSHub Bench report upload URL.
func ResolveBenchHubEndpoint(opts UploadOptions) string {
	if override, ok := opts.Endpoints[ProviderBenchHub]; ok && strings.TrimSpace(override) != "" {
		return strings.TrimSpace(override)
	}
	for _, envKey := range []string{EnvShareURL, EnvBenchHubURL} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return v
		}
	}
	return DefaultBenchHubEndpoint
}

// Upload sends the payload through the provider chain and returns the first
// successful paste URL.
func Upload(ctx context.Context, payload []byte, opts UploadOptions) (string, []Attempt, error) {
	receipt, attempts, err := UploadWithReceipt(ctx, payload, opts)
	if err != nil {
		return "", attempts, err
	}
	return receipt.URL, attempts, nil
}

// UploadWithReceipt sends the payload through the provider chain and returns the
// full UploadReceipt (including VPSHub Bench Retina PNG card URLs & verification tier).
func UploadWithReceipt(ctx context.Context, payload []byte, opts UploadOptions) (UploadReceipt, []Attempt, error) {
	names := opts.Providers
	if len(names) == 0 {
		names = strings.Split(DefaultProviders, ",")
	}
	client := opts.Client
	if client == nil {
		client = netx.NewHTTPClient(uploadTimeout)
	}
	userAgent := opts.UserAgent
	if strings.TrimSpace(userAgent) == "" {
		userAgent = "vmbench"
	}

	attempts := []Attempt{}
	for _, name := range names {
		spec := providerSpecs[name]
		endpoint := strings.TrimSpace(opts.Endpoint)
		if override, ok := opts.Endpoints[name]; ok && strings.TrimSpace(override) != "" {
			endpoint = strings.TrimSpace(override)
		} else if name == ProviderBenchHub {
			endpoint = ResolveBenchHubEndpoint(opts)
		} else if name != ProviderCustom {
			endpoint = spec.endpoint
		}

		body := payload
		if name == ProviderBenchHub && len(opts.BenchHubJSON) > 0 {
			body = opts.BenchHubJSON
		}
		receipt, err := spec.upload(ctx, client, endpoint, userAgent, body, opts)
		if err == nil {
			receipt.Provider = name
			return receipt, attempts, nil
		}
		attempts = append(attempts, Attempt{Provider: name, Err: err})
		if !fallbackableFor(name, err) {
			return UploadReceipt{}, attempts, err
		}
	}
	if len(attempts) == 1 {
		return UploadReceipt{}, attempts, attempts[0].Err
	}
	return UploadReceipt{}, attempts, fmt.Errorf("all %d share providers failed", len(attempts))
}

// fallbackableFor reports whether moving on to the next provider makes sense.
func fallbackableFor(provider string, err error) bool {
	if provider == ProviderBenchHub {
		var httpErr *httpError
		if errors.As(err, &httpErr) && httpErr.Status == http.StatusNotFound {
			return true
		}
	}
	return fallbackable(err)
}

func fallbackable(err error) bool {
	var httpErr *httpError
	if errors.As(err, &httpErr) {
		return httpErr.Status >= 500 || httpErr.Status == 403 || httpErr.Status == 429
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

// httpError marks a non-2xx provider response.
type httpError struct {
	Status int
	Body   string
}

func (e *httpError) Error() string {
	if strings.TrimSpace(e.Body) == "" {
		return fmt.Sprintf("share: provider returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("share: provider returned HTTP %d: %s", e.Status, e.Body)
}

// uploadBenchHub posts JSON (or text) to VPSHub Bench (`/api/bench/report`), attaches
// optional live session attestation and plan tag headers, and parses either the
// structured JSON receipt or a plain-text report URL.
func uploadBenchHub(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte, opts UploadOptions) (UploadReceipt, error) {
	trimmed := bytes.TrimSpace(payload)
	contentType := "text/plain; charset=utf-8"
	if len(trimmed) > 0 && trimmed[0] == '{' {
		contentType = "application/json; charset=utf-8"
	}
	req, err := newUploadRequest(ctx, http.MethodPost, endpoint, userAgent, contentType, bytes.NewReader(payload))
	if err != nil {
		return UploadReceipt{}, err
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.8")
	if tok := strings.TrimSpace(opts.SessionToken); tok != "" {
		req.Header.Set("X-VMBench-Session", tok)
	}
	if tag := strings.TrimSpace(opts.Tag); tag != "" {
		req.Header.Set("X-VMBench-Tag", tag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return UploadReceipt{}, err
	}
	body, err := readResponse(resp)
	if err != nil {
		return UploadReceipt{}, err
	}

	bodyTrim := bytes.TrimSpace(body)
	if len(bodyTrim) > 0 && bodyTrim[0] == '{' {
		var decoded struct {
			OK           bool     `json:"ok"`
			ID           string   `json:"id"`
			URL          string   `json:"url"`
			ZhURL        string   `json:"zh_url"`
			ImageURL     string   `json:"image_url"`
			DarkImageURL string   `json:"dark_image_url"`
			SVGURL       string   `json:"svg_url"`
			VerifyTier   string   `json:"verify_tier"`
			VerifyNotes  []string `json:"verify_notes"`
		}
		if err := json.Unmarshal(bodyTrim, &decoded); err != nil {
			return UploadReceipt{}, fmt.Errorf("share: decoding bench_hub JSON response: %w", err)
		}
		u, err := parsePasteURL(decoded.URL)
		if err != nil {
			return UploadReceipt{}, err
		}
		return UploadReceipt{
			Provider:     ProviderBenchHub,
			ID:           strings.TrimSpace(decoded.ID),
			URL:          u,
			ZhURL:        strings.TrimSpace(decoded.ZhURL),
			ImageURL:     strings.TrimSpace(decoded.ImageURL),
			DarkImageURL: strings.TrimSpace(decoded.DarkImageURL),
			SVGURL:       strings.TrimSpace(decoded.SVGURL),
			VerifyTier:   strings.TrimSpace(decoded.VerifyTier),
			VerifyNotes:  decoded.VerifyNotes,
		}, nil
	}

	u, err := parsePasteURL(string(body))
	if err != nil {
		return UploadReceipt{}, err
	}
	return UploadReceipt{
		Provider:   ProviderBenchHub,
		ID:         strings.TrimSpace(resp.Header.Get("X-VPSHub-Report-ID")),
		URL:        u,
		ImageURL:   strings.TrimSpace(resp.Header.Get("X-VPSHub-Image-URL")),
		VerifyTier: strings.TrimSpace(resp.Header.Get("X-VPSHub-Verify-Tier")),
	}, nil
}

// uploadDpaste posts to the dpaste.org API and reads the JSON response.
func uploadDpaste(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte) (string, error) {
	form := url.Values{}
	form.Set("content", string(payload))
	form.Set("lexer", "text")
	form.Set("format", "json")
	form.Set("expiry_days", "365")
	req, err := newUploadRequest(ctx, http.MethodPost, endpoint, userAgent, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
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
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "", fmt.Errorf("share: decoding dpaste response: %w", err)
	}
	return parsePasteURL(decoded.URL)
}

// uploadRawBodyURL posts the payload as the whole request body (paste.rs and
// custom endpoints) and reads the paste URL from the response body.
func uploadRawBodyURL(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte) (string, error) {
	req, err := newUploadRequest(ctx, http.MethodPost, endpoint, userAgent, "text/plain; charset=utf-8", bytes.NewReader(payload))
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
	return parsePasteURL(string(body))
}

// uploadMultipart posts the payload as a multipart file field.
func uploadMultipart(ctx context.Context, client *http.Client, endpoint, userAgent string, payload []byte) (string, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", uploadFilename)
	if err != nil {
		return "", fmt.Errorf("share: building multipart form: %w", err)
	}
	if _, err := part.Write(payload); err != nil {
		return "", fmt.Errorf("share: building multipart form: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("share: building multipart form: %w", err)
	}
	req, err := newUploadRequest(ctx, http.MethodPost, endpoint, userAgent, writer.FormDataContentType(), bytes.NewReader(buf.Bytes()))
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
	return parsePasteURL(string(body))
}

// newUploadRequest builds the POST, enforcing the https-only rule for every
// provider including custom endpoints.
func newUploadRequest(ctx context.Context, method, endpoint, userAgent, contentType string, body io.Reader) (*http.Request, error) {
	if !strings.HasPrefix(endpoint, "https://") {
		return nil, fmt.Errorf("share: provider endpoint must be https: %s", endpoint)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("share: building request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", userAgent)
	return req, nil
}

// readResponse consumes the response with the shared cap and turns any
// non-2xx status into an httpError.
func readResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &httpError{Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("share: reading provider response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("share: provider response exceeds %d bytes", int64(maxResponseBytes))
	}
	return body, nil
}

// parsePasteURL validates that the provider answered with a URL and returns
// its first line.
func parsePasteURL(body string) (string, error) {
	line := strings.TrimSpace(body)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		return "", fmt.Errorf("share: provider returned an empty paste URL")
	}
	parsed, err := url.Parse(line)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("share: provider response is not a paste URL: %s", truncateText(line, 120))
	}
	return line, nil
}

// truncateText shortens provider evidence in error messages.
func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
