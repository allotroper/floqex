# Floqex Microservice

## Config
`.env 配置文件`
```shell
cp .env.example .env
```

## 快速启动
1. 编写配置文件
```shell
# cp .env.example .env
vi .env
```

2. 启动服务
```shell
go build -o server main.go && ./server

# 或者

air
```

## 开发相关
```shell
# install protoc plugin
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.28
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.2

# protobuf -> go
protogen <service_path:client|server> <proto_file_path>
```