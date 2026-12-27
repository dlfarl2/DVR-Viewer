package dvr

// The area a drive covers, quickly: what the map needs to show the whole drive at once.
// Reading every position of a drive takes seconds per recording, but each packet on the card
// carries its own GPS position, so a few spread over each recording can be read directly
// (one sector each). The drive's first and last positions alone wouldn't do: a round trip
// ends where it started.

import "context"

const (
	boxReads    = 160 // positions read for a whole drive, about
	boxReadsMin = 4   // and for each of its recordings, at least
	boxReadsMax = 16  // and at most
)

// geoBox is [south, west, north, east]; nil when nothing is known.
type geoBox []float64

func (b *geoBox) add(lat, lon float64) {
	if *b == nil {
		*b = geoBox{lat, lon, lat, lon}
		return
	}
	v := *b
	v[0], v[1], v[2], v[3] = min(v[0], lat), min(v[1], lon), max(v[2], lat), max(v[3], lon)
}

// driveBox gives the area covered by several recordings (a drive): exact for those in the
// place index, from a sample of positions for the rest. It is close to the area the whole
// tracks cover, and may miss a little between the positions sampled.
func (s *Server) driveBox(ctx context.Context, ids []int) geoBox {
	c := s.current()
	if c == nil || len(ids) == 0 {
		return nil
	}
	var box geoBox
	x, log := s.index(), s.fixLog()
	reads := max(boxReadsMin, min(boxReadsMax, boxReads/len(ids)))
	for _, id := range ids {
		r, ok := c.byID[id]
		if !ok {
			continue
		}
		if x != nil {
			x.mu.RLock()
			ir := x.recs[recKey(r)]
			x.mu.RUnlock()
			if ir != nil {
				if notShown(ir.fixes(), log) {
					continue
				}
				for k := 0; k < ir.n(); k++ {
					_, lat, lon, _ := ir.at(k)
					box.add(lat, lon)
				}
				continue
			}
		}
		if ctx.Err() != nil {
			return nil // nobody is waiting for it any more
		}
		s.act.touch()
		c.measure(r)
		n := min(reads, r.nPackets)
		var got []fixPos
		for k := 0; k < n; k++ {
			i := 0
			if n > 1 {
				i = k * (r.nPackets - 1) / (n - 1) // the first and last packets included
			}
			h, err := c.readSectors(uint64(r.StartSector)+uint64(i)*packetSectors, 1)
			if err != nil {
				break
			}
			t, ok := parseTime(h[2:8])
			lat, lon, kmh, _, fix := parseGPS(h)
			if !ok || !fix || t.Before(r.Start.Add(-60e9)) {
				continue
			}
			// Without a fix the DVR repeats an old position (nofix.go).
			if log != nil && log(t.Unix()-15, t.Unix()+15) == 0 {
				continue
			}
			got = append(got, fixPos{T: t.Unix(), Lat: round6(lat), Lon: round6(lon), Kmh: kmh})
		}
		if notShown(got, log) {
			continue
		}
		for _, p := range got {
			box.add(p.Lat, p.Lon)
		}
	}
	return box
}
