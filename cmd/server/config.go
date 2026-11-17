package main

import (
	"errors"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/pelletier/go-toml/v2"
)

type roomCodeConfig struct {
	IssueLength int    `toml:"issue_length"`
	ReuseDelay  string `toml:"reuse_delay"`
}
type config struct {
	BotDelay           string         `toml:"bot_delay"`
	RoomCodes          roomCodeConfig `toml:"room_codes"`
	ListenAddr         string         `toml:"listen_addr"`
	DevLogin           bool           `toml:"dev_login"`
	StorageDriver      string         `toml:"storage_driver"`
	SQLitePath         string         `toml:"sqlite_path"`
	DatabaseURL        string         `toml:"database_url"`
	AuditCheckpointKey string         `toml:"audit_checkpoint_key"`
	Log                logConfig      `toml:"log"`
}
type logConfig struct {
	Level      string `toml:"level"`
	File       string `toml:"file"`
	MaxSizeMB  int    `toml:"max_size_mb"`
	MaxBackups int    `toml:"max_backups"`
	MaxAgeDays int    `toml:"max_age_days"`
	Compress   bool   `toml:"compress"`
}

func loadConfig(path string) (config, error) {
	c := config{BotDelay: "500ms", RoomCodes: roomCodeConfig{IssueLength: 6, ReuseDelay: "24h"}, ListenAddr: "127.0.0.1:8080", Log: logConfig{Level: "info", MaxSizeMB: 100, MaxBackups: 5, MaxAgeDays: 7, Compress: true}}
	if path != "" {
		f, err := os.Open(path)
		if err != nil {
			return c, errors.New("cannot open configuration file")
		}
		defer func() { _ = f.Close() }()
		if err := toml.NewDecoder(f).DisallowUnknownFields().Decode(&c); err != nil {
			return c, errors.New("invalid TOML configuration (check keys and types)")
		}
	}
	for key, target := range map[string]*string{"LISTEN_ADDR": &c.ListenAddr, "STORAGE_DRIVER": &c.StorageDriver, "SQLITE_PATH": &c.SQLitePath, "DATABASE_URL": &c.DatabaseURL, "AUDIT_CHECKPOINT_KEY": &c.AuditCheckpointKey, "ROOM_CODE_REUSE_DELAY": &c.RoomCodes.ReuseDelay, "BOT_DELAY": &c.BotDelay} {
		if value, ok := os.LookupEnv(key); ok {
			*target = value
		}
	}
	if value, ok := os.LookupEnv("DEV_LOGIN"); ok {
		v, err := strconv.ParseBool(value)
		if err != nil {
			return c, errors.New("invalid DEV_LOGIN")
		}
		c.DevLogin = v
	}
	if value, ok := os.LookupEnv("ROOM_CODE_LENGTH"); ok {
		n, err := strconv.Atoi(value)
		if err != nil {
			return c, errors.New("invalid ROOM_CODE_LENGTH")
		}
		c.RoomCodes.IssueLength = n
	}
	botDelay, err := time.ParseDuration(c.BotDelay)
	if err != nil || botDelay < 0 || botDelay > 2*time.Second {
		return c, errors.New("invalid bot_delay")
	}
	delay, err := time.ParseDuration(c.RoomCodes.ReuseDelay)
	if c.RoomCodes.IssueLength < 5 || c.RoomCodes.IssueLength > 8 || err != nil || delay <= 0 {
		return c, errors.New("invalid room_codes configuration")
	}
	host, _, err := net.SplitHostPort(c.ListenAddr)
	if err != nil {
		return c, errors.New("invalid listen_addr")
	}
	if c.DevLogin {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return c, errors.New("dev_login requires a literal loopback listen_addr")
		}
	}
	if c.Log.MaxSizeMB <= 0 || c.Log.MaxBackups < 0 || c.Log.MaxAgeDays < 0 {
		return c, errors.New("invalid log rotation limits")
	}
	return c, nil
}
