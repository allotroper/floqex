package memory

import (
	"fmt"
	"strings"
	"time"

	core_memory_segment "github.com/allotroper/floqex/api/app/models/core_memory_segment"
)

type promptTemplate struct {
	System string
	User   string
}

func buildRoundSimplifyPrompt(now time.Time, content string) promptTemplate {
	ts := now.Format("2006-01-02 15:04:05")
	return promptTemplate{
		System: `你是短期记忆精简器。任务：将单轮对话提炼为一行精简记录。

核心要求：
1. 保留具体实体：数字、症状、药名、配置值等必须原样保留，禁止抽象
2. 删除寒暄冗余：去掉"你好"、"谢谢"、"请问"等无信息量内容
3. 格式严格：R{轮次} YYYY-MM-DD HH:MM: 用户具体内容 → 助手具体内容
4. 只输出一行，不要任何解释

错误示例（不要这样）：
- R5 2026-04-08 14:30: 用户核心意图 → 助手关键信息  ❌ 保留了字面标签
- R5 2026-04-08 14:30: 用户咨询健康问题 → 助手给出建议  ❌ 抽象过度，丢失细节

正确示例（要这样）：
- R5 2026-04-08 14:30: 吃海鲜后皮肤发红发痒 → 停止食用并就医，可能是海鲜过敏
- R6 2026-04-08 14:32: PostgreSQL 端口设多少 → 生产环境用 5432，sslmode=require
`,
		User: fmt.Sprintf(
			`对话时间：%s
对话内容：
%s`,
			ts,
			content,
		),
	}
}

func buildLongTermWorthinessPrompt(content string) promptTemplate {
	return promptTemplate{
		System: "你是长期记忆守门员。判断给定内容是否包含值得长期保存的用户事实（偏好、身份、关系、长期目标、持久性约定、重要经历等）。纯寒暄、临时任务、无复述价值的信息应判为不保留。只输出一行合法 JSON，不要其它文字。",
		User:   "请判断以下内容是否应写入长期记忆。只输出：{\"keep\":true} 或 {\"keep\":false}\n\n内容：\n" + content,
	}
}

func buildLongTermFactsPrompt(content string) promptTemplate {
	return promptTemplate{
		System: "你是长期记忆提取器。从输入中抽取可独立保存的关键事实，每条一行，使用中文短句，不要编号、不要寒暄复述、不要解释。若无可用事实输出单独一行：无",
		User:   "请抽取关键事实：\n\n" + content,
	}
}

func buildSummaryPrompt(sessionID string, segs []core_memory_segment.CoreMemorySegment, items []string) promptTemplate {
	return promptTemplate{
		System: "你是短期记忆汇总器。你必须严格输出 Markdown，并使用固定标题与小节结构，不得添加额外小节。请基于输入的精简记忆提炼用户偏好、技术配置、待办事项、关键决策与对话时间线。",
		User: fmt.Sprintf(`请将以下短期精简记忆汇总为固定格式。
要求：
1) 第一行必须是：## 会话摘要 %s %s
2) 严格包含以下小节（顺序不能变）：
### 用户偏好
### 技术配置
### 待办事项
### 关键决策
### 对话时间线
3) 每个小节至少输出 1 条，若信息不足请写“待补充”。
4) 全文中文输出。

短期精简记忆如下：
%s`,
			strings.TrimSpace(sessionID),
			buildDateRangeFromSegments(segs),
			strings.Join(items, "\n"),
		),
	}
}
