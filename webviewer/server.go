// Package webviewer implements the self-hosted report card service behind
// bench.bestcheapvps.org: it accepts redacted vmbench reports (JSON or
// Markdown text), enforces server-side IP/hostname redaction before storage,
// serves clean HTML report cards at /r/<id> cross-linking VPSHub and
// IP-VPSMarket, and serves the one-line install.sh script at /sh.
package webviewer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cloudapp3/vmbench/checkup"
	"github.com/cloudapp3/vmbench/history"
	"github.com/cloudapp3/vmbench/redact"
	gbreport "github.com/cloudapp3/vmbench/report"
)

const (
	// MaxUploadBytes matches share.MaxPayloadBytes (512 KiB).
	MaxUploadBytes = 512 << 10
	defaultVPSHub  = "https://vpshub.bestcheapvps.org"
	defaultIPHub   = "https://ip.bestcheapvps.org"
	defaultMainHub = "https://www.bestcheapvps.org"
)

var validShortID = regexp.MustCompile(`^[a-f0-9]{10,32}$`)

// Config configures a webviewer HTTP handler.
type Config struct {
	StoreDir      string
	PublicBaseURL string
	VPSHubURL     string
	IPHubURL      string
	MainSiteURL   string
	InstallScript []byte
}

// StoredItem represents a persisted share item on disk.
type StoredItem struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"` // "checkup" | "run" | "text"
	CreatedAt  time.Time       `json:"created_at"`
	Markdown   string          `json:"markdown"`
	ReportJSON json.RawMessage `json:"report_json,omitempty"`
	Digest     string          `json:"digest,omitempty"`
	PrimaryASN int64           `json:"primary_asn,omitempty"`
	GeoCountry string          `json:"geo_country,omitempty"`
}

// Server serves the share upload API, HTML card pages, raw .md/.json views,
// and /sh installer endpoint.
type Server struct {
	cfg     Config
	limiter *ipRateLimiter
}

type ipRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newIPRateLimiter() *ipRateLimiter {
	return &ipRateLimiter{buckets: make(map[string][]time.Time)}
}

func (l *ipRateLimiter) allow(key string, limit int, window time.Duration) bool {
	now := time.Now()
	cutoff := now.Add(-window)
	l.mu.Lock()
	defer l.mu.Unlock()
	prev := l.buckets[key]
	kept := prev[:0]
	for _, t := range prev {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.buckets[key] = kept
		return false
	}
	l.buckets[key] = append(kept, now)
	return true
}

// NewServer constructs a ready-to-mount webviewer Server.
func NewServer(cfg Config) (*Server, error) {
	if strings.TrimSpace(cfg.StoreDir) == "" {
		return nil, errors.New("webviewer: StoreDir is required")
	}
	if err := os.MkdirAll(cfg.StoreDir, 0o700); err != nil {
		return nil, fmt.Errorf("webviewer: create store dir: %w", err)
	}
	cfg.PublicBaseURL = strings.TrimSuffix(strings.TrimSpace(cfg.PublicBaseURL), "/")
	if cfg.VPSHubURL == "" {
		cfg.VPSHubURL = defaultVPSHub
	}
	if cfg.IPHubURL == "" {
		cfg.IPHubURL = defaultIPHub
	}
	if cfg.MainSiteURL == "" {
		cfg.MainSiteURL = defaultMainHub
	}
	return &Server{cfg: cfg, limiter: newIPRateLimiter()}, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w)
	path := r.URL.Path
	switch {
	case path == "/healthz":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	case path == "/sh" || path == "/install.sh":
		s.handleInstallScript(w, r)
	case (path == "/api/v1/share" || path == "/") && r.Method == http.MethodPost:
		s.handleUpload(w, r)
	case path == "/" && r.Method == http.MethodGet:
		s.handleLanding(w, r)
	case strings.HasPrefix(path, "/r/") && r.Method == http.MethodGet:
		s.handleReportView(w, r, strings.TrimPrefix(path, "/r/"))
	default:
		http.NotFound(w, r)
	}
}

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	if len(s.cfg.InstallScript) > 0 {
		_, _ = w.Write(s.cfg.InstallScript)
		return
	}
	http.Redirect(w, r, "https://raw.githubusercontent.com/cloudapp3/vmbench/main/install.sh", http.StatusFound)
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	clientKey := clientIPKey(r)
	if !s.limiter.allow(clientKey, 30, time.Minute) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxUploadBytes+1))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	if len(raw) == 0 {
		http.Error(w, "empty payload", http.StatusBadRequest)
		return
	}
	if len(raw) > MaxUploadBytes {
		http.Error(w, "payload exceeds 512 KiB limit", http.StatusRequestEntityTooLarge)
		return
	}

	item, err := buildStoredItem(raw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.saveItem(item); err != nil {
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}

	shareURL := s.publicURL(r) + "/r/" + item.ID
	w.Header().Set("Location", shareURL)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_, _ = io.WriteString(w, shareURL+"\n")
}

func buildStoredItem(raw []byte) (StoredItem, error) {
	trimmed := bytes.TrimSpace(raw)
	sum := sha256.Sum256(trimmed)
	shortID := hex.EncodeToString(sum[:])[:12]
	now := time.Now().UTC()

	// Case 1: Structured JSON report (run or checkup). Enforce server-side
	// redaction via typed redact.Apply + hostname masking regardless of client flags.
	if len(trimmed) > 0 && trimmed[0] == '{' {
		meta, err := history.Inspect(trimmed)
		if err != nil {
			return StoredItem{}, fmt.Errorf("invalid report JSON: %w", err)
		}
		item := StoredItem{
			ID:        shortID,
			Kind:      string(meta.Kind),
			CreatedAt: now,
		}
		if meta.Kind == history.KindCheckup {
			var rep checkup.CheckupReport
			if err := json.Unmarshal(trimmed, &rep); err != nil {
				return StoredItem{}, fmt.Errorf("invalid checkup JSON: %w", err)
			}
			item.PrimaryASN, item.GeoCountry = extractCheckupASNAndCountry(rep)
			redactedRep, _, err := redact.Apply(rep, nil)
			if err != nil {
				return StoredItem{}, err
			}
			if strings.TrimSpace(redactedRep.System.OS.Hostname) != "" {
				redactedRep.System.OS.Hostname = "hostname.redacted"
			}
			rb, err := json.MarshalIndent(redactedRep, "", "  ")
			if err != nil {
				return StoredItem{}, err
			}
			item.ReportJSON = rb
			var md bytes.Buffer
			_ = checkup.WriteMarkdown(&md, redactedRep)
			item.Markdown = md.String()
			item.Digest = checkup.OneLineDigest(redactedRep)
		} else {
			var doc gbreport.Document
			if err := json.Unmarshal(trimmed, &doc); err != nil {
				return StoredItem{}, fmt.Errorf("invalid run JSON: %w", err)
			}
			redactedDoc, _, err := redact.Apply(doc, nil)
			if err != nil {
				return StoredItem{}, err
			}
			if strings.TrimSpace(redactedDoc.System.OS.Hostname) != "" {
				redactedDoc.System.OS.Hostname = "hostname.redacted"
			}
			rb, err := json.MarshalIndent(redactedDoc, "", "  ")
			if err != nil {
				return StoredItem{}, err
			}
			item.ReportJSON = rb
			var md bytes.Buffer
			_ = gbreport.WriteMarkdown(&md, redactedDoc)
			item.Markdown = md.String()
		}
		return item, nil
	}

	// Case 2: Pre-rendered Markdown paste uploaded via share.FormatText.
	text := string(trimmed)
	if !strings.Contains(text, "vmbench") && !strings.HasPrefix(text, "# ") {
		return StoredItem{}, errors.New("unrecognized vmbench paste payload")
	}
	return StoredItem{
		ID:        shortID,
		Kind:      "text",
		CreatedAt: now,
		Markdown:  text,
	}, nil
}

func stripHostnameMap(v any) {
	root, ok := v.(map[string]any)
	if !ok {
		return
	}
	sys, ok := root["system"].(map[string]any)
	if !ok {
		return
	}
	osMap, ok := sys["os"].(map[string]any)
	if !ok {
		return
	}
	if hn, ok := osMap["hostname"].(string); ok && strings.TrimSpace(hn) != "" {
		osMap["hostname"] = "hostname.redacted"
	}
}

func extractCheckupASNAndCountry(rep checkup.CheckupReport) (int64, string) {
	if rep.NetworkInfo.Result != nil && rep.NetworkInfo.Result.PublicIPv4 != nil {
		id := rep.NetworkInfo.Result.PublicIPv4
		return id.ASN, strings.ToUpper(strings.TrimSpace(id.CountryCode))
	}
	if rep.IPQuality.Result != nil && rep.IPQuality.Result.BasicInfo != nil {
		bi := rep.IPQuality.Result.BasicInfo
		return bi.ASN, strings.ToUpper(strings.TrimSpace(bi.CountryCode))
	}
	return 0, ""
}

func (s *Server) saveItem(item StoredItem) error {
	target := filepath.Join(s.cfg.StoreDir, item.ID+".json")
	if _, err := os.Stat(target); err == nil {
		return nil // Content-addressed: identical payload already stored
	}
	tmp, err := os.CreateTemp(s.cfg.StoreDir, ".share-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(item); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, target)
}

func (s *Server) loadItem(id string) (StoredItem, error) {
	if !validShortID.MatchString(id) {
		return StoredItem{}, os.ErrNotExist
	}
	raw, err := os.ReadFile(filepath.Join(s.cfg.StoreDir, id+".json"))
	if err != nil {
		return StoredItem{}, err
	}
	var item StoredItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return StoredItem{}, err
	}
	return item, nil
}

func (s *Server) handleReportView(w http.ResponseWriter, r *http.Request, tail string) {
	ext := ""
	id := tail
	switch {
	case strings.HasSuffix(tail, ".json"):
		id = strings.TrimSuffix(tail, ".json")
		ext = "json"
	case strings.HasSuffix(tail, ".md") || strings.HasSuffix(tail, ".txt"):
		id = strings.TrimSuffix(strings.TrimSuffix(tail, ".md"), ".txt")
		ext = "md"
	}
	item, err := s.loadItem(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch ext {
	case "json":
		if len(item.ReportJSON) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(item.ReportJSON)
	case "md":
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = io.WriteString(w, item.Markdown)
	default:
		s.renderReportCardHTML(w, r, item)
	}
}

func (s *Server) publicURL(r *http.Request) string {
	if s.cfg.PublicBaseURL != "" {
		return s.cfg.PublicBaseURL
	}
	scheme := "https"
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		scheme = proto
	} else if r.TLS == nil && (strings.HasPrefix(r.Host, "127.0.0.1") || strings.HasPrefix(r.Host, "localhost")) {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

func clientIPKey(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		return strings.TrimSpace(first)
	}
	host := r.RemoteAddr
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		return host[:idx]
	}
	return host
}
