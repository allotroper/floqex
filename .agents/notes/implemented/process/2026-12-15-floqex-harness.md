# Agent Note: 按 Floqex 模块选择本地检查

Status: implemented

## Problem

仓库包含两个独立 Go 模块和两个独立前端包。只在根目录执行一条语言工具命令无法覆盖它们。API 的注册验证依赖隔离 Redis，微服务目前没有测试文件。只看退出码容易把跳过或编译成功记成行为验证通过。

## Decision

[根规则](../../../../AGENTS.md)记录跨模块约束。[工作流表](../../../README.md)按影响范围选择专项技能和检查。[本地入口](../../../../scripts/harness/check.mjs)默认核对文档、协议并运行自测，显式追加模块名才运行对应工具链。

为便于独立审计，测试与夹具统一放在各模块的 `tests/` 中。[目录检查](../../../../scripts/harness/test-layout.mjs)核对测试文件位置并递归发现 Harness 自测。Go 用例按原包路径组织，通过公开接口执行。验证邮件内容与失败响应时，验证码和注册用例共用[本地 SMTP 服务](../../../../api/tests/internal/smtptest/server.go)。

API 检查根据 [Go 测试事件](../../../../scripts/harness/go.mjs) 核对[必测清单](../../../harness.json)，包含迁移的三个子场景。只有未指定隔离 Redis 时才接受对应注册用例跳过。Web 检查把类型检查和打包分开，避免改写已跟踪的构建缓存和开发者的产物。

## Alternatives considered

- 仅用 Markdown 约束无法发现单端修改协议、无效链接或必测用例消失。
- Go 同包测试可直接访问私有方法，但按目录审计时会与功能实现混在一起。独立测试包让审计者用同一个路径规则筛选各模块的测试和夹具。
- 每次推送强制执行整仓检查会让单纯的文档修改也依赖两个 Go 工具链环境、前端依赖和 Compose。当前采用按需执行的本地入口，保留现有 Git 配置。

## Consequences

规则检查只需要 Node.js。独立 Go 测试包改变了当前工作目录和覆盖率归属，读取迁移文件时需定位源码目录，统计覆盖率时需指定业务包。任务执行者仍需根据调用关系选择模块、补充行为测试并说明未验证环节。协议源一致且生成文件存在，仍需在协议变更时重新生成并验证实际调用。自动检查不判断测试断言是否足以发现业务回归。

## Verification

- `node scripts/harness/check.mjs` 的自测覆盖测试误放、嵌套自测发现、错误链接、技能注册、笔记状态、必测缺失与跳过、协议差异和生成文件缺失。
- 在未指定 Redis 且 `GOFLAGS` 尝试跳过旧库迁移子场景时运行 `node scripts/harness/check.mjs api`。三个迁移场景均执行，9 个顶层用例通过，明确报告跳过 `TestMailRegistrationRedis`。
- 使用隔离的本机 Redis 运行 `node scripts/harness/check.mjs all`。API 的 10 个顶层用例通过，微服务仅编译，两个模块的 `go vet` 通过。前后台类型检查、Vite 构建与两份 Compose 静态解析通过。没有启动业务栈或验证真实模型、队列与浏览器交互。
