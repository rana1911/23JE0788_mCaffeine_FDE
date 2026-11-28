package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL":         "postgresql://user:pw@db.example.com:5432/postgres",
		"JWT_SECRET":           strings.Repeat("s", 32),
		"SUPABASE_URL":         "https://abc.supabase.co/",
		"SUPABASE_SERVICE_KEY": "service-key",
	}
}

func TestLoadValid(t *testing.T) {
	cfg, err := LoadFrom(env(validEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("default port = %d, want 8080", cfg.Port)
	}
	if cfg.SupabaseURL != "https://abc.supabase.co" {
		t.Errorf("trailing slash not trimmed: %q", cfg.SupabaseURL)
	}
}

func TestLoadPortOverride(t *testing.T) {
	m := validEnv()
	m["PORT"] = "10000"
	cfg, err := LoadFrom(env(m))
	if err != nil || cfg.Port != 10000 {
		t.Fatalf("port = %d, err = %v", cfg.Port, err)
	}
}

func TestLoadReportsAllMissing(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{}))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, k := range []string{"DATABASE_URL", "JWT_SECRET", "SUPABASE_URL", "SUPABASE_SERVICE_KEY"} {
		if !strings.Contains(err.Error(), k) {
			t.Errorf("error does not mention %s: %v", k, err)
		}
	}
}

func TestLoadRejectsBadValuesWithoutLeakingSecrets(t *testing.T) {
	m := validEnv()
	m["JWT_SECRET"] = "short-secret-value"
	m["DATABASE_URL"] = "mysql://root:hunter2@x/y"
	m["SUPABASE_URL"] = "http://insecure.example.com"
	m["PORT"] = "abc"
	_, err := LoadFrom(env(m))
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	for _, secret := range []string{"short-secret-value", "hunter2"} {
		if strings.Contains(msg, secret) {
			t.Errorf("error leaks secret %q: %s", secret, msg)
		}
	}
	for _, want := range []string{"JWT_SECRET", "DATABASE_URL", "SUPABASE_URL", "PORT"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not mention %s: %s", want, msg)
		}
	}
}
