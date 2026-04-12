package config

import "github.com/allotroper/floqex/api/library/config"

func init() {
	config.Add("queue", func() map[string]interface{} {
		return map[string]interface{}{
			"default": config.Env("QUEUE_CONNECTION", "rabbitmq"),
			"connections": map[string]interface{}{
				"rabbitmq": map[string]interface{}{
					"queue": config.Env("RABBITMQ_QUEUE", "default"),
					"hosts": map[string]interface{}{
						"host":     config.Env("RABBITMQ_HOST", "127.0.0.1"),
						"port":     config.Env("RABBITMQ_PORT", 5672),
						"user":     config.Env("RABBITMQ_USER", "guest"),
						"password": config.Env("RABBITMQ_PASSWORD", "guest"),
						"vhost":    config.Env("RABBITMQ_VHOST", "/"),
					},
					"options": map[string]interface{}{
						"heartbeat": config.Env("RABBITMQ_HEARTBEAT", 10),
					},
				},
			},
		}
	})
}
