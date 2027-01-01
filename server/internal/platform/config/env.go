package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"rossete/internal/platform/llm"
)

// Environment variable names used by the server.
const (
	EnvAddr                = "ROSSETE_ADDR"
	EnvCORSOrigins         = "ROSSETE_CORS_ORIGINS"
	EnvSuperAdminUsername  = "ROSSETE_SUPERADMIN_USERNAME"
	EnvSuperAdminPassword  = "ROSSETE_SUPERADMIN_PASSWORD"
	EnvTokenSecret         = "ROSSETE_TOKEN_SECRET"
	EnvDatabaseURL         = "ROSSETE_DATABASE_URL"
	EnvMediaDir            = "ROSSETE_MEDIA_DIR"
	EnvMediaMaxUploadBytes = "ROSSETE_MEDIA_MAX_UPLOAD_BYTES"
	EnvLLMProvider         = "ROSSETE_LLM_PROVIDER"
	EnvLLMAPIKey           = "ROSSETE_LLM_API_KEY"
	EnvLLMModel            = "ROSSETE_LLM_MODEL"
	EnvLLMBaseURL          = "ROSSETE_LLM_BASE_URL"
	EnvGroqAPIKey          = "GROQ_API_KEY"
)

const (
	defaultAddr                = ":8080"
	defaultCORSOrigins         = "http://localhost:5173,http://localhost:4173"
	DefaultMediaMaxUploadBytes = int64(20 * 1024 * 1024)
)

// Env holds runtime configuration read from the environment.
type Env struct {
	Addr                string
	CORSOrigins         []string
	SuperAdminUsername  string
	SuperAdminPassword  string
	TokenSecret         string
	DatabaseURL         string
	MediaDir            string
	MediaMaxUploadBytes int64
	LLM                 llm.Config
}

// Load reads server configuration from environment variables and an optional
// .env file in the current working directory. Existing environment variables
// take precedence over values in the file.
func Load() (Env, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Env{}, fmt.Errorf("load .env: %w", err)
	}

	maxUploadBytes := DefaultMediaMaxUploadBytes
	if raw := strings.TrimSpace(os.Getenv(EnvMediaMaxUploadBytes)); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 1 {
			return Env{}, fmt.Errorf("%s must be a positive integer number of bytes", EnvMediaMaxUploadBytes)
		}
		maxUploadBytes = parsed
	}

	llmConfig := llm.Config{Provider: strings.ToLower(envOr(EnvLLMProvider, "groq")), APIKey: strings.TrimSpace(os.Getenv(EnvLLMAPIKey)), Model: strings.TrimSpace(os.Getenv(EnvLLMModel)), BaseURL: strings.TrimSpace(os.Getenv(EnvLLMBaseURL))}
	if llmConfig.Provider == "groq" {
		if llmConfig.APIKey == "" {
			llmConfig.APIKey = strings.TrimSpace(os.Getenv(EnvGroqAPIKey))
		}
		if llmConfig.Model == "" {
			llmConfig.Model = llm.DefaultGroqModel
		}
		if llmConfig.BaseURL == "" {
			llmConfig.BaseURL = llm.DefaultGroqBaseURL
		}
	}
	if _, err := llm.New(llmConfig); err != nil {
		return Env{}, err
	}
	return Env{
		Addr:                envOr(EnvAddr, defaultAddr),
		CORSOrigins:         splitCSV(envOr(EnvCORSOrigins, defaultCORSOrigins)),
		SuperAdminUsername:  strings.TrimSpace(os.Getenv(EnvSuperAdminUsername)),
		SuperAdminPassword:  os.Getenv(EnvSuperAdminPassword),
		TokenSecret:         os.Getenv(EnvTokenSecret),
		DatabaseURL:         strings.TrimSpace(os.Getenv(EnvDatabaseURL)),
		MediaDir:            strings.TrimSpace(os.Getenv(EnvMediaDir)),
		MediaMaxUploadBytes: maxUploadBytes,
		LLM:                 llmConfig,
	}, nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
