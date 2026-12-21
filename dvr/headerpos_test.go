package dvr

import (
	"bytes"
	"io"
	"testing"

	"github.com/dlfarl2/dvr-viewer/internal/testcard"
)

// movedHeader serves the made-up card with its master header moved from sector 20480000
// to another sector (the recordings and the other areas stay where they are).
type movedHeader struct {
	DiskReader
	to uint64
}

func (m movedHeader) ReadAt(p []byte, off int64) (int, error) {
	n, err := m.DiskReader.ReadAt(p, off)
	place := func(sector uint64, data []byte) {
		lo, hi := int64(sector)*sectorSize, int64(sector+1)*sectorSize
		for i := range p {
			if o := off + int64(i); o >= lo && o < hi {
				if data == nil {
					p[i] = 0
				} else {
					p[i] = data[o-lo]
				}
				if i >= n {
					n, err = i+1, nil
				}
			}
		}
	}
	h := make([]byte, sectorSize)
	if _, e := m.DiskReader.ReadAt(h, 20480000*sectorSize); e != nil && e != io.EOF {
		return n, e
	}
	place(20480000, nil)
	place(m.to, h)
	return n, err
}

func TestHeaderPositions(t *testing.T) {
	want := len(mustCard(t, testcard.New()).Recordings)
	for _, s := range []uint64{0, 204800} {
		d := movedHeader{testcard.New(), s}
		if ok, err := IsTeswell(d); !ok || err != nil {
			t.Fatalf("header at %d: IsTeswell = %v, %v", s, ok, err)
		}
		c := mustCard(t, d)
		if c.hdrSector != s || len(c.Recordings) != want {
			t.Errorf("header at %d: found at %d with %d recordings, want %d", s, c.hdrSector, len(c.Recordings), want)
		}
	}
	// No header anywhere: not a card.
	blank := movedHeader{testcard.New(), 1 << 40}
	if ok, err := IsTeswell(blank); ok || err != nil {
		t.Errorf("no header: IsTeswell = %v, %v", ok, err)
	}
	if _, err := NewCard(blank, "blank"); err == nil {
		t.Error("a disk without a header opened as a card")
	}
	// A small disk with nothing on it.
	if s, _, err := findHeader(bytes.NewReader(make([]byte, 1024))); err == nil {
		t.Errorf("an empty disk has a header at %d", s)
	}
}

func mustCard(t *testing.T, d DiskReader) *Card {
	t.Helper()
	c, err := NewCard(d, "made-up test card")
	if err != nil {
		t.Fatal(err)
	}
	return c
}
