# Agent Note: 外部智能体调用的身份和权限边界

Status: implemented

## Problem

同一个空间管理员可能为多个业务系统签发密钥。两个系统可能使用相同的请求标识和会话编号。若以签发人作为运行用户，系统之间就可能共享任务、记忆和个人授权。异步任务在提交后还可能遇到密钥被撤销或智能体下架。

## Decision

[管理入口](../../../../api/app/http/controllers/api/v1/external/keys.go)沿用前台登录和工作空间成员检查，仅所有者和管理员管理密钥。[外部入口](../../../../api/app/http/controllers/api/v1/external/agents.go)只接受独立的 Bearer 密钥。[授权服务](../../../../api/app/services/apikey/access.go)从摘要匹配的记录取得空间、签发人、成员关系和账号版本，核对接口权限与授权智能体的当前发布状态。

新 Key 额外保存[加密副本](../../../../api/app/services/apikey/secret.go)，绑定空间、Key ID、签发人、原成员关系、账号版本和摘要。旧 Key 仍只用摘要鉴权。列表不含原值或密文。查看与复制共用 `POST /api-keys/:key_id/reveal`，核对版本和原签发人资格后按需读取，禁止缓存。其他管理员可以管理权限或撤销 Key，不能读取原值。停用只阻止外部请求，原创建者仍可读取。前台关闭弹窗后不保留完整密钥，切换空间时取消未完成的请求。

[创建窗口](../../../../frontend/src/pages/api-management/KeyDialog.tsx)默认选中本空间全部已发布智能体，显式提交 `all_apps=true` 和空的 `app_ids`，包含后续发布的智能体。数据库默认值为 false，旧 Key 保留原名单。选择指定智能体时，[权限表格](../../../../frontend/src/pages/api-management/KeyPermissions.tsx)每行独立授权，未勾选任何权限的行不授予访问权。全选当前列表仍限定在这份名单内。

权限一致的指定名单沿用 `app_ids` 和 `scopes`。逐行权限不同时，`app_scopes` 按智能体 ID 保存非空权限列表，`all_apps=false`，`app_ids` 和 `scopes` 均为空数组。三种授权方式互斥，禁止把各行权限合并后授予所有智能体。列出智能体仅返回具有 `agents:read` 的已发布项。调用、查询运行记录和 Worker 复核时都要核对目标行的接口权限、空间和发布状态，并且只向执行层传递本次验证的智能体 ID。

[统一调用入口](../../../../api/app/services/external/run.go)使用 `agents:run` 授权执行。实际执行的发布快照决定同步 JSON、异步 JSON 或 SSE。同步和流式调用直接返回本次回答，流式成功以最终完成事件为准。异步调用只返回受理信息，另用同一 Key 的 `runs:read` 权限查询结果。

[Harness 任务](../../../../api/app/services/harness/api.go)以 `origin=api` 区分外部来源，该来源的 `harness_runs.user_id` 保存 Key ID。这样现有唯一索引能按空间、Key、智能体和请求标识去重。Worker 通过签发人的有效成员关系读取发布版本和共享技能，领取和执行任务时复查授权。原样重试沿用原任务的会话和响应方式，即使已完成，异步提交仍只返回受理信息。

[Harness 会话](../../../../api/app/services/harness/session.go)复用 `harness_sessions.conversation_id`。首轮在幂等判断后分配 ID，追问时校验来源、空间、Key 和智能体，锁定首轮记录后检查是否仍有未结束的轮次。仅将最近成功问答带入主角色上下文，不读写广场聊天表，也不加载个人技能授权。旧记录的会话 ID 为空时仅支持回查和原样重试，无需补造历史会话。

[工作流](../../../../api/app/services/external/workflow.go)从启用的发布快照运行。开始节点接收字面文本，短期记忆强制按 Key 和会话隔离，长期记忆在同一智能体下按 Key 归属。外部请求不写广场历史。

[工作流请求去重](../../../../api/app/services/external/workflow_request.go)只对显式传入的 `request_id` 生效。`api_workflow_requests` 按空间、Key、智能体和请求标识建立唯一索引。服务端在生成会话 ID 和应用发布默认值之前，对原始问题、会话参数和按对象键排序的自定义输入计算摘要。先匹配旧请求，再校验当前发布版本，避免重新发布后原请求无法重试。新提交通过唯一索引决定由哪个实例执行，异步任务在同一事务中入队。

同步和流式调用在事务外执行，重试只读取原运行的最终公开结果，不保存流式片段。若 API 进程意外退出，重试发现执行超过 6 分钟仍无结果时标为失败。已中止的图可能产生外部副作用，不能自动重跑。异步重试只查原队列记录的状态，读取答案仍需要 `runs:read`。

[异步工作流](../../../../api/app/services/external/worker.go)由现有 Worker 进程从数据库独立领取，固定提交时的版本 ID、Key 和会话。运行前复查授权，结束时清除请求参数。工作流可能执行外部操作或写入记忆，因此进程中断后只标记失败，不自动重放已经开始的图。查询按空间、智能体、Key 和运行 ID 隔离，切换已发布的响应方式不影响原记录的归属。

## Alternatives considered

直接复用广场的用户身份和消息记录会把外部服务的会话带入签发人的个人界面。为每个 Key 新建普通用户则会引入额外的成员、登录和权限生命周期。独立的任务来源可复用现有调度和去重机制。

## Consequences

统计或联表时必须先区分运行来源。更换 Key 后无法接手旧任务或沿用旧记忆。旧版全局会话节点、依赖个人审批或凭据的能力需要独立的授权方案，当前的支持范围见[接口文档](../../../../frontend/src/pages/api-management/ApiReference.tsx)。升级时同步更新 API 和 Worker，参见[部署指南](../../../guides/deployment.md#外部智能体-api)。

[浏览器调试](../../../../frontend/src/api/apiDebug.ts)直接调用外部接口，使用用户填写的 Key。与前台会话客户端分离可避免自动附加用户 JWT，也可防止外部接口的 401 触发前台退出。浏览器发往跨域目标前显示确认，切换调试服务时清除密钥和请求数据。

## Verification

`node scripts/harness/check.mjs api frontend` 和相关 Go 包的 `go test -race` 通过。[路由测试](../../../../api/tests/routes/external_test.go)覆盖真实鉴权、权限变更、记忆隔离、重新发布与撤销。[Harness 测试](../../../../api/tests/app/services/harness/api_test.go)覆盖跨 Key 拒绝、提交重放、Worker 撤权和结果投影。PostgreSQL 17 使用隔离实例，模型采用本地替身，未调用真实供应商。
