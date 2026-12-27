package dvr

// Location index for place search: where the vehicle was during every recording, sampled
// every few seconds. Built in the background the first time someone searches a card,
// saved on disk (only new recordings are read on later openings; recordings the DVR has
// since recorded over drop out), and kept out of the way of everything else that reads
// the card:
//   - it never holds a lock that request handlers wait on for longer than a map update;
//   - it gives way completely for a moment whenever the viewer starts or seeks a video
//     or loads a recording, trickles along while a video plays or an export runs, and
//     only reads at full speed when nothing else is using the card;
//   - it stops (and saves what it has) before the card is closed or another is opened.

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	indexStride  = 8 // packets between samples: about one position a second (driving events need it)
	indexVersion = 5 // 2: one a second, with heading; 3: with the G-sensor; 4: one saved by a partial card copy, with empty entries, is read again; 5: positions with a stale speed are kept, with the speed from the positions
	idxW         = 8 // values per position
)

// cardActivity tells the indexer when the viewer is using the card.
type cardActivity struct {
	busy atomic.Int32 // open video streams and running exports
	last atomic.Int64 // unix nanoseconds of the last "the viewer wants the card now"
}

func (a *cardActivity) touch() { a.last.Store(time.Now().UnixNano()) }
func (a *cardActivity) begin() { a.busy.Add(1); a.touch() }
func (a *cardActivity) end()   { a.busy.Add(-1); a.touch() }
func (a *cardActivity) recent(d time.Duration) bool {
	return time.Since(time.Unix(0, a.last.Load())) < d
}

// throttle waits before the indexer's next read so the viewer keeps priority. It returns
// false if ctx ends.
func (a *cardActivity) throttle(ctx context.Context, n int) bool {
	var wait time.Duration
	switch {
	case a.recent(1500 * time.Millisecond):
		wait = 200 * time.Millisecond // a video is starting or seeking: stay out of the way
	case a.busy.Load() > 0:
		wait = 20 * time.Millisecond // playing or exporting: a trickle
	case n%32 == 0:
		wait = time.Millisecond // idle: full speed, yielding now and then
	}
	if wait == 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// idxRec is one recording's positions: flattened [seconds from start, lat×1e6, lon×1e6,
// km/h, heading].
type idxRec struct {
	Key   string  `json:"k"`
	Start int64   `json:"s"` // recording start, recorder clock as if UTC
	P     []int32 `json:"p"`
}

func (r *idxRec) n() int { return len(r.P) / idxW }
func (r *idxRec) at(i int) (t int64, lat, lon float64, kmh int) {
	p := r.P[i*idxW : i*idxW+idxW]
	return r.Start + int64(p[0]), float64(p[1]) / 1e6, float64(p[2]) / 1e6, int(p[3])
}
func (r *idxRec) hdg(i int) int { return int(r.P[i*idxW+4]) }
func (r *idxRec) g(i int) [3]int {
	p := r.P[i*idxW+5 : i*idxW+8]
	return [3]int{int(p[0]), int(p[1]), int(p[2])}
}

// evPoints gives r's positions for finding driving events.
func (r *idxRec) evPoints() []evPoint {
	out := make([]evPoint, r.n())
	for i := range out {
		t, lat, lon, kmh := r.at(i)
		out[i] = evPoint{T: t, Kmh: kmh, Hdg: r.hdg(i), Lat: lat, Lon: lon, G: r.g(i)}
	}
	return out
}

type indexFile struct {
	Version int       `json:"v"`
	Card    string    `json:"card"`
	Recs    []*idxRec `json:"recs"`
}

type placeIndex struct {
	card *Card
	key  string
	path string // "" = not saved
	act  *cardActivity
	// extra gives more positions to search (drives known only from the DVR's tracking
	// reports, keyed "route:<start>"); may be nil.
	extra func() []*idxRec
	// fixLog gives the location log's verdict on GPS fixes (nofix.go), nil until the log
	// has been read; may itself be nil.
	fixLog func() fixVerdict

	mu       sync.RWMutex
	recs     map[string]*idxRec // by recording key
	byKey    map[string]*Recording
	prio     []*Recording // indexed first (the drive being watched)
	lastSave time.Time
	running  bool
	stopped  bool // the card is being closed: never start again
	err      string

	cancel context.CancelFunc
	done   chan struct{}
}

// next gives the next recording to index: the ones asked for first, then newest first (recs),
// or nil when all are done.
func (x *placeIndex) next(recs []*Recording) *Recording {
	x.mu.RLock()
	defer x.mu.RUnlock()
	for _, list := range [][]*Recording{x.prio, recs} {
		for _, r := range list {
			if _, have := x.recs[recKey(r)]; !have {
				return r
			}
		}
	}
	return nil
}

// prefer has rs indexed before the rest (the drive being watched: its speed curve, map
// and faint lines then come from the index).
func (x *placeIndex) prefer(rs []*Recording) {
	x.mu.Lock()
	x.prio = rs
	x.mu.Unlock()
}

// add stores a recording's positions (leaving out those without a GPS fix) and saves now
// and then: at most once a minute, the whole index being rewritten each time.
func (x *placeIndex) add(k string, rec *idxRec) {
	rec.dropNoFix() // positions the DVR wrote without a GPS fix (nofix.go)
	x.mu.Lock()
	if _, have := x.recs[k]; have {
		x.mu.Unlock()
		return
	}
	x.recs[k] = rec
	due := time.Since(x.lastSave) > time.Minute
	if due {
		x.lastSave = time.Now()
	}
	x.mu.Unlock()
	if due {
		x.save()
	}
}

// addTrack stores a track read from the card for playing (the same positions the indexer
// reads), so the indexer needn't read them again.
func (x *placeIndex) addTrack(r *Recording, pts []TrackPoint) {
	k := recKey(r)
	if _, ok := x.byKey[k]; !ok {
		return
	}
	rec := &idxRec{Key: k, Start: r.Start.Unix()}
	for _, p := range pts {
		rec.P = append(rec.P, int32(p.Offset), int32(math.Round(p.Lat*1e6)), int32(math.Round(p.Lon*1e6)), int32(p.Speed), int32(p.Heading),
			int32(p.G[0]), int32(p.G[1]), int32(p.G[2]))
	}
	x.add(k, rec)
}

func recKey(r *Recording) string {
	mask := 0
	for _, c := range r.Cameras {
		mask |= 1 << c
	}
	// The end sector is 0 while a recording is still being made; once it's finished, the
	// key changes and the whole recording is read again.
	return fmt.Sprintf("%d-%d-%s-%x", r.StartSector, r.EndSector, r.Start.Format("20060102150405"), mask)
}

// cardKey names a card's saved index: its capacity and layout from the DVR header, and
// the vehicle label, so the same card is recognised however it was opened.
func cardKey(c *Card) string {
	h := sha256.New()
	if b := c.header; len(b) >= 20 {
		h.Write(b[:20])
	}
	labels := map[string]int{}
	best := ""
	for _, r := range c.Recordings {
		labels[r.Label]++
		if labels[r.Label] > labels[best] {
			best = r.Label
		}
	}
	h.Write([]byte(best))
	return hex.EncodeToString(h.Sum(nil))[:20]
}

func newPlaceIndex(c *Card, dir string, act *cardActivity) *placeIndex {
	x := &placeIndex{card: c, key: cardKey(c), act: act, recs: map[string]*idxRec{}, byKey: map[string]*Recording{}}
	for _, r := range c.Recordings {
		x.byKey[recKey(r)] = r
	}
	if dir != "" && !c.partial() { // a partial copy doesn't save (Card.partial)
		x.path = filepath.Join(dir, x.key+".json.gz")
		x.load()
	}
	return x
}

func (x *placeIndex) load() {
	f, err := os.Open(x.path)
	if err != nil {
		return
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return
	}
	var file indexFile
	if json.NewDecoder(zr).Decode(&file) != nil || file.Version != indexVersion || file.Card != x.key {
		return
	}
	for _, r := range file.Recs {
		if _, ok := x.byKey[r.Key]; ok && len(r.P)%idxW == 0 { // gone from the card: dropped
			r.dropNoFix() // saved before these were left out
			x.recs[r.Key] = r
		}
	}
}

func (x *placeIndex) save() {
	if x.path == "" {
		return
	}
	x.mu.RLock()
	file := indexFile{Version: indexVersion, Card: x.key}
	for _, r := range x.recs {
		file.Recs = append(file.Recs, r)
	}
	x.mu.RUnlock()
	sort.Slice(file.Recs, func(i, j int) bool { return file.Recs[i].Start < file.Recs[j].Start })
	if err := os.MkdirAll(filepath.Dir(x.path), 0o700); err != nil {
		log.Printf("location index: %v", err)
		return
	}
	tmp := x.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		log.Printf("location index: %v", err)
		return
	}
	zw := gzip.NewWriter(f)
	err = json.NewEncoder(zw).Encode(file)
	if e := zw.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, x.path)
	}
	if err != nil {
		os.Remove(tmp)
		log.Printf("location index: %v", err)
	}
}

type indexStatus struct {
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Running bool   `json:"running"`
	Percent int    `json:"percent"`
	Points  int    `json:"points"`
	Error   string `json:"error,omitempty"`
}

func (x *placeIndex) status() indexStatus {
	x.mu.RLock()
	defer x.mu.RUnlock()
	st := indexStatus{Done: len(x.recs), Total: len(x.byKey), Running: x.running, Error: x.err}
	for _, r := range x.recs {
		st.Points += r.n()
	}
	if st.Total > 0 {
		st.Percent = st.Done * 100 / st.Total
		if st.Done < st.Total && st.Percent == 100 {
			st.Percent = 99
		}
	} else {
		st.Percent = 100
	}
	return st
}

// start begins (or resumes) indexing in the background; it does nothing if it's running
// or complete.
func (x *placeIndex) start() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.running || x.stopped || len(x.recs) >= len(x.byKey) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	x.cancel, x.done, x.running, x.err = cancel, make(chan struct{}), true, ""
	go x.run(ctx, x.done)
}

// stop ends indexing, waits for its last read to finish, and saves what it has.
func (x *placeIndex) stop() {
	x.mu.Lock()
	x.stopped = true // a request that got this index just before can't restart it
	cancel, done := x.cancel, x.done
	x.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (x *placeIndex) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	defer func() {
		x.mu.Lock()
		x.running = false // cancel and done stay, so stop also waits for the save below
		x.mu.Unlock()
		x.save()
	}()
	// Newest first: recent trips are the likeliest searches.
	recs := append([]*Recording(nil), x.card.Recordings...)
	sort.Slice(recs, func(i, j int) bool { return recs[i].Start.After(recs[j].Start) })
	x.mu.Lock()
	x.lastSave = time.Now()
	x.mu.Unlock()
	reads := 0
	buf := make([]byte, sectorSize)
	for {
		r := x.next(recs)
		if r == nil {
			break
		}
		k := recKey(r)
		if !x.act.throttle(ctx, reads) {
			return
		}
		x.card.measure(r)
		rec := &idxRec{Key: k, Start: r.Start.Unix()}
		lastT := int64(-1 << 62)
		for i := 0; i < r.nPackets; i += indexStride {
			reads++
			if !x.act.throttle(ctx, reads) {
				return
			}
			n, err := x.card.f.ReadAt(buf, int64(uint64(r.StartSector)+uint64(i)*packetSectors)*sectorSize)
			if n < 64 {
				if err != nil {
					break
				}
				continue
			}
			t, ok := parseTime(buf[2:8])
			if !ok || t.Before(r.Start.Add(-time.Minute)) {
				continue
			}
			lat, lon, kmh, hdg, ok := parseGPS(buf)
			if !ok || t.Unix() == lastT {
				continue
			}
			lastT = t.Unix()
			g := parseG(buf)
			rec.P = append(rec.P, int32(t.Unix()-rec.Start), int32(math.Round(lat*1e6)), int32(math.Round(lon*1e6)), int32(kmh), int32(hdg),
				int32(g[0]), int32(g[1]), int32(g[2]))
		}
		x.add(k, rec)
	}
}

// snapshot returns the indexed recordings with positions, oldest first. A recording made
// with no GPS fix at all is left out: its one position isn't where the vehicle was (so is
// one that may have been, until the location log has been read).
func (x *placeIndex) snapshot() []*idxRec {
	var log fixVerdict
	check := x.fixLog != nil
	if check {
		log = x.fixLog()
	}
	x.mu.RLock()
	out := make([]*idxRec, 0, len(x.recs))
	for _, r := range x.recs {
		if r.n() > 0 && !(check && notShown(r.fixes(), log)) {
			out = append(out, r)
		}
	}
	x.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

func (x *placeIndex) recording(key string) *Recording { return x.byKey[key] }

// Saved indexes on disk (Settings shows their size and can remove them).
func indexDirSize(dir string) (n int64) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && (strings.HasSuffix(e.Name(), ".json.gz") || strings.HasSuffix(e.Name(), ".reports.gz")) {
			n += info.Size()
		}
	}
	return n
}

func clearIndexDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".json.gz") || strings.HasSuffix(n, ".json.gz.tmp") || strings.HasSuffix(n, ".reports.gz") || strings.HasSuffix(n, ".reports.gz.tmp") {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
