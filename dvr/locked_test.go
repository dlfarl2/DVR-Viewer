package dvr

import (
	"encoding/binary"
	"testing"

	"github.com/dlfarl2/dvr-viewer/internal/testcard"
)

// patched serves a disk with some sectors replaced.
type patched struct {
	DiskReader
	sec map[uint64][]byte
}

func (p patched) ReadAt(b []byte, off int64) (int, error) {
	n, err := p.DiskReader.ReadAt(b, off)
	for s, data := range p.sec {
		lo := int64(s) * sectorSize
		for i := range b {
			if o := off + int64(i); o >= lo && o < lo+sectorSize {
				b[i] = data[o-lo]
				if i >= n {
					n, err = i+1, nil
				}
			}
		}
	}
	return n, err
}

func sectorOf(t *testing.T, d DiskReader, s uint64) []byte {
	t.Helper()
	b := make([]byte, sectorSize)
	if _, err := d.ReadAt(b, int64(s)*sectorSize); err != nil {
		t.Fatal(err)
	}
	return b
}

// withLockArea gives the made-up card a locked-recordings area holding recording C, and,
// if drop is set, takes C out of the main list (so it is only in the locked area).
func withLockArea(t *testing.T, drop bool) (DiskReader, uint32) {
	t.Helper()
	d := testcard.New()
	c := mustCard(t, d)
	cStart := c.byID[testcard.Recs().C].StartSector
	const hs = 20480000
	h := sectorOf(t, d, hs)
	list := uint64(binary.LittleEndian.Uint32(h[36:]))
	n := int(binary.LittleEndian.Uint16(h[44:]))
	var entry []byte
	sec := map[uint64][]byte{}
	for i := 0; i < n && entry == nil; i++ {
		s := list + uint64(i*32/sectorSize)
		b := sectorOf(t, d, s)
		if p, ok := sec[s]; ok {
			b = p
		}
		e := b[i*32%sectorSize : i*32%sectorSize+32]
		if binary.LittleEndian.Uint32(e[12:]) == cStart {
			entry = append([]byte(nil), e...)
			if drop {
				copy(e[6:12], make([]byte, 6)) // no valid time: not listed
				sec[s] = b
			}
		}
	}
	if entry == nil {
		t.Fatal("recording C not in the list")
	}
	const lockHdr, lockList = hs + 4, hs + 5
	binary.LittleEndian.PutUint32(h[81:], lockHdr)
	sec[hs] = h
	lh := append([]byte(nil), h...)
	binary.LittleEndian.PutUint32(lh[81:], 0)
	binary.LittleEndian.PutUint32(lh[36:], lockList)
	binary.LittleEndian.PutUint16(lh[44:], 1)
	sec[lockHdr] = lh
	tab := make([]byte, sectorSize)
	copy(tab, entry)
	sec[lockList] = tab
	return patched{d, sec}, cStart
}

func TestLockedRecordings(t *testing.T) {
	want := len(mustCard(t, testcard.New()).Recordings)
	for _, drop := range []bool{false, true} {
		d, cStart := withLockArea(t, drop)
		c := mustCard(t, d)
		if len(c.Recordings) != want {
			t.Errorf("drop=%v: %d recordings, want %d", drop, len(c.Recordings), want)
		}
		locked := 0
		for _, r := range c.Recordings {
			if r.Locked {
				locked++
				if r.StartSector != cStart || len(r.Cameras) != 4 {
					t.Errorf("drop=%v: locked recording at %d with cameras %v", drop, r.StartSector, r.Cameras)
				}
			}
		}
		if locked != 1 {
			t.Errorf("drop=%v: %d locked recordings, want 1", drop, locked)
		}
	}
	// The made-up card itself has no locked area.
	for _, r := range mustCard(t, testcard.New()).Recordings {
		if r.Locked {
			t.Fatal("a recording on the made-up card is marked locked")
		}
	}
}
