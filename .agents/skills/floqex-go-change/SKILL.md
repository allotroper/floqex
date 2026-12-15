---
name: floqex-go-change
description: 修改或审查 Floqex 的 Go API、服务逻辑、身份与工作空间权限、GORM 迁移、配置、邮件或并发处理时使用。
---

# Go 接口与服务变更

## 先确定请求如何生效

1. 从 [API 入口](../../../api/main.go) 或 [微服务入口](../../../microservice/main.go) 确认启动依赖和所属 Go 模块。API 的业务服务在 `app/services`，微服务在 `app/service`。
2. 从路由或任务入口追到实际读写，记录调用者、目标资源、成功结果与失败后应保持的状态。沿用相邻处理器的参数校验和[响应格式](../../../api/app/http/response/response.go)，核对 HTTP 状态、业务码和字段类型。
3. 先选能复现缺陷或区分新旧行为的用例。按改动范围检查下列路径，断言响应及持久化结果。
4. 按[测试目录约定](../../../AGENTS.md#测试与源码分开)在模块的 `tests/<原包路径>/` 下用 `package xxx_test` 导入目标包。通过公开调用和可观察结果验证行为，不为测试导出私有实现。跨包夹具放在 `tests/internal/`，例如[本地 SMTP 服务](../../../api/tests/internal/smtptest/server.go)。依赖文件的用例要按测试包的工作目录解析真实路径。

## 身份、会话与资源归属

- [前台路由](../../../api/routes/web.go) 先开放 `/v1/meta/bootstrap`，其余业务路由经过 `RequirePublicSite`。初始化前应拒绝业务请求，公开响应只含初始化和注册策略。
- 工作空间资源按顺序经过 [AuthJWT](../../../api/app/http/middlewares/auth_jwt.go) 和 [CheckWorkspaces](../../../api/app/http/middlewares/check_workspace.go)。成员资格只覆盖当前空间，读写还要约束父资源、角色和个人数据归属。
- 参照[广场会话查询](../../../api/app/services/plaza/conversations.go)，用两个空间、同空间两名用户分别替换应用和私有会话 ID，验证越权请求取不到数据且没有写入。
- [普通用户鉴权](../../../api/library/auth/auth.go) 校验禁用状态和 `SessionVersion`。禁用、重置密码后，用旧凭据分别访问业务和[续期接口](../../../api/routes/auth.go)，重新启用后仍应失败。
- [后台路由](../../../api/routes/admin.go) 使用独立管理员会话。按功能确认 `RequireAdmin`、`RequirePasswordChanged`、`RequireSetup` 的注册位置，覆盖普通 JWT 误用、首次改密、完成初始化和管理员重置后的旧会话。

## 事务与迁移

- 多表写入共用同一个 `tx`，逐步返回错误。例如[创建用户](../../../api/app/models/user/user_model.go) 同时创建默认空间及所有者关系，注入空间创建失败后验证三者都未新增。事务内避免等待 SMTP 等外部调用。
- 状态更新检查 `Error` 和预期的 `RowsAffected`。参照[保存设置](../../../api/app/http/controllers/admin/settings.go)，区分未传、显式 `false` 和清空，按 `revision` 条件写入。两个请求提交同一版本时应只成功一次，另一方收到 409。
- [容器入口](../../../api/docker/entrypoint.sh) 启动时执行 `migrate up`。在[迁移目录](../../../api/database/migrations/) 新增按时间排序的文件，注册名与去除扩展名的文件名一致。优先用 `migrate.AddDB` 返回错误，沿用[迁移器](../../../api/library/migrate/migrator.go)传入的连接与锁。
- 在隔离库扩展[迁移回归](../../../api/tests/database/migrations/admin_test.go)，覆盖新装、已有空用户表、有历史数据和连续两次升级。核对初始化状态及原有数据。涉及数据库方言或锁时，另在目标数据库验证。

## 配置与邮件

- 从 [API 配置读取函数](../../../api/library/config/config.go) 追到配置项和使用点。排查容器配置时核对进程工作目录下的环境文件、`APPENV_` 前缀变量和 Compose 注入值，只记录脱敏结论。
- 通过 [mailsettings](../../../api/app/services/mailsettings/settings.go) 整组选择 `environment`、`database` 或 `disabled`。后台密码留空仅在原数据库配置的主机、端口、用户名均未变时复用。切走应清除保存的凭据，解密失败不可回退到环境邮件。
- 使用本地 SMTP 捕获器验证实际发件来源、禁用和失败路径。验证码重发、过期、消费后重放可参考[注册测试](../../../api/tests/app/http/controllers/auth/verify_controller_test.go)，其 Redis 用例需要隔离的 `FLOQEX_TEST_REDIS_ADDR`。

## 并发与错误处理

- 对随请求结束的工作传递请求上下文，明确超时、取消和资源释放。后台任务复制所需标识，避免在请求结束后访问原 `gin.Context`。重试前验证重复执行不会覆盖新状态。
- 区分记录不存在、鉴权失败、写入冲突和依赖故障。中止请求后立即返回。检查错误包装及响应，避免把原始 SQL、SMTP 错误、令牌或密钥交给客户端或写入日志。
- 替换 `database.DB`、验证码存储或进程配置的测试禁用 `t.Parallel()`。在同一测试内同步并发操作，等待所有 goroutine 退出再恢复全局状态。对受影响包运行 `go test -race -count=1` 并确认目标用例实际执行。
