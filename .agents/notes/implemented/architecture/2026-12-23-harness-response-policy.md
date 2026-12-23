# Agent Note: 广场和外部 API 共用 Harness 的发布响应策略

Status: implemented

## Problem

同一智能体在广场显示角色发言，外部 SSE 只显示步骤数。若直接转发完整的广场事件，已有 API Key 将突然获得过程内容，还可能收到私有任务字段。

## Decision

[运行策略](../../../../api/app/services/harnessconfig/config.go)将响应方式和 `include_steps` 一并固定在提交时的配置中。广场和 API 都支持同步、异步和流式。旧版本缺省开关时保留[广场协作记录](2026-12-17-agent-harness.md)和[外部接口](2026-12-20-external-agent-api.md)原行为。新建默认关闭，前台发布旧草稿前须先保存并验证明确的布尔值。

[运行快照](../../../../api/app/services/harness/control.go)按原配置筛选步骤，[两端的增量](../../../../api/app/services/harness/stream.go)共用位置和文本追加规则。开启时快照替换原列表，增量按步骤区分正文和公开思考。关闭时仅允许提前发送无需工具、委派和工作流的直接回答。无论开关如何，待审批时保留权限内的决定信息，后处理前的受保护文本始终隐藏。

已配置响应策略的 Harness 流以 `event:` 标明 JSON 的 `type`。快照、增量和 `step.completed` 共用 `node_id`、`role_name`、`kind` 和 `position`。临时角色按首次执行位置生成运行内别名，避免携带内部任务 ID。每条连接在快照后按位置报告新增的成功步骤，重连按 `run_id` 和 `position` 去重。只有已提交 `task.completed` 或 `run.succeeded` 的可见模型正文标记为 `is_role_result`。仅按步骤成功或任务结束判断会误收工具调用前的过渡语或失败子任务的旧输出。最终交付仍以 `run.completed` 的 `data.answer` 为准。

角色的 `id` 用于画布、委派和授权。保存时服务端对照已锁定的草稿，禁止修改主智能体的名称、内部 ID 和对外 ID。子角色和工作流使用独立的 `node_id` 指定对外标识，缺省保留原值，显式空串恢复默认。关联手动入口使用来源工作流的对外标识。输入映射、授权、坐标沿用不可变的内部 ID。服务端按画布节点的实际对外值检查唯一性，保留 `start`、`end` 和 `root`。引用团队递归使用调用方配置的标识作为前缀。运行时从原始配置认定 `is_main_role`，不根据用户填写的值推断。仅编排调试在名称空间不同时通过 `node_role_id` 关联画布。历史任务和续流使用提交时的 ID。

## Alternatives considered

由请求头控制详情会允许调用方自行扩大可见范围。仅在前端折叠步骤仍会把内容传给客户端。按当前发布动态判定则会改变旧运行的可见性。

## Consequences

外部消费者应按完成事件确认回答。开启过程后，模型返回的可展示思考内容也会对有权限的调用者可见。旧客户端请求累计步骤数仅适用于旧发布。编排调试保持原有展示。升级与回退见[运行维护指南](../../../guides/harness-operations.md)。

## Verification

[广场测试](../../../../api/tests/app/services/harness/plaza_response_test.go)和[外部接口测试](../../../../api/tests/app/services/harness/api_include_steps_test.go)通过本地模型和工具替身验证了增量先于完成、关闭时的字段过滤、审批和发布后回看。两组测试均通过 Go 竞态检查。未调用线上模型。
