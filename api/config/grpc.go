package config

import "github.com/allotroper/floqex/api/library/config"

func init() {

	config.Add("grpc", func() map[string]interface{} {
		return map[string]interface{}{
			"server": map[string]interface{}{
				"port": config.Env("GRPC_SERVER_PORT", "6378"),
			},

			"client": map[string]interface{}{
				"host": config.Env("GRPC_CLIENT_HOST", "127.0.0.1"),
				"port": config.Env("GRPC_CLIENT_PORT", "6379"),
			},
		}
	})
}
