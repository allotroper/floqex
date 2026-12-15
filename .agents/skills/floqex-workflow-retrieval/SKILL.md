---
name: floqex-workflow-retrieval
description: 修改或排查 Floqex 工作流节点、草稿与发布、广场对话、SSE 与取消、知识库检索、记忆读写或异步索引时使用。
---

# 工作流与检索

先确定受影响的入口，再按下列对应路径验证。用隔离工作空间和可重复的测试数据，记录实际覆盖的环节。

## 草稿、发布与节点

- [调试入口](../../../api/app/http/controllers/api/v1/app/workflow_controller.go) 克隆已保存的草稿，再绑定输入和运行上下文。[发布](../../../api/app/services/workflow/release.go) 把图写入 `OverrideConfigs`，[广场](../../../api/app/services/plaza/workflow_release.go) 从快照加载图并合并用户问题。保留这两条读取路径。
- 改节点时对照 [slug 注册表](../../../api/library/deepcore/workflow/nodes/nodes.go)、[内置节点列表](../../../api/library/deepcore/workflow/nodes/node_object.go) 和 [前端旧图转换](../../../frontend/src/api/workflow.ts)。保留旧图的节点 ID、输入输出名、连线和模板引用，字段改名时补兼容读法。
- 用旧图加载、保存、刷新并执行一次。发布可辨认的输出 A，再将草稿改成 B。调试应得到 B，广场仍得到 A，重新发布后广场才得到 B。

## 流式响应与停止

- [RunGraph](../../../api/library/deepcore/workflow/event.go) 负责关闭事件通道。新增发送逻辑要处理取消和超时，避免消费者退出后阻塞或在通道关闭后写入。
- [StreamData](../../../api/app/http/response/response.go) 按 `data: <JSON>\n\n` 写入并刷新。改事件时同时检查 [调试页](../../../frontend/src/pages/WorkflowDetail.tsx) 和 [广场页](../../../frontend/src/pages/PlazaChat.tsx) 的分块解析、`message` 增量拼接和开始节点返回的 `conversation_id`。
- 调试页用 `workflow_started` 的 `data.id` 请求停止。[取消表](../../../api/app/services/workflow/run_registry.go) 仅按运行 ID 在进程内查找。改停止逻辑时校验运行归属，不能据此假定已有跨实例取消或所有权检查。
- 分别回放正常结束、节点失败、调试中途停止、客户端断连。检查仍连接时的结束事件、节点状态与注册清理，并回读[广场历史](../../../api/app/services/plaza/chat.go)，确认成功轮次只写一次，失败或取消未被记成成功。

## 知识与记忆

- [保存工作流](../../../api/app/services/workflow/app_workflow.go) 时按工作空间归一化知识库和记忆读取节点的检索配置。[知识库节点](../../../api/library/deepcore/workflow/nodes/knowledge_base/knowledge_base.go) 运行时还会合并索引侧的向量模型字段。改动后核对实际生效的模型、权重、Top K、阈值开关和重排设置。
- 改 `retrieval_method` 要同时检查[前台的读取与提交转换](../../../frontend/src/api/dataset.ts)、[API 类型](../../../api/library/deepcore/knowledge/containers.go)和[微服务类型](../../../microservice/library/deepcore/knowledge/containers.go)。用非默认值保存、刷新、调试、发布，再核对 `SearchSegments` 收到的参数。
- [GetDataset](../../../api/app/services/dataset/dataset.go) 只接收资源 ID。新增或修改访问路径时，将资源归属与服务端运行上下文核对，并用另一工作空间的资源做反例。
- [记忆读取](../../../api/library/deepcore/workflow/nodes/memory_read/memory_read.go) 按会话来源查询。[记忆写入](../../../api/library/deepcore/workflow/nodes/memory_write/memory_write.go) 的短期写入使用 `source_id`，长期写入使用运行用户 ID。测试同会话读回、切换会话、切换用户和禁用记忆库，分别核对两类记忆的范围。
- [知识检索](../../../api/app/services/dataset/search_segments.go) 与 [记忆检索](../../../api/app/services/dataset/search_memory.go) 共用 [SearchSegments RPC](../../../microservice/app/rpc/services/dataset/dataset.go)。检查请求内嵌 JSON、集合名与分段类型。记录测试参数时去掉供应商密钥。
- [知识库命中测试](../../../api/app/services/dataset/hit_testing.go) 单独调用 `HitTesting` 并回查数据库分段。改公共检索逻辑时，用同一查询分别跑命中测试和工作流节点，比较生效参数、分段标识、顺序和节点输出。
- 分别测试命中、空结果、响应格式错误和 RPC 失败。现有知识检索会忽略结果反序列化错误，排查零命中时先核对微服务返回。

## 异步索引

1. 从 [文档派发](../../../api/app/services/dataset/document.go) 追到 [API 作业定义](../../../api/app/http/jobs/) 和 [微服务消费者](../../../microservice/app/jobs/)，逐项对齐队列名、消息字段、文档与分段标识，并检查 [状态回调](../../../api/app/rpc/services/callback/)。
2. 给测试文档加入唯一标记，等待回调完成后检索该标记，再修改、禁用或删除分段并复查。确认数据库状态和实际召回一致。
3. 改重试或补偿逻辑时，在隔离环境模拟重复投递、向量写入或回调失败，核对重复索引、残留分段和最终状态。仅验证派发时，明确列出未验证的消费与回调环节。
