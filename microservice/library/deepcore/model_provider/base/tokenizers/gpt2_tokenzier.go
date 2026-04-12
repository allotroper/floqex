package tokenizers

import (
	"strings"
	"sync"

	"github.com/allotroper/floqex/microservice/library/logger"
	"github.com/tiktoken-go/tokenizer"
)

const defaultCodecCacheKey = "__default__"

func GetNumTokens(text string) int {
	return len(GetEncodeByModel("", text))
}

func GetEncode(text string) []uint {
	return GetEncodeByModel("", text)
}

func GetNumTokensByModel(modelName string, text string) int {
	return len(GetEncodeByModel(modelName, text))
}

func GetEncodeByModel(modelName string, text string) []uint {
	tk := getCodecByModel(modelName)
	if tk == nil {
		return []uint{}
	}
	encode, _, _ := tk.Encode(text)
	return encode
}

var codecCache sync.Map

func getCodecByModel(modelName string) tokenizer.Codec {
	key := cacheKey(modelName)
	if v, ok := codecCache.Load(key); ok {
		if tk, ok2 := v.(tokenizer.Codec); ok2 {
			return tk
		}
	}

	tk := buildCodec(modelName)
	codecCache.Store(key, tk)
	return tk
}

func buildCodec(modelName string) tokenizer.Codec {
	for _, candidate := range modelCandidates(modelName) {
		tk, err := tokenizer.ForModel(tokenizer.Model(candidate))
		if err == nil {
			return tk
		}
	}

	enc := guessEncoding(modelName)
	tk, err := tokenizer.Get(enc)
	if err != nil {
		logger.ErrorString("GetEncode", "tokenizer.Get", err.Error())
		return nil
	}
	return tk
}

func cacheKey(modelName string) string {
	k := strings.ToLower(strings.TrimSpace(modelName))
	if k == "" {
		return defaultCodecCacheKey
	}
	return k
}

func modelCandidates(modelName string) []string {
	raw := strings.ToLower(strings.TrimSpace(modelName))
	if raw == "" {
		return nil
	}

	parts := strings.Split(raw, "/")
	last := ""
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.TrimSpace(parts[i]) != "" {
			last = strings.TrimSpace(parts[i])
			break
		}
	}

	candidates := []string{raw}
	if last != "" && last != raw {
		candidates = append(candidates, last)
	}
	return candidates
}

func guessEncoding(modelName string) tokenizer.Encoding {
	m := strings.ToLower(strings.TrimSpace(modelName))

	switch {
	case m == "":
		return tokenizer.Cl100kBase
	case strings.Contains(m, "o1") || strings.Contains(m, "gpt-4o"):
		return tokenizer.O200kBase
	case strings.Contains(m, "text-davinci-edit") || strings.Contains(m, "code-davinci-edit"):
		return tokenizer.P50kEdit
	case strings.Contains(m, "davinci") || strings.Contains(m, "cushman"):
		return tokenizer.P50kBase
	case strings.Contains(m, "deepseek"),
		strings.Contains(m, "qwen"),
		strings.Contains(m, "embedding"),
		strings.Contains(m, "bge"),
		strings.Contains(m, "m3e"),
		strings.Contains(m, "gte"),
		strings.Contains(m, "jina"):
		return tokenizer.Cl100kBase
	default:
		return tokenizer.Cl100kBase
	}
}
