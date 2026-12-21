# Agent Note: 外部智能体调用的身份和权限边界

Status: implemented

## Problem

同一个空间管理员可能为多个业务系统签发密钥。两个系统可能使用相同的请求标识和会话编号。若以签发人作为运行用户，系统之间就可能共享任务、记忆和个人授权。异步任务在提交后还可能遇到密钥被撤销或智能体下架。

## Decision

[管理入口](../../../../api/app/http/controllers/api/v1/external/keys.go)沿用前台登录和工作空间成员检查，仅所有者和管理员管理密钥。[外部入口](../../../../api/app/http/controllers/api/v1/external/agents.go)只接受独立的 Bearer 密钥。[授权服务](../../../../api/app/services/apikey/access.go)从摘要匹配的记录取得空间、签发人、成员关系和账号版本，核对接口权限与授权智能体的当前发布状态。

[Harness 任务](../../../../api/app/services/harness/api.go)以 `origin=api` 区分外部来源，该来源的 `harness_runs.user_id` 保存 Key ID。这样现有唯一索引能按空间、Key、智能体和请求标识去重。Worker 通过签发人的有效成员关系读取发布版本和共享技能，领取和执行任务时复查授权。结果查询单独检查 `runs:read`，仅返回该 Key 的任务状态、最终答案和错误码。重放提交也无法获得答案。

[工作流](../../../../api/app/services/external/workflow.go)从启用的发布快照运行。开始节点接收字面文本，短期记忆强制按 Key 和会话隔离，长期记忆在同一智能体下按 Key 归属。外部请求不写广场历史。

## Alternatives considered

直接复用广场的用户身份和消息记录会把外部服务的会话带入签发人的个人界面。为每个 Key 新建普通用户则会引入额外的成员、登录和权限生命周期。独立的任务来源可复用现有调度和去重机制。

## Consequences

统计或联表时必须先区分运行来源。更换 Key 后无法接手旧任务或沿用旧记忆。旧版全局会话节点、依赖个人审批或凭据的能力需要独立的授权方案，当前的支持范围见[接口文档](../../../../frontend/src/pages/api-management/ApiReference.tsx)。升级时同步更新 API 和 Worker，参见[部署指南](../../../guides/deployment.md#外部智能体-api)。

[浏览器调试](../../../../frontend/src/api/apiDebug.ts)直接调用外部接口，使用用户填写的 Key。与前台会话客户端分离可避免自动附加用户 JWT，也可防止外部接口的 401 触发前台退出。浏览器发往跨域目标前显示确认，切换调试服务时清除密钥和请求数据。

## Verification

`node scripts/harness/check.mjs api frontend` 和相关 Go 包的 `go test -race` 通过。[路由测试](../../../../api/tests/routes/external_test.go)覆盖真实鉴权、权限变更、记忆隔离、重新发布与撤销。[Harness 测试](../../../../api/tests/app/services/harness/api_test.go)覆盖跨 Key 拒绝、提交重放、Worker 撤权和结果投影。PostgreSQL 17 使用隔离实例，模型采用本地替身，未调用真实供应商。
