package convertor_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/allotroper/floqex/api/library/convertor"
)

type countedArchive struct {
	*bytes.Reader
	read int
}

func (r *countedArchive) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.Reader.ReadAt(p, off)
	r.read += n
	return n, err
}

func TestPreviewDocx(t *testing.T) {
	const manifest = `<Types>
		<Override PartName="/word/footer.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>
		<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
		<Override PartName="/word/header.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/>
	</Types>`
	archive := func(body, media string) *countedArchive {
		t.Helper()
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, part := range [][2]string{
			{"[Content_Types].xml", manifest}, {"word/header.xml", "<p>页眉</p>"},
			{"word/document.xml", body}, {"word/media/image.png", media}, {"word/footer.xml", "<p>页脚</p>"},
		} {
			w, err := z.CreateHeader(&zip.FileHeader{Name: part[0], Method: zip.Store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, part[1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return &countedArchive{Reader: bytes.NewReader(b.Bytes())}
	}
	const body = `<p>正文<instrText>隐藏</instrText><br/>示例&amp;文本</p>`
	small := archive(body, "")
	want, _, err := convertor.ConvertDocx(small.Reader, nil)
	if err != nil || want != "\n页眉\n\n\n正文\n示例&文本\n\n\n页脚\n" {
		t.Fatalf("unexpected reference text %q (%v)", want, err)
	}
	got, truncated, err := convertor.PreviewDocx(t.Context(), small, small.Size(), len(want))
	if err != nil || truncated || got != want {
		t.Fatalf("small preview %q (%t, %v)", got, truncated, err)
	}

	// Storing the XML without compression makes a full body read observable.
	large := archive("<doc>"+strings.Repeat(body, 20000)+"</doc>", strings.Repeat("X", 1<<20))
	const prefix = "\n页眉\n\n\n正文\n示"
	got, truncated, err = convertor.PreviewDocx(t.Context(), large, large.Size(), len(prefix)+2)
	if err != nil || !truncated || !utf8.ValidString(got) || got != prefix || large.read > 64<<10 {
		t.Fatalf("large preview %q (%t, %v), read %d/%d", got, truncated, err, large.read, large.Size())
	}
	paragraph := archive("<p>"+strings.Repeat("资料", 250000)+"</p>", "")
	got, truncated, err = convertor.PreviewDocx(t.Context(), paragraph, paragraph.Size(), 1024)
	if err != nil || !truncated || !utf8.ValidString(got) || !strings.HasPrefix(got, "\n页眉\n\n\n资料") || paragraph.read > 64<<10 {
		t.Fatalf("long text node (%t, %v), read %d/%d", truncated, err, paragraph.read, paragraph.Size())
	}
	dense := archive("<doc>"+strings.Repeat("<p><r><t>A</t></r></p>", 10000)+"</doc>", "")
	got, truncated, err = convertor.PreviewDocx(t.Context(), dense, dense.Size(), 4096)
	if err != nil || !truncated || got != ("\n页眉\n\n" + strings.Repeat("\nA", 2048))[:4096] || dense.read > 64<<10 {
		t.Fatalf("dense markup (%t, %v), read %d/%d", truncated, err, dense.read, dense.Size())
	}
	t.Logf("DOCX bytes read: repeated text %d/%d, single node %d/%d, dense markup %d/%d",
		large.read, large.Size(), paragraph.read, paragraph.Size(), dense.read, dense.Size())

	broken := archive("<doc><p>损坏</doc>", "")
	if text, _, err := convertor.PreviewDocx(t.Context(), broken, broken.Size(), 4096); err == nil || text != "" {
		t.Fatal("accepted malformed XML")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	before := large.read
	if _, _, err := convertor.PreviewDocx(ctx, large, large.Size(), 4096); !errors.Is(err, context.Canceled) || before != large.read {
		t.Fatal("canceled preview read the archive")
	}
}
