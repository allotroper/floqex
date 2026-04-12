package app

import (
	"time"
	"github.com/allotroper/floqex/api/library/config"
)

var Timezone *time.Location

func InitTimezone() {
	Timezone, _ = time.LoadLocation(config.GetString("app.timezone"))
}

func IsLocal() bool {
	return config.Get("app.env") == "local"
}

func IsProduction() bool {
	return config.Get("app.env") == "production"
}

func IsTesting() bool {
	return config.Get("app.env") == "testing"
}

func TimeNow() time.Time {
	return time.Now().In(Timezone)
}

func URL(path string) string {
	return config.Get("app.url") + path
}

func V1URL(path string) string {
	return URL("/v1/" + path)
}
