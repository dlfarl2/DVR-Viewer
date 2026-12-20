package dvr

// Place names for place search, from OpenStreetMap's Nominatim service. Only the words
// the user typed and the rough area the vehicle drove in (a rectangle, to rank nearby
// places first) are sent; never the route or the recordings. Done
// here rather than in the page so the page's content security policy stays 'self' only.
// Nominatim's usage policy: at most one request a second, an identifying User-Agent, no
// search-as-you-type (the page only searches when asked), and results cached.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type place struct {
	Name    string  `json:"name"`    // short name ("Kroger")
	Address string  `json:"address"` // full display name
	Kind    string  `json:"kind"`    // e.g. "shop/supermarket"
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Area    string  `json:"area,omitempty"`  // id of its boundary or road lines
	Shape   string  `json:"shape,omitempty"` // "area" or "road" ("" = a point)

	geom *area
	road *road
}

type geocoder interface {
	search(ctx context.Context, q, lang string, box *[4]float64) ([]place, error)
}

var errGeocoder = errors.New("the place search service didn't answer")

type nominatim struct {
	base   string // https://nominatim.openstreetmap.org (tests use a fake server)
	agent  string
	client *http.Client

	mu    sync.Mutex
	last  time.Time
	cache map[string]cachedPlaces
}

type cachedPlaces struct {
	at     time.Time
	places []place
}

func newNominatim(version string) *nominatim {
	return &nominatim{
		base:   "https://nominatim.openstreetmap.org",
		agent:  "DVR-Viewer/" + version + " (+https://github.com/dlfarl2/DVR-Viewer)",
		client: &http.Client{Timeout: 15 * time.Second},
		cache:  map[string]cachedPlaces{},
	}
}

func (n *nominatim) search(ctx context.Context, q, lang string, box *[4]float64) ([]place, error) {
	out, err := n.query(ctx, q, lang, box, true)
	if err != nil || len(out) > 0 || box == nil {
		return out, err
	}
	// Nothing whose centre is near the routes: a big area (a county, a state) has its centre
	// far away. Look again anywhere, keeping areas that overlap where the vehicle drove.
	all, err := n.query(ctx, q, lang, box, false)
	if err != nil {
		return nil, err
	}
	const m = 0.05
	out = []place{}
	for _, p := range all {
		var b *[4]float64
		if p.geom != nil {
			b = &p.geom.box
		} else if p.road != nil {
			b = &p.road.box
		}
		if b != nil && b[0] <= box[2]+m && b[2] >= box[0]-m && b[1] <= box[3]+m && b[3] >= box[1]-m {
			out = append(out, p)
		}
	}
	return out, nil
}

func (n *nominatim) query(ctx context.Context, q, lang string, box *[4]float64, bounded bool) ([]place, error) {
	v := url.Values{}
	v.Set("q", q)
	v.Set("format", "jsonv2")
	v.Set("limit", "20")
	v.Set("addressdetails", "0")
	v.Set("namedetails", "1") // a road's name and route number, to find the rest of it
	// Boundaries of areas, simplified to within about 10 m (plenty to tell inside from out).
	v.Set("polygon_geojson", "1")
	v.Set("polygon_threshold", "0.0001")
	if lang != "" {
		v.Set("accept-language", lang)
	}
	if box != nil {
		// Places near where the vehicle drove (with a margin of about 5 km) first; only
		// those when bounded.
		const m = 0.05
		v.Set("viewbox", fmt.Sprintf("%.5f,%.5f,%.5f,%.5f", box[1]-m, box[2]+m, box[3]+m, box[0]-m))
		if bounded {
			v.Set("bounded", "1")
		}
	}
	key := v.Encode()
	n.mu.Lock()
	if c, ok := n.cache[key]; ok && time.Since(c.at) < 24*time.Hour {
		n.mu.Unlock()
		return c.places, nil
	}
	// One request a second at most, across the whole app.
	wait := time.Until(n.last.Add(time.Second))
	n.last = time.Now().Add(max(wait, 0))
	n.mu.Unlock()
	if wait > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}

	req, err := http.NewRequestWithContext(ctx, "GET", n.base+"/search?"+key, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", n.agent)
	resp, err := n.client.Do(req)
	if err != nil {
		return nil, errGeocoder
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%w (%s)", errGeocoder, resp.Status)
	}
	var raw []struct {
		Name        string            `json:"name"`
		DisplayName string            `json:"display_name"`
		Category    string            `json:"category"`
		Type        string            `json:"type"`
		Lat         string            `json:"lat"`
		Lon         string            `json:"lon"`
		GeoJSON     json.RawMessage   `json:"geojson"`
		Names       map[string]string `json:"namedetails"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&raw); err != nil { // boundaries can be large
		return nil, errGeocoder
	}
	out := []place{}
	for _, r := range raw {
		lat, e1 := strconv.ParseFloat(r.Lat, 64)
		lon, e2 := strconv.ParseFloat(r.Lon, 64)
		if e1 != nil || e2 != nil {
			continue
		}
		name := r.Name
		if name == "" {
			name, _, _ = strings.Cut(r.DisplayName, ",")
		}
		p := place{Name: name, Address: r.DisplayName, Kind: r.Category + "/" + r.Type, Lat: lat, Lon: lon, geom: parseArea(r.GeoJSON)}
		if p.geom == nil {
			if lines := parseLines(r.GeoJSON); lines != nil {
				p.road = newRoad(lines, r.Names["name"], r.Names["ref"])
			}
		}
		out = append(out, p)
	}
	n.mu.Lock()
	if len(n.cache) > 500 {
		n.cache = map[string]cachedPlaces{}
	}
	n.cache[key] = cachedPlaces{at: time.Now(), places: out}
	n.mu.Unlock()
	return out, nil
}
