package dvr

// Reader for Teswell-format MDVR SD cards (as used by DvrPlayer V2.37).
//
// Layout (all sector numbers are 512-byte sectors from the start of the card):
//   - Master header, usually at sector 20480000 (see headerSectors). Bytes 0-6 = "Teswell".
//     Byte 511 = storage mode. Mode 1: file-table sector = u32 @36, file count = u16 @44.
//     Mode 2: file-table sector = u32 @64, file count = u16 @80.
//   - File table: one 32-byte entry per recording.
//     [3] type (1 = encrypted, skipped), [4..5] camera bitmask,
//     [6..11] start time (year-1900, month, day, hour, minute, second),
//     [12..15] start sector (LE), [16..19] end sector (LE, 0 while still recording),
//     [20..27] vehicle/plate label.
//   - Recording data: consecutive 64 KiB packets (128 sectors). Packet header (64 bytes):
//     [0..1] sequence, [2..7] time, [8] camera index (0-based),
//     [10..11] audio byte count (LE). Video (H.264 or H.265, Annex B) = bytes [64 : 65536-audio].

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"sync"
	"time"
)

const (
	sectorSize    = 512
	packetSize    = 64 * 1024
	packetSectors = packetSize / sectorSize
	packetHdrLen  = 64
	maxRecHours   = 12
)

var errNotTeswell = errors.New("no Teswell DVR data found on this source")

// headerSectors are where a master header can be, tried in this order as the vendor's
// DvrPlayer does: the first one that starts "Teswell" is used. SD cards seen so far have
// it at 20480000; the others are read from DvrPlayer and not yet seen on a card.
var headerSectors = []uint64{0, 204800, 20480000, 512000000}

// findHeader finds the master header on a disk and returns its sector and contents.
// Positions past the end of the disk or that can't be read are skipped.
func findHeader(f io.ReaderAt) (uint64, []byte, error) {
	var firstErr error
	for _, s := range headerSectors {
		buf := make([]byte, sectorSize)
		n, err := f.ReadAt(buf, int64(s)*sectorSize)
		if n == len(buf) && string(buf[:7]) == "Teswell" {
			return s, buf, nil
		}
		if err != nil && n < len(buf) && firstErr == nil && s == 20480000 {
			firstErr = err // the usual place couldn't be read: say why
		}
	}
	if firstErr != nil {
		return 0, nil, firstErr
	}
	return 0, nil, errNotTeswell
}

type Recording struct {
	ID          int       `json:"id"`
	Start       time.Time `json:"-"`
	StartText   string    `json:"start"`
	Day         string    `json:"day"`
	Cameras     []int     `json:"cameras"` // 0-based camera indexes
	StartSector uint32    `json:"-"`
	EndSector   uint32    `json:"-"` // 0 = unknown (still recording when the card was removed)
	Label       string    `json:"label,omitempty"`
	// Kind is the recording type from the recording list: 1 normal, 2 alarm (G-sensor,
	// speed limit or motion), 3 cut short by a power failure, 6 alarm while recording all
	// the time (see docs/FORMAT.md).
	Kind int `json:"kind"`
	// Alarm: made because of an alarm (Kind 2 or 6, or 3 when the log says so).
	Alarm bool `json:"alarm,omitempty"`
	// Locked: kept by the recorder from being recorded over (see lockedRecordings).
	Locked bool `json:"locked,omitempty"`

	once     sync.Once
	nPackets int       // number of 64 KiB packets in this recording
	endTime  time.Time // time of the last packet

	soundOnce sync.Once
	sound     []int // cameras with sound (see soundCams)
}

type Card struct {
	Path       string
	f          DiskReader
	Recordings []*Recording
	byID       map[int]*Recording
	header     []byte // the master header sector (storage mode 1 holds the log and report pointers)
	hdrSector  uint64 // where the master header was found (see headerSectors)
}

func OpenCard(path string) (*Card, error) {
	f, err := OpenSource(path)
	if err != nil {
		return nil, err
	}
	return NewCard(f, path)
}

// NewCard reads the recording list from an already opened source. name is shown to the
// user. On error the source is closed.
func NewCard(f DiskReader, name string) (*Card, error) {
	c := &Card{Path: name, f: f, byID: map[int]*Recording{}}
	if err := c.loadIndex(); err != nil {
		f.Close()
		return nil, err
	}
	return c, nil
}

func (c *Card) Close() {
	c.f.Close()
	// What was kept from it in memory (tracks, the DVR log, video facts).
	for _, r := range c.Recordings {
		trackCache.Delete(r)
	}
	logCache.Delete(c)
	factsCache.Delete(c)
}

// readSectors reads whole sectors; offsets and lengths stay sector-aligned so the
// same code works on raw devices (/dev/rdiskN, \\.\PhysicalDriveN) and image files.
func (c *Card) readSectors(sector uint64, count int) ([]byte, error) {
	buf := make([]byte, count*sectorSize)
	n, err := c.f.ReadAt(buf, int64(sector)*sectorSize)
	if n == len(buf) {
		return buf, nil
	}
	if err == nil {
		err = errors.New("short read")
	}
	return buf[:n], err
}

func HasTeswellHeader(path string) (bool, error) {
	f, err := OpenSource(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return IsTeswell(f)
}

// IsTeswell reports whether an opened disk holds a Teswell DVR card.
func IsTeswell(f io.ReaderAt) (bool, error) {
	_, _, err := findHeader(f)
	if errors.Is(err, errNotTeswell) {
		return false, nil
	}
	return err == nil, err
}

func (c *Card) loadIndex() error {
	hs, h, err := findHeader(c.f)
	if errors.Is(err, errNotTeswell) {
		return err
	}
	if err != nil {
		return fmt.Errorf("could not read the DVR header: %w", err)
	}
	c.hdrSector, c.header = hs, h
	var tableSector uint32
	var count int
	switch h[511] {
	case 1:
		tableSector = binary.LittleEndian.Uint32(h[36:])
		count = int(binary.LittleEndian.Uint16(h[44:]))
	case 2:
		tableSector = binary.LittleEndian.Uint32(h[64:])
		count = int(binary.LittleEndian.Uint16(h[80:]))
	default:
		return fmt.Errorf("unsupported storage mode %d", h[511])
	}
	// The header's count covers the current pass over the card. After the card fills and
	// starts recording over itself, entries from the previous pass remain in the table
	// right after these; they're still playable unless overwritten, so read on until the
	// entries stop looking valid. Recordings whose data was overwritten are dropped later.
	const chunkSectors = 64 // 1024 entries
	var table []byte
	for len(table) < 65535*32 {
		buf, err := c.readSectors(uint64(tableSector)+uint64(len(table)/sectorSize), chunkSectors)
		if err != nil && len(table) == 0 {
			return fmt.Errorf("could not read the recording list: %w", err)
		}
		table = append(table, buf...)
		if len(table) < count*32 || err != nil {
			if err != nil {
				break
			}
			continue
		}
		last := table[len(table)-32:]
		if _, ok := parseTime(last[6:12]); !ok {
			break
		}
	}
	var maxCurrent uint32
	for i := 0; (i+1)*32 <= len(table); i++ {
		e := table[i*32 : i*32+32]
		t, ok := parseTime(e[6:12])
		if !ok {
			if i < count {
				continue
			}
			break // end of the older entries
		}
		if e[3] == 1 {
			continue // encrypted
		}
		start := binary.LittleEndian.Uint32(e[12:])
		end := binary.LittleEndian.Uint32(e[16:])
		if uint64(start) <= c.hdrSector || (end != 0 && end < start) {
			continue
		}
		if i < count {
			if start > maxCurrent {
				maxCurrent = start
			}
		} else if start <= maxCurrent {
			continue // area since reused by newer recordings
		}
		c.Recordings = append(c.Recordings, newRecording(e, t))
	}
	if h[511] == 1 {
		c.Recordings = append(c.Recordings, c.lockedRecordings()...)
		c.markCutAlarms()
	}
	sort.Slice(c.Recordings, func(i, j int) bool { return c.Recordings[i].Start.Before(c.Recordings[j].Start) })
	for i, r := range c.Recordings {
		r.ID = i
		r.StartText = r.Start.Format("2006-01-02 15:04:05")
		r.Day = r.Start.Format("2006-01-02")
		c.byID[i] = r
	}
	return nil
}

// newRecording makes a Recording from a recording-list entry e that starts at t.
func newRecording(e []byte, t time.Time) *Recording {
	var cams []int
	for b := 0; b < 8; b++ {
		if e[4]&(1<<b) != 0 {
			cams = append(cams, b)
		}
		if e[5]&(1<<b) != 0 {
			cams = append(cams, 8+b)
		}
	}
	sort.Ints(cams)
	label := string(bytes.TrimRight(bytes.Trim(e[22:28], "\x00"), "\x00"))
	return &Recording{
		Start: t, StartSector: binary.LittleEndian.Uint32(e[12:]), EndSector: binary.LittleEndian.Uint32(e[16:]),
		Cameras: cams, Label: label, Kind: int(e[2]), Alarm: e[2] == 2 || e[2] == 6,
	}
}

// lockedRecordings reads the locked recordings (see docs/FORMAT.md, "Locked recordings"):
// in storage mode 1, master-header bytes 81-84 point to a second header laid out like the
// first, with its own recording list. The recorder keeps these from being recorded over
// (an alarm's video, when its alarm is set to lock). Ones already in the main list are
// only marked.
func (c *Card) lockedRecordings() []*Recording {
	ls := uint64(binary.LittleEndian.Uint32(c.header[81:85]))
	if ls == 0 || ls == c.hdrSector {
		return nil
	}
	lh, err := c.readSectors(ls, 1)
	if err != nil || string(lh[:7]) != "Teswell" {
		return nil
	}
	list := uint64(binary.LittleEndian.Uint32(lh[36:]))
	n := int(binary.LittleEndian.Uint16(lh[44:]))
	if list == 0 || n == 0 {
		return nil
	}
	table, err := c.readSectors(list, (n*32+sectorSize-1)/sectorSize)
	if err != nil {
		return nil
	}
	have := map[uint32]*Recording{}
	for _, r := range c.Recordings {
		have[r.StartSector] = r
	}
	var out []*Recording
	for i := 0; i < n; i++ {
		e := table[i*32 : i*32+32]
		t, ok := parseTime(e[6:12])
		start, end := binary.LittleEndian.Uint32(e[12:]), binary.LittleEndian.Uint32(e[16:])
		if !ok || e[3] == 1 || start == 0 || uint64(start) == ls || (end != 0 && end < start) {
			continue
		}
		if r := have[start]; r != nil {
			r.Locked = true
			continue
		}
		r := newRecording(e, t)
		r.Locked = true
		have[start] = r
		out = append(out, r)
	}
	return out
}

// markCutAlarms finds the alarm recordings among those cut short by a power failure: the
// recorder gives those type 3 when it starts again, whatever they were, but its log still
// has the category (as Kind) each recording started with.
func (c *Card) markCutAlarms() {
	var cut []*Recording
	for _, r := range c.Recordings {
		if r.Kind == 3 {
			cut = append(cut, r)
		}
	}
	if len(cut) == 0 {
		return
	}
	began := map[string]bool{}
	for _, e := range c.DVRLog() {
		if e.Msg == 2 && (e.Cat == 2 || e.Cat == 6) { // start record, for an alarm
			began[e.Time] = true
		}
	}
	for _, r := range cut {
		for d := -1; d <= 1; d++ { // the log can be a second off the recording list
			if began[r.Start.Add(time.Duration(d)*time.Second).Format(timeLayout)] {
				r.Alarm = true
			}
		}
	}
}

func parseTime(b []byte) (time.Time, bool) {
	y, mo, d, h, mi, s := int(b[0])+1900, int(b[1]), int(b[2]), int(b[3]), int(b[4]), int(b[5])
	if y < 2000 || mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || s > 59 {
		return time.Time{}, false
	}
	// Times are the recorder's clock; shown as-is (no time-zone conversion).
	return time.Date(y, time.Month(mo), d, h, mi, s, 0, time.UTC), true
}

type packet struct {
	time   time.Time
	camera int
	fps    int
	video  []byte
	audio  []byte // G.711 A-law, 8 kHz mono, in 324-byte blocks (4-byte header + 320 samples)
}

func parsePacket(p []byte) (packet, bool) {
	if len(p) < packetSize {
		return packet{}, false
	}
	t, ok := parseTime(p[2:8])
	if !ok {
		return packet{}, false
	}
	audio := int(binary.LittleEndian.Uint16(p[10:]))
	if audio > packetSize-packetHdrLen {
		return packet{}, false
	}
	fps := int(p[35])
	if fps < 1 || fps > 60 {
		fps = 25
	}
	return packet{time: t, camera: int(p[8]), fps: fps, video: p[packetHdrLen : packetSize-audio],
		audio: p[packetSize-audio:]}, true
}

func (c *Card) readPacket(r *Recording, i int) (packet, bool) {
	buf, err := c.readSectors(uint64(r.StartSector)+uint64(i)*packetSectors, packetSectors)
	if err != nil {
		return packet{}, false
	}
	return parsePacket(buf)
}

// belongs reports whether packet i is valid data for recording r.
func (c *Card) belongs(r *Recording, i int) (packet, bool) {
	p, ok := c.readPacket(r, i)
	if !ok || p.time.Before(r.Start.Add(-time.Minute)) || p.time.After(r.Start.Add(maxRecHours*time.Hour)) {
		return packet{}, false
	}
	return p, true
}

// measure works out how many packets the recording has and when it ends.
func (c *Card) measure(r *Recording) {
	r.once.Do(func() {
		n := 0
		if _, ok := c.belongs(r, 0); !ok {
			// Data no longer there (overwritten, or outside a partial card image).
		} else if r.EndSector != 0 {
			n = int((r.EndSector - r.StartSector + 1) / packetSectors)
		} else {
			// Still open when the card was removed: gallop forward, then binary search.
			{
				lo, hi := 0, 1
				for hi < 1<<20 {
					if _, ok := c.belongs(r, hi); !ok {
						break
					}
					lo, hi = hi, hi*2
				}
				for hi-lo > 1 {
					mid := (lo + hi) / 2
					if _, ok := c.belongs(r, mid); ok {
						lo = mid
					} else {
						hi = mid
					}
				}
				n = lo + 1
			}
		}
		// Back past any unreadable tail packets: a binary search between the first packet
		// (readable) and the last, so a damaged end entry can't mean millions of reads.
		if n > 0 {
			if p, ok := c.belongs(r, n-1); ok {
				r.endTime = p.time
			} else {
				lo, hi := 0, n-1 // lo readable, hi not
				for hi-lo > 1 {
					mid := lo + (hi-lo)/2
					if _, ok := c.belongs(r, mid); ok {
						lo = mid
					} else {
						hi = mid
					}
				}
				n = lo + 1
				if p, ok := c.belongs(r, lo); ok {
					r.endTime = p.time
				} else {
					n = 0
				}
			}
		}
		r.nPackets = n
		if n == 0 {
			r.endTime = r.Start
		}
	})
}

type RecordingInfo struct {
	*Recording
	End       string  `json:"end"`
	Duration  float64 `json:"duration"`  // seconds
	Available bool    `json:"available"` // false if the video data is no longer there
}

func (c *Card) Info(id int) (*RecordingInfo, error) {
	r, ok := c.byID[id]
	if !ok {
		return nil, errors.New("no such recording")
	}
	c.measure(r)
	return &RecordingInfo{Recording: r, End: r.endTime.Format("2006-01-02 15:04:05"),
		Duration: r.endTime.Sub(r.Start).Seconds(), Available: r.nPackets > 0}, nil
}

// seekPacket returns the first packet index whose time is >= target.
func (c *Card) seekPacket(r *Recording, target time.Time) int {
	lo, hi := 0, r.nPackets
	for lo < hi {
		mid := (lo + hi) / 2
		p, ok := c.readPacket(r, mid)
		if ok && p.time.Before(target) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// A camera's video is H.264 or H.265, whichever the recorder was set to ("Code Fmt").
const (
	codecH264 = "H.264"
	codecH265 = "H.265"
)

// keyCodes are the start codes a keyframe's parameter sets begin with: the SPS in H.264,
// the VPS in H.265. Neither pattern can come up in the other format's video (0x67 and 0x40
// would be unused NAL types there).
var keyCodes = []struct {
	codec string
	code  []byte
}{
	{codecH264, []byte{0, 0, 1, 0x67}},
	{codecH265, []byte{0, 0, 1, 0x40, 0x01}},
}

// findKey finds the first place in b where decoding can start: the start code of a
// keyframe's first parameter set, and the video's format. It gives -1 if there is none.
func findKey(b []byte) (int, string) {
	best, codec := -1, ""
	for _, k := range keyCodes {
		if i := bytes.Index(b, k.code); i >= 0 && (best < 0 || i < best) {
			best, codec = i, k.codec
		}
	}
	if best > 0 && b[best-1] == 0 { // a 4-byte start code
		best--
	}
	return best, codec
}

// Stream writes the video of one or more cameras from offset seconds into the
// recording, read in a single pass over the card. Each camera starts at its own first
// keyframe. write receives frames:
//
//	'S' camera's first frame time, frame rate and format ("2006-01-02 15:04:05|25|H.264"),
//	    sent before its first 'V'
//	'V' H.264 or H.265 (Annex B) data for that camera
//	'A' sound (A-law) recorded with that camera, once any camera has started
//
// onStart is called once, before anything is written, with the time and frame rate of
// the first camera to start. speed is the playback speed (1 = normal; 2 or 4 send faster).
func (c *Card) Stream(id int, cameras []int, offset, speed float64, onStart func(time.Time, int) error, write func(kind byte, cam int, b []byte) error) error {
	r, ok := c.byID[id]
	if !ok {
		return errors.New("no such recording")
	}
	want := map[int]bool{}
	for _, cam := range cameras {
		want[cam] = true
	}
	if len(want) == 0 {
		return errors.New("no camera chosen")
	}
	c.measure(r)
	i := c.seekPacket(r, r.Start.Add(time.Duration(offset*float64(time.Second))))
	started := map[int]bool{}
	any := false
	// Pace the stream: send a 10 s head start, then at most 1.5x real time (or a little
	// faster than the playback speed), so the browser isn't flooded with the whole
	// recording at once.
	rate := math.Max(1.5, speed*1.25)
	var firstTime time.Time
	var wallStart time.Time
	pace := func(t time.Time) {
		if firstTime.IsZero() {
			firstTime, wallStart = t, time.Now()
			return
		}
		ahead := t.Sub(firstTime) - 10*time.Second
		if allowed := time.Duration(float64(time.Since(wallStart)) * rate); ahead > allowed {
			time.Sleep(time.Duration(float64(ahead-allowed) / rate))
		}
	}
	const batch = 16 // packets per read (1 MiB)
	for i < r.nPackets {
		n := batch
		if i+n > r.nPackets {
			n = r.nPackets - i
		}
		buf, err := c.readSectors(uint64(r.StartSector)+uint64(i)*packetSectors, n*packetSectors)
		if len(buf) < packetSize {
			if err != nil && !any {
				return err
			}
			return nil
		}
		for k := 0; k+packetSize <= len(buf); k += packetSize {
			p, ok := parsePacket(buf[k : k+packetSize])
			if !ok {
				continue
			}
			if want[p.camera] {
				v := p.video
				if !started[p.camera] {
					if s, codec := findKey(v); s >= 0 {
						if !any {
							if err := onStart(p.time, p.fps); err != nil {
								return err
							}
							any = true
						}
						started[p.camera] = true
						if err := write('S', p.camera, []byte(fmt.Sprintf("%s|%d|%s", p.time.Format("2006-01-02 15:04:05"), p.fps, codec))); err != nil {
							return err
						}
						v = v[s:]
					} else {
						v = nil
					}
				} else {
					pace(p.time)
				}
				if v != nil {
					if err := write('V', p.camera, v); err != nil {
						return err
					}
				}
			}
			// Sound rides in the packets of the camera it was recorded with; send it
			// whichever cameras are being watched (the viewer picks one to play).
			if any && len(p.audio) >= 324 {
				for q := 0; q+324 <= len(p.audio); q += 324 {
					if err := write('A', p.camera, p.audio[q+4:q+324]); err != nil {
						return err
					}
				}
			}
		}
		i += n
	}
	if !any {
		return errors.New("no video for this camera at that point")
	}
	return nil
}
