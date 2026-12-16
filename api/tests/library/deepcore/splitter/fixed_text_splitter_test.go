package splitter_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/splitter"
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

func TestPreviewStopsEarly(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  string
		fixed bool
	}{
		{"manual", strings.Repeat("abc|", 50000) + strings.Repeat("x", 100), true},
		{"automatic", strings.Repeat("x ", 100000), false},
		{"recursive", strings.Repeat("x", 200000) + "\nend", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			measured := 0
			engine := splitter.EnhanceRecursiveCharacterTextSplitter{
				BaseTextSplitter: splitter.BaseTextSplitter{ChunkSize: 50, ChunkOverlap: 49, LengthFunc: func(parts []string) []uint {
					measured += len(parts)
					// Short explicit sections require no tokenization until
					// the sentinel at the very end of the manual input.
					if tc.fixed || measured > 80 {
						t.Fatal("splitter measured text beyond the preview")
					}
					sizes := make([]uint, len(parts))
					for i, part := range parts {
						sizes[i] = uint(len(part))
					}
					return sizes
				}},
				Separators: []string{"\n", " ", ""},
			}
			var ts splitter.TextSplitter = &engine
			if tc.fixed {
				ts = &splitter.FixedRecursiveCharacterTextSplitter{EnhanceRecursiveCharacterTextSplitter: engine, FixedSeparator: "|"}
			}
			n := 0
			for range ts.SplitTextSeq(tc.data) {
				n++
				if n == 11 {
					break
				}
			}
			if n != 11 {
				t.Fatalf("got %d chunks", n)
			}
		})
	}
}
