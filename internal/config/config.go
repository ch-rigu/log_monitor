package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Server struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
	User string `yaml:"user"`
	Key  string `yaml:"key"`
}

type Log struct {
	Label  string `yaml:"label"`
	Server string `yaml:"server"`
	Path   string `yaml:"path"`
	Color  string `yaml:"color"`
}

type Config struct {
	Servers     map[string]Server `yaml:"servers"`
	Logs        []Log             `yaml:"logs"`
	Layout      string            `yaml:"layout"`
	BufferLines int               `yaml:"buffer_lines"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if c.BufferLines == 0 {
		c.BufferLines = 2000
	}
	if c.Layout == "" {
		c.Layout = "columns"
	}
	for name, s := range c.Servers {
		if s.Port == 0 {
			s.Port = 22
		}
		s.Key = expandHome(s.Key)
		c.Servers[name] = s
	}
	for i, l := range c.Logs {
		if _, ok := c.Servers[l.Server]; !ok {
			return nil, fmt.Errorf("log %q references unknown server %q", l.Label, l.Server)
		}
		if l.Label == "" {
			c.Logs[i].Label = l.Server + ":" + l.Path
		}
	}
	return &c, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
