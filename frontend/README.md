# floqex 前端

floqex 的 React 前端，对接 [github.com/allotroper/floqex/api](../github.com/allotroper/floqex/api) 后端。

## 技术栈

- React 18 + TypeScript
- Vite 5
- React Router 6
- Axios

## 开发

```bash
# 安装依赖
npm install

# 启动开发服务器（默认 http://localhost:5173）
npm run dev
```

开发时，Vite 会将 `/api` 代理到 `http://localhost:3000`（github.com/allotroper/floqex/api 默认端口），需确保后端已启动。

## 构建

```bash
npm run build
```

产物输出到 `dist/` 目录。

## Docker

```bash
docker compose up
```

前端将运行在 http://localhost:30063。需在 `vite.config.ts` 中配置 API 代理目标为实际后端地址，或通过环境变量 `VITE_API_BASE` 指定。

## 环境变量

| 变量 | 说明 | 默认 |
|------|------|------|
| VITE_API_BASE | API 基础路径 | /api |

## 功能

- 登录（密码 + 验证码）
- 工作空间入口
- 应用列表
- 知识库列表
