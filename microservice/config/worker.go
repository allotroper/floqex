package config

import "os"

type WorkerConfig struct {
	MaxBufferGoroutinePoolNum string
	MaxChatGoroutinePoolNum   string
}

func LoadWorker() WorkerConfig {
	return WorkerConfig{
		MaxBufferGoroutinePoolNum: os.Getenv("MAX_BUFFER_GOROUTINE_POOL_NUM"),
		MaxChatGoroutinePoolNum:   os.Getenv("MAX_CHAT_GOROUTINE_POOL_NUM"),
	}
}
