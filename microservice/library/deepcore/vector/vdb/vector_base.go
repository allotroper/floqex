package vdb

import "github.com/allotroper/floqex/microservice/library/deepcore/document"

type BaseVector interface {
	Create(docs []document.Document, embeddings [][]float32) error
	AddDocuments(docs []document.Document, embeddings [][]float32) (ids []string, err error)
	DeleteNodeByIds(ids []string) error
	Delete() error
	SearchByVector(vector []float32, args map[string]interface{}) (docs []document.Document, err error)
	SearchByBM25(query string, args map[string]interface{}) (docs []document.Document, err error)
	SearchByHybrid(query string, vector []float32, args map[string]interface{}) (docs []document.Document, err error)
}
