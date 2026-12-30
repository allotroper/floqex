package attachments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"mime"

	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
	_ "golang.org/x/image/webp"
)

var decoders = make(chan struct{}, 2)

type metadata struct {
	mime          string
	width, height int
}

func checksum(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// ValidateImage checks size, static format and decodability, returning the verified MIME type.
func ValidateImage(ctx context.Context, body []byte, declared string) (string, error) {
	meta, err := inspect(ctx, body, declared)
	return meta.mime, err
}

func inspect(ctx context.Context, body []byte, declared string) (metadata, error) {
	if len(body) > MaxBytes {
		return metadata{}, ErrTooLarge
	}
	if len(body) == 0 {
		return metadata{}, ErrInvalid
	}
	select {
	case decoders <- struct{}{}:
		defer func() { <-decoders }()
	case <-ctx.Done():
		return metadata{}, ctx.Err()
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return metadata{}, ErrInvalid
	}
	if cfg.Width > MaxPixels/cfg.Height {
		return metadata{}, ErrTooLarge
	}
	switch format {
	case "png":
		if !staticPNG(body) {
			return metadata{}, ErrInvalid
		}
	case "webp":
		if !staticWebP(body, cfg) {
			return metadata{}, ErrInvalid
		}
	case "jpeg":
		if !bytes.HasSuffix(body, []byte{0xff, 0xd9}) {
			return metadata{}, ErrInvalid
		}
	default:
		return metadata{}, ErrInvalid
	}
	typ := "image/" + format
	if declared != "" {
		media, _, err := mime.ParseMediaType(declared)
		if err != nil || media != "application/octet-stream" && media != typ {
			return metadata{}, ErrInvalid
		}
	}
	decoded, got, err := image.Decode(bytes.NewReader(body))
	if err != nil || got != format || decoded.Bounds().Dx() != cfg.Width || decoded.Bounds().Dy() != cfg.Height {
		return metadata{}, ErrInvalid
	}
	return metadata{typ, cfg.Width, cfg.Height}, nil
}

// Go's PNG decoder ignores APNG ancillary chunks and data after IEND.
func staticPNG(b []byte) bool {
	for p := 8; p+12 <= len(b); {
		n := int(binary.BigEndian.Uint32(b[p:]))
		if n < 0 || n > len(b)-p-12 {
			return false
		}
		switch string(b[p+4 : p+8]) {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return p+12 == len(b)
		}
		p += n + 12
	}
	return false
}

// The VP8X canvas alone is insufficient for a decode budget. Check the actual
// still frame dimensions before allowing the codec to allocate pixel buffers.
func staticWebP(b []byte, cfg image.Config) bool {
	if len(b) < 12 || int(binary.LittleEndian.Uint32(b[4:])) != len(b)-8 {
		return false
	}
	frame := false
	for p := 12; p < len(b); {
		if p+8 > len(b) {
			return false
		}
		n := int(binary.LittleEndian.Uint32(b[p+4:]))
		if n < 0 || n+(n&1) > len(b)-p-8 {
			return false
		}
		chunk := b[p+8 : p+8+n]
		switch string(b[p : p+4]) {
		case "ANIM", "ANMF":
			return false
		case "VP8X":
			if p != 12 || n != 10 || chunk[0]&2 != 0 {
				return false
			}
		case "VP8 ":
			d := vp8.NewDecoder()
			d.Init(bytes.NewReader(chunk), n)
			h, err := d.DecodeFrameHeader()
			if err != nil || frame || h.Width != cfg.Width || h.Height != cfg.Height {
				return false
			}
			frame = true
		case "VP8L":
			c, err := vp8l.DecodeConfig(bytes.NewReader(chunk))
			if err != nil || frame || c.Width != cfg.Width || c.Height != cfg.Height {
				return false
			}
			frame = true
		}
		p += 8 + n + (n & 1)
	}
	return frame
}
