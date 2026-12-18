# Agent Note: 多智能体的版本、恢复和执行权限

Status: implemented

## Problem

广场提交可能在返回运行 ID 前断开。后台进程也可能在已完成工具调用后、检查点提交前退出。并行委派还会出现旧进程迟到和同角色多个子任务乱序返回。如果恢复时使用当前草稿、按角色名汇总或重放写入，会改变原任务的语义。

## Decision

[受理事务](../../../../api/app/services/harness/session.go)以空间、发起人、应用和请求标识去重，比较原始提交意图，先查重再解析发布。广场受理时保存用户消息，调试使用创建者指定的草稿修订。运行开始时固定[被调应用版本](../../../../api/app/services/harness/references.go)，执行期间继续检查可访问性。

[调度器](../../../../api/app/services/harness/lease.go)在数据库内按运行加锁，按步骤租约代次提交。执行模型调用时不持有锁。每次委派有独立任务 ID，子任务只收到分配的文本。[结果汇总](../../../../api/app/services/harness/join.go)按本轮调用位置回填，在同一事务内保存回执、检查点、后续步骤和事件。最后的助手消息与根任务成功一同提交。

[流式输出](../../../../api/app/services/harness/stream.go)按步骤合并公开文本，写入前校验租约。预览不推进运行修订号，避免每次增量都使暂停或取消命令失效。API 和 Worker 可以运行在不同进程。SSE 每次连接先返回快照，再按步骤位置追加增量，运行状态变化时重发快照。暂停、取消和重新领取会清空未完成的预览。工具调用在整轮校验后才派发，公开委派文本和角色发言单独投影，不向客户端发送提示词、原始工具参数或模型隐藏推理字段。

[单轮模型调用时限](../../../../api/app/services/harness/agent.go)随角色配置固定到运行快照。旧版本缺少 `timeout_seconds` 或值为 0 时，Worker 不添加截止时间。正数只限制该角色当轮的模型调用，等待其他角色期间不计时。临时助手继承创建者设置，引用角色可进一步收紧被调智能体的时限。推理服务将 Worker 的取消信号传给供应商请求。即使模型一直没有返回正文，暂停、取消、租约失效或引用撤销也能中断调用。

[公开的智能体入口](../../../../api/app/http/controllers/api/v1/agent/runs.go)只接受业务参数。模型仅能调用获准的工具。私有运维任务有独立的 [工具注册表](../../../../api/app/services/harness/tools.go)。脚本经双向认证发给[独立执行服务](../../../../api/cmd/harness-sandbox/main.go)，运行节点缺失时拒绝执行。

模型接口明确返回的可展示思考片段或摘要通过独立的 `thinking_delta` 传输。只有声明 `include_thinking` 的流式客户端会收到新帧，避免旧 Worker 将其误判为空正文。该标记只控制传输，角色的思考模式控制对供应商的请求。Worker 以同一租约更新 `public_thinking` 和正文，SSE 通过 `step.thinking` 与 `step.delta` 分开追加。每轮最多展示 128 KiB 的思考内容，达到上限后继续生成正文。仅允许发起人在协作记录中查看，不将该字段放入操作回执、聊天消息或后续模型上下文。已完成的旧步骤不回填。

## Alternatives considered

将任务绑定到浏览器请求会使断网变成任务取消。仅依赖消息队列无法判定生效的数据库事务。为所有操作开启自动重试会重复外部写入。给任务挂载宿主目录还会扩大代码执行权限。

## Consequences

不限时的调用可能长期占用 Worker 执行名额。运维可以通过任务控制中止调用，创作者可以为等待成本高的角色单独设置上限。不能用 SSE 重连窗口或 Worker 的续租周期判断模型超时。

只读步骤可能重复调用模型并产生费用。写入响应缺失时仅按原操作标识核实，无法确认则进入待核对。新增有外部副作用的工具需要实现权限校验和可验证回执，不能直接套用目前仅适用于只读步骤的暂停和恢复逻辑。更改持久化状态格式时必须兼容旧任务或先排空在途任务。

## Verification

[模型流测试](../../../../api/tests/library/deepcore/harnessmodel/stream_test.go)覆盖新旧客户端、混合帧和思考开始后断流不重发。[广场思考流测试](../../../../api/tests/app/services/harness/stream_test.go)在模型开始生成正文之前读取两个思考增量，断线重连核对快照，并检查最终消息和回执都不含思考内容。

[角色时限测试](../../../../api/tests/app/services/harness/timeout_test.go)覆盖缺省行为、显式超时、引用和临时助手，以及无输出期间撤销授权。[微服务测试](../../../../microservice/tests/library/deepcore/model_provider/chat/round_test.go)用虚拟时钟验证 11 分钟的流式和普通 Harness 请求都可完成，工作流保留原时限。隔离集成验证通过了超过 90 秒的流式生成和 1 秒限时的子角色取消。

[运行测试](../../../../api/tests/app/services/harness/agent_test.go)验证了重复受理、发布切换、越权、助手消息失败回滚和暂停后迟到结果。[团队测试](../../../../api/tests/app/services/harness/team_test.go)覆盖了并发汇总、嵌套失败、发布引用撤销及并发上限。在隔离 PostgreSQL 上通过了双连接提交与调度检查。[流式测试](../../../../api/tests/app/services/harness/stream_test.go)让生成器等待读者收到首段再完成，验证续接、权限和暂停后迟到输出的处理。使用本地模型替身、真实 gRPC 服务、Worker 和 HTTP 订阅验证了主智能体委派、子角色回复和汇总。真实模型与 Linux gVisor 节点仍需单独验收。
