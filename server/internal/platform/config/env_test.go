package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadReadsDotEnvAndPreservesProcessEnvironment(t *testing.T) {
	isolateConfigEnvironment(t)
	dir := t.TempDir()
	envFile := `ROSSETE_ADDR=:9000
ROSSETE_CORS_ORIGINS=https://one.example, https://two.example
ROSSETE_SUPERADMIN_USERNAME= file-admin@example.com
ROSSETE_SUPERADMIN_PASSWORD=file-password
ROSSETE_TOKEN_SECRET=file-secret
ROSSETE_DATABASE_URL=postgres://rossete:secret@localhost/rossete?sslmode=disable
ROSSETE_MEDIA_DIR= ./var/media
ROSSETE_MEDIA_MAX_UPLOAD_BYTES=1048576
`
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envFile), 0o600); err != nil {
		t.Fatal(err)
	}

	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	if err := os.Setenv(EnvAddr, ":9100"); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != ":9100" {
		t.Errorf("Addr = %q, want process environment value :9100", cfg.Addr)
	}
	if want := []string{"https://one.example", "https://two.example"}; !reflect.DeepEqual(cfg.CORSOrigins, want) {
		t.Errorf("CORSOrigins = %#v, want %#v", cfg.CORSOrigins, want)
	}
	if cfg.SuperAdminUsername != "file-admin@example.com" {
		t.Errorf("SuperAdminUsername = %q, want value from .env", cfg.SuperAdminUsername)
	}
	if cfg.SuperAdminPassword != "file-password" {
		t.Errorf("SuperAdminPassword = %q, want value from .env", cfg.SuperAdminPassword)
	}
	if cfg.TokenSecret != "file-secret" {
		t.Errorf("TokenSecret = %q, want value from .env", cfg.TokenSecret)
	}
	if cfg.DatabaseURL != "postgres://rossete:secret@localhost/rossete?sslmode=disable" {
		t.Errorf("DatabaseURL was not loaded from .env")
	}
	if cfg.MediaDir != "./var/media" {
		t.Errorf("MediaDir = %q, want trimmed value from .env", cfg.MediaDir)
	}
	if cfg.MediaMaxUploadBytes != 1048576 {
		t.Errorf("MediaMaxUploadBytes = %d, want 1048576", cfg.MediaMaxUploadBytes)
	}
}

func TestLoadAllowsMissingDotEnv(t *testing.T) {
	isolateConfigEnvironment(t)
	dir := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v, want nil when .env is absent", err)
	}
	if cfg.Addr != defaultAddr {
		t.Errorf("Addr = %q, want default %q", cfg.Addr, defaultAddr)
	}
	if cfg.MediaMaxUploadBytes != DefaultMediaMaxUploadBytes {
		t.Errorf("MediaMaxUploadBytes = %d, want default %d", cfg.MediaMaxUploadBytes, DefaultMediaMaxUploadBytes)
	}
	if cfg.MediaDir != "" {
		t.Errorf("MediaDir = %q, want empty when unset", cfg.MediaDir)
	}
}

func TestLoadRejectsInvalidMediaMaxUploadBytes(t *testing.T) {
	isolateConfigEnvironment(t)
	dir := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	for _, value := range []string{"0", "-5", "abc"} {
		if err := os.Setenv(EnvMediaMaxUploadBytes, value); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Fatalf("Load() with %s=%q error = nil, want error", EnvMediaMaxUploadBytes, value)
		}
	}
}

func TestLoadLLMConfiguration(t *testing.T) {
	isolateConfigEnvironment(t)
	t.Chdir(t.TempDir())
	cfg, err := Load()
	if err != nil || cfg.LLM.Provider != "groq" || cfg.LLM.Model != "openai/gpt-oss-20b" || cfg.LLM.BaseURL != "https://api.groq.com/openai/v1" || cfg.LLM.APIKey != "" {
		t.Fatalf("unexpected LLM defaults or load error")
	}
	t.Setenv(EnvGroqAPIKey, "fallback-key")
	cfg, err = Load()
	if err != nil || cfg.LLM.APIKey != "fallback-key" {
		t.Fatal("Groq key fallback failed")
	}
	t.Setenv(EnvLLMAPIKey, "explicit-key")
	t.Setenv(EnvLLMModel, "chosen-model")
	cfg, err = Load()
	if err != nil || cfg.LLM.APIKey != "explicit-key" || cfg.LLM.Model != "chosen-model" {
		t.Fatal("explicit provider values lost")
	}
	t.Setenv(EnvLLMAPIKey, "")
	t.Setenv(EnvLLMProvider, "openai-compatible")
	t.Setenv(EnvLLMBaseURL, "https://llm.example/v1")
	cfg, err = Load()
	if err != nil || cfg.LLM.APIKey != "" {
		t.Fatal("Groq credentials leaked into alternate provider")
	}
	t.Setenv(EnvLLMModel, "")
	if _, err := Load(); err == nil {
		t.Fatal("compatible provider accepted implicit model")
	}
	t.Setenv(EnvLLMProvider, "unknown")
	if _, err := Load(); err == nil {
		t.Fatal("unknown provider accepted")
	}
}

func isolateConfigEnvironment(t *testing.T) {
	t.Helper()
	keys := []string{
		EnvLLMProvider, EnvLLMAPIKey, EnvLLMModel, EnvLLMBaseURL, EnvGroqAPIKey,
		EnvAddr,
		EnvCORSOrigins,
		EnvSuperAdminUsername,
		EnvSuperAdminPassword,
		EnvTokenSecret,
		EnvDatabaseURL,
		EnvMediaDir,
		EnvMediaMaxUploadBytes,
	}
	values := make(map[string]string, len(keys))
	present := make(map[string]bool, len(keys))
	for _, key := range keys {
		values[key], present[key] = os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
	t.Cleanup(func() {
		for _, key := range keys {
			var err error
			if present[key] {
				err = os.Setenv(key, values[key])
			} else {
				err = os.Unsetenv(key)
			}
			if err != nil {
				t.Errorf("restore %s: %v", key, err)
			}
		}
	})
}
