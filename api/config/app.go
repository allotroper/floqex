package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("app", func() map[string]interface{} {
		return map[string]interface{}{

			"name": config.Env("APP_NAME", "floqex"),

			// env: local, stage, production, test
			"env": config.Env("APP_ENV", "production"),

			"debug": config.Env("APP_DEBUG", false),

			"port": config.Env("APP_PORT", "3000"),

			"key": config.Env("APP_KEY"),

			"url": config.Env("APP_URL", "http://localhost:3000"),

			"timezone": config.Env("TIMEZONE", "Asia/Shanghai"),

			"snowflake": map[string]interface{}{
				"machine_id": config.Env("APP_SNOWFLAKE_MACHINE_ID", 1),
			},
		}
	})
}
