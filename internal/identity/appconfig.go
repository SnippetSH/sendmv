package identity

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sendmv/internal/config"
	"strings"

	"github.com/BurntSushi/toml"
)

type Level string

const (
	LevelInfo   Level = "info"
	LevelDebug  Level = "debug"
	LevelDetail Level = "detail"
)

type Config struct {
	ConfigVersion int     `toml:"config_version"`
	Device        Device  `toml:"device"`
	Network       Network `toml:"network"`
	Log           Log     `toml:"log"`
}

type Device struct {
	Name string `toml:"name"`
}

type Network struct {
	ListenAddr string `toml:"listen_addr"`
	Port       int    `toml:"port"`
}

type Log struct {
	Level string `toml:"level"`
}

func configPath(dir string) string {
	return filepath.Join(dir, "config.toml")
}

func GetHostName() (string, []byte, error) {
	host, err := os.Hostname()
	if err != nil {
		return "", nil, err
	}
	host = strings.TrimSuffix(host, ".local")

	buf := make([]byte, 2)
	binary.BigEndian.PutUint16(buf, uint16(len(host)))
	return host, buf, nil
}

func DefaultConfig() (Config, error) {
	host, _, err := GetHostName()
	if err != nil {
		return Config{}, err
	}
	return Config{
		ConfigVersion: config.ConfigVersion,
		Device: Device{
			Name: host,
		},
		Network: Network{
			ListenAddr: "0.0.0.0",
			Port:       9900,
		},
		Log: Log{Level: string(LevelInfo)},
	}, nil
}

func ensureConfig(dir string) error {
	_, err := os.Stat(configPath(dir))
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	cfg, err := DefaultConfig()
	if err != nil {
		return err
	}
	return SaveConfig(dir, cfg)
}

func LoadConfig(dir string) (Config, error) {
	cfg, err := DefaultConfig()
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(configPath(dir))
	if err != nil {
		return cfg, err
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func SaveConfig(dir string, cfg Config) error {
	data, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	return writeFileAtomic(configPath(dir), data, 0o600)
}
