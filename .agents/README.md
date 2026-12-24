# Floqex Harness

[根规则](../AGENTS.md)定义共同约束。根据改动选择下表的一行或多行。检查命令都在仓库根运行，接受多个模块名。

| 变更 | 按需阅读 | 建议检查 |
| --- | --- | --- |
| 路由、鉴权、账户、配置、迁移 | [Go 变更](skills/floqex-go-change/SKILL.md) | `node scripts/harness/check.mjs api` |
| 节点、发布、对话流、检索、记忆与索引 | [工作流与检索](skills/floqex-workflow-retrieval/SKILL.md) | 对实际涉及的模块组合使用 `api`、`microservice`、`frontend` |
| RPC、容器、代理、环境变量 | [跨服务变更](skills/floqex-service-contracts/SKILL.md) | RPC 跑 `api microservice`，容器配置加 `compose` |
| 前台、后台、登录状态、交互与样式 | [双端界面](skills/floqex-client-ui/SKILL.md) | `node scripts/harness/check.mjs frontend` 或 `node scripts/harness/check.mjs admin`，补浏览器验证 |
| 规则、技能、决策与检查脚本 | [维护约定](AGENTS.md) · [Agent Notes](notes/README.md) | `node scripts/harness/check.mjs` |
| 交付、审查、推送前 | [验证流程](skills/floqex-verify/SKILL.md) | 看完整差异，补齐受影响的检查和场景 |

## 工程文档

按[根规则](../AGENTS.md)区分开源首页与工程文档。配置、操作、排障或升级行为变化时，就地更新对应指南。需要长期保留的决策、未完成的方案和验证依据按 [Agent Notes](notes/README.md) 的规则维护。

| 指南 | 内容 |
| --- | --- |
| [部署与账号管理](guides/deployment.md) | Compose、初始化、账号与邮件、升级和回退 |
| [模型供应与工作流](guides/workflows.md) | 协议配置、模板试用、运行跟随和故障定位 |
| [知识库导入与文档服务](guides/datasets.md) | 上传策略、去重、预览、索引和 Docling 部署 |
| [Harness 角色、技能与 MCP 工具](guides/harness.md) | 技能导入、版本、个人授权、角色参数、任务控制与审批 |
| [Harness 运行环境与代码沙箱](guides/harness-operations.md) | 迁移顺序、Worker、后台任务验证和独立沙箱 |

## 本地执行

```sh
node scripts/harness/check.mjs
node scripts/harness/check.mjs api frontend
node scripts/harness/check.mjs all
```

- [入口脚本](../scripts/harness/check.mjs)使用 Node.js 22+。默认校验测试目录、工程文档、技能、决策记录和双端协议，并执行[检查器自测](../scripts/harness/tests/)。所有模块检查都包含这一步。原命令 `node .agents/check.mjs` 仍可用。
- 前台和后台分别通过 `npm test` 运行 [frontend/tests/](../frontend/tests/) 和 [admin/tests/](../admin/tests/) 下的测试。用例按各自 `src/` 的相对路径组织，必测文件在[策略](harness.json)的 `frontend.requiredTests` 和 `admin.requiredTests` 中登记。
- [界面组件检查](../scripts/harness/ui-components.mjs)按[策略](harness.json)检查 `frontend/src` 和 `admin/src`，发现原生弹窗引用、原生下拉标签或业务页面直接渲染复选框时报告文件和行号。组件用法见[弹窗与提醒](skills/floqex-client-ui/SKILL.md#弹窗与提醒)、[复选框](skills/floqex-client-ui/SKILL.md#复选框)和[下拉框](skills/floqex-client-ui/SKILL.md#下拉框)。默认复用任一 Web 包安装的 TypeScript，两端均未安装时明确报告跳过，指定 `frontend`、`admin` 或 `all` 时缺少依赖会失败。
- 两个 Go 模块分别执行 `go test` 和 `go vet`，按模块只读解析依赖，覆盖本地 `GOFLAGS` 中的 `-run` 和 `-skip` 筛选。准备好 CGO、C/C++ 编译器与模块依赖。API 和微服务的[关键用例和迁移子场景](harness.json)必须实际通过。Redis 用例需显式设置指向隔离实例的 `FLOQEX_TEST_REDIS_ADDR`，缺省时报告跳过。
- 在需要检查的 Web 包内用 `npm ci` 准备依赖。脚本调用包内 `tsc --noEmit` 和 Vite 生产构建，输出写入临时目录并清理，保留原有 `dist/` 与已跟踪的 `frontend/tsconfig.tsbuildinfo`。
- `compose` 使用支持 `config --no-env-resolution --quiet` 的 Docker Compose 与示例配置校验两套文件。不会启动或重建容器。
- `all` 串行执行以上模块。检查对象是当前工作目录，失败返回非零。这里没有自动安装的 Git hook，也没有验证远端提交、运行中的服务或真实模型。

## 分开审计功能和测试

按[测试目录约定](../AGENTS.md#测试与源码分开)，在仓库根对同一组提交分别查看两类改动。将 `<base>` 换成已核实的基线。

```sh
# 排除测试目录，查看其余改动
git diff <base>...HEAD -- . ':(exclude,glob)**/tests/**'
# 只看测试和夹具
git diff <base>...HEAD -- ':(glob)**/tests/**'
```

检查工作区时去掉 `<base>...HEAD`，另用 `--cached` 查看暂存区，用 `git status --short -uall` 核对未跟踪文件。迁移前与源码同目录的旧测试在迁移差异中仍会按原路径显示删除。
