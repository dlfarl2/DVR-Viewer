'use strict';
// Translations. Each language file (i18n/<code>.js) adds its messages to I18N.messages.
// The language follows the device (navigator.languages) unless one is chosen in Settings.
// t('key', {name: value}) looks a message up in the chosen language, then English; a
// message can be {one, other, …} for plurals (chosen by Intl.PluralRules with vars.n).
// In the HTML, data-i18n="key" sets an element's text, data-i18n-html its markup (for
// messages with <b> etc.), and data-i18n-title / -placeholder / -aria-label attributes.
const I18N = (() => {
  const LANGS = {
    en: { name: 'English', english: 'English', locale: 'en' },
    es: { name: 'Español', english: 'Spanish', locale: 'es' },
    fr: { name: 'Français', english: 'French', locale: 'fr' },
    de: { name: 'Deutsch', english: 'German', locale: 'de' },
    'pt-BR': { name: 'Português (Brasil)', english: 'Portuguese (Brazil)', locale: 'pt-BR' },
    ru: { name: 'Русский', english: 'Russian', locale: 'ru' },
    'zh-Hans': { name: '简体中文', english: 'Chinese (Simplified)', locale: 'zh-CN', cjk: 'sc', sample: '设置录像' },
    'zh-Hant': { name: '繁體中文', english: 'Chinese (Traditional)', locale: 'zh-TW', cjk: 'tc', sample: '設定錄影' },
    ja: { name: '日本語', english: 'Japanese', locale: 'ja', cjk: 'jp', sample: '設定録画' },
  };
  const messages = {};
  let lang = 'en';

  // The best of LANGS for a list of language tags such as ['zh-TW', 'en-US'].
  function match(tags) {
    for (const tag of tags || []) {
      const t = String(tag).toLowerCase();
      if (t.startsWith('zh')) return /hant|-tw|-hk|-mo/.test(t) ? 'zh-Hant' : 'zh-Hans';
      if (t.startsWith('pt')) return 'pt-BR';
      const base = t.split('-')[0];
      if (LANGS[base]) return base;
    }
    return 'en';
  }
  const stored = () => { try { return localStorage.getItem('lang') || 'auto'; } catch { return 'auto'; } };
  const deviceLang = () => match(navigator.languages && navigator.languages.length ? navigator.languages : [navigator.language]);

  // Whether this device can draw a language's characters, with the fonts that come with
  // the app or its own. A character it has no glyph for is drawn like an unassigned one.
  function canDraw(code) {
    const L = LANGS[code];
    if (!L || !L.cjk) return true;
    try {
      const c = document.createElement('canvas'); c.width = 120; c.height = 40;
      const g = c.getContext('2d');
      const draw = (s, font) => { g.clearRect(0, 0, 120, 40); g.font = font; g.fillText(s, 2, 30); return g.getImageData(0, 0, 120, 40).data.join(','); };
      const font = `24px "DVR CJK ${L.cjk.toUpperCase()}", sans-serif`;
      const missing = draw('￿￿￿￿', font);
      return draw(L.sample, font) !== missing;
    } catch { return true; }
  }

  function choose() {
    const s = stored();
    let want = s !== 'auto' && LANGS[s] ? s : deviceLang();
    // A language this device can't show falls back to English (see check() below).
    let failed = '';
    try { failed = sessionStorage.getItem('langNoFont') || ''; } catch {}
    if (failed === want) want = 'en';
    lang = want;
    document.documentElement.lang = want;
    document.documentElement.dataset.lang = want;
  }

  // After the bundled font has had its chance to load: if the characters still can't be
  // drawn, show English instead (remembered for this session) and say so in Settings.
  async function check() {
    const L = LANGS[lang];
    if (!L.cjk) return;
    try { await document.fonts.load(`16px "DVR CJK ${L.cjk.toUpperCase()}"`, L.sample); } catch {}
    if (canDraw(lang)) return;
    try { sessionStorage.setItem('langNoFont', lang); } catch {}
    location.reload();
  }

  function plural(n) {
    try { return new Intl.PluralRules(LANGS[lang].locale).select(n); } catch { return n === 1 ? 'one' : 'other'; }
  }
  function lookup(key) {
    const m = messages[lang] && messages[lang][key];
    return m !== undefined ? m : messages.en && messages.en[key];
  }
  function t(key, vars) {
    let m = lookup(key);
    if (m === undefined) { console.warn('i18n: no message', key); return key; }
    if (typeof m === 'object') m = m[plural(vars ? vars.n : 0)] ?? m.other;
    if (!vars) return m;
    return m.replace(/\{(\w+)\}/g, (all, k) => (k in vars ? String(vars[k]) : all));
  }
  function apply(root = document) {
    for (const el of root.querySelectorAll('[data-i18n]')) el.textContent = t(el.dataset.i18n);
    for (const el of root.querySelectorAll('[data-i18n-html]')) el.innerHTML = t(el.dataset.i18nHtml);
    for (const a of ['title', 'placeholder', 'aria-label', 'data-tip']) {
      const d = 'data-i18n-' + a;
      for (const el of root.querySelectorAll(`[${d}]`)) el.setAttribute(a, t(el.getAttribute(d)));
    }
  }
  const locale = () => LANGS[lang].locale;
  // "1, 2 and 3" in the language's own way.
  function list(items) {
    try { return new Intl.ListFormat(locale(), { style: 'long', type: 'conjunction' }).format(items.map(String)); } catch { return items.join(', '); }
  }
  function number(n, digits = 0) {
    try { return new Intl.NumberFormat(locale(), { maximumFractionDigits: digits, minimumFractionDigits: digits }).format(n); } catch { return n.toFixed(digits); }
  }

  choose();
  return {
    LANGS, messages, t, apply, list, number, check, canDraw, deviceLang,
    get lang() { return lang; },
    get locale() { return locale(); },
    get chosen() { return stored(); },
    get noFont() { try { return sessionStorage.getItem('langNoFont') || ''; } catch { return ''; } },
    set(code) {
      try {
        if (code === 'auto') localStorage.removeItem('lang'); else localStorage.setItem('lang', code);
        sessionStorage.removeItem('langNoFont');
      } catch {}
    },
  };
})();
const t = I18N.t;
