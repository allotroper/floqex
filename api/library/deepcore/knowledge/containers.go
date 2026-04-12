package knowledge

const ModeAutomatic = "automatic"
const ModeManual = "manual"
const ModeHierarchical = "hierarchical"

type PreProcessingRule struct {
	Rule   string `json:"rule" container:"rule"`
	Enable bool   `json:"enable" container:"enable"`
}

type Segmentation struct {
	Separator    string `json:"separator" container:"separator"`
	ChunkOverlap int    `json:"chunk_overlap" container:"chunk_overlap"`
	MaxTokens    int    `json:"max_tokens" container:"max_tokens"`
}

type Rules struct {
	PreProcessingRules []PreProcessingRule `json:"pre_processing_rules" container:"pre_processing_rules"`
	Segmentation       Segmentation        `json:"segmentation" container:"segmentation"`
}

type ProcessRule struct {
	Mode  string `json:"mode"`
	Rules Rules  `json:"rules"`
}

type DataSource struct {
	SourceType string `json:"source_type" container:"source_type"`
	SourceId   string `json:"source_id" container:"source_id"`
}

type RetrievalMethod struct {
	SearchMethod         string   `json:"search_method" container:"search_method"`
	TopK                 int      `json:"top_k" container:"top_k"`
	RerankEnable         bool     `json:"rerank_enable" container:"rerank_enable"`
	RerankModel          *string  `json:"rerank_model" container:"rerank_model"`
	RerankModelId        *string  `json:"rerank_model_id" container:"rerank_model_id"`
	RerankModelOverride  *string  `json:"rerank_model_override" container:"rerank_model_override"`
	RerankProviderId     *string  `json:"rerank_provider_id" container:"rerank_provider_id"`
	RerankMode           *string  `json:"rerank_mode" container:"rerank_mode"`
	ScoreThresholdEnable bool     `json:"score_threshold_enable" container:"score_threshold_enable"`
	ScoreThreshold       *float64 `json:"score_threshold" container:"score_threshold"`
	Weights              *Weights `json:"weights" container:"weights"`
}

type Weights struct {
	Type    string         `json:"weight_type" container:"weight_type"`
	Vector  *WeightVector  `json:"weight_vector" container:"weight_vector"`
	Keyword *WeightKeyword `json:"weight_keyword" container:"weight_keyword"`
}

type WeightVector struct {
	Weight                 float64 `json:"weight" container:"weight"`
	EmbeddingModel         string  `json:"embedding_model" container:"embedding_model"`
	EmbeddingModelId       string  `json:"embedding_model_id" container:"embedding_model_id"`
	EmbeddingModelOverride string  `json:"embedding_model_override" container:"embedding_model_override"`
	EmbeddingProviderId    string  `json:"embedding_provider_id" container:"embedding_provider_id"`
}

type WeightKeyword struct {
	Weight float64 `json:"weight" container:"weight"`
}

type DocumentSourceInfo struct {
	UploadStorageId string `json:"upload_storage_id,omitempty"`
}
