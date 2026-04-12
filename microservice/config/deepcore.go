package config

import "os"

type DeepcoreConfig struct {
	DiskDriver string
}

func LoadDeepcore() DeepcoreConfig {
	return DeepcoreConfig{
		DiskDriver: os.Getenv("DEEPCORE_DISK_DRIVER"),
	}
}
