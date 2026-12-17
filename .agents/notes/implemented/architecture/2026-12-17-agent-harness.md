# Agent Note: 多智能体的版本、恢复和执行权限

Status: implemented

## Problem

广场提交可能在返回运行 ID 前断开。后台进程也可能在已完成工具调用后、检查点提交前退出。并行委派还会出现旧进程迟到和同角色多个子任务乱序返回。如果恢复时使用当前草稿、按角色名汇总或重放写入，会改变原任务的语义。

## Decision

[受理事务](../../../../api/app/services/harness/session.go)以空间、发起人、应用和请求标识去重，比较原始提交意图，先查重再解析发布。广场受理时保存用户消息，调试使用创建者指定的草稿修订。运行开始时固定[被调应用版本](../../../../api/app/services/harness/references.go)，执行期间继续检查可访问性。

[调度器](../../../../api/app/services/harness/lease.go)在数据库内按运行加锁，按步骤租约代次提交。执行模型调用时不持有锁。每次委派有独立任务 ID，子任务只收到分配的文本。[结果汇总](../../../../api/app/services/harness/join.go)按本轮调用位置回填，在同一事务内保存回执、检查点、后续步骤和事件。最后的助手消息与根任务成功一同提交。

[公开的智能体入口](../../../../api/app/http/controllers/api/v1/agent/runs.go)只接受业务参数。模型仅能调用获准的工具。私有运维任务有独立的 [工具注册表](../../../../api/app/services/harness/tools.go)。脚本经双向认证发给[独立执行服务](../../../../api/cmd/harness-sandbox/main.go)，运行节点缺失时拒绝执行。

## Alternatives considered

将任务绑定到浏览器请求会使断网变成任务取消。仅依赖消息队列无法判定生效的数据库事务。为所有操作开启自动重试会重复外部写入。给任务挂载宿主目录还会扩大代码执行权限。

## Consequences

只读步骤可能重复调用模型并产生费用。写入响应缺失时仅按原操作标识核实，无法确认则进入待核对。新增有外部副作用的工具需要实现权限校验和可验证回执，不能直接套用目前仅适用于只读步骤的暂停和恢复逻辑。更改持久化状态格式时必须兼容旧任务或先排空在途任务。

## Verification

[运行测试](../../../../api/tests/app/services/harness/agent_test.go)验证了重复受理、发布切换、越权、助手消息失败回滚和暂停后迟到结果。[团队测试](../../../../api/tests/app/services/harness/team_test.go)覆盖了并发汇总、嵌套失败、发布引用撤销及并发上限。在隔离 PostgreSQL 上通过了双连接提交与调度检查。使用独立 worker 容器、真实 gRPC 服务和本地模型替身完成核价。真实模型与 Linux gVisor 节点仍需单独验收。
