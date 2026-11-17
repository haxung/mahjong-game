package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	for _, key := range []string{"LISTEN_ADDR", "DEV_LOGIN", "STORAGE_DRIVER", "SQLITE_PATH", "DATABASE_URL", "AUDIT_CHECKPOINT_KEY", "ROOM_CODE_LENGTH", "ROOM_CODE_REUSE_DELAY", "BOT_DELAY"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	c, err := loadConfig("../../config.example.toml")
	if err != nil || !c.DevLogin || c.Log.MaxBackups != 5 {
		t.Fatalf("sample config: %+v %v", c, err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("dev_login=true\nlisten_addr='127.0.0.1:9000'"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LISTEN_ADDR", "127.0.0.1:9001")
	c, err = loadConfig(path)
	if err != nil || c.ListenAddr != "127.0.0.1:9001" {
		t.Fatalf("override: %+v %v", c, err)
	}
	t.Setenv("LISTEN_ADDR", "0.0.0.0:9000")
	if _, err = loadConfig(path); err == nil {
		t.Fatal("exposed dev login accepted")
	}
	t.Setenv("LISTEN_ADDR", "127.0.0.1:8080")
	for _, body := range []string{"unknown=true", "[log]\nmax_size_mb=0", "dev_login='secret-value'", "[room_codes]\nissue_length=4", "[room_codes]\nreuse_delay='0s'", "[room_codes]\nreuse_delay='wrong'"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = loadConfig(path); err == nil || strings.Contains(err.Error(), "secret-value") {
			t.Fatalf("invalid config or secret disclosure: %v", err)
		}
	}
}

func TestRoomCodeConfigOverrides(t *testing.T) {
	t.Setenv("ROOM_CODE_LENGTH", "8")
	t.Setenv("ROOM_CODE_REUSE_DELAY", "48h")
	c, err := loadConfig("")
	if err != nil || c.RoomCodes.IssueLength != 8 || c.RoomCodes.ReuseDelay != "48h" {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"4", "9", "six"} {
		t.Setenv("ROOM_CODE_LENGTH", bad)
		if _, err := loadConfig(""); err == nil {
			t.Fatal("invalid length accepted", bad)
		}
	}
	t.Setenv("ROOM_CODE_LENGTH", "6")
	t.Setenv("ROOM_CODE_REUSE_DELAY", "-1h")
	if _, err := loadConfig(""); err == nil {
		t.Fatal("negative cooldown accepted")
	}
}

func TestBotDelayConfig(t *testing.T) {
	for _, value := range []string{"0s", "25ms", "500ms", "2s"} {
		t.Setenv("BOT_DELAY", value)
		c, err := loadConfig("")
		if err != nil || c.BotDelay != value {
			t.Fatal(c, err)
		}
	}
	for _, value := range []string{"-1ms", "3s", "invalid", ""} {
		t.Setenv("BOT_DELAY", value)
		if _, err := loadConfig(""); err == nil {
			t.Fatal("invalid bot pacing", value)
		}
	}
}
