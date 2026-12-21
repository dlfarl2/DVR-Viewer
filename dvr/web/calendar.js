'use strict';
// Calendar view of the recordings: a month grid shaded by how much driving each day had,
// and for the chosen day a 24-hour strip of its drives (click to play from that time) and
// the drives themselves, each opening to its recordings. Drives known only from the DVR's
// tracking reports (their video recorded over, routes.js) join in, marked "route only".
// Days and times are in the clock the viewer shows (Settings › DVR clock).

const cal = { month: '', day: '' };

// Weeks start on Sunday in some regions, Monday in most.
function weekStart() {
  try {
    const loc = new Intl.Locale(navigator.language);
    const wi = loc.getWeekInfo ? loc.getWeekInfo() : loc.weekInfo;
    if (wi && wi.firstDay) return wi.firstDay % 7; // 7 = Sunday -> 0
  } catch {}
  let region = '';
  try { region = new Intl.Locale(navigator.language).maximize().region; } catch {}
  return ['US', 'CA', 'MX', 'BR', 'JP', 'IL', 'PH', 'KR', 'TW', 'HK', 'IN', 'ZA', 'SA', 'AR', 'CO', 'PE', 'PR', 'TH', 'ID'].includes(region) ? 0 : 1;
}

// The Calendar tab (from Search).
function showCalendarTab() {
  document.body.classList.remove('searching');
  $('tabSearch').classList.remove('on'); $('tabSearch').setAttribute('aria-selected', 'false');
  $('searchPane').hidden = true;
  $('viewCal').classList.add('on'); $('viewCal').setAttribute('aria-selected', 'true');
  $('calPane').hidden = false;
  renderCalendar();
}
$('viewCal').onclick = showCalendarTab;

function dayTotals(day) {
  const drives = [...state.drives.values()].filter((d) => d.day === day).sort((a, b) => a.start - b.start);
  const secs = drives.reduce((s, d) => s + driveSecs(d), 0);
  const recs = drives.reduce((s, d) => s + d.recs.length, 0);
  return { drives, secs, recs };
}

function renderCalendar() {
  if ($('calPane').hidden) return;
  const routeOnly = new Set(routeDays().filter((d) => !state.byDay.has(d)));
  const days = [...new Set([...state.byDay.keys(), ...routeOnly])].sort();
  $('calRouteKey').hidden = !routeOnly.size;
  const grid = $('calGrid'); grid.textContent = '';
  if (!days.length) { $('sideInfo').textContent = ''; $('calMonth').textContent = ''; $('calDay').textContent = ''; return; }
  const first = days[0], last = days[days.length - 1];
  if (!days.includes(cal.day)) cal.day = state.current && state.byDay.has(state.current.shownDay) ? state.current.shownDay : [...state.byDay.keys()].sort().pop() || last;
  if (!cal.month || cal.month < first.slice(0, 7) || cal.month > last.slice(0, 7)) cal.month = cal.day.slice(0, 7);
  const span = Math.round((parseTime(last + ' 00:00:00') - parseTime(first + ' 00:00:00')) / 864e5) + 1;
  // "Mar 3 – Jun 15, 2026": a date range written the way the language writes one.
  const d0 = parseTime(first + ' 00:00:00'), d1 = parseTime(last + ' 00:00:00');
  let range;
  try { range = new Intl.DateTimeFormat(dateLocale(), { month: 'short', day: 'numeric', year: 'numeric' }).formatRange(d0, d1); }
  catch { range = `${dayLabel(first)} – ${dayLabel(last)}`; }
  $('sideInfo').textContent = t('cal.covers', { range, n: span });

  const [y, m] = cal.month.split('-').map(Number);
  const loc = dateLocale();
  $('calMonth').textContent = new Date(y, m - 1, 1).toLocaleDateString(loc, { month: 'long', year: 'numeric' });
  $('calPrev').disabled = cal.month <= first.slice(0, 7);
  $('calNext').disabled = cal.month >= last.slice(0, 7);

  // Weekday names, then the days (blank cells before the 1st).
  const ws = weekStart();
  for (let i = 0; i < 7; i++) {
    const h = document.createElement('div'); h.className = 'cal-dn';
    h.textContent = new Date(2023, 0, 1 + ((ws + i) % 7)).toLocaleDateString(loc, { weekday: 'narrow' }); // Jan 1 2023 was a Sunday
    grid.append(h);
  }
  const lead = (new Date(y, m - 1, 1).getDay() - ws + 7) % 7;
  for (let i = 0; i < lead; i++) grid.append(document.createElement('div'));
  const inMonth = days.filter((d) => d.startsWith(cal.month));
  const most = Math.max(1, ...[...state.byDay.keys()].map((d) => dayTotals(d).secs));
  const nDays = new Date(y, m, 0).getDate();
  for (let dd = 1; dd <= nDays; dd++) {
    const day = `${cal.month}-${pad(dd)}`;
    const b = document.createElement('button'); b.type = 'button'; b.className = 'cal-d';
    b.textContent = new Date(y, m - 1, dd).toLocaleDateString(loc, { day: 'numeric' });
    if (!inMonth.includes(day)) { b.classList.add('none'); b.disabled = true; grid.append(b); continue; }
    const tot = dayTotals(day);
    if (routeOnly.has(day)) {
      b.classList.add('route');
      const rd = routeDrivesOn(day);
      b.title = [dayLabel(day), t('route.dayN', { n: rd.length })].join(t('p.dot'));
    } else {
      b.classList.add('l' + Math.max(1, Math.ceil((5 * tot.secs) / most)));
      b.title = daySummary(day, tot);
    }
    if (day === cal.day) b.classList.add('sel');
    b.onclick = () => { cal.day = day; renderCalendar(); revealDay(); };
    grid.append(b);
  }
  renderCalDay();
}

// On a phone the day's drives can be below the fold of a tall calendar: scroll them into view.
function revealDay() {
  if (!isPhoneApp()) return;
  const top = $('calDay').getBoundingClientRect().top;
  if (top > window.innerHeight * 0.6) window.scrollBy({ top: top - 72, behavior: 'smooth' });
}

function daySummary(day, tot) {
  const d = tot.drives;
  return [dayLabel(day), fmtLong(tot.secs), t('list.recsN', { n: tot.recs }),
    d.length ? `${hhmm(d[0].start)} – ${hhmm(driveEnd(d[d.length - 1]))}` : ''].filter(Boolean).join(t('p.dot'));
}

function renderCalDay() {
  const box = $('calDay'); box.textContent = '';
  const day = cal.day, tot = dayTotals(day);
  const head = document.createElement('div'); head.className = 'cal-dayhead';
  const h = document.createElement('label'); h.className = 'cal-dayname';
  // In Select mode, a box selects the whole day.
  const dbox = document.createElement('input'); dbox.type = 'checkbox'; dbox.className = 'selbox cal-daysel'; dbox.title = t('list.selectDay');
  dbox.onchange = () => selectDay(tot.drives.flatMap((d) => d.recs), dbox.checked);
  const name = document.createElement('span');
  name.textContent = parseTime(day + ' 00:00:00').toLocaleDateString(dateLocale(), { weekday: 'long', month: 'long', day: 'numeric' });
  h.append(dbox, name);
  const rds = routeDrivesOn(day);
  const s = document.createElement('span'); s.className = 'muted small';
  s.textContent = tot.drives.length || !rds.length
    ? [t('list.drivesN', { n: tot.drives.length }), fmtLong(tot.secs)].join(t('p.dot'))
    : [t('route.onlyDay'), t('list.drivesN', { n: rds.length }), fmtLong(rds.reduce((a, d) => a + d.end - d.start, 0))].join(t('p.dot'));
  head.append(h, s); box.append(head);

  // 24-hour strip: a block per drive; clicking plays from that moment.
  const dayStart = secOf(day + ' 00:00:00');
  const strip = document.createElement('div'); strip.className = 'cal-strip';
  for (const d of tot.drives) {
    const a = Math.max(0, d.start - dayStart), z = Math.min(86400, driveEnd(d) - dayStart);
    const blk = document.createElement('div'); blk.className = 'cal-blk'; blk.dataset.drive = d.id;
    blk.style.left = `${(a / 86400) * 100}%`;
    blk.style.width = `max(3px, ${((z - a) / 86400) * 100}%)`;
    blk.title = `${driveRange(d)} · ${fmtLong(driveSecs(d))}`;
    if (state.current && d.recs.includes(state.current)) blk.classList.add('on');
    blk.onclick = (e) => {
      const r0 = blk.getBoundingClientRect();
      playAt(d, d.start + ((e.clientX - r0.left) / r0.width) * driveSecs(d));
    };
    strip.append(blk);
  }
  for (const d of rds) {
    const a = Math.max(0, d.start - dayStart), z = Math.min(86400, d.end - dayStart);
    const blk = document.createElement('div'); blk.className = 'cal-blk route';
    blk.style.left = `${(a / 86400) * 100}%`;
    blk.style.width = `max(3px, ${((z - a) / 86400) * 100}%)`;
    blk.title = `${hhmm(d.start)} – ${hhmm(d.end)} · ${t('route.onlyShort')}`;
    if (routes.view && routes.view.d.raw === d.raw) blk.classList.add('on');
    blk.onclick = (e) => { const r0 = blk.getBoundingClientRect(); showRoute(d, ((e.clientX - r0.left) / r0.width) * (d.end - d.start)); };
    strip.append(blk);
  }
  box.append(strip);
  const ticks = document.createElement('div'); ticks.className = 'cal-ticks';
  for (const hr of [0, 6, 12, 18, 24]) {
    const tk = document.createElement('span');
    tk.textContent = new Date(2023, 0, 1, hr % 24).toLocaleTimeString(dateLocale(), { hour: 'numeric' });
    tk.style.left = `${(hr / 24) * 100}%`;
    if (hr === 0) tk.classList.add('first');
    if (hr === 24) tk.classList.add('last');
    ticks.append(tk);
  }
  box.append(ticks);
  const list = document.createElement('div'); list.className = 'cal-drives';
  const items = [...tot.drives.map((d) => [d.start, makeDrive(d, true)]), ...rds.map((d) => [d.start, makeRouteDrive(d)])];
  items.sort((a, b) => a[0] - b[0]).forEach(([, el]) => list.append(el));
  if (!items.length) { const p = document.createElement('p'); p.className = 'muted small'; p.textContent = t('cal.none'); list.append(p); }
  box.append(list);
  if (state.current && state.current.shownDay === day) markPlaying(state.current, false);
  renderSelection();
}

// Play a drive from a moment in it: the recording covering that moment, from that offset.
function playAt(d, sec) {
  let i = 0;
  d.recs.forEach((x, j) => { if (secOf(x.shown) <= sec) i = j; });
  const r = d.recs[i];
  // If that recording has no video, the next one in the drive that has.
  playFirstWithVideo(d.recs.slice(i), Math.max(0, Math.min(sec - secOf(r.shown), recLength(r) - 1)));
}

$('calPrev').onclick = () => { const [y, m] = cal.month.split('-').map(Number); const d = new Date(y, m - 2, 1); cal.month = `${d.getFullYear()}-${pad(d.getMonth() + 1)}`; renderCalendar(); };
$('calNext').onclick = () => { const [y, m] = cal.month.split('-').map(Number); const d = new Date(y, m, 1); cal.month = `${d.getFullYear()}-${pad(d.getMonth() + 1)}`; renderCalendar(); };

// The recording now playing: its day is shown and its drive marked.
function calendarPlaying(r) {
  if (cal.day !== r.shownDay) { cal.day = r.shownDay; cal.month = r.shownDay.slice(0, 7); renderCalendar(); return; }
  document.querySelectorAll('.cal-blk').forEach((b) => b.classList.toggle('on', state.drives.get(Number(b.dataset.drive))?.recs.includes(r)));
}

