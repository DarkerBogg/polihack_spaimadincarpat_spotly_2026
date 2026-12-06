// Package config loads and validates the server configuration.
//
// Configuration comes from one JSON file that may contain whole-line "//"
// comments (see config.example.jsonc). Secrets should not live in that file:
// each secret can be supplied through an environment variable, which always
// wins over the file. That keeps secrets out of version control and works the
// same on Windows, macOS and Linux.
package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// Duration wraps time.Duration so it can be written as "15m", "2h", "30s" in
// the JSON file instead of a raw number of nanoseconds.
type Duration struct{ time.Duration }

// UnmarshalJSON parses a Go duration string such as "1h30m".
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duration must be a string like \"15m\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

// Config is the complete server configuration. Each section is documented on
// its own type below.
type Config struct {
	Server     Server     `json:"server"`
	Database   Database   `json:"database"`
	Auth       Auth       `json:"auth"`
	Storage    Storage    `json:"storage"`
	OCR        OCR        `json:"ocr"`
	Receipt    Receipt    `json:"receipt"`
	Maps       Maps       `json:"maps"`
	Ranking    Ranking    `json:"ranking"`
	RateLimits RateLimits `json:"rate_limits"`
	Coupons    Coupons    `json:"coupons"`
	Jobs       Jobs       `json:"jobs"`
}

// Server controls the HTTP listener.
type Server struct {
	Addr            string   `json:"addr"`             // e.g. ":8080"
	TLSCertFile     string   `json:"tls_cert_file"`    // optional; serve HTTPS directly
	TLSKeyFile      string   `json:"tls_key_file"`     // optional
	ReadTimeout     Duration `json:"read_timeout"`     // whole request incl. upload
	WriteTimeout    Duration `json:"write_timeout"`    // must exceed OCR timeout
	IdleTimeout     Duration `json:"idle_timeout"`     // keep-alive
	ShutdownTimeout Duration `json:"shutdown_timeout"` // graceful drain on SIGTERM
	MaxUploadBytes  int64    `json:"max_upload_bytes"` // receipt photo size cap
	// TrustedProxies lists CIDRs of load balancers whose X-Forwarded-For
	// header is believed. Leave empty when clients connect directly.
	TrustedProxies []string `json:"trusted_proxies"`
	// CORSAllowedOrigins lists browser origins allowed to call the API, e.g.
	// "http://localhost:8081" for the Expo web build, or "*" for any. Native
	// apps do not need this; leave it empty to switch CORS off.
	CORSAllowedOrigins []string `json:"cors_allowed_origins"`

	trustedNets []*net.IPNet // parsed form of TrustedProxies
}

// TrustedNets returns the parsed TrustedProxies.
func (s Server) TrustedNets() []*net.IPNet { return s.trustedNets }

// Database configures MariaDB connection pools.
type Database struct {
	// DSN in go-sql-driver format: user:pass@tcp(host:3306)/app_demo
	// Required parameters (UTC, parseTime, ...) are appended automatically.
	// Env: RR_DB_DSN
	DSN string `json:"dsn"`
	// ReplicaDSN optionally points public reads at a read replica.
	// Env: RR_DB_REPLICA_DSN
	ReplicaDSN      string   `json:"replica_dsn"`
	MaxOpenConns    int      `json:"max_open_conns"`
	MaxIdleConns    int      `json:"max_idle_conns"`
	ConnMaxLifetime Duration `json:"conn_max_lifetime"`
}

// Auth configures passwords and tokens.
type Auth struct {
	// JWTSecret signs access tokens (HMAC-SHA256). At least 32 bytes.
	// Env: RR_JWT_SECRET
	JWTSecret string `json:"jwt_secret"`
	// JWTPreviousSecret is still accepted for verification, so the secret can
	// be rotated without logging everyone out. Env: RR_JWT_PREVIOUS_SECRET
	JWTPreviousSecret string   `json:"jwt_previous_secret"`
	Issuer            string   `json:"issuer"`
	AccessTTL         Duration `json:"access_ttl"`
	RefreshTTL        Duration `json:"refresh_ttl"`
	Argon2            Argon2   `json:"argon2"`
	// MaxConcurrentHashes caps simultaneous Argon2 computations so a login
	// burst cannot exhaust memory (each one uses Argon2.MemoryKiB).
	MaxConcurrentHashes int `json:"max_concurrent_hashes"`
}

// Argon2 holds Argon2id cost parameters (defaults follow OWASP guidance).
type Argon2 struct {
	MemoryKiB   uint32 `json:"memory_kib"`
	Iterations  uint32 `json:"iterations"`
	Parallelism uint8  `json:"parallelism"`
}

// Storage configures where receipt photos are kept.
type Storage struct {
	// Driver is "s3" (any S3-compatible service) or "filesystem" (local
	// development only).
	Driver       string `json:"driver"`
	Endpoint     string `json:"endpoint"` // e.g. https://s3.eu-central-1.amazonaws.com
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	UsePathStyle bool   `json:"use_path_style"` // true for MinIO and most non-AWS services
	AccessKey    string `json:"access_key"`     // Env: RR_S3_ACCESS_KEY
	SecretKey    string `json:"secret_key"`     // Env: RR_S3_SECRET_KEY
	Directory    string `json:"directory"`      // filesystem driver only
}

// OCR configures the Tesseract engine and the confidence threshold.
type OCR struct {
	TesseractPath string `json:"tesseract_path"` // "tesseract" or full path (tesseract.exe on Windows)
	// Languages passed to tesseract -l, e.g. "ron+eng". Each needs its
	// .traineddata installed.
	Languages string `json:"languages"`
	PSM       int    `json:"psm"` // page segmentation mode; 6 suits receipts
	// MinConfidence (0-100) is the lowest mean word confidence accepted.
	MinConfidence float64  `json:"min_confidence"`
	Timeout       Duration `json:"timeout"` // per image
	// MaxConcurrent bounds parallel tesseract processes per server; default
	// is the CPU count. Requests wait up to QueueTimeout for a slot and then
	// get 503, so an upload spike degrades gracefully instead of overloading.
	MaxConcurrent  int      `json:"max_concurrent"`
	QueueTimeout   Duration `json:"queue_timeout"`
	MaxImagePixels int      `json:"max_image_pixels"` // decompression-bomb guard
}

// Receipt configures how OCR text is interpreted and validated.
type Receipt struct {
	// NameMatchThreshold (0-1): share of the business name's words that must
	// be found on the receipt.
	NameMatchThreshold float64 `json:"name_match_threshold"`
	// ReviewGraceHours lets a receipt dated yesterday count as "same day"
	// during the first N hours after local midnight (late-night bars).
	ReviewGraceHours int `json:"review_grace_hours"`
	// ClaimMaxAgeDays is how old a receipt used as business proof may be.
	ClaimMaxAgeDays int `json:"claim_max_age_days"`
	// Extra label words, added to the built-in multilingual lists.
	ReceiptNumberLabels []string `json:"receipt_number_labels"`
	TotalLabels         []string `json:"total_labels"`
	TotalExcludeWords   []string `json:"total_exclude_words"`
}

// Maps configures the Geoapify maps API (https://www.geoapify.com).
type Maps struct {
	APIKey  string   `json:"api_key"` // Geoapify API key. Env: RR_MAPS_API_KEY
	Timeout Duration `json:"timeout"`
	// AllowedPlaceTypes are Geoapify categories accepted as "places to eat
	// and drink". Each also covers its subcategories: "catering" accepts
	// "catering.restaurant", "catering.cafe", "catering.bar" and so on.
	AllowedPlaceTypes []string `json:"allowed_place_types"`
}

// Ranking configures the nearby search.
type Ranking struct {
	// Score = (PriorWeight*PriorMean + sum of stars) / (PriorWeight + count).
	// A Bayesian average: a place with one 5-star review does not outrank one
	// with 400 reviews averaging 4.8.
	PriorMean           float64  `json:"prior_mean"`
	PriorWeight         float64  `json:"prior_weight"`
	DefaultRadiusMeters float64  `json:"default_radius_meters"`
	MaxRadiusMeters     float64  `json:"max_radius_meters"`
	ResultLimit         int      `json:"result_limit"` // 10 per the spec
	CacheTTL            Duration `json:"cache_ttl"`    // per-server result cache
}

// RateLimits are per-server token-bucket limits.
type RateLimits struct {
	PerIPPerMinute      int `json:"per_ip_per_minute"`      // all requests by IP
	PerAccountPerMinute int `json:"per_account_per_minute"` // authenticated writes
	LoginPerMinute      int `json:"login_per_minute"`       // per IP and per login name
	UploadsPerHour      int `json:"uploads_per_hour"`       // receipt uploads per account
	RedeemPerMinute     int `json:"redeem_per_minute"`      // coupon attempts per business
}

// Coupons configures review rewards. See CouponRule.
type Coupons struct {
	Enabled bool `json:"enabled"`
	// DistinctBusinesses counts reviews of different locations only, so ten
	// receipts from one cafe count once.
	DistinctBusinesses bool         `json:"distinct_businesses"`
	Rules              []CouponRule `json:"rules"`
}

// CouponRule describes one reward. Set Every, At, or both:
//
//	{"id":"every5","every":5,...}       -> at 5, 10, 15 ... reviews
//	{"id":"milestones","at":[3,25],...} -> at exactly 3 and 25 reviews
type CouponRule struct {
	ID              string `json:"id"` // stable; stored on each coupon
	Description     string `json:"description"`
	DiscountPercent int    `json:"discount_percent"`
	ValidDays       int    `json:"valid_days"`
	Every           int    `json:"every"`
	At              []int  `json:"at"`
	// BusinessIDs limits where the coupon can be used; empty = any active
	// partner.
	BusinessIDs []uint32 `json:"business_ids"`
}

// Jobs configures background maintenance (run by one server at a time).
type Jobs struct {
	Enabled                 bool     `json:"enabled"`
	RefreshCleanupInterval  Duration `json:"refresh_cleanup_interval"`
	RatingReconcileInterval Duration `json:"rating_reconcile_interval"`
	// OCRAttemptRetentionDays deletes ocr_attempts older than this.
	// 0 keeps them forever.
	OCRAttemptRetentionDays int `json:"ocr_attempt_retention_days"`
}

// Load reads the file at path, applies defaults and environment overrides,
// and validates the result.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg := Defaults()
	dec := json.NewDecoder(bytes.NewReader(stripComments(raw)))
	dec.DisallowUnknownFields() // catch typos in option names
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	applyEnv(cfg)
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

// stripComments removes whole lines whose first non-space characters are
// "//". Inline comments are not supported, so URLs inside strings are safe.
func stripComments(b []byte) []byte {
	var out bytes.Buffer
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			out.WriteByte('\n') // keep line numbers stable for error messages
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes()
}

// applyEnv overwrites secrets with environment variables when they are set.
func applyEnv(c *Config) {
	set := func(dst *string, key string) {
		if v, ok := os.LookupEnv(key); ok && v != "" {
			*dst = v
		}
	}
	set(&c.Database.DSN, "RR_DB_DSN")
	set(&c.Database.ReplicaDSN, "RR_DB_REPLICA_DSN")
	set(&c.Auth.JWTSecret, "RR_JWT_SECRET")
	set(&c.Auth.JWTPreviousSecret, "RR_JWT_PREVIOUS_SECRET")
	set(&c.Storage.AccessKey, "RR_S3_ACCESS_KEY")
	set(&c.Storage.SecretKey, "RR_S3_SECRET_KEY")
	set(&c.Maps.APIKey, "RR_MAPS_API_KEY")
}

// Validate checks that the configuration is complete and consistent. It
// fails fast at startup rather than at the first request.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if c.Database.DSN == "" {
		add("database.dsn (or RR_DB_DSN) is required")
	}
	if len(c.Auth.JWTSecret) < 32 {
		add("auth.jwt_secret (or RR_JWT_SECRET) must be at least 32 bytes")
	}
	if c.Auth.AccessTTL.Duration <= 0 || c.Auth.RefreshTTL.Duration <= c.Auth.AccessTTL.Duration {
		add("auth.access_ttl must be > 0 and shorter than auth.refresh_ttl")
	}
	if c.Auth.Argon2.MemoryKiB < 8*1024 || c.Auth.Argon2.Iterations < 1 || c.Auth.Argon2.Parallelism < 1 {
		add("auth.argon2 parameters are too weak (memory_kib >= 8192, iterations >= 1, parallelism >= 1)")
	}
	switch c.Storage.Driver {
	case "s3":
		if c.Storage.Endpoint == "" || c.Storage.Bucket == "" || c.Storage.Region == "" ||
			c.Storage.AccessKey == "" || c.Storage.SecretKey == "" {
			add("storage: s3 driver needs endpoint, region, bucket, access_key and secret_key")
		}
	case "filesystem":
		if c.Storage.Directory == "" {
			add("storage.directory is required for the filesystem driver")
		}
	default:
		add("storage.driver must be \"s3\" or \"filesystem\"")
	}
	if c.OCR.MinConfidence < 0 || c.OCR.MinConfidence > 100 {
		add("ocr.min_confidence must be between 0 and 100")
	}
	if c.Server.WriteTimeout.Duration <= c.OCR.Timeout.Duration+c.OCR.QueueTimeout.Duration {
		add("server.write_timeout must exceed ocr.timeout + ocr.queue_timeout")
	}
	if c.Receipt.NameMatchThreshold <= 0 || c.Receipt.NameMatchThreshold > 1 {
		add("receipt.name_match_threshold must be in (0, 1]")
	}
	if c.Receipt.ReviewGraceHours < 0 || c.Receipt.ReviewGraceHours > 12 {
		add("receipt.review_grace_hours must be between 0 and 12")
	}
	if c.Maps.APIKey == "" {
		add("maps.api_key (or RR_MAPS_API_KEY) is required")
	}
	if c.Ranking.MaxRadiusMeters <= 0 || c.Ranking.DefaultRadiusMeters <= 0 ||
		c.Ranking.DefaultRadiusMeters > c.Ranking.MaxRadiusMeters {
		add("ranking: radii must be positive and default <= max")
	}
	if c.Ranking.ResultLimit < 1 || c.Ranking.ResultLimit > 100 {
		add("ranking.result_limit must be between 1 and 100")
	}
	if c.Ranking.PriorWeight < 0 || c.Ranking.PriorMean < 1 || c.Ranking.PriorMean > 5 {
		add("ranking.prior_mean must be 1-5 and prior_weight >= 0")
	}
	seen := map[string]bool{}
	for i, r := range c.Coupons.Rules {
		if r.ID == "" || len(r.ID) > 64 {
			add("coupons.rules[%d].id must be 1-64 characters", i)
		}
		if seen[r.ID] {
			add("coupons.rules[%d].id %q is duplicated", i, r.ID)
		}
		seen[r.ID] = true
		if r.DiscountPercent < 1 || r.DiscountPercent > 100 {
			add("coupons.rules[%d].discount_percent must be 1-100", i)
		}
		if r.ValidDays < 1 {
			add("coupons.rules[%d].valid_days must be >= 1", i)
		}
		if r.Every < 0 || (r.Every == 0 && len(r.At) == 0) {
			add("coupons.rules[%d] needs \"every\" > 0 or a non-empty \"at\" list", i)
		}
		for _, n := range r.At {
			if n < 1 {
				add("coupons.rules[%d].at values must be >= 1", i)
			}
		}
		if len(r.Description) > 255 {
			add("coupons.rules[%d].description is longer than 255 characters", i)
		}
	}
	for _, cidr := range c.Server.TrustedProxies {
		_, n, err := net.ParseCIDR(cidr)
		if err != nil {
			add("server.trusted_proxies: %q is not a CIDR", cidr)
			continue
		}
		c.Server.trustedNets = append(c.Server.trustedNets, n)
	}
	return errors.Join(errs...)
}
