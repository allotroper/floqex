package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/app/models/core_memory_segment"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	providerSvc "github.com/allotroper/floqex/api/app/services/provider"
	"github.com/allotroper/floqex/api/library/database"
	"github.com/allotroper/floqex/api/library/deepcore/store"
)

func simplifyRoundContent(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return ""
	}
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	skipWords := []string{"你好", "您好", "hi", "hello", "谢谢", "thanks"}
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		skip := false
		for _, w := range skipWords {
			if low == w || low == w+"!" || low == w+"。" || low == w+"！" {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return content
	}
	joined := strings.Join(out, "\n")
	if utf8.RuneCountInString(joined) > 500 {
		rs := []rune(joined)
		return string(rs[:500])
	}
	return joined
}

func invokeSummaryModel(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, systemPrompt, userPrompt string) (string, error) {
	params := modelCfg.Params
	if params.Temperature == nil {
		params.Temperature = new(float32(0.2))
	}
	req, err := providerSvc.NewChatRequest(ctx, workspaceID, modelCfg.ProviderID, modelCfg.ModelID, params)
	if err != nil {
		return "", err
	}
	req.SystemPrompt = systemPrompt
	req.UserPrompt = userPrompt
	resp, err := providerSvc.GenerateChat(ctx, req)
	if err != nil {
		return "", err
	}
	answer := strings.TrimSpace(resp.GetAnswer())
	if answer == "" {
		return "", errors.New("summary model returned empty content")
	}
	return answer, nil
}

func simplifyRoundContentByModel(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, now time.Time, content string) (string, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("content is empty")
	}
	prompt := buildRoundSimplifyPrompt(now, content)
	return invokeSummaryModel(ctx, workspaceID, modelCfg, prompt.System, prompt.User)
}

func buildDateRangeFromSegments(segs []core_memory_segment.CoreMemorySegment) string {
	if len(segs) == 0 {
		return time.Now().Format("2006-01-02")
	}
	first := strings.TrimSpace(segs[0].MemoryDate)
	last := first
	for _, s := range segs {
		d := strings.TrimSpace(s.MemoryDate)
		if d == "" {
			continue
		}
		if first == "" || d < first {
			first = d
		}
		if last == "" || d > last {
			last = d
		}
	}
	if first == "" && last == "" {
		return time.Now().Format("2006-01-02")
	}
	if first == last || last == "" {
		return first
	}
	return first + " ~ " + last
}

func cleanupSummarySegment(ctx context.Context, summarySegID string, summaryNodeID *string, ds store.Dataset) error {
	var firstErr error
	if nodeID := derefString(summaryNodeID); nodeID != "" {
		if err := datasetSvc.DeleteSegmentNodes(ctx, ds, []string{nodeID}); err != nil {
			firstErr = err
		}
	}
	if err := database.DB.WithContext(ctx).
		Where("id = ?", strings.TrimSpace(summarySegID)).
		Delete(&core_memory_segment.CoreMemorySegment{}).Error; err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func summarizeByModel(ctx context.Context, workspaceID, sessionID string, modelCfg SummaryModelConfig, segs []core_memory_segment.CoreMemorySegment) (string, error) {
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].Position < segs[j].Position })
	items := make([]string, 0, len(segs))
	for _, s := range segs {
		t := strings.TrimSpace(s.Content)
		if t == "" {
			continue
		}
		items = append(items, fmt.Sprintf("%d. %s", s.Position, t))
	}
	if len(items) == 0 {
		return "", fmt.Errorf("no valid content to summarize")
	}
	prompt := buildSummaryPrompt(sessionID, segs, items)
	return invokeSummaryModel(ctx, workspaceID, modelCfg, prompt.System, prompt.User)
}

func shouldCompressShortTerm(now time.Time, segs []core_memory_segment.CoreMemorySegment, roundTh, tokenTh, hourTh int) bool {
	if len(segs) == 0 {
		return false
	}
	if roundTh > 0 && len(segs) >= roundTh {
		return true
	}
	if tokenTh > 0 {
		sum := 0
		for _, s := range segs {
			sum += s.Tokens
		}
		if sum >= tokenTh {
			return true
		}
	}
	if hourTh > 0 && segs[0].CreatedAt != nil {
		return now.Sub(*segs[0].CreatedAt) >= time.Duration(hourTh)*time.Hour
	}
	return false
}

func parseLongTermKeepDecision(answer string) (bool, error) {
	s := strings.TrimSpace(answer)
	var v struct {
		Keep bool `json:"keep"`
	}
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		return v.Keep, nil
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(s[start:end+1]), &v); err == nil {
			return v.Keep, nil
		}
	}
	return false, errors.New("long_term worthiness: expected JSON containing a keep decision")
}

func judgeLongTermWorthiness(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, content string) (bool, error) {
	p := buildLongTermWorthinessPrompt(content)
	out, err := invokeSummaryModel(ctx, workspaceID, modelCfg, p.System, p.User)
	if err != nil {
		return false, err
	}
	return parseLongTermKeepDecision(out)
}

func extractLongTermFacts(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, content string) (string, error) {
	p := buildLongTermFactsPrompt(content)
	out, err := invokeSummaryModel(ctx, workspaceID, modelCfg, p.System, p.User)
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if out == "" || out == "无" || strings.EqualFold(out, "none") || strings.EqualFold(out, "n/a") {
		return "", nil
	}
	return out, nil
}

func uniqueNodeIDsFromSegments(segs []core_memory_segment.CoreMemorySegment) []string {
	seen := make(map[string]struct{}, len(segs))
	ids := make([]string, 0, len(segs))
	for _, s := range segs {
		id := derefString(s.IndexNodeId)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}
