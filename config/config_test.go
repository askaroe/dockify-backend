package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetConfigReadsFileFromEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{"port":"8080","db_name":"dockify","deepseek_base_url":"http://localhost:9"}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("config", path)

	cfg, err := GetConfig()
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if cfg.Port != "8080" || cfg.DbName != "dockify" || cfg.DeepseekBaseURL != "http://localhost:9" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestGetConfigErrors(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, filepath.Join(t.TempDir(), "missing.json")} {
		t.Setenv("config", path)
		if _, err := GetConfig(); err == nil {
			t.Errorf("%s: expected an error", filepath.Base(path))
		}
	}
}
