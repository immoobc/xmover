// Package config handles YAML configuration file loading for X Mover.
// The config file (xmover.yaml) is searched in the following order:
//  1. Same directory as the executable
//  2. Current working directory
//
// All fields are optional — missing values fall back to built-in defaults.
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const FileName = "xmover.yaml"

// RelayConfig holds relay server connection settings.
type RelayConfig struct {
	LocalURL  string `yaml:"local_url"`
	RemoteURL string `yaml:"remote_url"`
}

// ServerConfig holds the local HTTP server settings.
type ServerConfig struct {
	Port int `yaml:"port"`
}

// Config is the top-level configuration structure.
type Config struct {
	Relay  RelayConfig  `yaml:"relay"`
	Server ServerConfig `yaml:"server"`
	Mode   string       `yaml:"mode"`
}

// Defaults returns a Config populated with built-in default values.
func Defaults() *Config {
	return &Config{
		Relay: RelayConfig{
			LocalURL:  "ws://127.0.0.1:5005",
			RemoteURL: "wss://moobc.cn/xmover",
		},
		Server: ServerConfig{
			Port: 8765,
		},
		Mode: "",
	}
}

// Load reads the YAML config file and merges it with defaults.
// Missing fields keep their default values. If no config file is found,
// defaults are returned without error.
func Load() (*Config, string, error) {
	cfg := Defaults()

	path := findConfigFile()
	if path == "" {
		return cfg, "", nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, path, fmt.Errorf("read config %s: %w", path, err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return cfg, path, fmt.Errorf("parse config %s: %w", path, err)
	}

	return cfg, path, nil
}

// findConfigFile searches for the config file next to the executable first,
// then in the current working directory.
func findConfigFile() string {
	// 1. Next to executable
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), FileName)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	// 2. Current working directory
	if cwd, err := os.Getwd(); err == nil {
		p := filepath.Join(cwd, FileName)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
