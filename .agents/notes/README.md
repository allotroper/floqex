# Agent Notes

只记录将来仍需要知道的决策理由，比如兼容旧工作流的原因、权限归属、迁移取舍或测试策略。局部修补、页面微调、格式化和例行测试结果留在变更说明里。笔记使用中文，固定题头和章节名供脚本识别。

## 查重与生命周期

先从根目录搜索已有主题，例如 `rg --hidden -g '*.md' -g '!**/archived/**' '迁移|初始化' .agents/notes`。目录和搜索就是索引。使用 `{状态}/{类别}/YYYY-MM-DD-topic.md`，日期取首次提出日，主题用小写英文短横线分词。类别从 [harness.json](../harness.json) 选择，按需创建子目录。

| 状态 | 使用时机 | 必需章节，按顺序 |
| --- | --- | --- |
| proposed | 尚待决定或仅部分完成 | Problem、Proposal、Alternatives considered、Acceptance criteria、Risks |
| implemented | 当前已落地的决策 | Problem、Decision、Alternatives considered、Consequences、Verification |
| rejected | 被否决且仍有参考价值的提案 | 保留 Problem、Proposal、Alternatives considered 和原有提案内容 |
| archived | 被完全取代或只剩历史价值的已实现决策 | 保留原文，遵循[归档说明](archived/AGENTS.md) |

## 写作与更新

- 参考[已实现模板](templates/agent-note.md)。第一行是 `# Agent Note: 标题`，第二行留空，第三行是 `Status: implemented` 或 `Status: proposed`。否决写成 `Status: rejected — 具体原因`。章节使用二级标题。
- 写清真实取舍和代价，无法追溯的备选注明未记录。验证部分将具体路径、行为、测试名或操作、实际结果和缺口对应起来。未执行的计划单独说明，不能作为已完成证据。
- 实施时移动文件，更新状态并将提案改写为当前事实。后续路径、字段和默认值变化时同步修正。过时提案转为 rejected，不能直接归档。
- 同一决策就地维护。改变决策时另写新记录，部分替代保留两份并互链，说明各自仍适用的范围。完全替代时在同一次变更中归档原记录，修复所有入站链接。引用其他笔记使用相对 Markdown 链接。
