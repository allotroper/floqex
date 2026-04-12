package config

import "os"

type LogConfig struct {
	Filename  string
	MaxSize   string
	MaxBackup string
	MaxAge    string
	Compress  string
	Type      string
	Level     string
}

func LoadLog() LogConfig {
	return LogConfig{
		Filename:  firstNonEmpty(os.Getenv("LOG_FILENAME"), os.Getenv("LOG_NAME")),
		MaxSize:   os.Getenv("LOG_MAX_SIZE"),
		MaxBackup: os.Getenv("LOG_MAX_BACKUP"),
		MaxAge:    os.Getenv("LOG_MAX_AGE"),
		Compress:  os.Getenv("LOG_COMPRESS"),
		Type:      os.Getenv("LOG_TYPE"),
		Level:     os.Getenv("LOG_LEVEL"),
	}
}
