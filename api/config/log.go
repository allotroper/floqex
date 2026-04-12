package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("log", func() map[string]interface{} {
		return map[string]interface{}{

			// log level: debug, info, warn, error
			"level": config.Env("LOG_LEVEL", "debug"),
			// log type：single, daily
			"type": config.Env("LOG_TYPE", "single"),
			// log path
			"filename": config.Env("LOG_NAME", "storage/logs/logs.log"),
			// log max file size: MB
			"max_size": config.Env("LOG_MAX_SIZE", 64),
			// log max backup: 0 is infinite
			"max_backup": config.Env("LOG_MAX_BACKUP", 5),
			// log save max days: 0 is not delete
			"max_age": config.Env("LOG_MAX_AGE", 30),
			// compress enable
			"compress": config.Env("LOG_COMPRESS", false),
		}
	})
}
