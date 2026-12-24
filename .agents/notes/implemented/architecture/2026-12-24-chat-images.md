# Agent Note: 对话图片按运行和任务授权

Status: implemented

## Problem

选图通常早于运行创建。工作流可以经过多个节点，Agent 可以委派、调用绑定工作流或等待审批。直接把可下载链接放进提示词或通用变量，会让不需要图片的步骤也能获得内容，并使长时间等待的任务受签名链接有效期影响。

## Decision

- [前台附件草稿](../../../../frontend/src/components/attachmentDraft.ts)只在浏览器内存中保存所选文件。用户发送或运行时才上传，文件全部就绪后按草稿顺序提交引用。取消时中止请求并忽略迟到的响应。上传与受理分开，已写入但未绑定的文件仍需按期回收。
- [附件服务](../../../../api/app/services/attachments/)将上传和受限 HTTPS 导入统一成有序引用。文件归属包含工作空间、入口应用、调试或广场用户或外部 Key。首次受理时用同一事务锁定会话、运行和有效期。请求查重使用原始有序来源摘要，异步执行只保留已解析的引用。
- [内容查重](../../../../api/app/services/attachments/dedup.go)在相同归属和格式内按原件 SHA-256 与大小查找有效对象。文档原件摘要和含提取文字的对象摘要独立保存。服务端校验对象后重新加锁确认可用，给每次发送单独签发引用。直接复用旧引用会混淆会话权限和保留期。[清理进程](../../../../api/app/services/attachments/cleanup.go)在同一对象最早的记录上串行处理过期引用，保留仍有其他引用的对象。
- [工作流](../../../../api/app/services/workflowruntime/vision.go)只给运行副本上选择了 `turn.attachments` 的模型节点安装读取函数。旧图缺少明确来源时不授权。转交给关联工作流时保留入口应用归属，同时检查目标版本和步骤租约。
- [Agent](../../../../api/app/services/harness/images.go)按角色分别授权本轮接收和历史查看。历史工具只接收当前任务拿到的会话索引标识。选择结果与继续执行的状态一起提交。审批等待期间已选图仍由该任务占用。到期后新回看与预览被拒绝，原任务结束后再回收对象。
- [广场文档](../../../../api/app/services/attachments/documents.go)将原件和提取文字放入同一个带校验的私有对象。数据库只存名称、字节数等元数据和引用。节点与角色的 `receive_documents` 以及绑定的 `forward_documents` 默认关闭。按类型分别授权与查询，模板展开完成后才把当轮正文作为用户数据传给模型。带文档的 Agent 检查点使用版本 5，只保存文档 ID。图片回看工具只查询图片。
- [推理协议](../../../../api/protobuf/client/inference_service.proto)将图片字节限制在带图的 V2 调用内。旧 RPC、旧任务检查点和不含图片的请求摘要保留原有语义。

## Alternatives considered

沿用知识库上传会混合检索材料与用户私有输入。沿用运行文件目录则要求先创建运行。向每轮模型请求自动附加历史图片会扩大可见范围和请求体积。单独的附件表和按需加载增加了迁移与清理成本，但能限定每次读取权限。

- [平台策略](../../../../api/app/services/filepolicy/images.go)把未配置与明确关闭分开保存，未配置时沿用环境变量。开关和范围一起提交，接收附件时再次在绑定事务中复核。已受理任务按既有授权完成。工作空间成员只读本空间生效值。

## Consequences

API 和 Worker 必须共用私有存储。Key 是外部调用的隔离边界，共用 Key 的接入方自行区分终端用户。停用新增上传后仍需保留兼容的执行和过期清理进程。部署步骤见[启用对话图片和广场文档](../../../guides/harness-operations.md#启用对话图片和广场文档)。

## Verification

- [开关测试](../../../../api/tests/routes/chat_images_test.go)的 `TestChatImageAdminSwitch` 在 SQLite 和隔离 PostgreSQL 上验证启用、调整范围和关闭后，目录和新请求实时生效，已排队任务及重复请求仍可完成。[迁移测试](../../../../api/tests/database/migrations/chat_images_test.go)和[设置测试](../../../../api/tests/app/http/controllers/filepolicy/policy_test.go)验证继承旧值、显式关闭、版本冲突和权限隔离。
- [路由测试](../../../../api/tests/routes/chat_images_test.go)的 `TestWorkspaceImageRuns` 和 `TestExternalImageRuns` 在 SQLite、隔离 PostgreSQL 上通过，检查原图顺序、请求去重、异步执行和会话回显。
- [Agent 测试](../../../../api/tests/app/services/harness/images_test.go)验证纯图委派、外部 Key 隔离、只回看所选历史图、审批跨过期日恢复与最终清理。[绑定工作流测试](../../../../api/tests/app/services/harness/workflow_images_test.go)验证锁定版本及撤销模型能力。
- [文档测试](../../../../api/tests/app/services/attachments/documents_test.go)覆盖格式校验、转换失败、完整性和到期回收。`TestPlazaDocumentRuns` 与 `TestAgentPlazaDocuments` 检查混发顺序、角色授权、历史消息和跨用户下载。
- [存储测试](../../../../api/tests/app/services/attachments/cleanup_test.go)在隔离 MinIO 上验证私有预览、匿名拒绝及删除。[推理测试](../../../../microservice/tests/app/rpc/services/inference/vision_test.go)使用 HTTP 替身检查四种协议。未连接真实模型供应商，也未执行生产升级。
- [复用路由测试](../../../../api/tests/routes/chat_attachment_reuse_test.go)在 SQLite 和隔离 PostgreSQL 上验证两个会话共用对象、独立绑定及跨用户隔离。[并发与生命周期测试](../../../../api/tests/app/services/attachments/dedup_test.go)验证并发写入、旧文档补算、对象损坏、等待审批和最终回收。
