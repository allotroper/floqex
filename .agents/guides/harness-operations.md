# Harness 运行环境与代码沙箱

应用配置与工具授权见[角色配置与 MCP 工具](harness.md)。以下命令使用[默认 Compose](../../docker/docker-compose.yaml) 和[开发 Compose](../../docker/docker-compose-dev.yaml) 对应的服务名，部署命令见[部署与账号管理](deployment.md)。

**升级前请检查代码节点。** 工作流调试和已发布流程中的 Python 节点统一使用独立沙箱。未配置、证书错误、隔离失败或语言不受支持时，代码步骤会失败。旧版 `CodeExecuteWorker` RPC 保留协议并返回 `FailedPrecondition`，不再启动共享 Python 进程。普通工作流无需配置脚本服务。

## 部署和升级

升级前备份数据库和对象存储，暂停新提交并处理在途任务。按以下顺序更新。

1. 更新 Nginx 配置并重新加载。推理 gRPC 仅允许受信服务通过内网访问，自定义代理也要禁止外部转发 `HarnessRound` 和 `HarnessRoundStream`。对广场的 SSE 响应关闭代理缓冲，或保留服务端返回的 `X-Accel-Buffering: no`。
2. 更新推理微服务。旧服务不支持流式方法时，Worker 只会在未收到任何帧且服务明确返回方法未实现时改用原接口，已输出部分内容的请求不会因此重发。
3. 停止旧 Worker。使用新 API 执行 `migrate up`，确认 `2026_12_18_000001_add_harness_stream`、`2026_12_18_000002_add_harness_thinking`、`2026_12_18_000003_add_mcp_catalog` 和 `2026_12_18_000004_add_tool_runtime` 已应用，再更新所有 API 实例。后两项创建 MCP 目录、凭据和调用审批记录，即使未开放远程服务也需要迁移。前两项为步骤增加委派文本、公开正文和独立的思考展示字段，为广场消息增加可选的运行标识。已有工作流数据保留，已有有效工作流发布会补建版本。
4. 确认 `2026_12_18_000005_add_skill_catalog`、`2026_12_18_000006_add_skill_grants` 和 `2026_12_18_000007_upgrade_skill_catalog` 均已应用。前两项创建技能草稿、发布版本、个人授权和脚本许可，并扩展调用记录。第三项兼容开发期的旧表结构。如果旧列 `skills.draft` 或 `skill_versions.document` 所在表已有数据，迁移会停止。保留原表，先转换草稿并将旧版本转存至私有对象存储，核验内容后再升级。API 和 Worker 需访问同一个无公开策略的私有 MinIO 桶。发布时使用 `skills/` 前缀保存不可变内容，回读并校验摘要后才更新数据库。已有应用默认没有技能绑定或创建草稿权限。
5. 确认 `2026_12_18_000008_manage_system_skills` 已应用。原有「会议纪要」和「文案审校」的技能 ID、发布版本和正文随迁移一次性入库。此后系统目录以后台记录为准，重启不重新启用已停用或归档的技能。后台后续发布的版本仍使用私有 MinIO。
6. 确认已应用 `2026_12_20_000003_add_api_workflow_runs`。Worker 启动时会检查这张表，并在 Harness 步骤之外单独领取外部 API 的异步工作流。升级全部实例后再发布异步配置，详见[外部智能体 API](deployment.md#外部智能体-api)。
7. 重建并替换 Worker，最后更新前台和管理后台。旧版 API 会忽略 `harness_template` 并创建空白团队。模板沿用现有草稿结构。回退时先停止新提交，处理待审批和待核对项并排空任务。确认没有旧 Worker 无法处理的 `mcp.call`、`load_skill`、`read_skill_file`、`run_skill_script` 或 `create_skill_draft` 步骤后再按相反顺序回退应用。保留新增表、列、加密密钥及代理访问限制。回退前另行保存技能版本和绑定清单，保留私有对象。旧客户端或服务不能编辑带工具或技能绑定的配置。

**远程 MCP 升级。** 启动 Worker 前确认 API 已应用 `2026_12_22_000001_upgrade_mcp_generations`。早期开发库即使已记录 `add_mcp_catalog`，仍可能缺少 `generation`。迁移将缺失的连接和工具代号补为 0，保留已有记录，并按连接、代号和工具名建立唯一索引。回退时保留这两列和新索引。不同代已存在同名工具时，旧版服务无法区分它们，应停止 MCP 调用并使用兼容版本。

**全局 MCP 域名设置升级。** 旧 Worker 只读取 `MCP_ALLOWED_HOSTS`。先暂停提交，待在途调用结束后停止旧 Worker。更新 API 并确认已应用 `2026_12_22_000002_add_mcp_domain_policy`，再重新构建并启动全部 Worker，最后更新管理后台。开发版 Compose 的 Worker 也需要重建镜像。首次保存前，API 与 Worker 应使用相同的 `MCP_ALLOWED_HOSTS`，留空禁用远程 MCP。

在管理后台「MCP 工具管理」→「配置域名访问」选择白名单、不限制域名或禁用。保存后各进程从数据库读取，后续调整无需改环境变量或重启。到 MCP 工具页测试连接并预览同步结果。回退前保留策略表，将旧版 API 和所有 Worker 的环境变量对齐到现行白名单，禁用时留空。旧版无法表达不限制域名，需先确定允许的域名，否则保持远程 MCP 禁用。

**Harness 工作流绑定升级。** 绑定、返回字段和运行状态沿用已有的 JSON 快照及步骤表，无新增迁移。先检查工作流发布记录是否指向同一空间内的有效版本，缺少快照的工作流需重新发布。旧 Worker 也能领取 `workflow` 步骤，旧客户端保存时可能丢失字段。暂停提交并停止旧 Worker，替换 API 和全部 Worker，最后更新前台再开放配置。旧任务恢复时沿用入场配置。

画布坐标保存在草稿的 `layout` 中。角色沿用角色 ID，工作流使用 `binding:<绑定 ID>`，两者必须属于当前配置。开始和结束分别使用 `terminal:start` 和 `terminal:end`。移动卡片不改变绑定数组顺序，删除节点时一并删除其坐标。布局变更无需迁移数据库。

草稿的 `end_detached` 缺省或为 `false` 时，主智能体经已有结果处理步骤或直接连接结束。`true` 只允许保存在未接通的草稿中，调试、发布和运行都会拒绝。重接时须显式提交 `false`，防止旧客户端误恢复连线。先升级 API 再更新前台。回退前在新版中接回已断开的结束节点，使用「自动布局」并保存，确认草稿中没有旧版无法识别的坐标或待连接状态。

草稿允许暂时未连接的角色和工作流。没有委派时显式提交 `delegations: []`。工作流还没有接完时，`pending_workflows` 按片段记录有序的 `workflows`，以及可选的 `from` 或 `to`。端点使用 `start`、`end` 或 `role:<角色 ID>`。接通后写入既有工作流或委派配置，全部接通时显式提交 `pending_workflows: []`。服务端拒绝旧客户端省略仍有内容的字段。调试、发布时，未连完的片段或从主角色不可达的角色将触发 422。升级时先更新 API，再更新前台。回退前完成连线或备份未完成的草稿，避免旧服务忽略未接入的工作流。无需新增数据库列。

工具及角色间工作流中来源为 `argument` 的输入可选填 `description` 和 `required`。未设置时沿用原工作流的必填与默认值规则。旧版 API 或 Worker 可能忽略这些字段。开放前用选填参数验证保存回读、模型收到的工具定义和漏传时的拒绝行为。回退时先停用依赖额外必填约束的版本，避免旧实例按选填处理。

角色之间的有序节点保存在 `delegations[].workflows` 中，保留连线并移除全部节点时显式传入空数组。连线和未完成片段的 `trigger` 分别取 `sequence`（依次执行）或 `on_demand`（按需调用），`description` 保存调用说明。未指定方式时按旧规则处理，带工作流的连线自动执行，角色直连按需委派。单个按需工作流沿用角色或团队的 `workflows.tools`。这些字段均保存在已有 JSON 中，无新增数据库迁移。

显式指定连线方式或说明的委派使用第 3 版检查点，新 Worker 仍能恢复第 1、2 版任务。先暂停提交并完成相关数据库迁移，替换所有 Worker，再更新 API 和前台，最后开放配置。开发版 Compose 也需要重建 Worker。回退前应当切回兼容的发布版本，用新 Worker 完成或妥善处理所有使用新版检查点的运行，包括暂停和待审批任务。保留新版草稿备份，避免旧程序按有无工作流重新解释触发方式。

手动调用设置保存在 `workflows.manual`。可选的 `source_binding_id` 指向同一团队中唯一的来源节点，两者的工作流和版本策略必须一致。调用参数、说明、默认处理方式独立保存。旧版独立手动条目没有此字段，沿用原配置。关闭或删除来源需一起移除对应条目，最后一条移除后显式提交空数组。配置沿用已有 JSON，无数据库迁移。升级时先更新 API 和 Worker，再更新前端。回退到不认识该字段的版本前备份草稿，并避免从旧版编辑器重存关联条目，否则手动调用可能与原节点脱离。

**暂停和回退。** 只读图在未完成时可重试。含记忆写入的图会在派发前更新 `harness_operations` 中该步骤的运行记录，完成后和检查点一起提交最终回执。派发后丢失确认、暂停或取消时，状态为 `needs_reconciliation`、错误码为 `write_unconfirmed`。用运行和步骤标识核对目标记忆及操作回执，避免直接重发。回退前暂停新任务，保留新版 Worker 处理运行中、暂停和待审批任务，另行核对结果不明的写入。备份带绑定和返回字段的草稿及快照，切回兼容的发布版本后再回退程序。旧程序无法读取的配置暂时保持停用。

后台按工作空间管理资源无需额外迁移。平台管理员新建或导入的团队技能使用实际工作空间 ID 和 `owner_id=0`。更新所有 API 和 Worker 后再开放该入口，旧实例无法加载这类版本。回退前检查相关应用绑定及在途任务，保留能读取这些版本的实例直至任务结束。

模型参数和角色时限分别保存在草稿和发布快照的 `model_params` 和 `timeout_seconds` 字段中，无需为此新增数据库列。旧 Worker 会忽略角色模型参数，仍会在 90 秒后终止调用，旧推理服务仍有 10 分钟限制。所有实例升级完成后再恢复新任务。回退到旧版后，重新保存草稿可能会丢失自定义参数和时限。

从包含旧版核价工具的版本升级时，需检查角色指令。系统读取旧草稿和发布快照时忽略原授权，保留已有角色、用户指令和历史记录。若原指令依赖该工具，请修改后重新发布。升级时仍等待执行旧核价步骤的任务会以 `invalid_action` 结束。

开发容器启用 `USE_AIR=true` 时，API 每次热更新都会在开始接收请求前，用新编译的程序检查并执行待应用的数据库迁移。已执行的迁移会跳过，失败时本次启动会停止。管理员初始化仍由容器首次启动的 `migrate up` 负责。普通服务和 worker 的启动行为保持不变。

两套 Compose 均包含独立的 `harness-worker`，API 迁移并通过健康检查后启动。沿用对应的 `--env-file docker/.env` 与 Compose 项目名，执行[已有实例升级](deployment.md#升级已有实例)中的 `up -d --build`。在开发环境修改 Go 代码后也需要重建 worker。API 使用 `APP_SNOWFLAKE_MACHINE_ID`，worker 使用 `HARNESS_WORKER_MACHINE_ID`，默认分别为 1 和 2。多个进程必须使用不同编号，并连接同一 PostgreSQL、MinIO、RabbitMQ 和推理服务。若本机有独立的 `api/.env`，确认其配置与 Compose 一致。

任务持续排队时先查看 `harness-worker` 是否运行并连接正确的数据库，再检查推理服务和模型配置。

## 启动和验证后台任务

1. 备份数据库和对象存储。在 `api/` 执行 `go build -o server .`，按[部署和升级](#部署和升级)的顺序执行一次 `./server migrate up`。确认新增的 `harness_*` 表存在。首次迁移产生的管理员凭据请妥善保管。
2. API、提交进程和每个 worker 使用同一个数据库，分别分配不同的 `APP_SNOWFLAKE_MACHINE_ID`（1 至 1023）。确认各进程实际读取的环境文件和配置。worker 使用现有 MinIO 配置，要求私有桶且能读取桶策略。检测到自定义桶策略时拒绝读写，不会自动修改策略。请勿为此放宽现有存储权限。
3. 单独启动 `./server harness-worker`。每进程一次领取一个步骤，使用 30 秒租约，定期续租。默认连接现有 RabbitMQ 的独立队列 `floqex.harness.wakeup.v1`，通知只携带标识。队列离线时仍按数据库状态领取。进程收到终止信号后停止领取，未完成的尝试可在租约过期后接管。
4. 在另一进程执行 `./server harness-submit < task.json`。以下文件示例需要替换为同一空间、应用和当前有效应用所有者的真实 ID。请求标识由调用方为每次新任务生成。此命令只供可信运维人员使用。

```json
{
  "workspace_id": "<workspace-id>",
  "user_id": "<owner-id>",
  "app_id": "<app-id>",
  "request_id": "example-report-001",
  "steps": [
    {"kind": "file.write", "input": {"path": "working/report.json", "base_version": 0, "content": {"amount": 3600}}},
    {"kind": "file.read", "input": {"path": "working/report.json", "version": 1}}
  ]
}
```

重复提交相同请求会返回原运行 ID、当前状态和错误码。相同标识修改输入会报冲突。`queued` 只表示已受理。内核按步骤保存结果和事件，最后一步提交后为 `succeeded`。若写入响应丢失或进程中断，worker 会按操作 ID 核对回执，无法确认时进入 `needs_reconciliation`。请先核实实际结果，禁止换请求标识盲目重提。结构化输入和结果保存在受控数据库中，勿传入凭据。

当前命令支持 JSON 文件。文件路径相对于任务根目录，最长 1024 字节。单文件及一次提交的步骤输入总量各限 4 MiB，每次最多 64 步。新建指定 `base_version=0`，更新必须匹配最新版本，读取指定正版本号。文件按空间、用户和运行隔离，MinIO 保存内容，数据库保存路径和版本。写入缺省 `content` 时使用上一步结果。可用 `sandbox.python` 调用隔离的 `main(args)`，传入 `code`、可选对象 `args` 和 `timeout_seconds`。未指定参数时使用上一步 JSON 对象，首步默认为空对象。只回传 JSON 结果，持久化需单独执行文件写入。

## 部署专用沙箱节点

使用独立 Linux 执行节点，预先安装 Docker 和无自定义参数的 `runsc` 运行时。预装并审核按 SHA-256 固定的 Python 镜像，要求含 GNU `/usr/bin/timeout` 和 `/usr/local/bin/python3`，无凭据、隐式卷或自定义宿主挂载。由受信节点管理本机容器引擎。禁止把引擎套接字、源码、平台服务凭据或 MinIO 数据卷交给任务。现有 Compose 的 API 和微服务容器不适合作为脚本运行环境。

在 `api/` 构建 `go build -o harness-sandbox ./cmd/harness-sandbox`。在专用 Linux 节点上按实际环境替换以下参数，证书和私钥从源码目录以外的受控路径只读加载。

```sh
./harness-sandbox -enable-runsc -listen '<private-ip>:9443' \
  -client-ca '<worker-ca.pem>' -cert '<server.pem>' -key '<server.key>' \
  -docker /usr/bin/docker -image '<repository>@sha256:<digest>' -max-concurrent 2
```

网络入口只向受信 API 和 worker 开放。使用专用 CA 和 TLS 1.3 双向认证，服务端证书须匹配访问域名或 IP。客户端证书唯一的 URI SAN 为 `spiffe://floqex/harness-worker`。在 API 和 worker 配置 `HARNESS_SANDBOX_ENDPOINT`（形如 `https://sandbox.internal:9443`）、`HARNESS_SANDBOX_CA`、`HARNESS_SANDBOX_CERT` 和 `HARNESS_SANDBOX_KEY`，后三项为进程可读的服务端 CA、客户端证书和私钥路径。配置及证书轮换后重启对应进程。

每次请求校验容器运行时、非特权用户、禁网、只读根文件系统和挂载。单次限 1 CPU、256 MiB 内存、32 个进程，默认 30 秒、最长 300 秒。脚本和参数仅通过标准输入传递。服务无法确认清理时停止接单，人工核查残留容器后才能重启。异常断电后也须核查残留实例。上线前在目标节点实测并发隔离、超限终止、取消清理、证书拒绝及无可用运行时时拒绝执行。

**沙箱启用与回退。** 两套 Compose 均不部署代码执行节点。启用前在独立节点完成验收，通过部署环境配置 API 和 worker 的远端地址和只读证书。默认 worker 没有证书挂载，需要时通过 Compose 覆盖文件单独提供。回退前停止提交，保留兼容的 worker 处理在途任务，核对未知写入并保留新表和对象。不要重新开放共享进程执行用户代码。
