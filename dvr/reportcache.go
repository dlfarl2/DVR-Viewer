package dvr

// The DVR's location reports, kept between openings of a card. Reading them all takes the
// card about a minute (some 200-250 MB on a well-used one) and they only ever grow, so what
// was read is saved beside the place index; next time only what the DVR has written since
// is read: from just after the latest report, on round the area, until the reports are
// older than that one or the area is empty. A saved file is used only if the sector it
// ended at still holds the same report (else the card was reformatted or swapped).

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"os"
	"path/filepath"
)

const reportCacheVersion = 2 // 2: one saved by a partial card copy (with holes) is read again

type reportFile struct {
	Version      int
	First, Count uint64   // the area: first sector and sectors
	At           uint64   // where the latest report was read (sectors into the area)
	NewestT      int64    // its time
	Check        [32]byte // its sector's hash
	Points       []diskReport
}

// diskReport is a jtPoint as saved.
type diskReport struct {
	T        int64
	Lat, Lon int32
	Kmh10    uint16
	Hdg      uint16
	Alarm    uint32
	Status   uint32
	Sats     uint8
	VLoss    uint32
	Storage  uint16
	HasVideo bool
}

func (f *reportFile) points() []jtPoint {
	out := make([]jtPoint, len(f.Points))
	for i, p := range f.Points {
		out[i] = jtPoint{T: p.T, Lat: p.Lat, Lon: p.Lon, Kmh10: p.Kmh10, Hdg: p.Hdg, Alarm: p.Alarm, Status: p.Status,
			Sats: p.Sats, VLoss: p.VLoss, Storage: p.Storage, HasVideo: p.HasVideo}
	}
	return out
}

func (f *reportFile) newest() jtPoint { return jtPoint{T: f.NewestT} }

// load reads the saved reports, if they match this card's area and are still on it.
func (x *cardReports) load(first, count uint64) *reportFile {
	if x.path == "" {
		return nil
	}
	fh, err := os.Open(x.path)
	if err != nil {
		return nil
	}
	defer fh.Close()
	zr, err := gzip.NewReader(fh)
	if err != nil {
		return nil
	}
	var f reportFile
	if gob.NewDecoder(zr).Decode(&f) != nil || f.Version != reportCacheVersion || f.First != first || f.Count != count || f.At >= count {
		return nil
	}
	b, err := x.card.readSectors(first+f.At, 1)
	if err != nil || sha256.Sum256(b) != f.Check {
		return nil
	}
	return &f
}

// save writes pts (time order), the latest of which was read at sector at of the area.
func (x *cardReports) save(pts []jtPoint, first, count, at uint64) {
	b, err := x.card.readSectors(first+at, 1)
	if err != nil || len(pts) == 0 {
		return
	}
	f := reportFile{Version: reportCacheVersion, First: first, Count: count, At: at, NewestT: pts[len(pts)-1].T, Check: sha256.Sum256(b)}
	f.Points = make([]diskReport, len(pts))
	for i, p := range pts {
		f.Points[i] = diskReport{T: p.T, Lat: p.Lat, Lon: p.Lon, Kmh10: p.Kmh10, Hdg: p.Hdg, Alarm: p.Alarm, Status: p.Status,
			Sats: p.Sats, VLoss: p.VLoss, Storage: p.Storage, HasVideo: p.HasVideo}
	}
	if err := os.MkdirAll(filepath.Dir(x.path), 0o700); err != nil {
		return
	}
	tmp := x.path + ".tmp"
	fh, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	zw := gzip.NewWriter(fh)
	err = gob.NewEncoder(zw).Encode(&f)
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return
	}
	os.Rename(tmp, x.path)
}
