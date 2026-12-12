package identity

import (
	"errors"
	"fmt"
	"net"
	"os"
	"sendmv/internal/config"

	"github.com/BurntSushi/toml"
)

func ValidateAppDir(dir string) error {
	return errors.Join(
		wrap("config.toml", validateConfig(dir)),
		wrap("cert/key", validateCert(dir)),
		wrap("peers.db", validateDB(dir)),
	)
}

func wrap(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", name, err)
}

func strictDecode(path string, v any) error {
	md, err := toml.DecodeFile(path, v)
	if err != nil {
		return err
	}

	if und := md.Undecoded(); len(und) > 0 {
		return fmt.Errorf("unknown keys: %v", und)
	}
	return nil
}

func validateConfig(dir string) error {
	var cfg Config
	if err := strictDecode(configPath(dir), &cfg); err != nil {
		return err
	}
	if cfg.ConfigVersion != config.ConfigVersion {
		return fmt.Errorf("unsupported config_version %d", cfg.ConfigVersion)
	}
	if cfg.Device.Name == "" {
		return errors.New("device.name is empty")
	}
	if net.ParseIP(cfg.Network.ListenAddr) == nil {
		return fmt.Errorf("invalid network.listen_addr %q", cfg.Network.ListenAddr)
	}
	if cfg.Network.Port < 1 || cfg.Network.Port > 65535 {
		return fmt.Errorf("invalid network.port %d", cfg.Network.Port)
	}

	switch Level(cfg.Log.Level) {
	case LevelInfo, LevelDebug, LevelDetail:
	default:
		return fmt.Errorf("invalid log.level %q", cfg.Log.Level)
	}
	return nil
}

func validateCert(dir string) error {
	_, _, err := LoadCert(dir)
	return err
}

func validateDB(dir string) error {
	if _, err := os.Stat(dbFilePath(dir)); err != nil {
		return err
	}
	db, err := OpenDB(dir)
	if err != nil {
		return err
	}
	defer db.Close()

	var res string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("integrity check failed: %s", res)
	}
	return nil
}
