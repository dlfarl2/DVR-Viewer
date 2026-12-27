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

// withoutInMain takes recording id out of the made-up card's main list (its entry gets no
// valid time), so it is only in the locked list.
func withoutInMain(t *testing.T, id int) DiskReader {
	t.Helper()
	d := testcard.New()
	start := mustCard(t, d).byID[id].StartSector
	const hs = 20480000
	h := sectorOf(t, d, hs)
	list := uint64(binary.LittleEndian.Uint32(h[36:]))
	n := int(binary.LittleEndian.Uint16(h[44:]))
	for i := 0; i < n; i++ {
		s := list + uint64(i*32/sectorSize)
		b := sectorOf(t, d, s)
		e := b[i*32%sectorSize : i*32%sectorSize+32]
		if binary.LittleEndian.Uint32(e[12:]) == start {
			copy(e[6:12], make([]byte, 6))
			return patched{d, map[uint64][]byte{s: b}}
		}
	}
	t.Fatalf("recording %d not in the list", id)
	return nil
}

func TestLockedRecordings(t *testing.T) {
	ids := testcard.Recs()
	check := func(name string, c *Card) {
		t.Helper()
		if len(c.Recordings) != 10 {
			t.Errorf("%s: %d recordings, want 10", name, len(c.Recordings))
		}
		for _, r := range c.Recordings {
			want := r.ID == ids.Alarm || r.ID == ids.Locked
			if r.Locked != want {
				t.Errorf("%s: recording %d locked = %v", name, r.ID, r.Locked)
			}
			if r.Alarm != (r.ID == ids.Alarm || r.ID == ids.Locked || r.ID == ids.CutAlarm) { // types 2, 6 and 3
				t.Errorf("%s: recording %d of type %d: alarm = %v", name, r.ID, r.Kind, r.Alarm)
			}
		}
		if r := c.byID[ids.Locked]; len(r.Cameras) != 4 {
			t.Errorf("%s: locked recording's cameras %v", name, r.Cameras)
		}
	}
	check("made-up card", mustCard(t, testcard.New()))
	// A locked recording that is no longer in the main list is still listed, from the locked list.
	check("only in the locked list", mustCard(t, withoutInMain(t, ids.Locked)))
}
