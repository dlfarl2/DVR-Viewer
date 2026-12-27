package dvr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

type ExportRequest struct {
	From   time.Time
	To     time.Time
	Camera int
	Audio  bool
}

const maxExportSpan = 4 * time.Hour

// recordingsIn returns the recordings that overlap [from, to], oldest first, skipping
// recordings whose data is no longer on the card. Only the recording that contains the
// start (the last one starting at or before it) and those starting inside the range can
// overlap, so only those are measured.
func (c *Card) recordingsIn(from, to time.Time) []*Recording {
	var cands []*Recording
	var before *Recording
	for _, r := range c.Recordings { // sorted by start time
		if r.Start.After(to) {
			break
		}
		if r.Start.After(from) {
			cands = append(cands, r)
		} else {
			before = r
		}
	}
	if before != nil {
		cands = append([]*Recording{before}, cands...)
	}
	var out []*Recording
	for _, r := range cands {
		c.measure(r)
		if r.nPackets == 0 || r.endTime.Before(from) {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

// Export writes one camera's video (and optionally its sound, or the first camera's with
// sound) between From and
// To as a QuickTime file. progress receives a fraction between 0 and 1.
func (c *Card) Export(ctx context.Context, req ExportRequest, w io.WriteSeeker, progress func(float64)) (frames int, err error) {
	res, err := c.exportCameras(ctx, []timeRange{{req.From, req.To}}, []int{req.Camera}, sound{On: req.Audio, Cam: -1, Own: true},
		map[int]io.WriteSeeker{req.Camera: w}, progress)
	if err != nil {
		return 0, err
	}
	return res[req.Camera].Frames, nil
}

// CameraExport describes one camera's file written by exportCameras.
type CameraExport struct {
	Codec  string // codecH264 or codecH265
	Frames int
	FPS    int
	// Start is when the camera's first frame was recorded, in seconds after the requested
	// start time, estimated to a fraction of a second from the packet's position among the
	// packets recorded in the same second. Used to line cameras up in a combined video.
	Start float64
	// Duration of each joined time range in this camera's file (for chapter markers).
	Segments []float64
}

// timeRange is a span of recorder time to export.
type timeRange struct{ From, To time.Time }

// errMixedCodecs: the recorder's video format was changed between the recordings chosen.
var errMixedCodecs = errors.New("some of these recordings are H.264 video and some H.265: export them separately")

// exportCameras writes several cameras' video in one pass over the card, one QuickTime file
// per camera. Several time ranges are joined one after another. Each file also gets sound
// (see sound.source) from its camera's first frame on, and picture and sound are lined up again
// at every join (recording boundary or time range), so they can't drift apart.
func (c *Card) exportCameras(ctx context.Context, segs []timeRange, cams []int, snd sound,
	out map[int]io.WriteSeeker, progress func(float64)) (map[int]*CameraExport, error) {
	if len(segs) == 0 {
		return nil, errors.New("nothing to export")
	}
	var length time.Duration
	for _, sg := range segs {
		if !sg.To.After(sg.From) {
			return nil, errors.New("the end time must be after the start time")
		}
		length += sg.To.Sub(sg.From)
	}
	if length > maxExportSpan {
		return nil, fmt.Errorf("clips can be at most %v long in total", maxExportSpan)
	}
	from := segs[0].From

	// Work out packet ranges first so progress can be reported.
	type span struct {
		r          *Recording
		first, end int
		seg        int
	}
	var spans []span
	total := 0
	for si, sg := range segs {
		for _, r := range c.recordingsIn(sg.From, sg.To) {
			first := 0
			if r.Start.Before(sg.From) {
				first = c.seekPacket(r, sg.From)
			}
			end := c.seekPacket(r, sg.To.Add(time.Second)) // packets up to and including To
			if end > first {
				spans = append(spans, span{r, first, end, si})
				total += end - first
			}
		}
	}
	if total == 0 {
		return nil, errors.New("no recordings with video in that time range")
	}

	type camState struct {
		mw        *movWriter
		fps       int
		split     nalSplitter
		asm       frameAssembler
		started   bool // within the current recording
		firstIdx  int  // global packet index of the first frame
		firstTime time.Time
		segs      []float64 // duration of each time range in the file
		segStart  float64   // file duration when the current time range began
	}
	st := map[int]*camState{}
	for _, cam := range cams {
		st[cam] = &camState{fps: 25, firstIdx: -1}
	}
	// Packets per recorded second, for sub-second start estimates.
	type secStat struct{ first, count int }
	secs := map[int64]*secStat{}
	idx := 0
	done := 0
	for si, sp := range spans {
		for _, cs := range st {
			cs.split, cs.asm, cs.started = nalSplitter{}, frameAssembler{}, false
		}
		// Whose sound each camera's file takes in this recording.
		src := map[int]int{}
		if snd.On {
			has := c.soundCams(sp.r)
			for _, cam := range cams {
				src[cam] = snd.source(cam, has)
			}
		}
		const batch = 16
		for i := sp.first; i < sp.end; i += batch {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			n := min(batch, sp.end-i)
			buf, _ := c.readSectors(uint64(sp.r.StartSector)+uint64(i)*packetSectors, n*packetSectors)
			for k := 0; k+packetSize <= len(buf); k += packetSize {
				p, ok := parsePacket(buf[k : k+packetSize])
				if !ok {
					continue
				}
				pi := idx
				idx++
				sec := p.time.Unix()
				if ss := secs[sec]; ss != nil {
					ss.count++
				} else {
					secs[sec] = &secStat{first: pi, count: 1}
				}
				if cs := st[p.camera]; cs != nil {
					v := p.video
					if !cs.started {
						if s, codec := findKey(v); s >= 0 {
							v = v[s:]
							cs.started = true
							cs.asm.codec = codec
							if cs.mw != nil && cs.mw.codec != codec {
								return nil, errMixedCodecs // one file holds one format
							}
							if cs.mw == nil {
								cs.fps = p.fps
								cs.firstIdx, cs.firstTime = pi, p.time
								mw, err := newMovWriter(out[p.camera], codec, cs.fps, snd.On, from)
								if err != nil {
									return nil, err
								}
								cs.mw = mw
							}
						} else {
							v = nil
						}
					}
					for _, nal := range cs.split.feed(v) {
						if f := cs.asm.add(nal); f != nil {
							if err := cs.mw.WriteFrame(f); err != nil {
								return nil, err
							}
						}
					}
				}
				if snd.On && len(p.audio) >= 324 {
					for cam, cs := range st {
						if cs.mw == nil || !cs.started || src[cam] != p.camera {
							continue // sound starts with this camera's picture
						}
						for q := 0; q+324 <= len(p.audio); q += 324 {
							if err := cs.mw.WriteAudio(p.audio[q+4 : q+324]); err != nil {
								return nil, err
							}
						}
					}
				}
			}
			done += n
			progress(float64(done) / float64(total))
		}
		// Finish each camera's last complete frame. The NAL unit still in the splitter has
		// no following start code, so it may be cut off: leave it out.
		lastOfSeg := si+1 == len(spans) || spans[si+1].seg != sp.seg
		for _, cs := range st {
			cs.split.flush()
			if f := cs.asm.take(); f != nil && cs.mw != nil {
				if err := cs.mw.WriteFrame(f); err != nil {
					return nil, err
				}
			}
			if cs.mw == nil {
				continue
			}
			// Line picture and sound up again before the next recording / time range.
			if err := cs.mw.AlignAV(); err != nil {
				return nil, err
			}
			if lastOfSeg {
				now := cs.mw.VideoSeconds()
				cs.segs = append(cs.segs, now-cs.segStart)
				cs.segStart = now
			}
		}
	}
	res := map[int]*CameraExport{}
	for _, cam := range cams {
		cs := st[cam]
		if cs.mw == nil {
			return nil, fmt.Errorf("camera %d has no video in that time range", cam+1)
		}
		if err := cs.mw.Close(); err != nil {
			return nil, err
		}
		start := cs.firstTime.Sub(from).Seconds()
		if ss := secs[cs.firstTime.Unix()]; ss != nil && ss.count > 0 {
			start += float64(cs.firstIdx-ss.first) / float64(ss.count)
		}
		res[cam] = &CameraExport{Frames: cs.mw.Frames(), FPS: cs.fps, Codec: cs.mw.codec, Start: start, Segments: cs.segs}
	}
	return res, nil
}
