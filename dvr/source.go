package dvr

// Card sources: a raw device, a full image file, or a "partial card image" folder.
//
// A partial card image is a folder holding pieces copied off a card with dd plus a
// manifest file (dvr-manifest.txt) with one line per piece:
//     <file name> <first sector on the card>
// Sectors not covered by any piece read as zeros. This lets the viewer be developed and
// tested against a small subset of a card.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const manifestName = "dvr-manifest.txt"

// DiskReader is anything the card can be read from: a device, an image file, or a
// reader supplied by the Android app. Reads are always whole 512-byte sectors.
type DiskReader interface {
	io.ReaderAt
	Close() error
}

// OpenSource opens a device, image file or partial image folder for reading.
func OpenSource(path string) (DiskReader, error) {
	st, err := os.Stat(path)
	if err == nil && st.IsDir() {
		return openPieces(filepath.Join(path, manifestName))
	}
	if filepath.Base(path) == manifestName {
		return openPieces(path)
	}
	return os.Open(path)
}

type piece struct {
	f      *os.File
	offset int64 // byte offset on the card
	size   int64
}

type pieceReader struct{ pieces []piece }

// partial tells whether the card was opened from a partial copy (a folder of pieces). Such
// a copy never writes the saved index or location log: they belong to the card and are
// shared by every copy of it, and a partial copy would save them with holes.
func (c *Card) partial() bool {
	_, ok := c.f.(*pieceReader)
	return ok
}

func openPieces(manifest string) (DiskReader, error) {
	mf, err := os.Open(manifest)
	if err != nil {
		return nil, fmt.Errorf("not a DVR card image folder (no %s): %w", manifestName, err)
	}
	defer mf.Close()
	dir := filepath.Dir(manifest)
	pr := &pieceReader{}
	sc := bufio.NewScanner(mf)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Fields(text)
		if len(fields) != 2 {
			pr.Close()
			return nil, fmt.Errorf("%s line %d: expected '<file> <sector>'", manifestName, line)
		}
		sector, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			pr.Close()
			return nil, fmt.Errorf("%s line %d: bad sector number", manifestName, line)
		}
		f, err := os.Open(filepath.Join(dir, fields[0]))
		if err != nil {
			pr.Close()
			return nil, err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			pr.Close()
			return nil, err
		}
		pr.pieces = append(pr.pieces, piece{f: f, offset: sector * sectorSize, size: st.Size()})
	}
	if len(pr.pieces) == 0 {
		return nil, fmt.Errorf("%s lists no pieces", manifestName)
	}
	return pr, nil
}

func (p *pieceReader) ReadAt(b []byte, off int64) (int, error) {
	for i := range b {
		b[i] = 0
	}
	end := off + int64(len(b))
	for _, pc := range p.pieces { // later pieces win where they overlap
		lo, hi := max(off, pc.offset), min(end, pc.offset+pc.size)
		if lo >= hi {
			continue
		}
		if _, err := pc.f.ReadAt(b[lo-off:hi-off], lo-pc.offset); err != nil && err != io.EOF {
			return 0, err
		}
	}
	return len(b), nil
}

func (p *pieceReader) Close() error {
	for _, pc := range p.pieces {
		pc.f.Close()
	}
	return nil
}
