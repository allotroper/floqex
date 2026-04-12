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
		if regexp.MustCompile(_s).FindString(text) != "" {
			separator = _s
			newSeparators = separators[i+1:]
			break
		}
	}

	splits := SplitTextWithRegex(text, separator, ets.KeepSeparator)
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

	var finalChunks []string
	for _, chunk := range chunks {
		chunkLength := len(chunk)
		if chunkLength > fts.ChunkSize {
			finalChunks = append(finalChunks, fts.recursiveSplitText(chunk)...)
		} else {
			finalChunks = append(finalChunks, chunk)
		}
	}
	return finalChunks
}

func (fts *FixedRecursiveCharacterTextSplitter) recursiveSplitText(text string) []string {
	var finalChunks []string
	separator := fts.Separators[len(fts.Separators)-1]
	var newSeparators []string
	// Determine the appropriate separator
	for i, s := range fts.Separators {
		if s == "" {
			separator = s
			break
		}
		if strings.Contains(text, s) {
			separator = s
			newSeparators = fts.Separators[i+1:]
			break
		}
	}

	// Split the text based on the determined separator
	var splits []string
	if separator == " " {
		splits = strings.Fields(text)
	} else if separator != "" {
		splits = strings.Split(text, separator)
	} else {
		splits = strings.Split(text, "")
	}

	// Remove empty splits
	var goodSplits []string
	var goodSplitsLengths []int
	for _, s := range splits {
		if s != "" && s != "\n" {
			goodSplits = append(goodSplits, s)
			goodSplitsLengths = append(goodSplitsLengths, len(s))
		}
	}

	_separator := ""
	if fts.KeepSeparator {
		_separator = separator
	}

	for i, s := range goodSplits {
		sLen := goodSplitsLengths[i]
		if _separator != "" {
			if sLen < fts.ChunkSize {
				finalChunks = append(finalChunks, s)
			} else {
				if len(finalChunks) > 0 {
					mergedText := fts.mergeSplits(finalChunks, _separator, goodSplitsLengths)
					finalChunks = append(finalChunks, mergedText...)
				}
				if len(newSeparators) == 0 {
					finalChunks = append(finalChunks, s)
				} else {
					otherInfo := fts.recursiveSplitText(s)
					finalChunks = append(finalChunks, otherInfo...)
				}
			}
		} else {
			currentPart := ""
			currentLength := 0
			overlapPart := ""
			overlapPartLength := 0

			for _, s := range splits {
				sLen := len(s)
				if currentLength+sLen <= fts.ChunkSize-fts.ChunkOverlap {
					currentPart += s
					currentLength += sLen
				} else if currentLength+sLen <= fts.ChunkSize {
					currentPart += s
					currentLength += sLen
					overlapPart += s
					overlapPartLength += sLen
				} else {
					finalChunks = append(finalChunks, currentPart)
					currentPart = overlapPart + s
					currentLength = sLen + overlapPartLength
					overlapPart = ""
					overlapPartLength = 0
				}
			}
			if currentPart != "" {
				finalChunks = append(finalChunks, currentPart)
			}
		}
	}

	return finalChunks
}
