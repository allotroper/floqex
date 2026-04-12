package workflow

import (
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
			if s, ok := (*outs.Data[i].Value).(string); ok {
				return s
			}
		}
	}
	return ""
}

// CollapseMirroredDuplicateAssistantText 若整段文本（按 rune）由完全相同的前后两半拼接而成，则反复折叠为一半。
// 用于修复单个 output_message 已将同一答复拼接两遍、或上游把整段复制两次等情况。
func CollapseMirroredDuplicateAssistantText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	for {
		r := []rune(s)
		n := len(r)
		if n < 2 || n%2 != 0 {
			break
		}
		h := n / 2
		first := string(r[:h])
		second := string(r[h:])
		if first != second {
			break
		}
		s = strings.TrimSpace(first)
		if s == "" {
			break
		}
	}
	return s
}

func dedupeAssistantOutputFragments(frags []string) []string {
	if len(frags) <= 1 {
		return frags
	}
	seen := make(map[string]struct{}, len(frags))
	out := make([]string, 0, len(frags))
	for _, f := range frags {
		k := strings.TrimSpace(f)
		if k == "" {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, f)
	}
	return out
}

func AssistantOutputText(g Graph, r RunResult) string {
	if r.Err != nil || len(r.ByNode) == 0 {
		return ""
	}
	id2node := map[string]base.WorkflowNode{}
	for _, n := range g.Nodes {
		if id, ok := getNodeID(n); ok {
			id2node[id] = n
		}
	}
	var outFragments []string
	for id, res := range r.ByNode {
		n, ok := id2node[id]
		if !ok || nodeSlug(n) != "output_message" {
			continue
		}
		a := pickStringOutput(res.Outputs, "output")
		if a == "" {
			a = pickStringOutput(res.Outputs, "answer")
		}
		if a != "" {
			outFragments = append(outFragments, a)
		}
	}
	for i := range outFragments {
		outFragments[i] = CollapseMirroredDuplicateAssistantText(outFragments[i])
	}
	outFragments = dedupeAssistantOutputFragments(outFragments)
	if len(outFragments) == 0 {
		return ""
	}
	var out string
	if len(outFragments) == 1 {
		out = outFragments[0]
	} else {
		out = strings.Join(outFragments, "\n")
	}
	return CollapseMirroredDuplicateAssistantText(out)
}

func sendMessageEvent(ch chan<- any, text string, fromSel []string) {
	_ = emitSSELine(ch, map[string]any{
		"event":                  "message",
		"output":                 text,
		"from_variable_selector": fromSel,
	})
}

func sendNodeStartedEvent(ch chan<- any, nodeID, nodeType, title string, extra any) {
	_ = emitSSELine(ch, map[string]any{
		"event": "node_started",
		"data": map[string]any{
			"node_id": nodeID, "node_type": nodeType, "title": title,
		},
	})
}

func sendNodeFinishedEvent(ch chan<- any, nodeID, nodeType, title string, res base.FinalResult, elapsed float64) {
	status := "succeeded"
	if res.Status != base.RunStatusSuccess {
		status = "failed"
	}
	_ = emitSSELine(ch, map[string]any{
		"event": "node_finished",
		"data": map[string]any{
			"node_id": nodeID, "node_type": nodeType, "title": title,
			"outputs":      outputsToMap(res.Outputs),
			"status":       status,
			"elapsed_time": elapsed,
			"error":        res.Error,
		},
	})
}

func sendWorkflowStartedEvent(ch chan<- any, runID, wfID string, inputs any) {
	_ = emitSSELine(ch, map[string]any{
		"event": "workflow_started",
		"data":  map[string]any{"id": runID, "workflow_id": wfID, "inputs": inputs},
	})
}

func sendWorkflowFinishedEvent(ch chan<- any, runID, workflowID, status, errMsg string, results map[string]base.FinalResult, outputs map[string]any) {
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
	_ = emitSSELine(ch, map[string]any{
		"event": "workflow_finished",
		"data":  data,
	})
}

func sendMessageEndEvent(ch chan<- any, meta any) {
	_ = emitSSELine(ch, map[string]any{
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

func emitSSELine(ch chan<- any, payload any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("emit sse failed: %v", r)
		}
	}()
	ch <- payload
	return nil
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
