package index_processor

import (
	"errors"
	"github.com/allotroper/floqex/microservice/library/deepcore/cleaner"
	"github.com/allotroper/floqex/microservice/library/deepcore/document"
	"github.com/allotroper/floqex/microservice/library/deepcore/extractor"
	"github.com/allotroper/floqex/microservice/library/deepcore/knowledge"
	"github.com/allotroper/floqex/microservice/library/deepcore/model"
	_splitter "github.com/allotroper/floqex/microservice/library/deepcore/splitter"
	"github.com/allotroper/floqex/microservice/library/deepcore/store"
	"github.com/allotroper/floqex/microservice/library/deepcore/vector"
	"github.com/allotroper/floqex/microservice/library/hash"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"strings"
)

const IndexTypeParagraph = "text"

type ParagraphIndex struct {
}

func (pi *ParagraphIndex) Extract(container extractor.ExtractContainer, args ...interface{}) ([]document.Document, error) {
	if len(args) == 0 {
		return nil, errors.New("args is empty")
	}

	processingRule, ok := args[0].(knowledge.ProcessRule)
	if !ok {
		return nil, errors.New("args is not knowledge.ProcessRule")
	}

	extract, err := extractor.Extract(
		container,
		processingRule.Mode == knowledge.ModeAutomatic ||
			processingRule.Mode == knowledge.ModeHierarchical,
		nil,
	)

	if err != nil {
		return nil, err
	}
	return extract, nil
}

func (pi *ParagraphIndex) Transform(documents []document.Document, args ...interface{}) ([]document.Document, error) {
	if len(args) == 0 {
		return nil, errors.New("args is empty")
	}

	processingRule, ok := args[0].(knowledge.ProcessRule)
	if !ok {
		return nil, errors.New("args is not knowledge.ProcessRule")
	}

	var rules knowledge.Rules
	if processingRule.Mode == knowledge.ModeAutomatic {
		rules = knowledge.AutomaticRules()
	} else {
		rules = processingRule.Rules
	}

	if rules.Segmentation.Separator == "" {
		return nil, errors.New("segmentation is nil")
	}

	splitter, err := getSplitter(
		processingRule.Mode,
		rules.Segmentation.Separator,
		rules.Segmentation.MaxTokens,
		rules.Segmentation.ChunkOverlap,
		args[1].(*model.Entity),
	)

	if err != nil {
		return nil, err
	}

	allDocs := []document.Document{}
	for _, doc := range documents {
		doc.PageContent = cleaner.Clean(doc.PageContent, processingRule)
		docNodes := _splitter.SplitDocuments(splitter, []document.Document{doc})

		for _, docNode := range docNodes {
			if strings.TrimSpace(docNode.PageContent) == "" {
				continue
			}

			docNode.MetaData.DocumentId = uuid.New().String()
			docNode.MetaData.DocumentHash = hash.TextHash(docNode.PageContent)
			docNode.PageContent = cleaner.RemoveLeadingSymbols(docNode.PageContent)
			if docNode.PageContent == "" {
				continue
			}
			allDocs = append(allDocs, docNode)
		}
	}

	return allDocs, nil
}

func (pi *ParagraphIndex) Load(dataset store.Dataset, documents []document.Document, args map[string]interface{}) error {
	if dataset.IndexingMethod == store.IndexingMethodExpensive {
		var ecc *grpc.ClientConn
		if client, exist := args["embedder_callback_conn"]; exist {
			ecc = client.(*grpc.ClientConn)
		}
		v := vector.New(dataset, ecc)
		err := v.Create(documents)
		if err != nil {
			return err
		}
	}

	return nil
}

func (pi *ParagraphIndex) Clean(dataset store.Dataset, nodeIds []string, args map[string]interface{}) error {
	if dataset.IndexingMethod == store.IndexingMethodExpensive {
		var ecc *grpc.ClientConn
		if client, exist := args["embedder_callback_conn"]; exist {
			ecc = client.(*grpc.ClientConn)
		}
		v := vector.New(dataset, ecc)
		if len(nodeIds) != 0 {
			err := v.DeleteNodeByIds(nodeIds)
			if err != nil {
				return err
			}
		}
	}
	return nil
}
