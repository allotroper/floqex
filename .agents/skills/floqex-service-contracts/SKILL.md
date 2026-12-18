---
name: floqex-service-contracts
description: 变更 Floqex 的 protobuf、gRPC、服务间配置、Compose、镜像、挂载或前后台代理时使用。
---

# 跨服务变更

## 双向 RPC

| 服务 | 客户端源 | 服务端源 |
| --- | --- | --- |
| dataset、inference | [api/client](../../../api/protobuf/client/) | [microservice/server](../../../microservice/protobuf/server/) |
| callback | [microservice/client](../../../microservice/protobuf/client/) | [api/server](../../../api/protobuf/server/) |
| chat | [api/client](../../../api/protobuf/client/chat_service.proto) | 目前仓库没有配对的服务端定义 |

1. 查两端调用和注册点。新增字段使用新编号，删除字段保留旧编号与名称，核对缺省值、嵌套 JSON 和版本交错时的行为。调整参数时检查超时、取消和业务错误的传递。
2. 同步两份源文件，各自保留模块对应的 `go_package`。新增服务同步维护[配对检查](../../../scripts/harness/proto.mjs)和负例。校验会忽略空行、行尾空白和各自的 Go 包路径，其他行需一致。
3. 使用 `protoc`、`protoc-gen-go`、`protoc-gen-go-grpc`，参考现有文件头核对工具版本。在两端各自目录执行 `./protogen <client|server> <服务名>`，检查两类生成文件的差异。例如修改 dataset 时运行

```sh
(cd api && ./protogen client dataset)
(cd microservice && ./protogen server dataset)
node scripts/harness/check.mjs api microservice
```

检查器只核对源定义、包路径和生成文件是否存在。重新生成才能核实生成物是否最新。还需验证请求能到达对端并读回预期字段，涉及回调时覆盖失败与重复回调。

## 配置与部署

- 对照[默认 Compose](../../../docker/docker-compose.yaml)、[开发 Compose](../../../docker/docker-compose-dev.yaml)、[部署示例](../../../docker/.env.example)及模块示例，追到进程实际读取位置。容器内用服务名和容器端口访问依赖，例如 `minio:9000`。
- 两套配置都挂载 Go 模块。开发环境用 Air，默认部署中 API 启动时重新编译，[微服务入口](../../../microservice/docker/entrypoint.sh) 在 `REBUILD=true` 时编译。核实实际运行的二进制。默认前台更新需重建镜像并运行一次性 `frontend` 服务，将产物复制到 Nginx 挂载目录。
- [API 配置](../../../api/library/config/config.go)优先查询 Viper 中的非空值，包括 `APPENV_` 前缀变量和本地环境文件，然后查询普通进程变量。[微服务配置](../../../microservice/core/env.go)初始化时会用模块环境文件中的非空值覆盖同名变量。只核对必要配置来源和脱敏后的生效值。
- 代理改动同时核对[前台 Vite](../../../frontend/vite.config.ts)、[后台 Vite](../../../admin/vite.config.ts)、[前台 Nginx](../../../docker/nginx/conf.d/default.conf) 和 [后台 Nginx](../../../admin/docker/nginx.conf)。前台不得代理管理员接口，后台只代理管理 API。核对路径重写、SPA 刷新、SSE 分块与超时。
- `node scripts/harness/check.mjs compose` 只做静态解析。两套配置共用容器名和数据目录，不能并行启动。要联调时先确认目标环境、挂载和现有数据，注意 [API 入口](../../../api/docker/entrypoint.sh)启动即迁移。不要用清卷或重置账号排查普通配置问题。
- 调整部署依赖时更新[对应的工程指南](../../README.md#工程文档)，写明需要重新构建还是重启、配置兼容性、数据备份和回退步骤。实际验收分别记录容器就绪、应用响应和关键业务读写。若首次启动方式也发生变化，按[根规则](../../../AGENTS.md)同步首页的快速开始。
