'use strict';
// DVR health: problems the DVR itself recorded (its tracking reports' alarm and status
// flags, and its log: dvr/reports.go), a few facts about how it records, and the log in
// plain words. Opened from the top bar's "DVR health"; its dot is orange when there's a
// warning not yet dismissed.

const health = { data: null, filter: 'all', asked: false, showDismissed: false,
  sort: { col: 'time', dir: -1 }, fEvent: '', fDetail: '', q: '' };

// Dismissed problems (by id, e.g. "cam:3"), kept by this browser for every card: they are
// about the DVR, not one card. Showing the dismissed ones lets them be brought back.
function dismissed() {
  try { return new Set(JSON.parse(localStorage.getItem('health:dismissed') || '[]')); } catch { return new Set(); }
}
function setDismissed(id, on) {
  const d = dismissed();
  if (on) d.add(id); else d.delete(id);
  try { localStorage.setItem('health:dismissed', JSON.stringify([...d])); } catch { /* not kept */ }
  refreshHealthDot();
  renderHealth();
}
function refreshHealthDot() {
  const d = dismissed();
  $('healthDot').hidden = !healthProblems().some((p) => p.level === 'warn' && !d.has(p.id));
}

async function refreshHealth() {
  if (!state.recordings.length) { $('healthBtn').hidden = true; return; }
  try { health.data = await api('/api/health'); } catch { health.data = null; }
  const h = health.data;
  $('healthBtn').hidden = !h || (!h.log.length && !(h.reports && h.reports.reports));
  refreshHealthDot();
  if ($('healthDialog').open) renderHealth();
}
function healthReset() { health.data = null; health.recIdx = null; $('healthBtn').hidden = true; }

const pctOf = (n, of) => (of ? (n * 100) / of : 0);
function healthProblems() {
  const h = health.data, out = [];
  if (!h) return out;
  const r = h.reports;
  if (r && r.reports) {
    const since = dayLabel(shown(r.from).slice(0, 10));
    if (r.videoN) {
      r.camLoss.forEach((n, c) => {
        const p = pctOf(n, r.videoN);
        if (p >= 50) out.push({ id: 'cam:' + c, level: 'warn', title: t('health.camLost', { cam: camName(c) }), text: t('health.camLostText', { pct: Math.round(p), since }) });
      });
    }
    const ant = pctOf(r.alarmBits[5], r.reports); // JT/T 808: GNSS antenna not connected or cut
    if (ant >= 50) out.push({ id: 'gpsant', level: 'warn', title: t('health.gpsAnt'), text: t('health.gpsAntText', { pct: Math.round(ant) }) });
    const volt = pctOf(r.alarmBits[7], r.reports);
    if (volt >= 50) out.push({ id: 'volt', level: 'warn', title: t('health.lowVolt'), text: t('health.lowVoltText', { pct: Math.round(volt) }) });
    r.storage.forEach((n, u) => {
      if (pctOf(n, r.reports) >= 50) out.push({ id: 'storage:' + u, level: 'info', title: t('health.storage', { n: u + 1 }), text: t('health.storageText') });
    });
  }
  // Serious entries in the DVR's log. A card's id carries the latest entry's time, so one
  // dismissed comes back when the DVR logs it again.
  for (const g of LOG_SERIOUS) {
    const hits = h.log.filter((e) => g.msgs.includes(e.msg));
    if (!hits.length) continue;
    const latest = hits.reduce((a, e) => (e.t > a.t ? e : a));
    const when = `${dayLabel(shown(latest.t).slice(0, 10))} ${fmtTimeOfDay(shown(latest.t))}`;
    out.push({ id: `log:${g.key}:${latest.t}`, level: g.level, title: t('health.ls.' + g.key),
      text: t('health.logCount', { n: hits.length, when }) + ' ' + t('health.ls.' + g.key + 'Text') });
  }
  const restarts = h.log.filter((e) => e.msg === 43).length, connected = h.log.some((e) => e.msg === 18);
  if (restarts >= 10 && !connected) out.push({ id: 'mobile', level: 'info', title: t('health.mobile'), text: t('health.mobileText') });
  return out;
}

function healthFacts() {
  const h = health.data, out = [];
  if (!h) return out;
  const r = h.reports;
  if (r && r.reports) {
    out.push([t('health.gps'), r.located ? t('health.gpsText', { n: r.satsMedian }) : t('health.gpsNone')]);
    out.push([t('health.speedAlarms'), t('health.pctReports', { pct: I18N.number(Math.round(pctOf(r.alarmBits[1], r.reports) * 10) / 10) })]);
  }
  const v = h.video;
  if (v && v.cameras.length) {
    const sizes = new Map();
    for (const c of v.cameras) { const k = c.width ? `${c.width}×${c.height}` : '?'; sizes.set(k, (sizes.get(k) || 0) + 1); }
    const codecs = [...new Set(v.cameras.map((c) => c.codec))].join(', ');
    out.push([t('health.recording'), [...sizes].map(([k, n]) => `${n} × ${k}`).join(', ') + ' · ' + codecs]);
  }
  if (v && v.fps) out.push([t('health.fps'), t('health.fpsN', { n: v.fps })]);
  // Sound comes in through each camera's connection to the recorder.
  if (v && v.cameras.length) out.push([t('health.sound'), v.sound && v.sound.length ? v.sound.map((c) => camName(c)).join(', ') : t('health.soundNone')]);
  return out;
}

// Log messages that are problems, and the ones of starting up.
const LOG_PROBLEMS = new Set([4, 5, 6, 7, 8, 9, 10, 14, 19, 20, 34, 37, 40, 46]);
// Log entries that get a card of their own under Problems (message numbers: docs/FORMAT.md).
const LOG_SERIOUS = [
  { key: 'storage', msgs: [7, 20], level: 'warn' }, // storage failure; restarted after a storage problem
  { key: 'system', msgs: [9], level: 'warn' }, // system error
  { key: 'reset', msgs: [10], level: 'info' }, // system reset
  { key: 'alarm', msgs: [5, 6], level: 'info' }, // intruder alarm; alarm input
  { key: 'update', msgs: [34, 37, 40], level: 'info' }, // firmware, controller or route files update failed
];
const LOG_KNOWN = 47; // message numbers DvrPlayer has names for
const LOG_KNOWN_CAT = 16;
const LOG_STARTUP = new Set([1, 2, 3]);
function logText(e) {
  if (e.msg < 1 || e.msg > LOG_KNOWN) return t('log.unknown', { n: e.msg }); // a newer DVR's
  return t('log.m' + e.msg, { text: e.text || '' });
}
function logDetail(e) {
  if ((e.msg === 4 || e.msg === 16) && e.ch > 0) return camName(e.ch - 1);
  if (e.msg === 47) return '';
  // The DVR's own category says why it was recording; it only adds something for the
  // recording messages, and then only when it isn't the everyday "normal" (or "other").
  if (!LOG_STARTUP.has(e.msg) || e.cat > LOG_KNOWN_CAT || e.cat === 1 || (e.cat >= 8 && e.cat <= 15 && e.cat !== 9)) return '';
  return t('log.c' + e.cat);
}
// The log as shown: the quick filter (All / Problems / Start-ups), the column filters and
// the search, then sorted by the chosen column.
function logShown() {
  const all = health.data ? health.data.log : [];
  const q = health.q.trim().toLocaleLowerCase();
  const rows = all.filter((e) => {
    if (health.filter === 'problems' && !LOG_PROBLEMS.has(e.msg)) return false;
    if (health.filter === 'startups' && !LOG_STARTUP.has(e.msg)) return false;
    if (health.fEvent !== '' && String(e.msg) !== health.fEvent) return false;
    if (health.fDetail !== '' && logDetail(e) !== health.fDetail) return false;
    return !q || logCells(e).some((v) => v.toLocaleLowerCase().includes(q));
  });
  const { col, dir } = health.sort;
  const key = col === 'event' ? logText : col === 'detail' ? logDetail : null;
  if (key) {
    const coll = new Intl.Collator(I18N.locale);
    rows.sort((a, b) => coll.compare(key(a), key(b)) * dir || (a.t < b.t ? 1 : a.t > b.t ? -1 : 0));
  } else {
    rows.sort((a, b) => (a.t < b.t ? -1 : a.t > b.t ? 1 : 0) * dir);
  }
  return rows;
}
const logWhen = (e) => `${dayLabel(shown(e.t).slice(0, 10))} · ${fmtTimeOfDay(shown(e.t))}`;
const logCells = (e) => [logWhen(e), logText(e), logDetail(e)];

// The recording covering a log entry's moment, and how far into it, or null.
const recSec = (s) => Date.parse(s.replace(' ', 'T') + 'Z') / 1000;
function logRecording(e) {
  if (!health.recIdx || health.recIdx.n !== state.recordings.length) {
    const list = state.recordings.map((r) => [recSec(r.start), r]).sort((a, b) => a[0] - b[0]);
    health.recIdx = { n: state.recordings.length, list };
  }
  const list = health.recIdx.list, t0 = recSec(e.t);
  let lo = 0, hi = list.length - 1, at = -1;
  while (lo <= hi) { const mid = (lo + hi) >> 1; if (list[mid][0] <= t0) { at = mid; lo = mid + 1; } else hi = mid - 1; }
  if (at < 0) return null;
  const [s, r] = list[at], info = state.info[r.id];
  if (info && !info.available) return null; // overwritten
  const off = t0 - s;
  return off <= recLength(r) + 1 ? { r, off } : null;
}

// The column filters' choices: what's in the log, with how many of each.
function fillLogFilters() {
  const all = health.data ? health.data.log : [];
  const fill = (sel, items, anyKey, cur) => {
    sel.textContent = '';
    const any = document.createElement('option'); any.value = ''; any.textContent = t(anyKey); sel.append(any);
    for (const [v, label, n] of items) {
      const o = document.createElement('option'); o.value = v; o.textContent = `${label} (${I18N.number(n)})`; sel.append(o);
    }
    sel.value = items.some((x) => x[0] === cur) ? cur : '';
    return sel.value;
  };
  const coll = new Intl.Collator(I18N.locale);
  const ev = new Map(), det = new Map();
  for (const e of all) {
    const k = String(e.msg); ev.set(k, [k, logText(e), (ev.get(k) || [0, 0, 0])[2] + 1]);
    const d = logDetail(e); if (d) det.set(d, [d, d, (det.get(d) || [0, 0, 0])[2] + 1]);
  }
  health.fEvent = fill($('healthFEvent'), [...ev.values()].sort((a, b) => coll.compare(a[1], b[1])), 'health.anyEvent', health.fEvent);
  health.fDetail = fill($('healthFDetail'), [...det.values()].sort((a, b) => coll.compare(a[1], b[1])), 'health.anyDetail', health.fDetail);
}

function renderHealth() {
  const h = health.data;
  const probs = healthProblems();
  const box = $('healthProblems'); box.textContent = '';
  $('healthSub').textContent = h && h.reports && h.reports.reports
    ? t('health.sub', { from: dayLabel(shown(h.reports.from).slice(0, 10)), to: dayLabel(shown(h.reports.to).slice(0, 10)) })
    : h && h.status && !h.status.done ? t('health.reading', { pct: h.status.percent }) : t('health.subLog');
  const gone = dismissed();
  const open = probs.filter((p) => !gone.has(p.id)), hidden = probs.filter((p) => gone.has(p.id));
  if (!open.length) { const p = document.createElement('p'); p.className = 'small muted'; p.textContent = t(probs.length ? 'health.noOpen' : 'health.noProblems'); box.append(p); }
  const card = (p, isGone) => {
    const c = document.createElement('div'); c.className = 'health-card ' + p.level + (isGone ? ' gone' : '');
    const h3 = document.createElement('div'); h3.className = 'hc-title';
    const name = document.createElement('span'); name.textContent = p.title;
    const b = document.createElement('button'); b.className = 'ghost small hc-dismiss';
    b.textContent = t(isGone ? 'health.restore' : 'health.dismiss');
    b.onclick = () => setDismissed(p.id, !isGone);
    h3.append(name, b);
    const tx = document.createElement('div'); tx.className = 'hc-text small'; tx.textContent = p.text;
    c.append(h3, tx); box.append(c);
  };
  for (const p of open) card(p, false);
  if (hidden.length) {
    const more = document.createElement('button'); more.className = 'linkish small hc-more';
    more.textContent = health.showDismissed ? t('health.hideDismissed') : t('health.showDismissed', { n: hidden.length });
    more.onclick = () => { health.showDismissed = !health.showDismissed; renderHealth(); };
    box.append(more);
    if (health.showDismissed) for (const p of hidden) card(p, true);
  }
  const facts = $('healthFacts'); facts.textContent = '';
  for (const [k, v] of healthFacts()) {
    const f = document.createElement('div'); f.className = 'health-fact';
    const a = document.createElement('div'); a.className = 'small muted'; a.textContent = k;
    const b = document.createElement('div'); b.textContent = v;
    f.append(a, b); facts.append(f);
  }
  for (const b of document.querySelectorAll('#healthFilters button')) {
    const on = b.dataset.f === health.filter;
    b.classList.toggle('on', on); b.setAttribute('aria-pressed', String(on));
  }
  fillLogFilters();
  for (const th of document.querySelectorAll('.health-table thead th')) {
    const b = th.querySelector('.th-sort');
    if (!b) continue;
    const on = b.dataset.sort === health.sort.col;
    th.setAttribute('aria-sort', on ? (health.sort.dir > 0 ? 'ascending' : 'descending') : 'none');
  }
  const rows = logShown(), body = $('healthLog'); body.textContent = '';
  for (const e of rows.slice(0, 400)) {
    const tr = document.createElement('tr');
    if (LOG_PROBLEMS.has(e.msg)) tr.className = 'problem';
    for (const v of logCells(e)) {
      const td = document.createElement('td'); td.textContent = v; tr.append(td);
    }
    const td = document.createElement('td'); td.className = 'td-play';
    const at = logRecording(e);
    if (at) {
      const b = document.createElement('button'); b.type = 'button'; b.className = 'ghost icon-mini';
      b.innerHTML = '<svg viewBox="0 0 24 24" width="14" height="14" aria-hidden="true"><path d="M8 5v14l11-7z" fill="currentColor"/></svg>';
      b.title = t('health.play'); b.setAttribute('aria-label', t('health.play'));
      b.onclick = () => { $('healthDialog').close(); selectRecording(at.r, Math.max(0, at.off - 5)); };
      td.append(b);
    }
    tr.append(td);
    body.append(tr);
  }
  if (!rows.length && h && h.log.length) {
    const tr = document.createElement('tr'), td = document.createElement('td');
    td.colSpan = 4; td.className = 'muted small'; td.textContent = t('health.noMatch'); tr.append(td); body.append(tr);
  }
  const all = h ? h.log : [];
  $('healthLogNote').textContent = all.length
    ? t('health.logN', { n: all.length, from: dayLabel(shown(all[all.length - 1].t).slice(0, 10)), to: dayLabel(shown(all[0].t).slice(0, 10)) }) +
      (rows.length !== all.length ? ' ' + t('health.matchN', { n: rows.length }) : '') +
      (rows.length > 400 ? ' ' + t('health.logShown', { n: 400 }) : '')
    : t('health.logNone');
  $('healthExport').disabled = !rows.length;
}

$('healthBtn').onclick = async () => {
  $('healthDialog').showModal();
  renderHealth();
  refreshHealth();
};
for (const b of document.querySelectorAll('#healthFilters button')) b.onclick = () => { health.filter = b.dataset.f; renderHealth(); };
for (const b of document.querySelectorAll('.health-table .th-sort')) {
  b.onclick = () => {
    const col = b.dataset.sort;
    health.sort = health.sort.col === col ? { col, dir: -health.sort.dir } : { col, dir: col === 'time' ? -1 : 1 };
    renderHealth();
  };
}
$('healthFEvent').onchange = () => { health.fEvent = $('healthFEvent').value; renderHealth(); };
$('healthFDetail').onchange = () => { health.fDetail = $('healthFDetail').value; renderHealth(); };
let healthQTimer = 0;
$('healthQ').oninput = () => { clearTimeout(healthQTimer); healthQTimer = setTimeout(() => { health.q = $('healthQ').value; renderHealth(); }, 200); };

// The log as a spreadsheet file: the rows shown (filtered and sorted), all of them.
async function exportLog() {
  const q = (v) => `"${String(v).replace(/"/g, '""')}"`;
  const lines = [[t('health.colTime'), t('health.colEvent'), t('health.colDetail')].map(q).join(',')];
  for (const e of logShown()) lines.push([shown(e.t), logText(e), logDetail(e)].map(q).join(','));
  const text = '\ufeff' + lines.join('\r\n') + '\r\n', name = 'DVR log.csv';
  $('healthExportStatus').textContent = '';
  if (state.native) {
    try {
      const r = await postJSON('/api/native/savetext', { name, text });
      $('healthExportStatus').textContent = r.cancelled ? '' : t('exp.saved', { what: r.saved[0].split(/[\\/]/).pop() });
    } catch (e) { $('healthExportStatus').textContent = e.message; }
    return;
  }
  const a = document.createElement('a');
  a.href = URL.createObjectURL(new Blob([text], { type: 'text/csv' })); a.download = name;
  document.body.append(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 10000);
}
$('healthExport').onclick = exportLog;
