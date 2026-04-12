package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("jwt", func() map[string]interface{} {
		return map[string]interface{}{

			"signing_key": config.Env("JWT_SECRET", ""),

			"expire_time": config.Env("JWT_TTL", 7200),

			"max_refresh_time": config.Env("JWT_MAX_REFRESH_TIME", 86400),

			"debug_expire_time": 2592000,
		}
	})
}
