package utils

import (
	"sort"

	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/spf13/cast"
	"github.com/weaviate/weaviate/entities/models"
)

func SimplifyResult(data map[string]models.JSONObject, knowledgeBaseName string, field string) []map[string]interface{} {
	get := data["Get"].(map[string]interface{})
	texts := get[knowledgeBaseName].([]interface{})

	simplifiedTexts := make([]map[string]interface{}, len(texts))

	for i, text := range texts {
		textMap := text.(map[string]interface{})
		additional := textMap["_additional"].(map[string]interface{})
		certainty := additional["certainty"].(float64)
		distance := additional["distance"].(float64)
		content := textMap[field].(string)
		name := textMap["name"].(string)

		simplifiedText := map[string]interface{}{
			"certainty": certainty,
			"distance":  distance,
			"content":   content,
			"name":      name,
		}
		simplifiedTexts[i] = simplifiedText
	}

	return simplifiedTexts
}

func ExtractResultsContent(data map[string]models.JSONObject, knowledgeBaseName string, field string) []string {
	get := data["Get"].(map[string]interface{})
	texts := get[knowledgeBaseName].([]interface{})
	extracts := make([]string, len(texts))

	for _, text := range texts {
		extracts = append(extracts, text.(map[string]interface{})[field].(string))
	}

	return extracts
}

func TopKFromArgs(args map[string]interface{}, def int) int {
	if args == nil {
		return def
	}
	if v, ok := args["top_k"].(int); ok && v > 0 {
		return v
	}
	if v, ok := args["topK"].(int); ok && v > 0 {
		return v
	}
	return def
}

func MinScoreFromArgs(args map[string]interface{}) float32 {
	if args == nil {
		return 0
	}
	st, ok := args["score_threshold"].(*float64)
	if !ok || st == nil {
		return 0
	}
	return cast.ToFloat32(*st)
}

func RRFKFromArgs(args map[string]interface{}) float64 {
	if args == nil {
		return 60
	}
	if v, ok := args["rrf_k"].(int); ok && v > 0 {
		return float64(v)
	}
	if v, ok := args["rrf_k"].(float64); ok && v > 0 {
		return v
	}
	return 60
}

func CandidateTopKFromArgs(args map[string]interface{}, topK int) int {
	if args != nil {
		if v, ok := args["candidate_top_k"].(int); ok && v > 0 {
			return v
		}
	}
	if topK <= 0 {
		return 8
	}
	candidate := topK * 4
	if candidate < 8 {
		return 8
	}
	return candidate
}

// AlphaFromArgs reads hybrid vector weight ratio (0..1), i.e. share of vector channel vs keyword.
func AlphaFromArgs(args map[string]interface{}) float64 {
	if args == nil {
		return 0.5
	}
	if a, ok := args["alpha"].(float32); ok {
		return float64(a)
	}
	if a, ok := args["alpha"].(float64); ok {
		return a
	}
	return 0.5
}

// HybridLinearFusionFromArgs is true when hybrid search should fuse with weighted scores instead of RRF.
func HybridLinearFusionFromArgs(args map[string]interface{}) bool {
	if args == nil {
		return false
	}
	if b, ok := args["hybrid_linear_fusion"].(bool); ok {
		return b
	}
	return false
}

func normalizedScores(docs []document.Document) map[string]float64 {
	n := len(docs)
	if n == 0 {
		return map[string]float64{}
	}
	allScored := true
	for _, d := range docs {
		if d.MetaData.Score == nil {
			allScored = false
			break
		}
	}
	out := make(map[string]float64, n)
	if allScored {
		raw := make([]float64, n)
		for i, d := range docs {
			raw[i] = float64(*d.MetaData.Score)
		}
		minR, maxR := raw[0], raw[0]
		for _, r := range raw {
			if r < minR {
				minR = r
			}
			if r > maxR {
				maxR = r
			}
		}
		delta := maxR - minR
		for i, d := range docs {
			key := DocMergeKey(d)
			var norm float64
			if delta < 1e-12 {
				norm = 0.5
			} else {
				norm = (raw[i] - minR) / delta
			}
			out[key] = norm
		}
		return out
	}
	for i, d := range docs {
		key := DocMergeKey(d)
		var norm float64
		if n == 1 {
			norm = 1
		} else {
			norm = 1.0 - float64(i)/float64(n-1)
		}
		out[key] = norm
	}
	return out
}

func docByKey(vectorDocs, bm25Docs []document.Document, key string) document.Document {
	for _, d := range vectorDocs {
		if DocMergeKey(d) == key {
			return d
		}
	}
	for _, d := range bm25Docs {
		if DocMergeKey(d) == key {
			return d
		}
	}
	return document.Document{}
}

// FuseByWeightedLinear min-max normalizes each channel, then fuses with combined = α·Nv + (1-α)·Nk,
// or a single-channel score when the doc appears in only one list.
func FuseByWeightedLinear(vectorDocs []document.Document, bm25Docs []document.Document, alpha float64, minScore float32) []document.Document {
	if alpha < 0 {
		alpha = 0
	}
	if alpha > 1 {
		alpha = 1
	}
	vMap := normalizedScores(vectorDocs)
	kMap := normalizedScores(bm25Docs)
	allKeys := make(map[string]struct{}, len(vMap)+len(kMap))
	for k := range vMap {
		allKeys[k] = struct{}{}
	}
	for k := range kMap {
		allKeys[k] = struct{}{}
	}
	type fusedItem struct {
		doc   document.Document
		score float64
	}
	fused := make([]fusedItem, 0, len(allKeys))
	for k := range allKeys {
		vn, vOk := vMap[k]
		kn, kOk := kMap[k]
		var comb float64
		switch {
		case vOk && kOk:
			comb = alpha*vn + (1-alpha)*kn
		case vOk:
			comb = vn
		default:
			comb = kn
		}
		if minScore > 0 && float32(comb) < minScore {
			continue
		}
		doc := docByKey(vectorDocs, bm25Docs, k)
		s32 := float32(comb)
		doc.MetaData.Score = &s32
		fused = append(fused, fusedItem{doc: doc, score: comb})
	}
	sort.Slice(fused, func(i, j int) bool {
		return fused[i].score > fused[j].score
	})
	out := make([]document.Document, len(fused))
	for i := range fused {
		out[i] = fused[i].doc
	}
	return out
}

func DocMergeKey(doc document.Document) string {
	if doc.MetaData.DocumentId != "" {
		return "id:" + doc.MetaData.DocumentId
	}
	if doc.MetaData.DocumentHash != "" {
		return "hash:" + doc.MetaData.DocumentHash
	}
	return "content:" + doc.PageContent
}

func FuseByRRF(vectorDocs []document.Document, bm25Docs []document.Document, rrfK float64, minScore float32) []document.Document {
	type fusedItem struct {
		doc   document.Document
		score float64
	}
	fusedMap := map[string]*fusedItem{}

	merge := func(docs []document.Document) {
		for i, doc := range docs {
			rank := float64(i + 1)
			key := DocMergeKey(doc)
			item, ok := fusedMap[key]
			if !ok {
				docCopy := doc
				item = &fusedItem{doc: docCopy}
				fusedMap[key] = item
			}
			item.score += 1.0 / (rrfK + rank)
		}
	}
	merge(vectorDocs)
	merge(bm25Docs)

	fusedDocs := make([]document.Document, 0, len(fusedMap))
	for _, item := range fusedMap {
		if minScore > 0 && item.score < float64(minScore) {
			continue
		}
		doc := item.doc
		score := float32(item.score)
		doc.MetaData.Score = &score
		fusedDocs = append(fusedDocs, doc)
	}

	sort.Slice(fusedDocs, func(i, j int) bool {
		if fusedDocs[i].MetaData.Score == nil || fusedDocs[j].MetaData.Score == nil {
			return false
		}
		return *fusedDocs[i].MetaData.Score > *fusedDocs[j].MetaData.Score
	})
	return fusedDocs
}
