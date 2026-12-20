'use strict';
// The map in its own window (map.html, dvr/mapsync.go): a page in the web browser that
// shows what the map here would, and follows playback. This side sends it a "scene" when
// what's shown changes and the position a few times a second while a map window is open;
// a click on its route comes back here as a seek.

const mapWin = { es: null, n: 0, sentAt: 0, last: '', seq: 0, driveCache: new Map() };

// The button: everywhere but the Android app (a phone has no room for a second window).
function mapWinAvailable() { return state.platform !== 'android'; }
function refreshMapWinBtn() {
  const b = $('mapWinBtn');
  b.hidden = !mapWinAvailable() || !mapState.track;
  b.classList.toggle('on', mapWin.n > 0);
}

// A short note under the button (the tooltip's look), for a few seconds.
function mapWinNote(text) {
  const tip = $('tip'), b = $('mapWinBtn');
  tip.textContent = '';
  const s = document.createElement('span'); s.textContent = text; tip.append(s);
  tip.hidden = false;
  const r = b.getBoundingClientRect(), w = tip.offsetWidth;
  tip.style.left = `${Math.max(8, Math.min(innerWidth - w - 8, r.left + r.width / 2 - w / 2))}px`;
  tip.style.top = `${Math.max(8, r.top - tip.offsetHeight - 6)}px`;
  clearTimeout(mapWin.noteTimer);
  mapWin.noteTimer = setTimeout(() => { tip.hidden = true; }, 3500);
}

async function openMapWindow() {
  // The desktop app opens one map window (it can't bring it to the front).
  if (state.native && mapWin.n > 0) { mapWinNote(t('mapwin.already')); return; }
  // The browser version opens the window itself, now (a window opened after waiting for
  // the server would be blocked as a pop-up); the desktop app has the server open it.
  const w = state.native ? null : window.open('', 'dvrviewer-map', 'width=900,height=700');
  let r;
  try {
    r = await postJSON('/api/mapsync/open', {});
  } catch (e) {
    if (w) w.close();
    alert(t('mapwin.failed', { msg: e.message }));
    return;
  }
  if (r.already) { mapWinNote(t('mapwin.already')); connectMapWin(); return; }
  if (!r.opened) {
    if (w) w.location = r.url;
    else window.open(r.url, 'dvrviewer-map');
  }
  connectMapWin();
}

// Listening for the map windows: how many are open, and their clicks.
function connectMapWin() {
  if (mapWin.es) return;
  const es = mapWin.es = new EventSource('/api/mapsync/main');
  es.addEventListener('windows', (e) => {
    const n = JSON.parse(e.data).n;
    const opened = n > mapWin.n;
    mapWin.n = n;
    refreshMapWinBtn();
    if (opened) { mapWin.last = ''; sendMapScene(); }
  });
  es.addEventListener('seek', (e) => {
    const { rec, at } = JSON.parse(e.data);
    if (state.current && state.current.id === rec) { startPlayback(at); return; }
    const r = state.recordings.find((x) => x.id === rec);
    if (r) selectRecording(r, at);
  });
}

// Something the map window shows has changed (the recording, its track, the map layer or
// the units).
// A delay waits for what's coming (a recording's track loads just after it's cleared), so
// the window doesn't flash an empty map in between.
function mapWinChanged(delay = 0) {
  refreshMapWinBtn();
  clearTimeout(mapWin.timer);
  if (mapWin.n > 0) mapWin.timer = setTimeout(sendMapScene, delay);
}

async function sendMapScene() {
  const seq = ++mapWin.seq;
  const r = state.current;
  const layer = mapLayer();
  const scene = {
    lang: I18N.lang,
    str: { waiting: t('mapwin.waiting'), noGps: t('play.noGps'), lost: t('mapwin.lost'), window: t('mapwin.title'),
      view: t('map.view'), drive: t('map.viewDrive'), rec: t('map.viewRec'), close: t('map.viewClose'),
      driveTip: t('map.viewDriveTip'), recTip: t('map.viewRecTip'), closeTip: t('map.viewCloseTip'),
      recenter: t('map.recenter'), recenterTip: t('map.recenterTip') },
    layer: { url: layer.url, credit: layer.credit, native: layer.native },
    rec: r ? r.id : null,
    title: r ? `${dayLabel(r.shownDay)} · ${fmtTimeOfDay(r.shown)}` : t('mapwin.title'),
    route: [],
  };
  const pts = r && mapState.forId === r.id && mapState.track ? mapState.track : [];
  if (pts.length) {
    scene.route = pts.map((p) => [p.lat, p.lon, p.o]);
    const d = driveOf(r);
    scene.driveKey = d ? d.id : 'rec' + r.id;
    let first = scene.route, last = scene.route;
    let startTip = t('map.start', { time: fmtTimeOfDay(shown(pts[0].t)) });
    let endTip = t('map.end', { time: fmtTimeOfDay(shown(pts[pts.length - 1].t)) });
    if (d && d.recs.length > 1) {
      // What the index has at once; the rest (read from the card) a few seconds later.
      const others = d.recs.filter((x) => x !== r && !mapWin.driveCache.has(x.id));
      if (others.length) {
        const full = mapWin.fullFor === d.id;
        try {
          const tr = (await api(`/api/drivetrack?ids=${others.map((x) => x.id).join(',')}${full ? '' : '&cached=1'}`, { signal: mapState.abort && mapState.abort.signal })).tracks;
          others.forEach((x, i) => { if ((tr[i] && tr[i].length) || full) mapWin.driveCache.set(x.id, tr[i] || []); });
        } catch { /* the drive's other recordings are left out */ }
        if (seq !== mapWin.seq) return; // something newer is on its way
        if (!full && others.some((x) => !mapWin.driveCache.has(x.id))) {
          clearTimeout(mapWin.fullTimer);
          mapWin.fullTimer = setTimeout(() => { if (state.current === r) { mapWin.fullFor = d.id; sendMapScene(); } }, 4000);
        }
      }
      scene.drive = d.recs.filter((x) => x !== r).map((x) => ({ rec: x.id, label: fmtTimeOfDay(x.shown), pts: mapWin.driveCache.get(x.id) || [] }));
      const all = d.recs.map((x) => (x === r ? scene.route : mapWin.driveCache.get(x.id) || [])).filter((a) => a.length);
      first = all[0]; last = all[all.length - 1];
      startTip = t('map.start', { time: hhmm(d.start) });
      endTip = t('map.end', { time: hhmm(driveEnd(d)) });
    }
    // The area of the whole drive, known before all its recordings are.
    if (d && mapState.box && mapState.box.drive === d.id) {
      const b = mapState.box.bounds;
      scene.box = [[b.getSouth(), b.getWest()], [b.getNorth(), b.getEast()]];
    }
    // Braking and turns where they happened (events.js).
    if (evViz.forId === r.id) {
      scene.events = evViz.events.filter((e) => e.lat || e.lon).map((e) => ({ lat: e.lat, lon: e.lon, o: e.o, kind: e.kind,
        tip: `${t(e.kind === 'brake' ? 'ev.brake' : 'ev.turn')} · ${eventText(e, r.start)}` }));
    }
    scene.start = { ll: first[0].slice(0, 2), tip: startTip };
    scene.end = { ll: last[last.length - 1].slice(0, 2), tip: endTip };
  }
  const body = JSON.stringify(scene);
  if (body === mapWin.last) return;
  mapWin.last = body;
  mapWin.sentAt = 0;
  try { await fetch('/api/mapsync/scene', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body }); } catch { /* the next change tries again */ }
  if (session && session.startDate) mapWinPos(session.base + session.video.currentTime, null, true);
}

// The position, from the clock (app.js mapTick): at most 4 times a second, and only when
// it has moved or a second has passed.
function mapWinPos(at, p, now) {
  if (mapWin.n === 0 || !state.current || mapState.forId !== state.current.id) return;
  p = p || trackAt(at);
  const tnow = performance.now();
  const when = hms(secOf(state.current.shown) + at);
  const n = satsAt(at), sats = n === null ? null : { n, text: I18N.number(n), title: t('play.sats', { n }), low: n < SATS_LOW };
  const msg = JSON.stringify(p
    ? { rec: state.current.id, o: +at.toFixed(1), lat: +p.lat.toFixed(6), lon: +p.lon.toFixed(6), hdg: p.hdg, kmh: p.kmh, text: `${when} · ${fmtSpeed(p.kmh)}`, sats }
    : { rec: state.current.id, o: +at.toFixed(1), noFix: true, text: `${when} · ${t('play.noFix')}`, sats });
  if (!now && (tnow - mapWin.sentAt < 240 || (msg === mapWin.lastPos && tnow - mapWin.sentAt < 1000))) return;
  mapWin.sentAt = tnow; mapWin.lastPos = msg;
  fetch('/api/mapsync/pos', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: msg }).catch(() => {});
}

$('mapWinBtn').onclick = openMapWindow;
