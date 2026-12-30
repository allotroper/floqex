package dataset

import (
	"context"

	"github.com/allotroper/floqex/microservice/app/rpc/pb/server/dataset"
	"github.com/allotroper/floqex/microservice/app/service/imageretrieval"
)

func (p *Service) IndexImage(ctx context.Context, req *dataset.IndexImageRequest) (*dataset.IndexImageResponse, error) {
	if err := imageretrieval.Index(ctx, req); err != nil {
		return nil, err
	}
	return &dataset.IndexImageResponse{Indexed: true}, nil
}

func (p *Service) SearchImages(ctx context.Context, req *dataset.SearchImagesRequest) (*dataset.SearchImagesResponse, error) {
	hits, err := imageretrieval.Search(ctx, req)
	if err != nil {
		return nil, err
	}
	return &dataset.SearchImagesResponse{Hits: hits}, nil
}

func (p *Service) DeleteImages(ctx context.Context, req *dataset.DeleteImagesRequest) (*dataset.DeleteImagesResponse, error) {
	if err := imageretrieval.Delete(ctx, req); err != nil {
		return nil, err
	}
	return &dataset.DeleteImagesResponse{Deleted: true}, nil
}

func (p *Service) ProbeImageEmbedding(ctx context.Context, req *dataset.ProbeImageEmbeddingRequest) (*dataset.ProbeImageEmbeddingResponse, error) {
	if err := imageretrieval.Probe(ctx, req); err != nil {
		return nil, err
	}
	return &dataset.ProbeImageEmbeddingResponse{Ready: true}, nil
}

func (p *Service) ProbeMultimodalRerank(ctx context.Context, req *dataset.ProbeMultimodalRerankRequest) (*dataset.ProbeMultimodalRerankResponse, error) {
	if err := imageretrieval.ProbeMultimodalRerank(ctx, req.GetProfile()); err != nil {
		return nil, err
	}
	return &dataset.ProbeMultimodalRerankResponse{Ready: true}, nil
}
