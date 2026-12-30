package chat

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/allotroper/floqex/microservice/library/deepcore/model_provider/base"
)

const (
	MaxImages = 4
	// Ordinals track the original mixed attachment list, including documents.
	maxImageOrdinal = 20
	// Includes base64 expansion, prompt, history and tool definitions.
	maxImageBodyBytes = 20_000_000
)

var (
	ErrImageInput = errors.New("invalid image input")
	ErrImageLimit = errors.New("image request too large")
	// Encoding can transiently hold both binary data and its JSON representation.
	imageRequests = make(chan struct{}, 2)
)

// The upload service has already decoded the image. Recheck the byte budgets,
// type and provenance at the RPC boundary without decoding pixels again.
func validateImages(images []base.ImageInput) error {
	if len(images) > MaxImages {
		return ErrImageLimit
	}
	total := 0
	for _, image := range images {
		total += len(image.Data)
		if len(image.Data) > 5<<20 || total > 12<<20 {
			return ErrImageLimit
		}
		switch image.MimeType {
		case "image/jpeg", "image/png", "image/webp":
		default:
			return ErrImageInput
		}
		if http.DetectContentType(image.Data) != image.MimeType || image.Ordinal < 1 || image.Ordinal > maxImageOrdinal {
			return ErrImageInput
		}
		if image.Source != "turn" {
			id, ok := strings.CutPrefix(image.Source, "history:")
			turn, err := strconv.ParseUint(id, 10, 64)
			if !ok || err != nil || turn == 0 || strconv.FormatUint(turn, 10) != id {
				return ErrImageInput
			}
		}
	}
	return nil
}

// Preserve the native text-only request shape and never create empty text
// blocks for an image-only turn. Provenance labels are server-controlled.
func (i input) userContent(protocol string) any {
	if len(i.images) == 0 && protocol != "gemini" {
		return i.user
	}
	parts := make([]object, 0, 1+len(i.images))
	text := func(value string) {
		part := object{"text": value}
		switch protocol {
		case "openai-responses":
			part["type"] = "input_text"
		case "openai", "anthropic":
			part["type"] = "text"
		}
		parts = append(parts, part)
	}
	if i.user != "" {
		text(i.user)
	}
	for _, img := range i.images {
		if turn, ok := strings.CutPrefix(img.Source, "history:"); ok {
			text(fmt.Sprintf("[历史第 %s 轮，第 %d 张图片]", turn, img.Ordinal))
		}
		var part object
		switch protocol {
		case "openai", "openai-responses":
			uri := "data:" + img.MimeType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)
			if protocol == "openai" {
				part = object{"type": "image_url", "image_url": object{"url": uri}}
			} else {
				part = object{"type": "input_image", "image_url": uri}
			}
		case "anthropic":
			// encoding/json writes []byte as a base64 string.
			part = object{"type": "image", "source": object{"type": "base64", "media_type": img.MimeType, "data": img.Data}}
		case "gemini":
			part = object{"inlineData": object{"mimeType": img.MimeType, "data": img.Data}}
		}
		parts = append(parts, part)
	}
	return parts
}

func (p protocol) open(ctx context.Context, i input, stream bool, extend func(object)) (io.ReadCloser, error) {
	// Bound image uploads even if the caller supplied no deadline. Keep the
	// existing deadline policy for text-only Harness rounds.
	client := chatClient
	if len(i.images) != 0 {
		select {
		case imageRequests <- struct{}{}:
			defer func() { <-imageRequests }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} else if extend != nil {
		client = roundClient
	}
	i, err := p.normalizeInput(i)
	if err != nil {
		return nil, err
	}
	spec, err := p.request(i, stream)
	if err != nil {
		if extend != nil {
			return nil, ErrRoundInput
		}
		return nil, fmt.Errorf("%s: %w", p.name, err)
	}
	if extend != nil {
		extend(spec.body)
	}
	return p.send(ctx, client, i, spec, stream)
}
