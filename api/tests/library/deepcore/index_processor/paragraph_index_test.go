package index_processor_test

import (
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/document"
	"github.com/allotroper/floqex/api/library/deepcore/index_processor"
	"github.com/allotroper/floqex/api/library/deepcore/knowledge"
	"github.com/allotroper/floqex/api/library/deepcore/model"
)

func TestPreviewSegments(t *testing.T) {
	manual := knowledge.ProcessRule{Mode: knowledge.ModeManual, Rules: knowledge.Rules{
		Segmentation: knowledge.Segmentation{Separator: `\n\n`, MaxTokens: 50, ChunkOverlap: 49},
	}}
	automatic := knowledge.ProcessRule{Mode: knowledge.ModeAutomatic, Rules: knowledge.AutomaticRules()}
	for _, tc := range []struct {
		name string
		rule knowledge.ProcessRule
		text string
		want int
	}{
		{"empty-sections", manual, strings.Repeat("\n\n   \n\n---\n\n### 订单\n\n", 15), 11},
		{"high-overlap", manual, strings.Repeat("中文分段文本", 24), 11},
		{"recursive", manual, strings.Repeat("标题\n\n| 订单编号 | 672890 |\n"+strings.Repeat("随访。", 60)+"\n\n", 3), 11},
		{"automatic", automatic, strings.Repeat("本月的订单 672890 已发货。\n", 650), 11},
		{"short", manual, "# 订单\n\n### 672890", 2},
		{"only-symbols", manual, "##\n\n---\n\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := document.Document{PageContent: tc.text, MetaData: document.MetaData{Source: "sample.md"}}
			all, err := new(index_processor.ParagraphIndex).Transform([]document.Document{doc}, tc.rule, (*model.Entity)(nil))
			if err != nil {
				t.Fatal(err)
			}
			got, err := index_processor.Preview(doc, tc.rule, nil, 11)
			if err != nil || len(got) != tc.want || len(got) != min(11, len(all)) {
				t.Fatalf("got %d preview chunks, %d total, err %v", len(got), len(all), err)
			}
			for i, chunk := range got {
				if chunk.PageContent != all[i].PageContent || chunk.MetaData.DocumentHash != all[i].MetaData.DocumentHash ||
					chunk.MetaData.Source != doc.MetaData.Source || chunk.MetaData.DocumentId == "" {
					t.Fatalf("chunk %d differs from indexed prefix", i)
				}
			}
		})
	}
	if _, err := index_processor.Preview(document.Document{}, manual, nil, 0); err == nil {
		t.Fatal("zero preview limit must not allow unlimited work")
	}
}
