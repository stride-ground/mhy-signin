package config

import (
	"bufio"
	"os"
	"strings"
)

type Config struct {
	SecretKey        string
	SecretKeyRing    []string
	AdminUsername    string
	AdminPassword    string
	SessionSecret    string
	Env              string
	Host             string
	Port             string
	DatabasePath     string
	ScheduleTimezone string
	SMTPPassword     string
	StaticDir        string
	PluginRoot       string
	PluginBBS        string
	PluginGameCN     string
}

func Load() Config {
	loadDotEnv(".env")
	c := Config{
		SecretKey:        getenv("MHY_SECRET_KEY", ""),
		AdminUsername:    getenv("MHY_ADMIN_USERNAME", "admin"),
		AdminPassword:    getenv("MHY_ADMIN_PASSWORD", ""),
		SessionSecret:    getenv("MHY_SESSION_SECRET", ""),
		Env:              getenv("MHY_ENV", "development"),
		Host:             getenv("MHY_WEB_HOST", "127.0.0.1"),
		Port:             getenv("MHY_WEB_PORT", "8000"),
		DatabasePath:     getenv("MHY_DATABASE_PATH", "./data/mhy.db"),
		ScheduleTimezone: getenv("MHY_SCHEDULE_TIMEZONE", "Asia/Shanghai"),
		SMTPPassword:     os.Getenv("MHY_SMTP_PASSWORD"),
		StaticDir:        getenv("MHY_STATIC_DIR", "./static"),
		PluginRoot:       getenv("MHY_PLUGIN_ROOT", "./plus"),
		PluginBBS:        getenv("MHY_PLUGIN_BBS", ""),
		PluginGameCN:     getenv("MHY_PLUGIN_GAME_CN", ""),
	}
	ring := getenv("MHY_SECRET_KEY_RING", "")
	if ring != "" {
		for _, key := range strings.Split(ring, ",") {
			if strings.TrimSpace(key) != "" {
				c.SecretKeyRing = append(c.SecretKeyRing, strings.TrimSpace(key))
			}
		}
	} else if c.SecretKey != "" {
		c.SecretKeyRing = []string{c.SecretKey}
	}
	if c.SessionSecret == "" {
		c.SessionSecret = c.SecretKey
	}
	return c
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, "\"'")
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}
