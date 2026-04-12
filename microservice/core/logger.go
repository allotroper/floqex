package core

import (
	"github.com/spf13/cast"
	"github.com/allotroper/floqex/microservice/library/logger"
)

func SetupLogger() {
	l := Config().Log
	logger.InitLogger(
		l.Filename,
		cast.ToInt(l.MaxSize),
		cast.ToInt(l.MaxBackup),
		cast.ToInt(l.MaxAge),
		cast.ToBool(l.Compress),
		l.Type,
		l.Level,
	)
}
