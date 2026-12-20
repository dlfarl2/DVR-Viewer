package dvr

// GPS track of a recording. Every 64 KiB packet header carries the recorder's GPS fix:
//   [12..20] latitude  "DDMM.MMMM"  [21] 'N' or 'S'
//   [22..31] longitude "DDDMM.MMMM" [32] 'E' or 'W'
//   [34]     speed, km/h
//   [51]     heading / 2 (degrees)
// (Layout from the vendor's DvrPlayer web player; speeds and headings checked against the
// distance and direction travelled between fixes.)

import (
	"context"
	"errors"
	"math"
	"strconv"
	"sync"
)

type TrackPoint struct {
	Time    string  `json:"t"`   // recorder clock, "2006-01-02 15:04:05"
	Offset  float64 `json:"o"`   // seconds from the start of the recording
	Lat     float64 `json:"lat"` // degrees, + north
	Lon     float64 `json:"lon"` // degrees, + east
	Speed   int     `json:"kmh"` // km/h
	Heading int     `json:"hdg"` // degrees clockwise from north
	G       [3]int  `json:"g"`   // G-sensor: forward/back, sideways, vertical (signed, about 0.1 g a step)
}

// parseG reads the G-sensor's three axes from a packet header (bytes 52-54, signed).
func parseG(h []byte) [3]int {
	if len(h) < 55 {
		return [3]int{}
	}
	return [3]int{int(int8(h[52])), int(int8(h[53])), int(int8(h[54]))}
}

// parseGPS reads the fix from a packet header. ok is false when there's no valid fix.
func parseGPS(h []byte) (lat, lon float64, speed, heading int, ok bool) {
	if len(h) < 52 {
		return
	}
	la, err1 := strconv.ParseFloat(string(h[12:21]), 64)
	lo, err2 := strconv.ParseFloat(string(h[22:32]), 64)
	if err1 != nil || err2 != nil || (la == 0 && lo == 0) {
		return
	}
	lat = degMin(la)
	lon = degMin(lo)
	switch h[21] {
	case 'S':
		lat = -lat
	case 'N':
	default:
		return
	}
	switch h[32] {
	case 'W':
		lon = -lon
	case 'E':
	default:
		return
	}
	if math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return
	}
	return lat, lon, int(h[34]), int(h[51]) * 2 % 360, true
}

// degMin converts NMEA-style DDDMM.MMMM to decimal degrees.
func degMin(v float64) float64 {
	deg := math.Floor(v / 100)
	return deg + (v-deg*100)/60
}

var trackCache sync.Map // *Recording -> []TrackPoint

// trackStride samples every 8th packet (about one fix per second at this recorder's
// data rate), reading only each sampled packet's first sector.
const trackStride = 8

// Track returns the GPS fixes of a recording, at most one per second.
func (c *Card) Track(id int) ([]TrackPoint, error) {
	return c.TrackCtx(context.Background(), id, nil)
}

// TrackCtx is Track that gives up when ctx ends (the viewer has moved on) and calls touch
// now and then while it reads, so background readers keep out of its way.
func (c *Card) TrackCtx(ctx context.Context, id int, touch func()) ([]TrackPoint, error) {
	r, ok := c.byID[id]
	if !ok {
		return nil, errors.New("no such recording")
	}
	if v, ok := trackCache.Load(r); ok {
		return v.([]TrackPoint), nil
	}
	c.measure(r)
	pts := []TrackPoint{}
	last := ""
	for i, n := 0, 0; i < r.nPackets; i, n = i+trackStride, n+1 {
		if n%64 == 0 {
			if ctx.Err() != nil {
				return nil, ctx.Err() // not cached: it isn't the whole track
			}
			if touch != nil {
				touch()
			}
		}
		h, err := c.readSectors(uint64(r.StartSector)+uint64(i)*packetSectors, 1)
		if err != nil {
			break
		}
		t, ok := parseTime(h[2:8])
		if !ok || t.Before(r.Start.Add(-60e9)) {
			continue
		}
		lat, lon, kmh, hdg, ok := parseGPS(h)
		if !ok {
			continue
		}
		ts := t.Format("2006-01-02 15:04:05")
		if ts == last {
			continue
		}
		last = ts
		pts = append(pts, TrackPoint{Time: ts, Offset: t.Sub(r.Start).Seconds(),
			Lat: round6(lat), Lon: round6(lon), Speed: kmh, Heading: hdg, G: parseG(h)})
	}
	trackCache.Store(r, pts)
	return pts, nil
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }
