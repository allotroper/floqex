# 部署与账号管理

在仓库根目录执行下列 Docker Compose 命令。使用[示例配置](../../docker/.env.example)准备独立环境。首次安装和升级已有实例的操作不同，不要覆盖现有配置。

## 首次部署

### 准备配置文件

```bash
cp docker/.env.example docker/.env
```

首次部署前将 `docker/.env` 中的 `APP_KEY` 和 `JWT_SECRET` 分别换成独立的随机密钥，修改示例服务密码，保持各服务与客户端配置一致。前台使用同源的 `VITE_API_BASE=/api`，后台默认端口为 `ADMIN_PORT=5174`。如果服务器同时对公网开放前台，请限制后台端口的访问范围，并在远程使用时配置 HTTPS。

### 启动服务

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build
```

## 初始化管理后台

`floqex-api` 启动时自动运行数据库迁移。首次创建独立的管理员账号 `admin` 时，随机初始密码只输出一次。等待构建和迁移完成后，从容器日志中查找「初始密码」。

```bash
docker logs floqex-api 2>&1 | grep -C 5 '初始密码'
```

1. 打开 [管理后台](http://localhost:5174)，用 `admin` 登录并修改初始密码。管理员和前台用户使用不同的账号与会话，管理账号没有工作空间。
2. 选择是否公开注册、注册时是否要求六位邮箱验证码。关闭公开注册后，可在「用户管理」创建普通用户。免邮箱验证的公开注册仍需通过图形验证码。
3. 按需配置 MAIL 并发送测试邮件，也可以跳过。
4. 在「服务器地址」中填写外部服务实际访问的地址和 API 前缀，或留空使用前台当前 API 地址。核对[对外调用地址](#外部智能体-api)后点击「完成初始化」。此前前台页面和普通业务 API 均不可用，完成后 [前台](http://localhost) 会自动更新。
5. 从左侧「设置」进入「策略规则」可修改注册和邮箱验证规则，进入「邮件服务」可配置 SMTP 和发送测试邮件。各项保存后下一次请求生效。在「用户管理」中可以创建用户、禁用或启用账号、重置密码。创建和重置均支持随机生成或手动设置，可要求下次登录先改密。生成的密码仅显示一次。

禁用用户或重置密码会立即撤销该账号在所有设备上的登录与续期凭据。旧页面在下次请求时返回登录页，已开始的工作流可继续运行。重新启用不会恢复旧凭据。

## 管理后台用户名与密码

已登录时，从左侧「设置」进入「后台用户」，即可修改当前管理员的用户名和密码。用户名保存后，下次登录请使用新用户名。遗失密码或无法获取首次日志时，执行下方命令。

```bash
docker exec -it floqex-api /floqex/api/server admin reset-password
```

新临时密码仅显示在当前终端。所有管理员会话立即失效，请使用当前用户名和临时密码重新登录并改密。操作保留当前用户名、系统设置和初始化进度。重启不会重新生成密码，旧日志中仍可能保留已失效的初始密码，请限制日志访问权限。

## 邮件配置

MAIL 选填。启用注册邮箱验证后仍可跳过 MAIL 完成初始化。此时用户请求发码会收到「未配置 MAIL」，无法跳过邮箱验证。验证码默认有效 15 分钟（`VERIFY_CODE_EXPIRE`），重发会替换旧码，验证成功即失效。

| 邮件来源 | 保存后的行为 |
| --- | --- |
| 环境变量 | 默认使用 `MAIL_HOST`、`MAIL_PORT`、`MAIL_FROM_ADDRESS` 和可选的 `MAIL_FROM_NAME`。需要认证时同时填写 `MAIL_USERNAME` 与 `MAIL_PASSWORD`。切回此选项将删除后台保存的邮件配置。 |
| 后台配置 | 整组优先使用后台填写的 SMTP 信息。服务器、端口和用户名均未改变时，密码留空会保留已保存的密码。 |
| 清空配置 | 清空后台 SMTP 配置，同时停用环境变量中的邮件服务。要恢复环境配置，请显式选择「环境变量」并保存。 |

后台的 SMTP 密码加密存储。单实例默认在首次保存密码时生成 `api/storage/keys/mail.key`，请持久化并妥善备份。多实例部署应在首次保存前为所有 API 实例设置相同、至少 32 字节的随机 `MAIL_ENCRYPTION_KEY`。密钥遗失或更换后需要重新填写 SMTP 密码。

## 外部智能体 API

首次初始化或进入后台「设置 → 服务器地址」时，填写调用方可访问的协议、域名或 IP 及可选端口，路径单独填入「API 前缀」。保存后刷新前台「API 管理 → 文档与调试」，基础地址、默认调试目标和代码示例会一起更新。留空或清空服务器地址后，文档自动使用前台的 `VITE_API_BASE`，相对路径按前台访问域名解析。

| 部署方式 | 服务器地址 | API 前缀 | 文档基础地址 |
| --- | --- | --- | --- |
| 默认代理 | `https://app.example.com` | `/api` | `https://app.example.com/api/v1/external` |
| 自定义网关 | `https://gw.example.com:8443` | `/team/api` | `https://gw.example.com:8443/team/api/v1/external` |
| 直连 API | `https://api.example.com` | `/` | `https://api.example.com/v1/external` |

调试会把 API Key 和请求参数发送至所选服务。只配置可信的 HTTPS 地址，确保代理转发 Authorization 请求头，关闭这些路径的请求头、正文和响应内容日志。域名、证书和代理转发规则需在部署环境中配置，前后台登录和管理接口的地址不受影响。

使用独立 API 域名时，浏览器会先确认目标。请在 API 的 `ALLOWED_ORIGIN` 中允许前台来源，并确保网关能处理 OPTIONS 预检以及 Authorization、Content-Type 请求头。也可以切换到「前台当前 API」验证本实例的授权和运行结果。此时请求示例跟随调试目标，接口文档仍展示对外地址。

在「API 管理 → API Keys」中点击「调试」可按该 Key 筛选接口和智能体。每次进入调试页都要自行填写完整密钥。调试会真实执行请求，停止等待后已提交的任务可能仍在运行。Harness 返回 HTTP 202 时，使用同一个 Key 和返回的任务 ID 查询最终结果。

空间所有者和管理员按服务签发 Key，选择接口及具体智能体。完整密钥仅在创建时返回一次。签发人的账号、会话版本或成员资格失效后，原 Key 将无法通过认证。更换密钥时先在调用方切换到新 Key，再撤销旧 Key。不同 Key 的会话记忆和 Harness 任务相互隔离，新 Key 无法接手旧任务。停用或撤销会阻止新请求，已开始的外部调用可能仍在运行。

升级时先备份数据库，暂停任务提交并等待在途任务结束。API 迁移会新增 `api_keys` 表及 `system_settings` 的 `server_url`、`api_prefix` 字段，已有实例默认沿用自动地址，无需重做初始化。同步更新 API 和 Harness Worker，确认 Worker 能处理来源为 `api` 的任务后再开放入口，并重新构建和发布前后台。回退前先关闭外部入口并处理完在途任务，避免旧 Worker 消费新来源的任务。保留新增表、字段和历史任务数据，回退到旧版后将无法使用外部接口。

## 升级已有实例

升级前按涉及的模块核对[模型协议与工作流](workflows.md#版本兼容与回退)、[文档解析与索引](datasets.md#升级与回退)及 [Harness 运行环境](harness-operations.md#部署和升级)。尤其要先处理在途任务，再切换 API 和 Worker。

备份数据库、现有配置、邮件密钥及上一版代码和镜像。保留原有 `docker/.env`、`APP_KEY` 和数据目录，检查 `VITE_API_BASE=/api` 和后台端口。若已使用自定义 Compose 项目名，所有 Compose 命令均需沿用该名称，例如 `docker compose -p floqex`。以下命令会按配置重建需要更新的容器，应用固定容器名并在 API 启动时执行迁移。

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build
```

如果仅更新了挂载的 API 源代码，请执行 `docker restart floqex-api` 以运行启动迁移。

升级依据原用户表或其迁移记录识别已有实例，即使用户数为零也不强制初始化。首次引入后台会生成独立管理员，改密后直接进入「策略规则」。保留旧版的公开注册、六位邮箱验证及环境邮件配置。重复启动不会覆盖已保存的设置。

迁移失败时先排查 `api` 日志，修复后重新启动。需要回退时先暂停外部访问，恢复配套的数据库备份、配置、密钥、代码和镜像。旧版不执行新版本的禁用和会话撤销规则，重新开放前请核对账号状态。

## 开发环境

将上述命令的 Compose 文件换为 `docker/docker-compose-dev.yaml`。开发前台在 [5173](http://localhost:5173)，管理后台在 [5174](http://localhost:5174)。两端通过同源路径代理到同一个 API。两套 Compose 使用相同的 `floqex-<服务名>` 容器名和数据目录，同一台主机只运行其中一套。查看日志和重置密码沿用前文的命令。

```bash
docker compose --env-file docker/.env -f docker/docker-compose-dev.yaml up -d --build
```

## 停止服务

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml down
```
