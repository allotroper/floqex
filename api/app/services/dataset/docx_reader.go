package dataset

import "io"

// archive/zip makes many small, adjacent ReadAt calls. Fetch one block at a
// time so these do not each require a separate MinIO round trip.
type docxReader struct {
	src   io.ReaderAt
	size  int64
	start int64
	block []byte
}

func (r *docxReader) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		if off < 0 || off >= r.size {
			return n, io.EOF
		}
		if off < r.start || off >= r.start+int64(len(r.block)) {
			const blockSize = 32 << 10
			r.start = off / blockSize * blockSize
			r.block = make([]byte, min(blockSize, r.size-r.start))
			if _, err := r.src.ReadAt(r.block, r.start); err != nil {
				return n, err
			}
		}
		copied := copy(p[n:], r.block[off-r.start:])
		n += copied
		off += int64(copied)
	}
	return n, nil
}
