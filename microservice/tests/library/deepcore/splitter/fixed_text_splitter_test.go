package splitter_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/allotroper/floqex/microservice/library/deepcore/splitter"
)

func TestConvertedTableSplit(t *testing.T) {
	var rows []string
	for i := 0; i < 40; i++ {
		rows = append(rows, fmt.Sprintf("| KT%03d | 672890 |", i))
	}
	table := strings.Join(rows, "\n")
	engine := splitter.EnhanceRecursiveCharacterTextSplitter{
		BaseTextSplitter: splitter.BaseTextSplitter{ChunkSize: 50, ChunkOverlap: 0},
		Separators:       []string{"\n\n", "\n", "。", ". ", " ", ""},
	}
	for _, tc := range []struct {
		name string
		cfg  any
	}{
		{"manual", splitter.FixedRecursiveCharacterTextSplitter{EnhanceRecursiveCharacterTextSplitter: engine, FixedSeparator: "\n\n"}},
		{"automatic", engine},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := splitter.FromEncoder(tc.cfg, nil).SplitText(table)
			if len(parts) < 2 || len(parts) > len(rows) || strings.Join(parts, "\n") != table {
				t.Fatalf("expected all %d rows once, in order; got %d chunks", len(rows), len(parts))
			}
		})
	}
}
