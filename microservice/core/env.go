package core

import (
	"os"
	"strings"
	"sync"

	"github.com/allotroper/floqex/microservice/config"
	"github.com/joho/godotenv"
)

var (
	cfgOnce sync.Once
	cfgRoot *Root

	Env string
)

type Root struct {
	App      config.AppConfig
	Server   config.ServerConfig
	Vector   config.VectorConfig
	RabbitMQ config.RabbitMQConfig
	Log      config.LogConfig
	Worker   config.WorkerConfig
	Storage  config.StorageConfig
	Deepcore config.DeepcoreConfig
}

func readRoot() *Root {
	return &Root{
		App:      config.LoadApp(),
		Server:   config.LoadServer(),
		Vector:   config.LoadVector(),
		RabbitMQ: config.LoadRabbitMQ(),
		Log:      config.LoadLog(),
		Worker:   config.LoadWorker(),
		Storage:  config.LoadStorage(),
		Deepcore: config.LoadDeepcore(),
	}
}

func ensureConfig() {
	cfgOnce.Do(func() {
		envFile := ".env"
		if Env != "" {
			candidate := ".env." + Env
			if _, err := os.Stat(candidate); err == nil {
				envFile = candidate
			}
		}

		if envMap, err := godotenv.Read(envFile); err == nil {
			for key, value := range envMap {
				if strings.TrimSpace(value) == "" {
					continue
				}
				_ = os.Setenv(key, value)
			}
		}

		cfgRoot = readRoot()
	})
}

func InitConfig() {
	ensureConfig()
}

func Config() *Root {
	ensureConfig()
	return cfgRoot
}

func Getenv(key string) string {
	ensureConfig()
	return os.Getenv(key)
}
