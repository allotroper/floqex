package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/output_message"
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

// Only external start nodes allow custom names outside the legacy syntax.
// Scheduling, interpolation and streaming must recognize the same references.
var reStartPlaceholder = regexp.MustCompile(`\{\{([^{}.]+)\.([^{}]+)\}\}`)

type templateResolver struct {
	pattern      *regexp.Regexp
	starts       map[string]map[string]constant.ParameterType
	promptValues map[string]string
}

var standardTemplates = templateResolver{pattern: rePlaceholder}

func (r templateResolver) accepts(match []string) bool {
	return r.pattern == rePlaceholder || r.starts[match[1]] != nil || rePlaceholder.MatchString(match[0])
}

func (r templateResolver) matches(s string) [][]string {
	refs := r.pattern.FindAllStringSubmatch(s, -1)
	if r.starts != nil {
		refs = slices.DeleteFunc(refs, func(m []string) bool { return !r.accepts(m) })
	}
	return refs
}

func ResolveTemplate(s string, bus map[string]any) string {
	return standardTemplates.render(s, bus, "")
}

func (r templateResolver) render(s string, bus map[string]any, skipAnswer string) string {
	if s == "" {
		return s
	}
	return r.pattern.ReplaceAllStringFunc(s, func(ph string) string {
		m := r.pattern.FindStringSubmatch(ph)
		if v, ok := r.promptValues[m[1]+"."+m[2]]; ok {
			return v
		}
		if !r.accepts(m) {
			return ph
		}
		if m[1] == skipAnswer && m[2] == "answer" {
			return ""
		}
		key := m[1] + "." + m[2]
		v, ok := bus[key]
		if r.starts[m[1]] != nil {
			if v == nil {
				return ""
			}
			if text, ok := v.(string); ok {
				return text
			}
			data, err := json.Marshal(v)
			if err != nil {
				return ""
			}
			return string(data)
		}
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
		if m[2] == "text" {
			if texts, ok := v.([]string); ok {
				return strings.Join(texts, "\n\n")
			}
		}
		return fmt.Sprint(v)
	})
}

func ResolveNodePlaceholders(n base.WorkflowNode, bus map[string]any) {
	standardTemplates.resolveNode(n, bus, nil)
}

func (r templateResolver) resolveNode(n base.WorkflowNode, bus map[string]any, promptValues map[string]string) {
	inp := getNodeInputs(n)
	if inp != nil {
		for i := range inp.Data {
			field := &inp.Data[i]
			s, ok := field.Value.(string)
			if !ok || s == "" {
				continue
			}
			// Only an exact, type-matched start reference supplies a native value.
			if r.starts != nil && field.Type != "" && field.Type != constant.ParameterTypeString {
				if m := r.pattern.FindStringSubmatch(s); m != nil && m[0] == s && r.starts[m[1]][m[2]] == field.Type {
					field.Value = bus[m[1]+"."+m[2]]
					continue
				}
			}
			field.Value = r.render(s, bus, "")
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
			resolver := r
			if name == "UserPrompt" && len(promptValues) > 0 {
				resolver.pattern, resolver.promptValues = reStartPlaceholder, promptValues
			}
			f.SetString(resolver.render(s, bus, ""))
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
							sf.SetString(r.render(s, bus, ""))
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
	// 调试画布还需要输出消息节点的执行进度，广场仅接收原有事件。
	EmitOutputNodeEvents bool
	// Treat untrusted start values as data, even if they contain template syntax.
	LiteralStartInputs bool
	// OnAnswerDelta receives only public model text for an unambiguous
	// output template. The final answer still comes from the completed graph.
	OnAnswerDelta func(string)
	// 运行标识（用于外部停止）
	RunID string
	// 工作流标识
	WorkflowID string
}

type RunResult struct {
	// 每个节点的执行结果
	ByNode map[string]base.FinalResult
	// Explicit, typed return fields from completed output messages only.
	Fields map[string]any
	// 有环或结构错误、或被取消的错误
	Err error
}

// Check explicit and template-derived dependencies before starting any
// provider calls. A cyclic graph cannot drain the worker queue.
func hasCycle(degree map[string]int, edges map[string][]string) bool {
	pending := maps.Clone(degree)
	ready := make([]string, 0, len(pending))
	for id, n := range pending {
		if n == 0 {
			ready = append(ready, id)
		}
	}
	for i := 0; i < len(ready); i++ {
		for _, next := range edges[ready[i]] {
			pending[next]--
			if pending[next] == 0 {
				ready = append(ready, next)
			}
		}
	}
	return len(ready) != len(pending)
}

func collectPlaceholderRefs(n base.WorkflowNode, templates templateResolver, prompt PromptAttachments) []string {
	var refs []string
	seen := make(map[string]bool)
	add := func(s string, user bool) {
		for _, m := range templates.matches(s) {
			if user && prompt.references(m[1], m[2]) {
				continue
			}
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
				add(f.String(), name == "UserPrompt")
			}
		}
	}
	if inp := getNodeInputs(n); inp != nil {
		for _, in := range inp.Data {
			if s, ok := in.Value.(string); ok {
				add(s, false)
			}
		}
	}
	if out, ok := n.(*output_message.Node); ok {
		for _, f := range out.ReturnFields {
			if f.Source == "node" && !seen[f.NodeID] {
				seen[f.NodeID] = true
				refs = append(refs, f.NodeID)
			}
		}
	}
	return refs
}

// RunGraph closes the supplied event channel. Pass nil for a final result only.
func RunGraph(ctx context.Context, g Graph, opt RunOption, streamChan chan<- any) RunResult {
	if streamChan != nil {
		defer close(streamChan)
	}
	stream := eventStream{ctx: ctx, ch: streamChan}

	runID := strings.TrimSpace(opt.RunID)
	if runID == "" {
		runID = "workflow_run_id"
	}
	workflowID := strings.TrimSpace(opt.WorkflowID)
	if workflowID == "" {
		workflowID = "workflow_id"
	}
	stream.sendWorkflowStartedEvent(runID, workflowID, nil)
	if opt.Workers <= 0 {
		opt.Workers = 1
	}

	invalidGraph := func(err error) RunResult {
		stream.sendWorkflowFinishedEvent(runID, workflowID, "failed", err.Error(), "", nil, map[string]any{})
		stream.sendMessageEndEvent(nil)
		return RunResult{Err: err}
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
	templates := standardTemplates
	if opt.LiteralStartInputs {
		templates = templateResolver{pattern: reStartPlaceholder, starts: make(map[string]map[string]constant.ParameterType)}
	}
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
		matches := templates.matches(tpl)
		if len(matches) == 0 {
			plan.prefix = tpl
			return plan
		}
		for _, m := range matches {
			if m[1] == fromID && m[2] == "answer" {
				plan.hasRef = true
				plan.shouldForward = true
				plan.prefix = templates.render(tpl, bus, fromID)
				return plan
			}
		}
		return plan
	}
	id2node := make(map[string]base.WorkflowNode, len(g.Nodes))
	for _, n := range g.Nodes {
		id, err := nodeID(n)
		if err != nil {
			return invalidGraph(fmt.Errorf("index node failed: %w", err))
		}
		if _, ok := id2node[id]; ok {
			return invalidGraph(fmt.Errorf("duplicate node id: %s", id))
		}
		id2node[id] = n
		if opt.LiteralStartInputs && nodeSlug(n) == "start" {
			fields := make(map[string]constant.ParameterType)
			if inputs := getNodeInputs(n); inputs != nil {
				for _, input := range inputs.Data {
					fields[input.Name] = input.Type
				}
			}
			templates.starts[id] = fields
		}
	}
	if len(id2node) == 0 {
		return invalidGraph(errors.New("workflow has no nodes"))
	}

	if err := g.validateReturnFields(true); err != nil {
		return invalidGraph(err)
	}
	prompts, err := g.AttachmentPrompts()
	if err != nil {
		return invalidGraph(err)
	}

	resetReturnSources(id2node)
	outEdges := make(map[string][]string, len(id2node))
	inDegree := make(map[string]int, len(id2node))
	for id := range id2node {
		inDegree[id] = 0
	}
	for _, e := range g.Edges {
		if _, ok := id2node[e.FromNodeId]; !ok {
			return invalidGraph(fmt.Errorf("edge from missing node: %s", e.FromNodeId))
		}
		if _, ok := id2node[e.ToNodeId]; !ok {
			return invalidGraph(fmt.Errorf("edge to missing node: %s", e.ToNodeId))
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
				for _, m := range templates.matches(s) {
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

	sliceContains := func(slice []string, s string) bool {
		for _, x := range slice {
			if x == s {
				return true
			}
		}
		return false
	}
	for bID, n := range id2node {
		if opt.LiteralStartInputs && nodeSlug(n) == "start" {
			continue
		}
		for _, aID := range collectPlaceholderRefs(n, templates, prompts[bID]) {
			if aID != bID && id2node[aID] != nil && !sliceContains(outEdges[aID], bID) {
				outEdges[aID] = append(outEdges[aID], bID)
				inDegree[bID]++
			}
		}
	}

	// Attachment dependencies wait for their source to complete. They cannot
	// match an intent branch or activate a node controlled by another edge.
	attachmentEdges := make(map[string][]string)
	activationDegree := maps.Clone(inDegree)
	allEdges := maps.Clone(outEdges)
	for _, edge := range g.attachmentDependencies(prompts) {
		if sliceContains(allEdges[edge.from], edge.to) {
			continue
		}
		inDegree[edge.to]++
		attachmentEdges[edge.from] = append(attachmentEdges[edge.from], edge.to)
		allEdges[edge.from] = append(slices.Clone(allEdges[edge.from]), edge.to)
	}
	if hasCycle(inDegree, allEdges) {
		return invalidGraph(errors.New("graph has cycle"))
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
	type nodeFailure struct {
		err  error
		code string
	}
	errCh := make(chan nodeFailure, 1)
	doneAll := make(chan struct{})
	var doneAllOnce sync.Once
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	bus := make(map[string]any)
	streamBridged := make(map[string]bool)
	arrivedCount := make(map[string]int, len(id2node))
	skipped := make(map[string]bool, len(id2node))
	forcedSkip := make(map[string]bool, len(id2node))

	// Called under mu. A pending intent can still discard an output even if
	// its model has started. Only preview a single unambiguous public output.
	selectedOutput := func() string {
		var output string
		for id, n := range id2node {
			if skipped[id] || forcedSkip[id] {
				continue
			}
			switch nodeSlug(n) {
			case "intent_recognition":
				if _, resolved := results[id]; !resolved {
					return ""
				}
			case "output_message":
				if output != "" {
					return ""
				}
				output = id
			}
		}
		return output
	}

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

	var resolveEdge func(to string, arrived, dataOnly bool, readyList *[]string)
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
			resolveEdge(to, false, false, readyList)
		}
		for _, to := range attachmentEdges[id] {
			resolveEdge(to, false, true, readyList)
		}
	}

	resolveEdge = func(to string, arrived, dataOnly bool, readyList *[]string) {
		if arrived && (!dataOnly || activationDegree[to] == 0) {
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

		if arrivedCount[to] > 0 {
			if !skipped[to] {
				*readyList = append(*readyList, to)
			}
			return
		}

		skipNode(to, readyList)
	}

	worker := func() {
		defer wg.Done()
		for {
			var id string
			select {
			case <-doneAll:
				return
			case <-ctx.Done():
				return
			case id = <-ready:
			}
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
			mu.Unlock()

			if slug != "output_message" || opt.EmitOutputNodeEvents {
				stream.sendNodeStartedEvent(id, slug, title, nil)
			}
			startAt := time.Now()
			var promptValues map[string]string
			var promptErr error
			if prompt, ok := prompts[id]; ok {
				promptValues, promptErr = prompt.values(ctx)
			}
			if promptErr == nil && (!opt.LiteralStartInputs || slug != "start") {
				mu.Lock()
				templates.resolveNode(n, bus, promptValues)
				mu.Unlock()
			}

			if slug == "output_message" {
				if ctx.Err() != nil {
					return
				}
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
					stream.sendMessageEvent(ans, []string{id, "output"})
				}
				if ctx.Err() != nil {
					return
				}

				mu.Lock()
				results[id] = res
				writeBus(bus, id, res.Outputs)
				var readyList []string
				for _, to := range outEdges[id] {
					resolveEdge(to, true, false, &readyList)
				}
				left--
				all := left == 0
				if all {
					markDoneAll()
				}
				mu.Unlock()

				if opt.EmitOutputNodeEvents {
					// 消息正文已通过 message 和最终结果返回，进度事件只携带执行状态。
					stream.sendNodeFinishedEvent(id, slug, title, base.FinalResult{Status: res.Status}, time.Since(startAt).Seconds())
				}

				for _, nextID := range readyList {
					select {
					case ready <- nextID:
					case <-ctx.Done():
						return
					}
				}
				continue
			}

			var nr base.NodeRunResult
			if promptErr != nil {
				// Follow the same event and cancellation path as other node failures.
				events := make(chan base.Event)
				close(events)
				nr = base.NodeRunResult{Events: events, Final: func() base.FinalResult {
					return base.FinalResult{Status: base.RunStatusFailed, Error: promptErr.Error(), ErrorField: "user_prompt"}
				}}
			} else {
				nr = n.Run(ctx)
			}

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
				var forwardAnswer bool
				var prefix string
				mu.Lock()
				for _, outMsgID := range outs {
					tpl := getOutputMessageInput(id2node[outMsgID])
					plan := buildTemplateBridgePlan(tpl, fromID, bus)
					plans[outMsgID] = plan
					if opt.OnAnswerDelta != nil && slug == "llm" && plan.shouldForward && selectedOutput() == outMsgID {
						if refs := templates.matches(tpl); len(refs) == 1 {
							prefix, _, forwardAnswer = strings.Cut(tpl, refs[0][0])
						}
					}
				}
				mu.Unlock()
				for ev := range evCh {
					if ev.Append == "" || ctx.Err() != nil {
						continue
					}
					if forwardAnswer && ev.OutputName == "answer" {
						opt.OnAnswerDelta(prefix + ev.Append)
						prefix = ""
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
							stream.sendMessageEvent(plan.prefix, []string{outMsgID, "output"})
						}
						if plan.shouldForward {
							mu.Lock()
							streamBridged[outMsgID] = true
							mu.Unlock()
							stream.sendMessageEvent(ev.Append, []string{outMsgID, "output"})
						}
					}
				}
			}(id, nr.Events)

			// The final node result owns the answer. Never promote a partial
			// stream to an output if the provider fails or closes early.
			res := nr.Final()
			<-bridgeDone
			if ctx.Err() != nil {
				return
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
						resolveEdge(to, true, false, &readyList)
						continue
					}

					for nodeID := range collectReachable(to) {
						if selectedReachable[nodeID] {
							continue
						}
						forcedSkip[nodeID] = true
					}
					resolveEdge(to, false, false, &readyList)
				}
				if !matchedDirectSuccessor && res.Status == base.RunStatusSuccess {
					res.Status = base.RunStatusFailed
					res.Error = fmt.Sprintf("matched_node_id %q is not a direct successor of node %s", matchedNodeID, id)
					results[id] = res
				}
			} else {
				for _, to := range outEdges[id] {
					resolveEdge(to, true, false, &readyList)
				}
			}

			for _, to := range attachmentEdges[id] {
				resolveEdge(to, res.Status == base.RunStatusSuccess, true, &readyList)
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
			stream.sendNodeFinishedEvent(id, slug, title, res, time.Since(startAt).Seconds())

			if res.Status != base.RunStatusSuccess {
				select {
				case errCh <- nodeFailure{err: fmt.Errorf("node %s failed: %s", id, res.Error), code: res.ErrorCode}:
				default:
				}
				if opt.CancelOnFirstError {
					cancel()
					return
				}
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

	// Join every writer before publishing the final status and closing SSE.
	// doneAll may close on the same node that reports the first error.
	wg.Wait()
	select {
	case failure := <-errCh:
		stream.sendWorkflowFinishedEvent(runID, workflowID, "failed", failure.err.Error(), failure.code, results, map[string]any{})
		stream.sendMessageEndEvent(nil)
		return RunResult{ByNode: results, Err: failure.err}
	default:
	}
	if ctx.Err() != nil {
		stream.sendWorkflowFinishedEvent(runID, workflowID, "canceled", ctx.Err().Error(), "", results, map[string]any{})
		stream.sendMessageEndEvent(nil)
		return RunResult{ByNode: results, Err: ctx.Err()}
	}

	fields, err := g.returnValues(results, skipped)
	if err != nil {
		stream.sendWorkflowFinishedEvent(runID, workflowID, "failed", err.Error(), "", results, map[string]any{})
		stream.sendMessageEndEvent(nil)
		return RunResult{ByNode: results, Err: err}
	}
	outFragments := assistantOutputFragments(g, results)
	outObj := map[string]any{}
	if opt.EmitOutputNodeEvents && len(fields) > 0 {
		outObj["fields"] = fields
	}
	if len(outFragments) > 0 {
		outObj["output"] = strings.Join(outFragments, "\n")
	}
	if len(outFragments) > 1 {
		outObj["outputs"] = outFragments
	}

	stream.sendWorkflowFinishedEvent(runID, workflowID, "succeeded", "", "", results, outObj)
	stream.sendMessageEndEvent(nil)

	return RunResult{ByNode: results, Fields: fields}
}
