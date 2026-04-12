package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("cors", func() map[string]interface{} {
		return map[string]interface{}{
			"allow_origins": config.Env("ALLOWED_ORIGIN", "http://localhost:3000"),
			"allow_methods": "*",
			"allow_headers": "*",
		}
	})
}
