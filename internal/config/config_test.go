package config

import (
	"reflect"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	good := map[string]string{
		"DB_HOST": "db", "DB_PORT": "5432", "DB_USER": "u", "DB_NAME": "n",
		"REDIS_HOST": "redis", "REDIS_PORT": "6379",
		"JWT_SECRET": strings.Repeat("x", 32),
		"PORT":       "", "TRUSTED_PROXIES": "",
	}
	tests := []struct {
		name    string
		change  map[string]string
		want    Config
		wantErr string // part of the message; empty means no error
	}{
		{"defaults", nil, Config{Port: "8080"}, ""},
		{"port and proxies", map[string]string{"PORT": "9000", "TRUSTED_PROXIES": "172.30.0.0/24, 10.0.0.1"},
			Config{Port: "9000", TrustedProxies: []string{"172.30.0.0/24", "10.0.0.1"}}, ""},
		{"empty secret", map[string]string{"JWT_SECRET": ""}, Config{}, "JWT_SECRET"},
		{"short secret", map[string]string{"JWT_SECRET": strings.Repeat("x", 31)}, Config{}, "JWT_SECRET"},
		{"missing database host", map[string]string{"DB_HOST": ""}, Config{}, "DB_HOST"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range good {
				t.Setenv(k, v)
			}
			for k, v := range tt.change {
				t.Setenv(k, v)
			}
			got, err := Load()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got error %v, want one about %s", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
