package dvr

// Sound. Each camera's connection to the recorder carries its own sound input (the
// recorder manual: "4 Channels Independent AHD Input"), so a recording can have sound from
// none, one or several cameras. A camera's sound rides in its own video packets. As in the
// recorder's own playback software, one camera's sound is played at a time.

// soundScan is how many packets from a recording's start are checked for sound: every
// camera's packets come round well within that.
const soundScan = 80

// soundCams lists the cameras whose packets carry sound in recording r (0-based).
func (c *Card) soundCams(r *Recording) []int {
	r.soundOnce.Do(func() {
		c.measure(r)
		seen := map[int]bool{}
		for i := 0; i < r.nPackets && i < soundScan; i++ {
			p, ok := c.readPacket(r, i)
			if ok && len(p.audio) >= 324 && !seen[p.camera] {
				seen[p.camera] = true
				r.sound = append(r.sound, p.camera)
			}
		}
		sortInts(r.sound)
	})
	return r.sound
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// sound is which camera's sound goes into an export.
type sound struct {
	On  bool
	Cam int  // the chosen camera (0-based); -1: the first camera with sound
	Own bool // each camera's file takes its own sound if it has any (separate files)
}

// source is the camera whose sound goes into cam's file, given the cameras with sound
// (has); -1 for none.
func (s sound) source(cam int, has []int) int {
	if !s.On || len(has) == 0 {
		return -1
	}
	in := func(x int) bool {
		for _, h := range has {
			if h == x {
				return true
			}
		}
		return false
	}
	if s.Own && in(cam) {
		return cam
	}
	if s.Cam >= 0 && in(s.Cam) {
		return s.Cam
	}
	return has[0]
}
