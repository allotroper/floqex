# 维护 Harness

- [根规则](../AGENTS.md)保留跨模块约束。[工作流表](README.md)按任务链接到技能，技能写清具体触发条件、调用点和验证场景。每项规则只在一个位置维护细节。
- 新技能使用 `skills/floqex-<topic>/SKILL.md`，文件头保留与目录同名的 `name` 和单行 `description`，在工作流表添加相对链接。只引入仓库实际具备的命令和依赖。
- [检查实现](../scripts/harness/)和[策略](harness.json)随工程演进。新增可自动检查的规则时，在 [scripts/harness/tests/](../scripts/harness/tests/) 补能拒绝错误输入的测试，再从[入口](../scripts/harness/check.mjs)运行。不要用静默跳过、只看退出码或降低断言来掩盖失败。
- 修改决策记录按[笔记规则](notes/README.md)核对生命周期与替代关系。脚本、文档和验证证据一起更新。
