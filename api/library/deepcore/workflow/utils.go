package workflow

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
)

const (
	NodeEventWorkflowStarted   = "workflow_started"
	NodeEventWorkflowCompleted = "workflow_completed"
	NodeEventNodeStarted       = "node_started"
	NodeEventNodeCompleted     = "node_completed"
	NodeEventMessage           = "message"
)

func allowedToEmitMessage(slug string) bool { return slug == "output_message" }

func nodeSlug(n base.WorkflowNode) string  { s, _ := getNodeSlug(n); return s }
func nodeTitle(n base.WorkflowNode) string { t, _ := getNodeTitle(n); return t }

type dataBus map[string]any

func writeBus(bus dataBus, nodeID string, outs *base.Outputs) {
	if outs == nil {
		return
	}
	for i := range outs.Data {
		if outs.Data[i].Value != nil {
			bus[nodeID+"."+outs.Data[i].Name] = *outs.Data[i].Value
		}
	}
}

func feedInputsFromBus(bus dataBus, fromID string, to base.WorkflowNode) {
	rv := reflect.ValueOf(to)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	f := rv.FieldByName("Inputs")
	if !f.IsValid() || f.IsNil() {
		return
	}
	ins, _ := f.Interface().(*base.Inputs)
	if ins == nil {
		return
	}
	for i := range ins.Data {
		key := fromID + "." + ins.Data[i].Name
		if v, ok := bus[key]; ok {
			ins.Data[i].Value = v
		}
	}
}

func getNodeID(n base.WorkflowNode) (string, bool) {
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	f := rv.FieldByName("ID")
	if f.IsValid() && f.Kind() == reflect.String {
		return f.String(), true
	}
	return "", false
}

func getNodeSlug(n base.WorkflowNode) (string, bool) {
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	f := rv.FieldByName("Slug")
	if f.IsValid() && f.CanInterface() {
		if slug, ok := f.Interface().(constant.NodeObjectSlug); ok {
			return string(slug), true
		}
	}
	return "", false
}

func getNodeTitle(n base.WorkflowNode) (string, bool) {
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	f := rv.FieldByName("Name")
	if f.IsValid() && f.Kind() == reflect.String {
		return f.String(), true
	}
	return "", false
}

func startStreamEnabled(nodes []base.WorkflowNode) bool {
	for _, n := range nodes {
		if slug, _ := getNodeSlug(n); slug == "start" {
			rv := reflect.ValueOf(n)
			for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
				if rv.IsNil() {
					break
				}
				rv = rv.Elem()
			}
			if rv.Kind() == reflect.Struct {
				if f := rv.FieldByName("Stream"); f.IsValid() && f.Kind() == reflect.Bool {
					return f.Bool()
				}
			}
		}
	}
	return false
}

func pickStringOutput(outs *base.Outputs, name string) string {
	if outs == nil {
		return ""
	}
	for i := range outs.Data {
		if outs.Data[i].Name == name && outs.Data[i].Value != nil {
			return fmt.Sprint(*outs.Data[i].Value)
		}
	}
	return ""
}

// Keep the final SSE payload and plaza history in graph order. Multiple output
// nodes can mirror a result, but repetitions inside a model answer are data.
func assistantOutputFragments(g Graph, results map[string]base.FinalResult) []string {
	seen := make(map[string]bool)
	var fragments []string
	for _, n := range g.Nodes {
		if nodeSlug(n) != "output_message" {
			continue
		}
		id, ok := getNodeID(n)
		if !ok {
			continue
		}
		outs := results[id].Outputs
		text := pickStringOutput(outs, "output")
		if text == "" {
			text = pickStringOutput(outs, "answer")
		}
		text = strings.TrimSpace(text)
		if text != "" && !seen[text] {
			seen[text] = true
			fragments = append(fragments, text)
		}
	}
	return fragments
}

func AssistantOutputText(g Graph, r RunResult) string {
	if r.Err != nil || len(r.ByNode) == 0 {
		return ""
	}
	return strings.Join(assistantOutputFragments(g, r.ByNode), "\n")
}

type eventStream struct {
	ctx context.Context
	ch  chan<- any
}

// Deliver a cancellation notice if the consumer is still connected, but never
// wait on a full or abandoned channel after the request has ended.
func (s eventStream) emit(payload any) {
	if s.ch == nil {
		return
	}
	select {
	case s.ch <- payload:
	case <-s.ctx.Done():
		select {
		case s.ch <- payload:
		default:
		}
	}
}

func (s eventStream) sendMessageEvent(text string, fromSel []string) {
	s.emit(map[string]any{
		"event":                  "message",
		"output":                 text,
		"from_variable_selector": fromSel,
	})
}

func (s eventStream) sendNodeStartedEvent(nodeID, nodeType, title string, extra any) {
	s.emit(map[string]any{
		"event": "node_started",
		"data": map[string]any{
			"node_id": nodeID, "node_type": nodeType, "title": title,
		},
	})
}

func (s eventStream) sendNodeFinishedEvent(nodeID, nodeType, title string, res base.FinalResult, elapsed float64) {
	status := "succeeded"
	if res.Status != base.RunStatusSuccess {
		status = "failed"
	}
	data := map[string]any{
		"node_id": nodeID, "node_type": nodeType, "title": title,
		"outputs":      outputsToMap(res.Outputs),
		"status":       status,
		"elapsed_time": elapsed,
		"error":        res.Error,
	}
	// The node outputs remain in the in-memory data bus. Only a configured
	// workflow output can publish file content to the caller.
	if nodeType == "file_read" {
		data["outputs"] = map[string]any{}
		data["outputs_redacted"] = true
	}
	if res.Status == base.RunStatusFailed && res.ErrorField != "" {
		data["error_field"] = res.ErrorField
	}
	if res.Status == base.RunStatusFailed && res.ErrorCode != "" {
		data["error_code"] = res.ErrorCode
	}
	s.emit(map[string]any{"event": "node_finished", "data": data})
}

func (s eventStream) sendWorkflowStartedEvent(runID, wfID string, inputs any) {
	s.emit(map[string]any{
		"event": "workflow_started",
		"data":  map[string]any{"id": runID, "workflow_id": wfID, "inputs": inputs},
	})
}

func (s eventStream) sendWorkflowFinishedEvent(runID, workflowID, status, errMsg, errorCode string, results map[string]base.FinalResult, outputs map[string]any) {
	if strings.TrimSpace(status) == "" {
		status = "succeeded"
	}
	data := map[string]any{
		"id":               runID,
		"workflow_id":      workflowID,
		"status":           status,
		"outputs":          outputs,
		"error":            errMsg,
		"elapsed_time":     0.0,
		"total_tokens":     0,
		"total_steps":      len(results),
		"created_by":       map[string]any{},
		"created_at":       time.Now().Unix(),
		"finished_at":      time.Now().Unix(),
		"exceptions_count": 0,
		"files":            []any{},
	}
	if errorCode != "" {
		data["error_code"] = errorCode
	}
	s.emit(map[string]any{
		"event": "workflow_finished",
		"data":  data,
	})
}

func (s eventStream) sendMessageEndEvent(meta any) {
	s.emit(map[string]any{
		"event":    "message_end",
		"metadata": meta,
	})
}

func outputsToMap(outs *base.Outputs) map[string]any {
	m := map[string]any{}
	if outs == nil {
		return m
	}
	for i := range outs.Data {
		if outs.Data[i].Value != nil {
			m[outs.Data[i].Name] = *outs.Data[i].Value
		}
	}
	return m
}

var re = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_-]+)\.([a-zA-Z0-9_-]+)\s*\}\}`)

func resolveInputsPlaceholders(
	n base.WorkflowNode,
	id2node map[string]base.WorkflowNode,
	bus map[string]any,
	_ func(base.WorkflowNode) string,
) {
	if n == nil {
		return
	}

	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	f := rv.FieldByName("Inputs")
	if !f.IsValid() || f.IsNil() {
		return
	}

	ins, _ := f.Interface().(*base.Inputs)
	if ins == nil || len(ins.Data) == 0 {
		return
	}

	re := regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_-]+)\.([a-zA-Z0-9_-]+)\s*\}\}`)

	for i := range ins.Data {
		s, ok := ins.Data[i].Value.(string)
		if !ok || !strings.Contains(s, "{{") {
			continue
		}

		if m := re.FindStringSubmatch(s); m != nil && m[0] == s {
			id, out := m[1], m[2]
			key := id + "." + out
			if v, ok := bus[key]; ok {
				ins.Data[i].Value = v
			}
			continue
		}

		newS := re.ReplaceAllStringFunc(s, func(seg string) string {
			m := re.FindStringSubmatch(seg)
			if len(m) != 3 {
				return seg
			}
			id, out := m[1], m[2]
			key := id + "." + out
			if v, ok := bus[key]; ok {
				return fmt.Sprint(v)
			}
			return seg
		})
		ins.Data[i].Value = newS
	}
}
