package constant

// Provider Model Type
const (
	LLM                 = "llm"
	TextEmbedding       = "text-embedding"
	Reranker            = "reranker"
	MultimodalEmbedding = "multimodal-embedding"
	MultimodalReranker  = "multimodal-reranker"
)

// Provider protocol
const (
	OPENAI           = "openai"
	OPENAI_RESPONSES = "openai-responses"
	ANTHROPIC        = "anthropic"
	GEMINI           = "gemini"
	DASHSCOPE        = "dashscope"
)

// Provider Field Type
const (
	CREDENTIAL = "credential"
	MODEL      = "model"
)
