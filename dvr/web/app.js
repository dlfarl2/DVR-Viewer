'use strict';

const $ = (id) => document.getElementById(id);
const state = {
  recordings: [],      // from /api/recordings, sorted oldest first
  info: {},            // id -> {duration, end}
  current: null,       // recording object being viewed
  drives: new Map(),   // first recording's id -> {id, recs, start, lastStart, day}
  byDay: new Map(),    // "YYYY-MM-DD" (shown clock) -> recordings that day, oldest first
  recLen: 300,         // usual recording length on this card, seconds
  camera: null,        // 0-based camera index
  hidden: new Set(JSON.parse(localStorage.getItem('hiddenCameras') || '[]')),
  leftOut: new Set(JSON.parse(localStorage.getItem('leftOutCameras') || '[]')), // not shown together (Layout menu)
  view: localStorage.getItem('view') === 'single' ? 'single' : 'grid', // one camera, or Multi-view (the default)
  rate: 1,             // playback speed (events.js)
};

// ---------- helpers ----------
const api = async (path, opts) => {
  const r = await fetch(path, opts);
  const body = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(errorText(body.error || r.statusText));
  return body;
};
const parseTime = (s) => { const [d, tm] = s.split(' '); const [y, m, dd] = d.split('-').map(Number); const [h, mi, se] = tm.split(':').map(Number); return new Date(y, m - 1, dd, h, mi, se); };
const pad = (n) => String(n).padStart(2, '0');
const fmtClock = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}  ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
const fmtTimeOfDay = (s) => s.split(' ')[1];
const fmtDur = (sec) => { sec = Math.max(0, Math.floor(sec)); const h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60; return h ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`; };
const fmtDurShort = (sec) => sec < 60 ? t('dur.s', { s: Math.round(sec) }) : t('dur.ms', { m: Math.floor(sec / 60), s: pad(Math.round(sec % 60)) });
// Dates in the chosen language (English: the device's own date style).
const dateLocale = () => (I18N.lang === 'en' ? undefined : I18N.locale);
const dayLabel = (day) => { const d = parseTime(day + ' 00:00:00'); return d.toLocaleDateString(dateLocale(), { weekday: 'short', year: 'numeric', month: 'short', day: 'numeric' }); };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const camName = (c) => t('cam.one', { n: c + 1 });
// "Camera 2" or "Cameras 1, 2 and 4", in the chosen language.
const listCams = (arr) => (arr.length === 1 ? camName(arr[0]) : t('cam.many', { list: I18N.list(arr.map((c) => c + 1)) }));
// Clauses such as "Camera 1 large", "the map on the right" made into one sentence.
const sentence = (parts) => parts.join(t('p.clause')) + t('p.end');

// Messages from the program (card reader, exporter, updates) come in English: show the
// ones it knows in the chosen language, and anything else as it is.
const ERRORS = [
  [/^no Teswell DVR data found on this source$/, 'err.notTeswell'],
  [/^nothing to export$/, 'err.nothing'],
  [/^the end time must be after the start time$/, 'err.endAfter'],
  [/^clips can be at most .* long in total$/, 'err.maxSpan'],
  [/^no recordings with video in that time range$/, 'err.noRecs'],
  [/^camera (?<n>\d+) has no video in that time range$/, 'err.camNoVideo'],
  [/^choose at least one camera$/, 'err.chooseCam'],
  [/^combining cameras into one video needs ffmpeg/, 'err.ffmpegCombine'],
  [/^drawing the time, speed or map into the video needs ffmpeg/, 'err.ffmpegDraw'],
  [/^re-encoding needs ffmpeg/, 'err.ffmpegReencode'],
  [/^MP4 export needs ffmpeg/, 'err.ffmpegMp4'],
  [/^start time must look like/, 'err.startForm'],
  [/^end time must look like/, 'err.endForm'],
  [/^no video frames in the selected range$/, 'err.noFrames'],
  [/^no such recording$/, 'err.noSuchRec'],
  [/^some of these recordings are H\.264 video and some H\.265/, 'err.mixedCodecs'],
  [/^no video for this camera at that point$/, 'err.noVideoPoint'],
  [/^permission denied opening (?<path>.*?)\. (?<hint>.*)$/s, 'err.permission'],
  [/^couldn't check for updates: (?<msg>.*)$/s, 'err.updCheck'],
  [/^couldn't download the update: (?<msg>.*)$/s, 'err.updDownload'],
  [/^update information isn't signed/, 'err.updNotSigned'],
  [/^the downloaded update doesn't match its checksum/, 'err.updChecksum'],
  [/^download interrupted: (?<msg>.*)$/s, 'err.updInterrupted'],
];
function errorText(msg) {
  msg = String(msg || '');
  const pre = msg.match(/^Camera (\d+): (.*)$/s); // a camera's own problem
  if (pre) return t('err.camPrefix', { n: pre[1], msg: errorText(pre[2]) });
  for (const [re, key] of ERRORS) {
    const m = msg.match(re);
    if (m) return t(key, m.groups || {});
  }
  return msg;
}

// The page's own text in the chosen language; then make sure it can be shown at all.
I18N.apply();
I18N.check();

function showOverlay(msg, isErr = false) {
  const o = $('overlay'); o.textContent = msg; o.hidden = !msg; o.classList.toggle('err', isErr);
}

// ---------- source ----------
async function refreshStatus() {
  const s = await api('/api/status');
  state.ffmpeg = !!s.ffmpeg;
  setPlatform(s.platform);
  setNative(!!s.native);
  state.nativeFullscreen = !!s.nativeFullscreen;
  state.version = s.version; state.testVersion = !!s.testVersion; state.releasesPage = s.releasesPage;
  if (!state.updatesStarted) { state.updatesStarted = true; startUpdateChecks(); }
  if (s.source) {
    setSourceLabel(t('top.source', { source: s.source, n: s.count }));
    await loadRecordings();
  } else {
    setSourceLabel(t('top.noCard'));
    openSourceDialog(errorText(s.error));
    if (state.platform === 'android' && !state.autoDetected) {
      state.autoDetected = true;
      $('detectBtn').click();
    }
  }
}

// The card's name and size. On the phone the top bar has no room for the text, so the card button carries it.
function setSourceLabel(text) {
  $('sourceLabel').textContent = text;
  if (state.platform === 'android') $('changeSourceBtn').title = text;
}

function setPlatform(p) {
  if (state.platform === p) return;
  state.platform = p;
  document.body.classList.toggle('android', p === 'android');
  if (p === 'android') {
    $('changeSourceBtn').setAttribute('data-i18n-aria-label', 'top.card');
    $('changeSourceBtn').setAttribute('aria-label', t('top.card'));
    $('changeSourceBtn').title = $('sourceLabel').textContent;
    syncListBtn();
    $('sourceHelp').textContent = t('src.helpAndroid');
    $('detectBtn').textContent = t('src.searchAndroid');
  }
}

// The installable desktop app: native Open / Save dialogs and the Mac password prompt.
function setNative(on) {
  if (state.native === on) return;
  state.native = on;
  document.body.classList.toggle('native', on);
  if (on) {
    $('sourceHelp').textContent = navigator.platform.startsWith('Mac') ? t('src.helpMac') : t('src.helpApp');
    // The app's menus and file dialogs follow the page's language.
    setTimeout(() => postJSON('/api/native/lang', { lang: I18N.lang }).catch(() => {}), 0);
  }
}
const postJSON = (url, body) => api(url, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
async function chooseSource(folder) {
  const r = await postJSON('/api/native/choose', { folder });
  if (r.cancelled) throw Object.assign(new Error(''), { cancelled: true });
}
// Links to web pages (map credits, Google Maps) open in the browser, not in the app window.
document.addEventListener('click', (e) => {
  if (!state.native) return;
  const a = e.target.closest && e.target.closest('a[href]');
  if (!a || !/^https?:/i.test(a.href) || new URL(a.href).origin === location.origin) return;
  e.preventDefault();
  postJSON('/api/native/openurl', { url: a.href }).catch((err) => console.warn(err));
}, true);

// Keyboard shortcuts sheet (? key, the link under the player, Help menu on the desktop).
const isMacUI = () => navigator.platform.startsWith('Mac');
function keysGroups() {
  const space = t('keys.space'), esc = t('keys.escKey');
  const play = ['keys.grpPlay', [[[space], 'keys.playPause'], [['←', '→'], 'keys.seek'], [['↑', '↓'], 'keys.prevNext'], [['M'], 'keys.sound']]];
  const exp = ['keys.grpExport', [[['I', 'O'], 'keys.marks'], [['S'], 'keys.addSel'], [['E'], 'keys.export']]];
  const view = ['keys.grpView', [[['1–4'], 'keys.camera'], [['A'], 'tabs.multi'], [['L'], 'keys.layout'], [['R'], 'keys.list'], [['G'], 'keys.map'], [['F'], 'keys.fs']]];
  const gen = [[['/'], 'keys.search'], [[esc], 'keys.esc'], [['?'], 'keys.sheet']];
  if (state.native && state.platform !== 'android') gen.unshift([[isMacUI() ? '⌘O' : 'Ctrl+O'], 'keys.open']);
  return [[play, exp], [view, ['keys.grpGen', gen]]];
}
function showKeys() {
  const list = $('keysList'); list.textContent = '';
  for (const col of keysGroups()) {
    const c = document.createElement('div');
    for (const [title, rows] of col) {
      const h = document.createElement('h3'); h.textContent = t(title); c.append(h);
      for (const [ks, what] of rows) {
        const r = document.createElement('div'); r.className = 'keys-row';
        const w = document.createElement('span'); w.textContent = t(what);
        const k = document.createElement('span'); k.className = 'k';
        for (const key of ks) { const kb = document.createElement('kbd'); kb.textContent = key; k.append(kb); }
        r.append(w, k); c.append(r);
      }
    }
    list.append(c);
  }
  if (!$('keysDialog').open) $('keysDialog').showModal();
}
$('keysBtn').onclick = showKeys;
function showAbout() {
  $('aboutVersion').textContent = t('upd.thisIs', { version: state.version || '' });
  const a = $('aboutLink');
  a.hidden = !state.releasesPage;
  if (state.releasesPage) a.href = state.releasesPage;
  if (!$('aboutDialog').open) $('aboutDialog').showModal();
}

function openSourceDialog(err) {
  $('sourceError').hidden = !err; $('sourceError').textContent = err || '';
  if (!$('sourceDialog').open) $('sourceDialog').showModal();
}

async function trySource(fn) {
  $('sourceError').hidden = true;
  $('detectBtn').disabled = true;
  const label = $('detectBtn').textContent;
  $('detectBtn').textContent = t('src.searching');
  try { await trySourceInner(fn); } finally { $('detectBtn').disabled = false; $('detectBtn').textContent = label; }
}

async function trySourceInner(fn) {
  try {
    await fn(); $('sourceDialog').close(); stopPlayback(); state.current = null; state.info = {}; clearTrack();
    marks.in = marks.out = null; $('markIn').textContent = $('markOut').textContent = '–';
    state.sel = []; renderSelection();
    await refreshStatus();
  }
  catch (e) { openSourceDialog(e.cancelled ? '' : e.message); }
}
const fmtStamp = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;

// ---------- clock correction ----------
// The DVR's clock may be set to UTC (this one appears to be) and/or be off. Times are shown
// corrected everywhere; the server only ever sees the recorder's own times.
const clockFix = {
  utc: localStorage.getItem('dvrClockUtc') === '1', // DVR clock is UTC: show in this device's time zone
  offset: Number(localStorage.getItem('dvrClockOffset') || 0), // extra seconds to add
};
const clockActive = () => clockFix.utc || clockFix.offset !== 0;
// Recorder time string -> Date whose local fields are the time to show.
function shownDate(rec) {
  const [d, tm] = rec.split(' '); const [y, m, dd] = d.split('-').map(Number); const [h, mi, s] = tm.split(':').map(Number);
  const ms = clockFix.utc ? Date.UTC(y, m - 1, dd, h, mi, s) : new Date(y, m - 1, dd, h, mi, s).getTime();
  return new Date(ms + clockFix.offset * 1000);
}
const shown = (rec) => fmtStamp(shownDate(rec));
// Shown time string -> recorder time string (for export requests).
function toRecorder(str) {
  const x = new Date(parseTime(str).getTime() - clockFix.offset * 1000);
  if (!clockFix.utc) return fmtStamp(x);
  return `${x.getUTCFullYear()}-${pad(x.getUTCMonth() + 1)}-${pad(x.getUTCDate())} ${pad(x.getUTCHours())}:${pad(x.getUTCMinutes())}:${pad(x.getUTCSeconds())}`;
}
function clockNote() {
  if (!clockActive()) return t('clock.asRecorded');
  return t('clock.corrected', { parts: clockParts() });
}
function clockParts() {
  const parts = [];
  if (clockFix.utc) parts.push(t('clock.utc'));
  if (clockFix.offset) parts.push(fmtOffset(clockFix.offset));
  return parts.join(', ');
}
function fmtOffset(sec) {
  const sign = sec < 0 ? '−' : '+'; sec = Math.abs(sec);
  const h = Math.floor(sec / 3600), m = Math.floor(sec % 3600 / 60), s = sec % 60;
  return sign + [h ? t('off.h', { n: h }) : '', h || m ? t('off.m', { n: m }) : '', t('off.s', { n: s })].filter(Boolean).join(' ');
}
$('changeSourceBtn').onclick = () => openSourceDialog('');
$('detectBtn').onclick = () => trySource(() => api('/api/detect'));
$('openPathBtn').onclick = () => trySource(() => api('/api/open', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path: $('pathInput').value.trim() }) }));
$('chooseFileBtn').onclick = () => trySource(() => chooseSource(false));
// A partial card image folder (made with the developer tools) is opened from the desktop
// app's File menu only, so the dialog shows users just the card and image files.
function openCardFolder() { openSourceDialog(''); trySource(() => chooseSource(true)); }
$('pathInput').addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); $('openPathBtn').click(); } });

// ---------- recording list ----------
async function loadRecordings() {
  state.recordings = await api('/api/recordings');
  renderRecordingList();
  if (typeof searchReset === 'function') searchReset();
  routesReset(); healthReset(); refreshHealth(); fillSensSearchAndSettings(); mapWin.driveCache.clear();
  mapState.box = mapState.fitDrive = mapState.drawnDrive = null; // another card's drives
  mapWinChanged();
  // The location index (search, the speed curve and the map) builds in the background,
  // giving way while a video plays; the gauge in the top bar shows how far it has got.
  api('/api/index', { method: 'POST' }).then((j) => showIndexGauge(j.index)).catch(() => {});
  // After a change of language: back to the recording (and Settings) the page was showing.
  let back = null;
  try { back = JSON.parse(sessionStorage.getItem('restore') || 'null'); sessionStorage.removeItem('restore'); } catch {}
  if (back) {
    const r = back.id != null && state.recordings.find((x) => x.id === back.id);
    if (r) selectRecording(r, back.offset || 0);
    if (back.settings) { $('secLang').open = true; $('camerasBtn').click(); }
  }
}

// ---------- recordings: days, then drives (back-to-back recordings), then recordings ----------
const secOf = (shownStr) => parseTime(shownStr).getTime() / 1000;
// The DVR starts a new file every few minutes: the usual gap between starts on this card.
function typicalLength() {
  const st = state.recordings.map((r) => secOf(r.shown)).sort((a, b) => a - b);
  const gaps = [];
  for (let i = 1; i < st.length; i++) { const g = st[i] - st[i - 1]; if (g > 20 && g < 1200) gaps.push(g); }
  gaps.sort((a, b) => a - b);
  return gaps.length ? gaps[Math.floor(gaps.length / 2)] : 300;
}
// A recording's length: measured once known, else the usual length.
const recLength = (r) => (state.info[r.id] && state.info[r.id].available ? state.info[r.id].duration : state.recLen);
// Drives: recordings in time order where each starts within the usual length plus 2 minutes
// of the one before (a longer gap means the vehicle was off).
function drivesOf(recs) {
  const out = [];
  for (const r of recs) {
    const st = secOf(r.shown), last = out[out.length - 1];
    if (last && st - last.lastStart <= state.recLen + 120) { last.recs.push(r); last.lastStart = st; }
    else out.push({ id: r.id, recs: [r], start: st, lastStart: st, day: r.shownDay });
  }
  for (const d of out) state.drives.set(d.id, d);
  return out;
}
const driveEnd = (d) => d.lastStart + recLength(d.recs[d.recs.length - 1]);
const driveSecs = (d) => driveEnd(d) - d.start;
const hhmm = (sec) => { const x = new Date(sec * 1000); return `${pad(x.getHours())}:${pad(x.getMinutes())}`; };
function fmtLong(sec) {
  sec = Math.max(0, Math.round(sec));
  const h = Math.floor(sec / 3600), m = Math.round((sec % 3600) / 60);
  if (h && m === 60) return t('dur.h', { h: h + 1 });
  return h ? (m ? t('dur.hm', { h, m }) : t('dur.h', { h })) : (sec < 60 ? fmtDurShort(sec) : t('dur.m', { m: Math.max(1, m) }));
}
function driveRange(d) { return `${hhmm(d.start)} – ${hhmm(driveEnd(d))}`; }

function makeDrive(d, withRecs) {
  const el = document.createElement('div'); el.className = 'drive'; el.dataset.drive = d.id;
  const head = document.createElement('div'); head.className = 'drive-head';
  head.title = t('list.playDrive');
  head.innerHTML = `<input type="checkbox" class="selbox drivesel"><button type="button" class="drive-x" aria-expanded="false"></button>` +
    `<span class="drive-t"></span><span class="drive-d"></span><span class="drive-s"></span><span class="drive-n"></span>`;
  head.querySelector('.drivesel').title = t('list.selectDrive');
  head.querySelector('.drive-t').textContent = driveRange(d);
  head.querySelector('.drive-d').textContent = fmtLong(driveSecs(d));
  const ds = head.querySelector('.drive-s');
  ds.textContent = t('list.recsN', { n: d.recs.length });
  const nLocked = d.recs.filter((r) => r.locked).length;
  if (nLocked) {
    const l = document.createElement('span'); l.className = 'drive-locked'; l.title = t('list.lockedTitle');
    l.innerHTML = LOCK_ICON; l.append(t('list.lockedN', { n: nLocked }));
    ds.append(' · ', l);
  }
  const x = head.querySelector('.drive-x');
  x.setAttribute('aria-label', t('list.showRecs'));
  if (!withRecs) x.remove();
  head.onclick = (e) => {
    if (e.target.classList.contains('drivesel')) { e.stopPropagation(); selectDay(d.recs, e.target.checked); return; }
    if (e.target === x) { e.stopPropagation(); setDriveOpen(el, !el.classList.contains('open')); return; }
    if (state.selecting) { selectDay(d.recs, !selectable(d.recs).every((r) => state.sel.some((it) => it.key === 'r' + r.id))); return; }
    // The drive already playing: open or close it. Another drive: play it (it opens).
    if (withRecs && state.current && d.recs.includes(state.current)) { setDriveOpen(el, !el.classList.contains('open')); return; }
    playFirstWithVideo(d.recs);
  };
  el.append(head);
  if (withRecs) {
    const list = document.createElement('div'); list.className = 'drive-recs';
    for (const r of d.recs) list.appendChild(makeRow(r));
    const off = document.createElement('div'); off.className = 'drive-off small muted'; off.hidden = true;
    list.append(off);
    el.append(list);
  }
  if (state.current && d.recs.includes(state.current)) el.classList.add('playing');
  fillDriveNotes(el, d);
  // Power-cut recordings' lengths are needed to say how long the power was off.
  const need = d.recs.filter((r) => r.kind === 3 && !(r.id in state.info));
  if (need.length) Promise.all(need.map((r) => getInfo(r).catch(() => {}))).then(() => refreshDrive(d.recs[d.recs.length - 1]));
  return el;
}

const POWER_SVG = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M12 3v9"/><path d="M6.3 6.3a8 8 0 1 0 11.4 0"/></svg>';
const BOLT_SVG = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" aria-hidden="true"><path d="M13 2 4 14h7l-1 8 9-12h-7z"/></svg>';
const hms = (sec) => { const x = new Date(sec * 1000); return `${pad(x.getHours())}:${pad(x.getMinutes())}:${pad(x.getSeconds())}`; };
// Where the DVR lost power (recording type 3, docs/FORMAT.md): within a drive, a power cut
// (how long, once that recording's length is known); at its end, when it was switched off.
function fillDriveNotes(el, d) {
  const notes = el.querySelector('.drive-n');
  if (notes) {
    notes.textContent = '';
    d.recs.forEach((r, i) => {
      if (r.kind !== 3 || i === d.recs.length - 1 || !(r.id in state.info) || !state.info[r.id].available) return;
      const end = secOf(r.shown) + state.info[r.id].duration, gap = secOf(d.recs[i + 1].shown) - end;
      if (gap < 20) return;
      const n = document.createElement('span'); n.className = 'drive-cut';
      n.innerHTML = BOLT_SVG; n.append(t('list.powerCut', { dur: fmtLong(gap), time: hhmm(end) }));
      notes.append(n);
    });
  }
  const off = el.querySelector('.drive-off'), last = d.recs[d.recs.length - 1];
  if (off) {
    off.hidden = last.kind !== 3;
    off.innerHTML = POWER_SVG;
    off.append(t('list.switchedOff', { time: hms(driveEnd(d)) }));
  }
}
function setDriveOpen(el, open) {
  el.classList.toggle('open', open);
  const x = el.querySelector('.drive-x'); if (x) x.setAttribute('aria-expanded', String(open));
  if (open) loadDurations(state.drives.get(Number(el.dataset.drive)).recs);
}
const LOCK_ICON = '<svg class="lock-ico" viewBox="0 0 16 16" aria-hidden="true"><rect x="3" y="7" width="10" height="8" rx="1.5" fill="currentColor"/><path d="M5 7V5a3 3 0 0 1 6 0v2" stroke="currentColor" stroke-width="2" fill="none"/></svg>';
function makeRow(r) {
  const row = document.createElement('div'); row.className = 'rec'; row.dataset.id = r.id;
  const info = state.info[r.id];
  const dur = info ? (info.available ? fmtDurShort(info.duration) : t('list.noData')) : '';
  row.innerHTML = `<span class="t"><input type="checkbox" class="selbox" tabindex="-1"><span>${fmtTimeOfDay(r.shown)}</span></span><span class="dur" data-dur="${r.id}">${dur}</span>`;
  let badge = null;
  if (r.alarm) { // made because of an alarm (an alarm input, G-sensor, speed limit or motion)
    badge = document.createElement('span'); badge.className = 'rec-badge'; badge.textContent = t('list.alarm'); badge.title = t('list.alarmTitle');
    row.querySelector('.t').append(badge);
  }
  if (r.locked) { // kept by the DVR from being recorded over: in the Alarm badge when there is one
    const l = document.createElement('span'); l.className = 'rec-lock'; l.innerHTML = LOCK_ICON;
    l.title = t('list.lockedTitle'); l.setAttribute('role', 'img'); l.setAttribute('aria-label', t('list.locked'));
    (badge || row.querySelector('.t')).append(l);
  }
  if (info && !info.available) row.classList.add('nodata');
  if (state.current === r) row.classList.add('active');
  row.onclick = (e) => onRowClick(r, e);
  return row;
}
// Each drive's length is updated when its last recording's length becomes known.
function refreshDrive(r) {
  for (const d of state.drives.values()) {
    if (d.recs[d.recs.length - 1] !== r) continue;
    for (const el of document.querySelectorAll(`.drive[data-drive="${d.id}"]`)) {
      el.querySelector('.drive-t').textContent = driveRange(d);
      el.querySelector('.drive-d').textContent = fmtLong(driveSecs(d));
      fillDriveNotes(el, d);
    }
  }
}

function renderRecordingList() {
  const byDay = new Map();
  for (const r of state.recordings) {
    r.shown = shown(r.start); r.shownDay = r.shown.slice(0, 10);
    if (!byDay.has(r.shownDay)) byDay.set(r.shownDay, []);
    byDay.get(r.shownDay).push(r);
  }
  for (const recs of byDay.values()) recs.sort((x, y) => (x.shown < y.shown ? -1 : 1));
  state.recLen = typicalLength();
  state.drives = new Map();
  state.byDay = byDay;
  for (const recs of byDay.values()) drivesOf(recs);
  if (!state.recordings.length) showOverlay(t('list.empty'));
  renderCalendar(); // shows them (calendar.js)
}

// The playing recording: highlighted, its drive opened (in the calendar's day).
function markPlaying(r, scroll) {
  document.querySelectorAll('.rec.active').forEach((e) => e.classList.remove('active'));
  document.querySelectorAll('.drive.playing').forEach((e) => e.classList.remove('playing'));
  for (const d of state.drives.values()) {
    if (!d.recs.includes(r)) continue;
    document.querySelectorAll(`.drive[data-drive="${d.id}"]`).forEach((e) => e.classList.add('playing'));
  }
  const row = document.querySelector(`.rec[data-id="${r.id}"]`);
  if (!row) return;
  row.classList.add('active');
  const drv = row.closest('.drive');
  if (drv && !drv.classList.contains('open')) setDriveOpen(drv, true);
  if (scroll && !window.matchMedia('(max-width: 760px), (max-height: 500px)').matches) row.scrollIntoView({ block: 'nearest' });
}

async function loadDurations(recs) {
  // Fill in durations a few at a time so the list stays responsive.
  const todo = recs.filter((r) => !(r.id in state.info));
  const worker = async () => { while (todo.length) { const r = todo.shift(); await getInfo(r).catch(() => {}); } };
  await Promise.all([worker(), worker(), worker()]);
}

async function getInfo(r) {
  if (!(r.id in state.info)) {
    state.info[r.id] = await api(`/api/recording?id=${r.id}`);
    const el = document.querySelector(`[data-dur="${r.id}"]`);
    if (el) {
      el.textContent = state.info[r.id].available ? fmtDurShort(state.info[r.id].duration) : t('list.noData');
      el.closest('.rec')?.classList.toggle('nodata', !state.info[r.id].available);
    }
    refreshDrive(r);
  }
  return state.info[r.id];
}

// ---------- cameras ----------
function visibleCameras(r) { const v = r.cameras.filter((c) => !state.hidden.has(c)); return v.length ? v : r.cameras; }

function renderTabs() {
  const tabs = $('tabs'); tabs.innerHTML = '';
  if (!state.current) return;
  const vis = visibleCameras(state.current);
  const grid = state.view === 'grid' && vis.length > 1;
  // Multi-view, with its Layout menu right beside it, then one button per camera.
  const lb = document.createElement('button'); lb.id = 'layoutBtn'; lb.className = 'layout-btn';
  lb.textContent = t('tabs.layout'); lb.title = t('tabs.layoutTitle');
  lb.setAttribute('aria-haspopup', 'true');
  lb.onclick = (e) => { e.stopPropagation(); toggleLayoutMenu(); };
  if (vis.length > 1) {
    const tg = togetherCameras(state.current);
    const b = document.createElement('button'); b.className = 'multi-btn';
    b.textContent = t('tabs.multi');
    b.title = t('tabs.multiTitle', { who: tg.length === vis.length ? t('cam.all') : listCams(tg) });
    b.classList.toggle('active', grid);
    b.onclick = () => { if (!grid) setView('grid'); };
    const g = document.createElement('span'); g.className = 'multi-group';
    g.append(b, lb);
    tabs.appendChild(g);
  }
  for (const c of vis) {
    const b = document.createElement('button'); b.textContent = camName(c);
    b.classList.toggle('active', !grid && c === state.camera);
    b.onclick = () => { if (grid || c !== state.camera) setView('single', c); };
    tabs.appendChild(b);
  }
  if (vis.length < 2) tabs.appendChild(lb); // one camera: only the map placement applies
}

$('camerasBtn').onclick = () => {
  const all = [...new Set(state.recordings.flatMap((r) => r.cameras))].sort((a, b) => a - b);
  const box = $('camChecks'); box.innerHTML = '';
  if (!all.length) box.textContent = t('set.openCardFirst');
  for (const c of all) {
    const l = document.createElement('label');
    const cb = document.createElement('input'); cb.type = 'checkbox'; cb.checked = !state.hidden.has(c);
    cb.onchange = () => {
      cb.checked ? state.hidden.delete(c) : state.hidden.add(c);
      localStorage.setItem('hiddenCameras', JSON.stringify([...state.hidden]));
      if (state.current) {
        const vis = visibleCameras(state.current);
        if (!vis.includes(state.camera)) state.camera = vis[0];
        renderTabs();
        if (state.info[state.current.id]?.available) startPlayback(currentOffset());
      }
    };
    l.append(cb, document.createTextNode(' ' + camName(c))); box.appendChild(l);
  }
  syncMapSettings();
  $('unitMph').checked = useMph();
  fillClockFields();
  syncUpdateSettings(); $('updStatus').textContent = '';
  fillLangSelect();
  settingSummaries();
  $('camDialog').showModal();
};

// ---------- settings: language and the section summaries ----------
function fillLangSelect() {
  const sel = $('langSel'); sel.innerHTML = '';
  const dev = I18N.LANGS[I18N.deviceLang()];
  sel.add(new Option(t('set.langAuto', { lang: dev.name }), 'auto'));
  for (const [code, L] of Object.entries(I18N.LANGS)) {
    // Each language in its own words, and in English too, so every name can be read.
    sel.add(new Option(L.name === L.english ? L.name : `${L.name} — ${L.english}`, code));
  }
  sel.value = I18N.chosen;
  const nf = I18N.noFont;
  $('langNoFont').hidden = !nf;
  if (nf) $('langNoFont').textContent = t('set.noFont', { lang: I18N.LANGS[nf].english });
  $('langNote').hidden = I18N.lang === 'en';
}
// A new language: reload the page in it, then come back to the same recording and moment.
$('langSel').onchange = () => {
  I18N.set($('langSel').value);
  try {
    sessionStorage.setItem('restore', JSON.stringify({ id: state.current ? state.current.id : null, offset: state.current ? currentOffset() : 0, settings: true }));
  } catch {}
  location.reload();
};
// Each section's heading shows its current setting, so it needn't be opened to see it.
function settingSummaries() {
  const L = I18N.LANGS[I18N.lang];
  $('sumLang').textContent = L.name + t('p.dot') + speedUnit();
  const all = [...new Set(state.recordings.flatMap((r) => r.cameras))].sort((a, b) => a - b);
  const vis = all.filter((c) => !state.hidden.has(c));
  $('sumCams').textContent = !all.length || vis.length === all.length ? t('set.sumAllCams') : listCams(vis);
  $('sumClock').textContent = clockActive() ? clockParts() : t('set.sumClockNone');
  const ms = $('mapLayerSel');
  $('sumMap').textContent = ms.selectedIndex >= 0 ? ms.options[ms.selectedIndex].text : '';
  $('sumUpd').textContent = t($('updAuto').checked ? 'set.sumUpdOn' : 'set.sumUpdOff', { version: state.version || '' });
  fillSensSettings(); // events.js
}
$('camDialog').addEventListener('change', settingSummaries);
$('camDialog').addEventListener('input', settingSummaries);
// Which sections are open is remembered.
for (const d of document.querySelectorAll('#camDialog details')) {
  try { d.open = JSON.parse(localStorage.getItem('setOpen') || '[]').includes(d.id); } catch {}
  d.addEventListener('toggle', () => {
    const open = [...document.querySelectorAll('#camDialog details[open]')].map((x) => x.id);
    localStorage.setItem('setOpen', JSON.stringify(open));
  });
}

// ---------- clock correction settings ----------
function fillClockFields() {
  $('clkUtcText').textContent = t('set.utc', { tz: Intl.DateTimeFormat().resolvedOptions().timeZone || t('set.localTime') });
  $('clkUtc').checked = clockFix.utc;
  const o = Math.abs(clockFix.offset);
  $('clkSign').value = clockFix.offset < 0 ? '-1' : '1';
  $('clkH').value = Math.floor(o / 3600); $('clkM').value = Math.floor(o % 3600 / 60); $('clkS').value = o % 60;
  $('clkActual').value = '';
  clockPreview();
}
function clockPreview() {
  const r = state.current || state.recordings[state.recordings.length - 1];
  $('clkPreview').textContent = r ? t('set.clockExample', { dvr: r.start, shown: shown(r.start) }) : '';
}
function applyClock() {
  localStorage.setItem('dvrClockUtc', clockFix.utc ? '1' : '0');
  localStorage.setItem('dvrClockOffset', String(clockFix.offset));
  if (state.recordings.length) renderRecordingList();
  const r = state.current;
  if (r) {
    $('recTitle').textContent = `${dayLabel(r.shownDay)} · ${fmtTimeOfDay(r.shown)}`;
    if (state.info[r.id]?.available) updateRecSub(r, state.info[r.id]);
  }
  marks.in = marks.out = null; $('markIn').textContent = $('markOut').textContent = '–';
  if (mapState.route) { clearRouteLayers(); if (mapState.on) drawTrack(); }
  clockPreview();
}
function clockFromFields() {
  const n = (id) => Math.max(0, Math.floor(Number($(id).value) || 0));
  clockFix.utc = $('clkUtc').checked;
  clockFix.offset = Number($('clkSign').value) * (n('clkH') * 3600 + n('clkM') * 60 + n('clkS'));
  applyClock();
}
for (const id of ['clkUtc', 'clkSign', 'clkH', 'clkM', 'clkS']) $(id).addEventListener('change', clockFromFields);
// "The real time at this moment is HH:MM:SS" -> adjust the offset so the current video shows it.
$('clkFromVideo').onclick = () => {
  const m = $('clkActual').value.trim().match(/^(?:(\d{4}-\d\d-\d\d)\s+)?(\d{1,2}):(\d\d)(?::(\d\d))?$/);
  if (!state.current || !session || !session.video) { $('clkPreview').textContent = t('set.clockPlayFirst'); return; }
  if (!m) { $('clkPreview').textContent = t('set.clockForm'); return; }
  const now = new Date(shownDate(state.current.start).getTime() + Math.floor(currentOffset()) * 1000);
  const want = m[1] ? parseTime(`${m[1]} 00:00:00`) : new Date(now.getFullYear(), now.getMonth(), now.getDate());
  want.setHours(Number(m[2]), Number(m[3]), Number(m[4] || 0));
  let diff = Math.round((want - now) / 1000);
  if (!m[1]) { while (diff > 43200) diff -= 86400; while (diff < -43200) diff += 86400; } // nearest day
  clockFix.offset += diff;
  applyClock();
  fillClockFields();
};

// ---------- selection ----------
async function selectRecording(r, offset = 0) {
  hideRouteView(); // routes.js
  state.current = r;
  playSeq++;
  setWatching(true); // on a phone: the Watch screen
  // In a narrow window elsewhere the list is below the player: bring the player into view.
  if (!isPhoneApp() && window.matchMedia('(max-width: 760px), (max-height: 500px)').matches) window.scrollTo({ top: 0, behavior: 'smooth' });
  calendarPlaying(r); // its day in the calendar
  markPlaying(r, true);
  const vis = visibleCameras(r);
  if (state.camera === null || !vis.includes(state.camera)) state.camera = vis[0];
  renderTabs();
  $('recTitle').textContent = `${dayLabel(r.shownDay)} · ${fmtTimeOfDay(r.shown)}`;
  $('recSub').textContent = t('rec.loading');
  let info;
  try { info = await getInfo(r); } catch (e) { showOverlay(e.message, true); return; }
  if (state.current !== r) return;
  if (!info.available) {
    stopPlayback(); $('clock').hidden = true; $('playBtn').disabled = true; $('seek').disabled = true;
    for (const id of ['markInBtn', 'markOutBtn', 'addSelBtn']) $(id).disabled = true;
    $('recSub').textContent = t('rec.gone');
    showOverlay(t('rec.noVideo'), true);
    return;
  }
  updateRecSub(r, info);
  $('seek').max = Math.max(1, Math.floor(info.duration)); $('seek').disabled = false;
  $('durTime').textContent = fmtDur(info.duration);
  $('playBtn').disabled = false;
  for (const id of ['markInBtn', 'markOutBtn', 'exportBtn', 'fsBtn', 'addSelBtn']) $(id).disabled = false;
  startPlayback(offset);
  loadTrack(r);
}

function updateRecSub(r, info) {
  $('recSub').textContent = t('rec.sub', { from: fmtTimeOfDay(shown(r.start)), to: fmtTimeOfDay(shown(info.end)), dur: fmtDur(info.duration), note: clockNote() });
}

// Play the first of recs that still has video, skipping recordings the DVR has recorded
// over ("no data"). Looks at up to 60 recordings; if none has video, shows the first.
let playSeq = 0;
async function playFirstWithVideo(recs, offset = 0) {
  if (!recs.length) return;
  const seq = ++playSeq;
  for (const r of recs.slice(0, 60)) {
    const info = await getInfo(r).catch(() => null);
    if (seq !== playSeq) return; // something else was chosen meanwhile
    if (info && info.available) { selectRecording(r, offset); return; }
    offset = 0;
  }
  selectRecording(recs[0]);
}

// Previous/next recording that has video (the server skips the empty ones quickly).
async function step(dir) {
  const from = state.current; if (!from) return;
  const seq = ++playSeq;
  let id = -1;
  try { id = (await api(`/api/nextvideo?id=${from.id}&dir=${dir}`)).id; } catch {}
  if (seq !== playSeq || state.current !== from) return; // something else was chosen meanwhile
  const r = id >= 0 && state.recordings.find((x) => x.id === id);
  if (r) { selectRecording(r); return; }
  // Nothing further with video: stay here, and say so.
  const sub = $('recSub'), was = sub.textContent;
  sub.textContent = t(dir > 0 ? 'rec.noLater' : 'rec.noEarlier');
  setTimeout(() => { if (state.current === from && sub.textContent === t(dir > 0 ? 'rec.noLater' : 'rec.noEarlier')) sub.textContent = was; }, 4000);
}
$('prevBtn').onclick = () => step(-1);
$('nextBtn').onclick = () => step(1);

// ---------- playback ----------
// One stream from the server carries every camera being shown (single camera, or the
// side-by-side grid). Each camera has its own <video> + JMuxer; the first camera to start
// is the "master" that the clock, audio and seek bar follow, and the others are kept in
// step with it (see syncCameras).
let session = null; // {ctrl, cams, players: {cam: {video, jm, base, started}}, master, video, base, startDate, done, audio}

function stopPlayback() {
  if (!session) return;
  session.stopped = true;
  for (const a of Object.values(session.audios || {})) a.stop();
  try { session.ctrl.abort(); } catch (_) {}
  for (const p of Object.values(session.players || {})) { try { p.jm && p.jm.destroy(); } catch (_) {} }
  session = null;
}

// Builds one cell (video + label) per camera in the stage.
function buildCells(cams, grid) {
  const box = $('videos');
  parkMap(); // the map may be a tile in here
  box.innerHTML = '';
  box.className = 'videos' + (grid ? ' grid' : '');
  const out = {};
  for (const c of cams) {
    const cell = document.createElement('div'); cell.className = 'cell'; cell.dataset.cam = c;
    const v = document.createElement('video'); v.muted = true; v.playsInline = true;
    cell.appendChild(v);
    if (grid) {
      const b = document.createElement('button'); b.className = 'cam-label'; b.textContent = camName(c) + ' ⤢';
      b.title = t('cell.showOnly', { cam: camName(c) });
      b.onclick = (e) => { e.stopPropagation(); setView('single', c); };
      cell.appendChild(b);
      // In a layout with a large camera, a click on a small one makes it the large one.
      cell.addEventListener('click', () => {
        if (!cell.classList.contains('small') || state.camera === c) return;
        state.camera = c; applyLayout(); hideLayoutMenu();
      });
    }
    box.appendChild(cell);
    out[c] = v;
  }
  viewCams = cams;
  applyLayout();
  return out;
}

// ---------- viewing layout ----------
// The same arrangements as export (planLayout): a grid, one camera large with the others
// beside, below or as small pictures. The map, when it's on (Map button or G), goes beside
// the cameras (a panel: at the side, or below them when the window is portrait; a tile of
// its own in full screen) or in the corner of the large camera. The arrangement keeps its
// proportions and is fitted into the space there is. Portrait windows (phones held
// upright) get the layouts that suit a tall, narrow space, and remember their own choice.
let viewCams = [];
const isPortrait = () => window.innerHeight > window.innerWidth;
const PORTRAIT_LAYOUTS = ['grid', 'stacked', 'bottom', 'pip'];
const viewLayoutsFor = (n) => layoutsFor(n).filter((l) => !isPortrait() || PORTRAIT_LAYOUTS.includes(l));
const VIEW_LAYOUT_KEY = (n) => (n === 2 ? 'viewLayout2' : 'viewLayoutN') + (isPortrait() ? 'P' : '');
function viewLayout(n = viewCams.length) {
  if (n <= 1) return 'single';
  const l = localStorage.getItem(VIEW_LAYOUT_KEY(n)), ok = viewLayoutsFor(n);
  return ok.includes(l) ? l : ok[0];
}
// Where the map goes when it's on: 'beside' (a panel beside the video, or below it in
// portrait), 'tile' (a tile among the cameras) or 'corner' (an older choice 'panel' is 'beside').
function mapPlace() { const p = localStorage.getItem('mapPlace'); return p === 'corner' || p === 'tile' ? p : 'beside'; }
const cornerFits = (layout) => cornerAllowed(layout) && !isPortrait();
const inFullscreen = () => $('player').classList.contains('fs');
// '' (no map), 'panel' (beside the video, outside it), or a planLayout position: 'right' (a
// column on the right, for the panel in full screen), 'beside' (a tile) or 'corner'.
function viewMapPos(layout = viewLayout(), place = mapPlace()) {
  if (!mapState.on) return '';
  if (place === 'corner' && cornerFits(layout)) return 'corner';
  if (place === 'tile' && layout !== 'single') return 'beside';
  return inFullscreen() ? 'right' : 'panel'; // in full screen, a column on the right like the panel
}
const viewMain = () => Math.max(0, viewCams.indexOf(state.camera));
function viewPlan() {
  const layout = viewLayout(), pos = viewMapPos(layout);
  return planLayout(viewCams.length || 1, layout, pos === 'panel' ? '' : pos, viewMain(), false);
}
// Puts the map panel back in its place beside the video.
function parkMap() {
  const mp = $('mapPanel');
  if (mp.parentElement !== $('view')) { $('view').appendChild(mp); mp.className = 'mappanel'; mp.removeAttribute('style'); }
}
function applyLayout() {
  const box = $('videos'), plan = viewPlan(), pos = viewMapPos();
  box.dataset.w = plan.W; box.dataset.h = plan.H;
  const pct = (q) => ({ left: q.x / plan.W * 100 + '%', top: q.y / plan.H * 100 + '%', width: q.w / plan.W * 100 + '%', height: q.h / plan.H * 100 + '%' });
  const cells = [...box.querySelectorAll('.cell')];
  const large = plan.layout !== 'single' && plan.layout !== 'grid' && plan.layout !== 'stacked';
  for (const tile of plan.tiles) {
    if (tile.kind === 'map') continue;
    const cell = cells.find((c) => Number(c.dataset.cam) === viewCams[tile.cam]);
    if (!cell) continue;
    Object.assign(cell.style, pct(tile));
    cell.classList.toggle('inset', !!tile.inset);
    cell.classList.toggle('small', large && tile.kind !== 'big');
    cell.classList.toggle('big', large && tile.kind === 'big');
    cell.title = large && tile.kind !== 'big' ? t('cell.makeLarge', { cam: camName(viewCams[tile.cam]) }) : '';
  }
  const mp = $('mapPanel'), mt = plan.tiles.find((x) => x.kind === 'map');
  if (mt) {
    if (mp.parentElement !== box) box.appendChild(mp);
    mp.className = 'mappanel in-video' + (mt.inset ? ' inset' : '');
    Object.assign(mp.style, pct(mt));
    mp.hidden = false;
  } else {
    parkMap();
    mp.hidden = pos !== 'panel';
  }
  $('mapBtn').classList.toggle('on', !!mapState.on);
  fitVideos();
  if (mapState.on && mapState.map) setTimeout(() => { if (!mapState.map) return; mapState.map.invalidateSize(); if (mapState.route) fitRoute(); else drawTrack(); }, 0);
  if (!$('layoutMenu').hidden) renderLayoutMenu();
}
// Sizes the arrangement to fit the stage, keeping its proportions (letterboxed).
function fitVideos() {
  const box = $('videos'), st = $('stage');
  const W = Number(box.dataset.w) || 16, H = Number(box.dataset.h) || 9;
  // In a portrait window the stage takes the arrangement's shape, and the map goes below.
  document.body.classList.toggle('portrait', isPortrait());
  st.style.aspectRatio = isPortrait() && !inFullscreen() ? `${W} / ${H}` : '';
  const sw = st.clientWidth, sh = st.clientHeight;
  if (!sw || !sh) return;
  const f = Math.min(sw / W, sh / H), w = Math.round(W * f), h = Math.round(H * f);
  Object.assign(box.style, { width: w + 'px', height: h + 'px', left: Math.round((sw - w) / 2) + 'px', top: Math.round((sh - h) / 2) + 'px' });
}
let fitTimer = null, wasPortrait = isPortrait();
function onShapeChange() {
  if (isPortrait() === wasPortrait) return false;
  wasPortrait = isPortrait(); applyLayout(); // portrait and landscape have their own layouts
  return true;
}
window.addEventListener('resize', onShapeChange);
new ResizeObserver(() => {
  if (onShapeChange()) return;
  fitVideos();
  clearTimeout(fitTimer);
  fitTimer = setTimeout(() => { if (mapState.on && mapState.map) mapState.map.invalidateSize(); }, 150);
}).observe($('stage'));

// The Layout menu: pictures of the arrangements, the large camera, and where the map goes.
function toggleLayoutMenu() { $('layoutMenu').hidden ? showLayoutMenu() : hideLayoutMenu(); }
function placeLayoutMenu() {
  const btn = $('layoutBtn'), menu = $('layoutMenu'), pl = $('player');
  if (!btn) return;
  const b = btn.getBoundingClientRect(), p = pl.getBoundingClientRect();
  menu.style.top = Math.round(b.bottom - p.top + 6) + 'px';
  menu.style.left = Math.round(Math.max(0, Math.min(b.left - p.left, p.width - menu.offsetWidth))) + 'px';
  menu.style.right = 'auto';
}
function showLayoutMenu() { renderLayoutMenu(); $('layoutMenu').hidden = false; placeLayoutMenu(); $('layoutBtn')?.classList.add('on'); wakeControls(); }
function hideLayoutMenu() { $('layoutMenu').hidden = true; $('layoutBtn')?.classList.remove('on'); }
// A layout picture with the map panel drawn beside it, or below it in portrait (green, apart from the video).
function withPanel(pic, panel) {
  if (!panel) return pic;
  const w = document.createElement('span'); w.className = 'lay-wrap' + (isPortrait() ? ' below' : '');
  const m = document.createElement('i'); m.className = 'lay-panel';
  if (isPortrait()) m.style.width = pic.style.width; else m.style.height = pic.style.height;
  w.append(pic, m);
  return w;
}
// One picture in the menu: n cameras in a layout, with the map at `place` (if it's on).
function layoutCard({ n, layout, cams, main, place, name, sub, selected, onclick }) {
  const pos = viewMapPos(layout, place);
  const plan = planLayout(n, layout, pos === 'panel' ? '' : pos, main, false);
  const b = document.createElement('button'); b.type = 'button'; b.className = 'lay-card' + (selected ? ' sel' : '');
  b.title = describeLayout(plan, cams, main, false) + (pos === 'panel' ? t('p.sentence') + mapPanelWhere() : '');
  b.setAttribute('aria-pressed', String(selected));
  b.setAttribute('aria-label', `${name}${sub ? ', ' + sub : ''}: ${b.title}`);
  const nm = document.createElement('span'); nm.textContent = name;
  b.append(withPanel(layoutPicture(plan, pos === 'panel' ? 52 : 64), pos === 'panel'), nm);
  if (sub) { const s2 = document.createElement('span'); s2.className = 'lay-sub'; s2.textContent = sub; b.append(s2); }
  b.onclick = onclick;
  return b;
}
const mapPanelWhere = () => t(isPortrait() ? 'lm.mapBelow' : 'lm.mapBeside');
const placeName = (place, layout) => t(place === 'corner' ? 'place.corner' : place === 'tile' ? `place.tile.${layout}` : isPortrait() ? 'place.below' : 'place.beside');
// The map positions to offer with a layout (the same as export): beside (or below), as a
// tile among the cameras, and in the corner where it fits.
const placesFor = (layout) => (!mapState.on ? ['']
  : layout === 'single' ? (cornerFits(layout) ? ['beside', 'corner'] : ['beside'])
  : cornerFits(layout) ? ['beside', 'tile', 'corner'] : ['beside', 'tile']);
const effectivePlace = (layout) => { const v = viewMapPos(layout); return v === 'corner' ? 'corner' : v === 'beside' ? 'tile' : 'beside'; };
function renderLayoutMenu() {
  const tg = state.current ? togetherCameras(state.current) : viewCams;
  const single = viewCams.length <= 1; // on one camera
  const n = single ? tg.length : viewCams.length, multi = n > 1, cur = viewLayout(n);
  const curPlace = effectivePlace(cur);
  // Which cameras are shown together.
  const vis = state.current ? visibleCameras(state.current) : [];
  const together = state.current ? togetherCameras(state.current) : [];
  const cb = $('viewCams'); cb.innerHTML = '';
  $('viewCamsRow').hidden = single || vis.length < 2; // Multi-view only
  for (const c of vis) {
    const l = document.createElement('label');
    const x = document.createElement('input'); x.type = 'checkbox'; x.value = c;
    x.checked = together.includes(c);
    // At least two stay ticked: one camera on its own is what the Camera buttons are for.
    x.disabled = x.checked && together.length <= 2;
    l.title = x.disabled ? t('lm.atLeastTwo') : '';
    x.onchange = () => {
      const now = vis.filter((v) => !state.leftOut.has(v));
      if (!x.checked && now.length <= 2 && now.includes(c)) { x.checked = true; return; }
      x.checked ? state.leftOut.delete(c) : state.leftOut.add(c);
      localStorage.setItem('leftOutCameras', JSON.stringify([...state.leftOut]));
      if (state.camera === c && !x.checked) state.camera = togetherCameras(state.current)[0];
      setView('grid');
    };
    l.append(x, document.createTextNode(' ' + (c + 1)));
    cb.append(l);
  }
  // On one camera: where its map goes (when the map is on), then Multi-view's layouts.
  const one = $('viewSingleCards'); one.innerHTML = '';
  const oneCurPlace = effectivePlace('single');
  if (single && mapState.on) {
    for (const place of placesFor('single')) {
      one.append(layoutCard({
        n: 1, layout: 'single', cams: [state.camera ?? 0], main: 0, place,
        name: t(place === 'corner' ? 'one.corner' : isPortrait() ? 'one.below' : 'one.beside'), sub: '',
        selected: place === oneCurPlace,
        onclick: () => { localStorage.setItem('mapPlace', place); applyLayout(); },
      }));
    }
  }
  $('viewSingleRow').hidden = !one.children.length;
  $('viewMultiHead').hidden = true;
  const cards = $('viewLayoutCards'); cards.innerHTML = '';
  if (multi && !single) { // on one camera, Multi-view's layouts are left to the Multi-view button
    const cams = single ? tg : viewCams, mi = Math.max(0, cams.indexOf(state.camera));
    for (const l of viewLayoutsFor(n)) {
      for (const place of placesFor(l)) {
        cards.append(layoutCard({
          n, layout: l, cams, main: mi, place,
          name: layoutName(l, n), sub: place ? placeName(place, l) : '',
          selected: !single && l === cur && (!place || place === curPlace),
          onclick: () => {
            localStorage.setItem(VIEW_LAYOUT_KEY(n), l);
            if (place) localStorage.setItem('mapPlace', place);
            applyLayout();
          },
        }));
      }
    }
  }
  const showMain = !single && multi && !['grid', 'stacked'].includes(cur);
  $('viewMainRow').hidden = !showMain;
  $('viewTip').hidden = !showMain;
  if (showMain) {
    const sel = $('viewMain'); sel.innerHTML = '';
    for (const c of viewCams) sel.add(new Option(camName(c), c));
    sel.value = viewCams[viewMain()];
  }
  const oneNoMap = single && !mapState.on;
  $('viewLayoutDesc').textContent = oneNoMap
    ? t('lm.oneFull', { cam: camName(state.camera ?? 0) }) + (mapState.track ? t('p.sentence') + t('lm.turnOnMap') : '')
    : describeLayout(viewPlan(), viewCams.length ? viewCams : [state.camera ?? 0], viewMain(), false) + (viewMapPos() === 'panel' ? t('p.sentence') + mapPanelWhere() : '');
  // The map itself is switched on and off with the Map button.
  $('viewMapOff').hidden = !mapState.track || mapState.on || single;
  $('viewMapNone').hidden = !!mapState.track || !state.current;
}
$('viewMain').onchange = () => { state.camera = Number($('viewMain').value); applyLayout(); };
document.addEventListener('pointerdown', (e) => {
  if ($('layoutMenu').hidden || e.target.closest('#layoutMenu, #layoutBtn')) return;
  hideLayoutMenu();
});

function currentOffset() {
  if (!session || !session.video) return Number($('seek').value) || 0;
  return session.base + (session.video.currentTime || 0);
}

// The cameras shown together: the visible ones, less those unticked in the Layout menu.
function togetherCameras(r) {
  const vis = visibleCameras(r), tg = vis.filter((c) => !state.leftOut.has(c));
  return tg.length ? tg : vis;
}
function camerasToShow(r) {
  const vis = visibleCameras(r);
  if (state.view !== 'grid' || vis.length < 2) return [state.camera];
  const tg = togetherCameras(r);
  if (!tg.includes(state.camera)) state.camera = tg[0]; // the large camera is one of them
  return tg;
}

// H.265 (HEVC) plays only where the device has a decoder for it.
const H265_TYPE = 'video/mp4; codecs="hvc1.1.6.H123.0"';
const canPlayCodec = (codec) => codec !== 'H.265' || (!!window.MediaSource && MediaSource.isTypeSupported(H265_TYPE));

// Opens a camera's player once its format and frame rate are known (they can differ from
// camera to camera). JMuxer must not be fed until its MediaSource is open (p.ready), or no
// buffer is ever created.
function openPlayer(p, fps, codec) {
  const open = new Promise((res) => {
    p.jm = new JMuxer({ node: p.video, mode: 'video', videoCodec: codec === 'H.265' ? 'H265' : 'H264', fps, flushingTime: 100, clearBuffer: true, debug: !!window.__dbg, onReady: () => res() });
  });
  if (codec === 'H.265') fixH265Size(p.jm);
  p.ready = Promise.race([open, sleep(5000)]);
  p.fps = fps; p.fed = 0; // fed: milliseconds of video given to the player so far
}

// The picture size and color format in an H.265 SPS (its bytes, with the 2-byte NAL header).
function h265Size(nal) {
  const b = []; // without the "emulation prevention" 3s
  for (let i = 2, zeros = 0; i < nal.length; i++) {
    if (zeros >= 2 && nal[i] === 3) { zeros = 0; continue; }
    zeros = nal[i] ? 0 : zeros + 1; b.push(nal[i]);
  }
  let pos = 0;
  const bit = () => ((b[pos >> 3] || 0) >> (7 - (pos++ & 7))) & 1;
  const bits = (n) => { let v = 0; while (n--) v = v * 2 + bit(); return v; };
  const ue = () => { let n = 0; while (n < 32 && !bit()) n++; return 2 ** n - 1 + bits(n); };
  bits(4); const layers = bits(3); bits(1);
  pos += 96; // general profile, tier and level
  const sub = [];
  for (let i = 0; i < layers; i++) sub.push([bit(), bit()]);
  if (layers) pos += 2 * (8 - layers);
  for (const [profile, level] of sub) pos += (profile ? 88 : 0) + (level ? 8 : 0);
  ue(); const chroma = ue(); if (chroma === 3) bit();
  let w = ue(), h = ue();
  if (bit()) { const x = chroma === 1 || chroma === 2 ? 2 : 1, y = chroma === 1 ? 2 : 1; w -= x * (ue() + ue()); h -= y * (ue() + ue()); }
  return { w, h, chroma };
}

// JMuxer misreads the size when the SPS describes temporal layers, as the DVR's do (it
// makes 1920x1080 into 63x16, and Safari then shows a corner of the picture): correct it.
function fixH265Size(jm) {
  const tr = jm.remuxController && jm.remuxController.tracks.video;
  if (!tr || !tr.parseSPS) return;
  const parse = tr.parseSPS;
  tr.parseSPS = function (nal) {
    parse.call(this, nal);
    const z = h265Size(nal);
    if (z.w < 16 || z.h < 16 || z.w > 8192 || z.h > 8192) return;
    this.mp4track.width = z.w; this.mp4track.height = z.h;
    this.mp4track.hvcC.chroma_format_idc = z.chroma;
  };
}

// JMuxer gives every frame a whole number of milliseconds: at 30 frames a second that is 33
// instead of 33.3, and the picture would run ahead of the clock by 3 s in 5 minutes. Switch
// between the two whole numbers either side so the total stays right.
function feedVideo(p, data) {
  const tr = p.jm.remuxController && p.jm.remuxController.tracks.video, exact = 1000 / p.fps;
  if (!tr || Number.isInteger(exact)) { p.jm.feed({ video: data }); return; }
  const before = tr.kfCounter;
  tr.frameDuration = p.fed < before * exact ? Math.ceil(exact) : Math.floor(exact);
  p.jm.feed({ video: data });
  p.fed += (tr.kfCounter - before) * tr.frameDuration;
}

// A camera in a format this device can't play: say so, unless another camera is showing.
function noDecoder(s, cam, codec) {
  s.players[cam].noDecoder = true;
  if (s.master === null) showOverlay(t('play.noDecoder', { codec }), true);
  if (s.cams.every((c) => s.players[c].noDecoder)) { s.stopped = true; s.ctrl.abort(); }
}

// JMuxer calls H.265 video "hev1" inside the file while announcing it as "hvc1"; Apple's
// player only takes the name it was told. Give the start of each H.265 file the right one.
if (window.MediaSource) {
  const add = MediaSource.prototype.addSourceBuffer;
  MediaSource.prototype.addSourceBuffer = function (type) {
    const sb = add.call(this, type);
    if (!/hvc1/.test(type)) return sb;
    const append = sb.appendBuffer;
    sb.appendBuffer = function (data) {
      const b = data instanceof Uint8Array ? data : new Uint8Array(data);
      if (b.length > 8 && b[4] === 0x66 && b[5] === 0x74) { // "ftyp": the header, sent first
        for (let i = 8; i + 4 <= Math.min(b.length, 4096); i++) {
          if (b[i] === 0x68 && b[i + 1] === 0x65 && b[i + 2] === 0x76 && b[i + 3] === 0x31) { b[i + 1] = 0x76; b[i + 2] = 0x63; break; }
        }
      }
      return append.call(this, b);
    };
    return sb;
  };
}

async function startPlayback(offset) {
  stopPlayback();
  const r = state.current;
  if (!r) return;
  const cams = camerasToShow(r);
  const grid = cams.length > 1;
  const videos = buildCells(cams, grid);
  const s = session = { ctrl: new AbortController(), cams, players: {}, master: null, video: null, base: offset, startDate: null, done: false, stopped: false };
  showOverlay(t('play.loading'));
  $('clock').hidden = true;
  let resp;
  try {
    resp = await fetch(`/api/stream?id=${r.id}&cameras=${cams.join(',')}&t=${offset.toFixed(1)}&speed=${state.rate}`, { signal: s.ctrl.signal });
  } catch (e) { if (!s.stopped) showOverlay(t('play.readError', { msg: e.message }), true); return; }
  if (s.stopped) return;
  if (!resp.ok) {
    const body = await resp.json().catch(() => ({}));
    showOverlay(t('play.camError', { who: grid ? t('cam.cameras') : camName(cams[0]), msg: body.error ? errorText(body.error) : t('play.noVideoHere') }), true);
    return;
  }
  const recStart = parseTime(r.start);
  for (const c of cams) s.players[c] = { video: videos[c], base: 0, started: false, playing: false, jm: null, ready: null };
  const reader = resp.body.getReader();
  s.audios = {}; // camera -> AudioTrack: the sound recorded with each camera
  showSoundCams(s);
  let pending = new Uint8Array(0);
  const text = new TextDecoder();
  try {
    while (!s.stopped) {
      // Keep about 20 s buffered ahead of the playhead; pause reading otherwise.
      const mv = s.video;
      while (!s.stopped && mv && mv.buffered.length && mv.buffered.end(mv.buffered.length - 1) - mv.currentTime > 20 * Math.max(1, state.rate)) await sleep(250);
      if (s.stopped) break;
      const { done, value } = await reader.read();
      if (done) break;
      // Unpack frames: [kind:1][camera:1][len:4 LE][data]
      const buf = new Uint8Array(pending.length + value.length);
      buf.set(pending); buf.set(value, pending.length);
      let pos = 0;
      const feeds = [];
      while (buf.length - pos >= 6) {
        const len = buf[pos + 2] | (buf[pos + 3] << 8) | (buf[pos + 4] << 16) | (buf[pos + 5] << 24);
        if (buf.length - pos - 6 < len) break;
        const kind = buf[pos], cam = buf[pos + 1];
        const data = buf.subarray(pos + 6, pos + 6 + len);
        if (kind === 86 /* V */) feeds.push([cam, data]);
        else if (kind === 65 /* A */) {
          if (!s.audios[cam]) { s.audios[cam] = new AudioTrack(); showSoundCams(s); }
          s.audios[cam].add(data);
        }
        else if (kind === 83 /* S */ && s.players[cam]) {
          const [start, fps, codec] = text.decode(data).split('|');
          if (!canPlayCodec(codec)) { noDecoder(s, cam, codec); }
          else {
            const p = s.players[cam];
            openPlayer(p, Number(fps) || 25, codec);
            p.base = (parseTime(start) - recStart) / 1000;
            p.started = true;
            if (s.master === null) {
              s.master = cam; s.video = p.video; s.base = p.base; s.startDate = parseTime(start);
              p.video.id = 'video';
            }
          }
        }
        pos += 6 + len;
      }
      pending = buf.slice(pos);
      for (const [cam, data] of feeds) {
        const p = s.players[cam];
        if (!p || !p.jm) continue;
        await p.ready;
        if (s.stopped) return;
        feedVideo(p, data);
        if (!p.playing) {
          p.playing = true;
          setTimeout(() => {
            if (s.stopped) return;
            p.video.playbackRate = state.rate;
            if (cam === s.master) { if (!s.userPaused) p.video.play().catch(() => {}); showOverlay(''); $('clock').hidden = false; }
          }, 300);
        }
      }
    }
  } catch (e) { if (!s.stopped) showOverlay(t('play.readError2', { msg: e.message }), true); }
  s.done = true;
}

// Keeps the other cameras in step with the master: small speed changes for small
// differences, a jump for big ones, and the same play/pause state.
function syncCameras() {
  const s = session;
  const mp = s && s.master !== null && s.players[s.master];
  if (mp && mp.video.playbackRate !== state.rate) mp.video.playbackRate = state.rate;
  if (!s || s.master === null || s.cams.length < 2) return;
  const m = s.players[s.master].video;
  const t = s.base + m.currentTime; // seconds into the recording
  for (const c of s.cams) {
    if (c === s.master) continue;
    const p = s.players[c];
    if (!p || !p.started || !p.playing) continue;
    const v = p.video, target = t - p.base;
    if (target < 0) { if (!v.paused) v.pause(); continue; }
    const diff = v.currentTime - target;
    const b = v.buffered, canJump = b.length && target >= b.start(0) && target <= b.end(b.length - 1);
    if (m.paused) {
      if (!v.paused) v.pause();
      if (Math.abs(diff) > 0.1 && canJump) v.currentTime = target;
      continue;
    }
    const R = state.rate;
    if (Math.abs(diff) > 0.6 * R && canJump) { v.currentTime = target; v.playbackRate = R; }
    else if (Math.abs(diff) > 0.05) v.playbackRate = R * Math.min(1.1, Math.max(0.9, 1 - diff * 0.8));
    else v.playbackRate = R;
    if (v.paused && v.readyState >= 2) v.play().catch(() => {});
  }
}
setInterval(syncCameras, 200);

function setView(view, cam) {
  state.view = view;
  localStorage.setItem('view', view);
  if (cam !== undefined) state.camera = cam;
  renderTabs();
  if (state.current && state.info[state.current.id]?.available) startPlayback(currentOffset());
}

$('playBtn').onclick = () => {
  const s = session;
  $('playBtn').blur(); // so Space (the play/pause key) doesn't also press the focused button
  if (!s || s.stopped || (s.done && !s.video)) { if (state.current) startPlayback(Number($('seek').value) || 0); return; }
  // Still loading: remember the choice; playback starts paused or playing accordingly.
  if (!s.video) { s.userPaused = !s.userPaused; updatePlayBtn(); return; }
  if (s.video.paused) { s.userPaused = false; s.video.play().catch(() => {}); } else { s.userPaused = true; s.video.pause(); }
  updatePlayBtn();
};
// ▶ when paused, ❚❚ when playing or about to (loading with playback to follow).
function updatePlayBtn() {
  const s = session;
  const playing = s && !s.stopped && (s.video ? !s.video.paused : !s.userPaused && !s.done);
  $('playBtn').textContent = playing ? '❚❚' : '▶';
  $('playBtn').setAttribute('aria-label', t(playing ? 'play.pause' : 'play.play'));
}

let seeking = false;
$('seek').addEventListener('input', () => { seeking = true; $('curTime').textContent = fmtDur($('seek').value); });
$('seek').addEventListener('change', () => { seeking = false; startPlayback(Number($('seek').value)); });

function seekBy(sec) {
  if (!state.current) return;
  const dur = state.info[state.current.id]?.duration || 0;
  startPlayback(Math.min(Math.max(0, currentOffset() + sec), Math.max(0, dur - 1)));
}

// ---------- audio ----------
// Sound comes in through each camera's connection to the recorder, so a recording can have
// sound from several cameras; as in the recorder's own player, one camera's is played (the
// one chosen, else the camera shown alone if it has sound, else the first with sound).
// It's G.711 A-law, 8 kHz mono. Browsers can't play that through MSE, so it's decoded here
// and played with Web Audio, kept in step with the video.
let audioCtx = null;
function ensureAudioCtx() {
  if (!audioCtx) audioCtx = new (window.AudioContext || window.webkitAudioContext)();
  if (audioCtx.state === 'suspended') audioCtx.resume().catch(() => {});
  return audioCtx;
}
// Browsers (Safari especially) only allow sound to start from a user gesture.
for (const ev of ['pointerdown', 'click', 'touchend', 'keydown']) {
  document.addEventListener(ev, () => { try { ensureAudioCtx(); } catch (_) {} }, true);
}

const ALAW = (() => {
  const t = new Float32Array(256);
  for (let i = 0; i < 256; i++) {
    let a = i ^ 0x55, t2 = (a & 0x0f) << 4, seg = (a & 0x70) >> 4;
    if (seg === 0) t2 += 8; else if (seg === 1) t2 += 0x108; else t2 = (t2 + 0x108) << (seg - 1);
    t[i] = ((a & 0x80) ? t2 : -t2) / 32768;
  }
  return t;
})();

class AudioTrack {
  constructor() { this.chunks = []; this.length = 0; this.sources = []; this.offset = null; this.scheduled = 0; }
  add(bytes) {
    const f = new Float32Array(bytes.length);
    for (let i = 0; i < bytes.length; i++) f[i] = ALAW[bytes[i]];
    this.chunks.push(f); this.length += f.length;
  }
  get has() { return this.length > 0; }
  slice(from, to) { // samples [from, to)
    const out = new Float32Array(Math.max(0, to - from));
    let pos = 0;
    for (const c of this.chunks) {
      const s = Math.max(from - pos, 0), e = Math.min(to - pos, c.length);
      if (s < e) out.set(c.subarray(s, e), pos + s - from);
      pos += c.length;
      if (pos >= to) break;
    }
    return out;
  }
  stop() { for (const s of this.sources) { try { s.stop(); } catch (_) {} } this.sources = []; this.offset = null; }
  sync(video, enabled) {
    if (!enabled || !this.has || video.paused || video.readyState < 2 || !audioCtx || audioCtx.state !== 'running') { this.stop(); return; }
    const now = audioCtx.currentTime;
    if (this.offset !== null && Math.abs((now - this.offset) - video.currentTime) > 0.15) this.stop();
    if (this.offset === null) { this.offset = now - video.currentTime; this.scheduled = Math.floor(video.currentTime * 8000); }
    const target = Math.min(this.length, Math.floor((now - this.offset + 1.5) * 8000));
    if (target - this.scheduled < 800) return;
    const data = this.slice(this.scheduled, target);
    // Resample 8 kHz to the device's rate: some browsers (older Safari) won't play 8 kHz buffers.
    const rate = audioCtx.sampleRate, ratio = rate / 8000;
    const outLen = Math.floor(data.length * ratio);
    const buf = audioCtx.createBuffer(1, outLen, rate);
    const ch = buf.getChannelData(0);
    for (let i = 0; i < outLen; i++) {
      const x = i / ratio, k = Math.floor(x), f = x - k;
      const s0 = data[k], s1 = k + 1 < data.length ? data[k + 1] : s0;
      ch[i] = s0 + (s1 - s0) * f;
    }
    const src = audioCtx.createBufferSource(); src.buffer = buf; src.connect(audioCtx.destination);
    const when = this.offset + this.scheduled / 8000;
    src.start(Math.max(now, when), Math.max(0, now - when));
    src.onended = () => { this.sources = this.sources.filter((x) => x !== src); };
    this.sources.push(src); this.scheduled = target;
  }
}

// The cameras with sound in this session, and which one plays.
function soundCamsOf(s) { return Object.keys((s && s.audios) || {}).map(Number).sort((a, b) => a - b); }
function soundCamOf(s) {
  const has = soundCamsOf(s);
  if (!has.length) return null;
  const pick = Number(localStorage.getItem('soundCam'));
  if (localStorage.getItem('soundCam') !== null && has.includes(pick)) return pick;
  if (state.view === 'single' && has.includes(state.camera)) return state.camera;
  return has[0];
}
// The camera choice next to the sound button, shown when more than one camera has sound.
function showSoundCams(s) {
  const sel = $('soundCam'), has = soundCamsOf(s);
  sel.hidden = has.length < 2;
  sel.textContent = '';
  for (const c of has) { const o = document.createElement('option'); o.value = c; o.textContent = camName(c); sel.append(o); }
  const cur = soundCamOf(s);
  if (cur !== null) sel.value = cur;
}
$('soundCam').onchange = () => {
  try { localStorage.setItem('soundCam', $('soundCam').value); } catch (_) {}
  $('soundCam').blur(); // so keys (Space, M) go back to the player
};
$('muteBtn').onclick = () => {
  ensureAudioCtx();
  const m = $('muteBtn').classList.toggle('muted');
  $('muteBtn').textContent = m ? '🔇' : '🔊';
  localStorage.setItem('muted', m ? '1' : '0');
};
if (localStorage.getItem('muted') === '1') { $('muteBtn').classList.add('muted'); $('muteBtn').textContent = '🔇'; }

// UI clock / progress / end-of-recording handling
setInterval(() => {
  const s = session;
  updatePlayBtn();
  if (!s || !s.startDate) return;
  const at = s.base + s.video.currentTime;
  if (!seeking) { $('seek').value = Math.floor(at); $('curTime').textContent = fmtDur(at); }
  $('clockText').textContent = fmtClock(new Date(shownDate(state.current.start).getTime() + at * 1000)) + mapTick(at);
  showSats($('clockSats'), satsAt(at));
  const cur = soundCamOf(s), track = cur === null ? null : s.audios[cur];
  $('muteBtn').hidden = !track;
  if (s.soundTrack && s.soundTrack !== track) s.soundTrack.stop();
  s.soundTrack = track;
  if (track && !$('soundCam').hidden && $('soundCam').value !== String(cur) && document.activeElement !== $('soundCam')) $('soundCam').value = cur;
  if (track) {
    try {
      track.sync(s.video, !$('muteBtn').classList.contains('muted') && state.rate === 1); // silent at other speeds
      if (s.audioError) { s.audioError = null; $('muteBtn').title = t('play.sound'); }
    } catch (e) {
      if (!s.audioError) { s.audioError = e; console.warn('audio:', e); $('muteBtn').title = t('play.soundProblem', { msg: e.message }); $('muteBtn').textContent = '⚠︎'; }
    }
  }
  const b = s.video.buffered;
  // Some players (the Android WebView) stop a second or less before the end of what was loaded,
  // never reaching the buffer's end: a picture that has not moved for over a second, within
  // the last 3 seconds of a fully loaded recording, is the end too.
  const now = Date.now();
  if (s.lastT !== s.video.currentTime) { s.lastT = s.video.currentTime; s.lastTAt = now; }
  const stalledAtEnd = s.done && !s.video.paused && now - s.lastTAt > 1200 && at >= Number($('seek').max) - 3;
  const atEnd = s.done && (s.video.ended || stalledAtEnd || !b.length || b.end(b.length - 1) - s.video.currentTime < 0.3);
  if (atEnd && !s.video.paused && !s.endHandled) {
    s.endHandled = true;
    if ($('autoNext').checked) {
      const i = state.recordings.indexOf(state.current);
      if (i + 1 < state.recordings.length) { step(1); return; }
    }
    s.video.pause();
  }
}, 250);

// ---------- selecting clips for a joined export ----------
// Items: whole recordings (from the list) or marked parts (+ Add to selection). Times are
// recorder times; the export joins them in time order.
state.sel = []; // {key, recId, from, to, whole}
let lastRowClicked = null;

function selDuration(it) { return (parseTime(it.to) - parseTime(it.from)) / 1000 + 1; }
function setSelecting(on) {
  state.selecting = on;
  document.body.classList.toggle('selecting', on);
  $('selectBtn').classList.toggle('on', on);
  $('selectBtn').textContent = t(on ? 'list.done' : 'list.select');
}
$('selectBtn').onclick = () => setSelecting(!state.selecting);

async function onRowClick(r, e) {
  const multi = e.shiftKey || e.metaKey || e.ctrlKey;
  if (!state.selecting && !multi) {
    lastRowClicked = r;
    // On a phone, the recording that is already open: back to the Watch screen as it was.
    if (isPhoneApp() && state.current === r && session && !document.body.classList.contains('watching')) { setWatching(true); return; }
    selectRecording(r); return;
  }
  if (!state.selecting) setSelecting(true);
  e.preventDefault();
  if (e.shiftKey && lastRowClicked) {
    // Select everything between the last clicked recording and this one (in list order).
    const rows = [...document.querySelectorAll('.rec')].map((x) => Number(x.dataset.id));
    const a = rows.indexOf(lastRowClicked.id), b = rows.indexOf(r.id);
    if (a >= 0 && b >= 0) {
      const ids = rows.slice(Math.min(a, b), Math.max(a, b) + 1);
      for (const id of ids) await addWhole(state.recordings[id], true);
      lastRowClicked = r; renderSelection(); return;
    }
  }
  lastRowClicked = r;
  const key = 'r' + r.id;
  if (state.sel.some((it) => it.key === key)) state.sel = state.sel.filter((it) => it.key !== key);
  else await addWhole(r, true);
  renderSelection();
}

async function addWhole(r, quiet) {
  const key = 'r' + r.id;
  if (state.sel.some((it) => it.key === key)) return;
  const info = await getInfo(r).catch(() => null);
  if (!info || !info.available) return; // no video: nothing to export
  state.sel.push({ key, recId: r.id, from: r.start, to: info.end, whole: true });
  if (!quiet) renderSelection();
}

// Recordings that can be selected: all but those known to have no video.
const selectable = (recs) => recs.filter((r) => !(state.info[r.id] && !state.info[r.id].available));

async function selectDay(recs, on) {
  if (on) { for (const r of recs) await addWhole(r, true); }
  else { const ids = new Set(recs.map((r) => 'r' + r.id)); state.sel = state.sel.filter((it) => !ids.has(it.key)); }
  renderSelection();
}

// + Add to selection: the marked part of the current recording (or all of it).
async function addMarkedPiece() {
  const r = state.current; if (!r) return;
  const info = await getInfo(r).catch(() => null);
  if (!info || !info.available) return;
  if (!marks.in && !marks.out) { await addWhole(r); flashAdded(); return; }
  let from = marks.in ? toRecorder(marks.in) : r.start;
  let to = marks.out ? toRecorder(marks.out) : info.end;
  if (parseTime(to) < parseTime(from)) [from, to] = [to, from];
  if (from === to) return;
  const key = 'p' + from + to;
  if (!state.sel.some((it) => it.key === key)) state.sel.push({ key, recId: r.id, from, to, whole: false });
  marks.in = marks.out = null; $('markIn').textContent = $('markOut').textContent = '–';
  renderSelection(); flashAdded();
}
function flashAdded() {
  const b = $('addSelBtn'); b.textContent = t('play.added'); setTimeout(() => { b.textContent = t('play.addSel'); }, 1200);
}
$('addSelBtn').onclick = addMarkedPiece;
$('selClear').onclick = () => { state.sel = []; renderSelection(); };
$('selExport').onclick = () => openExport({ joined: true });

function sortedSel() { return [...state.sel].sort((a, b) => (a.from < b.from ? -1 : a.from > b.from ? 1 : 0)); }

function renderSelection() {
  const keys = new Set(state.sel.map((it) => it.key));
  const partial = new Set(state.sel.filter((it) => !it.whole).map((it) => it.recId));
  for (const row of document.querySelectorAll('.rec')) {
    const id = Number(row.dataset.id);
    row.querySelector('.selbox').checked = keys.has('r' + id);
    row.classList.toggle('partial', partial.has(id));
  }
  for (const drv of document.querySelectorAll('.drive')) {
    const d = state.drives.get(Number(drv.dataset.drive)); if (!d) continue;
    const recs = selectable(d.recs); // like the day's box: ticked when all with video are
    const n = recs.filter((r) => keys.has('r' + r.id)).length;
    const b = drv.querySelector('.drivesel');
    b.checked = n > 0 && n === recs.length; b.indeterminate = n > 0 && n < recs.length;
  }
  const dayBox = document.querySelector('.cal-daysel');
  if (dayBox) {
    // The calendar's day: recordings with video (the others can't be selected).
    const recs = selectable(state.byDay.get(cal.day) || []);
    const n = recs.filter((r) => keys.has('r' + r.id)).length;
    dayBox.checked = n > 0 && n === recs.length; dayBox.indeterminate = n > 0 && n < recs.length;
  }
  const total = state.sel.reduce((s, it) => s + selDuration(it), 0);
  $('selBar').hidden = state.sel.length === 0;
  $('selSummary').textContent = t('list.selSummary', { n: state.sel.length, dur: fmtDur(total) });
}

// ---------- export ----------
const marks = { in: null, out: null }; // "YYYY-MM-DD HH:MM:SS" strings (shown / corrected time)

function nowStamp() {
  if (!state.current) return null;
  return fmtStamp(new Date(shownDate(state.current.start).getTime() + Math.floor(currentOffset()) * 1000));
}
function setMark(which) {
  const t = nowStamp(); if (!t) return;
  marks[which] = t;
  $(which === 'in' ? 'markIn' : 'markOut').textContent = t;
}
$('markInBtn').onclick = () => setMark('in');
$('markOutBtn').onclick = () => setMark('out');

function updateExpLength() {
  const f = $('expFrom').value.trim(), to = $('expTo').value.trim();
  const ok = /^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/;
  if (!ok.test(f) || !ok.test(to)) {
    $('expLength').textContent = t('exp.lengthForm');
    if (!exportJoined) { state.expSeconds = 0; updateExportSummary(); }
    return;
  }
  const sec = (parseTime(to) - parseTime(f)) / 1000;
  $('expLength').textContent = sec > 0 ? t('exp.length', { dur: fmtDur(sec) }) : t('exp.endAfter');
  if (!exportJoined) { state.expSeconds = Math.max(0, sec); updateQualityNote(); }
}
$('expFrom').addEventListener('input', updateExpLength);
$('expTo').addEventListener('input', updateExpLength);

let exportJob = null;
let exportJoined = false;
async function openExport(opts = {}) {
  const joined = !!opts.joined;
  const r = state.current;
  if (!joined && !r) return;
  if (joined && !state.sel.length) return;
  const info = r ? await getInfo(r).catch(() => null) : null;
  if (!exportJob || exportJob.state !== 'running') {
    exportJoined = joined;
    $('expTitle').textContent = t(joined ? 'exp.titleJoined' : 'exp.title');
    $('rangeBox').hidden = joined; $('clipsBox').hidden = !joined;
    if (joined) renderExportClips();
    else {
      $('expFrom').value = marks.in || shown(r.start);
      $('expTo').value = marks.out || shown(info ? info.end : r.start);
      if (marks.in && marks.out && parseTime(marks.out) < parseTime(marks.in)) [$('expFrom').value, $('expTo').value] = [marks.out, marks.in];
    }
    $('expChapters').disabled = !state.ffmpeg; $('chaptersNote').hidden = state.ffmpeg;
    const box = $('expCams'); box.innerHTML = '';
    const camRecs = joined ? [...new Set(state.sel.map((it) => it.recId))].map((id) => state.recordings[id]) : [r];
    const allCams = [...new Set(camRecs.flatMap((x) => visibleCameras(x)))].sort((p, q) => p - q);
    const shownNow = r ? camerasToShow(r) : allCams;
    for (const c of allCams) {
      const l = document.createElement('label');
      const cb = document.createElement('input'); cb.type = 'checkbox'; cb.value = c; cb.checked = shownNow.includes(c);
      l.append(cb, document.createTextNode(' ' + camName(c))); box.appendChild(l);
    }
    // Things that need ffmpeg: .mp4, saving space, drawing into the picture, side by side.
    const mp4 = document.querySelector('input[name=expFormat][value=mp4]');
    mp4.disabled = !state.ffmpeg; $('mp4Label').classList.toggle('disabled', !state.ffmpeg);
    $('expReencode').disabled = !state.ffmpeg; $('reencodeLabel').classList.toggle('disabled', !state.ffmpeg);
    for (const id of ['expOverlay', 'expMap']) $(id).disabled = !state.ffmpeg;
    document.querySelector('input[name=expMode][value=combined]').disabled = !state.ffmpeg;
    $('ffmpegNote').hidden = state.ffmpeg;
    if (!state.ffmpeg) document.querySelector('input[name=expFormat][value=mov]').checked = true;
    document.querySelector(`input[name=expMode][value=${state.ffmpeg && localStorage.getItem('expCombine') === '1' ? 'combined' : 'files'}]`).checked = true;
    $('expOverlay').checked = state.ffmpeg && localStorage.getItem('expOverlay') === '1';
    $('expMap').checked = state.ffmpeg && localStorage.getItem('expMap') === '1';
    $('expReencode').checked = state.ffmpeg && localStorage.getItem('expReencode') === '1';
    $('expQuality').value = localStorage.getItem('expQuality') || 'standard';
    preferredMapPos = null;
    exportVariantChosen = null;
    // Start from what's being watched: the same cameras, layout, large camera and map.
    if (r && !joined) {
      const n = shownNow.length;
      if (state.ffmpeg && n > 1) document.querySelector('input[name=expMode][value=combined]').checked = true;
      $('expMap').checked = state.ffmpeg && mapState.on;
      const vl = n > 1 ? viewLayout(n) : 'single';
      // The panel is a column on the right in export; a tile or corner map stays as it is.
      const vp = viewMapPos();
      const pos = !mapState.on ? '' : vp === 'corner' ? 'corner' : vp === 'beside' ? 'beside' : 'right';
      exportVariantChosen = `${vl}:${pos}`;
      if (pos) preferredMapPos = pos;
      $('expMain').innerHTML = ''; $('expMain').add(new Option('', state.camera)); $('expMain').value = state.camera;
    }
    updateCombineUI();
    $('expError').hidden = true; $('expProgress').hidden = true; $('expFiles').innerHTML = '';
    $('expStart').hidden = false; $('expCancel').hidden = true;
    updateExpLength();
  }
  $('exportDialog').showModal();
}
$('exportBtn').onclick = () => openExport();

function renderExportClips() {
  const box = $('expClips'); box.innerHTML = '';
  const items = sortedSel();
  for (const it of items) {
    const d = document.createElement('div'); d.className = 'clip';
    const s = shown(it.from), e = shown(it.to);
    const span = document.createElement('span');
    span.textContent = t(it.whole ? 'exp.clip' : 'exp.clipPart', { day: dayLabel(s.slice(0, 10)), from: fmtTimeOfDay(s), to: fmtTimeOfDay(e), dur: fmtDurShort(selDuration(it)) });
    const rm = document.createElement('button'); rm.type = 'button'; rm.className = 'rm'; rm.textContent = '✕'; rm.title = t('exp.clipRemove');
    rm.onclick = () => {
      state.sel = state.sel.filter((x) => x.key !== it.key); renderSelection();
      if (!state.sel.length) { $('exportDialog').close(); return; }
      renderExportClips();
    };
    d.append(span, rm); box.appendChild(d);
  }
  const total = items.reduce((s, it) => s + selDuration(it), 0);
  state.expSeconds = total; updateQualityNote();
  $('expClipsTotal').textContent = t('exp.clipsTotal', { n: items.length, dur: fmtDur(total) }) + (total > 4 * 3600 ? t('p.sentence') + t('exp.clipsOver') : '');
  $('expTitle').textContent = t('exp.titleClips', { n: items.length });
}

// ---------- export options ----------
// Left: what to export (times or clips, cameras, audio). Right: what to draw into the
// picture (date/time and speed, map), how to lay out several cameras (separate files, or
// side by side in one video with a choice of layouts), and the result: original files
// copied as recorded, or a re-encoded .mp4 when anything is drawn in or cameras are
// combined. Quality and size only appear when something is re-encoded.
// The layout gallery lists every arrangement, map position included, as "layout:map"
// (e.g. "side:corner", "grid:beside", "grid:" without the map, "single:corner" for one
// camera or separate files).
let exportVariantChosen = null; // the picture last clicked in this dialog
let preferredMapPos = null; // the map position last chosen, preferred where it's offered
const exportCams = () => [...$('expCams').querySelectorAll('input:checked')].map((x) => Number(x.value));
const sideBySide = () => state.ffmpeg && exportCams().length > 1 && document.querySelector('input[name=expMode]:checked')?.value === 'combined';
const isCombined = sideBySide; // one video with several cameras
const drawsIntoPicture = () => state.ffmpeg && ($('expOverlay').checked || $('expMap').checked);
const reencodes = () => sideBySide() || drawsIntoPicture();
const savesSpace = () => !reencodes() && $('expReencode').checked && state.ffmpeg; // each camera re-encoded smaller
const mapTicked = () => $('expMap').checked && state.ffmpeg;
const chosenMapPos = () => (mapTicked() ? currentVariant().split(':')[1] || 'right' : '');
// The map position actually used (see effectiveMapPos).
const mapPos = () => effectiveMapPos(sideBySide() ? currentLayout() : 'single', chosenMapPos());

// Layouts for a number of cameras (dvr/layout.go): [value, name, tiles of a small picture].
// The layouts, as in dvr/layout.go (planVideo): tiles in a 1080p picture.
const layoutName = (v, n) => t(v === 'grid' && n === 2 ? 'layout.sideBySide' : `layout.${v}`);
const layoutsFor = (n) => (n <= 1 ? [] : n === 2 ? ['grid', 'stacked', 'side', 'pip'] : ['grid', 'side', 'bottom', 'pip']);
const cornerAllowed = (layout) => !['grid', 'stacked', 'pip'].includes(layout);
// Where the map goes: '', 'right' (a column beside the whole picture), 'beside' (a tile
// like a camera) or 'corner' (over the large camera; not in grids, stacks and picture in
// picture, where it becomes a tile).
function effectiveMapPos(layout, chosen) {
  if (!chosen) return '';
  return chosen === 'corner' && !cornerAllowed(layout) ? 'beside' : chosen;
}
const ev = (x) => Math.round(x / 2) * 2;
// plan(n cameras, layout, map position, index of the large camera) -> {W, H, tiles, band}
// tiles: {x, y, w, h, kind: 'big' | 'cam' | 'map', cam: index, inset}
function planLayout(n, layout, map, main = 0, overlay = $('expOverlay').checked) {
  if (n <= 1) layout = 'single';
  if (layout === 'single' && map === 'beside') layout = 'side';
  const tiles = [];
  const others = [...Array(n).keys()].filter((i) => i !== main);
  const small = [...others.map((i) => ({ kind: 'cam', cam: i })), ...(map === 'beside' ? [{ kind: 'map' }] : [])];
  let W = 1920, H = 1080, band = null, mainR = { x: 0, y: 0, w: 1920, h: 1080 };
  if (layout === 'single') tiles.push({ ...mainR, kind: 'big', cam: 0 });
  else if (layout === 'grid' || layout === 'stacked') {
    const order = [...[...Array(n).keys()].map((i) => ({ kind: 'cam', cam: i })), ...(map === 'beside' ? [{ kind: 'map' }] : [])];
    const t = order.length;
    const [c, r, cw, ch] = layout === 'stacked' ? [1, t, 960, 540] : t <= 1 ? [1, 1, 1920, 1080] : t === 2 ? [2, 1, 960, 540] : t <= 4 ? [2, 2, 960, 540] : t <= 6 ? [3, 2, 640, 360] : [3, 3, 640, 360];
    // The map, last, fills the rest of its row.
    order.forEach((o, k) => tiles.push({ ...o, x: (k % c) * cw, y: Math.floor(k / c) * ch, w: o.kind === 'map' && k === t - 1 ? (c - k % c) * cw : cw, h: ch }));
    W = c * cw; H = r * ch; mainR = { x: 0, y: 0, w: W, h: H };
  } else if (layout === 'side') {
    mainR = { x: 0, y: 0, w: 1440, h: 810 };
    tiles.push({ ...mainR, kind: 'big', cam: main });
    const h = Math.floor(810 / Math.max(1, small.length)) & ~1;
    small.forEach((o, k) => tiles.push({ ...o, x: 1440, y: k * h, w: 480, h }));
    if (overlay) band = { x: 0, y: 810, w: 1920, h: 270 }; else H = 810; // no band without the date/time and speed
  } else if (layout === 'bottom') {
    H = 1440;
    tiles.push({ ...mainR, kind: 'big', cam: main });
    const w = Math.floor(1920 / Math.max(1, small.length)) & ~1;
    small.forEach((o, k) => tiles.push({ ...o, x: k * w, y: 1080, w, h: 360 }));
  } else if (layout === 'pip') {
    tiles.push({ ...mainR, kind: 'big', cam: main });
    let x = 24;
    for (const o of small) {
      if (o.kind === 'map') tiles.push({ ...o, x: 1920 - 422 - 24, y: 1080 - 238 - 24, w: 422, h: 238, inset: true });
      else { tiles.push({ ...o, x, y: 1080 - 238 - 24, w: 422, h: 238, inset: true }); x += 438; }
    }
  }
  if (map === 'corner') {
    const w = ev(mainR.w * 0.28), h = ev(w * 9 / 16);
    tiles.push({ kind: 'map', x: mainR.x + mainR.w - w - 24, y: mainR.y + mainR.h - h - 24, w, h, inset: true });
  }
  // The map as a column the full height on the right of everything (like the viewer's
  // map panel), 8/9 as wide as the picture is high.
  if (map === 'right') {
    const w = ev(H * 8 / 9);
    tiles.push({ kind: 'map', x: W, y: 0, w, h: H });
    W += w;
  }
  return { W, H, tiles, band, layout, mapRight: map === 'right' };
}
// A small picture of a plan, `width` pixels wide.
function layoutPicture(plan, width) {
  const f = width / plan.W;
  const pic = document.createElement('span'); pic.className = 'lay-pic';
  pic.style.width = width + 'px'; pic.style.height = Math.round(plan.H * f) + 'px';
  const box = (r, cls) => {
    const i = document.createElement('i'); i.className = cls;
    Object.assign(i.style, { left: r.x * f + 'px', top: r.y * f + 'px', width: r.w * f + 'px', height: r.h * f + 'px' });
    pic.append(i); return i;
  };
  if (plan.band) box(plan.band, 'band');
  const order = [...plan.tiles.filter((t) => !t.inset), ...plan.tiles.filter((t) => t.inset)];
  for (const t of order) {
    const i = box(t, (t.kind === 'map' ? 'map' : t.kind === 'big' && plan.layout !== 'single' ? 'b' : '') + (t.inset ? ' inset' : ''));
  }
  return pic;
}
// A sentence saying where everything goes, e.g. "Camera 1 large; Cameras 2 and 3 on the
// right; the map below them; the date, time and speed in the band underneath." Each part
// is a whole phrase in the language, joined with its own punctuation.
function describeLayout(plan, cams, main, overlay, eachCamera = false) {
  const right = plan.mapRight;
  const map = right ? null : plan.tiles.find((x) => x.kind === 'map');
  const mapInCorner = map && map.inset && plan.layout !== 'pip';
  const others = cams.filter((_, i) => i !== main);
  const big = eachCamera ? t('cam.each') : camName(cams[main] ?? cams[0]);
  const parts = [];
  switch (plan.layout) {
    case 'single': parts.push(t('d.full', { cam: big })); break;
    case 'grid': case 'stacked': {
      const how = plan.layout === 'stacked' ? 'd.stacked' : cams.length === 2 ? 'd.two' : 'd.grid';
      parts.push(t(how, { cams: listCams(cams) }));
      if (map && (plan.layout === 'stacked' || cams.length === 2)) parts.push(t('d.mapBelowThem'));
      else if (map) parts.push(map.w > plan.tiles[0].w ? t('d.mapRestRow') : t('d.mapTile', { n: cams.length + 1 }));
      break;
    }
    case 'side':
      parts.push(t('d.large', { cam: big }));
      if (others.length) parts.push(t('d.onRight', { cams: listCams(others) }));
      if (map && !mapInCorner) parts.push(t(others.length ? 'd.mapBelowThem' : 'd.mapRight'));
      break;
    case 'bottom':
      parts.push(t('d.large', { cam: big }), t('d.underneath', { cams: listCams(others) }));
      if (map && !mapInCorner) parts.push(t('d.mapAtRight'));
      break;
    case 'pip':
      parts.push(t('d.full', { cam: big }), t('d.smallLeft', { cams: listCams(others) }));
      if (map) parts.push(t('d.mapBottomRight'));
      break;
  }
  if (right) parts.push(t(plan.layout === 'single' ? 'd.mapRight' : 'd.mapRightAll'));
  if (mapInCorner) parts.push(plan.layout === 'single' ? t('d.mapCorner') : t('d.mapCornerOf', { cam: eachCamera ? t('cam.eachLower') : big }));
  if (overlay) parts.push(t(plan.band ? 'd.band' : 'd.topRight'));
  return sentence(parts);
}
function variantsFor() {
  const n = exportCams().length;
  if (!sideBySide()) return mapTicked() ? ['single:right', 'single:corner'] : [];
  // With the map: on the right of everything (as when watching), as a tile, or in the corner.
  return layoutsFor(n).flatMap((l) => !mapTicked() ? [`${l}:`]
    : cornerAllowed(l) ? [`${l}:right`, `${l}:beside`, `${l}:corner`] : [`${l}:right`, `${l}:beside`]);
}
// The chosen picture, or the closest one offered: the same layout with the preferred map
// position, else the last one used, else the first.
function currentVariant() {
  const vs = variantsFor();
  if (!vs.length) return 'single:';
  const checked = document.querySelector('input[name=expLayout]:checked')?.value;
  for (const want of [exportVariantChosen, localStorage.getItem('expLayout')]) {
    if (!want) continue;
    if (vs.includes(want)) return want;
    const [l, pos] = want.split(':');
    const same = vs.filter((v) => v.startsWith(l + ':'));
    if (same.length) return same.find((v) => v.endsWith(':' + (preferredMapPos || pos))) || same[0];
  }
  return vs.includes(checked) ? checked : vs[0];
}
function currentLayout() {
  return sideBySide() ? currentVariant().split(':')[0] : 'single';
}
const mainIndex = () => Math.max(0, exportCams().indexOf(Number($('expMain').value)));
// The plan of what will be exported (side by side, or one camera of separate files).
function exportPlan(layout = sideBySide() ? currentLayout() : 'single') {
  const n = sideBySide() ? exportCams().length : 1;
  return planLayout(n, layout, effectiveMapPos(layout, chosenMapPos()), sideBySide() ? mainIndex() : 0);
}
function variantName(v, n) {
  const [l, pos] = v.split(':');
  if (l === 'single') return [t(pos === 'corner' ? 'one.corner' : 'one.right'), ''];
  return [layoutName(l, n), pos === 'corner' ? t('place.corner') : pos === 'right' ? t('place.right') : pos === 'beside' ? t(`place.tile.${l}`) : ''];
}
function renderLayoutCards() {
  const cams = exportCams(), n = sideBySide() ? cams.length : 1;
  // The large camera: one of the chosen cameras.
  const sel = $('expMain'), keep = Number(sel.value);
  sel.innerHTML = '';
  for (const c of cams) sel.add(new Option(camName(c), c));
  if (cams.includes(keep)) sel.value = keep;
  const cur = currentVariant();
  const box = $('layoutCards'); box.innerHTML = '';
  for (const v of variantsFor()) {
    const [l, pos] = v.split(':');
    const plan = planLayout(n, l, effectiveMapPos(l, mapTicked() ? pos || 'beside' : ''), sideBySide() ? mainIndex() : 0);
    const lab = document.createElement('label'); lab.className = 'lay-card';
    lab.title = describeLayout(plan, sideBySide() ? cams : cams.slice(0, 1), mainIndex(), $('expOverlay').checked, !sideBySide() && cams.length > 1);
    const r = document.createElement('input'); r.type = 'radio'; r.name = 'expLayout'; r.value = v; r.checked = v === cur;
    const [name, sub] = variantName(v, n);
    r.setAttribute('aria-label', `${name}${sub ? ', ' + sub : ''}: ${lab.title}`);
    r.onchange = () => {
      exportVariantChosen = v; localStorage.setItem('expLayout', v);
      if (pos) preferredMapPos = pos;
      updateCombineUI();
    };
    const nm = document.createElement('span'); nm.textContent = name;
    lab.append(r, layoutPicture(plan, 64), nm);
    if (sub) { const s2 = document.createElement('span'); s2.className = 'lay-sub'; s2.textContent = sub; lab.append(s2); }
    box.append(lab);
  }
}
function updateLayoutUI() {
  const on = sideBySide() || mapTicked();
  $('layoutSection').hidden = !on;
  $('mainRow').hidden = !sideBySide() || !['side', 'bottom', 'pip'].includes(currentLayout());
  $('keyBig').hidden = !sideBySide() || currentLayout() === 'grid' || currentLayout() === 'stacked';
  $('keyCamText').textContent = t(sideBySide() ? (currentLayout() === 'grid' || currentLayout() === 'stacked' ? 'exp.keyCams' : 'exp.keyOthers') : 'exp.keyCam');
  $('keyMap').hidden = !mapTicked();
  if (on) $('layoutDesc').textContent = describeLayout(exportPlan(), sideBySide() ? exportCams() : exportCams().slice(0, 1), mainIndex(), $('expOverlay').checked, !sideBySide() && exportCams().length > 1);
}
function updateCombineUI() {
  const n = exportCams().length;
  $('camsModeSection').hidden = n < 2;
  renderLayoutCards();
  updateLayoutUI();
  const re = reencodes(), small = savesSpace();
  $('filesOpts').hidden = re;
  $('resultKind').textContent = t(re ? (sideBySide() ? 'exp.resOneReenc' : 'exp.resReencFiles') : small ? 'exp.resSmaller' : 'exp.resOriginal');
  $('resultTag').textContent = t(re || small ? 'exp.resReencTag' : 'exp.resCopied');
  $('resultTag').classList.toggle('orig', !re && !small);
  // e.g. "The date, time, speed and map are drawn into the picture, so the video is re-encoded."
  const ts = $('expOverlay').checked, mp = $('expMap').checked;
  const what = ts && mp ? 'All' : ts ? 'Ts' : 'Map';
  const each = !sideBySide() && exportCams().length > 1 ? 'Each' : '';
  $('resultWhy').textContent = t(small ? 'exp.whySmaller'
    : !re ? 'exp.whyCopied'
    : drawsIntoPicture() && sideBySide() ? `exp.whySide${what}`
    : drawsIntoPicture() ? `exp.why${what}${each}`
    : 'exp.whySide');
  updateQualityUI();
}
for (const el of document.querySelectorAll('input[name=expMode]')) {
  el.addEventListener('change', () => { localStorage.setItem('expCombine', sideBySide() ? '1' : '0'); updateCombineUI(); });
}
for (const el of document.querySelectorAll('input[name=expFormat]')) el.addEventListener('change', () => updateQualityNote());
$('expMain').onchange = () => updateCombineUI();

const QUALITY_OPTIONS = {
  combined: [['high', 'exp.qHighC'], ['standard', 'exp.qStandardC'], ['small', 'exp.qSmallC']],
  single: [['high', 'exp.qHighS'], ['standard', 'exp.qStandardS'], ['small', 'exp.qSmallS']],
};
const SIZE_OPTIONS = {
  combined: [['full', 'exp.szFull'], ['1080', '1080p'], ['720', '720p']],
  single: [['original', 'exp.szOriginal'], ['720', '720p (1280×720)']],
};
const optText = (k) => (k.startsWith('exp.') ? t(k) : k);
function updateQualityUI() {
  const re = reencodes();
  const save = savesSpace();
  $('qualityBox').hidden = !(re || save);
  const kind = re ? 'combined' : 'single';
  const sel = $('expSize');
  if (sel.dataset.kind !== kind) {
    const q = $('expQuality'), qv = q.value || localStorage.getItem('expQuality') || 'standard';
    q.innerHTML = '';
    for (const [v, k] of QUALITY_OPTIONS[kind]) q.add(new Option(optText(k), v));
    q.value = qv;
    sel.innerHTML = '';
    for (const [v, k] of SIZE_OPTIONS[kind]) sel.add(new Option(optText(k), v));
    sel.dataset.kind = kind;
    sel.value = localStorage.getItem('expSize-' + kind) || (re ? '1080' : 'original');
    if (!sel.value) sel.selectedIndex = re ? 1 : 0;
  }
  updateQualityNote();
}
// The picture size of a re-encoded video (dvr/layout.go planVideo).
function videoPicture() {
  const plan = exportPlan();
  const size = $('expSize').value;
  // A grid with the map on the right is 1920 wide (1280 at 720p, 3840 at full size), as in dvr/layout.go.
  if (plan.mapRight) {
    const f = (size === '720' ? 1280 : size === 'full' ? 3840 : 1920) / plan.W;
    return { w: ev(plan.W * f), h: ev(plan.H * f) };
  }
  let full = 1;
  if (plan.layout === 'side') full = 4 / 3;
  else if (plan.layout === 'grid' || plan.layout === 'stacked') {
    const cw = plan.tiles[0].w;
    if (plan.tiles.length > 1) full = (plan.W / cw > 2 ? 1280 : 1920) / cw;
  }
  const f = size === '720' ? 2 / 3 : size === 'full' ? full : 1;
  return { w: ev(plan.W * f), h: ev(plan.H * f) };
}
const fmtMB = (mb) => mb >= 1000 ? `${I18N.number(mb / 1000, 1)} GB` : `${I18N.number(Math.max(1, Math.round(mb)))} MB`;
function videoMB(pic, secs) {
  const rate = { high: 16e6, standard: 8e6, small: 3e6 }[$('expQuality').value] || 8e6;
  const bps = rate * Math.pow((pic.w * pic.h) / (1920 * 1080), 0.75) + ($('expAudio').checked ? 96e3 : 0);
  return bps * secs / 8e6;
}
function updateQualityNote() {
  if (!$('qualityBox').hidden) {
    if (!reencodes()) {
      const share = { high: 0.8, standard: 0.5, small: 0.3 }[$('expQuality').value] || 0.5;
      const pct = Math.round(100 * share * ($('expSize').value === '720' ? 0.54 : 1));
      $('qualityNote').textContent = t('exp.qNotePct', { pct });
    } else {
      const { w, h } = videoPicture();
      $('qualityNote').textContent = t('exp.qNoteSize', { w, h });
    }
  }
  updateExportSummary();
}
// The line next to Export: what will be made, or what's missing.
function updateExportSummary() {
  const sum = $('expSummary'); if (!sum) return;
  const cams = exportCams();
  const secs = state.expSeconds || 0;
  let text = '', bad = false;
  if (!cams.length) { text = t('sum.noCam'); bad = true; }
  else if (!(secs > 0)) { text = t(exportJoined ? 'sum.noClips' : 'sum.noTimes'); bad = true; }
  else if (secs > 4 * 3600) { text = t('sum.over'); bad = true; }
  else {
    // e.g. "with the time and speed, and the map in the corner"
    const ts = $('expOverlay').checked && state.ffmpeg, mp = $('expMap').checked && state.ffmpeg;
    const plan = exportPlan();
    const whereKey = mapPos() === 'corner' ? 'w.corner' : plan.mapRight ? 'w.right'
      : { single: 'w.besideCam', side: sideBySide() ? 'w.right' : 'w.besideCam', grid: 'w.ownTile', stacked: 'w.ownTile', bottom: 'w.under', pip: 'w.bottomRight' }[plan.layout] || 'w.besideCams';
    const where = t(whereKey);
    const withX = ts && mp ? t('sum.withAll', { where }) : ts ? t('sum.withTs') : mp ? t('sum.withMap', { where }) : '';
    const dot = t('p.dot');
    if (sideBySide()) {
      const pic = videoPicture();
      const layout = layoutName(currentLayout(), cams.length).toLocaleLowerCase(I18N.locale);
      text = [t('sum.oneVideo'), t(withX ? 'sum.camsLayoutWith' : 'sum.camsLayout', { n: cams.length, layout, with: withX }),
        fmtDur(secs), `${pic.w}×${pic.h}`, '.mp4', t('sum.about', { size: fmtMB(videoMB(pic, secs)) })].join(dot);
    } else if (drawsIntoPicture()) {
      const pic = videoPicture();
      const files = cams.length === 1 ? camName(cams[0]) : t('sum.files', { n: cams.length });
      text = [withX ? t('sum.filesWith', { files, with: withX }) : files, fmtDur(secs), `${pic.w}×${pic.h}`, '.mp4',
        t(cams.length > 1 ? 'sum.aboutEach' : 'sum.about', { size: fmtMB(videoMB(pic, secs)) })].join(dot);
    } else {
      const ext = document.querySelector('input[name=expFormat]:checked').value;
      const re = savesSpace();
      text = [t('sum.files', { n: cams.length }), fmtDur(secs), '.' + ext, t(re ? 'sum.smaller' : 'sum.original')].join(dot);
    }
  }
  sum.textContent = text;
  sum.classList.toggle('bad', bad);
  if (!exportJob || exportJob.state !== 'running') $('expStart').disabled = bad;
}
$('expReencode').onchange = () => { localStorage.setItem('expReencode', $('expReencode').checked ? '1' : '0'); updateCombineUI(); };
$('expQuality').onchange = () => { localStorage.setItem('expQuality', $('expQuality').value); updateQualityNote(); };
$('expSize').onchange = () => { localStorage.setItem('expSize-' + $('expSize').dataset.kind, $('expSize').value); updateQualityNote(); };
$('expCams').addEventListener('change', () => updateCombineUI());
$('expAudio').addEventListener('change', () => updateQualityNote());
$('expOverlay').onchange = () => { localStorage.setItem('expOverlay', $('expOverlay').checked ? '1' : '0'); updateCombineUI(); };
$('expMap').onchange = () => { localStorage.setItem('expMap', $('expMap').checked ? '1' : '0'); updateCombineUI(); };

$('expStart').onclick = async () => {
  const cams = [...$('expCams').querySelectorAll('input:checked')].map((x) => Number(x.value));
  const offsetFor = (rec) => (parseTime(shown(rec)) - parseTime(rec)) / 1000; // clock correction, seconds
  const body = {
    cameras: cams,
    combine: sideBySide(), overlay: $('expOverlay').checked && state.ffmpeg, map: $('expMap').checked && state.ffmpeg,
    mapPos: mapPos(), layout: sideBySide() ? currentLayout() : '', main: Number($('expMain').value || cams[0]),
    tileUrl: tileUrl(), mph: useMph(),
    audio: $('expAudio').checked, soundCam: session && soundCamOf(session) !== null ? soundCamOf(session) + 1 : 0, format: document.querySelector('input[name=expFormat]:checked').value,
    reencode: savesSpace(), quality: $('expQuality').value, size: $('expSize').value,
  };
  if (exportJoined) {
    body.segments = sortedSel().map((it) => ({ from: it.from, to: it.to, label: shown(it.from), labelOffset: offsetFor(it.from) }));
    body.chapters = $('expChapters').checked && state.ffmpeg;
  } else {
    const f = $('expFrom').value.trim(), to = $('expTo').value.trim();
    const ok = /^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/;
    if (!ok.test(f) || !ok.test(to)) { $('expError').textContent = t('exp.timesError'); $('expError').hidden = false; return; }
    Object.assign(body, {
      from: toRecorder(f), to: toRecorder(to), nameFrom: f, nameTo: to,
      labelOffset: offsetFor(toRecorder(f)), // seconds added for the burned-in clock
    });
  }
  $('expError').hidden = true; $('expFiles').innerHTML = '';
  try {
    exportJob = await api('/api/export', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  } catch (e) { $('expError').textContent = e.message; $('expError').hidden = false; return; }
  $('expStart').hidden = true; $('expCancel').hidden = false; $('expProgress').hidden = false;
  pollExport(exportJob.id);
};
$('expCancel').onclick = () => { if (exportJob) fetch(`/api/export/cancel?id=${exportJob.id}`); };

async function pollExport(id) {
  while (true) {
    let j;
    try { j = await api(`/api/export/status?id=${id}`); } catch (e) { $('expError').textContent = e.message; $('expError').hidden = false; break; }
    exportJob = j;
    $('expBar').style.width = `${Math.round(j.progress * 100)}%`;
    const cur = String(j.current || '');
    const phaseKey = { cameras: 'exp.phaseCameras', map: 'exp.phaseMap', combining: 'exp.phaseCombining' }[cur];
    const camM = cur.match(/^Camera (\d+)$/);
    const phase = phaseKey ? t(phaseKey) : t('exp.phaseExporting', { what: camM ? camName(Number(camM[1]) - 1) : cur });
    $('expStatus').textContent = j.state === 'running' ? t('exp.progress', { phase, pct: Math.round(j.progress * 100) })
      : j.state === 'done' ? t(state.native ? 'exp.done' : 'exp.doneBrowser')
      : j.state === 'cancelled' ? t('exp.stopped') : '';
    renderExportFiles(j);
    if (j.state !== 'running') {
      if (j.state === 'error') { $('expError').textContent = errorText(j.error); $('expError').hidden = false; }
      $('expStart').hidden = false; $('expCancel').hidden = true;
      if (j.state === 'done') {
        if (state.native) nativeSave(j.id, null);
        else (j.files || []).forEach((f, i) => setTimeout(() => $(`expFile${i}`)?.click(), 600 * i));
      }
      break;
    }
    await sleep(500);
  }
}

// App: Save As dialog for one file, or a folder picker for several.
async function nativeSave(id, index) {
  $('expError').hidden = true;
  $('expStatus').textContent = t('exp.saving');
  try {
    const r = await postJSON('/api/native/save', index === null ? { id } : { id, index });
    if (r.cancelled) { $('expStatus').textContent = t('exp.notSaved'); return; }
    const st = $('expStatus'); st.textContent = '';
    const names = r.saved.map((p) => p.split(/[\\/]/).pop());
    st.append(t('exp.saved', { what: names.length === 1 ? names[0] : t('exp.savedFiles', { n: names.length }) }) + ' ');
    if (r.canReveal) {
      const a = document.createElement('a'); a.textContent = t(navigator.platform.startsWith('Mac') ? 'exp.showFinder' : 'exp.showFolder');
      a.onclick = () => postJSON('/api/native/reveal', { path: r.saved[0] }).catch((e) => console.warn(e));
      st.append(a);
    }
  } catch (e) { $('expStatus').textContent = ''; $('expError').textContent = e.message; $('expError').hidden = false; }
}

function renderExportFiles(j) {
  const box = $('expFiles');
  (j.files || []).forEach((f, i) => {
    if ($(`expFile${i}`)) return;
    const a = document.createElement('a'); a.id = `expFile${i}`; a.href = f.url; a.download = f.name;
    if (state.native) a.onclick = (e) => { e.preventDefault(); nativeSave(j.id, i); };
    const mb = f.size / 1e6;
    a.innerHTML = '<span></span><span class="size"></span>';
    a.lastChild.textContent = (mb >= 1000 ? I18N.number(mb / 1000, 1) + ' GB' : I18N.number(mb, 1) + ' MB') + t('p.dot') + t('exp.save');
    a.firstChild.textContent = f.name;
    box.appendChild(a);
  });
}

// The recordings list can be hidden to give the video and the map more room.
function setListHidden(hide) {
  document.body.classList.toggle('list-hidden', hide);
  localStorage.setItem('listHidden', hide ? '1' : '0');
  syncListBtn();
}
function syncListBtn() {
  const b = $('listBtn'), hide = document.body.classList.contains('list-hidden');
  if (isPhoneApp()) { // the Watch screen's way back to the Recordings
    b.removeAttribute('aria-pressed'); b.classList.remove('on');
    b.title = t('top.recordings'); b.setAttribute('aria-label', t('top.recordings'));
    return;
  }
  b.removeAttribute('aria-label');
  b.setAttribute('aria-pressed', String(!hide));
  b.classList.toggle('on', !hide);
  b.title = t(hide ? 'top.listShow' : 'top.listHide');
}
$('listBtn').onclick = () => {
  if (isPhoneApp()) setWatching(false);
  else setListHidden(!document.body.classList.contains('list-hidden'));
  $('listBtn').blur();
};

// ---------- phone: a Browse screen and a Watch screen ----------
// In the Android app on a phone the page is two screens. Browse: the calendar, search and the
// day's drives. Watch: the video, its controls, Mark/Export and the map. Choosing a recording
// opens Watch; the calendar button in the top bar (or the Back button) returns to Browse.
// Turned to landscape, Watch becomes a theater: the video fills the screen.
const phoneMq = window.matchMedia('(max-width: 760px), (max-height: 500px)');
const landscapeMq = window.matchMedia('(orientation: landscape) and (max-height: 500px)');
const isPhoneApp = () => state.platform === 'android' && phoneMq.matches;
let browseScroll = 0;
function setWatching(on) {
  const was = document.body.classList.contains('watching');
  if (on === was) { syncTheater(); return; }
  if (!on) pauseForBrowse();
  if (on) browseScroll = window.scrollY;
  document.body.classList.toggle('watching', on);
  syncTheater();
  if (!isPhoneApp()) return;
  window.scrollTo(0, on ? 0 : browseScroll); // Browse comes back where it was left
}
// Going back to Browse stops the video, so it doesn't play on unseen.
function pauseForBrowse() {
  if (!isPhoneApp()) return;
  const s = session;
  if (s && !s.stopped) { s.userPaused = true; if (s.video) s.video.pause(); updatePlayBtn(); }
  if (typeof routes !== 'undefined' && routes.view && routes.view.playing) routePlay(false);
}
function syncTheater() {
  const b = document.body;
  const on = isPhoneApp() && b.classList.contains('watching') && !b.classList.contains('route-mode') && landscapeMq.matches;
  if (on === b.classList.contains('theater')) return;
  b.classList.toggle('theater', on);
  $('player').classList.toggle('fs', on || !!fsElement());
  applyLayout();
  wakeControls();
}
landscapeMq.addEventListener('change', syncTheater);
phoneMq.addEventListener('change', () => { syncListBtn(); syncTheater(); });
setListHidden(localStorage.getItem('listHidden') === '1');

// Touch screens: one finger scrolls the page, two move the map.
const mapTwoFingers = () => state.platform === 'android' && L.Browser.touch;
function addMapHint(m) {
  if (!mapTwoFingers()) return;
  const c = m.getContainer(), h = document.createElement('div');
  h.className = 'map-hint'; h.textContent = t('map.twoFingers'); c.appendChild(h);
  let tm = null;
  c.addEventListener('touchstart', (e) => {
    if (e.touches.length > 1) { h.classList.remove('show'); return; }
    h.classList.add('show'); clearTimeout(tm); tm = setTimeout(() => h.classList.remove('show'), 1400);
  }, { passive: true });
}

// Space is play/pause: stop it from also pressing whichever button has the focus.
document.addEventListener('keyup', (e) => {
  if (e.key === ' ' && e.target.tagName === 'BUTTON' && !document.querySelector('dialog[open]')) e.preventDefault();
});
// The letter of a shortcut key: the letter typed on a Latin keyboard layout (so French
// and German layouts work as labelled), else the key's place on the keyboard (so the F key
// is F on a Russian or Greek layout too, where it types a different letter).
function shortcutKey(e) {
  if (/^[a-z]$/i.test(e.key)) return e.key.toLowerCase();
  const m = /^Key([A-Z])$/.exec(e.code || '');
  return m && e.key.length === 1 ? m[1].toLowerCase() : e.key;
}
document.addEventListener('keydown', (e) => {
  if (e.target.matches && e.target.matches('input[type=text], input[type=search], input[type=number], textarea')) return;
  if (e.metaKey || e.ctrlKey || e.altKey) return; // leave shortcuts such as Cmd-R to the browser
  if (document.querySelector('dialog[open]')) return;
  const k = shortcutKey(e);
  if (e.key === '?') { e.preventDefault(); showKeys(); }
  // "/" (on a Russian layout that key types ".")
  else if ((e.key === '/' || (e.code === 'Slash' && !e.shiftKey)) && typeof showSearchTab === 'function') { e.preventDefault(); showSearchTab(true); }
  else if (e.key === ' ') { e.preventDefault(); $('playBtn').click(); }
  else if (e.key === 'ArrowLeft') { e.preventDefault(); seekBy(-10); }
  else if (e.key === 'ArrowRight') { e.preventDefault(); seekBy(10); }
  else if (k === 'm') { $('muteBtn').click(); }
  else if (k === 'f' && !$('fsBtn').disabled) { toggleFullscreen(); }
  else if (k === 'g' && !$('mapBtn').disabled) { $('mapBtn').click(); }
  else if (k === 'a' && state.current && state.view !== 'grid') { setView('grid'); }
  else if (k === 'l' && state.current) { toggleLayoutMenu(); }
  else if (k === 'r') { $('listBtn').click(); }
  else if (e.key === 'Escape' && !$('layoutMenu').hidden) { hideLayoutMenu(); }
  else if (k === 'i' && !$('markInBtn').disabled) { setMark('in'); }
  else if (k === 'o' && !$('markOutBtn').disabled) { setMark('out'); }
  else if (k === 'e' && !$('exportBtn').disabled) { e.preventDefault(); openExport(); }
  else if (k === 's' && !$('addSelBtn').disabled) { addMarkedPiece(); }
  else if (e.key === 'ArrowUp') { e.preventDefault(); step(-1); }
  else if (e.key === 'ArrowDown') { e.preventDefault(); step(1); }
  else if (/^[1-9]$/.test(e.key) && state.current) {
    const c = Number(e.key) - 1;
    if (visibleCameras(state.current).includes(c) && (c !== state.camera || state.view === 'grid')) setView('single', c);
  }
});

// ---------- GPS map ----------
// The route of the current recording, a car arrow that follows playback, and the speed.
// Map layers: street map (OpenStreetMap, the default), satellite photos, or a custom tile
// address. A layer can stack several tile sets ("|"), e.g. photos plus a roads overlay;
// the export's map uses the same layer. Attribution is shown for each.
const ESRI = 'https://server.arcgisonline.com/ArcGIS/rest/services/';
const USGS = 'https://basemap.nationalmap.gov/arcgis/rest/services/';
const OSM_CREDIT = '&copy; <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a> contributors';
const ESRI_CREDIT = 'Imagery &copy; <a href="https://www.esri.com/" target="_blank" rel="noopener">Esri</a>, Maxar, Earthstar Geographics, and the GIS User Community';
const USGS_CREDIT = 'Imagery: <a href="https://www.usgs.gov/programs/national-geospatial-program/national-map" target="_blank" rel="noopener">USGS The National Map</a>';
const MAP_LAYERS = {
  street: { name: t('layer.street'), url: 'https://tile.openstreetmap.org/{z}/{x}/{y}.png', credit: OSM_CREDIT, native: 19 },
  satellite: { name: t('layer.satellite'), url: ESRI + 'World_Imagery/MapServer/tile/{z}/{y}/{x}', credit: ESRI_CREDIT, native: 18 },
  hybrid: { name: t('layer.hybrid'),
    url: [ESRI + 'World_Imagery/MapServer/tile/{z}/{y}/{x}', ESRI + 'Reference/World_Transportation/MapServer/tile/{z}/{y}/{x}',
      ESRI + 'Reference/World_Boundaries_and_Places/MapServer/tile/{z}/{y}/{x}'].join('|'), credit: ESRI_CREDIT, native: 18 },
  usgs: { name: t('layer.usgs'), url: USGS + 'USGSImageryOnly/MapServer/tile/{z}/{y}/{x}', credit: USGS_CREDIT, native: 16 },
};
const DEFAULT_TILES = MAP_LAYERS.street.url;
// 'street' | 'satellite' | 'hybrid' | 'usgs' | 'custom' (older versions only stored a custom address).
const mapLayerId = () => localStorage.getItem('mapLayer') || (localStorage.getItem('tileUrl') ? 'custom' : 'street');
function mapLayer() {
  const id = mapLayerId();
  if (id === 'custom') {
    const url = localStorage.getItem('tileUrl') || DEFAULT_TILES;
    return { name: t('layer.custom'), url, credit: url.includes('openstreetmap.org') ? OSM_CREDIT : '', native: 19 };
  }
  return MAP_LAYERS[id] || MAP_LAYERS.street;
}
const tileUrl = () => mapLayer().url;
// Miles and mph where road signs use them (by the device's region, not its language), unless
// chosen in Settings; kilometers and km/h elsewhere.
const MILE_REGIONS = new Set(['US', 'GB', 'LR', 'MM']);
function regionUsesMiles() {
  try { return MILE_REGIONS.has(new Intl.Locale(navigator.language).maximize().region); } catch (e) { return false; }
}
const useMph = () => { const u = localStorage.getItem('speedUnit'); return u ? u === 'mph' : regionUsesMiles(); };
const speedUnit = () => t(useMph() ? 'unit.mph' : 'unit.kmh');
const fmtSpeed = (kmh) => `${useMph() ? Math.round(kmh * 0.621371) : kmh} ${speedUnit()}`;
const mapState = { on: false, map: null, tiles: null, route: null, start: null, end: null, car: null, track: null, forId: null, lastIdx: -1, switcher: null };

function makeTiles(layer) {
  const parts = layer.url.split('|').map((u, i) => L.tileLayer(u.trim(), {
    maxZoom: 19, maxNativeZoom: layer.native, attribution: i === 0 ? layer.credit : '' }));
  return L.layerGroup(parts);
}
// The layer menu on the map (top right) offers the built-in layers, plus "Custom" if set.
function buildSwitcher() {
  const m = mapState.map;
  if (mapState.switcher) m.removeControl(mapState.switcher);
  const entries = { ...MAP_LAYERS };
  if (localStorage.getItem('tileUrl')) entries.custom = { name: t('layer.custom') };
  const radios = {};
  const current = mapLayerId();
  for (const [id, l] of Object.entries(entries)) {
    radios[l.name] = id === current ? mapState.tiles : L.layerGroup();
    radios[l.name]._dvrId = id;
  }
  mapState.switcher = L.control.layers(radios, null, { position: 'topright' }).addTo(m);
  const tog = mapState.switcher.getContainer().querySelector('.leaflet-control-layers-toggle');
  if (tog) { tog.title = t('map.layers'); tog.setAttribute('aria-label', t('map.layers')); }
}
function ensureMap() {
  if (mapState.map) return mapState.map;
  // zoomSnap: zoom between whole levels too, so a route fills the map whatever its size.
  const m = L.map('map', { zoomControl: false, attributionControl: true, zoomSnap: 0.1, zoomDelta: 1, wheelPxPerZoomLevel: 120, dragging: !mapTwoFingers() });
  addMapHint(m);
  L.control.zoom({ zoomInTitle: t('map.zoomIn'), zoomOutTitle: t('map.zoomOut') }).addTo(m);
  m.attributionControl.setPrefix('');
  // The map credit sits in the bar under the map, where it covers nothing.
  $('mapCredit').appendChild(m.attributionControl.getContainer());
  mapState.map = m;
  mapState.tiles = makeTiles(mapLayer()).addTo(m);
  // When the map changes size (shown, moved to a tile, the corner or the side, the window
  // resized), show the chosen view again at the new size, unless the user has moved the map.
  // A fit made while the map had no size zooms all the way in, so this also catches up a
  // drive shown before the map was laid out.
  let lastSize = '', sizeTimer = null;
  new ResizeObserver(() => {
    const c = m.getContainer(), size = c.clientWidth + 'x' + c.clientHeight;
    if (size === lastSize) return;
    lastSize = size;
    clearTimeout(sizeTimer);
    sizeTimer = setTimeout(() => {
      if (mapState.map !== m) return;
      m.invalidateSize();
      if (mapState.fitPending || (!mapState.paused && mapView() !== 'close')) fitView();
    }, 150);
  }).observe(m.getContainer());
  buildSwitcher();
  m.on('baselayerchange', (e) => {
    const id = e.layer._dvrId;
    if (id && id !== mapLayerId()) setTimeout(() => { m.removeLayer(e.layer); setMapLayer(id); });
  });
  mapAuto(() => m.setView([39, -95], 4));
  // The user moving the map pauses the view (Re-center brings it back).
  m.on('dragstart', () => setMapPaused(true));
  m.on('zoomstart', () => { if (!mapState.auto) setMapPaused(true); });
  return m;
}
function setMapLayer(id, customUrl) {
  localStorage.setItem('mapLayer', id);
  if (customUrl !== undefined) {
    if (customUrl) localStorage.setItem('tileUrl', customUrl); else localStorage.removeItem('tileUrl');
  }
  syncMapSettings();
  mapWinChanged();
  if (mapState.map) {
    mapState.map.removeLayer(mapState.tiles);
    mapState.tiles = makeTiles(mapLayer()).addTo(mapState.map);
    buildSwitcher();
  }
}
function syncMapSettings() {
  $('mapLayerSel').value = mapLayerId();
  $('tileUrlRow').hidden = mapLayerId() !== 'custom';
  $('tileUrl').value = localStorage.getItem('tileUrl') || '';
}
$('mapLayerSel').addEventListener('change', () => {
  const id = $('mapLayerSel').value;
  if (id === 'custom' && !localStorage.getItem('tileUrl')) { localStorage.setItem('mapLayer', 'custom'); syncMapSettings(); $('tileUrl').focus(); return; }
  setMapLayer(id);
});
$('tileUrl').addEventListener('change', () => {
  const v = $('tileUrl').value.trim();
  setMapLayer(v ? 'custom' : 'street', v);
});
$('unitMph').onchange = () => { localStorage.setItem('speedUnit', $('unitMph').checked ? 'mph' : 'kmh'); mapWinChanged(); };

function carIcon(hdg) {
  return L.divIcon({
    className: 'car-icon', iconSize: [30, 30], iconAnchor: [15, 15],
    html: `<svg width="30" height="30" viewBox="0 0 30 30" style="transform: rotate(${hdg}deg)"><circle cx="15" cy="15" r="13" fill="#4f9cf7" stroke="#fff" stroke-width="2"/><path d="M15 6 L21 21 L15 18 L9 21 Z" fill="#fff"/></svg>`,
  });
}

function clearRouteLayers() {
  for (const k of ['route', 'played', 'start', 'end', 'car', 'drive', 'events']) if (mapState[k]) { mapState[k].remove(); mapState[k] = null; }
  mapState.whole = false;
}
function clearTrack() {
  // Stop loading the last recording's track and drive: the browser only keeps a few
  // connections to the app, and requests nobody wants any more would hold them up.
  if (mapState.abort) mapState.abort.abort();
  mapState.abort = new AbortController();
  mapState.track = null; mapState.forId = null; mapState.lastIdx = -1; mapState.noGpsFor = null; mapState.pending = null;
  mapState.sats = null; clearTimeout(mapState.satsTimer);
  clearRouteLayers();
  setTrackViz(null); // events.js
  mapState.driveSeq = (mapState.driveSeq || 0) + 1;
  $('mapBtn').disabled = true; $('mapBtn').title = t('play.mapTitle');
  if (mapState.on) { mapState.on = false; applyLayout(); }
  mapWinChanged(1500); // popmap.js
}

async function loadTrack(r) {
  clearTrack();
  loadDriveBox(r);
  let pts = [];
  let events = [], pending = false;
  try { const j = await api(`/api/track?id=${r.id}&${sensQuery()}`, { signal: mapState.abort.signal }); pts = j.points || []; events = j.events || []; pending = !!j.pending; } catch (_) {}
  if (state.current !== r) return;
  mapState.pending = pending ? r.id : null;
  loadSats(r);
  setTrackViz(r, pts, events); // the speed curve and events on the progress bar (events.js)
  // Whether the GPS had a fix isn't known yet: loadSats loads the track again when it is.
  if (pending) return;
  if (!pts.length) { $('mapBtn').title = t('play.noGps'); mapState.noGpsFor = r.id; mapWinChanged(); return; }
  mapState.track = pts; mapState.forId = r.id;
  $('mapBtn').disabled = false;
  if (localStorage.getItem('showMap') !== '0') showMap(true); // on unless turned off
  mapWinChanged(); // the map in its own window (popmap.js)
}

// The area the recording's whole drive covers, for the Drive view: it comes from a few
// positions per recording, long before all the drive's tracks have been read.
async function loadDriveBox(r) {
  const d = driveOf(r);
  if (!d || d.recs.length < 2 || (mapState.box && mapState.box.drive === d.id)) return;
  let j;
  try { j = await api(`/api/drivebox?ids=${d.recs.map((x) => x.id).join(',')}`, { signal: mapState.abort.signal }); } catch { return; }
  if (state.current !== r || !j.box) return;
  const [s, w, n, e] = j.box;
  mapState.box = { drive: d.id, bounds: L.latLngBounds([s, w], [n, e]) };
  fitDriveView(d);
  mapWinChanged();
}
// Show the whole drive, in the Drive view, unless the map already does or has been moved.
function fitDriveView(d) {
  if (!mapState.paused && mapView() === 'drive' && mapState.fitDrive !== d.id) fitView();
}

// ---------- satellites ----------
// The satellites in use come from the recorder's tracking reports (logged every few seconds
// while moving, every 30 s when still), not the video, so the count shown is the latest
// report's. It needs the reports read (they're read in the background after opening a card).
const SATS_LOW = 5; // fewer: shown in orange (a fix is easily lost)
async function loadSats(r) {
  clearTimeout(mapState.satsTimer);
  let j = null;
  try { j = await api(`/api/sats?id=${r.id}`, { signal: mapState.abort.signal }); } catch (_) { return; }
  if (state.current !== r) return;
  mapState.sats = { id: r.id, pts: j.sats || [] };
  const waiting = mapState.pending === r.id;
  if (!j.done) mapState.satsTimer = setTimeout(() => { if (state.current === r) loadSats(r); }, waiting ? 2000 : 10000);
  else if (waiting) loadTrack(r);
}
// The satellites in use at a moment of the recording playing: the latest report at most
// 30 s before it, else null (not known).
function satsAt(at) {
  const s = mapState.sats;
  if (!s || !state.current || s.id !== state.current.id) return null;
  let best = null;
  for (const p of s.pts) { if (p[0] > at) break; best = p; }
  return best && at - best[0] <= 30 ? best[1] : null;
}
function showSats(el, n) {
  if (el.dataset.n === String(n)) return;
  el.dataset.n = String(n);
  el.hidden = n === null;
  if (n === null) return;
  el.querySelector('b').textContent = I18N.number(n);
  el.classList.toggle('low', n < SATS_LOW);
  el.title = t('play.sats', { n });
}

// ---------- the map: the recording's route, the rest of its drive, and three views ----------
// Drive: the whole drive. Recording: the recording playing (refitted when the next starts).
// Close: street level around the arrow, zooming out on faster roads. Dragging or zooming the
// map pauses the view; Re-center (or choosing a view) brings it back.
const MAP_VIEWS = ['drive', 'rec', 'close'];
const mapView = () => { const v = localStorage.getItem('mapView'); return MAP_VIEWS.includes(v) ? v : 'drive'; };
const ROUTE_PLAYED = { color: '#1a5fb4', weight: 5, opacity: 0.95 };
const ROUTE_TOCOME = { color: '#4f9cf7', weight: 5, opacity: 0.6 };
const ROUTE_OTHER = { color: '#4f9cf7', weight: 4, opacity: 0.35 };
const ROUTE_GAP = { color: '#4f9cf7', weight: 2, opacity: 0.5, dashArray: '4 7' };

// A track's positions in pieces with GPS (a gap of more than TRACK_GAP seconds: no fix).
// pos(p) gives [lat, lon], at(p) the seconds into its recording.
function trackPieces(pts, pos, at) {
  const out = [];
  let cur = [];
  pts.forEach((p, i) => {
    if (i && at(p) - at(pts[i - 1]) > TRACK_GAP) { out.push(cur); cur = []; }
    cur.push(pos(p));
  });
  if (cur.length) out.push(cur);
  return out;
}
// Solid lines for the pieces, dashed between them.
function pieceLayers(pieces, style) {
  const out = pieces.map((pc) => L.polyline(pc, style));
  for (let i = 1; i < pieces.length; i++) out.push(L.polyline([pieces[i - 1][pieces[i - 1].length - 1], pieces[i][0]], { ...ROUTE_GAP, interactive: false }));
  return out;
}

// Map moves made here (not by the user) don't pause the view.
function mapAuto(fn) {
  mapState.auto = (mapState.auto || 0) + 1;
  try { fn(); } finally { setTimeout(() => { mapState.auto--; }, 450); }
}
function setMapPaused(on) {
  mapState.paused = on;
  $('mapRecenter').hidden = !on;
}

function drawTrack() {
  const m = ensureMap(), pts = mapState.track;
  if (!pts || mapState.route) return;
  const ll = (p) => [p.lat, p.lon];
  mapState.pieces = trackPieces(pts, ll, (p) => p.o);
  mapState.route = L.featureGroup(pieceLayers(mapState.pieces, ROUTE_TOCOME)).addTo(m);
  mapState.played = L.polyline([], { ...ROUTE_PLAYED, interactive: false }).addTo(m);
  mapState.playedIdx = -2;
  // Tap/click on the route: jump the video to that moment.
  mapState.route.on('click', (e) => {
    let best = 0, bd = Infinity;
    pts.forEach((p, i) => { const d = (p.lat - e.latlng.lat) ** 2 + (p.lon - e.latlng.lng) ** 2; if (d < bd) { bd = d; best = i; } });
    startPlayback(pts[best].o);
  });
  mapState.start = L.circleMarker(ll(pts[0]), { radius: 6, color: '#fff', weight: 2, fillColor: '#3fb950', fillOpacity: 1 }).addTo(m).bindTooltip(t('map.start', { time: fmtTimeOfDay(shown(pts[0].t)) }));
  mapState.end = L.circleMarker(ll(pts[pts.length - 1]), { radius: 6, color: '#fff', weight: 2, fillColor: '#ff5a52', fillOpacity: 1 }).addTo(m).bindTooltip(t('map.end', { time: fmtTimeOfDay(shown(pts[pts.length - 1].t)) }));
  mapState.lastHdg = pts[0].hdg;
  mapState.car = L.marker(ll(pts[0]), { icon: carIcon(pts[0].hdg), interactive: false, zIndexOffset: 1000 }).addTo(m);
  drawMapEvents();
  // In the Drive view the map is fitted again until it has shown the whole drive with all its
  // recordings drawn (mapState.fitDrive, set by fitView), then stays put until the next drive.
  const d = driveOf(state.current);
  const newDrive = !d || mapState.drawnDrive !== d.id;
  mapState.drawnDrive = d ? d.id : null;
  if (newDrive) setMapPaused(false);
  const refit = () => { if (!mapState.paused && (!d || mapView() !== 'drive' || mapState.fitDrive !== d.id)) fitView(); };
  refit();
  setTimeout(() => { if (mapState.map) { mapState.map.invalidateSize(); refit(); } }, 250);
  drawDriveRest(d);
}

// Braking and turns at the places they happened (events.js finds them): click to play
// from 5 seconds before, as on the progress bar.
function drawMapEvents() {
  if (mapState.events) { mapState.events.remove(); mapState.events = null; }
  const r = state.current;
  if (!mapState.map || !mapState.route || !r || evViz.forId !== r.id || !evViz.events.length) return;
  mapState.events = L.featureGroup(evViz.events.filter((e) => e.lat || e.lon).map((e) => {
    const mk = L.marker([e.lat, e.lon], {
      icon: L.divIcon({ className: 'map-ev ev-' + e.kind, iconSize: [18, 18], iconAnchor: [9, 9], html: e.kind === 'brake' ? BRAKE_SVG : TURN_SVG }),
      zIndexOffset: 500, keyboard: false,
    });
    mk.bindTooltip(`${t(e.kind === 'brake' ? 'ev.brake' : 'ev.turn')} · ${eventText(e, r.start)}`);
    mk.on('click', () => startPlayback(Math.max(0, e.o - 5)));
    return mk;
  })).addTo(mapState.map);
}

// The drive a recording belongs to.
function driveOf(r) { for (const d of state.drives.values()) if (d.recs.includes(r)) return d; return null; }

// The drive's other recordings, faint, behind the playing one: what the location index has
// at once, the rest (read from the card) a few seconds later, once the video has started.
async function drawDriveRest(d) {
  const seq = mapState.driveSeq, r = state.current;
  if (mapState.drive) { mapState.drive.remove(); mapState.drive = null; }
  if (!d || d.recs.length < 2) return;
  const others = d.recs.filter((x) => x !== r);
  const got = new Map();
  const fetchSome = async (recs, cached) => {
    const j = await api(`/api/drivetrack?ids=${recs.map((x) => x.id).join(',')}${cached ? '&cached=1' : ''}`, { signal: mapState.abort.signal });
    recs.forEach((x, i) => { if (j.tracks[i] && j.tracks[i].length) got.set(x, j.tracks[i]); });
  };
  try { await fetchSome(others, true); } catch { return; }
  if (seq !== mapState.driveSeq || !mapState.map || !mapState.route) return;
  const missing = others.filter((x) => !got.has(x) && !(state.info[x.id] && !state.info[x.id].available));
  drawOthers(d, others, got, !missing.length);
  if (!missing.length) return;
  await new Promise((ok) => setTimeout(ok, 4000));
  if (seq !== mapState.driveSeq) return;
  try { await fetchSome(missing, false); } catch { return; }
  if (seq !== mapState.driveSeq || !mapState.map || !mapState.route) return;
  drawOthers(d, others, got, true);
}
// whole: these are all of the drive's recordings there are to draw.
function drawOthers(d, others, got, whole) {
  const r = state.current, m = mapState.map;
  if (mapState.drive) { mapState.drive.remove(); mapState.drive = null; }
  const lines = others.filter((x) => got.has(x)).map((x) => ({ rec: x, pts: got.get(x) }));
  if (lines.length) {
    mapState.drive = L.featureGroup(lines.flatMap((l) => {
      const parts = pieceLayers(trackPieces(l.pts, (p) => [p[0], p[1]], (p) => p[2]), ROUTE_OTHER);
      parts.forEach((pl) => {
        // Click: that recording, from the nearest moment.
        pl.on('click', (e) => {
          let best = 0, bd = Infinity;
          l.pts.forEach((p, k) => { const dd = (p[0] - e.latlng.lat) ** 2 + (p[1] - e.latlng.lng) ** 2; if (dd < bd) { bd = dd; best = k; } });
          selectRecording(l.rec, Math.max(0, l.pts[best][2]));
        });
        pl.bindTooltip(fmtTimeOfDay(l.rec.shown), { sticky: true });
      });
      return parts;
    })).addTo(m);
    mapState.drive.bringToBack();
    // Start and end dots at the drive's start and end.
    const all = d.recs.map((x) => (x === r ? mapState.track.map((p) => [p.lat, p.lon]) : (got.get(x) || []).map((p) => [p[0], p[1]]))).filter((a) => a.length);
    if (all.length) {
      mapState.start.setLatLng(all[0][0]);
      mapState.end.setLatLng(all[all.length - 1][all[all.length - 1].length - 1]);
      mapState.start.setTooltipContent(t('map.start', { time: hhmm(d.start) }));
      mapState.end.setTooltipContent(t('map.end', { time: hhmm(driveEnd(d)) }));
    }
  }
  mapState.whole = whole;
  // The drawn lines replace the sampled outline only when every recording with video came
  // back with positions. Some can come back empty (no data in a partial card copy, or none
  // read yet); the outline from samples then still says where the drive went.
  const complete = whole && others.every((x) => got.has(x) || (state.info[x.id] && !state.info[x.id].available));
  if (complete) mapState.box = { drive: d.id, bounds: driveBounds() }; // now exact
  else if (whole && mapState.box && mapState.box.drive === d.id) mapState.box = { drive: d.id, bounds: driveBounds().extend(mapState.box.bounds) };
  fitDriveView(d);
}
// The area of what's drawn of the drive.
function driveBounds() {
  const b = L.latLngBounds([]).extend(mapState.route.getBounds());
  return mapState.drive ? b.extend(mapState.drive.getBounds()) : b;
}

// Speed to zoom in the Close view: in close when slow, out a step on faster roads.
const speedZoom = (kmh) => (kmh < 25 ? 17 : kmh < 55 ? 16 : kmh < 90 ? 15 : 14);

// Show what the chosen view shows.
function fitView() {
  const m = mapState.map, pts = mapState.track;
  if (!m || !mapState.route || !pts) return;
  // A map with no size yet (hidden, or not laid out) can't be fitted: Leaflet would zoom all
  // the way in. Fit it once it has a size (the map's ResizeObserver in ensureMap).
  const c = m.getContainer();
  if (c.clientWidth < 40 || c.clientHeight < 40) { mapState.fitPending = true; return; }
  mapState.fitPending = false;
  // Leaflet measures the map only when told to: make sure the fit uses its size now, not a
  // size remembered from before it was laid out (which also zooms all the way in).
  m.invalidateSize({ pan: false });
  const v = mapView(), d = driveOf(state.current);
  const box = d && mapState.box && mapState.box.drive === d.id ? mapState.box.bounds : null;
  mapState.fitDrive = v === 'drive' && mapState.whole && d ? d.id : null;
  mapAuto(() => {
    if (v === 'close') {
      const p = (session && session.startDate && trackAt(session.base + session.video.currentTime)) || pts[0];
      mapState.zoomWant = null;
      m.setView([p.lat, p.lon], speedZoom(p.kmh || 0), { animate: false });
    } else if (v === 'drive' && (mapState.drive || box)) {
      m.fitBounds(box ? driveBounds().extend(box) : driveBounds(), { padding: [24, 24], maxZoom: 17, animate: false });
    } else if (pts.length > 1) {
      m.fitBounds(mapState.route.getBounds(), { padding: [24, 24], maxZoom: 17, animate: false });
    } else {
      m.setView([pts[0].lat, pts[0].lon], 16, { animate: false });
    }
  });
}
// Kept for the callers that refit after the layout changes.
function fitRoute() { if (!mapState.paused) fitView(); }

// The played part of the recording's route (darker), up to the arrow.
function drawPlayed(at, p) {
  const pts = mapState.track;
  if (!mapState.played || !pts) return;
  let i = -1;
  while (i + 1 < pts.length && pts[i + 1].o <= at) i++;
  if (i === mapState.playedIdx && !p) return;
  mapState.playedIdx = i;
  const lines = [];
  let cur = [];
  for (let k = 0; k <= i; k++) {
    if (k && pts[k].o - pts[k - 1].o > TRACK_GAP) { lines.push(cur); cur = []; }
    cur.push([pts[k].lat, pts[k].lon]);
  }
  if (p && cur.length) cur.push([p.lat, p.lon]);
  if (cur.length) lines.push(cur);
  mapState.played.setLatLngs(lines);
}

// Following the arrow in the chosen view (unless the user has moved the map).
function followCar(p) {
  const m = mapState.map;
  if (mapState.paused || !m) return;
  const ll = [p.lat, p.lon];
  if (mapView() !== 'close') {
    if (!m.getBounds().pad(-0.04).contains(ll)) mapAuto(() => m.panTo(ll, { animate: true }));
    return;
  }
  // Close: keep the arrow near the middle; change zoom only when the speed has called for
  // another zoom for 3 s (no jumping at every change of speed).
  const want = speedZoom(p.kmh), now = performance.now();
  if (!mapState.zoomWant || mapState.zoomWant.z !== want) mapState.zoomWant = { z: want, since: now };
  const zoom = Math.round(m.getZoom());
  if (want !== zoom && now - mapState.zoomWant.since > 3000) mapAuto(() => m.setView(ll, want, { animate: true }));
  else if (!m.getBounds().pad(-0.3).contains(ll)) mapAuto(() => m.panTo(ll, { animate: true }));
}

// The view switch and Re-center, under the map.
function syncMapViewButtons() {
  for (const b of document.querySelectorAll('#mapViews button')) {
    const on = b.dataset.view === mapView();
    b.classList.toggle('on', on); b.setAttribute('aria-pressed', String(on));
  }
}
for (const b of document.querySelectorAll('#mapViews button')) {
  b.onclick = () => { localStorage.setItem('mapView', b.dataset.view); syncMapViewButtons(); setMapPaused(false); fitView(); };
}
$('mapRecenter').onclick = () => { setMapPaused(false); fitView(); };
syncMapViewButtons();

function showMap(on) {
  on = on && !!mapState.track;
  localStorage.setItem('showMap', on ? '1' : '0');
  mapState.on = on;
  if (on) ensureMap();
  applyLayout();
}
$('mapBtn').onclick = () => showMap(!mapState.on);

// Position at t seconds into the recording (interpolated between fixes).
// Seconds between positions beyond which the GPS had no fix (positions are a second apart).
const TRACK_GAP = 4;

// The position at t seconds into the recording, or null where the GPS had no fix (before
// its first position, after its last, or in a gap: the server leaves out what the DVR
// wrote without a fix, see dvr/nofix.go).
function trackAt(t) {
  const pts = mapState.track;
  if (!pts || !pts.length) return null;
  let lo = 0, hi = pts.length - 1;
  if (t < pts[0].o - TRACK_GAP / 2 || t > pts[hi].o + TRACK_GAP / 2) return null;
  if (t <= pts[0].o) return { ...pts[0] };
  if (t >= pts[hi].o) return { ...pts[hi] };
  while (hi - lo > 1) { const mid = (lo + hi) >> 1; if (pts[mid].o <= t) lo = mid; else hi = mid; }
  if (pts[hi].o - pts[lo].o > TRACK_GAP) return null;
  const a = pts[lo], b = pts[hi], f = (t - a.o) / Math.max(1e-6, b.o - a.o);
  return { lat: a.lat + (b.lat - a.lat) * f, lon: a.lon + (b.lon - a.lon) * f, kmh: f < 0.5 ? a.kmh : b.kmh, hdg: f < 0.5 ? a.hdg : b.hdg };
}

// Called by the UI clock: moves the car, updates speed; returns text for the clock badge.
function mapTick(at) {
  if (!state.current) return '';
  // No position here: say so rather than show a speed that isn't known.
  if (mapState.noGpsFor === state.current.id) return '  ·  ' + t('play.noFix');
  if (!mapState.track || mapState.forId !== state.current.id) return '';
  const p = trackAt(at);
  if (mapState.car) mapState.car.setOpacity(p ? 1 : 0.4);
  if (!p) { mapWinPos(at, null); return '  ·  ' + t('play.noFix'); }
  const speed = fmtSpeed(p.kmh);
  mapWinPos(at, p); // the map in its own window (popmap.js)
  if (mapState.on && mapState.car) {
    const ll = [p.lat, p.lon];
    mapState.car.setLatLng(ll);
    if (mapState.lastHdg !== p.hdg) { mapState.car.setIcon(carIcon(p.hdg)); mapState.lastHdg = p.hdg; }
    drawPlayed(at, p);
    followCar(p);
    $('gmapsLink').href = `https://www.google.com/maps/search/?api=1&query=${p.lat.toFixed(6)},${p.lon.toFixed(6)}`;
  }
  return '  ·  ' + speed;
}

// ---------- full screen ----------
// The player (camera buttons, video, play controls) goes full screen; the controls fade
// out during playback and come back on tap / mouse movement.
const fsElement = () => document.fullscreenElement || document.webkitFullscreenElement || null;
function toggleFullscreen() {
  const p = $('player');
  if (fsElement()) (document.exitFullscreen || document.webkitExitFullscreen).call(document);
  else if (state.current) {
    const req = p.requestFullscreen || p.webkitRequestFullscreen;
    if (req) Promise.resolve(req.call(p)).catch((e) => console.warn('fullscreen:', e));
  }
}
let idleTimer = null;
function wakeControls() {
  const p = $('player');
  p.classList.remove('idle');
  clearTimeout(idleTimer);
  if (p.classList.contains('fs')) {
    idleTimer = setTimeout(() => { if (session && session.video && !session.video.paused) p.classList.add('idle'); }, 3000);
  }
}
function onFullscreenChange() {
  const on = fsElement() === $('player');
  if (state.nativeFullscreen) postJSON('/api/native/fullscreen', { on }).catch(() => {});
  $('player').classList.toggle('fs', on || document.body.classList.contains('theater'));
  applyLayout(); // a map panel becomes a tile in full screen
  $('fsBtn').textContent = on ? '✕' : '⛶';
  $('fsBtn').title = t(on ? 'play.fsExit' : 'play.fs');
  wakeControls();
}
document.addEventListener('fullscreenchange', onFullscreenChange);
document.addEventListener('webkitfullscreenchange', onFullscreenChange);
$('fsBtn').onclick = toggleFullscreen;
$('stage').addEventListener('dblclick', (e) => { if (!e.target.closest('.mappanel')) toggleFullscreen(); });
// In full screen a tap on the video shows/hides the controls; with a mouse, moving it shows them.
$('stage').addEventListener('pointerup', (e) => {
  const p = $('player');
  if (e.target.closest('.mappanel')) return;
  if (!p.classList.contains('fs')) return;
  if (e.pointerType === 'mouse' || p.classList.contains('idle')) wakeControls();
  else if (session && session.video && !session.video.paused) { clearTimeout(idleTimer); p.classList.add('idle'); }
});
$('player').addEventListener('mousemove', wakeControls, { passive: true });
$('player').addEventListener('keydown', wakeControls);
$('playControls').addEventListener('pointerdown', wakeControls);
$('tabs').addEventListener('pointerdown', wakeControls);

// ---------- Android app hooks ----------
// Called by the Android app when a card reader is plugged in or unplugged.
window.dvrNativeEvent = (kind) => {
  if (kind === 'attached') {
    openSourceDialog('');
    $('detectBtn').click();
  } else if (kind === 'removed') {
    clearTrack();
    state.sel = []; renderSelection();
    stopPlayback();
    state.current = null;
    $('sideInfo').textContent = ''; $('calGrid').textContent = ''; $('calDay').textContent = ''; $('calMonth').textContent = '';
    setSourceLabel(t('top.noCard'));
    setWatching(false);
    $('recTitle').textContent = t('rec.select'); $('recSub').textContent = ''; $('tabs').innerHTML = '';
    $('clock').hidden = true;
    for (const id of ['playBtn', 'seek', 'markInBtn', 'markOutBtn', 'exportBtn']) $(id).disabled = true;
    showOverlay(t('play.unplugged'));
    openSourceDialog(t('play.unpluggedSearch'));
  }
};
// Android back button: close an open dialog; returns false if there was none.
window.dvrBack = () => {
  if (fsElement()) { toggleFullscreen(); return true; }
  const d = document.querySelector('dialog[open]');
  if (d) { d.close(); return true; }
  if (state.selecting) { setSelecting(false); return true; }
  if (isPhoneApp() && document.body.classList.contains('watching')) { setWatching(false); return true; }
  return false;
};

// ---------- updates ----------
// Checks the releases page's signed update information: at start and every day while open.
// Test versions (beta/rc) are offered when chosen in Settings, by default only to
// copies that are themselves test versions. Development builds don't check by themselves.
const updAuto = () => localStorage.getItem('updAuto') !== 'off';
const updTesting = () => { const v = localStorage.getItem('updTesting'); return v ? v === 'on' : state.testVersion; };
const isDevBuild = () => !state.version || /dev/.test(state.version);
const upd = { info: null, hidden: false, poll: null };

function startUpdateChecks() {
  syncUpdateSettings();
  const due = () => Date.now() - Number(localStorage.getItem('updLast') || 0) > 20 * 3600 * 1000;
  const auto = () => { if (updAuto() && !isDevBuild() && (due() || !upd.info)) checkUpdates(false); };
  setTimeout(auto, 4000);
  setInterval(auto, 3600 * 1000);
}
function syncUpdateSettings() {
  $('updVersion').textContent = t('upd.thisIs', { version: state.version || '' });
  $('updAuto').checked = updAuto();
  $('updTesting').checked = updTesting();
}
$('updAuto').onchange = () => localStorage.setItem('updAuto', $('updAuto').checked ? 'on' : 'off');
$('updTesting').onchange = () => { localStorage.setItem('updTesting', $('updTesting').checked ? 'on' : 'off'); checkUpdates(true); };
$('updCheck').onclick = () => checkUpdates(true);

async function checkUpdates(manual) {
  if (manual) $('updStatus').textContent = t('upd.checking');
  try {
    const r = await api(`/api/update/check?channel=${updTesting() ? 'testing' : 'stable'}`);
    localStorage.setItem('updLast', String(Date.now()));
    upd.info = r;
    if (!r.available) {
      if (manual) $('updStatus').textContent = t(r.none
        ? (updTesting() ? 'upd.noneTesting' : 'upd.noneRelease')
        : (updTesting() ? 'upd.newestTesting' : 'upd.newestRelease'));
      return;
    }
    if (manual) $('updStatus').textContent = t('upd.versionAvailable', { version: r.version });
    if (!manual && (upd.hidden || localStorage.getItem('updSkip') === r.version)) return;
    showUpdateBar(r);
  } catch (e) {
    if (manual) $('updStatus').textContent = e.message;
  }
}
function showUpdateBar(r) {
  const bar = $('updateBar');
  bar.classList.remove('error');
  $('updateText').textContent = t('upd.available', { version: r.version, current: r.current });
  $('updateNotes').href = r.page;
  $('updateInstall').textContent = t(r.canInstall ? 'upd.install' : 'upd.download');
  $('updateInstall').disabled = false;
  $('updateLater').hidden = $('updateSkip').hidden = false;
  bar.hidden = false;
}
$('updateLater').onclick = () => { upd.hidden = true; $('updateBar').hidden = true; };
$('updateSkip').onclick = () => { if (upd.info) localStorage.setItem('updSkip', upd.info.version); $('updateBar').hidden = true; };
$('updateInstall').onclick = async () => {
  const r = upd.info;
  if (!r) return;
  if (!r.canInstall) { // Android and the browser version: get it from the releases page
    const a = document.createElement('a'); a.href = r.page; a.target = '_blank'; a.rel = 'noopener';
    document.body.append(a); a.click(); a.remove();
    return;
  }
  $('updateInstall').disabled = true;
  $('updateLater').hidden = $('updateSkip').hidden = true;
  $('updateText').textContent = t('upd.downloading', { version: r.version });
  try {
    await postJSON('/api/update/install', { version: r.version });
  } catch (e) { return updateFailed(e.message); }
  clearInterval(upd.poll);
  upd.poll = setInterval(async () => {
    let st;
    try { st = await api('/api/update/status'); } catch { return; } // the app may be restarting
    if (st.state === 'downloading') {
      $('updateText').textContent = st.total ? t('upd.downloadingPct', { version: r.version, pct: Math.floor(100 * st.done / st.total) }) : t('upd.downloading', { version: r.version });
    } else if (st.state === 'installing') {
      $('updateText').textContent = t('upd.installing', { version: r.version });
    } else if (st.state === 'error') {
      clearInterval(upd.poll); updateFailed(st.message);
    } else if (st.state === 'done') {
      clearInterval(upd.poll);
      $('updateText').textContent = t('upd.installed', { version: r.version });
    }
  }, 500);
};
function updateFailed(msg) {
  const bar = $('updateBar');
  bar.classList.add('error');
  $('updateText').textContent = t('upd.failed', { msg: errorText(msg) });
  $('updateInstall').textContent = t('upd.tryAgain'); $('updateInstall').disabled = false;
  $('updateLater').hidden = false;
}

refreshStatus().catch((e) => openSourceDialog(e.message));

// ---------- tooltips for the icon buttons ----------
// The button's name (its aria-label) and what it does (data-tip), shown on mouse hover
// and on keyboard focus. Touch screens have no hover: there the icons speak for themselves.
(() => {
  const tip = $('tip');
  let timer = 0, owner = null;
  const hide = () => { clearTimeout(timer); owner = null; tip.hidden = true; };
  const show = (el, delay) => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      if (!el.isConnected || el.hidden) return;
      owner = el;
      tip.textContent = '';
      const name = document.createElement('b'); name.textContent = el.getAttribute('aria-label') || ''; tip.append(name);
      if (el.dataset.tip) { const d = document.createElement('span'); d.textContent = el.dataset.tip; tip.append(d); }
      tip.hidden = false;
      const r = el.getBoundingClientRect(), w = tip.offsetWidth;
      tip.style.left = `${Math.max(8, Math.min(innerWidth - w - 8, r.left + r.width / 2 - w / 2))}px`;
      tip.style.top = `${r.bottom + 6}px`;
    }, delay);
  };
  for (const el of document.querySelectorAll('.icon-btn')) {
    el.addEventListener('pointerenter', (e) => { if (e.pointerType === 'mouse') show(el, 400); });
    el.addEventListener('pointerleave', hide);
    el.addEventListener('focus', () => { if (el.matches(':focus-visible')) show(el, 0); });
    el.addEventListener('blur', hide);
    el.addEventListener('click', hide);
  }
  addEventListener('keydown', (e) => { if (e.key === 'Escape' && owner) hide(); });
  addEventListener('scroll', hide, true);
})();
