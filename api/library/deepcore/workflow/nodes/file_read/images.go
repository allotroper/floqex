package file_read

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	pb "github.com/allotroper/floqex/api/app/rpc/pb/client/inference"
	"github.com/allotroper/floqex/api/app/services/attachments"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/base"
	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
	nodeutils "github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/utils"
)

func (node *Node) imageOrdinal() (int32, error) {
	value, ok := nodeutils.GetInputValue(node.Inputs, "ordinal")
	if !ok || value == nil {
		return 0, nil
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "" {
		return 0, nil
	}
	ordinal, err := strconv.Atoi(text)
	if err != nil || ordinal < 0 || ordinal > attachments.MaxAttachments {
		return 0, nodeutils.FieldError("inputs.ordinal", "请选择有效的附件序号，0 表示全部图片")
	}
	return int32(ordinal), nil
}

func imageCopy(image *pb.ImageInput) *pb.ImageInput {
	return &pb.ImageInput{Data: bytes.Clone(image.Data), MimeType: image.MimeType, Source: image.Source, Ordinal: image.Ordinal}
}

func (node *Node) readImages(ctx context.Context, out *base.Outputs) (func(context.Context) ([]*pb.ImageInput, error), error) {
	var ordinal int32
	var err error
	if node.Operation != OperationExtract {
		ordinal, err = node.imageOrdinal()
		if err != nil {
			return nil, err
		}
	}
	var selected []attachments.ImageInfo
	var load func(context.Context) ([]*pb.ImageInput, error)
	switch {
	case node.Images != nil:
		selected, load, err = listImageRefs(ctx, node.Images, ordinal)
	case node.LoadImages != nil:
		selected, load, err = selectLoadedImages(ctx, node.LoadImages, ordinal)
	}
	if err != nil {
		return nil, err
	}
	out.Data = append(out.Data, imageOutput(selected))
	return load, nil
}

func listImageRefs(ctx context.Context, access *attachments.ImageAccess, ordinal int32) ([]attachments.ImageInfo, func(context.Context) ([]*pb.ImageInput, error), error) {
	if access == nil {
		return nil, nil, nil
	}
	selected, err := access.List(ctx, ordinal)
	if err != nil || len(selected) == 0 {
		return nil, nil, err
	}
	return selected, func(ctx context.Context) ([]*pb.ImageInput, error) {
		return access.Load(ctx, selected)
	}, nil
}

func imageOutput(selected []attachments.ImageInfo) base.Output {
	infos := make([]map[string]any, 0, len(selected))
	for _, image := range selected {
		info := map[string]any{"ordinal": image.Ordinal, "mime_type": image.MimeType}
		if image.Width > 0 && image.Height > 0 {
			info["width"], info["height"] = image.Width, image.Height
		}
		infos = append(infos, info)
	}
	var value any = infos
	return base.Output{Name: "images", Type: constant.ParameterTypeArray, Value: &value}
}

// A custom legacy loader does not expose a separate metadata method. Read
// its initial listing for ordinals only, then recheck the selected entries on
// demand. Keep neither the original bytes nor unselected images in the node.
func selectLoadedImages(ctx context.Context, load func(context.Context) ([]*pb.ImageInput, error), ordinal int32) ([]attachments.ImageInfo, func(context.Context) ([]*pb.ImageInput, error), error) {
	images, err := load(ctx)
	if err != nil {
		return nil, nil, err
	}
	var selected []attachments.ImageInfo
	for _, image := range images {
		if image != nil && (ordinal == 0 || image.Ordinal == ordinal) {
			selected = append(selected, attachments.ImageInfo{Ordinal: image.Ordinal, MimeType: image.MimeType})
		}
	}
	if len(selected) == 0 {
		return nil, nil, nil
	}
	return selected, func(ctx context.Context) ([]*pb.ImageInput, error) {
		current, err := load(ctx)
		if err != nil {
			return nil, err
		}
		result := make([]*pb.ImageInput, 0, len(selected))
		for _, info := range selected {
			var match *pb.ImageInput
			for _, image := range current {
				if image == nil || image.Ordinal != info.Ordinal || image.MimeType != info.MimeType {
					continue
				}
				if match != nil {
					return nil, attachments.ErrDenied
				}
				match = image
			}
			if match == nil {
				return nil, attachments.ErrDenied
			}
			result = append(result, imageCopy(match))
		}
		return result, nil
	}, nil
}

// SelectedImages loads exactly the successful selection for a downstream
// node. Missing and skipped selections perform no file I/O.
func (node *Node) SelectedImages(ctx context.Context) ([]*pb.ImageInput, error) {
	node.selectionMu.RLock()
	load := node.selectedImages
	node.selectionMu.RUnlock()
	if load == nil {
		return nil, nil
	}
	return load(ctx)
}
