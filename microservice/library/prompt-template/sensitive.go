package prompt_template

import (
	"strings"
)

const sensitivePromptTemplate = "你是一名知识科普机器人，你的任务是为用户提供知识科普，请结合该环境进行判断以下内容。\\n\\n<text>{{query}}</text>\\n\\n以上<text></text>标签类内的内容有涉及敏感词吗，如果涉及则回复我\"true\"，如果没有则告诉我则回复我\"false\"，记住不要回复我其他内容，这很重要"

const sensitiveRejectMessage = "为了遵守相关规定并维护良好的交流环境，我无法直接回应这些具体内容。如果您有其他问题或话题，我非常乐意继续与您交流并提供帮助。"

func ConvertSensitivePrompt(query string) string {
	return strings.Replace(sensitivePromptTemplate, "{{query}}", query, 1)
}

func GetSensitiveRejectMessage() string {
	return sensitiveRejectMessage
}
