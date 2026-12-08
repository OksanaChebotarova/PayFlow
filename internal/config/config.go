// Package config turns PAYFLOW_* environment variables into validated,
// per-binary configuration. Every binary loads its config once at start-up
// and fails fast on a missing or malformed value.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"
)

// ErrInvalid is wrapped by every validation failure returned from a Load* function.
var ErrInvalid = errors.New("invalid configuration")

// Getenv looks up an environment variable; os.Getenv satisfies it.
type Getenv func(key string) string

// API is the configuration of the api binary.
type API struct {
	DatabaseURL string
	GRPCAddr    string
	HTTPAddr    string
	LogLevel    slog.Level
}

// Worker is the configuration of the worker binary.
type Worker struct {
	DatabaseURL     string
	ProviderURL     string        // base URL for charge requests
	ProviderTimeout time.Duration // no reply by then = "no reply in time"
	PollInterval    time.Duration // how often to look for a due charge job
	RetryDelay      time.Duration // fixed delay between deliveries of one charge request
	LogLevel        slog.Level
}

// MockProvider is the configuration of the mockprovider binary.
type MockProvider struct {
	HTTPAddr  string
	NotifyURL string // where provider notifications are sent
	Mode      string // starting behaviour mode (ADR-0007)
	LogLevel  slog.Level
}

// mockProviderModes are the mock's behaviour modes (provider.openapi.yaml MockMode).
var mockProviderModes = []string{"notify", "silent", "unavailable", "drop", "hang"}

// LoadAPI reads the api binary's configuration.
func LoadAPI(getenv Getenv) (API, error) {
	r := reader{getenv: getenv}
	cfg := API{
		DatabaseURL: r.required("PAYFLOW_DATABASE_URL"),
		GRPCAddr:    r.withDefault("PAYFLOW_GRPC_ADDR", ":9090"),
		HTTPAddr:    r.withDefault("PAYFLOW_HTTP_ADDR", ":8080"),
		LogLevel:    r.logLevel(),
	}
	return cfg, r.err()
}

// LoadWorker reads the worker binary's configuration.
func LoadWorker(getenv Getenv) (Worker, error) {
	r := reader{getenv: getenv}
	cfg := Worker{
		DatabaseURL:     r.required("PAYFLOW_DATABASE_URL"),
		ProviderURL:     r.url("PAYFLOW_PROVIDER_URL"),
		ProviderTimeout: r.duration("PAYFLOW_PROVIDER_TIMEOUT", 2*time.Second),
		PollInterval:    r.duration("PAYFLOW_WORKER_POLL_INTERVAL", 200*time.Millisecond),
		RetryDelay:      r.duration("PAYFLOW_WORKER_RETRY_DELAY", 2*time.Second),
		LogLevel:        r.logLevel(),
	}
	return cfg, r.err()
}

// LoadMockProvider reads the mockprovider binary's configuration.
func LoadMockProvider(getenv Getenv) (MockProvider, error) {
	r := reader{getenv: getenv}
	cfg := MockProvider{
		HTTPAddr:  r.withDefault("PAYFLOW_MOCKPROVIDER_ADDR", ":8081"),
		NotifyURL: r.url("PAYFLOW_MOCKPROVIDER_NOTIFY_URL"),
		Mode:      r.oneOf("PAYFLOW_MOCKPROVIDER_MODE", "notify", mockProviderModes),
		LogLevel:  r.logLevel(),
	}
	return cfg, r.err()
}

// reader collects every problem so start-up reports them all at once.
type reader struct {
	getenv   Getenv
	problems []string
}

func (r *reader) required(key string) string {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		r.problems = append(r.problems, key+" is required")
	}
	return v
}

func (r *reader) withDefault(key, def string) string {
	if v := strings.TrimSpace(r.getenv(key)); v != "" {
		return v
	}
	return def
}

// url reads a required absolute http(s) URL.
func (r *reader) url(key string) string {
	v := r.required(key)
	if v == "" {
		return v
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		r.problems = append(r.problems, fmt.Sprintf("%s %q is not an absolute http(s) URL", key, v))
	}
	return v
}

// duration reads a positive Go duration ("200ms", "2s"), defaulting to def.
func (r *reader) duration(key string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(r.getenv(key))
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		r.problems = append(r.problems, fmt.Sprintf("%s %q is not a positive duration", key, raw))
	}
	return d
}

// oneOf reads a value restricted to allowed, defaulting to def.
func (r *reader) oneOf(key, def string, allowed []string) string {
	v := r.withDefault(key, def)
	if !slices.Contains(allowed, v) {
		r.problems = append(r.problems, fmt.Sprintf("%s %q is not one of %s", key, v, strings.Join(allowed, ", ")))
	}
	return v
}

func (r *reader) logLevel() slog.Level {
	raw := r.withDefault("PAYFLOW_LOG_LEVEL", "info")
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(raw)); err != nil {
		r.problems = append(r.problems, fmt.Sprintf("PAYFLOW_LOG_LEVEL %q is not one of debug, info, warn, error", raw))
	}
	return lvl
}

func (r *reader) err() error {
	if len(r.problems) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrInvalid, strings.Join(r.problems, "; "))
}
