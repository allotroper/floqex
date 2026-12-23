# Agent Note: MCP 角色绑定采用最新策略，审批限定到单次调用

Status: implemented

## Problem

管理员将工具从逐次确认改为自动执行后，旧发布快照中的绑定仍指向此前的审核记录。角色校验会阻止所有新请求，即使这次问题并不需要使用该工具。

## Decision

本调整替代[运行受理](2026-12-17-agent-harness.md)和[外部 API](2026-12-20-external-agent-api.md)中固定 MCP 工具版本的规则。工作流、引用智能体、技能的版本选择和 API Key 权限保持原有语义。

[编排配置](../../../../api/app/services/harnessconfig/config.go)按服务和工具 ID 识别绑定，读取旧草稿和快照时只在内存中转换。新保存的配置继续使用旧客户端识别的跟随格式。[模型调用](../../../../api/app/services/harness/agent.go)每轮查询当前审核结果，仅在本次执行租约中保留模型看到的版本。若与受理时不同，[调用步骤](../../../../api/app/services/harness/mcp.go)单独记录本轮版本，避免并发任务互相覆盖。原有步骤沿用运行快照中的版本。

## Alternatives considered

仅在受理时获取最新策略，会使排队期间发生的变更阻断下一轮。派发时直接替换工具定义，则可能把参数和审批用于模型或审批人未见过的操作。

## Consequences

调整同一工具的策略后不用重新发布。模型获取工具定义后、派发前若策略或定义发生变化，原调用不能继续。替换服务身份导致工具 ID 变化时仍需重新授权绑定。升级与回退见[运行维护指南](../../../guides/harness-operations.md)。

## Verification

[回归测试](../../../../api/tests/app/services/harness/mcp_latest_test.go)使用固定旧快照和隔离工具替身。改动前 API、广场、调试及排队后切换策略均失败。改动后 `TestHarnessMCPLatestPolicy` 的 10 个子场景通过，覆盖禁用、禁止调用、模型生成期间变更和旧审批失效。测试未向外部工具发送请求。
