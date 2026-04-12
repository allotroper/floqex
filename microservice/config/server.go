package config

import "os"

type ServerConfig struct {
	HTTPListenPort string
	GRPCListenPort string
	GRPCClientHost string
	GRPCClientPort string
}

func LoadServer() ServerConfig {
	return ServerConfig{
		HTTPListenPort: os.Getenv("HTTP_LISTEN_PORT"),
		GRPCListenPort: os.Getenv("GRPC_LISTEN_PORT"),
		GRPCClientHost: os.Getenv("GRPC_CLIENT_HOST"),
		GRPCClientPort: os.Getenv("GRPC_CLIENT_PORT"),
	}
}
