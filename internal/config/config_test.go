package config

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) Getenv {
	return func(k string) string { return m[k] }
}

func TestLoadAPI(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    API
		wantErr string
	}{
		{
			name: "defaults applied",
			env:  map[string]string{"PAYFLOW_DATABASE_URL": "postgres://x"},
			want: API{DatabaseURL: "postgres://x", GRPCAddr: ":9090", HTTPAddr: ":8080", LogLevel: slog.LevelInfo},
		},
		{
			name: "overrides read",
			env: map[string]string{
				"PAYFLOW_DATABASE_URL": "postgres://x",
				"PAYFLOW_GRPC_ADDR":    ":1",
				"PAYFLOW_HTTP_ADDR":    ":2",
				"PAYFLOW_LOG_LEVEL":    "debug",
			},
			want: API{DatabaseURL: "postgres://x", GRPCAddr: ":1", HTTPAddr: ":2", LogLevel: slog.LevelDebug},
		},
		{
			name:    "missing database url",
			env:     map[string]string{},
			wantErr: "PAYFLOW_DATABASE_URL is required",
		},
		{
			name:    "all problems reported together",
			env:     map[string]string{"PAYFLOW_LOG_LEVEL": "loud"},
			wantErr: `PAYFLOW_DATABASE_URL is required; PAYFLOW_LOG_LEVEL "loud"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LoadAPI(env(tc.env))
			if tc.wantErr != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want ErrInvalid containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoadWorker(t *testing.T) {
	base := map[string]string{"PAYFLOW_DATABASE_URL": "postgres://x", "PAYFLOW_PROVIDER_URL": "http://mockprovider:8081"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	tests := []struct {
		name    string
		env     map[string]string
		want    Worker
		wantErr string
	}{
		{
			name: "defaults applied",
			env:  base,
			want: Worker{DatabaseURL: "postgres://x", ProviderURL: "http://mockprovider:8081", ProviderTimeout: 2 * time.Second,
				PollInterval: 200 * time.Millisecond, RetryDelay: 2 * time.Second, LogLevel: slog.LevelInfo},
		},
		{
			name: "overrides read",
			env: with("PAYFLOW_PROVIDER_TIMEOUT", "500ms", "PAYFLOW_WORKER_POLL_INTERVAL", "50ms",
				"PAYFLOW_WORKER_RETRY_DELAY", "1s"),
			want: Worker{DatabaseURL: "postgres://x", ProviderURL: "http://mockprovider:8081", ProviderTimeout: 500 * time.Millisecond,
				PollInterval: 50 * time.Millisecond, RetryDelay: time.Second, LogLevel: slog.LevelInfo},
		},
		{name: "missing database url", env: map[string]string{"PAYFLOW_PROVIDER_URL": "http://p"}, wantErr: "PAYFLOW_DATABASE_URL is required"},
		{name: "missing provider url", env: map[string]string{"PAYFLOW_DATABASE_URL": "postgres://x"}, wantErr: "PAYFLOW_PROVIDER_URL is required"},
		{name: "provider url not absolute", env: with("PAYFLOW_PROVIDER_URL", "mockprovider"), wantErr: "PAYFLOW_PROVIDER_URL"},
		{name: "zero retry delay", env: with("PAYFLOW_WORKER_RETRY_DELAY", "0s"), wantErr: `PAYFLOW_WORKER_RETRY_DELAY "0s" is not a positive duration`},
		{name: "garbage poll interval", env: with("PAYFLOW_WORKER_POLL_INTERVAL", "soon"), wantErr: `PAYFLOW_WORKER_POLL_INTERVAL "soon" is not a positive duration`},
		{name: "negative timeout", env: with("PAYFLOW_PROVIDER_TIMEOUT", "-1s"), wantErr: "PAYFLOW_PROVIDER_TIMEOUT"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LoadWorker(env(tc.env))
			if tc.wantErr != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want ErrInvalid containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoadMockProvider(t *testing.T) {
	const notify = "http://api:8080/v1/provider-notifications"
	tests := []struct {
		name    string
		env     map[string]string
		want    MockProvider
		wantErr string
	}{
		{
			name: "defaults applied",
			env:  map[string]string{"PAYFLOW_MOCKPROVIDER_NOTIFY_URL": notify},
			want: MockProvider{HTTPAddr: ":8081", NotifyURL: notify, Mode: "notify", LogLevel: slog.LevelInfo},
		},
		{
			name: "overrides read",
			env: map[string]string{
				"PAYFLOW_MOCKPROVIDER_ADDR":       ":1",
				"PAYFLOW_MOCKPROVIDER_NOTIFY_URL": notify,
				"PAYFLOW_MOCKPROVIDER_MODE":       "hang",
			},
			want: MockProvider{HTTPAddr: ":1", NotifyURL: notify, Mode: "hang", LogLevel: slog.LevelInfo},
		},
		{
			name:    "missing notify url",
			env:     map[string]string{},
			wantErr: "PAYFLOW_MOCKPROVIDER_NOTIFY_URL is required",
		},
		{
			name:    "notify url not absolute",
			env:     map[string]string{"PAYFLOW_MOCKPROVIDER_NOTIFY_URL": "api:8080"},
			wantErr: "PAYFLOW_MOCKPROVIDER_NOTIFY_URL",
		},
		{
			name:    "unknown mode",
			env:     map[string]string{"PAYFLOW_MOCKPROVIDER_NOTIFY_URL": notify, "PAYFLOW_MOCKPROVIDER_MODE": "explode"},
			wantErr: `PAYFLOW_MOCKPROVIDER_MODE "explode" is not one of notify, silent, unavailable, drop, hang`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := LoadMockProvider(env(tc.env))
			if tc.wantErr != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want ErrInvalid containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
