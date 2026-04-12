package icons

import "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"

func ForSlug(slug string) string {
	switch constant.NodeObjectSlug(slug) {
	case constant.NodeObjectSlugStart:
		return Start
	case constant.NodeObjectSlugLLM:
		return LLM
	case constant.NodeObjectSlugCode:
		return Code
	case constant.NodeObjectSlugConversation:
		return Conversation
	case constant.NodeObjectSlugMessage:
		return Message
	case constant.NodeObjectSlugKnowledgeBase:
		return KnowledgeBase
	case constant.NodeObjectSlugIntentRecognition:
		return IntentRecognition
	case constant.NodeObjectSlugOutputMessage:
		return OutputMessage
	case constant.NodeObjectSlugMemoryWrite:
		return MemoryWrite
	case constant.NodeObjectSlugMemoryRead:
		return MemoryRead
	default:
		return ""
	}
}
