package config

import "os"

type VectorConfig struct {
	Driver         string
	WeaviateScheme string
	WeaviateHost   string
	WeaviateAPIKey string
}

func LoadVector() VectorConfig {
	return VectorConfig{
		Driver:         os.Getenv("VECTOR_DRIVER"),
		WeaviateScheme: os.Getenv("WEAVIATE_SCHEME"),
		WeaviateHost:   os.Getenv("WEAVIATE_HOST"),
		WeaviateAPIKey: os.Getenv("WEAVIATE_AUTHENTICATION_APIKEY_ALLOWED_KEY"),
	}
}
