package workflow

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/logger"

	"go.uber.org/zap"
)

func FormatMessageListForPrompt(v any) string {
	if v == nil {
		return ""
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Ptr && !rv.IsNil() {
		rv = rv.Elem()
	}
	if rv.IsValid() && rv.CanInterface() {
		v = rv.Interface()
	}
	var items []map[string]string
	switch t := v.(type) {
	case []map[string]string:
		items = t
	case []interface{}:
		for _, x := range t {
			if m, ok := x.(map[string]interface{}); ok {
				role := fmt.Sprint(m["role"])
				content := fmt.Sprint(m["content"])
				items = append(items, map[string]string{"role": role, "content": content})
			}
		}
	default:
		return fmt.Sprint(v)
	}
	var sb strings.Builder
	for _, m := range items {
		role, content := m["role"], m["content"]
		if role != "" && content != "" {
			sb.WriteString(role)
			sb.WriteString(": ")
			sb.WriteString(content)
			sb.WriteString("\n")
		}
	}
	return strings.TrimSpace(sb.String())
}

var rePlaceholder = regexp.MustCompile(`\{\{([0-9a-fA-F\-]{8,})\.([a-zA-Z0-9_]+)\}\}`)

func ResolveTemplate(s string, bus map[string]any) string {
	if s == "" {
		return s
	}
	return rePlaceholder.ReplaceAllStringFunc(s, func(ph string) string {
		m := rePlaceholder.FindStringSubmatch(ph)
		if len(m) != 3 {
			return ""
		}
		key := m[1] + "." + m[2]
		v, ok := bus[key]
		if !ok || v == nil {
			if m[2] == "message_list" && logger.Logger != nil {
				logger.Debug("workflow.ResolveTemplate", zap.String("key", key), zap.Bool("found", false), zap.String("reason", "key not in bus or value is nil"))
			}
			return ""
		}
		if m[2] == "message_list" {
			formatted := FormatMessageListForPrompt(v)
			if logger.Logger != nil && formatted == "" {
				logger.Debug("workflow.ResolveTemplate", zap.String("key", key), zap.Bool("found", true), zap.String("reason", "FormatMessageListForPrompt returned empty (check value type)"))
			}
			return formatted
		}
		return fmt.Sprint(v)
	})
}

func ResolveNodePlaceholders(n base.WorkflowNode, bus map[string]any) {
	inp := getNodeInputs(n)
	if inp != nil {
		for i := range inp.Data {
			if s, ok := inp.Data[i].Value.(string); ok && s != "" {
				inp.Data[i].Value = ResolveTemplate(s, bus)
			}
		}
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return
	}
	for _, name := range []string{"SystemPrompt", "UserPrompt"} {
		f := rv.FieldByName(name)
		if !f.IsValid() || !f.CanSet() || f.Kind() != reflect.String {
			continue
		}
		s := f.String()
		if s != "" && strings.Contains(s, "{{") {
			f.SetString(ResolveTemplate(s, bus))
		}
	}

	if f := rv.FieldByName("IntentMatching"); f.IsValid() && f.CanSet() && f.Kind() == reflect.Slice {
		for i := 0; i < f.Len(); i++ {
			elem := f.Index(i)
			if elem.Kind() == reflect.Struct {
				for _, fieldName := range []string{"Intent", "NodeID"} {
					sf := elem.FieldByName(fieldName)
					if sf.IsValid() && sf.CanSet() && sf.Kind() == reflect.String {
						s := sf.String()
						if s != "" && strings.Contains(s, "{{") {
							sf.SetString(ResolveTemplate(s, bus))
						}
					}
				}
			}
		}
	}
}

func getNodeInputs(n base.WorkflowNode) *base.Inputs {
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	f := rv.FieldByName("Inputs")
	if !f.IsValid() || f.IsNil() {
		return nil
	}
	inp, _ := f.Interface().(*base.Inputs)
	return inp
}

type identifiable interface{ GetID() string }

func nodeID(n base.WorkflowNode) (string, error) {
	if n == nil {
		return "", errors.New("nil workflow node")
	}
	if v, ok := n.(identifiable); ok {
		return v.GetID(), nil
	}
	rv := reflect.ValueOf(n)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", errors.New("nil pointer node")
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return "", fmt.Errorf("node is not struct: %T", n)
	}
	f := rv.FieldByName("ID")
	if !f.IsValid() || f.Kind() != reflect.String {
		return "", fmt.Errorf("node %T has no exported string field 'ID'", n)
	}
	return f.String(), nil
}

func isEndNode(id string, outEdges map[string][]string) bool {
	return len(outEdges[id]) == 0
}

type RunOption struct {
	// 并发度：0 或 <=1 表示串行；>1 表示并发 worker 数
	Workers int
	// 单节点超时（可选）
	PerNodeTimeout time.Duration
	// 节点失败是否触发全局取消
	CancelOnFirstError bool
	// 运行标识（用于外部停止）
	RunID string
	// 工作流标识
	WorkflowID string
}

type RunResult struct {
	// 每个节点的执行结果
	ByNode map[string]base.FinalResult
	// 有环或结构错误、或被取消的错误
	Err error
}

func RunGraph(ctx context.Context, g Graph, opt RunOption, streamChan chan<- any) RunResult {
	defer close(streamChan)

	runID := strings.TrimSpace(opt.RunID)
	if runID == "" {
		runID = "workflow_run_id"
	}
	workflowID := strings.TrimSpace(opt.WorkflowID)
	if workflowID == "" {
		workflowID = "workflow_id"
	}
	sendWorkflowStartedEvent(streamChan, runID, workflowID, nil)
	if opt.Workers <= 0 {
		opt.Workers = 1
	}

	nodeID := func(n base.WorkflowNode) (string, error) {
		rv := reflect.ValueOf(n)
		for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return "", fmt.Errorf("nil node")
			}
			rv = rv.Elem()
		}
		f := rv.FieldByName("ID")
		if !f.IsValid() {
			return "", fmt.Errorf("node has no field ID")
		}
		return f.String(), nil
	}
	nodeSlug := func(n base.WorkflowNode) string {
		rv := reflect.ValueOf(n)
		for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return ""
			}
			rv = rv.Elem()
		}
		f := rv.FieldByName("Slug")
		if !f.IsValid() {
			return ""
		}
		if f.Kind() == reflect.String {
			return f.String()
		}
		return fmt.Sprint(f.Interface())
	}
	nodeTitle := func(n base.WorkflowNode) string {
		rv := reflect.ValueOf(n)
		for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return ""
			}
			rv = rv.Elem()
		}
		if f := rv.FieldByName("Name"); f.IsValid() {
			return fmt.Sprint(f.Interface())
		}
		return ""
	}
	getInputString := func(n base.WorkflowNode, name string) (string, bool) {
		inp := getNodeInputs(n)
		if inp == nil {
			return "", false
		}
		for i := range inp.Data {
			if inp.Data[i].Name == name {
				if s, ok := inp.Data[i].Value.(string); ok {
					return s, true
				}
				return fmt.Sprint(inp.Data[i].Value), true
			}
		}
		return "", false
	}
	getOutputMessageInput := func(n base.WorkflowNode) string {
		if s, ok := getInputString(n, "output"); ok {
			return s
		}
		s, _ := getInputString(n, "answer")
		return s
	}
	pickStringOutput := func(outs *base.Outputs, name string) string {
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
	writeBus := func(bus map[string]any, nodeID string, outs *base.Outputs) {
		if outs == nil {
			return
		}
		for i := range outs.Data {
			o := outs.Data[i]
			if o.Value != nil {
				key := nodeID + "." + o.Name
				bus[key] = *o.Value
				if o.Name == "message_list" && logger.Logger != nil {
					formatted := FormatMessageListForPrompt(*o.Value)
					preview := formatted
					if len(preview) > 400 {
						preview = preview[:400] + "..."
					}
				}
			}
		}
	}

	renderTemplateExcept := func(s, fromID string, bus map[string]any) string {
		if s == "" {
			return s
		}
		return rePlaceholder.ReplaceAllStringFunc(s, func(ph string) string {
			m := rePlaceholder.FindStringSubmatch(ph)
			if len(m) != 3 {
				return ""
			}
			id, out := m[1], m[2]
			if id == fromID && out == "answer" {
				return ""
			}
			key := id + "." + out
			if v, ok := bus[key]; ok && v != nil {
				if out == "message_list" {
					return FormatMessageListForPrompt(v)
				}
				return fmt.Sprint(v)
			}
			return ""
		})
	}
	resolveInputsPlaceholders := ResolveNodePlaceholders
	successorOutputMessages := func(from string, outEdges map[string][]string, id2node map[string]base.WorkflowNode) []string {
		var res []string
		for _, to := range outEdges[from] {
			if nodeSlug(id2node[to]) == "output_message" {
				res = append(res, to)
			}
		}
		return res
	}
	type templateBridgePlan struct {
		hasRef        bool
		shouldForward bool
		prefix        string
	}
	buildTemplateBridgePlan := func(tpl, fromID string, bus map[string]any) templateBridgePlan {
		plan := templateBridgePlan{}
		if tpl == "" {
			return plan
		}
		matches := rePlaceholder.FindAllStringSubmatchIndex(tpl, -1)
		if len(matches) == 0 {
			plan.prefix = tpl
			return plan
		}
		for _, m := range matches {
			if len(m) < 6 {
				continue
			}
			idStart, idEnd := m[2], m[3]
			outStart, outEnd := m[4], m[5]
			if idStart < 0 || idEnd <= idStart || idEnd > len(tpl) {
				continue
			}
			if outStart < 0 || outEnd <= outStart || outEnd > len(tpl) {
				continue
			}
			idVal := tpl[idStart:idEnd]
			outVal := tpl[outStart:outEnd]
			if idVal != fromID || outVal != "answer" {
				continue
			}
			plan.hasRef = true
			plan.shouldForward = true
			plan.prefix = renderTemplateExcept(tpl, fromID, bus)
			return plan
		}
		return plan
	}
	//closedChan := func() <-chan struct{} {
	//	ch := make(chan struct{})
	//	close(ch)
	//	return ch
	//}
	//closedEventChan := func() <-chan base.Event {
	//	ch := make(chan base.Event)
	//	close(ch)
	//	return ch
	//}

	id2node := make(map[string]base.WorkflowNode, len(g.Nodes))
	for _, n := range g.Nodes {
		id, err := nodeID(n)
		if err != nil {
			return RunResult{Err: fmt.Errorf("index node failed: %w", err)}
		}
		if _, ok := id2node[id]; ok {
			return RunResult{Err: fmt.Errorf("duplicate node id: %s", id)}
		}
		id2node[id] = n
	}
	if len(id2node) == 0 {
		return RunResult{ByNode: map[string]base.FinalResult{}}
	}

	outEdges := make(map[string][]string, len(id2node))
	inDegree := make(map[string]int, len(id2node))
	for id := range id2node {
		inDegree[id] = 0
	}
	for _, e := range g.Edges {
		if _, ok := id2node[e.FromNodeId]; !ok {
			return RunResult{Err: fmt.Errorf("edge from missing node: %s", e.FromNodeId)}
		}
		if _, ok := id2node[e.ToNodeId]; !ok {
			return RunResult{Err: fmt.Errorf("edge to missing node: %s", e.ToNodeId)}
		}
		outEdges[e.FromNodeId] = append(outEdges[e.FromNodeId], e.ToNodeId)
		inDegree[e.ToNodeId]++
	}

	for msgID, n := range id2node {
		if nodeSlug(n) != "message" {
			continue
		}
		contentRefsLateNode := false
		if inp := getNodeInputs(n); inp != nil {
			for _, in := range inp.Data {
				if in.Name != "content" {
					continue
				}
				s, _ := in.Value.(string)
				for _, m := range rePlaceholder.FindAllStringSubmatch(s, -1) {
					if len(m) >= 2 {
						refID := m[1]
						if refNode := id2node[refID]; refNode != nil {
							slug := nodeSlug(refNode)
							if slug == "llm" || slug == "code" || slug == "output_message" {
								contentRefsLateNode = true
								break
							}
						}
					}
				}
				break
			}
		}
		if contentRefsLateNode {
			continue
		}
		for convID, cn := range id2node {
			if nodeSlug(cn) != "conversation" || msgID == convID {
				continue
			}
			hasEdge := false
			for _, to := range outEdges[msgID] {
				if to == convID {
					hasEdge = true
					break
				}
			}
			if !hasEdge {
				outEdges[msgID] = append(outEdges[msgID], convID)
				inDegree[convID]++
			}
		}
	}

	collectPlaceholderRefs := func(n base.WorkflowNode) []string {
		var refs []string
		seen := make(map[string]bool)
		add := func(s string) {
			for _, m := range rePlaceholder.FindAllStringSubmatch(s, -1) {
				if len(m) >= 2 && m[1] != "" && !seen[m[1]] {
					seen[m[1]] = true
					refs = append(refs, m[1])
				}
			}
		}
		rv := reflect.ValueOf(n)
		for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				break
			}
			rv = rv.Elem()
		}
		if rv.IsValid() && rv.Kind() == reflect.Struct {
			for _, name := range []string{"SystemPrompt", "UserPrompt"} {
				if f := rv.FieldByName(name); f.IsValid() && f.Kind() == reflect.String {
					add(f.String())
				}
			}
		}
		if inp := getNodeInputs(n); inp != nil {
			for _, in := range inp.Data {
				if s, ok := in.Value.(string); ok {
					add(s)
				}
			}
		}
		return refs
	}
	sliceContains := func(slice []string, s string) bool {
		for _, x := range slice {
			if x == s {
				return true
			}
		}
		return false
	}
	for bID, n := range id2node {
		for _, aID := range collectPlaceholderRefs(n) {
			if aID != bID && id2node[aID] != nil && !sliceContains(outEdges[aID], bID) {
				outEdges[aID] = append(outEdges[aID], bID)
				inDegree[bID]++
			}
		}
	}

	originalInDegree := make(map[string]int, len(inDegree))
	for id, deg := range inDegree {
		originalInDegree[id] = deg
	}
	if logger.Logger != nil {
		for id, deg := range inDegree {
			slug := nodeSlug(id2node[id])
			if slug == "knowledge_base" || slug == "llm" || slug == "output_message" || slug == "intent_recognition" {
				logger.Debug("workflow.graph", zap.String("node_id", id), zap.String("slug", slug), zap.Int("in_degree", deg), zap.Strings("out_edges", outEdges[id]))
			}
		}
	}

	ready := make(chan string, len(id2node))
	left := len(id2node)
	for id := range id2node {
		if inDegree[id] == 0 {
			ready <- id
		}
	}

	results := make(map[string]base.FinalResult, len(id2node))
	var mu sync.Mutex
	errCh := make(chan error, 1)
	doneAll := make(chan struct{})
	var doneAllOnce sync.Once
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	bus := make(map[string]any)
	streamBridged := make(map[string]bool)
	llmAccum := make(map[string]string)
	arrivedCount := make(map[string]int, len(id2node))
	skipped := make(map[string]bool, len(id2node))
	forcedSkip := make(map[string]bool, len(id2node))

	markDoneAll := func() {
		doneAllOnce.Do(func() {
			close(doneAll)
		})
	}

	collectReachable := func(startID string) map[string]bool {
		reachable := make(map[string]bool)
		if startID == "" {
			return reachable
		}
		stack := []string{startID}
		for len(stack) > 0 {
			last := len(stack) - 1
			cur := stack[last]
			stack = stack[:last]
			if reachable[cur] {
				continue
			}
			reachable[cur] = true
			for _, next := range outEdges[cur] {
				if !reachable[next] {
					stack = append(stack, next)
				}
			}
		}
		return reachable
	}

	var resolveEdge func(to string, arrived bool, readyList *[]string)
	var skipNode func(id string, readyList *[]string)

	skipNode = func(id string, readyList *[]string) {
		if skipped[id] {
			return
		}
		if _, exists := results[id]; exists {
			return
		}

		skipped[id] = true
		results[id] = base.FinalResult{
			Status:  base.RunStatusSuccess,
			Inputs:  getNodeInputs(id2node[id]),
			Outputs: &base.Outputs{},
		}

		left--
		if left == 0 {
			markDoneAll()
		}

		for _, to := range outEdges[id] {
			resolveEdge(to, false, readyList)
		}
	}

	resolveEdge = func(to string, arrived bool, readyList *[]string) {
		if arrived {
			arrivedCount[to]++
		}
		inDegree[to]--
		if inDegree[to] != 0 {
			return
		}

		if forcedSkip[to] {
			skipNode(to, readyList)
			return
		}

		if originalInDegree[to] == 0 || arrivedCount[to] > 0 {
			if !skipped[to] {
				*readyList = append(*readyList, to)
			}
			return
		}

		skipNode(to, readyList)
	}

	worker := func() {
		defer wg.Done()
		for id := range ready {
			// Stop immediately once canceled, even if ready queue still has pending nodes.
			if ctx.Err() != nil {
				return
			}
			n := id2node[id]
			slug := nodeSlug(n)
			title := nodeTitle(n)
			mu.Lock()
			if skipped[id] {
				mu.Unlock()
				continue
			}
			resolveInputsPlaceholders(n, bus)
			mu.Unlock()

			if slug == "output_message" {
				ans := getOutputMessageInput(n)

				out := &base.Outputs{Data: make([]base.Output, 0)}
				if inp := getNodeInputs(n); inp != nil {
					for _, in := range inp.Data {
						v := any(in.Value)
						out.Data = append(out.Data, base.Output{Name: in.Name, Type: in.Type, Value: &v})
					}
				}

				res := base.FinalResult{
					Status:  base.RunStatusSuccess,
					Inputs:  getNodeInputs(n),
					Outputs: out,
				}

				mu.Lock()
				bridged := streamBridged[id]
				mu.Unlock()
				if !bridged && strings.TrimSpace(ans) != "" {
					sendMessageEvent(streamChan, ans, []string{id, "output"})
				}

				mu.Lock()
				results[id] = res
				writeBus(bus, id, res.Outputs)
				var readyList []string
				for _, to := range outEdges[id] {
					resolveEdge(to, true, &readyList)
				}
				left--
				all := left == 0
				if all {
					markDoneAll()
				}
				mu.Unlock()

				for _, nextID := range readyList {
					select {
					case ready <- nextID:
					case <-ctx.Done():
						return
					}
				}
				continue
			}

			sendNodeStartedEvent(streamChan, id, slug, title, nil)
			startAt := time.Now()

			nr := n.Run(ctx)

			bridgeDone := make(chan struct{})
			go func(fromID string, evCh <-chan base.Event) {
				defer close(bridgeDone)
				outs := successorOutputMessages(fromID, outEdges, id2node)
				if len(outs) == 0 {
					for range evCh { /* drain */
					}
					return
				}
				plans := make(map[string]templateBridgePlan, len(outs))
				prefixSent := make(map[string]bool, len(outs))
				for _, outMsgID := range outs {
					tpl := getOutputMessageInput(id2node[outMsgID])
					plan := buildTemplateBridgePlan(tpl, fromID, bus)
					plans[outMsgID] = plan
				}
				for ev := range evCh {
					if ev.Append == "" {
						continue
					}
					outName := ev.OutputName
					if outName == "" {
						outName = "answer"
					}
					for _, outMsgID := range outs {
						plan := plans[outMsgID]
						emitStatic := !plan.hasRef && strings.TrimSpace(plan.prefix) != ""
						if !plan.shouldForward && !emitStatic {
							continue
						}
						if !prefixSent[outMsgID] && strings.TrimSpace(plan.prefix) != "" {
							prefixSent[outMsgID] = true
							mu.Lock()
							streamBridged[outMsgID] = true
							mu.Unlock()
							sendMessageEvent(streamChan, plan.prefix, []string{outMsgID, "output"})
						}
						if plan.shouldForward {
							mu.Lock()
							streamBridged[outMsgID] = true
							mu.Unlock()
							sendMessageEvent(streamChan, ev.Append, []string{outMsgID, "output"})
						}
					}
					key := fromID + "." + outName
					mu.Lock()
					llmAccum[key] += ev.Append
					mu.Unlock()
				}
			}(id, nr.Events)

			res := nr.Final()
			select {
			case <-bridgeDone:
			case <-ctx.Done():
				return
			}

			mu.Lock()
			accAnswer := llmAccum[id+".answer"]
			mu.Unlock()
			if res.Outputs == nil || pickStringOutput(res.Outputs, "answer") == "" {
				if acc := accAnswer; acc != "" {
					if res.Outputs == nil {
						res.Outputs = &base.Outputs{}
					}
					found := false
					for i := range res.Outputs.Data {
						if res.Outputs.Data[i].Name == "answer" {
							v := any(acc)
							res.Outputs.Data[i].Value = &v
							found = true
							break
						}
					}
					if !found {
						v := any(acc)
						res.Outputs.Data = append(res.Outputs.Data, base.Output{
							Name:  "answer",
							Type:  constant.ParameterTypeString,
							Value: &v,
						})
					}
				}
			}
			if acc := accAnswer; acc != "" {
				bus[id+".answer"] = acc
			}

			mu.Lock()
			results[id] = res
			writeBus(bus, id, res.Outputs)
			var readyList []string

			if slug == "intent_recognition" {
				matchedNodeID := strings.TrimSpace(pickStringOutput(res.Outputs, "matched_node_id"))
				if logger.Logger != nil {
					logger.Debug("workflow.intent", zap.String("intent_node_id", id), zap.String("matched_node_id", matchedNodeID),
						zap.Strings("out_edges", outEdges[id]))
				}
				matchedDirectSuccessor := matchedNodeID == ""
				selectedReachable := map[string]bool{}
				if matchedNodeID != "" {
					selectedReachable = collectReachable(matchedNodeID)
				}
				for _, to := range outEdges[id] {
					if to == matchedNodeID {
						matchedDirectSuccessor = true
						resolveEdge(to, true, &readyList)
						continue
					}

					for nodeID := range collectReachable(to) {
						if selectedReachable[nodeID] {
							continue
						}
						forcedSkip[nodeID] = true
					}
					resolveEdge(to, false, &readyList)
				}
				if !matchedDirectSuccessor && res.Status == base.RunStatusSuccess {
					res.Status = base.RunStatusFailed
					res.Error = fmt.Sprintf("matched_node_id %q is not a direct successor of node %s", matchedNodeID, id)
					results[id] = res
				}
			} else {
				for _, to := range outEdges[id] {
					resolveEdge(to, true, &readyList)
				}
			}

			if logger.Logger != nil && len(readyList) > 0 {
				logger.Debug("workflow.worker", zap.String("node_finished", id), zap.String("slug", slug),
					zap.Strings("next_ready", readyList), zap.String("res_status", string(res.Status)))
			}

			left--
			all := left == 0
			if all {
				markDoneAll()
			}
			mu.Unlock()

			// node_finished
			sendNodeFinishedEvent(streamChan, id, slug, title, res, time.Since(startAt).Seconds())

			if res.Status != base.RunStatusSuccess && opt.CancelOnFirstError {
				select {
				case errCh <- fmt.Errorf("node %s failed: %s", id, res.Error):
				default:
				}
				cancel()
				continue
			}

			for _, nextID := range readyList {
				select {
				case ready <- nextID:
				case <-ctx.Done():
					return
				}
			}
		}
	}

	wg.Add(opt.Workers)
	for i := 0; i < opt.Workers; i++ {
		go worker()
	}

	go func() {
		defer func() { close(ready); wg.Wait() }()
		select {
		case <-doneAll:
		case <-errCh:
		case <-ctx.Done():
		}
	}()
	select {
	case <-doneAll:
	case err := <-errCh:
		sendWorkflowFinishedEvent(streamChan, runID, workflowID, "failed", err.Error(), results, map[string]any{})
		sendMessageEndEvent(streamChan, nil)
		return RunResult{ByNode: results, Err: err}
	case <-ctx.Done():
		sendWorkflowFinishedEvent(streamChan, runID, workflowID, "canceled", ctx.Err().Error(), results, map[string]any{})
		sendMessageEndEvent(streamChan, nil)
		return RunResult{ByNode: results, Err: ctx.Err()}
	}

	for id := range id2node {
		if inDegree[id] > 0 {
			return RunResult{ByNode: results, Err: errors.New("graph has cycle")}
		}
	}

	var outFragments []string
	for id, res := range results {
		if nodeSlug(id2node[id]) != "output_message" {
			continue
		}
		a := pickStringOutput(res.Outputs, "output")
		if a == "" {
			a = pickStringOutput(res.Outputs, "answer")
		}
		if a == "" {
			if v, ok := bus[id+".output"]; ok {
				a = fmt.Sprint(v)
			} else if v, ok := bus[id+".answer"]; ok {
				a = fmt.Sprint(v)
			}
		}
		if a != "" {
			outFragments = append(outFragments, a)
		}
	}
	for i := range outFragments {
		outFragments[i] = CollapseMirroredDuplicateAssistantText(outFragments[i])
	}
	outFragments = dedupeAssistantOutputFragments(outFragments)
	outObj := map[string]any{}
	if len(outFragments) == 1 {
		outObj["output"] = CollapseMirroredDuplicateAssistantText(outFragments[0])
	} else if len(outFragments) > 1 {
		joined := strings.Join(outFragments, "\n")
		outObj["output"] = CollapseMirroredDuplicateAssistantText(joined)
		outObj["outputs"] = outFragments
	}

	sendWorkflowFinishedEvent(streamChan, runID, workflowID, "succeeded", "", results, outObj)
	sendMessageEndEvent(streamChan, nil)

	return RunResult{ByNode: results, Err: nil}
}
