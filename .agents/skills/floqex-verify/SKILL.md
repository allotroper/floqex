---
name: floqex-verify
description: 在 Floqex 选择回归范围、核实测试证据、交付变更或推送前检查时使用。
---

# 按影响范围验证

## 确认变更范围

使用 `git status --short --branch`、`git diff` 和 `git diff --cached`，另看未跟踪的新文件。推送前确认实际目标分支，用 `git diff --name-status <base>...HEAD` 查看整组提交。区分待推送内容与本地未提交的差异。不能由工作目录的结果推断另一个提交已通过。

## 选择能发现错误的检查

- **Go 行为**。在所属模块运行有明确断言的包或用例，例如 `(cd api && go test -count=1 -v ./tests/routes -run '^TestAdminAndSetupLifecycle$')`。检查命中的用例名、失败路径和副作用。涉及并发时对相关包加 `-race`。SQLite 测试不能证明 PostgreSQL 的实际锁和迁移行为。
- **Go 覆盖率**。独立测试包需要用 `-coverpkg` 指定被测业务包。例如 `(cd api && go test -count=1 -coverpkg=./library/verify ./tests/library/verify)`。用 `go test ./...` 同时检查业务包编译和各测试包。
- **外部依赖**。测试夹具使用独立数据、临时目录、随机端口和可等待的就绪信号。恢复全局状态前先停止后台工作。注册验证链路需要独立 Redis 时，把 `FLOQEX_TEST_REDIS_ADDR` 设为该测试实例的 `host:port` 再运行 API 检查。禁止指向业务缓存。
- **跨服务或客户端**。沿调用关系增加接收方检查。修改检索时核对实际分段与排序，修改流式响应时核对两端消费和中断，修改界面时执行[浏览器验收](../floqex-client-ui/SKILL.md)。前台检查会执行 `npm test`，覆盖 [tests/](../../../frontend/tests/) 下的用例。管理后台首次增加测试时应同步接入运行器。微服务的 Go 用例位于 [tests/](../../../microservice/tests/)。
- **交付范围**。按[模块表](../../README.md)运行 `node scripts/harness/check.mjs` 并追加受影响的模块。跨全仓改动可用 `all`。相关源码、依赖或环境未变时复用已通过的结果。新增测试框架或构建步骤要同步更新执行入口与说明。

## 交付证据

检查 `git diff --check` 和 `git diff --cached --check`，复核新增文件及生成物。按场景简述命令、通过或失败、跳过项和未覆盖的风险。区分编译、模拟服务、真实联调和部署结果。失败时保留可复现步骤，不能把零用例、被跳过的用例或未执行的命令写成测试通过。
