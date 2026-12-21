'use strict';
// Routes without video: drives the DVR's tracking reports show (dvr/reports.go) that no
// recording covers, because their video has been recorded over. They join the calendar
// (days with only these get a dashed outline) and play back on a map. Times are in the
// clock the viewer shows, like the recordings.

const routes = {
  raw: [],        // from /api/routedrives: {start, end, km, topKmh} in the DVR's clock
  done: false,
  poll: null,
  view: null,     // the route drive shown: {d, pts, map, line, car, timer, at, playing, rate}
};

// The route drives in the clock shown, oldest first.
function routeDrives() {
  return routes.raw.map((x, i) => {
    const s = shown(x.start), e = shown(x.end);
    return { id: 'rt' + i, raw: x, start: secOf(s), end: secOf(e), day: s.slice(0, 10), km: x.km, top: x.topKmh };
  });
}
const routeDrivesOn = (day) => routeDrives().filter((d) => d.day === day);
function routeDays() { return [...new Set(routeDrives().map((d) => d.day))]; }

async function loadRouteDrives() {
  clearTimeout(routes.poll);
  try {
    const r = await api('/api/routedrives');
    if (!r.status.done) { routes.poll = setTimeout(loadRouteDrives, 3000); return; }
    routes.raw = r.drives || []; routes.done = true;
    renderCalendar();
    refreshHealth(); // health.js: the reports are read
  } catch {}
}
function routesReset() { routes.raw = []; routes.done = false; hideRouteView(); loadRouteDrives(); }

const fmtDist = (km) => (useMph() ? fmtUnit('mi', Math.round(km * 6.21371) / 10) : fmtUnit('km', Math.round(km * 10) / 10));

function makeRouteDrive(d) {
  const el = document.createElement('div'); el.className = 'drive route-drive'; el.dataset.route = d.id;
  const head = document.createElement('button'); head.type = 'button'; head.className = 'drive-head';
  head.title = t('route.showTitle');
  head.innerHTML = '<span class="drive-t"></span><span class="drive-d"></span><span class="drive-s"></span>';
  head.querySelector('.drive-t').textContent = `${hhmm(d.start)} – ${hhmm(d.end)}`;
  head.querySelector('.drive-d').textContent = fmtLong(d.end - d.start);
  head.querySelector('.drive-s').textContent = t('route.only', { dist: fmtDist(d.km), speed: fmtSpeed(d.top) });
  head.onclick = () => showRoute(d);
  if (routes.view && routes.view.d.raw === d.raw) el.classList.add('playing');
  el.append(head);
  return el;
}

// ---------- the route view ----------
function routeMap() {
  if (routes.map) return routes.map;
  const m = routes.map = L.map('routeMap', { zoomControl: true, attributionControl: true, dragging: !mapTwoFingers() });
  addMapHint(m);
  m.attributionControl.setPrefix('');
  routes.tiles = makeTiles(mapLayer()).addTo(m);
  // The window changing size (a phone turned, say): show the whole drive again.
  let w = 0;
  new ResizeObserver(() => {
    const nw = $('routeMap').clientWidth;
    if (!nw || nw === w) return;
    w = nw;
    if (routes.view && routes.view.fit) routes.view.fit(); else m.invalidateSize();
  }).observe($('routeMap'));
  return m;
}
function hideRouteView() {
  const v = routes.view;
  if (!v) return;
  clearInterval(v.timer);
  routes.view = null;
  document.body.classList.remove('route-mode');
  $('routeView').hidden = true;
  document.querySelectorAll('.route-drive.playing').forEach((e) => e.classList.remove('playing'));
}

async function showRoute(d, at = 0) {
  stopPlayback();
  if (routes.view) hideRouteView();
  document.querySelectorAll('.drive.playing, .rec.active').forEach((e) => e.classList.remove('playing', 'active'));
  document.querySelectorAll(`.route-drive[data-route="${d.id}"]`).forEach((e) => e.classList.add('playing'));
  document.body.classList.add('route-mode');
  $('routeView').hidden = false;
  setWatching(true); // on a phone: the Watch screen
  $('recTitle').textContent = `${dayLabel(d.day)} · ${hhmm(d.start)} – ${hhmm(d.end)}`;
  $('recSub').textContent = t('route.sub');
  let pts = [];
  try { pts = (await api(`/api/routepoints?start=${encodeURIComponent(d.raw.start)}&end=${encodeURIComponent(d.raw.end)}`)).points; } catch {}
  if (!document.body.classList.contains('route-mode')) return;
  const v = routes.view = { d, pts, at: 0, playing: false, rate: routes.rate || 16, timer: null };
  const m = routeMap();
  setTimeout(() => m.invalidateSize(), 0);
  if (routes.layer) routes.layer.remove();
  if (!pts.length) { $('routeInfo').textContent = t('play.noGps'); return; }
  const ll = pts.map((p) => [p.lat, p.lon]);
  const line = L.polyline(ll, { color: '#4f9cf7', weight: 5, opacity: 0.9 });
  line.on('click', (e) => {
    let best = 0, bd = Infinity;
    pts.forEach((p, i) => { const dd = (p.lat - e.latlng.lat) ** 2 + (p.lon - e.latlng.lng) ** 2; if (dd < bd) { bd = dd; best = i; } });
    routeSeek(pts[best].o);
  });
  v.car = L.marker(ll[0], { icon: carIcon(pts[0].hdg), interactive: false, zIndexOffset: 1000 });
  routes.layer = L.featureGroup([
    line,
    L.circleMarker(ll[0], { radius: 6, color: '#fff', weight: 2, fillColor: '#3fb950', fillOpacity: 1 }).bindTooltip(t('map.start', { time: hhmm(d.start) })),
    L.circleMarker(ll[ll.length - 1], { radius: 6, color: '#fff', weight: 2, fillColor: '#ff5a52', fillOpacity: 1 }).bindTooltip(t('map.end', { time: hhmm(d.end) })),
    v.car,
  ]).addTo(m);
  const fit = () => { m.invalidateSize(); m.fitBounds(line.getBounds(), { padding: [30, 30], maxZoom: 17, animate: false }); };
  fit(); // now, so the map has a view before the car is placed
  setTimeout(fit, 30); // and again once the view has its size
  v.fit = fit;
  const dur = Math.max(1, Math.round(pts[pts.length - 1].o));
  $('routeSeek').max = dur; $('routeEnd').textContent = hhmm(d.start + dur);
  drawRouteCurve(pts, dur);
  $('routeRate').textContent = `${v.rate}×`;
  routeSeek(at);
}

function routeAt(o) {
  const pts = routes.view.pts;
  let lo = 0, hi = pts.length - 1;
  if (o <= pts[0].o) return pts[0];
  if (o >= pts[hi].o) return pts[hi];
  while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (pts[mid].o <= o) lo = mid; else hi = mid; }
  const a = pts[lo], b = pts[hi], f = (o - a.o) / Math.max(1e-6, b.o - a.o);
  return { lat: a.lat + (b.lat - a.lat) * f, lon: a.lon + (b.lon - a.lon) * f, kmh: f < 0.5 ? a.kmh : b.kmh, hdg: f < 0.5 ? a.hdg : b.hdg };
}
function routeSeek(o) {
  const v = routes.view;
  if (!v || !v.pts.length) return;
  v.at = Math.max(0, Math.min(Number($('routeSeek').max), o));
  const p = routeAt(v.at);
  v.car.setLatLng([p.lat, p.lon]);
  if (v.lastHdg !== p.hdg) { v.car.setIcon(carIcon(p.hdg)); v.lastHdg = p.hdg; }
  if (routes.map._loaded && !routes.map.getBounds().pad(-0.05).contains([p.lat, p.lon])) routes.map.panTo([p.lat, p.lon]);
  $('routeSeek').value = Math.round(v.at);
  $('routeCur').textContent = hhmm(v.d.start + v.at);
  $('routeInfo').textContent = `${hms(v.d.start + v.at)} · ${fmtSpeed(p.kmh)}`;
}
function routePlay(on) {
  const v = routes.view;
  if (!v) return;
  v.playing = on;
  clearInterval(v.timer);
  $('routePlay').textContent = on ? '❚❚' : '▶';
  $('routePlay').setAttribute('aria-label', t(on ? 'play.pause' : 'play.play'));
  if (!on) return;
  if (v.at >= Number($('routeSeek').max)) v.at = 0;
  let last = performance.now();
  v.timer = setInterval(() => {
    const now = performance.now();
    routeSeek(v.at + ((now - last) / 1000) * v.rate);
    last = now;
    if (v.at >= Number($('routeSeek').max)) routePlay(false);
  }, 100);
}
$('routePlay').onclick = () => routePlay(!(routes.view && routes.view.playing));
$('routeSeek').addEventListener('input', () => routeSeek(Number($('routeSeek').value)));
$('routeRate').onclick = () => {
  const order = [4, 16, 64], v = routes.view;
  routes.rate = order[(order.indexOf(routes.rate || 16) + 1) % order.length];
  $('routeRate').textContent = `${routes.rate}×`;
  if (v) v.rate = routes.rate;
};
$('routeRate').title = t('route.rateTitle');

function drawRouteCurve(pts, dur) {
  const top = Math.max(60, ...pts.map((p) => p.kmh));
  let line = '';
  for (const p of pts) line += (line ? 'L' : 'M') + ((p.o / dur) * 1000).toFixed(1) + ' ' + (100 - (p.kmh / top) * 92).toFixed(1);
  $('routeCurve').setAttribute('d', `M0 100 ${line.replace(/^M/, 'L')} L1000 100 Z`);
}

// A search result with no video: its route, from that moment.
function showRouteAt(start, at) {
  const d = routeDrives().find((x) => x.raw.start === start);
  if (!d) return;
  if (cal.day !== d.day) { cal.day = d.day; cal.month = d.day.slice(0, 7); renderCalendar(); }
  showRoute(d, at);
}
