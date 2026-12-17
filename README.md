<div align="center">
  <img alt="floqex" src="https://atmospheremao.com/uploads/information/20260412130400279.png" />
</div>

<div align="center">
<p>
  <img alt="License" src="https://img.shields.io/badge/license-apache2.0-purple.svg">
</p>
</div>

# Floqex

> 面向团队协作的 AI 应用平台，围绕工作空间组织智能体、知识库、记忆与模型供应能力。

Floqex 提供完整的 AI 应用构建与使用链路，包含 Web 前端、Go API 服务、向量检索微服务以及一组可直接通过 Docker Compose 启动的基础设施。你可以在工作空间内配置模型、构建工作流智能体、关联知识库、启用记忆能力，并将发布后的应用投放到广场供团队成员直接对话使用。

## 项目介绍

Floqex 的设计目标是把 AI 应用从“单点调用模型”升级为“可组织、可复用、可发布”的团队资产。项目以工作空间为边界管理成员、权限和资源，以可视化配置作为智能体的主要编排方式，并结合知识库检索、记忆读写和模型供应配置，形成一套适合内部协作与业务落地的 AI 应用平台。

## 功能模块

- `工作空间与协作`：支持工作空间切换、成员管理、邀请码加入与团队资源隔离。
- `智能体`：支持创建工作流型智能体，进行可视化编排、运行调试、保存与发布。
- `知识库`：支持上传文档创建知识库，进行文档管理、分段处理与检索参数配置，为智能体提供检索增强能力。
- `记忆能力`：在工作流中支持记忆读取与记忆写入，覆盖短期记忆、长期记忆与分段管理等场景。
- `模型供应`：统一管理模型供应商与模型资源，可为工作流、知识库和检索配置提供 LLM、Embedding、Reranker 等能力。
- `广场对话`：展示当前工作空间下已发布的智能体，成员可直接进入对话页面进行使用与查看历史会话。

<table>
  <thead>
    <tr>
      <th width="80">模块</th>
      <th>效果图</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td width="80">智能体</td>
      <td><img alt="智能体" src="https://atmospheremao.com/uploads/information/20260412143120393.png" /></td>
    </tr>
    <tr>
      <td width="80">知识库</td>
      <td><img alt="知识库" src="https://atmospheremao.com/uploads/information/20260412143146490.png" /></td>
    </tr>
    <tr>
      <td width="80">广场对话</td>
      <td><img alt="广场对话" src="https://atmospheremao.com/uploads/information/20260412142507527.png" /></td>
    </tr>
  </tbody>
</table>

## 从模板创建工作流智能体

在「智能体 → 创建智能体」中选择「工作流」，在智能体名称下方选一个模板，然后点击「创建」。默认的「空白工作流」只包含开始节点。使用案例模板时，名称留空会采用模板名。

| 模板 | 初始流程 | 运行前需要选择 |
| --- | --- | --- |
| 知识库问答 | 开始 → 知识库 → LLM → 输出消息，根据检索资料回答问题 | 已完成索引的知识库和语言模型 |
| 完整对话 | 读取会话记忆 → 识别意图 → 按需查询知识库 → 生成回复 → 写入短期记忆 → 输出消息 | 已完成索引的知识库、语言模型和记忆向量模型 |
| 文本摘要 | 开始 → LLM → 输出消息，概括原文并提取要点 | 语言模型 |

创建后，点击画布中的知识库或 LLM 节点，选择当前工作空间的资源。变量引用和提示词可以继续编辑。保存后，在运行面板的 `text` 中输入问题或原文进行调试。需要分享给团队时再发布。

### 试用「完整对话」

1. 在「知识库」节点选择已完成索引的知识库。为「意图识别」「生成回复」和「记忆添加」的摘要配置选择语言模型，三个节点可以使用同一个模型。
2. 打开「记忆管理 → 记忆模型配置」，选择并保存向量模型。保存工作流后，在运行面板中连续提问。
3. 例如，绑定含差旅政策的知识库后，先问「出差报销需要哪些材料？」。业务咨询会查询知识库。接着说「把刚才的回答整理成清单」，回顾上文和闲聊可以直接根据会话记忆回复。

两条分支都会将本轮问答的摘要写入短期记忆。记忆按登录用户和会话隔离。点击「重新开始对话」会开启新会话，原会话的记忆仍保留。

### 在画布上跟随运行

点击「运行」后，紫色边框和流动的连线标出正在执行的节点，绿色对勾和实线标出已完成的路径。在「完整对话」中，可以分别用业务咨询和闲聊验证分支选择，只有实际经过的分支会高亮。

当前节点移出视野时，画布会自动平移。拖动画布或点击「跟随中」可暂停跟随，点击「继续跟随」可回到当前节点。收起运行面板后仍能查看进度。运行结束后保留本次路径，下一次运行时重置。

### 定位运行错误

节点运行失败时，画布会用红框标出该节点并显示原因。点击卡片里的错误提示或运行日志中的「定位节点」，可以查看对应配置。展开日志卡片可查看原始报错。

例如，使用「完整对话」时留空 `text` 并点击「运行」，「记忆读取」会提示 `content` 为空。点击提示后，在运行面板标红的 `text` 输入框填入问题，再次运行即可。

### 升级和回退

先更新所有 API 实例，再发布前台，无需迁移数据库。知识库节点新增 `segment_text` 文本输出，原有 `segment_results` 数组仍可使用。已有工作流不受模板列表调整影响。

启用「完整对话」后，回退 API 时须保留个人记忆的读写隔离和访问过滤，避免旧版 API 把个人记忆展示给其他用户。回退到不支持 `segment_text` 的版本前，先将引用它的工作流改用 `segment_results`，并重新发布已上线的版本。

## 配置模型供应

在工作空间打开「模型供应 → 创建模型供应」，按服务端提供的接口选择「协议规范」。输入框中的示例地址仅作提示，请手动填写实际 API 地址、密钥和备注。可以一次添加多个模型 ID。供应与首批模型一起保存，任何一项失败都不会留下半条配置。

| 协议规范 | API 地址示例（Base URL） | 对话时自动追加的路径 | 鉴权 |
| --- | --- | --- | --- |
| [OpenAI Chat Completions](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create/) | `https://api.openai.com/v1` | `/chat/completions` | Bearer |
| [OpenAI Responses](https://developers.openai.com/api/reference/resources/responses/methods/create/) | `https://api.openai.com/v1` | `/responses` | Bearer |
| [Anthropic Messages](https://platform.claude.com/docs/en/api/messages/create) | `https://api.anthropic.com/v1` | `/messages` | `x-api-key`，版本 `2023-06-01` |
| [Gemini API](https://ai.google.dev/api/generate-content) | `https://generativelanguage.googleapis.com/v1beta` | `/models/{模型ID}:generateContent`，流式使用 `:streamGenerateContent?alt=sse` | `x-goog-api-key` |

- 使用兼容网关时，请填写推理微服务可以访问的受信任基址，保留网关前缀与版本路径。地址中不要填写完整的对话端点、密钥、查询参数或片段。Gemini 模型 ID 可以带一个 `models/` 前缀。
- 四种协议都支持文本生成，可用于工作流 LLM、意图识别和记忆总结。Embedding 和 Reranker 仍在原有的 OpenAI Chat Completions 兼容供应下配置，实际能力取决于网关。
- 在「管理模型」里，对已保存且启用的语言模型点击「测试连接」。系统会发送一次固定的简短请求，最多等待 30 秒，收到完整的非空文本后显示耗时。这次请求可能产生费用。要核对流式输出和思考模式，可在工作流中选择该模型调试。
- 思考模式取决于模型能力。Responses 请求推理摘要，Gemini 请求返回思考摘要。Claude 4.6 及更新系列使用自适应思考，手动思考模式预留 1024 个 token，最大输出需大于 1024。关闭开关时工作流隐藏独立的思考内容，模型仍可能在内部推理。
- 编辑时保留协议与地址可留空密钥。更换协议或地址必须重新输入密钥，若已有模型类型不兼容，请另建供应。修改供应会影响引用同一供应 ID 的已发布工作流。

本次协议扩展无需迁移数据库。原有 `openai` 保持 Chat Completions，另外三种协议的标识为 `openai-responses`、`anthropic`、`gemini`。已有实例请先更新并重建推理微服务，再更新 API，最后发布前台。默认 Compose 更新微服务时需设置 `MICROSERVICE_REBUILD=true`，前台需重新构建并完成静态文件复制。回退旧版前请先将使用新协议的工作流切换到兼容的供应并重新发布，保留原配置备份。

## 知识库文件导入

在「知识库」中创建知识库，或进入已有知识库的「文档」页添加文件。一次上传一个文件，默认上限为 20 MiB。创建时可先预览分段，保存后在文档列表查看处理状态。等索引完成后，用原稿中的独特编号做一次命中测试。

启用 Rerank 模型时，Score 阈值按重排模型返回的相关度分数过滤。达标的分段按分数取 Top K。使用线性加权时，Score 阈值按融合分数过滤。

| 文件 | 提取方式 |
| --- | --- |
| TXT、Markdown（.md / .markdown）、CSV | 直接读取 UTF-8 文本，CSV 保留原始行与分隔符 |
| Word（.docx / .doc） | DOCX 沿用内置解析器，旧版二进制 DOC 使用 API 镜像中的 Antiword |
| PDF、扫描 PDF、PNG、JPG / JPEG、TIF / TIFF、BMP、WebP | 自托管 [Docling Serve](https://github.com/docling-project/docling-serve) 提取正文、表格和图中文字，使用 RapidOCR |
| PPTX、XLSX | Docling 提取幻灯片文字和电子表格，表格以 Markdown 表示 |

知识库按提取的文字建立索引。没有文字的照片、图形的含义、音视频和以图搜图均不在此范围内。OCR 会受分辨率和排版影响，请在预览中核对编号、金额及表格行列。空结果、部分转换和转换超时都会报错，请检查文件、解除加密或拆分后重试。

### 管理后台的文件管理与上传设置

平台管理员可在管理后台的「文件管理」中查看所有工作空间已完成上传的知识库原件，包括尚未建库的文件。可按空间、名称、上传人、格式和归档状态筛选，查看数量与总大小，下载、重命名、归档或恢复文件。总大小按上传记录累加，重复上传的原件可能共享存储。

- 重命名须保留扩展名，已创建的知识库文档沿用原名称。归档会停止该上传记录的下载、预览和新导入。为保留已有索引、在途任务和重复上传引用的原件，归档不会释放存储空间。在「已归档」中恢复后可继续使用。
- 管理后台的「设置 → 文件管理」可设置系统单文件上限（1–100 MiB，默认 20）和默认上传分块大小（5–20 MiB，默认 5）。各项均按整数 MiB 填写。已有的工作空间上传限制仍然生效，知识库上传区会显示实际限制。
- 上传分块决定每次传输的字节数，知识库的分段规则仍在建库时配置。小于分块大小的文件一次传完。系统调低上限后，空间实际生效的上限取两者中较小值。已完成上传的文件仍可使用，正在上传的文件若不符合新设置需重新上传。

### 重复上传

新建知识库和追加文档时，浏览器在后台按 1 MiB 读取本地文件，计算 SHA-256 进行上传预检。相同工作空间内，同一用户的文件内容和格式相同时，直接复用原文件 ID 和名称，不再发送文件分块。改名或更改分块大小不影响结果。JPG 与 JPEG、TIF 与 TIFF、MD 与 Markdown 各视为同一格式。只命中已归档文件时，请联系平台管理员在管理后台的「文件管理 → 已归档」中恢复后再上传。

API 会核实原件仍存在且版本一致，对新上传独立计算摘要。旧客户端跳过预检或多人同时使用同一账号上传时，部分数据仍可能重复传输，合并后只保留一份新原件和一条上传记录。不同用户或工作空间各自保存原件。复用原件后仍可以按需在知识库中创建新文档。

历史文件首次匹配时可能稍慢。系统按归属、大小和格式筛选后分批补算 SHA-256，每批最多读取 128 个原件、合计不超过 100 MiB。前台一次最多连续检查 8 批，未检查完会提示重试并保留进度。升级不会批量扫描存储桶，也不会删除历史重复记录或对象。

### 分段预览

创建时点击「预览分段」最多显示前 10 段。页面标注「预览前 N 段」时，全文总数尚未统计。预览末段可能在取样边界截断，保存后按完整文件建立索引。如果封面或开头没有可用文字，仍可直接保存并查看最终处理状态。

- TXT、Markdown、CSV 和已有的完整转换文本从前 16 KiB 开始按需读取，最多取 256 KiB。DOCX 按需解压文字部分，最多提取 256 KiB 文字，跳过内嵌图片和附件。
- 首次预览 PDF、PPTX、XLSX 时，API 将原件流式发送给 Docling，指定前 5 页、前 5 张幻灯片或前 5 个工作表。服务仍需接收完整文件，大工作表和扫描件可能耗时较长。保存时单独转换全文。图片和旧版 DOC 在首次预览时完整转换，保存时复用结果。
- 当前页面在内存中保留同一文件最近 5 组分段设置的预览。API 在 Redis 中缓存成功的预览结果和可复用的取样文本 10 分钟，每次请求先验证工作空间和上传人。更换规则后重新分段，相同规则可直接复用结果。

### 部署文档解析服务

两套 Compose 都使用固定版本的 Docling CPU 镜像，容器名为 `floqex-docling`。首次拉取需为镜像与模型预留数 GB 磁盘。解析器只与 API 共享内部网络，不映射宿主端口。API 默认使用 `DOCLING_URL=http://docling:5001`，已有配置可沿用。单独运行 API 时，将它设为 API 可访问的受信任 Docling Serve v1 服务地址，另安装 `antiword` 处理 DOC。原始二进制文件将发送到配置的解析服务，请勿指定不受信任的地址。索引仍使用工作空间配置的 Embedding 服务。

默认单个 Docling 任务最多 200 页、115 秒，API 接受的转换响应最多 16 MiB。大文件还受分段后 RPC 消息大小限制。MinIO 保留原件和成功转换的全文，只有完整结果可供异步索引使用。备份和清理时请一并处理派生文件，确保所有 API 和微服务实例访问相同的 MinIO 存储桶。

已有部署请先备份 MinIO、数据库和环境配置，待在途索引任务结束后按下文升级。启动 `docling`，重建 API 和前后台镜像，更新微服务二进制和 Nginx 配置。API 启动时运行迁移 `2026_12_16_000001_add_file_management` 和 `2026_12_16_000002_add_upload_digest`，新增上传策略表、归档时间、内容摘要和索引。请在全部 API 实例升级、迁移成功后再开放新版页面。默认部署需让一次性 `frontend` 服务完成静态文件复制。旧版未合并的上传分片需重新上传，已完成索引的文档可继续检索，无需重建。

前台新增 `@noble/hashes`，本地开发请在 `frontend` 目录使用 Node.js 20.19 或更新版本运行 `npm ci`。若开发容器沿用旧依赖卷，请在更新镜像后单独重建前台容器和它的匿名依赖卷，可执行 `docker compose --env-file docker/.env -f docker/docker-compose-dev.yaml up -d --build --no-deps --renew-anon-volumes frontend`。自定义 Compose 项目名需沿用原来的 `-p` 参数。

使用自定义代理时，请允许上传接口单次请求达到 21 MiB（含表单开销），并将 Docling 的 `DOCLING_SERVE_MAX_FILE_SIZE` 设为 `104857600` 字节。回退前暂停新导入并等待队列处理完成，恢复原有代码、镜像与 Compose 配置，保留新增表、字段、原件和派生文件。旧版不会执行归档限制和自定义上传策略，回退期间应关闭文件操作入口。

若基础服务均已运行，可在维护窗口内从仓库根目录只更新以下服务。示例使用默认部署，开发环境将文件名换为 `docker-compose-dev.yaml`。命令会重建应用容器并中断现有连接。

```bash
MICROSERVICE_REBUILD=true docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build --force-recreate --no-deps docling microservice api frontend admin nginx
```

容器启动后等待模型加载完成，再用含文字的图片验证预览与检索。可通过 `docker compose --env-file docker/.env -f docker/docker-compose.yaml logs --tail 30 docling` 查看解析服务启动状态。

## 快速开始

### 1. 克隆项目

```bash
git clone https://github.com/allotroper/floqex.git
cd floqex
```

### 2. 准备配置文件

```bash
cp docker/.env.example docker/.env
```

首次部署前将 `docker/.env` 中的 `APP_KEY` 换成独立的随机密钥，修改示例服务密码，保持各服务与客户端配置一致。前台使用同源的 `VITE_API_BASE=/api`，后台默认端口为 `ADMIN_PORT=5174`。如果服务器同时对公网开放前台，请限制后台端口的访问范围，并在远程使用时配置 HTTPS。

### 3. 启动服务

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build
```

### 4. 初始化管理后台

`floqex-api` 启动时自动运行数据库迁移。首次创建独立的管理员账号 `admin` 时，随机初始密码只输出一次。等待构建和迁移完成后，从容器日志中查找「初始密码」。

```bash
docker logs floqex-api 2>&1 | grep -C 5 '初始密码'
```

1. 打开 [管理后台](http://localhost:5174)，用 `admin` 登录并修改初始密码。管理员和前台用户使用不同的账号与会话，管理账号没有工作空间。
2. 选择是否公开注册、注册时是否要求六位邮箱验证码。关闭公开注册后，可在「用户管理」创建普通用户。免邮箱验证的公开注册仍需通过图形验证码。
3. 按需配置 MAIL 并发送测试邮件，也可以跳过。确认设置后点击「完成初始化」。此前前台页面和普通业务 API 均不可用，完成后 [前台](http://localhost) 会自动更新。
4. 从左侧「设置」进入「策略规则」可修改注册和邮箱验证规则，进入「邮件服务」可配置 SMTP 和发送测试邮件。各项保存后下一次请求生效。在「用户管理」中可以创建用户、禁用或启用账号、重置密码。创建和重置均支持随机生成或手动设置，可要求下次登录先改密。生成的密码仅显示一次。

禁用用户或重置密码会立即撤销该账号在所有设备上的登录与续期凭据。旧页面在下次请求时返回登录页，已开始的工作流可继续运行。重新启用不会恢复旧凭据。

### 5. 管理后台用户名与密码

已登录时，从左侧「设置」进入「后台用户」，即可修改当前管理员的用户名和密码。用户名保存后，下次登录请使用新用户名。遗失密码或无法获取首次日志时，执行下方命令。

```bash
docker exec -it floqex-api /floqex/api/server admin reset-password
```

新临时密码仅显示在当前终端。所有管理员会话立即失效，请使用当前用户名和临时密码重新登录并改密。操作保留当前用户名、系统设置和初始化进度。重启不会重新生成密码，旧日志中仍可能保留已失效的初始密码，请限制日志访问权限。

### 6. 邮件配置

MAIL 选填。启用注册邮箱验证后仍可跳过 MAIL 完成初始化。此时用户请求发码会收到「未配置 MAIL」，无法跳过邮箱验证。验证码默认有效 15 分钟（`VERIFY_CODE_EXPIRE`），重发会替换旧码，验证成功即失效。

| 邮件来源 | 保存后的行为 |
| --- | --- |
| 环境变量 | 默认使用 `MAIL_HOST`、`MAIL_PORT`、`MAIL_FROM_ADDRESS` 和可选的 `MAIL_FROM_NAME`。需要认证时同时填写 `MAIL_USERNAME` 与 `MAIL_PASSWORD`。切回此选项将删除后台保存的邮件配置。 |
| 后台配置 | 整组优先使用后台填写的 SMTP 信息。服务器、端口和用户名均未改变时，密码留空会保留已保存的密码。 |
| 清空配置 | 清空后台 SMTP 配置，同时停用环境变量中的邮件服务。要恢复环境配置，请显式选择「环境变量」并保存。 |

后台的 SMTP 密码加密存储。单实例默认在首次保存密码时生成 `api/storage/keys/mail.key`，请持久化并妥善备份。多实例部署应在首次保存前为所有 API 实例设置相同、至少 32 字节的随机 `MAIL_ENCRYPTION_KEY`。密钥遗失或更换后需要重新填写 SMTP 密码。

### 7. 升级已有实例

备份数据库、现有配置、邮件密钥及上一版代码和镜像。保留原有 `docker/.env`、`APP_KEY` 和数据目录，检查 `VITE_API_BASE=/api` 和后台端口。若已使用自定义 Compose 项目名，所有 Compose 命令均需沿用该名称，例如 `docker compose -p floqex`。以下命令会按配置重建需要更新的容器，应用固定容器名并在 API 启动时执行迁移。

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build
```

如果仅更新了挂载的 API 源代码，请执行 `docker restart floqex-api` 以运行启动迁移。

升级依据原用户表或其迁移记录识别已有实例，即使用户数为零也不强制初始化。首次引入后台会生成独立管理员，改密后直接进入「策略规则」。保留旧版的公开注册、六位邮箱验证及环境邮件配置。重复启动不会覆盖已保存的设置。

迁移失败时先排查 `api` 日志，修复后重新启动。需要回退时先暂停外部访问，恢复配套的数据库备份、配置、密钥、代码和镜像。旧版不执行新版本的禁用和会话撤销规则，重新开放前请核对账号状态。

### 8. 开发环境

将上述命令的 Compose 文件换为 `docker/docker-compose-dev.yaml`。开发前台在 [5173](http://localhost:5173)，管理后台在 [5174](http://localhost:5174)。两端通过同源路径代理到同一个 API。两套 Compose 使用相同的 `floqex-<服务名>` 容器名和数据目录，同一台主机只运行其中一套。查看日志和重置密码沿用前文的命令。

```bash
docker compose --env-file docker/.env -f docker/docker-compose-dev.yaml up -d --build
```

### 9. 停止服务

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml down
```

## 许可证

本项目采用 `Apache License 2.0` 开源许可证。详情请参阅 [LICENSE](https://github.com/allotroper/floqex/blob/main/LICENSE) 文件，或访问 [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0)。

