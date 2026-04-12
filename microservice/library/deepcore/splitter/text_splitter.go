package splitter

import (
	"fmt"
	"github.com/spf13/cast"
	"reflect"
	"regexp"
	"strings"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/logger"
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
	return SplitTextWithRegex(text, "", ts.KeepSeparator)
}

func (ts *BaseTextSplitter) joinDocs(docs []string, separator string) *string {
	text := strings.Join(docs, separator)
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return &text
}

func (ts *BaseTextSplitter) mergeSplits(splits []string, separator string, lengths []int) []string {
	separatorLen := ts.LengthFunc([]string{separator})[0]

	docs := []string{}
	currentDoc := []string{}
	total := 0
	for index, d := range splits {
		_len := lengths[index]
		if total+_len+(func() int {
			if len(currentDoc) > 0 {
				return cast.ToInt(separatorLen)
			}
			return 0
		}()) > ts.ChunkSize {
			if total > ts.ChunkSize {
				logger.ErrorString("TextSplitter", "Error", fmt.Sprintf("Created a chunk of size %d, which is longer than the specified %d", total, ts.ChunkSize))
			}
			if len(currentDoc) > 0 {
				if doc := ts.joinDocs(currentDoc, separator); doc != nil {
					docs = append(docs, *doc)
				}
				for total > ts.ChunkOverlap || (total+_len+(func() int {
					if len(currentDoc) > 0 {
						return cast.ToInt(separatorLen)
					}
					return 0
				}()) > ts.ChunkSize && total > 0) {
					total -= cast.ToInt(ts.LengthFunc([]string{currentDoc[0]})[0]) + func() int {
						if len(currentDoc) > 1 {
							return cast.ToInt(separatorLen)
						}
						return 0
					}()
					currentDoc = currentDoc[1:]
				}
			}
		}
		currentDoc = append(currentDoc, d)
		total += _len + func() int {
			if len(currentDoc) > 1 {
				return cast.ToInt(separatorLen)
			}
			return 0
		}()
	}
	if doc := ts.joinDocs(currentDoc, separator); doc != nil {
		docs = append(docs, *doc)
	}
	return docs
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
