// Checks the translation files against English: the same messages, the same {names} filled
// in, the same markup, plural forms where English has them. Run: node dev/check-i18n.js
'use strict';
const fs = require('fs'), path = require('path'), vm = require('vm');
const dir = path.join(__dirname, '..', 'dvr', 'web', 'i18n');
const ctx = { I18N: { messages: {} } };
vm.createContext(ctx);
const langs = fs.readdirSync(dir).filter((f) => f.endsWith('.js') && f !== 'i18n.js').map((f) => f.slice(0, -3));
for (const l of langs) vm.runInContext(fs.readFileSync(path.join(dir, l + '.js'), 'utf8'), ctx, { filename: l + '.js' });
const M = ctx.I18N.messages, en = M.en;
let bad = 0;
const fail = (msg) => { bad++; console.log(msg); };
const forms = (v) => (typeof v === 'object' ? Object.values(v) : [v]);
const vars = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join(',');
const tags = (s) => [...s.matchAll(/<\/?\w+/g)].map((m) => m[0]).join('');
for (const l of langs) {
  if (l === 'en') continue;
  const m = M[l];
  if (!m) { fail(`${l}: file doesn't fill in I18N.messages['${l}']`); continue; }
  for (const k of Object.keys(en)) {
    if (!(k in m)) { fail(`${l}: missing ${k}`); continue; }
    const want = vars(forms(en[k]).join(' ')).split(',').filter(Boolean);
    for (const f of forms(m[k])) {
      if (typeof f !== 'string' || !f.length && !k.startsWith('p.')) fail(`${l}: ${k} is empty`); // joining marks may be empty
      const got = vars(f).split(',').filter(Boolean);
      for (const v of got) if (!want.includes(v)) fail(`${l}: ${k} has {${v}}, which English doesn't`);
      // Every name English fills in must appear (plural forms may leave out {n}).
      for (const v of want) if (!got.includes(v) && !(v === 'n' && typeof m[k] === 'object')) fail(`${l}: ${k} lacks {${v}}`);
      if (tags(f) !== tags(forms(en[k])[0])) fail(`${l}: ${k} markup differs from English`);
    }
    if (typeof en[k] === 'object' && typeof m[k] !== 'object' && !['zh-Hans', 'zh-Hant', 'ja'].includes(l)) fail(`${l}: ${k} needs plural forms`);
    // Every plural form the language uses for whole numbers (Russian: one, few, many).
    if (typeof m[k] === 'object') {
      const pr = new Intl.PluralRules(l), need = new Set(['other']);
      for (let n = 0; n <= 200; n++) need.add(pr.select(n));
      for (const c of need) if (!(c in m[k])) fail(`${l}: ${k} lacks the "${c}" plural form`);
    }
  }
  for (const k of Object.keys(m)) if (!(k in en)) fail(`${l}: ${k} isn't an English message`);
}
// Every Chinese or Japanese character of a translation is in the font that comes with the
// app (dev/make-cjk-fonts.py; run it again after changing these translations).
const cover = {};
try {
  for (const line of fs.readFileSync(path.join(dir, 'fonts', 'coverage.txt'), 'utf8').split('\n')) {
    const [name, chars] = line.split(' ');
    if (name) cover[name] = new Set([...(chars || '')]);
  }
} catch { fail('fonts/coverage.txt is missing: run dev/make-cjk-fonts.py'); }
for (const [l, name] of [['zh-Hans', 'sc'], ['zh-Hant', 'tc'], ['ja', 'jp']]) {
  const text = Object.values(M[l] || {}).flatMap(forms).join('');
  const missing = [...new Set([...text].filter((c) => /[\u3000-\u30ff\u3400-\u4dbf\u4e00-\u9fff\uff00-\uffef]/.test(c) && !(cover[name] && cover[name].has(c))))];
  if (missing.length) fail(`${l}: not in the bundled font: ${missing.join('')} (run dev/make-cjk-fonts.py)`);
}
// Every key used in the page and its code exists in English.
const web = path.join(dir, '..');
const html = fs.readFileSync(path.join(web, 'index.html'), 'utf8'), js = fs.readFileSync(path.join(web, 'app.js'), 'utf8');
const used = new Set([...html.matchAll(/data-i18n(?:-[\w-]+)?="([^"]+)"/g)].map((m) => m[1]));
for (const m of js.matchAll(/\bt\(\s*'([a-zA-Z]+\.[\w.]+)'/g)) used.add(m[1]);
for (const k of used) if (!(k in en)) fail(`en: ${k} is used but not defined`);
console.log(bad ? `${bad} problem(s)` : `OK: ${langs.length} languages, ${Object.keys(en).length} messages each`);
process.exit(bad ? 1 : 0);
