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
	"github.com/allotroper/floqex/api/app/models/core_provider"
	"github.com/allotroper/floqex/api/app/models/core_provider_model"
	inferencePb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	datasetSvc "github.com/allotroper/floqex/api/app/services/dataset"
	"github.com/allotroper/floqex/api/library/database"
	modelbase "github.com/allotroper/floqex/api/library/deepcore/model_provider/base"
	"github.com/allotroper/floqex/api/library/deepcore/store"
	"github.com/allotroper/floqex/api/library/grpc"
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

type summaryModelRuntime struct {
	ProviderName string
	Host         string
	SecretKey    string
	ModelName    string
	ModelConfigs string
}

func buildSummaryModelRuntime(workspaceID string, modelCfg SummaryModelConfig) (summaryModelRuntime, error) {
	providerID := strings.TrimSpace(modelCfg.ProviderID)
	modelID := strings.TrimSpace(modelCfg.ModelID)
	if providerID == "" || modelID == "" {
		return summaryModelRuntime{}, fmt.Errorf("summary_model (provider_id/model_id) is required when short-term compression is triggered")
	}

	cp := core_provider.GetMulti(map[string]interface{}{
		"id":           providerID,
		"workspace_id": workspaceID,
	})
	if cp.ID == "" || !cp.IsAvailable {
		return summaryModelRuntime{}, fmt.Errorf("summary provider not found or unavailable")
	}
	pm := core_provider_model.Get(modelID)
	if pm.ID == "" || !pm.IsAvailable || pm.ProviderId != cp.ID {
		return summaryModelRuntime{}, fmt.Errorf("summary model not found, unavailable, or provider mismatch")
	}

	host := fmt.Sprint(cp.SecretConfigData["host"])
	secretKey := ""
	if len(cp.SecretConfig) > 0 {
		var secretCfg map[string]any
		if err := json.Unmarshal(cp.SecretConfig, &secretCfg); err == nil {
			secretKey = fmt.Sprint(secretCfg["secret_key"])
		}
	}
	if strings.TrimSpace(secretKey) == "" {
		return summaryModelRuntime{}, fmt.Errorf("summary provider secret_key is empty")
	}

	modelConfigs := string(pm.Configs)
	if strings.TrimSpace(modelConfigs) == "" || modelConfigs == "null" {
		if data, err := json.Marshal(pm.ConfigsData); err == nil {
			modelConfigs = string(data)
		}
	}
	temperature := modelCfg.Temperature
	if temperature <= 0 || temperature > 1 {
		temperature = 0.2
	}
	modelConfigs = modelbase.MergeModelConfigs(
		modelConfigs, temperature, modelCfg.MaxTokens, modelCfg.TopP, modelCfg.EnableThinking,
	)
	return summaryModelRuntime{
		ProviderName: cp.ProviderName,
		Host:         host,
		SecretKey:    secretKey,
		ModelName:    pm.ModelName,
		ModelConfigs: modelConfigs,
	}, nil
}

func invokeSummaryModel(ctx context.Context, rt summaryModelRuntime, systemPrompt, userPrompt string) (string, error) {
	client := inferencePb.NewInferenceServiceClient(grpc.Connection)
	resp, err := client.ChatGenerateWorker(ctx, &inferencePb.ChatGenerateWorkerRequest{
		Provider:     rt.ProviderName,
		Host:         rt.Host,
		SecretKey:    rt.SecretKey,
		Model:        rt.ModelName,
		SystemPrompt: systemPrompt,
		UserPrompt:   userPrompt,
		ModelConfigs: rt.ModelConfigs,
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.GetError()) != "" {
		return "", errors.New(resp.GetError())
	}
	answer := strings.TrimSpace(resp.GetAnswer())
	if answer == "" {
		return "", fmt.Errorf("summary model returned empty content")
	}
	return answer, nil
}

func simplifyRoundContentByModel(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, now time.Time, content string) (string, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return "", fmt.Errorf("content is empty")
	}
	rt, err := buildSummaryModelRuntime(workspaceID, modelCfg)
	if err != nil {
		return "", err
	}
	prompt := buildRoundSimplifyPrompt(now, content)
	return invokeSummaryModel(ctx, rt, prompt.System, prompt.User)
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
	rt, err := buildSummaryModelRuntime(workspaceID, modelCfg)
	if err != nil {
		return "", err
	}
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
	return invokeSummaryModel(ctx, rt, prompt.System, prompt.User)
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
	return false, fmt.Errorf("long_term worthiness: expected JSON like {\"keep\":true}, got: %s", truncateForErr(s, 200))
}

func truncateForErr(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func judgeLongTermWorthiness(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, content string) (bool, error) {
	rt, err := buildSummaryModelRuntime(workspaceID, modelCfg)
	if err != nil {
		return false, err
	}
	p := buildLongTermWorthinessPrompt(content)
	out, err := invokeSummaryModel(ctx, rt, p.System, p.User)
	if err != nil {
		return false, err
	}
	return parseLongTermKeepDecision(out)
}

func extractLongTermFacts(ctx context.Context, workspaceID string, modelCfg SummaryModelConfig, content string) (string, error) {
	rt, err := buildSummaryModelRuntime(workspaceID, modelCfg)
	if err != nil {
		return "", err
	}
	p := buildLongTermFactsPrompt(content)
	out, err := invokeSummaryModel(ctx, rt, p.System, p.User)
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
