package jobs

type Command struct {
	CorrelationID string `json:"correlation_id"`
	CommandName   string `json:"command_name"`
	Container     string `json:"container"`
}
