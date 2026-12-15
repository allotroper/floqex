---
name: floqex-client-ui
description: 在 Floqex 前台或管理后台改动 React 页面、路由、导航、HTTP 客户端、登录状态、交互及样式时使用。
---

# 双端界面变更

## 选择客户端

| | 前台 | 后台 |
| --- | --- | --- |
| 入口 | [App.tsx](../../../frontend/src/App.tsx) 和 [导航配置](../../../frontend/src/layouts/navigation.ts) | [main.tsx](../../../admin/src/main.tsx) 和 [设置页](../../../admin/src/Settings.tsx) |
| 请求 | [Axios 与 postStream](../../../frontend/src/api/client.ts)，默认 `/api` 加 `/v1/…` | [request](../../../admin/src/api.ts)，自动加 `/api/admin/v1` |
| 凭据 | `localStorage` 的 `token` | `sessionStorage` 的 `floqex.admin.session` |
| 复用 | [组件](../../../frontend/src/components/) 和 [主题](../../../frontend/src/contexts/ThemeContext.tsx) | [表单与反馈](../../../admin/src/ui.tsx) 和 [样式](../../../admin/src/style.css) |

- 前台新增页面同时检查导航高亮、快捷搜索、深链接与刷新。保留部署初始化、登录和强制改密的显示顺序。后台进入设置或用户管理前也要经过对应的账号和初始化检查。
- 类型与请求封装放在所属端的 API 层。保留字符串 ID，检查 HTTP 状态和响应体的 `status`，明确可空字段与显式 `false` 的含义。前台 Axios 已经提示的错误避免重复弹出。流式请求另测鉴权失败和分块解析。
- 切换[工作空间](../../../frontend/src/contexts/WorkspaceContext.tsx)、路由或筛选条件时重置关联数据，取消或丢弃迟到的响应。旧请求返回 401 时，只清除该请求使用且仍有效的本地凭据。管理员密码、一次性密码与 SMTP 密码不写入应用缓存。

## 验收用户能看到的变化

1. 用所属端检查类型和构建。复用正在运行的开发 Compose 中的 Vite，前台默认 5173，后台默认 5174。单独运行 `npm run dev` 前检查端口及 `VITE_PROXY_TARGET`。开发 Compose 中的 API 默认未将 3000 发布到宿主机。
2. 实际走一遍入口、操作、刷新和返回。读写功能核对请求参数、服务端结果和重新加载后的内容。表单覆盖重复提交、校验失败和服务端拒绝，失败后允许更正重试。
3. 在窄屏和常用桌面宽度检查长文本、空列表、加载与失败状态。涉及主题时查看浅色和深色。确认键盘可达、焦点可见、弹窗可关闭且不遮挡关键操作。
4. 权限或时序改动要复现相应反例，例如切换空间后旧列表晚到、重新登录后旧请求返回 401。记录浏览器、场景和结果。若只完成构建，明确哪些交互仍未验证。
