package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

type testSecretConfig struct {
	User     string `mapstructure:"GOSDKCFG_SECRET_USER"     json:"gosdkcfg_secret_user"`
	Password Secret `mapstructure:"GOSDKCFG_SECRET_PASSWORD" json:"gosdkcfg_secret_password"`
}

func TestSecretFilledFromEnvAndMasked(t *testing.T) {
	t.Setenv("GOSDKCFG_SECRET_USER", "admin")
	t.Setenv("GOSDKCFG_SECRET_PASSWORD", "p@ss word")

	if _, err := LoadEnv("/nonexistent/.env"); err != nil {
		t.Fatalf("LoadEnv: %v", err)
	}

	var cfg testSecretConfig
	if err := InitConfig(&cfg); err != nil {
		t.Fatalf("InitConfig: %v", err)
	}

	if cfg.Password.Value() != "p@ss word" {
		t.Fatalf("Value() = %q, want the real value", cfg.Password.Value())
	}

	printed := []string{
		fmt.Sprint(cfg.Password),
		fmt.Sprintf("%v %s %q %+v %#v %x", cfg.Password, cfg.Password, cfg.Password, cfg, cfg, cfg.Password),
		cfg.Password.String(),
	}

	js, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}

	printed = append(printed, string(js))

	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("cfg", "password", cfg.Password)
	printed = append(printed, buf.String())

	for _, p := range printed {
		if strings.Contains(p, "p@ss") {
			t.Fatalf("secret printed: %s", p)
		}

		if !strings.Contains(p, secretMask) {
			t.Fatalf("no mask in: %s", p)
		}
	}

	if !strings.Contains(fmt.Sprintf("%+v", cfg), "admin") {
		t.Fatalf("ordinary fields must still print: %+v", cfg)
	}
}
