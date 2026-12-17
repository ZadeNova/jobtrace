package config

import (
	"net/url"
	"testing"

	"github.com/lib/pq"
)

func TestDSNEscapesCredentials(t *testing.T) {
	tests := []struct {
		name     string
		user     string
		password string
	}{
		{"plain", "jobtrace", "changeme"},
		{"space and quotes", "jobtrace", `pa ss'wo"rd`},
		{"URL delimiters", "jobtrace", "p@ss:w/rd?x#y"},
		{"percent and ampersand", "jobtrace", "100%&=+"},
		{"awkward user", "job trace@home", "pw"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				PostgresUser:     tt.user,
				PostgresPassword: tt.password,
				PostgresDB:       "jobtrace",
				PostgresPort:     "5432",
				PostgresHost:     "postgres",
			}
			dsn := cfg.DSN()

			// Reading the URL back must give the original values, so nothing leaked into
			// the host, path or query.
			u, err := url.Parse(dsn)
			if err != nil {
				t.Fatalf("DSN %q is not a valid URL: %v", dsn, err)
			}
			if u.User.Username() != tt.user {
				t.Errorf("user = %q, want %q", u.User.Username(), tt.user)
			}
			if got, _ := u.User.Password(); got != tt.password {
				t.Errorf("password = %q, want %q", got, tt.password)
			}
			if u.Host != "postgres:5432" || u.Path != "/jobtrace" || u.RawQuery != "sslmode=disable" {
				t.Errorf("host, path or query wrong in %q", dsn)
			}

			// lib/pq must accept it too. NewConnector parses the string without connecting.
			if _, err := pq.NewConnector(dsn); err != nil {
				t.Errorf("lib/pq rejected %q: %v", dsn, err)
			}
		})
	}
}
