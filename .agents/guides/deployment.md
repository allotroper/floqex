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

从前台侧栏进入「API 管理 → 文档与调试」。左侧可搜索接口，展开或折叠「智能体」「运行与审批」分组。所有接口文档均可查看。

在「身份验证」中选择自己创建且有权读取的 API Key，或手动输入完整密钥。选择后，调试页会按当前接口的授权范围列出智能体。发起调用时才会读取所选密钥，跨域调用需先确认目标地址。调试会真实执行请求。

所有智能体统一使用 `agents:run` 权限调用 `POST /agents/{app_id}/runs`。工作流在「开始」节点配置「API 响应方式」，Harness 在「运行策略」配置「响应方式」和「输出过程节点内容」，广场和 API 共用设置。发布后生效，默认同步返回。可通过 `GET /agents` 预览配置，`async` 和 `stream` 互斥，缺省视为 false。请求正文不能指定这两个字段，解析时以实际 HTTP 状态码和 Content-Type 为准。

- 非流式同步在成功后返回 HTTP 200 和 JSON，读取 `data.answer`。
- 非流式异步（`async: true`）返回 HTTP 202 和 JSON，仅表示已受理。保存 `data.run_id`，使用同一 Key 和 `runs:read` 权限调用 `GET /agents/{app_id}/runs/{run_id}`。当 `data.status` 为 queued 或 running 时稍后再查，为 succeeded 时读取 `data.answer`，失败时查看 `data.error_code`。在调试页可直接点击「带入运行 ID 查询结果」。
- 流式返回 HTTP 200 和 `text/event-stream`。每条 SSE 的 `data` 为 JSON。`run.started` 表示已开始，`message.delta` 的 `data.text` 为回答片段。以 `run.completed` 的 `data.answer` 为最终答案。`run.failed` 或缺少结束事件都不能视为成功。多个输出、工具调用或委派等场景下，回答片段可能等到执行结束后才发送。流开始前的错误仍返回 JSON。

调试页可展开查看脱敏的 SSE 事件。使用 cURL 调试时加 `-N -i`，从响应头确认实际类型。Harness 的 `include_steps` 由发布版本决定，提交参数和请求头均不能开启过程输出。初次调用、审批续流和重新连接使用同一次运行的配置。

- Harness SSE 的 `event:` 与 JSON 的 `type` 一致。开启过程输出时，`run.snapshot` 替换步骤列表，`step.delta` 和 `step.thinking` 分别追加正文和公开思考。用 `data.node_id`、`data.kind` 和 `data.position` 区分节点、步骤类型和本次执行。工作流使用自身节点 ID，`data.role_name` 仍表示所属角色名称。
- 每个成功的步骤在快照后单独发送一次 `step.completed`，包括没有增量的短步骤。要获取某个角色交付的正文，筛选 `data.is_role_result === true` 和目标 `data.node_id`，读取 `data.text`。编排画布上可查看节点 ID，子角色和工作流均可自定义。只取主智能体时，使用 `data.is_main_role === true` 配合 `data.is_role_result === true` 筛选。同一角色可以交付多次，审批恢复或重连时按顶层 `run_id` 和 `data.position` 去重。非流式结果可在 `data.steps` 中按相同条件筛选。受保护的草稿、工具参数、凭据和原始工具回执不会随步骤返回。
- 关闭时只接收回答和必要的运行状态、错误及审批信息。重连时清空旧预览，按新连接重新累积回答。

**Harness 内部调用与审批**

只需给 Key 授权入口智能体。已发布的 Harness 可在内部执行绑定的工作流、委派给同空间已发布的引用角色、调用角色绑定的服务账号 MCP 工具。提交运行时不能直接指定内部工作流、角色、工具或审批决定。若任一角色使用个人 MCP 凭据、技能脚本或创建技能草稿，提交会返回 HTTP 422。

工具需要确认时，非流式同步请求返回 HTTP 202 和 `data.status=waiting_approval`，流式请求以 `run.waiting_approval` 结束本次连接。异步调用可在回执或查询结果中看到同一状态。保存 `data.run_id` 和 `data.conversation_id`。工具等待审批期间无需重新提交任务。

在「API 管理 → API Keys」编辑发起任务的原 Key，为该 Harness 勾选「调用智能体」和「确认 MCP 调用」。查看审批明细和提交决定都要求 `agents:run` 和 `runs:approve`。旧 Key 不会自动获得新权限，给原 Key 补授权后可通过「查询运行记录」获取仍在有效期内的审批明细。

1. 收到 `waiting_approval` 时直接读取响应中的 `data.approvals`。同步响应、异步回执、SSE 事件和运行记录都使用同一数组结构。逐项核对工具名、读写类型、参数名和到期时间。接口不返回参数值或凭据。
2. 仅当 `policy=confirm` 且 `can_approve=true` 时，使用 `POST /agents/{app_id}/runs/{run_id}/approvals/{approval_id}` 提交决定。正文示例为 `{"decision":"approve","expected_revision":1,"command_id":"review-01"}`。拒绝时用 `reject`。版本号取该项的 `revision`，每个决定使用唯一命令标识，原样重试复用同一标识。收到 409 后重新查询运行记录。
3. `policy=admin` 时由工作空间管理员或所有者在「MCP 工具 → 待我审批」按运行 ID 核对并处理。签发人也可以在此处理发起人确认。批准后 Worker 继续原任务，拒绝或过期会终止任务。审批有效期为 24 小时。

**批准后继续接收 SSE**

- 在上述批准请求中加上 `Accept: text/event-stream`。如果原运行使用流式响应，审批提交成功后会直接在此请求上返回 SSE。沿用 `agents:run` 和 `runs:approve` 权限，无需额外授予 `runs:read`。调试页在批准时自动添加此请求头。拒绝、原运行是非流式或未明确请求 SSE 时，仍返回 JSON 审批回执。客户端按实际 Content-Type 解析。
- 断线后可以用同一 `command_id` 原样重试批准请求。也可以用原 Key 和 `runs:read` 调用 `GET /agents/{app_id}/runs/{run_id}` 并携带 `Accept: text/event-stream`。管理员在工作空间批准后也可用这种方式接回原任务。调试页在「查询运行记录」中勾选「恢复 SSE」。普通 GET 仍返回 JSON。
- 每次接回都会发送 `run.started`，沿用原 `run_id` 和 `conversation_id`。清空本地临时回答后再拼接本次连接的 `message.delta`，最终以 `run.completed` 为准。若再次收到 `run.waiting_approval`，按新审批项重新核对并提交决定。断线只关闭当前连接，Worker 继续执行。接回时按运行创建时的响应方式处理，重新发布不会改变已有任务。
- 两种接回方式都无需 `request_id` 或再次提交问题。非流式任务批准后可使用原 Key 和 `runs:read` 查询结果。同步调用若首次提交了 `request_id`，也可在批准后原样重试。未提交标识时，再发一次调用智能体请求会启动新任务。

如果 MCP 服务返回可显示的错误信息，调试页在「调用结果」中提供工具名、服务端错误内容和复制按钮。同步调用检查 HTTP 502 的 `data`，流式调用和恢复后的连接检查 `run.failed` 事件的 `data`，普通查询检查 JSON 响应的 `data`。查询本身可以返回 HTTP 200，运行是否成功以 `data.status` 为准。

保留原有 `error_code`。可选的 `error_message` 是脱敏后最多 2 KiB 的服务端文本，`tool_name` 是出错的工具，`mcp_http_status` 和 `mcp_rpc_code` 分别记录上游 HTTP 状态和 JSON-RPC 错误码。无可用文本时只按原有字段处理。若为 `needs_reconciliation`，请先核对外部写入，不能仅凭错误提示认定写入未生效。

这项变更无需迁移数据库。先更新 API，再重建并替换 `harness-worker`，最后更新前台。旧 Worker 未保存的错误内容无法补回。旧版 API 会忽略新增的失败回执，回退时保留已有运行记录。

此次调整沿用原有任务和调用记录表。升级前更新客户端以识别待审批回执，暂停外部提交，更新所有 Worker、API 和前台，再配置 `runs:approve` 并恢复提交。开发环境同样需要重建 `harness-worker`。回退前停止新提交，用当前版本处理完在途及待审批任务，再移除密钥中的 `runs:approve`。旧版服务会拒绝含未知权限的密钥。

工作流和 Harness 均可省略 `conversation_id` 创建会话。保存同步响应、异步回执或流式 `run.started` 事件中的 `data.conversation_id`。上一轮结束后，用同一 Key 调用同一智能体，将该值作为顶层字符串传回。调试页可点击「沿用会话追问」。

Harness 只接受本接口签发的会话 ID，不能沿用广场会话。ID 无效或无权访问时返回 404，格式错误返回 422，上一轮未结束时发起新请求返回 409。每轮最多带入最近 8 轮成功问答，合计不超过 32 KiB。升级前没有会话 ID 的 Harness 记录仍可查询，续聊需开启新会话。

工作流和 Harness 都可通过顶层 `request_id` 防止重复提交。每次新调用使用新的标识（最多 128 字节，不含空字符或首尾空白）。省略时每次提交都是独立运行。原样重试使用同一 Key、智能体和标识，保留 `query`、`conversation_id`、有序的 `attachments` 和工作流的 `inputs`。首次省略的参数重试时也要省略。对象字段顺序不影响匹配，数组顺序、显式零值和空字符串会参与匹配。同一标识用于不同请求时返回 HTTP 409。

重试会沿用原运行、会话、版本和响应方式。同步重试等待原结果，流式重试可能只回放最终回答，异步重试仍只返回 HTTP 202 和受理信息。查询接口支持该 Key 的所有 Harness 记录及异步工作流记录。同步和流式请求最多等待 5 分钟。反向代理应关闭响应缓冲并给同步请求留足读取时间。断开连接后，Harness 任务可能继续执行，同步或流式工作流可能中止。已失败或中止的运行不会因原样重试而重新执行。使用新标识重新执行前，先核对外部操作及记忆写入的结果。

异步工作流的请求参数保存在 `api_workflow_runs`，使用提交时固定的发布版本。每个 `harness-worker` 进程单独领取一个工作流任务，执行限时 5 分钟，结束后清除请求参数。进程异常退出时，排队任务可由其他进程领取。已经开始的任务不自动重试，开始后超过 6 分钟仍未结束时由运行中的 Worker 标记为 `interrupted`。重提之前先核实外部操作和记忆写入的结果。

### 使用外部 API 发送图片和文件

先[启用对话图片和文件](harness-operations.md#启用对话图片和文件)。查看 `GET /agents` 中当前发布应用的 `accepts_files` 和 `accepts_images`，缺省表示关闭。文件与图片各自授权。`file_limits` 返回单文件字节上限、整轮字节上限和附件数量上限，`image_limits` 额外限制图片格式、大小和像素。

使用同一把具备目标应用 `agents:run` 权限的 Key，向 `POST /agents/{app_id}/files` 发送单文件 `multipart/form-data`，字段名为 `file`。将回执中的 `data.type` 和 `data.file_id` 放入运行请求顶层的 `attachments`。仅图片可改用不重定向的公网 HTTPS 地址，端口须为 443。下载图片时不会携带 API Key。

可先向 `POST /agents/{app_id}/files/check-upload` 提交 JSON，通用文件传 `type` 为 `file`、`name`、`size_bytes`、`mime_type` 及原件的小写十六进制 `sha256`。命中时使用 `data.attachment` 的新回执，为空时再上传。无需发送本机路径。

工作流的 `input_fields` 会列出已绑定「文件读取」节点的单文件（`file`）和文件列表（`array[file]`）参数。查看每个参数的 `accepts_files` 和 `accepts_images`，在附件项的 `field` 里填写参数名。只有一个可用文件参数时可以省略 `field`。旧版工作流和 Agent 继续省略 `field`。

例如，工作流有报表列表 `reports` 和单张截图 `cover` 时，向 `POST /agents/{app_id}/runs` 提交以下请求。允许省略 `query` 只发送附件，工作流的其他必填参数仍需通过 `inputs` 传递。

```json
{
  "request_id": "compare-example-1",
  "query": "检查报表中的销售额是否与截图一致",
  "attachments": [
    {"field": "reports", "type": "file", "file_id": "<报表上传回执中的 file_id>"},
    {"field": "cover", "type": "image", "url": "https://example.com/after.png"}
  ]
}
```

同一项只能选择一种来源。不要传 Base64、data URI、空数组或 `null`。原样重试使用同一个请求号，更换附件、目标参数、顺序或 URL 请换请求号。HTTP 413 表示超限，422 表示输入或配置不合规，404 会隐藏无权访问的文件，409 表示请求冲突。拿到 202 后仍需查询运行终态。

文件按工作空间、应用和 Key 隔离，首次发送后还受原会话限制。共用一把 Key 的多个终端用户由接入方隔离各自的文件、会话和运行标识。不要把签名 URL 写入日志或可共享示例。

启用文件参数前，先更新全部 `harness-worker`，再更新 API 和前台。旧版 Worker 无法识别带有 `field` 的异步请求。无需迁移数据库。回退前先等待在途任务结束，恢复使用旧版附件配置的工作流和关联 Agent 发布版本。

### 工作流参数

运行工作流时，顶层 `query` 对应开始节点的 `text`，可选的 `conversation_id` 也放在顶层。将文件参数放入 `attachments`，其他自定义参数按已发布的名称和类型放入 `inputs` 对象。假设开始节点额外声明了城市、数量和加急标志，请求正文可以写成下面这样。

```json
{
  "query": "查询配送时间",
  "request_id": "delivery-001",
  "inputs": { "city": "杭州", "quantity": 2, "rush": false }
}
```

有 `agents:read` 权限的 Key 可从 `GET /agents` 返回的 `input_fields` 查看自定义字段、类型、必填状态和是否有默认值。省略选填字段时沿用发布版本的默认值，显式传入的 `0`、`false` 和空字符串会覆盖默认值。数组和对象直接使用 JSON，长编号建议用字符串。未声明字段、错误类型和缺少必填参数会返回 HTTP 422。更新开始节点后，需重新发布并刷新「文档与调试」。Harness 不接收 `inputs`。

空间所有者和管理员可按服务签发 Key。创建页默认选择「全部智能体」，允许访问本空间当前及后续发布的智能体。即使空间中还没有已发布的智能体也可以创建。选择「指定智能体」可按名称或 ID 筛选并勾选，批量选择只影响当前筛选结果。接口权限独立配置，支持全选和取消全选，至少选择一项。

列表只显示密钥前缀。新建 Key 的原创建者在仍有工作空间管理权限时，可从列表查看或复制完整密钥。既有 Key 只有摘要，无法找回原值，仍可继续调用。签发人的账号、会话版本或成员资格失效后，原 Key 将无法通过认证。更换密钥时先在调用方切换到新 Key，再删除旧 Key。不同 Key 的会话记忆和 Harness 任务相互隔离，新 Key 无法接手旧任务。停用或删除会阻止新请求，已开始的外部调用可能仍在运行。

启用再次查看前，先执行迁移 `2026_12_21_000004_add_api_key_ciphertext`，更新所有 API 实例，再发布前台。单实例在首次创建 Key 时生成 `api/storage/keys/api-key.key`，须持久化并单独备份。多实例应在首次签发前通过部署进程或密钥管理器，仅向 API 实例注入相同且独立的随机 `API_KEY_ENCRYPTION_KEY`（至少 32 字节）。不要放进多服务共用的 `docker/.env`。从单实例切换时使用原文件内容。

加密密钥丢失或配置不一致会导致已保存的密钥无法查看和复制。先恢复原加密密钥再创建新 Key。外部调用仍按摘要鉴权，不依赖解密。回退前暂停签发，回退前台和 API 时保留新增列与加密密钥。旧版本签发的新 Key 也无法找回原值。

升级智能体授权前，依次执行迁移 `2026_12_21_000002_add_api_key_all_apps` 和 `2026_12_21_000003_add_api_key_app_scopes`，再更新全部 Worker、API 和前台。原 Key 的智能体名单保持不变。旧版 Worker 会拒绝无法识别的授权，开发环境也需要重建 Worker 镜像。回退前先将目标版本不支持的授权改为指定名单并核对每行权限。若不同智能体的权限无法用同一份名单表达，需分开签发并切换调用方，或删除对应密钥。等待在途任务结束后再回退服务，保留新增列。

旧版 Harness 客户端需同时识别 HTTP 200 和 HTTP 202。检查已有 `agents:run` 授权是否允许调用方直接读取同步和流式回答，为需查询异步结果的 Key 授予 `runs:read`。升级时先执行迁移 `2026_12_20_000003_add_api_workflow_runs`，再更新 API、全部 `harness-worker` 和前台，最后启用异步。开发环境也需要重建 Worker 镜像，旧 Worker 无法处理工作流队列，写回 Harness 状态时还可能丢失异步设置。回退前暂停提交并等待任务结束，将异步编排改为旧版支持的方式并重新发布，保留运行表和历史结果。回退到固定返回 202 的 Harness 版本时需恢复轮询并检查查询授权。

启用工作流请求去重前，先执行迁移 `2026_12_21_000001_add_api_workflow_requests`，更新全部 API 实例后再发布前台和客户端。旧版 API 会拒绝工作流的 `request_id`。新表保留带标识的请求摘要及同步和流式运行的最终公开回答，异步结果仍保存在原运行表。回退前停止带标识的工作流提交，处理完在途请求并保留新表。不要删除标识后重发状态不明的请求，否则可能重复执行。

首次启用外部 API 时先备份数据库，暂停任务提交并等待在途任务结束。API 迁移会新增 `api_keys` 表及 `system_settings` 的 `server_url`、`api_prefix` 字段，已有实例默认沿用自动地址，无需重做初始化。同步更新 API 和 Harness Worker，确认 Worker 能处理来源为 `api` 的任务后再开放入口，并重新构建和发布前后台。回退前先关闭外部入口并处理完在途任务，避免旧 Worker 消费新来源的任务。保留新增表、字段和历史任务数据，回退到不支持外部 API 的版本后将无法使用外部接口。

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
