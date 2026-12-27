package dvr

// GPS without a fix. Until its GPS has a fix (for minutes after the vehicle starts, sometimes)
// or when it loses one, the DVR doesn't leave its position out: it keeps writing the last
// position it had, unchanged, with a speed of 0, and marks it as a valid position. Shown
// as it is, the vehicle seems parked while the video shows it driving.
//
// Nothing in a packet header tells such a position from a real one (see docs/FORMAT.md),
// but a stretch of them gives itself away: the position stays exactly the same (a real fix
// moves a little every second, even standing still, unless the receiver holds it while
// stopped), the speed is 0, and the vehicle is somewhere else when the stretch ends or was
// somewhere else just before it began: further than it could get from standing still in
// the second or so between. Such stretches are left out; a real stop (the receiver holding
// the position at a red light, say) starts and ends where the vehicle is, and stays. A jump
// only counts from a real position: the first fix after a stretch without one is often a
// stop too (the vehicle pulled up while the GPS was still searching), and is kept.
//
// At a recording's start or end, where the position next to a stretch is in another
// recording, the DVR's location log (its tracking reports, every few to 30 seconds) is asked
// first: a report inside the stretch without a fix (0 satellites) means no fix, one with a
// fix means a real stop. Only when no report falls inside it are the drive's neighbouring
// recordings read.
//
// The speed can go stale too: the DVR's speed lags the position, and after the vehicle
// stops (or as the fix is lost) it keeps writing a speed for several seconds while the
// position hardly moves, then drops it to 0. In a stretch of noFixStale seconds or more
// where the vehicle covers under a quarter of the distance its speed says (and the speed is
// worth counting), the speed is worked out from the positions instead (staleSpeeds): the
// GPS still has a fix, as at a brief stop at a light. Only when the position doesn't move at
// all in such a stretch is it left out as a lost fix, unless the location log says the GPS
// had one then (the vehicle standing still).

import (
	"math"
	"sort"
	"time"
)

const (
	noFixMinRun = 3   // positions in a frozen stretch, at least
	noFixJump   = 50  // metres between a stretch and the vehicle's position next to it
	noFixChain  = 10  // seconds between recordings of one drive, at most
	noFixLook   = 3   // recordings looked through for the vehicle's position on either side
	noFixSample = 64  // packets between positions read from a recording not yet indexed (about 8 s)
	noFixNear   = 120 // seconds from a stretch to the nearest reports, at most
	noFixStale  = 3   // seconds in a row the speed must disagree with the position
)

// stale: at b the speed says the vehicle moved much further since a than it did.
func stale(a, b fixPos) bool {
	dt := float64(b.T - a.T)
	if b.Kmh < evMinKmh || dt < 1 || dt > 2 {
		return false
	}
	moved := metres(a, b) / dt * 3.6 // km/h
	return moved < math.Max(5, 0.25*float64(b.Kmh))
}

// fixPos is a position, for these checks.
type fixPos struct {
	T        int64 // unix seconds (recorder clock)
	Lat, Lon float64
	Kmh      int
}

func metres(a, b fixPos) float64 {
	dy := (b.Lat - a.Lat) * 111320
	dx := (b.Lon - a.Lon) * 111320 * math.Cos(a.Lat*math.Pi/180)
	return math.Hypot(dx, dy)
}

// fixVerdict says from the location log whether the GPS had a fix between two times
// (recorder clock): 0 no fix, 1 a fix, -1 not known (no report then).
type fixVerdict func(from, to int64) int

// satVerdict is fixVerdict over reports sorted by time: any report without a fix in the
// span means no fix.
func satVerdict(pts []jtPoint, from, to int64) int {
	v := -1
	for i := sort.Search(len(pts), func(i int) bool { return pts[i].T >= from }); i < len(pts) && pts[i].T <= to; i++ {
		if pts[i].Status&2 == 0 || pts[i].Sats == 0 {
			return 0
		}
		v = 1
	}
	if v >= 0 {
		return v
	}
	// No report inside the span (they can be 30 s apart, more around a restart): the ones
	// on either side, if they are near. Without a fix on both (or on the only one there is)
	// there was none in between; anything else says nothing.
	near := func(i int, d int64) int {
		if i < 0 || i >= len(pts) || d < 0 || d > noFixNear {
			return -1
		}
		if pts[i].Status&2 == 0 || pts[i].Sats == 0 {
			return 0
		}
		return 1
	}
	k := sort.Search(len(pts), func(i int) bool { return pts[i].T >= from })
	b, a := -1, -1
	if k > 0 {
		b = near(k-1, from-pts[k-1].T)
	}
	if k < len(pts) {
		a = near(k, pts[k].T-to)
	}
	if b == 1 || a == 1 || (b < 0 && a < 0) {
		return -1
	}
	return 0
}

// wholeNoFix: every one of pts is the same position with a speed of 0, and the location log
// says the GPS had no fix. With no GPS at all (no antenna, say) the DVR writes one position
// throughout, its maker's or the last it had.
func wholeNoFix(pts []fixPos, log fixVerdict) bool {
	return onePlace(pts) && log != nil && log(pts[0].T, pts[len(pts)-1].T) == 0
}

// onePlace: every one of pts is the same position with a speed of 0: no fix throughout, or
// the vehicle standing still. Only the location log can tell.
func onePlace(pts []fixPos) bool {
	for _, p := range pts {
		if p.Kmh != 0 || p.Lat != pts[0].Lat || p.Lon != pts[0].Lon {
			return false
		}
	}
	return len(pts) > 0
}

// notShown: pts, a whole recording, are left out: it had no fix, or it may not have had one
// and the location log, which says, is still being read (log nil).
func notShown(pts []fixPos, log fixVerdict) bool {
	return onePlace(pts) && (log == nil || wholeNoFix(pts, log))
}

// trackFixes gives a recording's track for these checks.
func trackFixes(r *Recording, pts []TrackPoint) []fixPos {
	fp := make([]fixPos, len(pts))
	for i, p := range pts {
		fp[i] = fixPos{T: r.Start.Unix() + int64(p.Offset), Lat: p.Lat, Lon: p.Lon, Kmh: p.Speed}
	}
	return fp
}

// noFix marks the positions of pts that are frozen stretches without a fix. before and
// after are where the vehicle was before and after pts (from the drive's other recordings), or
// nil if unknown: they are searched for the first position that differs from a stretch.
// log, if not nil, decides stretches at either end of pts when it knows.
func noFix(pts []fixPos, before, after []fixPos, log fixVerdict) []bool {
	drop := make([]bool, len(pts))
	for i := 0; i < len(pts); {
		j := i
		for j+1 < len(pts) && pts[j+1].Lat == pts[i].Lat && pts[j+1].Lon == pts[i].Lon && pts[j+1].Kmh == 0 {
			j++
		}
		if pts[i].Kmh == 0 && j-i+1 >= noFixMinRun {
			if log != nil && (i == 0 || j == len(pts)-1) {
				if v := log(pts[i].T, pts[j].T); v >= 0 {
					for k := i; k <= j; k++ {
						drop[k] = v == 0
					}
					i = j + 1
					continue
				}
			}
			at := pts[i]
			moved := func(q fixPos) bool { return q.Lat != at.Lat || q.Lon != at.Lon }
			var in, out *fixPos
			if i > 0 {
				if !drop[i-1] { // a jump from a position without a fix tells nothing
					in = &pts[i-1]
				}
			} else if len(before) > 0 {
				bad := noFix(before, nil, nil, nil)
				for k := len(before) - 1; k >= 0; k-- { // latest first
					if moved(before[k]) {
						if !bad[k] {
							in = &before[k]
						}
						break
					}
				}
			}
			if j+1 < len(pts) {
				out = &pts[j+1]
			} else {
				for k := range after {
					if moved(after[k]) {
						out = &after[k]
						break
					}
				}
			}
			if (in != nil && metres(*in, at) > noFixJump) || (out != nil && metres(at, *out) > noFixJump) {
				for k := i; k <= j; k++ {
					drop[k] = true
				}
			}
		}
		i = j + 1
	}
	for _, st := range staleRuns(pts) {
		i, j := st[0], st[1]
		if !frozenRun(pts, i-1, j) || (log != nil && log(pts[i].T, pts[j-1].T) == 1) {
			continue // moving a little, or standing with a fix: its speed is fixed by staleSpeeds
		}
		for k := i; k < j; k++ {
			drop[k] = true
		}
	}
	return drop
}

// staleRuns gives the stretches [i, j) of pts where the speed is stale (see above).
func staleRuns(pts []fixPos) [][2]int {
	var out [][2]int
	for i := 1; i < len(pts); {
		j := i
		for j < len(pts) && stale(pts[j-1], pts[j]) {
			j++
		}
		if j-i >= noFixStale {
			out = append(out, [2]int{i, j})
		}
		i = max(j, i+1)
	}
	return out
}

// frozenRun: pts[i:j] are all at one position.
func frozenRun(pts []fixPos, i, j int) bool {
	for k := i + 1; k < j; k++ {
		if pts[k].Lat != pts[i].Lat || pts[k].Lon != pts[i].Lon {
			return false
		}
	}
	return true
}

// staleSpeeds gives, for each of pts, the speed worked out from the positions where the
// DVR's speed is stale (km/h, over the seconds either side, as the DVR now and then writes
// one position twice), or -1 to keep the DVR's.
func staleSpeeds(pts []fixPos) []int {
	out := make([]int, len(pts))
	for k := range out {
		out[k] = -1
	}
	for _, st := range staleRuns(pts) {
		for k := st[0]; k < st[1]; k++ {
			a, b := pts[max(0, k-1)], pts[min(len(pts)-1, k+1)]
			if dt := b.T - a.T; dt > 0 {
				out[k] = int(math.Round(metres(a, b) / float64(dt) * 3.6))
			} else {
				out[k] = 0
			}
		}
	}
	return out
}

// dropNoFix leaves r's frozen stretches out of pts.
func (s *Server) dropNoFix(c *Card, r *Recording, pts []TrackPoint) []TrackPoint {
	fp := trackFixes(r, pts)
	log := s.fixLog()
	if notShown(fp, log) {
		return pts[:0:0]
	}
	if len(pts) < noFixMinRun {
		return pts
	}
	var before, after []fixPos
	// The frozen stretch at either end, if any: decided by the location log when it can,
	// else by the neighbouring recordings.
	same := func(a, b fixPos) bool { return a.Kmh == 0 && b.Kmh == 0 && a.Lat == b.Lat && a.Lon == b.Lon }
	n := len(fp) - 1
	if same(fp[0], fp[1]) {
		k := 1
		for k < n && same(fp[0], fp[k+1]) {
			k++
		}
		if log == nil || log(fp[0].T, fp[k].T) < 0 {
			before = s.driveFixes(c, r, -1)
		}
	}
	if same(fp[n], fp[n-1]) {
		k := n - 1
		for k > 0 && same(fp[n], fp[k-1]) {
			k--
		}
		if log == nil || log(fp[k].T, fp[n].T) < 0 {
			after = s.driveFixes(c, r, +1)
		}
	}
	drop := noFix(fp, before, after, log)
	speed := staleSpeeds(fp)
	out := pts[:0:0]
	for i, p := range pts {
		if !drop[i] {
			if speed[i] >= 0 {
				p.Speed = speed[i]
			}
			out = append(out, p)
		}
	}
	return out
}

// fixLog is the location log's verdict on fixes, once the card's reports have been read.
func (s *Server) fixLog() fixVerdict {
	x := s.reports()
	if x == nil || !x.status().Done {
		return nil
	}
	pts := x.points()
	return func(from, to int64) int { return satVerdict(pts, from, to) }
}

// driveFixes gives positions from the recordings just before r (dir -1, in time order) or
// just after it (+1) in the same drive: up to noFixLook recordings, each starting within
// noFixChain seconds of the last one's end.
func (s *Server) driveFixes(c *Card, r *Recording, dir int) []fixPos {
	recs := make([]*Recording, 0, len(c.Recordings))
	for _, x := range c.Recordings {
		recs = append(recs, x)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Start.Before(recs[j].Start) })
	at := sort.Search(len(recs), func(i int) bool { return !recs[i].Start.Before(r.Start) })
	var out []fixPos
	cur := r
	for step, k := 0, at+dir; step < noFixLook && k >= 0 && k < len(recs); step, k = step+1, k+dir {
		nb := recs[k]
		if nb == r {
			continue
		}
		c.measure(cur)
		c.measure(nb)
		var gap time.Duration
		if dir > 0 {
			gap = nb.Start.Sub(cur.endTime)
		} else {
			gap = cur.Start.Sub(nb.endTime)
		}
		if nb.nPackets == 0 || gap < -time.Second || gap > noFixChain*time.Second {
			break
		}
		f := s.recFixes(c, nb, dir)
		if dir > 0 {
			out = append(out, f...)
		} else {
			out = append(f, out...)
		}
		cur = nb
	}
	return out
}

// recFixes gives a recording's positions: from the place index when it has them,
// otherwise a sample read from the card (every noFixSample packets: about 40 reads).
func (s *Server) recFixes(c *Card, r *Recording, dir int) []fixPos {
	if x := s.index(); x != nil {
		x.mu.RLock()
		ir := x.recs[recKey(r)]
		x.mu.RUnlock()
		if ir != nil {
			return ir.fixes()
		}
	}
	var out []fixPos
	for n := 0; n*noFixSample < r.nPackets; n++ {
		i := n * noFixSample
		if dir < 0 {
			i = r.nPackets - 1 - i
		}
		h, err := c.readSectors(uint64(r.StartSector)+uint64(i)*packetSectors, 1)
		if err != nil {
			break
		}
		t, ok := parseTime(h[2:8])
		lat, lon, kmh, _, ok2 := parseGPS(h)
		if ok && ok2 {
			out = append(out, fixPos{T: t.Unix(), Lat: lat, Lon: lon, Kmh: kmh})
		}
	}
	if dir < 0 {
		for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
			out[a], out[b] = out[b], out[a]
		}
	}
	return out
}

// fixes gives r's positions for these checks.
func (r *idxRec) fixes() []fixPos {
	out := make([]fixPos, r.n())
	for k := range out {
		t, lat, lon, kmh := r.at(k)
		out[k] = fixPos{T: t, Lat: lat, Lon: lon, Kmh: kmh}
	}
	return out
}

// dropNoFix leaves a recording's frozen stretches out of its indexed positions (only those
// shown by the recording itself: its neighbours are checked when a track is asked for).
func (r *idxRec) dropNoFix() {
	n := r.n()
	if n < noFixMinRun {
		return
	}
	fp := r.fixes()
	drop := noFix(fp, nil, nil, nil)
	speed := staleSpeeds(fp)
	p := r.P[:0]
	for k := 0; k < n; k++ {
		if !drop[k] {
			if speed[k] >= 0 {
				r.P[k*idxW+3] = int32(speed[k])
			}
			p = append(p, r.P[k*idxW:k*idxW+idxW]...)
		}
	}
	r.P = p
}
