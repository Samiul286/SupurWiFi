// Dashboard languages. English is the default (source text); Bangla (bn) maps
// exact English keys from ./i18n/bn.js. Both languages use LTR layout.
export const LANGS = [
  { code: 'en', name: 'English', dir: 'ltr', locale: 'en-GB' },
  { code: 'bn', name: 'বাংলা', dir: 'ltr', locale: 'bn-BD' },
];

const KEY = 'bago.lang';
const pick = () => {
  let saved = null;
  try { saved = localStorage.getItem(KEY); } catch { /* storage off */ }
  return LANGS.some((l) => l.code === saved) ? saved : 'en';
};

export const lang = pick();
export const L = LANGS.find((l) => l.code === lang);
let dict = {};
if (lang !== 'en') {
  try { dict = (await import('./i18n/' + lang + '.js')).default; } catch { dict = {}; }
}
document.documentElement.lang = lang;
document.documentElement.dir = L.dir;

function stripDisambig(s) {
  const sep = s.indexOf('::');
  return sep > 0 ? s.slice(0, sep) : s;
}

// T('Text') -> text in the chosen language. Leading/trailing spaces are kept.
export function T(s) {
  if (typeof s !== 'string') return s;
  const hit = dict[s];
  if (hit !== undefined) return hit;
  const core = s.trim();
  if (core !== s) {
    const coreHit = dict[core];
    if (coreHit !== undefined) {
      return s.slice(0, s.indexOf(core)) + coreHit + s.slice(s.indexOf(core) + core.length);
    }
    const clean = stripDisambig(core);
    if (clean !== core) {
      return s.slice(0, s.indexOf(core)) + clean + s.slice(s.indexOf(core) + core.length);
    }
    return s;
  }
  return stripDisambig(s);
}

const plural = new Intl.PluralRules(L.locale);
export function counted(n, one, two, few) {
  n = Number(n);
  return plural.select(n) === 'one' ? T(one) : n + ' ' + T(few);
}

export function setLang(code) {
  if (!LANGS.some((l) => l.code === code)) return;
  try { localStorage.setItem(KEY, code); } catch { /* storage off */ }
  location.reload();
}
