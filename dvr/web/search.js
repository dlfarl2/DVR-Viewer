'use strict';
// Search: the tab beside List and Calendar. Finds when the vehicle was at a place (typed,
// looked up with OpenStreetMap, or picked on the map), or with no place its drives, stops
// or times above a speed, from the location index the server builds in the background
// (dvr/placeindex.go).
// Dates and times of day are filtered here, in the clock the viewer shows (Settings ›
// DVR clock), so they match the recordings list.

const search = {
  started: false,   // indexing asked for on this card
  places: [],       // [{name, address, lat, lon}] of the current search
  picked: null,     // {lat, lon} picked on the map
  visits: [],       // from the server, before date/time filters
  only: -1,         // show one place's visits (-1 = all)
  mode: '',        // '', 'place', 'speed' (speed over, no place), 'stops' (stopped, no place), 'events' (driving events, no place), 'drives' (dates/time only)
  more: false,
  poll: null,
  lastPct: -1,
  mark: null,       // {rec, from, to, lat, lon}: the visit being played
  marker: null,     // its spot on the player's map
  busy: false,
  again: false,     // asked again while a search was running
};

// ---------- distances and speeds in the units chosen (Settings) ----------
const RADII = {
  metric: [['m', 25], ['m', 50], ['m', 100], ['m', 250], ['m', 500], ['km', 1]],
  imperial: [['ft', 100], ['ft', 300], ['ft', 500], ['ft', 1000], ['mi', 0.25], ['mi', 0.5]],
};
const UNIT = { m: ['meter', 1], km: ['kilometer', 1000], ft: ['foot', 0.3048], mi: ['mile', 1609.344] };
function fmtUnit(u, n) {
  try { return new Intl.NumberFormat(I18N.locale, { style: 'unit', unit: UNIT[u][0], unitDisplay: 'short', maximumFractionDigits: 2 }).format(n); } catch { return `${n} ${u}`; }
}
function fillRadius() {
  const sys = useMph() ? 'imperial' : 'metric';
  const sel = $('searchRadius'), keep = localStorage.getItem('searchRadius:' + sys);
  sel.innerHTML = '';
  for (const [u, n] of RADII[sys]) sel.add(new Option(fmtUnit(u, n), `${u}:${n}`));
  sel.value = keep || (sys === 'metric' ? 'm:100' : 'ft:300');
  if (sel.selectedIndex < 0) sel.selectedIndex = 2;
  $('searchSpeedUnit').textContent = speedUnit();
}
const radiusM = () => { const [u, n] = $('searchRadius').value.split(':'); return Number(n) * UNIT[u][1]; };
function speedOverKmh() {
  const v = Number($('searchSpeed').value);
  if (!v || v <= 0) return 0;
  return useMph() ? v / 0.621371 : v;
}
function fillDays() {
  const days = [...new Set(state.recordings.map((r) => r.shownDay))].sort();
  for (const id of ['searchFrom', 'searchTo']) {
    const sel = $(id), keep = sel.value;
    sel.innerHTML = '';
    sel.add(new Option(t('search.anyDay'), ''));
    for (const d of id === 'searchTo' ? days.slice().reverse() : days) sel.add(new Option(dayLabel(d), d));
    sel.value = days.includes(keep) ? keep : '';
  }
}

// ---------- the tab ----------
function showSearchTab(focus) {
  document.body.classList.add('searching');
  $('tabSearch').classList.add('on'); $('tabSearch').setAttribute('aria-selected', 'true');
  $('viewCal').classList.remove('on'); $('viewCal').setAttribute('aria-selected', 'false');
  $('searchPane').hidden = false;
  if (document.body.classList.contains('list-hidden')) $('listBtn').click();
  $('searchNote').hidden = localStorage.getItem('searchNoteSeen') === '2';
  fillRadius(); fillDays(); filterSummary();
  startIndex();
  if (focus) $('placeInput').focus();
}
$('tabSearch').onclick = () => showSearchTab(false);
$('searchNoteOk').onclick = () => { localStorage.setItem('searchNoteSeen', '2'); $('searchNote').hidden = true; };
// A new card: start over.
function searchReset() {
  search.started = false; search.places = []; search.picked = null; search.visits = []; search.only = -1;
  search.mark = null; search.lastPct = -1;
  $('searchResults').textContent = ''; $('placeChoices').hidden = true; $('searchStatus').textContent = '';
  $('searchCredit').hidden = true;
  if (!$('searchPane').hidden) { fillDays(); startIndex(); }
}

// ---------- the location index (built by the server in the background) ----------
async function startIndex() {
  if (!state.recordings.length) return;
  try {
    const r = await api('/api/index', { method: search.started ? 'GET' : 'POST' });
    search.started = true;
    showIndex(r.index);
  } catch (e) { $('searchStatus').textContent = e.message; }
}
function showIndex(ix) {
  if (!ix) return;
  showIndexGauge(ix);
  if (ix.running) {
    $('searchStatus').textContent = t('search.indexing', { pct: ix.percent });
    if (!search.poll) search.poll = setInterval(pollIndex, 1500);
  } else {
    if (search.poll) { clearInterval(search.poll); search.poll = null; }
    if (!search.visits.length && !search.mode) $('searchStatus').textContent = '';
  }
  // Results cover what's been read: refresh them as more of the card is read.
  const step = ix.running ? Math.floor(ix.percent / 20) : 100;
  if (search.lastPct >= 0 && step !== search.lastPct && search.mode && search.mode !== 'drives') runSearch(false);
  search.lastPct = step;
}
// The gauge in the top bar: how far the index has got, while it's being built (it's gone
// at 100%). It keeps itself up to date whether or not Search is open.
const indexGauge = { poll: null };
function showIndexGauge(ix) {
  const g = $('indexGauge');
  const on = !!ix && ix.running && ix.percent < 100;
  g.hidden = !on;
  if (on) {
    $('indexGaugeArc').setAttribute('stroke-dasharray', `${ix.percent} 100`);
    $('indexGaugeNum').textContent = ix.percent;
    g.setAttribute('aria-valuenow', ix.percent);
    g.setAttribute('aria-label', t('index.gaugeName'));
    g.dataset.tip = t('index.gaugeTip', { pct: ix.percent });
    if (!indexGauge.poll) indexGauge.poll = setInterval(refreshIndexGauge, 2000);
  } else if (indexGauge.poll) {
    clearInterval(indexGauge.poll); indexGauge.poll = null;
    if (!$('tip').hidden && document.activeElement === g) $('tip').hidden = true;
  }
}
async function refreshIndexGauge() {
  if (!state.recordings.length) { showIndexGauge(null); return; }
  try { showIndexGauge((await api('/api/index')).index); } catch { showIndexGauge(null); }
}

async function pollIndex() {
  if ($('searchPane').hidden && !$('pickDialog').open) return;
  try { const r = await api('/api/index'); showIndex(r.index); if ($('pickDialog').open) drawRoutes(); } catch {}
}

// ---------- searching ----------
$('searchForm').onsubmit = (e) => { e.preventDefault(); newSearch(); };
$('placeInput').addEventListener('input', () => {
  search.picked = null;
  if (!$('placeInput').value) clearSearch(); // emptied (typing, the box's ×, or Esc)
});
// Clear the results (the filters stay as they are).
function clearSearch() {
  search.places = []; search.visits = []; search.only = -1; search.mode = ''; search.picked = null;
  search.mark = null; search.more = false;
  $('placeInput').value = '';
  $('placeChoices').hidden = true; $('placeChoices').textContent = '';
  $('searchResults').textContent = ''; $('searchCredit').hidden = true;
  $('searchClear').hidden = true;
  $('searchStatus').textContent = '';
  if (search.lastPct >= 0 && search.lastPct < 100) startIndex(); // still reading: show progress
  updateVisitMark();
}
$('searchClear').onclick = () => { clearSearch(); $('placeInput').focus(); };
async function newSearch() {
  const text = $('placeInput').value.trim();
  search.only = -1; search.places = []; search.visits = []; search.mode = '';
  $('placeChoices').hidden = true; $('searchResults').textContent = '';
  if (search.picked) {
    search.places = [{ name: t('search.picked'), lat: search.picked.lat, lon: search.picked.lon }];
  } else if (text) {
    $('searchStatus').textContent = t('search.looking');
    let res;
    try {
      res = await fetch(`/api/places?q=${encodeURIComponent(text)}&lang=${encodeURIComponent(I18N.lang)}`);
    } catch { res = null; }
    if (!res || res.status === 503 || res.status === 502) { $('searchStatus').textContent = t('search.offline'); return; }
    const body = await res.json().catch(() => ({}));
    if (!res.ok) { $('searchStatus').textContent = errorText(body.error || res.statusText); return; }
    $('searchCredit').hidden = false;
    if (!body.places.length) { $('searchStatus').textContent = t('search.nonePlace', { q: text }); $('searchClear').hidden = false; return; }
    search.places = body.places;
  } else if (eventKinds().length) {
    search.mode = 'events';
  } else if (speedOverKmh() > 0) {
    search.mode = 'speed';
  } else if ($('searchStopped').checked) {
    search.mode = 'stops';
  } else {
    // No place: the drives (all of them, newest first), narrowed by the date and time filters.
    search.mode = 'drives';
    driveVisits();
    renderVisits();
    return;
  }
  if (search.places.length) search.mode = 'place';
  await runSearch(true);
}
// No place (and no speed or stopped filter): the drives, from the recordings list, so
// drives without GPS count too; the date and time filters apply as for any results.
function driveVisits() {
  search.visits = [...state.drives.values()].map((d) => ({
    kind: 'drive', rec: d.recs[0].id, recs: d.recs, start: d.recs[0].start, duration: driveSecs(d), place: -1,
  })).concat(routes.raw.map((x) => ({
    kind: 'drive', rec: -1, route: x.start, at: 0, start: x.start, duration: (parseTime(x.end) - parseTime(x.start)) / 1000, place: -1,
  }))).sort((a, b) => (a.start < b.start ? 1 : -1));
  search.more = false;
}
async function runSearch(fresh) {
  if (search.busy) { search.again = true; return; }
  search.busy = true; search.again = false;
  try {
    const r = await postJSON('/api/search', {
      places: search.places.map((p) => ({ lat: p.lat, lon: p.lon, area: p.area || '' })),
      radius: radiusM(), stopped: $('searchStopped').checked, speedOver: speedOverKmh(),
      events: eventKinds(), brake: sensOf('brake') === 'off' ? '' : sensOf('brake'), turn: sensOf('turn') === 'off' ? '' : sensOf('turn'),
    });
    search.visits = r.visits; search.more = r.more;
    showIndex(r.index);
    showChoices(r.counts, fresh);
    renderVisits();
  } catch (e) {
    $('searchStatus').textContent = e.message;
  } finally {
    search.busy = false;
    if (search.again && search.mode && search.mode !== 'drives') runSearch(false); // a filter changed meanwhile
  }
}
// Several places matched: each with its number of visits, busiest first, and "all".
function showChoices(counts, fresh) {
  const box = $('placeChoices');
  if (search.places.length < 2) { box.hidden = true; return; }
  const withVisits = counts.map((n, i) => [n, i]).filter(([n]) => n > 0).sort((a, b) => b[0] - a[0]);
  if (fresh && withVisits.length === 1) search.only = withVisits[0][1];
  box.textContent = '';
  const head = document.createElement('div'); head.className = 'small muted';
  head.textContent = t('search.choose', { n: search.places.length });
  box.append(head);
  const add = (label, sub, n, i) => {
    const b = document.createElement('button'); b.type = 'button'; b.className = 'place' + (search.only === i ? ' on' : '');
    const a = document.createElement('span'); a.textContent = label;
    const c = document.createElement('span'); c.className = 'muted small'; c.textContent = t('search.visitsN', { n });
    b.append(a, c);
    if (sub) { const s = document.createElement('span'); s.className = 'muted small addr'; s.textContent = sub; b.append(s); }
    b.onclick = () => { search.only = i; showChoices(counts, false); renderVisits(); };
    box.append(b);
  };
  add(t('search.all'), '', counts.reduce((a, b) => a + b, 0), -1);
  const order = counts.map((n, i) => [n, i]).sort((a, b) => b[0] - a[0]).slice(0, 8);
  for (const [n, i] of order) {
    const p = search.places[i];
    const tag = p.shape === 'area' ? t('search.wholeArea') : p.shape === 'road' ? t('search.roadTag') : '';
    add(tag ? `${p.name} (${tag})` : p.name, p.address, n, i);
  }
  box.hidden = false;
}

// ---------- results ----------
function filterSummary() {
  const parts = [];
  const f = $('searchFrom'), to = $('searchTo');
  if (f.value || to.value) parts.push([f.value ? f.options[f.selectedIndex].text : '…', to.value ? to.options[to.selectedIndex].text : '…'].join(' – '));
  if ($('searchTod').value) parts.push($('searchTod').options[$('searchTod').selectedIndex].text);
  if ($('searchStopped').checked) parts.push(t('search.stopped'));
  if (speedOverKmh() > 0) parts.push(`> ${$('searchSpeed').value} ${speedUnit()}`);
  const ek = eventKinds();
  if (ek.length) parts.push(ek.map((k) => t('ev.' + k + 's')).join(', '));
  $('filterSummary').textContent = parts.join(t('p.dot'));
}
function inTod(d, tod) {
  const h = d.getHours();
  return !tod || (tod === 'morning' && h >= 5 && h < 12) || (tod === 'afternoon' && h >= 12 && h < 17) ||
    (tod === 'evening' && h >= 17 && h < 21) || (tod === 'night' && (h >= 21 || h < 5));
}
function renderVisits() {
  filterSummary();
  $('searchClear').hidden = !search.mode;
  const from = $('searchFrom').value, to = $('searchTo').value, tod = $('searchTod').value;
  const list = search.visits.filter((v) => {
    if (search.only >= 0 && v.place !== search.only) return false;
    const d = shownDate(v.start), day = shown(v.start).slice(0, 10);
    return (!from || day >= from) && (!to || day <= to) && inTod(d, tod);
  });
  const box = $('searchResults'); box.textContent = '';
  if (!search.mode) return;
  const shownN = Math.min(list.length, 300);
  const ix = search.mode !== 'drives' && search.lastPct >= 0 && search.lastPct < 100;
  const found = search.mode === 'drives' ? t('list.drivesN', { n: list.length }) + '.' : search.mode === 'stops' ? t('search.stopsN', { n: list.length })
    : eventKinds().length ? t('ev.foundN', { n: list.length }) : t('search.found', { n: list.length });
  $('searchStatus').textContent = (list.length ? found : t('search.none')) +
    (ix ? ' ' + t('search.partial') : '') + (list.length > shownN || search.more ? ' ' + t('search.more', { n: shownN }) : '');
  let lastDay = '';
  for (const v of list.slice(0, shownN)) {
    const s = shown(v.start), day = s.slice(0, 10);
    if (day !== lastDay) {
      const h = document.createElement('div'); h.className = 'v-day'; h.textContent = dayLabel(day); box.append(h); lastDay = day;
    }
    const b = document.createElement('button'); b.type = 'button'; b.className = 'visit';
    const when = document.createElement('span'); when.className = 'v-when'; when.textContent = fmtTimeOfDay(s);
    const what = document.createElement('span'); what.className = 'v-what';
    if (v.event) { b.classList.add('ev-' + v.event); when.prepend(eventIcon(v.event)); }
    if (v.event === 'brake') what.textContent = t('ev.brake') + ' · ' + t('ev.brakeTip', { from: fmtSpeed(v.maxKmh), to: fmtSpeed(v.minKmh), g: I18N.number(v.g, 2) });
    else if (v.event === 'turn') what.textContent = t('ev.turn') + ' · ' + t('ev.turnTip', { speed: fmtSpeed(v.maxKmh), g: I18N.number(v.g, 2) });
    else if (v.kind === 'drive') what.textContent = t('search.drove', { dur: fmtLong(v.duration) }) + (v.route ? t('p.dot') + t('route.onlyShort') : '');
    else if (search.mode === 'stops') what.textContent = t('search.stopFor', { dur: fmtLong(Math.max(v.duration, 60)) });
    else if (search.mode === 'speed' || v.place < 0) what.textContent = t('search.upTo', { speed: fmtSpeed(v.maxKmh), dur: fmtDurShort(Math.max(v.duration, 1)) });
    else if (search.places[v.place] && search.places[v.place].shape === 'area') what.textContent = t('search.inside', { dur: fmtDurShort(Math.max(v.duration, 1)) });
    else if (search.places[v.place] && search.places[v.place].shape === 'road' && v.duration >= 10) what.textContent = t('search.along', { dur: fmtDurShort(v.duration), speed: fmtSpeed(v.maxKmh) });
    else if (v.stopped) what.textContent = t('search.stoppedFor', { dur: fmtDurShort(Math.max(v.duration, 1)) });
    else what.textContent = t('search.passed', { speed: fmtSpeed(v.minKmh === v.maxKmh ? v.maxKmh : Math.round((v.minKmh + v.maxKmh) / 2)) });
    b.append(when, what);
    if (v.route && v.kind !== 'drive') { const n = document.createElement('span'); n.className = 'v-place muted small'; n.textContent = t('route.onlyShort'); b.append(n); }
    if (search.places.length > 1 && search.only < 0 && search.places[v.place]) {
      const p = document.createElement('span'); p.className = 'v-place muted small'; p.textContent = search.places[v.place].name; b.append(p);
    }
    b.onclick = () => playVisit(v, b);
    box.append(b);
  }
}
for (const id of ['searchFrom', 'searchTo', 'searchTod']) $(id).addEventListener('change', renderVisits);
// Driving events (events.js has the sensitivity).
function eventKinds() { return [['evBrake', 'brake'], ['evTurn', 'turn']].filter(([id]) => $(id).checked).map(([, k]) => k); }
function eventIcon(kind) {
  const i = document.createElement('i'); i.className = 'lg-mark ' + kind; i.setAttribute('aria-hidden', 'true');
  i.innerHTML = kind === 'brake' ? BRAKE_SVG : TURN_SVG;
  return i;
}
function searchFiltersChanged() { if (search.mode === 'place' || search.mode === 'events') runSearch(false); else if (search.mode) newSearch(); else filterSummary(); }
for (const id of ['evBrake', 'evTurn']) $(id).addEventListener('change', () => { if (search.mode === 'place') runSearch(false); else if (search.mode) newSearch(); else filterSummary(); });
for (const id of ['searchStopped', 'searchRadius']) $(id).addEventListener('change', () => {
  if (id === 'searchRadius') localStorage.setItem('searchRadius:' + (useMph() ? 'imperial' : 'metric'), $('searchRadius').value);
  if (search.mode === 'place') runSearch(false); else if (search.mode) newSearch(); else filterSummary();
});
$('searchSpeed').addEventListener('change', () => {
  if (search.mode === 'place') runSearch(false); else if (search.mode) newSearch(); else filterSummary();
});

// ---------- playing a visit ----------
function playVisit(v, row) {
  document.querySelectorAll('.visit.on').forEach((e) => e.classList.remove('on'));
  if (row) row.classList.add('on');
  if (v.route) { search.mark = null; showRouteAt(v.route, v.at || 0); return; } // no video: its route
  const r = state.recordings.find((x) => x.id === v.rec);
  if (!r) return;
  if (v.kind === 'drive') { search.mark = null; playFirstWithVideo(v.recs); return; }
  search.mark = { rec: v.rec, from: v.at, to: v.at + Math.max(v.duration, 2), lat: v.lat, lon: v.lon };
  selectRecording(r, v.offset);
}
// The visit is marked on the progress bar and on the player's map.
function updateVisitMark() {
  const m = search.mark, el = $('seekMark'), seek = $('seek');
  const on = m && state.current && state.current.id === m.rec && Number(seek.max) > 0 && seek.offsetWidth > 0;
  el.hidden = !on;
  if (on) {
    const max = Number(seek.max), w = seek.offsetWidth;
    const a = Math.max(0, Math.min(1, m.from / max)), b = Math.max(a, Math.min(1, m.to / max));
    el.style.left = `${seek.offsetLeft + a * w}px`;
    el.style.top = `${seek.offsetTop + seek.offsetHeight / 2 - 3}px`;
    el.style.width = `${Math.max(4, (b - a) * w)}px`;
  }
  const map = mapState.map, want = on && map && mapState.forId === m.rec;
  if (search.marker && (!want || search.marker._map !== map)) { search.marker.remove(); search.marker = null; }
  if (want && !search.marker) {
    search.marker = L.circleMarker([m.lat, m.lon], { radius: 9, color: '#ff9f43', weight: 3, fillOpacity: 0.15, interactive: false }).addTo(map);
  }
}
setInterval(updateVisitMark, 500);

// ---------- picking a place on the map ----------
const pick = { map: null, routes: null, marker: null, circle: null, at: null, drawn: -1 };
$('pickBtn').onclick = () => {
  $('pickDialog').showModal();
  if (!pick.map) {
    pick.map = L.map('pickMap', { zoomControl: true, attributionControl: true });
    pick.map.attributionControl.setPrefix('');
    makeTiles(mapLayer()).addTo(pick.map);
    pick.map.on('click', (e) => pickAt(e.latlng.lat, e.latlng.lng));
  }
  pick.drawn = -1;
  setTimeout(() => { pick.map.invalidateSize(); drawRoutes(true); }, 50);
  startIndex();
};
async function drawRoutes(fit) {
  let r;
  try { r = await api('/api/routes'); } catch (e) { $('pickStatus').textContent = e.message; return; }
  const n = r.routes.length;
  $('pickStatus').textContent = r.index.running ? t('search.indexing', { pct: r.index.percent }) : (n ? '' : t('pick.noGps'));
  if (n === pick.drawn) return;
  pick.drawn = n;
  if (pick.routes) pick.routes.remove();
  pick.routes = L.featureGroup(r.routes.map((line) => L.polyline(line, { color: '#4f9cf7', weight: 3, opacity: 0.75 }))).addTo(pick.map);
  if ((fit || !pick.at) && n) pick.map.fitBounds(pick.routes.getBounds(), { padding: [20, 20], maxZoom: 16 });
  else if (!n && fit) pick.map.setView([20, 0], 2);
}
// A click near a route (within 20 pixels, at any zoom) snaps to the nearest point on it,
// which is what clicking "on the line" means.
function snapToRoute(lat, lon) {
  if (!pick.routes) return [lat, lon];
  // project() keeps fractions of a pixel; the container-point functions round to whole
  // pixels, which at a zoomed-out view is hundreds of metres.
  const m = pick.map, c = m.project([lat, lon]);
  let best = null, bestD = 20;
  for (const line of pick.routes.getLayers()) {
    const pts = line.getLatLngs().map((ll) => m.project(ll));
    for (let i = 0; i + 1 < pts.length; i++) {
      const a = pts[i], b = pts[i + 1], dx = b.x - a.x, dy = b.y - a.y, l = dx * dx + dy * dy;
      const u = l ? Math.max(0, Math.min(1, ((c.x - a.x) * dx + (c.y - a.y) * dy) / l)) : 0;
      const x = a.x + u * dx, y = a.y + u * dy, d = Math.hypot(c.x - x, c.y - y);
      if (d < bestD) { bestD = d; best = m.unproject([x, y]); }
    }
  }
  return best ? [best.lat, best.lng] : [lat, lon];
}
function pickAt(lat, lon) {
  [lat, lon] = snapToRoute(lat, lon);
  pick.at = { lat, lon };
  if (pick.marker) pick.marker.remove();
  if (pick.circle) pick.circle.remove();
  pick.circle = L.circle([lat, lon], { radius: radiusM(), color: '#ff9f43', weight: 2, fillOpacity: 0.1 }).addTo(pick.map);
  pick.marker = L.circleMarker([lat, lon], { radius: 5, color: '#ff9f43', fillOpacity: 1 }).addTo(pick.map);
  $('pickGo').disabled = false;
}
$('pickGo').onclick = () => {
  if (!pick.at) return;
  $('pickDialog').close();
  search.picked = { ...pick.at };
  $('placeInput').value = t('search.picked');
  newSearch();
};

// ---------- Settings › Place search ----------
function fmtBytes(n) {
  const [u, d] = n >= 1e6 ? ['megabyte', 1e6] : ['kilobyte', 1e3];
  try { return new Intl.NumberFormat(I18N.locale, { style: 'unit', unit: u, unitDisplay: 'short', maximumFractionDigits: 1 }).format(n / d); } catch { return `${Math.round(n / d)} ${u}`; }
}
async function showIndexSize() {
  try {
    const r = await api('/api/index');
    $('sumSearch').textContent = r.saved > 0 ? t('set.idxSaved', { size: fmtBytes(r.saved) }) : t('set.idxNone');
    $('idxClear').disabled = !(r.saved > 0);
  } catch {}
}
$('camerasBtn').addEventListener('click', () => {
  $('idxStatus').textContent = '';
  // On a phone or tablet it's "this device", not "this computer".
  if (state.platform === 'android') { $('idxClear').textContent = t('set.idxClearPhone'); $('idxAbout').textContent = t('set.idxAboutPhone'); }
  showIndexSize();
});
$('idxClear').onclick = async () => {
  try {
    await api('/api/index', { method: 'DELETE' });
    $('idxStatus').textContent = t('set.idxCleared');
    searchReset();
  } catch (e) { $('idxStatus').textContent = e.message; }
  showIndexSize();
};
