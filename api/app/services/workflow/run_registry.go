package workflow

import "sync"

var workflowRunCancels sync.Map

func RegisterRunCancel(runID string, cancel func()) {
	if runID == "" || cancel == nil {
		return
	}
	workflowRunCancels.Store(runID, cancel)
}

func CancelRun(runID string) bool {
	if runID == "" {
		return false
	}
	v, ok := workflowRunCancels.LoadAndDelete(runID)
	if !ok {
		return false
	}
	cancel, ok := v.(func())
	if !ok || cancel == nil {
		return false
	}
	cancel()
	return true
}

func UnregisterRunCancel(runID string) {
	if runID == "" {
		return
	}
	workflowRunCancels.Delete(runID)
}
