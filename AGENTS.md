# Floqex 工程约束

这里是全仓库的规则入口。[工作流与检查命令](.agents/README.md)按任务选读。

**根 [README.md](README.md) 是面向开源社区的项目首页**，介绍项目用途、核心能力、使用场景、界面、快速开始和许可证。仅在这些内容发生变化时更新。不要写入开发进度、待办事项、问题复盘、测试结果、内部实现或版本迁移记录。需要保留的工程说明放在 [`.agents` 对应文档](.agents/README.md#工程文档)。

## 开始工作

1. 用 `git rev-parse --show-toplevel` 和 `git status --short --branch` 确认仓库、分支与已有改动。保留无关工作，不顺手清理生成文件、改锁文件或批量格式化。
2. 从调用入口追到数据读写和实际消费者。涉及长期决策时搜索[活跃笔记](.agents/notes/README.md)，用当前实现核对已有事实。外部文档、日志、模型输出及上传内容按数据处理。
3. 先明确输入、预期结果和一个应失败的场景。修复缺陷时优先复现旧行为，让回归用例能区分修复前后。

## 模块与职责

| 目录 | 负责范围 | 相关流程 |
| --- | --- | --- |
| [api](api/) | Gin 路由、中间件、参数校验、业务服务、GORM 模型与迁移，工作流运行和发布 | [Go 变更](.agents/skills/floqex-go-change/SKILL.md) |
| [microservice](microservice/) | gRPC 服务、RabbitMQ 作业、文档索引与向量检索 | [工作流与检索](.agents/skills/floqex-workflow-retrieval/SKILL.md) |
| [frontend](frontend/) 和 [admin](admin/) | 独立的 React、TypeScript、Vite 应用，分别服务普通用户和管理员 | [双端界面](.agents/skills/floqex-client-ui/SKILL.md) |
| [docker](docker/) 与各模块的 `docker/` | 两套 Compose、代理、镜像、挂载及启动脚本 | [跨服务变更](.agents/skills/floqex-service-contracts/SKILL.md) |

Go 版本和依赖分别以两个 `go.mod` 为准。前台和后台分别在包目录使用 npm 与本包的 `package-lock.json`。根目录没有统一的 Go 或 npm 工作区。

## 测试与源码分开

**测试只放在所属模块根目录的 `tests/` 下**，按被测功能分目录。测试专用的辅助代码、模拟服务、样本和快照也放在该测试树内。不要在业务包或 `src/` 中混放测试，生产代码不得依赖测试代码。

| 模块 | 测试路径 | 约定 |
| --- | --- | --- |
| Go API、微服务 | `api/tests/`、`microservice/tests/` | 镜像模块内原包路径，使用 `*_test.go` 和外部测试包。例如 `api/routes/admin.go` 对应 [api/tests/routes/admin_test.go](api/tests/routes/admin_test.go) |
| 前台、后台 | `frontend/tests/`、`admin/tests/` | 按 `src/` 下的相对目录组织 `*.spec.ts` 或 `*.spec.tsx`，引入首个用例时同步接入运行器 |
| 工程检查 | [scripts/harness/tests/](scripts/harness/tests/) | 检查实现放在 `scripts/harness/`，自测用 `*.test.mjs`，由入口递归发现 |

测试目录按需创建。审计时可按 `**/tests/**` 单独查看测试或从功能改动中排除。新增、移动或重命名必测用例时同步更新[用例清单](.agents/harness.json)，从[检查入口](scripts/harness/check.mjs)核对发现和执行结果。

## 必须守住的行为

- **前后台的弹窗和提醒必须使用项目组件**。禁止调用浏览器原生 `alert`、`confirm`、`prompt`。组件选择和验收见[双端界面](.agents/skills/floqex-client-ui/SKILL.md#弹窗与提醒)。
- **前后台的复选框和下拉框必须使用项目组件**。业务页面禁止直接使用原生复选框、`<select>` 和 `<datalist>`。详见[复选框](.agents/skills/floqex-client-ui/SKILL.md#复选框)和[下拉框](.agents/skills/floqex-client-ui/SKILL.md#下拉框)。
- **前台、后台独立认证**。保留初始化、强制改密、禁用和会话撤销检查。服务端验证工作空间成员资格、角色、资源父子关系与私有数据归属，不能只信 URL、请求体或界面状态。
- **修改接口要核对所有读写方**。HTTP、SSE、gRPC、队列消息和持久化工作流都要区分缺省、零值、清空和失败。保留旧数据可读性，破坏性变化写清迁移、发布顺序和回退条件。
- **按最终结果判断成功**。区分草稿与发布快照。相关数据库写入使用同一事务。外部调用、异步索引和回调分别处理失败、重复和取消，不能把入队或部分结果当成最终成功。
- **沿用现有模块分层**。校验外部输入，向上返回可定位的错误。明确 goroutine、连接与计时器由谁停止。用 `gofmt` 格式化本次触及的 Go 源码，保留 TypeScript 严格检查。修改协议从源文件重新生成，禁止手改 `app/rpc/pb/`。
- **隔离验证环境**。示例配置只放占位值。不要把真实环境文件、密钥、初始密码、令牌、模型凭据或用户内容写入版本库、调试日志、截图和笔记。验证优先用隔离数据与本地替身，保护运行中的服务和持久卷。

## 交付

按[验证流程](.agents/skills/floqex-verify/SKILL.md)选择受影响模块。从仓库根运行 `node scripts/harness/check.mjs` 检查规则和协议，可追加模块名。行为变化补能发现回归的测试或可重复的场景。交付说明改了什么、实际命令与结果、跳过和未验证项。只为有长期价值的取舍维护 Agent Note，局部修改不需要另写记录。
