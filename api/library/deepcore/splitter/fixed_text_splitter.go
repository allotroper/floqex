package splitter

import (
	"iter"
	"slices"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/model"
	"github.com/allotroper/floqex/api/library/deepcore/model_provider/base/tokenizers"
)

type EnhanceRecursiveCharacterTextSplitter struct {
	BaseTextSplitter
	Separators    []string
	maxTokenBytes int
}

type FixedRecursiveCharacterTextSplitter struct {
	EnhanceRecursiveCharacterTextSplitter
	FixedSeparator string
}

func FromEncoder(cls interface{}, embeddingModelEntity *model.Entity) TextSplitter {
	modelName := ""
	if embeddingModelEntity != nil {
		modelName = embeddingModelEntity.Model
	}

	lengthFunc := func(texts []string) []uint {
		lengths := make([]uint, len(texts))
		for i, text := range texts {
			lengths[i] = uint(tokenizers.GetNumTokensByModel(modelName, text))
		}
		return lengths
	}

	const maxTokenBytes = 128
	switch ts := cls.(type) {
	case FixedRecursiveCharacterTextSplitter:
		ts.maxTokenBytes = maxTokenBytes
		ts.LengthFunc = lengthFunc
		return &ts
	case EnhanceRecursiveCharacterTextSplitter:
		ts.maxTokenBytes = maxTokenBytes
		ts.LengthFunc = lengthFunc
		return &ts
	default:
		return nil
	}
}

// sectionSize only needs the exact size for sections that can fit. All
// tiktoken-go v0.7 vocabularies encode at most 128 bytes per token. Skip
// encoding a provably oversized section before recursing into it.
func (ets *EnhanceRecursiveCharacterTextSplitter) sectionSize(text string) int {
	if ets.maxTokenBytes > 0 && len(text) > ets.maxTokenBytes*ets.ChunkSize {
		return ets.ChunkSize + 1
	}
	return int(ets.LengthFunc([]string{text})[0])
}

func (ets *EnhanceRecursiveCharacterTextSplitter) SplitText(text string) []string {
	return slices.Collect(ets.SplitTextSeq(text))
}

func (ets *EnhanceRecursiveCharacterTextSplitter) SplitTextSeq(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		ets.splitText(text, ets.Separators, yield)
	}
}

func (ets *EnhanceRecursiveCharacterTextSplitter) splitText(text string, separators []string, yield func(string) bool) bool {
	separator := separators[len(separators)-1]
	var rest []string
	for i, s := range separators {
		if s == "" || strings.Contains(text, s) {
			separator, rest = s, separators[i+1:]
			break
		}
	}

	join := separator
	if ets.KeepSeparator {
		join = ""
	}
	window := chunkWindow{separator: join, separatorLen: int(ets.LengthFunc([]string{join})[0])}
	for s := range splitSeq(text, separator, ets.KeepSeparator) {
		size := ets.sectionSize(s)
		if size < ets.ChunkSize {
			if !window.add(&ets.BaseTextSplitter, s, size, yield) {
				return false
			}
			continue
		}

		// Finish the preceding run before recursively splitting a large section.
		if !window.emit(yield) {
			return false
		}
		window.parts, window.lengths, window.total = nil, nil, 0
		if len(rest) == 0 {
			if !yield(s) {
				return false
			}
		} else if !ets.splitText(s, rest, yield) {
			return false
		}
	}
	return window.emit(yield)
}

func (fts *FixedRecursiveCharacterTextSplitter) SplitText(text string) []string {
	return slices.Collect(fts.SplitTextSeq(text))
}

func (fts *FixedRecursiveCharacterTextSplitter) SplitTextSeq(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		chunks := strings.SplitSeq(text, fts.FixedSeparator)
		if fts.FixedSeparator == "" {
			chunks = slices.Values([]string{text})
		}
		for chunk := range chunks {
			// Keep each explicit section intact when it fits.
			if len(chunk) <= fts.ChunkSize || fts.sectionSize(chunk) <= fts.ChunkSize {
				if !yield(chunk) {
					return
				}
			} else if !fts.splitText(chunk, fts.Separators, yield) {
				return
			}
		}
	}
}
