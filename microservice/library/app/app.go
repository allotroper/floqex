package app

import (
	"time"

	"github.com/allotroper/floqex/microservice/core"
	"github.com/allotroper/floqex/microservice/library/timezone"
)

var Timezone *time.Location

func InitTimezone() {
	timezone.Init(core.Config().App.Timezone)
	Timezone = timezone.Location()
}

func IsLocal() bool {
	return core.Config().App.Env == "local"
}

func IsProduction() bool {
	return core.Config().App.Env == "production"
}

func IsTesting() bool {
	return core.Config().App.Env == "testing"
}

func TimeNow() time.Time {
	return timezone.Now()
}

func URL(path string) string {
	return core.Config().App.URL + path
}

func V1URL(path string) string {
	return URL("/v1/" + path)
}
