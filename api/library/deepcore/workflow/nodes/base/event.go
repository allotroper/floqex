package base

type RunStatus string

const (
	RunStatusRunning RunStatus = "running"
	RunStatusSuccess RunStatus = "success"
	RunStatusFailed  RunStatus = "failed"
)

type NodeDelta struct {
	OutputKey string      `json:"output_key,omitempty"`
	Append    string      `json:"append,omitempty"`   // 流式文本追加
	Replace   interface{} `json:"replace,omitempty"`  // 直接替换为最终值
	Progress  float64     `json:"progress,omitempty"` // 0~1 进度
}

type Event struct {
	// 进度（0~1）
	Progress float64 `json:"progress,omitempty"`

	// 针对某个输出的增量（例如流式文本）
	OutputName string      `json:"output_name,omitempty"`
	Append     string      `json:"append,omitempty"`  // 追加文本
	Replace    interface{} `json:"replace,omitempty"` // 直接替换当前值（适合结构化输出）

	// 心跳/状态
	Status RunStatus `json:"status,omitempty"`

	// 可选：错误中断
	Error string `json:"error,omitempty"`
}

type NodeRunResult struct {
	Events <-chan Event       // 订阅增量事件
	Done   <-chan struct{}    // 流结束通知
	Final  func() FinalResult // 阻塞直到返回最终结果
	Cancel func()             // 主动取消
}

type FinalResult struct {
	Status  RunStatus `json:"status"`
	Inputs  *Inputs   `json:"inputs"`
	Outputs *Outputs  `json:"outputs"`

	Error      string `json:"error"`
	ErrorCode  string `json:"error_code,omitempty"`
	ErrorField string `json:"error_field,omitempty"`
}
