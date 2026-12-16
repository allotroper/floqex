package splitter

import (
	"iter"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/document"
)

type BaseTextSplitter struct {
	ChunkSize         int
	ChunkOverlap      int
	LengthFunc        func([]string) []uint
	KeepSeparator     bool
	AddStartIndicator bool
}

type TextSplitter interface {
	SplitText(text string) []string
	SplitTextSeq(text string) iter.Seq[string]
}

func NewTextSplitter(chunkSize int, chunkOverlap int, lengthFunc func([]string) []uint, keepSeparator bool, addStartIndicator bool) TextSplitter {
	return &BaseTextSplitter{
		ChunkSize:         chunkSize,
		ChunkOverlap:      chunkOverlap,
		LengthFunc:        lengthFunc,
		KeepSeparator:     keepSeparator,
		AddStartIndicator: addStartIndicator,
	}
}

func (ts *BaseTextSplitter) SplitText(text string) []string {
	return slices.Collect(ts.SplitTextSeq(text))
}

func (ts *BaseTextSplitter) SplitTextSeq(text string) iter.Seq[string] {
	return splitSeq(text, "", ts.KeepSeparator)
}

func splitSeq(text, separator string, keep bool) iter.Seq[string] {
	if keep && separator != "" {
		return slices.Values(SplitTextWithRegex(text, regexp.QuoteMeta(separator), true))
	}
	return func(yield func(string) bool) {
		for part := range strings.SplitSeq(text, separator) {
			if part != "" && part != "\n" && !yield(part) {
				return
			}
		}
	}
}

// Keep only the current chunk and the token counts needed for overlap.
type chunkWindow struct {
	parts        []string
	lengths      []int
	total        int
	separator    string
	separatorLen int
}

func (w *chunkWindow) emit(yield func(string) bool) bool {
	text := strings.TrimSpace(strings.Join(w.parts, w.separator))
	return text == "" || yield(text)
}

func (w *chunkWindow) add(ts *BaseTextSplitter, part string, size int, yield func(string) bool) bool {
	if len(w.parts) > 0 && w.total+size+w.separatorLen > ts.ChunkSize {
		if !w.emit(yield) {
			return false
		}
		for len(w.parts) > 0 && (w.total > ts.ChunkOverlap || w.total > 0 && w.total+size+w.separatorLen > ts.ChunkSize) {
			w.total -= w.lengths[0]
			if len(w.parts) > 1 {
				w.total -= w.separatorLen
			}
			w.parts, w.lengths = w.parts[1:], w.lengths[1:]
		}
	}
	if len(w.parts) > 0 {
		w.total += w.separatorLen
	}
	w.parts = append(w.parts, part)
	w.lengths = append(w.lengths, size)
	w.total += size
	return true
}

func SplitTextWithRegex(text string, separator string, keepSeparator bool) []string {
	var splits []string

	if separator != "" {
		if keepSeparator {
			// The parentheses in the pattern keep the delimiters in the result.
			re := regexp.MustCompile(separator)
			_splits := re.Split(text, -1)
			for i := 1; i < len(_splits); i += 2 {
				if i < len(_splits) {
					splits = append(splits, _splits[i-1]+_splits[i])
				}
			}
			if len(_splits)%2 != 0 {
				splits = append(splits, _splits[len(_splits)-1])
			}
		} else {
			splits = regexp.MustCompile(separator).Split(text, -1)
		}
	} else {
		splits = strings.Split(text, "")
	}

	// Filter out empty strings and newlines
	var filtered []string
	for _, s := range splits {
		if s != "" && s != "\n" {
			filtered = append(filtered, s)
		}
	}

	return filtered
}

func CreateDocuments(ts TextSplitter, texts []string, metadatas []document.MetaData) []document.Document {
	if metadatas == nil {
		metadatas = make([]document.MetaData, len(texts))
		for i := range metadatas {
			metadatas[i] = document.MetaData{}
		}
	}

	documents := []document.Document{}
	v := reflect.ValueOf(ts)
	addStartIndicator := v.Elem().FieldByName("AddStartIndicator").Bool()

	for i, text := range texts {
		index := -1
		for _, chunk := range ts.SplitText(text) {
			metadata := metadatas[i]

			if addStartIndicator {
				index = strings.Index(text[index+1:], chunk)
				if index != -1 {
					metadata.StartIndex = index + (index + 1) // Adjust for the offset
				}
			}
			newDoc := document.Document{PageContent: chunk, MetaData: metadata}
			documents = append(documents, newDoc)
		}
	}
	return documents
}

func SplitDocuments(ts TextSplitter, documents []document.Document) []document.Document {
	texts := []string{}
	metadatas := []document.MetaData{}

	for _, doc := range documents {
		texts = append(texts, doc.PageContent)
		metadatas = append(metadatas, doc.MetaData)
	}

	return CreateDocuments(ts, texts, metadatas)
}
