package config

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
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
	if _, err := LoadWorker(env(nil)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing database url: err = %v, want ErrInvalid", err)
	}
	got, err := LoadWorker(env(map[string]string{"PAYFLOW_DATABASE_URL": "postgres://x"}))
	if err != nil || got.DatabaseURL != "postgres://x" {
		t.Fatalf("got %+v, %v", got, err)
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
