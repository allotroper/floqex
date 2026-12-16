package splitter

import (
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base/tokenizers"
	"github.com/spf13/cast"
	"regexp"
	"strings"
)

type EnhanceRecursiveCharacterTextSplitter struct {
	BaseTextSplitter
	Separators []string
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
		if len(texts) == 0 {
			return []uint{}
		}

		/*if embeddingModelEntity != nil {
			return []uint{uint(len(texts[0]))}
		}*/

		lengths := make([]uint, len(texts))
		for i, text := range texts {
			lengths[i] = cast.ToUint(tokenizers.GetNumTokensByModel(modelName, text))
		}
		return lengths
	}

	switch cls.(type) {
	case FixedRecursiveCharacterTextSplitter:
		ts := cls.(FixedRecursiveCharacterTextSplitter)
		ts.LengthFunc = lengthFunc
		return &ts
	case EnhanceRecursiveCharacterTextSplitter:
		ts := cls.(EnhanceRecursiveCharacterTextSplitter)
		ts.LengthFunc = lengthFunc
		return &ts
	default:
		return nil
	}
}

func (ets *EnhanceRecursiveCharacterTextSplitter) SplitText(text string) []string {
	return ets.splitText(text, ets.Separators)
}

func (ets *EnhanceRecursiveCharacterTextSplitter) splitText(text string, separators []string) []string {
	finalChunks := []string{}
	separator := separators[len(separators)-1]
	newSeparators := []string{}

	for i, _s := range separators {
		if _s == "" {
			separator = _s
			break
		}
		if strings.Contains(text, _s) {
			separator = _s
			newSeparators = separators[i+1:]
			break
		}
	}

	splits := SplitTextWithRegex(text, regexp.QuoteMeta(separator), ets.KeepSeparator)
	goodSplits := []string{}
	goodSplitsLengths := []int{} // Cache the lengths of the splits
	sep := ""
	if !ets.KeepSeparator {
		sep = separator
	}
	sLens := ets.LengthFunc(splits)

	for i, s := range splits {
		sLen := sLens[i]
		if cast.ToInt(sLen) < ets.ChunkSize {
			goodSplits = append(goodSplits, s)
			goodSplitsLengths = append(goodSplitsLengths, cast.ToInt(sLen))
		} else {
			if len(goodSplits) > 0 {
				mergedText := ets.mergeSplits(goodSplits, sep, goodSplitsLengths)
				finalChunks = append(finalChunks, mergedText...)
				goodSplits = []string{}
				goodSplitsLengths = []int{}
			}
			if len(newSeparators) == 0 {
				finalChunks = append(finalChunks, s)
			} else {
				otherInfo := ets.splitText(s, newSeparators)
				finalChunks = append(finalChunks, otherInfo...)
			}
		}
	}

	if len(goodSplits) > 0 {
		mergedText := ets.BaseTextSplitter.mergeSplits(goodSplits, sep, goodSplitsLengths)
		finalChunks = append(finalChunks, mergedText...)
	}

	return finalChunks
}

func (fts *FixedRecursiveCharacterTextSplitter) SplitText(text string) []string {
	var chunks []string
	if fts.FixedSeparator != "" {
		chunks = strings.Split(text, fts.FixedSeparator)
	} else {
		chunks = []string{text}
	}

	// Keep each explicit section intact when it fits. For long sections, use
	// the same token counting, overlap and recursive fallback as automatic mode.
	var finalChunks []string
	for _, chunk := range chunks {
		if len(chunk) <= fts.ChunkSize || int(fts.LengthFunc([]string{chunk})[0]) <= fts.ChunkSize {
			finalChunks = append(finalChunks, chunk)
			continue
		}
		finalChunks = append(finalChunks, fts.EnhanceRecursiveCharacterTextSplitter.SplitText(chunk)...)
	}
	return finalChunks
}
