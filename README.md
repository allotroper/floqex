<div align="center">
  <img alt="Floqex" src="https://atmospheremao.com/uploads/information/20260412130400279.png" />
</div>

# Floqex

[![Apache License 2.0](https://img.shields.io/badge/license-apache2.0-purple.svg)](LICENSE)

Floqex 是面向团队的开源 AI 智能体平台，支持自托管。你可以在画布上编排工作流，也可以让多个智能体分工完成任务。发布后，团队成员打开「广场」就能直接对话。

## 两种方式构建智能体

| 方式 | 如何工作 | 示例 |
| --- | --- | --- |
| **可视化工作流** | 连接节点，设置分支条件，在画布上逐步调试。 | **知识库问答**　先检索员工手册，再根据相关条款回答报销问题。 |
| **Agent** | 设定目标后，Agent 自主规划任务、调用工具，也能协调多个角色分工协作。 | **会议纪要**　一个角色梳理会议决议，另一个提取待办事项、负责人和截止日期。 |

## 团队工作空间

- **对话附件**　可直接发图或配上文字，广场还支持混发 PDF、Word、Excel 和纯文本文档。按工作流节点和 Agent 角色分别指定谁能看图、读取文档正文或回看会话图片。
- **知识库与记忆**　导入文档并预览分段，或建立图片库，用文字或参考图搜索图片。工作流可以读写会话记忆，用户追问时无需重复提供背景。
- **技能**　把写作规范、审核清单等整理为技能，让团队在智能体和工作流中复用。也可以在广场对话中为本次任务选择个人技能。
- **模型与工具**　接入 OpenAI、Anthropic、Gemini 等模型服务。为 Agent 角色绑定 MCP 工具，按工具设置执行权限和审批方式。
- **发布与协作**　邀请成员加入工作空间。创建者调试草稿时，其他成员仍可使用已发布的版本，继续之前的对话。
- **API 管理**　为外部服务创建 API Key，按接口和已发布的智能体分配权限。在「文档与调试」中填写参数、调用 Agent 或工作流，查看响应并复制 cURL 和 Node.js 示例。

| 智能体 | 知识库 | 广场对话 |
| :---: | :---: | :---: |
| [![智能体列表](https://atmospheremao.com/uploads/information/20260412143120393.png)](https://atmospheremao.com/uploads/information/20260412143120393.png) | [![知识库管理](https://atmospheremao.com/uploads/information/20260412143146490.png)](https://atmospheremao.com/uploads/information/20260412143146490.png) | [![广场对话](https://atmospheremao.com/uploads/information/20260412142507527.png)](https://atmospheremao.com/uploads/information/20260412142507527.png) |

## 本地快速开始

准备好 Docker 和 Docker Compose，在终端中执行以下命令。

```bash
git clone https://github.com/allotroper/floqex.git
cd floqex
cp docker/.env.example docker/.env
```

编辑 `docker/.env`，为 `APP_KEY` 和 `JWT_SECRET` 分别设置随机密钥，替换示例服务密码，并确保各服务与对应客户端的配置一致。

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build
```

首次启动后，从 API 容器日志获取管理员初始密码。

```bash
docker logs floqex-api 2>&1 | grep '初始密码'
```

1. 用 `admin` 登录[管理后台](http://localhost:5174)，修改密码并完成初始化。在「用户管理」中创建一个普通账号。
2. 用普通账号登录[前台](http://localhost)，进入工作空间，在「模型供应」中添加一个语言模型。
3. 打开「智能体 → 创建智能体」，选择「工作流」和「文本摘要」模板。在 LLM 节点选择刚才的模型并保存。
4. 打开运行面板，在 `text` 中粘贴一段原文，运行并查看摘要。满意后点击「发布」，就可以和团队分享这个智能体。

## 许可证

Floqex 采用 [Apache License 2.0](LICENSE) 开源。
