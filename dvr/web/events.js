'use strict';
// Driving events and speed on the progress bar (hard braking, sharp turns: found by the
// server in the GPS fixes, dvr/events.go), how sensitive finding them is (Settings ›
// Driving events, and Search's filter), and the playback speed.

// ---------- sensitivity: 'high' (only the hardest), '' (normal), 'low' (any noticeable), 'off' ----------
const SENS_LEVELS = ['high', '', 'low', 'off'];
const sensOf = (kind) => { try { const v = localStorage.getItem('sens:' + kind); return SENS_LEVELS.includes(v) ? v : ''; } catch { return ''; } };
function setSens(kind, v) { try { localStorage.setItem('sens:' + kind, v); } catch {} }
const sensQuery = () => `brake=${encodeURIComponent(sensOf('brake'))}&turn=${encodeURIComponent(sensOf('turn'))}`;
const sensName = (v) => t('ev.sens.' + (v || 'normal'));

function fillSensSelect(sel, withOff, withCustom) {
  const keep = sel.value;
  sel.textContent = '';
  for (const v of SENS_LEVELS) if (v !== 'off' || withOff) sel.add(new Option(sensName(v), v));
  if (withCustom) sel.add(new Option(t('ev.sens.custom'), 'custom'));
  sel.value = keep;
}
// Settings › Driving events.
function fillSensSettings() {
  fillSensSelect($('sensBrake'), true, false); fillSensSelect($('sensTurn'), true, false);
  $('sensBrake').value = sensOf('brake'); $('sensTurn').value = sensOf('turn');
  $('sumEvents').textContent = sensOf('brake') === sensOf('turn') ? sensName(sensOf('brake')) : t('ev.sens.custom');
}
for (const [id, kind] of [['sensBrake', 'brake'], ['sensTurn', 'turn']]) {
  $(id).addEventListener('change', () => { setSens(kind, $(id).value); fillSensSettings(); fillSearchSens(); refreshEvents(); });
}
// Search's filter sets both (or shows "custom" when Settings has them different).
function fillSearchSens() {
  const sel = $('evSens'), b = sensOf('brake'), tn = sensOf('turn');
  fillSensSelect(sel, false, b !== tn || b === 'off');
  sel.value = b === tn && b !== 'off' ? b : 'custom';
}
$('evSens').addEventListener('change', () => {
  const v = $('evSens').value;
  if (v === 'custom') return;
  setSens('brake', v); setSens('turn', v);
  fillSensSearchAndSettings();
  refreshEvents();
  if (typeof searchFiltersChanged === 'function') searchFiltersChanged();
});
function fillSensSearchAndSettings() { fillSearchSens(); fillSensSettings(); }

// ---------- the progress bar: speed curve and event markers ----------
const evViz = { forId: null, pts: [], events: [] };

// Called when a recording's track arrives (or there is none).
function setTrackViz(r, pts, events) {
  evViz.forId = r ? r.id : null; evViz.pts = pts || []; evViz.events = events || [];
  drawSeekViz();
  drawMapEvents(); // app.js: the same events on the map
  mapWinChanged(); // popmap.js: and in the map window
}
async function refreshEvents() {
  const r = state.current;
  if (!r || evViz.forId !== r.id) return;
  try {
    const j = await api(`/api/track?id=${r.id}&${sensQuery()}`);
    if (state.current === r) setTrackViz(r, j.points, j.events);
  } catch {}
}

const BRAKE_SVG = '<svg viewBox="0 0 12 10" aria-hidden="true"><path d="M0 0H12L6 10Z"/></svg>';
const TURN_SVG = '<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M5 0L10 5L5 10L0 5Z"/></svg>';
function eventText(e, start) {
  const at = start ? fmtTimeOfDay(fmtStamp(new Date(shownDate(start).getTime() + e.o * 1000))) + ' · ' : '';
  const g = I18N.number(e.g, 2);
  return at + (e.kind === 'brake'
    ? t('ev.brakeTip', { from: fmtSpeed(e.fromKmh), to: fmtSpeed(e.toKmh), g })
    : t('ev.turnTip', { speed: fmtSpeed(e.fromKmh), g }));
}

function drawSeekViz() {
  const box = $('seekViz'), marks = $('seekEvents'), legend = $('seekLegend');
  const r = state.current, max = Number($('seek').max) || 0;
  const pts = r && evViz.forId === r.id ? evViz.pts : [];
  marks.textContent = '';
  const on = pts.length > 1 && max > 0;
  box.hidden = !on; legend.hidden = !on;
  $('playControls').classList.toggle('has-viz', on);
  if (!on) { evViz.drawnMax = 0; return; }
  evViz.drawnMax = max;
  const top = Math.max(60, ...pts.map((p) => p.kmh));
  // One piece per stretch with GPS: where there was no fix the curve has a gap.
  let d = '', line = '', piece = '', x0 = 0, prev = null;
  const X = (p) => Math.max(0, Math.min(1000, (p.o / max) * 1000)).toFixed(1);
  const close = () => { if (piece) d += `M${x0} 100 ` + piece.replace(/^M/, 'L') + ` L${X(prev)} 100 Z `; piece = ''; };
  for (const p of pts) {
    if (prev && p.o - prev.o > TRACK_GAP) close();
    const x = X(p), y = (100 - (p.kmh / top) * 92).toFixed(1), cmd = piece ? 'L' : 'M';
    if (!piece) x0 = x;
    piece += cmd + x + ' ' + y;
    line += cmd + x + ' ' + y;
    prev = p;
  }
  close();
  $('seekCurveFill').setAttribute('d', d);
  $('seekCurveLine').setAttribute('d', line);
  for (const e of evViz.events) {
    if (e.o > max) continue;
    const b = document.createElement('button'); b.type = 'button'; b.className = 'ev-mark ' + e.kind;
    b.style.left = `${(e.o / max) * 100}%`;
    b.innerHTML = e.kind === 'brake' ? BRAKE_SVG : TURN_SVG;
    const label = (e.kind === 'brake' ? t('ev.brake') : t('ev.turn')) + ' · ' + eventText(e, r.start);
    b.title = label; b.setAttribute('aria-label', label);
    b.onclick = () => { startPlayback(Math.max(0, e.o - 5)); };
    marks.append(b);
  }
  const nB = evViz.events.filter((e) => e.kind === 'brake').length, nT = evViz.events.length - nB;
  legend.textContent = '';
  const item = (html, text) => { const s = document.createElement('span'); s.className = 'lg'; s.innerHTML = html; s.append(text); legend.append(s); };
  item('<i class="lg-line"></i>', t('ev.speedTop', { speed: fmtSpeed(Math.max(...pts.map((p) => p.kmh))) }));
  if (nB) item(`<i class="lg-mark brake">${BRAKE_SVG}</i>`, t('ev.brakeN', { n: nB }));
  if (nT) item(`<i class="lg-mark turn">${TURN_SVG}</i>`, t('ev.turnN', { n: nT }));
  if (evViz.events.length) { const s = document.createElement('span'); s.textContent = t('ev.clickMark'); legend.append(s); }
}
// The duration becomes known after the track: redraw then.
setInterval(() => { if (Number($('seek').max) !== (evViz.drawnMax || 0) && evViz.pts.length) drawSeekViz(); }, 700);

// ---------- playback speed ----------
const RATES = [0.5, 1, 2, 4];
const rateLabel = (v) => (v === 0.5 ? '½×' : `${v}×`);
function renderRateMenu() {
  const m = $('rateMenu'); m.textContent = '';
  const h = document.createElement('div'); h.className = 'rate-head small muted'; h.textContent = t('play.speed'); m.append(h);
  for (const v of RATES) {
    const b = document.createElement('button'); b.type = 'button'; b.setAttribute('role', 'menuitemradio');
    b.setAttribute('aria-checked', String(state.rate === v)); b.className = state.rate === v ? 'on' : '';
    b.textContent = rateLabel(v);
    b.onclick = () => { $('rateMenu').hidden = true; setRate(v); $('rateBtn').focus(); };
    m.append(b);
  }
}
function setRate(v) {
  if (state.rate === v) return;
  state.rate = v;
  $('rateBtn').textContent = rateLabel(v);
  $('rateBtn').title = t('play.speedTitle', { speed: rateLabel(v) });
  // Faster than the stream is sent: start it again at the new speed.
  if (session && !session.stopped && state.current) startPlayback(currentOffset());
}
$('rateBtn').onclick = (e) => {
  e.stopPropagation();
  const m = $('rateMenu');
  if (m.hidden) { renderRateMenu(); m.hidden = false; m.querySelector('button.on')?.focus(); } else m.hidden = true;
};
document.addEventListener('click', (e) => { if (!$('rateMenu').hidden && !$('rateMenu').contains(e.target)) $('rateMenu').hidden = true; });
$('rateMenu').addEventListener('keydown', (e) => { if (e.key === 'Escape') { e.stopPropagation(); $('rateMenu').hidden = true; $('rateBtn').focus(); } });
