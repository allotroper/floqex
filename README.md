<div align="center">
  <img alt="floqex" src="https://atmospheremao.com/uploads/information/20260412130400279.png" />
</div>

<div align="center">
<p>
  <img alt="License" src="https://img.shields.io/badge/license-apache2.0-purple.svg">
</p>
</div>

# Floqex

> 面向团队协作的 AI 应用平台，围绕工作空间组织智能体、知识库、记忆与模型供应能力。

Floqex 提供完整的 AI 应用构建与使用链路，包含 Web 前端、Go API 服务、向量检索微服务以及一组可直接通过 Docker Compose 启动的基础设施。你可以在工作空间内配置模型、构建工作流智能体、关联知识库、启用记忆能力，并将发布后的应用投放到广场供团队成员直接对话使用。

## 项目介绍

Floqex 的设计目标是把 AI 应用从“单点调用模型”升级为“可组织、可复用、可发布”的团队资产。项目以工作空间为边界管理成员、权限和资源，以可视化配置作为智能体的主要编排方式，并结合知识库检索、记忆读写和模型供应配置，形成一套适合内部协作与业务落地的 AI 应用平台。

## 功能模块

- `工作空间与协作`：支持工作空间切换、成员管理、邀请码加入与团队资源隔离。
- `智能体`：支持创建工作流型智能体，进行可视化编排、运行调试、保存与发布。
- `知识库`：支持上传文档创建知识库，进行文档管理、分段处理与检索参数配置，为智能体提供检索增强能力。
- `记忆能力`：在工作流中支持记忆读取与记忆写入，覆盖短期记忆、长期记忆与分段管理等场景。
- `模型供应`：统一管理模型供应商与模型资源，可为工作流、知识库和检索配置提供 LLM、Embedding、Reranker 等能力。
- `广场对话`：展示当前工作空间下已发布的智能体，成员可直接进入对话页面进行使用与查看历史会话。

<table>
  <thead>
    <tr>
      <th width="80">模块</th>
      <th>效果图</th>
    </tr>
  </thead>
  <tbody>
    <tr>
      <td width="80">智能体</td>
      <td><img alt="智能体" src="https://atmospheremao.com/uploads/information/20260412143120393.png" /></td>
    </tr>
    <tr>
      <td width="80">知识库</td>
      <td><img alt="知识库" src="https://atmospheremao.com/uploads/information/20260412143146490.png" /></td>
    </tr>
    <tr>
      <td width="80">广场对话</td>
      <td><img alt="广场对话" src="https://atmospheremao.com/uploads/information/20260412142507527.png" /></td>
    </tr>
  </tbody>
</table>

## 快速开始

### 1. 克隆项目

```bash
git clone https://github.com/allotroper/floqex.git
cd floqex
```

### 2. 准备配置文件

```bash
cp docker/.env.example docker/.env
```

如需调整配置，可按需修改 `docker/.env`。

### 3. 启动服务

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml up -d --build
```

### 4. 访问系统

默认情况下可通过以下地址访问：

- Web 界面：`http://localhost`

如果你修改了 `docker/.env` 中的端口配置，请按实际端口访问。

### 5. 停止服务

```bash
docker compose --env-file docker/.env -f docker/docker-compose.yaml down
```

## 许可证

本项目采用 `Apache License 2.0` 开源许可证。详情请参阅 [LICENSE](https://github.com/allotroper/floqex/blob/main/LICENSE) 文件，或访问 [Apache License 2.0](https://www.apache.org/licenses/LICENSE-2.0)。

