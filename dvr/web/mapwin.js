'use strict';
// The map in its own window (dvr/mapsync.go): the route of what DVR Viewer is playing,
// the rest of its drive, and an arrow that follows playback, with the same three views as
// the viewer's map (Drive, Recording, Close; its own choice, kept by this browser).
// Everything it shows, its labels included (in the viewer's language), comes from the
// viewer through the server.

const $ = (id) => document.getElementById(id);
const st = { scene: null, map: null, tiles: null, tilesUrl: '', layers: null, route: null, drive: null, played: null, car: null,
  driveKey: null, recKey: null, lastHdg: null, lastPos: null, paused: false, auto: 0, zoomWant: null, connected: false };
let str = { lost: 'DVR Viewer has closed, or this map lost touch with it. Open the map again from DVR Viewer.', waiting: 'Play a recording in DVR Viewer to see its route here.' };

const VIEWS = ['drive', 'rec', 'close'];
const view = () => { try { const v = localStorage.getItem('mapwinView'); if (VIEWS.includes(v)) return v; } catch { /* none kept */ } return 'drive'; };
const GAP = 4; // seconds between positions beyond which the GPS had no fix
const PLAYED = { color: '#1a5fb4', weight: 5, opacity: 0.95, interactive: false };
const TOCOME = { color: '#4f9cf7', weight: 5, opacity: 0.6 };
const OTHER = { color: '#4f9cf7', weight: 4, opacity: 0.35 };
const DASH = { color: '#4f9cf7', weight: 2, opacity: 0.5, dashArray: '4 7', interactive: false };
const BRAKE = '<svg viewBox="0 0 12 10" aria-hidden="true"><path d="M0 0H12L6 10Z"/></svg>';
const TURN = '<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M5 0L10 5L5 10L0 5Z"/></svg>';
const speedZoom = (kmh) => (kmh < 25 ? 17 : kmh < 55 ? 16 : kmh < 90 ? 15 : 14);

function map() {
  if (st.map) return st.map;
  const m = st.map = L.map('map', { zoomSnap: 0.1, wheelPxPerZoomLevel: 120 });
  m.attributionControl.setPrefix('');
  auto(() => m.setView([39, -95], 4));
  // Moving the map pauses the view, as in the viewer; Re-center brings it back.
  m.on('dragstart', () => pause(true));
  m.on('zoomstart', () => { if (!st.auto) pause(true); });
  return m;
}
function auto(fn) { st.auto++; try { fn(); } finally { setTimeout(() => { st.auto--; }, 450); } }
function pause(on) { st.paused = on; $('recenter').hidden = !on; }

function carIcon(hdg) {
  return L.divIcon({
    className: 'car-icon', iconSize: [30, 30], iconAnchor: [15, 15],
    html: `<svg width="30" height="30" viewBox="0 0 30 30" style="transform: rotate(${hdg}deg)"><circle cx="15" cy="15" r="13" fill="#4f9cf7" stroke="#fff" stroke-width="2"/><path d="M15 6 L21 21 L15 18 L9 21 Z" fill="#fff"/></svg>`,
  });
}

function setTiles(layer) {
  const m = map();
  if (!layer || layer.url === st.tilesUrl) return;
  if (st.tiles) st.tiles.remove();
  st.tilesUrl = layer.url;
  st.tiles = L.layerGroup(layer.url.split('|').map((u, i) => L.tileLayer(u.trim(), {
    maxZoom: 19, maxNativeZoom: layer.native || 19, attribution: i === 0 ? layer.credit || '' : '' }))).addTo(m);
}

// [lat, lon, seconds] positions in pieces with GPS; solid lines for them, dashed between.
function pieces(pts) {
  const out = [];
  let cur = [];
  pts.forEach((p, i) => { if (i && p[2] - pts[i - 1][2] > GAP) { out.push(cur); cur = []; } cur.push([p[0], p[1]]); });
  if (cur.length) out.push(cur);
  return out;
}
function lines(pcs, style) {
  const out = pcs.map((pc) => L.polyline(pc, style));
  for (let i = 1; i < pcs.length; i++) out.push(L.polyline([pcs[i - 1][pcs[i - 1].length - 1], pcs[i][0]], DASH));
  return out;
}

// Clicking a route: that recording, from the nearest moment.
function nearest(pts, ll) {
  let best = 0, bd = Infinity;
  pts.forEach((p, i) => { const d = (p[0] - ll.lat) ** 2 + (p[1] - ll.lng) ** 2; if (d < bd) { bd = d; best = i; } });
  return pts[best][2];
}
function seek(rec, at) {
  fetch('/api/mapsync/cmd', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rec, at: Math.max(0, at) }) }).catch(() => {});
}

function labels() {
  document.title = str.window || document.title;
  $('views').setAttribute('aria-label', str.view || 'Map view');
  for (const b of document.querySelectorAll('#views button')) {
    const v = b.dataset.view;
    b.textContent = str[v] || b.textContent;
    if (str[v + 'Tip']) b.title = str[v + 'Tip'];
    const on = v === view();
    b.classList.toggle('on', on); b.setAttribute('aria-pressed', String(on));
  }
  $('recenter').textContent = str.recenter || $('recenter').textContent;
  if (str.recenterTip) $('recenter').title = str.recenterTip;
}

function showScene(sc) {
  st.scene = sc;
  if (sc.str) str = { ...str, ...sc.str };
  document.documentElement.lang = sc.lang || 'en';
  labels();
  $('title').textContent = sc.title || 'DVR Viewer';
  $('sub').textContent = sc.sub || '';
  const m = map();
  setTiles(sc.layer);
  if (st.layers) { st.layers.remove(); st.layers = null; }
  st.car = st.route = st.drive = st.played = null;
  const route = sc.route || [];
  if (!route.length) {
    $('now').textContent = '';
    note(sc.rec ? str.noGps : str.waiting);
    return;
  }
  note('');
  const parts = [];
  const others = [];
  for (const d of sc.drive || []) {
    if (!d.pts.length) continue;
    for (const pl of lines(pieces(d.pts), OTHER)) {
      pl.on('click', (e) => seek(d.rec, nearest(d.pts, e.latlng)));
      if (d.label) pl.bindTooltip(d.label, { sticky: true });
      others.push(pl);
    }
  }
  st.drive = others.length ? L.featureGroup(others) : null;
  if (st.drive) parts.push(st.drive);
  st.route = L.featureGroup(lines(pieces(route), TOCOME));
  st.route.on('click', (e) => seek(sc.rec, nearest(route, e.latlng)));
  parts.push(st.route);
  st.played = L.polyline([], PLAYED);
  parts.push(st.played);
  const dot = (ll, color, tip) => L.circleMarker(ll, { radius: 6, color: '#fff', weight: 2, fillColor: color, fillOpacity: 1 }).bindTooltip(tip || '');
  if (sc.start) parts.push(dot(sc.start.ll, '#3fb950', sc.start.tip));
  if (sc.end) parts.push(dot(sc.end.ll, '#ff5a52', sc.end.tip));
  for (const e of sc.events || []) {
    const mk = L.marker([e.lat, e.lon], { icon: L.divIcon({ className: 'map-ev ev-' + e.kind, iconSize: [18, 18], iconAnchor: [9, 9], html: e.kind === 'brake' ? BRAKE : TURN }), zIndexOffset: 500, keyboard: false });
    mk.bindTooltip(e.tip || '');
    mk.on('click', () => seek(sc.rec, e.o - 5));
    parts.push(mk);
  }
  const p0 = st.lastPos && st.lastPos.rec === sc.rec && !st.lastPos.noFix ? [st.lastPos.lat, st.lastPos.lon] : [route[0][0], route[0][1]];
  st.car = L.marker(p0, { icon: carIcon(0), interactive: false, zIndexOffset: 1000 });
  st.lastHdg = null;
  parts.push(st.car);
  st.layers = L.featureGroup(parts).addTo(m);
  if (st.lastPos && st.lastPos.rec === sc.rec) drawPlayed(st.lastPos);
  // A new drive (or a new recording in the Recording view, or drive lines arriving in the
  // Drive view): show what the view shows, unless the map has been moved.
  const newDrive = sc.driveKey !== st.driveKey, newRec = sc.rec !== st.recKey;
  st.driveKey = sc.driveKey; st.recKey = sc.rec;
  if (newDrive) pause(false);
  if (!st.paused && (newDrive || (newRec && view() !== 'drive') || view() === 'drive')) { m.invalidateSize(); fit(); }
}

function fit() {
  const m = st.map, sc = st.scene;
  if (!m || !st.route || !sc) return;
  auto(() => {
    if (view() === 'close') {
      const p = st.lastPos && st.lastPos.rec === sc.rec && !st.lastPos.noFix ? st.lastPos : { lat: sc.route[0][0], lon: sc.route[0][1], kmh: 0 };
      st.zoomWant = null;
      m.setView([p.lat, p.lon], speedZoom(p.kmh || 0), { animate: false });
    } else if (view() === 'drive' && (st.drive || sc.box)) {
      const b = L.latLngBounds([]).extend(st.route.getBounds());
      if (st.drive) b.extend(st.drive.getBounds());
      if (sc.box) b.extend(sc.box);
      m.fitBounds(b, { padding: [30, 30], maxZoom: 17, animate: false });
    } else {
      m.fitBounds(st.route.getBounds(), { padding: [30, 30], maxZoom: 17, animate: false });
    }
  });
}

// The played part of the recording, up to the arrow (darker).
function drawPlayed(p) {
  const route = st.scene && st.scene.route;
  if (!st.played || !route) return;
  const out = [];
  let cur = [];
  for (let k = 0; k < route.length && route[k][2] <= p.o; k++) {
    if (k && route[k][2] - route[k - 1][2] > GAP) { out.push(cur); cur = []; }
    cur.push([route[k][0], route[k][1]]);
  }
  if (!p.noFix && cur.length) cur.push([p.lat, p.lon]);
  if (cur.length) out.push(cur);
  st.played.setLatLngs(out);
}

function showPos(p) {
  if (!st.scene || p.rec !== st.scene.rec) return;
  st.lastPos = p;
  $('now').textContent = p.text || '';
  // Satellites in use (from the recorder's tracking reports), when known.
  const sel = $('nowSats');
  sel.hidden = !p.sats;
  if (p.sats) { sel.querySelector('b').textContent = p.sats.text; sel.title = p.sats.title; sel.classList.toggle('low', !!p.sats.low); }
  if (!st.car) return;
  drawPlayed(p);
  st.car.setOpacity(p.noFix ? 0.4 : 1); // no GPS fix: the arrow stays where it was, faded
  if (p.noFix) return;
  const ll = [p.lat, p.lon];
  st.car.setLatLng(ll);
  if (st.lastHdg !== p.hdg) { st.car.setIcon(carIcon(p.hdg)); st.lastHdg = p.hdg; }
  if (st.paused) return;
  const m = st.map;
  if (view() !== 'close') {
    if (!m.getBounds().pad(-0.08).contains(ll)) auto(() => m.panTo(ll, { animate: true }));
    return;
  }
  const want = speedZoom(p.kmh || 0), now = performance.now();
  if (!st.zoomWant || st.zoomWant.z !== want) st.zoomWant = { z: want, since: now };
  if (want !== Math.round(m.getZoom()) && now - st.zoomWant.since > 3000) auto(() => m.setView(ll, want, { animate: true }));
  else if (!m.getBounds().pad(-0.3).contains(ll)) auto(() => m.panTo(ll, { animate: true }));
}

function note(text) { $('note').textContent = text; $('note').hidden = !text; }

for (const b of document.querySelectorAll('#views button')) {
  b.onclick = () => { try { localStorage.setItem('mapwinView', b.dataset.view); } catch { /* not kept */ } labels(); pause(false); fit(); };
}
$('recenter').onclick = () => { pause(false); fit(); };
addEventListener('resize', () => st.map && st.map.invalidateSize());

// The stream from the viewer. The browser reconnects by itself after a hiccup; if DVR
// Viewer has closed, the reconnection is refused and the window says so.
const es = new EventSource('/api/mapsync/events');
es.addEventListener('scene', (e) => { st.connected = true; showScene(JSON.parse(e.data)); });
es.addEventListener('pos', (e) => showPos(JSON.parse(e.data)));
es.onopen = () => { st.connected = true; if (!st.scene) note(str.waiting); else showScene(st.scene); };
es.onerror = () => {
  st.connected = false;
  note(str.lost);
  if (es.readyState === EventSource.CLOSED) $('now').textContent = '';
};
labels();
map();
