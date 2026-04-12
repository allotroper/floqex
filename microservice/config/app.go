package config

import "os"

type AppConfig struct {
	Env      string
	URL      string
	Timezone string
}

func LoadApp() AppConfig {
	return AppConfig{
		Env:      os.Getenv("APP_ENV"),
		URL:      os.Getenv("APP_URL"),
		Timezone: os.Getenv("APP_TIMEZONE"),
	}
}
