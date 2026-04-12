# Floqex Docker

入口 compose 位于：

- `docker/docker-compose.yaml`（默认环境，仅暴露 nginx 端口）
- `docker/docker-compose-dev.yaml`（开发环境，保留各服务端口映射）

环境变量文件位于：`docker/.env`

## 启动

在仓库根目录执行：

```bash
docker compose -f docker/docker-compose.yaml up -d
```

开发环境（包含各节点端口）：

```bash
docker compose -f docker/docker-compose-dev.yaml up -d
```

首次可用模板初始化：

```bash
cp docker/.env.example docker/.env
```

容器持久化数据统一放在：`docker/volumes/`
