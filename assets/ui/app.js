// bago local dashboard — mobile-first, light theme, plain pages (no pop-up sheets).
// Vanilla JS, no build step. Text only via textContent; no inline style attributes (CSP style-src 'self'):
// the few per-element values (bar widths, card background, code colour) go through the CSSOM.
import { T, L, lang, LANGS, setLang, counted } from './i18n.js';
import { fas, loadConfig, loadSession, signIn, requestPasswordReset, parseRecoveryInput, resetPassword, loadNetworks, chooseNetwork, fasCall, probeLocal, goLocal } from './fas.js';

const API = '/admin/api/v1';
let csrf = '';
let me = null;
let entity = {};
const cache = { vouchers: {}, sessions: {}, issued: null };

// ---------- DOM ----------
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const k of kids.flat(3)) if (k !== null && k !== undefined && k !== false) el.append(k instanceof Node ? k : String(k));
  return el;
}
const SVGNS = 'http://www.w3.org/2000/svg';
const ICONS = {
  home: 'M3 11l9-8 9 8M5 9.5V20h5v-6h4v6h5V9.5',
  card: 'M3 6h18v12H3zM3 10h18M7 15h4',
  users: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M13 7a4 4 0 1 0-8 0 4 4 0 0 0 8 0M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75',
  wifi: 'M2 8.5a15 15 0 0 1 20 0M5 12a10 10 0 0 1 14 0M8.5 15.5a5 5 0 0 1 7 0M12 19h.01',
  more: 'M4 6h16M4 12h16M4 18h16',
  chev: 'M9 6l6 6-6 6',
  plus: 'M12 5v14M5 12h14',
  minus: 'M5 12h14',
  print: 'M7 9V3h10v6M7 17H4v-7h16v7h-3M7 14h10v7H7z',
  check: 'M5 12.5l4.5 4.5L19 7',
  search: 'M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14M20 20l-4-4',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
  box: 'M3 7l9-4 9 4-9 4zM3 7v10l9 4 9-4V7M12 11v10',
  ban: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M5.6 5.6l12.8 12.8',
  cpu: 'M7 7h10v10H7zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4',
  shield: 'M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6z',
  key: 'M14 10a4 4 0 1 0-1.2 2.8L20 20M17 17l2-2',
  out: 'M15 4h4v16h-4M10 8l-4 4 4 4M6 12h10',
  image: 'M3 5h18v14H3zM3 16l5-5 4 4 3-3 6 6M15.5 9.5h.01',
  sync: 'M20 11a8 8 0 0 0-14.6-4.5M4 4v3h3M4 13a8 8 0 0 0 14.6 4.5M20 20v-3h-3',
  edit: 'M4 20h4L19 9l-4-4L4 16zM13.5 6.5l4 4',
  trash: 'M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6',
  x: 'M6 6l12 12M18 6 6 18',
  stop: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M9 9h6v6H9z',
  phone: 'M8 3h8v18H8zM11 18h2',
  tablet: 'M5 3h14v18H5zM11 17.5h2',
  pc: 'M3 4h18v12H3zM12 16v4M8 20h8',
  laptop: 'M5 5h14v10H5zM3 18.5h18',
  tv: 'M2.5 6h19v12h-19zM8 2.5 12 6l4-3.5M9 21h6',
  other: 'M3 13h18v7H3zM7 16.5h.01M11 16.5h.01M8.5 9.6a5 5 0 0 1 7 0M5.9 7a8.6 8.6 0 0 1 12.2 0',
  down: 'M12 4v12M7 11l5 5 5-5M5 20h14',
  coin: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18M9.5 9.5a2.5 2 0 0 1 5 0c0 2.5-5 2-5 5a2.5 2 0 0 0 5 0M12 6v1.5M12 16.5V18',
  bolt: 'M13 3 5 13h6l-1 8 8-10h-6z',
  alert: 'M12 3 2 20h20zM12 10v4M12 17h.01',
  clock: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18M12 7v5l3 2',
  up: 'M12 20V8M7 13l5-5 5 5M5 4h14',
  chart: 'M4 20h16M7 16v-5M12 16V5M17 16v-8',
  gear: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z',
  user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8M4.5 20.5a7.5 7.5 0 0 1 15 0',
  lock: 'M5 11h14a2 2 0 0 1 2 2v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-6a2 2 0 0 1 2-2zM8 11V7a4 4 0 0 1 8 0v4',
  eye: 'M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6',
  eyeOff: 'M17.9 17.9A10.1 10.1 0 0 1 12 19c-6.5 0-10-7-10-7a18.5 18.5 0 0 1 4.1-5.1M9.9 5.2A9.9 9.9 0 0 1 12 5c6.5 0 10 7 10 7a18.5 18.5 0 0 1-2.2 3.2M14.1 14.1a3 3 0 1 1-4.2-4.2M3 3l18 18',
  arrowR: 'M5 12h14M13 6l6 6-6 6',
};
function icon(name, size = 22) {
  const s = document.createElementNS(SVGNS, 'svg');
  for (const [k, v] of Object.entries({ viewBox: '0 0 24 24', width: size, height: size, fill: 'none', stroke: 'currentColor', 'stroke-width': '1.9', 'stroke-linecap': 'round', 'stroke-linejoin': 'round', 'aria-hidden': 'true' })) s.setAttribute(k, v);
  const p = document.createElementNS(SVGNS, 'path'); p.setAttribute('d', ICONS[name]); s.append(p);
  return s;
}

// ---------- remembered choices (this browser) ----------
const mem = {
  get(k, def) { try { const v = JSON.parse(localStorage.getItem('bago.' + k)); return v === null ? { ...def } : { ...def, ...v }; } catch { return { ...def }; } },
  set(k, v) { try { localStorage.setItem('bago.' + k, JSON.stringify(v)); } catch { /* full or disabled */ } },
  raw(k) { try { return localStorage.getItem('bago.' + k); } catch { return null; } },
  put(k, v) { try { if (v) localStorage.setItem('bago.' + k, v); else localStorage.removeItem('bago.' + k); return true; } catch { return false; } },
};

// ---------- API ----------
// One data layer, two adapters: the router's own API (Local) or the cloud (FAS, fas.js). Same paths, same answers.
async function call(method, path, body) {
  if (fas.on) return cloudCall(method, path, body);
  const opt = { method, headers: {}, credentials: 'same-origin' };
  if (method !== 'GET' && method !== 'HEAD') {
    opt.headers['X-CSRF-Token'] = csrf;
    opt.headers['Content-Type'] = 'application/json';
  }
  if (body !== undefined) opt.body = JSON.stringify(body);
  let r;
  try { r = await fetch(API + path, opt); } catch { offline(true); throw new Error('network_down'); }
  offline(false);
  const data = await r.json().catch(() => ({}));
  if (r.status === 401 && path !== '/auth/login') { showLogin(); throw new Error('login_required'); }
  if (!r.ok) throw new Error((data.error && data.error.code) || ('http_' + r.status));
  return data;
}
async function cloudCall(method, path, body) {
  let r;
  try { r = await fasCall(method, path, body); } catch (e) {
    if (e.message === 'cloud_down') { offline(true); throw new Error('cloud_down'); }
    offline(false);
    if (e.message === 'login_required' && path !== '/auth/logout') showLogin();
    if (e.message === 'network_required') { showNetworks(); throw new Error('login_required'); }
    throw e;
  }
  offline(false);
  if (path === '/auth/me' && r && r.csrf_token && fas.isLocalFAS) csrf = r.csrf_token;
  if (path === '/system/status' && r && r.router && fas.network) fas.network.router = r.router; // keeps the FAS note current
  return r;
}
// Router reachability bar: shown while requests fail, hidden on the next answer.
function offline(on) {
  const bar = document.getElementById('netbar');
  if (bar && on) bar.textContent = fas.on ? T('No connection to the cloud right now — we\'ll keep retrying') : T('No connection to the router right now — we\'ll keep retrying');
  if (bar && bar.hidden === on) { bar.hidden = !on; document.body.classList.toggle('is-offline', on); }
}
window.addEventListener('offline', () => offline(true));
window.addEventListener('online', () => { offline(false); if (me) render(); });
const ERR = {
  network_down: T('Can\'t reach the router. Make sure you\'re on the router\'s network and try again'),
  invalid_credentials: T('Wrong username or password'), rate_limited: T('Too many attempts. Wait a bit and try again'), already_exists: T('This name is already taken'),
  invalid_input: T('Some details aren\'t right, please check them'), invalid_password: T('The password must be at least 8 characters'), not_found: T('Not found'),
  invalid_username: T('Username: lowercase English letters and digits, at least 3 characters'), invalid_mac: T('The device address (MAC) isn\'t valid'), 'role_required:owner': T('Needs owner permission'),
  'role_required:operator': T('Needs operator permission'), not_configured: T('The router isn\'t ready yet'),
  cloud_unreachable: T('No connection to the cloud right now, so the change wasn\'t made. Customers keep working normally; try again when the internet is back'),
  primary_device_required: T('This is the primary device. Make another device primary first, then remove it'),
  cloud_refused: T('The cloud refused the change; nothing was changed'), device_not_found: T('The device isn\'t in the cloud'), voucher_not_found: T('The card isn\'t in the cloud'),
  invalid_package_name: T('The package name must be at least 4 characters'),
  customer_not_found: T('The subscriber isn\'t in the cloud'), package_not_found: T('The package isn\'t in the cloud'),
  cloud_down: T('No connection to the cloud right now. Check the internet and try again'), fas_unsupported: T('This can only be done on the router itself (local mode)'),
  no_router: T('This network has no router registered in the cloud yet'), not_a_member: T('This account has no access to this network'),
  same_password: T('That\'s the same as the old password'), session_not_found: T('This session has already ended'), batch_not_found: T('The batch isn\'t in the cloud'),
  invalid_otp: T('Invalid or expired recovery link or code'), password_mismatch: T('Passwords don\'t match'),
  cannot_remove_last_admin_mac: T('You can\'t remove the last admin device'),
  cannot_remove_current_device: T('You can\'t remove the device you\'re using right now'),
};
const msg = (e) => ERR[e.message] || e.message;
function toast(text) {
  let t = document.querySelector('.toast');
  if (!t) { t = h('div', { class: 'toast', role: 'status' }); document.body.append(t); }
  t.textContent = text; t.classList.add('on');
  clearTimeout(t._h); t._h = setTimeout(() => t.classList.remove('on'), 2600);
}
const go = (hash) => { if (location.hash === '#' + hash) render(); else location.hash = hash; };
// Run a change; on success show a note and go to `next` (or re-render this page).
async function act(fn, ok = T('Saved'), next) {
  try { const r = await fn(); toast(ok); if (next) go(next); else await render(); return r || true; } catch (e) { if (e.message !== 'login_required') toast(msg(e)); return null; }
}

// ---------- natural wording ----------
const GB = 1024 ** 3, MB = 1024 ** 2;
const trim = (x) => String(+Number(x).toFixed(1));
function size(n) {
  n = Number(n || 0);
  if (n >= GB) return trim(n / GB) + T(' GB');
  if (n >= MB) return Math.round(n / MB) + T(' MB');
  if (n >= 1024) return Math.round(n / 1024) + T(' KB');
  return n ? n + T(' bytes') : '0';
}
const speed = (bps) => trim(Number(bps) / 1e6) + ' ' + T('Mbps');
const liveSpeed = (bps) => {
  const n = Math.max(0, Number(bps || 0));
  if (n >= 1e6) return trim(n / 1e6) + ' ' + T('Mbps');
  if (n >= 1e3) return Math.round(n / 1e3) + ' Kbps';
  return n > 0 ? Math.round(n) + ' bps' : '0 Kbps';
};
let onlineTimer = null;
function scheduleOnlineRefresh() {
  clearTimeout(onlineTimer);
  const hash = location.hash || '';
  if (hash === '#online' || hash.startsWith('#online/')) {
    onlineTimer = setTimeout(() => {
      if (!document.hidden && ((location.hash || '') === '#online' || (location.hash || '').startsWith('#online/'))) {
        render();
      } else {
        scheduleOnlineRefresh();
      }
    }, 3000);
  }
}
const cur = () => ({ BDT: T('BDT'), EGP: T('EGP'), SAR: T('SAR'), USD: T('USD') })[entity.currency] || entity.currency || '';
const money = (m) => (Number(m || 0) ? trim(Number(m) / 100) + ' ' + cur() : T('Free'));
// Amounts in the finance views: zero is 0, not «free».
const amt = (m) => trim(Number(m || 0) / 100) + ' ' + cur();
const cards = (n) => counted(n, T('1 card'), T('2 cards'), T('cards::2'), T('cards'));
const days = (n) => counted(n, T('1 day'), T('2 days'), T('days'), T('1 day'));
const hours = (n) => counted(n, T('1 hour'), T('2 hours'), T('hours'), T('1 hour'));
const digits = (n) => n + ' ' + (n <= 10 ? T('digits::2') : T('digits'));
const devices = (n) => counted(n, T('1 device'), T('2 devices'), T('devices::2'), T('devices'));
function dur(sec) { sec = Number(sec); if (sec >= 86400 && sec % 86400 === 0) return days(sec / 86400); return sec >= 3600 ? hours(trim(sec / 3600)) : counted(Math.round(sec / 60), T('1 minute'), T('2 minutes'), T('minutes'), T('1 minute')); }
function when(t) {
  if (!t || String(t).startsWith('0001')) return '—';
  return new Date(t).toLocaleString(L.locale, { day: 'numeric', month: 'long', hour: 'numeric', minute: '2-digit' });
}
const date = (t) => (!t || String(t).startsWith('0001') ? '—' : new Date(t).toLocaleDateString(L.locale, { day: 'numeric', month: 'long', year: 'numeric' }));
function ago(t) {
  const m = Math.round((Date.now() - new Date(t)) / 60000);
  const since = (x) => T('{x} ago').replace('{x}', x);
  if (m < 1) return T('just now'); if (m < 60) return since(counted(m, T('1 minute'), T('2 minutes'), T('minutes'), T('1 minute')));
  const hr = Math.round(m / 60); return hr < 24 ? since(hours(hr)) : since(days(Math.round(hr / 24)));
}
const group = (code, n = 4) => String(code).replace(new RegExp(`(.{${n}})(?=.)`, 'g'), '$1 ');
const STATE = { active: [T('Active'), 'ok'], unused: [T('New::3'), 'brand'], ready: [T('Ready'), 'brand'], paused: [T('Paused'), 'warn'], revoked: [T('Cancelled'), 'bad'], exhausted: [T('Used up::2'), ''], expired: [T('Expired'), ''] };
const pill = (s) => h('span', { class: 'pill ' + ((STATE[s] || [])[1] || '') }, (STATE[s] || [s])[0]);
const RANK = { viewer: 1, operator: 2, owner: 3 };
const DTYPE = { mobile: T('Phone'), tablet: T('Tablet'), pc: T('Computer'), laptop: T('Laptop'), tv: T('TV'), other: T('Other') };
const can = (role) => RANK[me.role] >= RANK[role];
const ROLE = { owner: T('Owner'), operator: T('Operator'), viewer: T('Viewer only') };
const bname = (b) => { const m = /^(.*) x (\d+)$/.exec(b.name || ''); return m ? m[1] + ' · ' + cards(m[2]) : b.name; };
const pkgLine = (p) => [p.limit_bytes ? size(p.limit_bytes) : T('Unlimited'), T('Speed::2 ') + speed(p.download_bps), p.duration_seconds ? T('for ') + dur(p.duration_seconds) : '', p.schedule && p.schedule.length ? T('Scheduled') : ''].filter(Boolean).join(' · ');

// ---------- form pieces ----------
const field = (label, control, help) => h('div', { class: 'field' }, h('div', { class: 'lbl' }, label, help && h('small', {}, help)), control);
function options(list, value, onpick) {
  const wrap = h('div', { class: 'options', role: 'radiogroup' });
  const draw = (v) => wrap.replaceChildren(...list.map(([val, label]) => h('button', {
    type: 'button', role: 'radio', 'aria-checked': String(val === v), class: val === v ? 'on' : '', onclick: () => { draw(val); onpick(val); },
  }, label)));
  draw(value); wrap.set = draw; return wrap;
}
function choiceList(list, value, onpick) {
  const wrap = h('div', { class: 'choices-list', role: 'radiogroup' });
  const draw = (v) => wrap.replaceChildren(...list.map((o) => h('button', { type: 'button', role: 'radio', 'aria-checked': String(o.value === v), class: 'choice' + (o.value === v ? ' on' : ''), onclick: () => { draw(o.value); onpick(o.value); } },
    h('span', { class: 'dot' }), h('span', { class: 'grow' }, h('b', {}, o.title), o.sub && h('small', {}, o.sub)), o.end && h('span', { class: 'price' }, o.end))));
  draw(value); return wrap;
}
const unit = (input, u) => h('div', { class: 'unit' }, input, h('span', {}, u));
const numIn = (value, attrs = {}) => h('input', { type: 'number', inputmode: 'decimal', step: 'any', min: 0, value: value ?? '', ...attrs });
const switchRow = (title, sub, checked, onchange) => h('label', { class: 'switch' }, h('span', { class: 'grow' }, h('b', {}, title), sub && h('small', {}, sub)),
  h('input', { type: 'checkbox', role: 'switch', checked, onchange: (e) => onchange(e.target.checked) }));
const btn = (label, onclick, cls = '', ic) => h('button', { type: 'button', class: 'btn ' + cls, onclick }, ic && icon(ic, 20), label);
const link = (label, href, cls = '', ic) => h('a', { class: 'btn ' + cls, href: '#' + href }, ic && icon(ic, 20), label);
// "I reviewed the summary" tick: the submit button stays off until it is ticked; any change to the form un-ticks it.
function confirmTick(submit, text = T('I checked the summary and it\'s all correct')) {
  const box = h('input', { type: 'checkbox', onchange: () => { submit.disabled = !box.checked; } });
  submit.disabled = true;
  const el = h('label', { class: 'confirm' }, box, h('span', { class: 'cf-box', 'aria-hidden': 'true' }, icon('check', 16)), h('span', {}, text));
  el.reset = () => { box.checked = false; submit.disabled = true; };
  return el;
}
const errBox = () => h('div', { class: 'err', role: 'alert' });
const row = (k, v) => h('div', { class: 'kv-row' }, h('span', {}, k), h('span', {}, v));
const empty = (ic, title, text) => h('div', { class: 'empty' }, h('span', { class: 'badge' }, icon(ic, 26)), h('b', {}, title), text);
const group_ = (label, ...kids) => h('section', { class: 'group' }, label && h('div', { class: 'label' }, label), ...kids);

// ---------- login ----------
function showLogin() {
  me = null;
  delete document.body.dataset.page;
  if (fas.hosted && fas.mode !== 'fas') return showChooser();
  if (fas.on) return showFasLogin();
  const err = h('div', { class: 'al-err', role: 'alert' });
  const u = h('input', { name: 'u', placeholder: T('Username'), autocomplete: 'username', autocapitalize: 'none', required: true, dir: 'ltr' });
  const p = h('input', { name: 'p', type: 'password', placeholder: T('Password'), autocomplete: 'current-password', required: true, dir: 'ltr' });
  const eyeBtn = h('button', { type: 'button', class: 'al-eye', 'aria-label': T('Password'), 'aria-pressed': 'false', onclick: () => {
    const show = p.type === 'password';
    p.type = show ? 'text' : 'password';
    eyeBtn.setAttribute('aria-pressed', String(show));
    eyeBtn.replaceChildren(icon(show ? 'eyeOff' : 'eye', 20));
  } }, icon('eye', 20));
  const submitLabel = h('span', {}, T('Sign in'));
  const submitBtn = h('button', { type: 'submit', class: 'al-submit' }, submitLabel, icon('arrowR', 19));
  const switchBtn = (fas.canLocalFAS || externalFasUrl()) && h('div', { class: 'al-foot' },
    h('button', { type: 'button', class: 'al-mode', onclick: showChooser }, T('Change connection mode')));
  const wrapField = (label, input, extra) => h('label', { class: 'al-field' },
    h('span', { class: 'al-lbl' }, label),
    h('span', { class: 'al-input-wrap' + (extra ? ' has-eye' : '') },
      h('span', { class: 'al-ic' }, icon(input === u ? 'user' : 'lock', 19)), input, extra || null));
  const form = h('form', { class: 'al-form', onsubmit: async (ev) => {
    ev.preventDefault(); err.textContent = '';
    submitBtn.disabled = true; submitBtn.setAttribute('aria-busy', 'true');
    try { const r = await call('POST', '/auth/login', { username: u.value.trim(), password: p.value }); csrf = r.csrf_token; await boot(); }
    catch (e) { err.textContent = msg(e); }
    finally { submitBtn.disabled = false; submitBtn.setAttribute('aria-busy', 'false'); }
  } }, wrapField(T('Username'), u), wrapField(T('Password'), p, eyeBtn), err, submitBtn);
  const top = h('div', { class: 'al-brand' },
    h('span', { class: 'al-logo', 'aria-hidden': 'true' }, 'S'),
    h('strong', {}, 'SuperWiFi'));
  const card = h('div', { class: 'al-card' },
    h('div', { class: 'al-emblem', 'aria-hidden': 'true' }, icon('wifi', 32)),
    h('h1', { class: 'al-title' }, T('Network dashboard')),
    h('p', { class: 'al-sub' }, T('Cards, subscribers and online users in one place')),
    form, switchBtn || null);
  document.getElementById('app').replaceChildren(h('div', { class: 'login admin-login' }, top, card,
    h('p', { class: 'al-credit', dir: 'ltr' }, 'SuperWiFi Admin')));
}

// ---------- Local / Local FAS / FAS ----------
function pickMode(mode) {
  if (mode === 'fas') {
    const ext = externalFasUrl();
    if (ext) location.href = ext + '?mode=fas';
    return;
  }
  if (mode === 'local' && fas.hosted) { fas.mode = 'local'; goLocal(); return; }
  fas.mode = mode;
  me = null; entity = {}; cache.vouchers = {}; cache.sessions = {}; cache.issued = null;
  boot();
}
function showChooser() {
  me = null;
  const ext = externalFasUrl();
  const opt = (mode, ic, title, text, note, disabled) => h('button', { type: 'button', class: 'mode-opt ' + mode, disabled, onclick: () => pickMode(mode) },
    h('span', { class: 'mo-ic' }, icon(ic, 26)), h('span', { class: 'mo-t' }, h('b', {}, title), h('span', {}, text), note && h('small', {}, note)), !disabled && icon('chev', 18));
  const choices = [
    opt('local', 'home', T('Local'), T('On the router\'s network: the dashboard from the router itself'), T('Faster, live numbers, works offline')),
  ];
  if (fas.localBackend && fas.canLocalFAS) {
    choices.push(opt('local_fas', 'shield', 'Local FAS', T('Router UI with cloud data through bagod'), T('No external hosting, with the router\'s security')));
  }
  if (fas.hosted) {
    choices.push(opt('fas', 'sync', 'FAS', T('From anywhere: the dashboard through the cloud'), T('When you\'re away from the router. Numbers can lag up to 30 seconds')));
  } else {
    choices.push(opt('fas', 'sync', 'FAS', T('Externally hosted cloud dashboard'),
      ext ? T('Open external FAS dashboard') : T('Set cloud.fas_url or open the external FAS dashboard once from this device'), !ext));
  }
  document.getElementById('app').replaceChildren(h('div', { class: 'login chooser' },
    h('div', { class: 'mark' }, icon('wifi', 38)), h('div', { class: 'head' }, h('h1', {}, T('Network dashboard')), h('p', { class: 'muted' }, T('How do you want to connect?'))),
    h('div', { class: 'mode-opts' }, choices)));
}

function showFasLogin() {
  me = null;
  const err = errBox();
  const u = h('input', { name: 'u', type: 'email', autocomplete: 'username', autocapitalize: 'none', required: true, dir: 'ltr' });
  const p = h('input', { name: 'p', type: 'password', autocomplete: 'current-password', required: true, dir: 'ltr' });
  const isLocal = fas.isLocalFAS;
  const form = h('form', { onsubmit: async (ev) => {
    ev.preventDefault(); err.textContent = '';
    try { await signIn(u.value.trim(), p.value); await boot(); } catch (e) { err.textContent = e.message === 'invalid_credentials' ? T('Wrong email or password') : msg(e); }
  } }, field(T('Email'), u), field(T('Password'), p), h('button', { type: 'submit', class: 'btn block' }, T('Sign in')), err,
  h('button', { type: 'button', class: 'btn plain block', onclick: () => showFasReset(u.value.trim()) }, T('Forgot password?')),
  h('button', { type: 'button', class: 'btn plain block', onclick: () => pickMode('local') }, T('I\'m on the router\'s network: go local')),
  fas.localBackend && h('button', { type: 'button', class: 'btn plain block', onclick: showChooser }, T('Change connection mode')));
  document.getElementById('app').replaceChildren(h('div', { class: 'login' },
    h('div', { class: 'mark' }, icon(isLocal ? 'shield' : 'sync', 38)),
    h('div', { class: 'head' }, h('h1', {}, isLocal ? 'Local FAS' : T('FAS sign in')),
      h('p', { class: 'muted' }, isLocal ? T('Router UI with cloud data through bagod') : T('Manage the network from anywhere through the cloud'))), form));
}

function showFasReset(prefillEmail = '', hasCode = false, justSent = false, presetToken = '', presetError = '') {
  me = null;
  const err = errBox();
  if (presetError) err.textContent = msg({ message: presetError });
  const note = justSent ? h('div', { class: 'fas-note' }, icon('alert', 16), h('span', {}, T('We sent a reset link to your email. Open it, or paste the link you\'re redirected to below'))) : null;
  const u = h('input', { name: 'u', type: 'email', autocomplete: 'username', autocapitalize: 'none', required: !hasCode, dir: 'ltr', value: prefillEmail });
  const submit = h('button', { type: 'submit', class: 'btn block' }, hasCode ? T('Reset password and sign in') : T('Send reset link'));
  const backBtn = h('button', { type: 'button', class: 'btn plain block', onclick: showFasLogin }, T('Back to sign in'));
  if (!hasCode) {
    const form = h('form', { onsubmit: async (ev) => {
      ev.preventDefault(); err.textContent = '';
      const email = u.value.trim();
      if (!email) { err.textContent = msg({ message: 'invalid_input' }); return; }
      submit.disabled = true;
      try { await requestPasswordReset(email); showFasReset(email, true, true); } catch (e) { err.textContent = msg(e); } finally { submit.disabled = false; }
    } }, field(T('Email'), u), submit, err,
    h('button', { type: 'button', class: 'btn plain block', onclick: () => showFasReset(u.value.trim(), true, false) }, T('I already have a link or code')),
    backBtn);
    document.getElementById('app').replaceChildren(h('div', { class: 'login' },
      h('div', { class: 'mark' }, icon('key', 38)),
      h('div', { class: 'head' }, h('h1', {}, T('Reset password')), h('p', { class: 'muted' }, T('Enter your email and we\'ll send you a reset link'))), form));
    return;
  }
  const codeIn = h('input', { name: 'otp', type: 'text', autocomplete: 'one-time-code', placeholder: T('Paste the link or code'), required: !presetToken, dir: 'ltr' });
  const p1 = h('input', { name: 'np', type: 'password', autocomplete: 'new-password', minlength: 8, maxlength: 72, required: true, dir: 'ltr' });
  const p2 = h('input', { name: 'np2', type: 'password', autocomplete: 'new-password', minlength: 8, maxlength: 72, required: true, dir: 'ltr' });
  const resendBtn = !presetToken && h('button', { type: 'button', class: 'btn plain block', onclick: async () => {
    err.textContent = '';
    const email = u.value.trim();
    if (!email) { err.textContent = msg({ message: 'invalid_input' }); return; }
    resendBtn.disabled = true;
    try { await requestPasswordReset(email); toast(T('We sent a new link')); } catch (e) { err.textContent = msg(e); } finally { resendBtn.disabled = false; }
  } }, T('Send a new link'));
  const fields = presetToken
    ? [field(T('New password'), p1), field(T('Confirm password'), p2)]
    : [note, field(T('Recovery link or code'), codeIn, T('Paste the full localhost:3000/#access_token=... link or code')),
      field(T('Email'), u, T('Optional when pasting the link')),
      field(T('New password'), p1), field(T('Confirm password'), p2)];
  const form = h('form', { onsubmit: async (ev) => {
    ev.preventDefault(); err.textContent = '';
    const email = u.value.trim();
    const parsed = presetToken ? { recoveryToken: presetToken } : parseRecoveryInput(codeIn.value);
    if (parsed.error) { err.textContent = msg({ message: parsed.error }); return; }
    if (parsed.code && !email) { err.textContent = msg({ message: 'invalid_input' }); return; }
    if (p1.value.length < 8 || p1.value.length > 72) { err.textContent = msg({ message: 'invalid_password' }); return; }
    if (p1.value !== p2.value) { err.textContent = msg({ message: 'password_mismatch' }); return; }
    submit.disabled = true;
    try {
      const res = await resetPassword({ email, code: parsed.code || '', recoveryToken: parsed.recoveryToken || '', password: p1.value });
      if (res && res.relogin) { toast(T('Password updated; sign in with the new one')); showFasLogin(); return; }
      toast(T('Password updated')); await boot();
    } catch (e) { err.textContent = msg(e); } finally { submit.disabled = false; }
  } }, ...fields, submit, err, resendBtn, backBtn);
  document.getElementById('app').replaceChildren(h('div', { class: 'login' },
    h('div', { class: 'mark' }, icon('key', 38)),
    h('div', { class: 'head' }, h('h1', {}, T('Reset password')),
      h('p', { class: 'muted' }, presetToken ? T('Enter your new password') : T('Paste the link or code and enter your new password'))), form));
}

// The network switcher: every network this account manages, each with its router's state.
function networkList() {
  const cur = fas.network;
  return h('div', { class: 'list' }, fas.networks.map((n) => {
    const r = n.router;
    const state = !r ? T('No router yet') : r.online ? T('Router online') : T('Router offline') + (r.last_seen_at ? T(' · last seen ') + ago(r.last_seen_at) : '');
    return h('button', { type: 'button', class: 'item net-item' + (cur && cur.id === n.id ? ' on' : ''), onclick: () => switchNetwork(n.id) },
      h('span', { class: 'badge ' + (r && r.online ? 'ok' : 'warn') }, icon('wifi', 20)),
      h('span', { class: 'grow' }, h('span', { class: 't' }, n.name), h('span', { class: 's' }, (ROLE[n.role] || n.role) + ' · ' + state)),
      cur && cur.id === n.id ? icon('check', 18) : icon('chev', 18));
  }));
}
async function switchNetwork(id) {
  try { await chooseNetwork(id); } catch (e) { toast(msg(e)); return; }
  entity = {}; cache.vouchers = {}; cache.sessions = {}; cache.issued = null;
  await boot();
  if (me) go('home');
}
function showNetworks() {
  me = null;
  const body = fas.networks.length ? networkList()
    : h('div', { class: 'card' }, empty('wifi', T('No networks on this account'), T('Ask the network owner to add you as a member in the cloud')));
  document.getElementById('app').replaceChildren(h('div', { class: 'login nets' },
    h('div', { class: 'mark' }, icon('wifi', 38)), h('div', { class: 'head' }, h('h1', {}, T('Choose a network')), h('p', { class: 'muted ltr' }, fas.user ? fas.user.email : '')), body,
    h('button', { type: 'button', class: 'btn plain block', onclick: async () => { await call('POST', '/auth/logout', {}).catch(() => {}); showLogin(); } }, T('Sign out'))));
}

// ---------- shell ----------
const TABS = [['home', T('Home'), 'home'], ['cards', T('Cards'), 'card'], ['subs', T('Subscribers'), 'users'], ['online', T('Online'), 'wifi'], ['stats', T('Statistics'), 'chart']];
const route = () => (location.hash.slice(1) || 'home').split('/');
// Coming back to a page keeps it as it was left: its scroll position (per page, this tab session),
// and a bottom tab reopens the last page you had open in that section (tap it again for its first page).
const SCROLL = new Map(), LAST = new Map();
const tabOf = (hash) => (hash.slice(1) || 'home').split('/')[0];
window.addEventListener('hashchange', (e) => {
  const old = new URL(e.oldURL).hash || '#home';
  if (document.body.dataset.route === old) SCROLL.set(old, window.scrollY);
  document.querySelectorAll('.scrim').forEach((x) => x.remove()); render();
});

// Smart entry on the hosted copy: on the router's network → its own dashboard (Local) at once; anywhere
// else → FAS. ?mode=fas|local (the router's settings link) skips the check. Switching: settings.
async function chooseMode() {
  const want = new URLSearchParams(location.search).get('mode');
  if (want === 'fas' || want === 'local') history.replaceState(null, '', location.pathname + location.hash);
  if (want === 'local') { fas.mode = 'local'; goLocal(); return false; }
  if (want === 'fas') { fas.mode = 'fas'; return true; }
  document.getElementById('app').replaceChildren(h('div', { class: 'splash' }, h('img', { src: '/icons/icon-192.png', alt: '', width: 84, height: 84 }), h('span', {}, T('Looking for the router…'))));
  if (await probeLocal()) { fas.mode = 'local'; goLocal(); return false; }
  fas.mode = 'fas';
  return true;
}

// Remembers where the hosted (FAS) copy lives when it sends us here, so settings can switch to it.
function rememberFasUrl() {
  const m = location.hash.match(/^#fas=([^&]+)/);
  if (!m) return;
  try { const u = new URL(decodeURIComponent(m[1])); if (u.protocol === 'https:' || u.hostname === 'localhost') mem.put('fas_url', u.origin + u.pathname); } catch { /* ignore */ }
  history.replaceState(null, '', location.pathname + '#home');
}
function consumeRecoveryHash() {
  const raw = location.hash.startsWith('#') ? location.hash.slice(1) : '';
  if (!raw || (!raw.includes('type=recovery') && !raw.includes('error_code=otp_expired'))) return null;
  const q = new URLSearchParams(raw);
  history.replaceState(null, '', location.pathname + location.search);
  if (q.get('error') || q.get('error_code')) return { error: 'invalid_otp' };
  const token = q.get('access_token');
  if (q.get('type') === 'recovery' && token) return { token };
  return null;
}
const fasUrl = () => mem.raw('fas_url');
const externalFasUrl = () => fas.externalURL || fasUrl() || '';

async function switchMode() {
  if (fas.on) {
    if (fas.hosted && !(await probeLocal()) && !(await ask(T('We can\'t find the router from here: local mode only works on the router\'s network. Go anyway?'), { title: T('Switch to local::2'), ok: T('Go local'), danger: false }))) return;
    pickMode('local');
  } else if (externalFasUrl()) {
    location.href = externalFasUrl() + '?mode=fas';
  }
}
const modePill = () => {
  if (fas.isLocalFAS) {
    return h('a', { class: 'mode-pill local-fas', href: '#settings', title: T('Local FAS: router UI + cloud via bagod') }, icon('shield', 14), 'Local FAS');
  }
  return h('a', { class: 'mode-pill ' + (fas.on ? 'fas' : 'local'), href: '#settings', title: fas.on ? T('FAS mode: through the cloud') : T('Local mode: from the router itself') },
    icon(fas.on ? 'sync' : 'home', 14), fas.on ? 'FAS' : T('Local'));
};

async function boot() {
  document.title = T('Network dashboard');
  const nb = document.getElementById('netbar'); if (nb) nb.textContent = T('No connection to the router right now — we\'ll keep retrying');
  if (fas.hosted && fas.mode !== 'fas' && !(await chooseMode())) return;
  if (fas.hosted && fas.mode !== 'fas') { me = null; return showChooser(); }
  if (fas.isLocalFAS) {
    try { await loadSession(); } catch (e) { me = null; return showFasError(e); }
    if (!fas.user) { me = null; return showFasLogin(); }
    try { await loadNetworks(); } catch (e) { me = null; if (e.message === 'login_required') return showFasLogin(); return showFasError(e); }
    if (!fas.network) return showNetworks();
  } else if (fas.on) {
    if (!fas.user) { me = null; return showFasLogin(); }
    try { await loadNetworks(); } catch (e) { me = null; if (e.message === 'login_required') return showFasLogin(); return showFasError(e); }
    if (!fas.network) return showNetworks();
  }
  try { const r = await call('GET', '/auth/me'); me = r.user; csrf = r.csrf_token; entity = r.entity || {}; } catch { return; }
  await render();
}

function showFasError(e) {
  document.getElementById('app').replaceChildren(h('div', { class: 'login' }, h('div', { class: 'mark' }, icon('alert', 38)),
    h('div', { class: 'head' }, h('h1', {}, T('We can\'t reach the cloud')), h('p', { class: 'muted' }, msg(e))),
    h('button', { type: 'button', class: 'btn block', onclick: () => boot() }, T('Try again')),
    h('button', { type: 'button', class: 'btn plain block', onclick: () => { fas.mode = null; showChooser(); } }, T('Back to choosing Local / FAS'))));
}

let rendering = 0;
async function render() {
  if (!me) return showLogin();
  const [tab, ...rest] = route();
  const n = ++rendering;
  const load = document.getElementById('loadbar'), slow = setTimeout(() => load && load.classList.add('on'), 180);
  let out;
  try { out = await (VIEWS[tab] || VIEWS.home)(...rest); } catch (e) {
    if (e.message === 'login_required') return;
    out = { title: T('Something went wrong'), back: tab, body: [h('div', { class: 'card err' }, msg(e))] };
  }
  clearTimeout(slow); if (load) load.classList.remove('on');
  if (n !== rendering) return;
  const tabInfo = TABS.find((x) => x[0] === tab) || TABS[0];
  // Top-level pages: the bar carries the network (as in the portal) and the page gets a header block.
  const homeBrand = (name) => {
    const raw = String(name || T('Network')).trim();
    const m = raw.match(/^(Super)(\s*WiFi.*)$/i);
    if (m) return h('h1', { class: 'hx-brand' }, h('span', { class: 'hx-b-or' }, m[1]), h('span', { class: 'hx-b-bl' }, m[2]));
    const parts = raw.split(/\s+/);
    if (parts.length > 1) return h('h1', { class: 'hx-brand' }, h('span', { class: 'hx-b-or' }, parts[0]), ' ', h('span', { class: 'hx-b-bl' }, parts.slice(1).join(' ')));
    return h('h1', { class: 'hx-brand' }, h('span', { class: 'hx-b-or' }, raw));
  };
  const header = out.back
    ? h('header', { class: 'top' },
      h('a', { class: 'iconbtn back', href: '#' + out.back, 'aria-label': T('Back') }, icon('chev')),
      h('div', { class: 'titles' }, h('h1', {}, out.title), out.sub && h('span', { class: 'sub' }, out.sub)), modePill(), out.action || null)
    : h('header', { class: 'top brandbar' },
      h('span', { class: 'mark' }, icon('wifi', 24)),
      fas.on ? h('a', { class: 'titles net-switch', href: '#networks', 'aria-label': T('Switch network') }, homeBrand(entity.name),
        h('span', { class: 'sub' }, T('FAS · switch network'), icon('chev', 14)))
        : h('div', { class: 'titles' }, homeBrand(entity.name), h('span', { class: 'sub' }, T('Network dashboard'))), modePill(), out.action || null,
      h('a', { class: 'iconbtn gearbtn', href: '#settings', 'aria-label': T('Settings'), title: T('Settings') }, icon('gear', 21)));
  const pageHead = !out.back && !out.hero && h('div', { class: 'page-head' }, h('span', { class: 'ph-icon' }, icon(tabInfo[2], 24)),
    h('div', {}, h('h2', {}, out.title), out.sub && h('p', {}, out.sub)));
  const nav = h('nav', { class: 'tabs', 'aria-label': T('Sections') }, TABS.map(([id, label, ic]) =>
    h('a', { href: tab !== id && LAST.get(id) || '#' + id, class: tab === id ? 'on' : '', 'aria-current': tab === id ? 'page' : false }, h('span', { class: 'ic' }, icon(ic)), label)));
  const bar = out.bar && h('div', { class: 'actionbar' }, h('div', { class: 'inner' }, out.bar));
  const same = document.body.dataset.route === location.hash, y = window.scrollY;
  document.body.toggleAttribute('data-refresh', same); // auto-refresh: no entrance animation again
  const net = fas.on && fas.network, rt = net && net.router;
  const fasNote = net && !out.back && h('div', { class: 'fas-note' + (rt && rt.online ? '' : ' warn') }, icon(rt && rt.online ? 'sync' : 'alert', 16),
    h('span', {}, rt && rt.online ? T('FAS mode: numbers come from the cloud and can lag the router by up to 30 seconds. Changes reach the router within seconds.')
      : !rt ? T('This network has no router registered in the cloud yet, so there are no numbers, and changes won\'t be saved until a router is registered.')
        : T('The router isn\'t connected to the cloud') + (rt.last_seen_at ? T(' of ') + ago(rt.last_seen_at) : '') + T('. You\'re seeing the last data that arrived; changes will reach the router when it\'s back.')));
  document.getElementById('app').replaceChildren(h('div', { class: 'app' + (bar ? ' has-bar' : '') }, header, h('main', {}, fasNote || null, pageHead || null, ...out.body.filter(Boolean)), out.add || null, bar || null), nav);
  document.body.dataset.route = location.hash;
  document.body.dataset.page = VIEWS[tab] ? tab : 'home';
  LAST.set(tab, location.hash || '#home');
  window.scrollTo(0, same ? y : SCROLL.get(location.hash || '#home') || 0);
}
// Centred confirm window (same as the portal's), instead of the browser's confirm().
function ask(text, { title = T('Are you sure?'), ok = T('OK, continue'), danger = true } = {}) {
  return new Promise((done) => {
    const close = (v) => { scrim.remove(); document.body.classList.remove('dialog-open'); done(v); };
    const okBtn = h('button', { type: 'button', class: 'btn ' + (danger ? 'danger-solid' : ''), onclick: () => close(true) }, ok);
    const box = h('div', { class: 'dialog', role: 'alertdialog', 'aria-modal': 'true' },
      h('span', { class: 'dlg-icon' + (danger ? ' bad' : '') }, icon(danger ? 'alert' : 'check', 26)),
      h('h2', {}, title), h('p', {}, text),
      h('div', { class: 'actions' }, okBtn, h('button', { type: 'button', class: 'btn soft', onclick: () => close(false) }, T('Cancel'))));
    const scrim = h('div', { class: 'scrim center', onclick: (e) => { if (e.target === scrim) close(false); }, onkeydown: (e) => { if (e.key === 'Escape') close(false); } }, box);
    document.body.append(scrim); document.body.classList.add('dialog-open'); okBtn.focus();
  });
}
// Hero ring (portal style): number centred, its unit on the line under it.
// frac (0..1) overrides value/max when the shown value is not the measured one (e.g. "20.4" of "جيجا").
function ring(value, max, unitLabel, note, cls = '', frac) {
  const r = 52, c = 2 * Math.PI * r, pct = Math.max(0, Math.min(1, frac ?? Number(value) / Math.max(1, Number(max))));
  const NS = SVGNS, svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 120 120'); svg.setAttribute('class', 'ring-svg'); svg.setAttribute('aria-hidden', 'true');
  const track = document.createElementNS(NS, 'circle'), fill = document.createElementNS(NS, 'circle');
  for (const [el, cls] of [[track, 'ring-track'], [fill, 'ring-fill']]) { el.setAttribute('cx', 60); el.setAttribute('cy', 60); el.setAttribute('r', r); el.setAttribute('class', cls); svg.append(el); }
  fill.setAttribute('stroke-dasharray', c.toFixed(1)); fill.setAttribute('stroke-dashoffset', (c * (1 - pct)).toFixed(1));
  return h('div', { class: 'ring' + (cls ? ' ' + cls : '') }, h('div', { class: 'ring-box' }, svg, h('div', { class: 'ring-text' }, h('b', { class: 'num' }, String(value)), h('span', {}, unitLabel))), note && h('span', { class: 'ring-note' }, note));
}
const strip = (ic, label, value, note) => h('div', { class: 'strip' }, h('span', { class: 'st-icon' }, icon(ic, 20)),
  h('span', { class: 'grow' }, h('span', { class: 'st-label' }, label), h('b', { class: 'num' }, value)), note && h('span', { class: 'st-note' }, note));
const addBtn = (label, href) => h('a', { class: 'btn add', href: '#' + href }, icon('plus'), label);

// Tiny 7-day trend line for a home tile (oldest → newest, left → right like the charts).
let sparkN = 0;
function spark(values) {
  const v = values.map(Number), max = Math.max(1, ...v), n = Math.max(1, v.length - 1);
  const pts = v.map((x, i) => [(i / n) * 100, 30 - (x / max) * 26]);
  const line = pts.map((p, i) => (i ? 'L' : 'M') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ');
  const svg = document.createElementNS(SVGNS, 'svg');
  for (const [k, val] of Object.entries({ viewBox: '0 0 100 32', preserveAspectRatio: 'none', class: 'spark', 'aria-hidden': 'true' })) svg.setAttribute(k, val);
  const id = 'sg' + (++sparkN), defs = document.createElementNS(SVGNS, 'defs'), g = document.createElementNS(SVGNS, 'linearGradient');
  for (const [k, val] of Object.entries({ id, x1: 0, y1: 0, x2: 0, y2: 1 })) g.setAttribute(k, val);
  for (const [off, op] of [['0', '.28'], ['1', '0']]) { const st = document.createElementNS(SVGNS, 'stop'); st.setAttribute('offset', off); st.setAttribute('stop-color', 'currentColor'); st.setAttribute('stop-opacity', op); g.append(st); }
  defs.append(g); svg.append(defs);
  const area = document.createElementNS(SVGNS, 'path'); area.setAttribute('d', line + ' L100 32 L0 32 Z'); area.setAttribute('fill', 'url(#' + id + ')');
  const path = document.createElementNS(SVGNS, 'path'); path.setAttribute('d', line); path.setAttribute('class', 'sp-line');
  svg.append(area, path);
  return svg;
}

// ---------- views ----------
const VIEWS = {
  async home() {
    const [o, s, live] = await Promise.all([call('GET', '/stats/overview?days=7'), call('GET', '/system/status'), call('GET', '/sessions').catch(() => [])]);
    const t = o.days[0] || {}, y = o.days[1] || {}, sync = s.sync || {};
    const cap = s.engine.max_sessions, load = cap ? pctOf(o.active_sessions, cap) : 100;
    const ringPct = cap ? Math.min(100, Math.max(load ? 2 : 0, load)) : (o.active_sessions > 0 ? 100 : 0);
    const ringC = 100.53;
    const old = [...o.days].reverse(), week = o.days.reduce((x, d) => x + d.bytes, 0);
    const vouchers = live.filter((x) => x.kind === 'voucher').length, subs = live.length - vouchers;
    const bps = live.reduce((x, v) => x + Number(v.download_bps || 0), 0);
    const hr = new Date().getHours();
    const cloud = sync.mode === 'fas' ? (sync.last_error ? ['bad', T('Router offline')] : ['ok', T('Router online')])
      : sync.mode === 'offline' ? ['', T('No cloud')] : sync.last_error ? ['bad', T('Cloud offline')] : ['ok', T('Connected to the cloud')];
    const op = can('operator');
    const ringSvg = document.createElementNS(SVGNS, 'svg');
    ringSvg.setAttribute('viewBox', '0 0 40 40');
    ringSvg.setAttribute('aria-hidden', 'true');
    const rTrack = document.createElementNS(SVGNS, 'circle');
    rTrack.setAttribute('class', 'hx-ring-track'); rTrack.setAttribute('cx', '20'); rTrack.setAttribute('cy', '20'); rTrack.setAttribute('r', '16');
    const rFill = document.createElementNS(SVGNS, 'circle');
    rFill.setAttribute('class', 'hx-ring-fill' + (cap && load >= 85 ? ' hot' : ''));
    rFill.setAttribute('cx', '20'); rFill.setAttribute('cy', '20'); rFill.setAttribute('r', '16');
    rFill.setAttribute('transform', 'rotate(-90 20 20)');
    rFill.setAttribute('stroke-dasharray', ((ringPct / 100) * ringC).toFixed(2) + ' ' + ringC);
    ringSvg.append(rTrack, rFill);
    const miniTile = (ic, label, value, note) => h('div', { class: 'hx-mini' },
      h('div', { class: 'hx-mini-h' }, icon(ic, 15), h('span', {}, label)),
      h('b', { class: 'num' }, value),
      note ? h('small', {}, note) : null);
    const bigPair = (cls, label, ic, value, note, href) => h('a', { class: 'hx-pair-card ' + cls, href: '#' + href },
      h('div', { class: 'hx-pc-top' }, h('span', {}, label), h('span', { class: 'hx-pc-ic' }, icon(ic, 19))),
      h('b', { class: 'num' }, value),
      h('small', {}, note));
    const qaCard = (href, cls, ic, label, sub) => h('a', { class: 'hx-qa ' + cls, href: '#' + href },
      h('span', { class: 'hx-qa-ic' }, icon(ic, 20)),
      h('b', {}, label),
      h('small', {}, sub));
    const sysChip = (tone, ic, label, value) => h('div', { class: 'hx-sys-item ' + tone },
      h('span', { class: 'hx-sys-ic' }, icon(ic, 17)),
      h('small', {}, label),
      h('b', {}, value));
    return {
      title: entity.name || T('Network'), hero: true,
      body: [
        h('section', { class: 'hx-hero rise' },
          h('div', { class: 'hx-greet' },
            h('span', { class: 'hx-av', 'aria-hidden': 'true' }, me.username.slice(0, 1).toUpperCase()),
            h('div', { class: 'hx-greet-t' },
              h('h2', {}, (hr < 12 ? T('Good morning') : T('Good evening')), ' ', h('span', { class: 'ltr' }, me.username)),
              h('p', {}, new Date().toLocaleDateString(L.locale, { weekday: 'long', day: 'numeric', month: 'long' })))),
          h('a', { class: 'hx-live', href: '#online', 'aria-label': T('Live · online now') },
            h('div', { class: 'hx-count' },
              h('b', { class: 'num' }, String(o.active_sessions)),
              h('span', {}, cap ? T('of ') + cap : T('online'))),
            h('div', { class: 'hx-ring' }, ringSvg)),
          h('div', { class: 'hx-minis' },
            miniTile('card', T('with a card'), String(vouchers), subs + ' ' + T('subscriber')),
            miniTile('bolt', T('just now'), speed(bps), ''),
            miniTile('down', T('Usage'), size(t.bytes), T('Today · yesterday ') + size(y.bytes)),
            miniTile('coin', T('Income'), amt(t.cards_revenue_minor), T('Today · yesterday ') + amt(y.cards_revenue_minor)))),
        h('div', { class: 'hx-pair rise' },
          bigPair('hx-emerald', T('cards activated'), 'card', String(t.cards_activated || 0), T('Today · yesterday ') + (y.cards_activated || 0), 'cards'),
          bigPair('hx-coral', T('Daily average'), 'chart', size(Math.round(week / Math.max(1, o.days.length))), T('Last 7 days · ') + size(week), 'stats')),
        h('div', { class: 'hx-qas rise' },
          op && qaCard('cards/new', 'hx-violet', 'plus', T('New cards'), T('Pick the package and count')),
          op && qaCard('subs/new', 'hx-sky', 'users', T('New subscriber'), T('With a username and password')),
          qaCard('cards/search', 'hx-amber', 'search', T('Find a card'), T('By number or device')),
          qaCard('stats', 'hx-teal', 'chart', T('Statistics'), T('Usage and finance'))),
        h('section', { class: 'hx-chart rise' },
          h('div', { class: 'hx-ch-h' }, h('h3', {}, T('Usage, last 7 days')), h('a', { class: 'hx-ch-btn', href: '#stats' }, T('All statistics'))),
          dayBars(old, [{ key: 'bytes', cls: 's-grad' }], (d) => size(d.bytes) + ' · ' + cards(d.cards_activated || 0) + T(' activated'))),
        h('a', { class: 'hx-sys rise', href: '#settings/system', 'aria-label': T('Router status') },
          sysChip(cloud[0], 'sync', sync.mode === 'fas' ? T('Router') : T('Cloud'), cloud[1]),
          sync.mode === 'fas' ? sysChip(sync.last_pull ? 'ok' : 'warn', 'clock', T('Last sync'), sync.last_pull ? ago(sync.last_pull) : '—')
            : sysChip(s.engine.clock_synced ? 'ok' : 'warn', 'clock', T('Clock'), s.engine.clock_synced ? T('Correct') : T('Not correct')),
          sync.mode === 'fas' ? sysChip(sync.head_rev > sync.pull_rev ? 'warn' : 'ok', 'down', T('Waiting for the router'), sync.head_rev > sync.pull_rev ? T('Changes on the way') : T('None'))
            : sysChip(s.pending_ops ? 'warn' : 'ok', 'up', T('Waiting to be sent'), s.pending_ops ? String(s.pending_ops) : T('None'))),
      ],
    };
  },

  async cards(sub, id, extra) {
    if (sub === 'new') return issuePage();
    if (sub === 'done') return donePage(id);
    if (sub === 'batch' && extra === 'print') return printPage(id);
    if (sub === 'batch' && extra === 'cost' && can('operator')) return costForm(id);
    if (sub === 'batch') return batchPage(id);
    if (sub === 'card') return voucherPage(id);
    if (sub === 'archive') return archivePage('batches');
    if (sub === 'packages' && id === 'archive') return archivePage('packages');
    if (sub === 'packages' && id === 'new') return packageForm(null);
    if (sub === 'packages' && id && extra === 'edit') return packageForm(id);
    if (sub === 'packages' && id) return packagePage(id);
    // Batches on the right, packages on the left (Saeed); card search is a button, not a tab.
    const seg = h('div', { class: 'tabs-seg' }, h('a', { href: '#cards', class: sub !== 'packages' ? 'on' : '' }, T('Batches')), h('a', { href: '#cards/packages', class: sub === 'packages' ? 'on' : '' }, T('Packages')));
    if (sub === 'packages') { const v = await MORE.packages(); v.body.unshift(seg); return v; }
    const add = can('operator') && addBtn(T('New cards'), 'cards/new');
    const searchBtn = h('a', { class: 'searchbtn', href: '#cards/search' }, icon('search', 20), h('span', {}, T('Find a card by number or device address')));
    if (sub === 'search') {
      const results = h('div');
      const q = h('input', { type: 'search', placeholder: T('Type the card number or device address'), inputmode: 'search' });
      let tm;
      q.addEventListener('input', () => { clearTimeout(tm); tm = setTimeout(async () => {
        const v = q.value.replace(/\s/g, '');
        if (v.length < 3) { results.replaceChildren(); return; }
        const list = await call('GET', '/vouchers?limit=50&q=' + encodeURIComponent(v)).catch(() => []);
        results.replaceChildren(list.length ? h('div', { class: 'list' }, list.map(voucherItem)) : h('div', { class: 'card empty' }, v.length < 4 ? T('Type the full number') : T('No card with this number')));
      }, 250); });
      setTimeout(() => q.focus(), 0);
      return { title: T('Find a card'), back: 'cards', body: [field(T('Card number'), q, T('Type the full card number or the device address (MAC)')), results] };
    }
    const [batches, allB, pkgs] = await Promise.all([call('GET', '/batches'), call('GET', '/batches?archived=1').catch(() => []), allPackages().catch(() => [])]);
    const archived = (allB || []).filter((b) => b.archived);
    const pkgName = Object.fromEntries(pkgs.map((p) => [p.id, p.name]));
    return {
      title: T('Cards'), sub: batches.length ? counted(batches.length, T('1 batch'), T('2 batches'), T('batches::2'), T('batches')) : '',
      body: [seg, searchBtn, batches.length ? h('div', { class: 'rlist' }, batches.map((b, n) => batchCard(b, pkgName[b.package_id], { tone: TONES[n % 4] }))) : h('div', { class: 'card' }, empty('card', T('No cards yet'), T('Tap «New cards» to create your first batch'))),
        (batches.length || archived.length) && archLink('cards/archive', archived.length, [T('1 batch'), T('2 batches'), T('batches::2'), T('batches')])],
      add,
    };
  },

  async subs(id, sub) {
    if (id === 'new') return customerForm();
    if (id && sub === 'edit') return customerForm(id);
    if (id && sub === 'grant') return grantForm(id);
    if (id) return customerPage(id);
    const list = await call('GET', '/customers');
    const q = h('input', { type: 'search', placeholder: T('Search by name or username') });
    const box = h('div');
    const draw = () => {
      const v = q.value.trim().toLowerCase();
      const f = list.filter((c) => !v || c.username.includes(v) || (c.display_name || '').toLowerCase().includes(v));
      box.replaceChildren(f.length ? h('div', { class: 'rlist' }, f.map((c, n) => rcard({ href: 'subs/' + c.id, letter: (c.display_name || c.username).slice(0, 1).toUpperCase(), tone: c.active ? TONES[n % 4] : 'gray',
        title: c.display_name || c.username, sub: h('span', { class: 'ltr' }, '@' + c.username),
        status: !c.active ? h('span', { class: 'rc-st off' }, T('Paused')) : c.unlimited ? h('span', { class: 'rc-st live' }, T('Unlimited')) : c.remaining_bytes > 0 ? h('span', { class: 'rc-st live' }, T('left ') + size(c.remaining_bytes)) : h('span', { class: 'rc-st done' }, T('No balance')),
        stats: [
          [c.devices.length + ' / ' + c.max_devices, T('Devices')],
          [c.download_bps ? speed(c.download_bps) : '—', T('Speed'), 'up'],
          [c.schedule && c.schedule.length ? T('Scheduled') : c.active ? T('Active::2') : T('Paused'), T('Status'), c.active ? 'down' : ''],
        ] })))
        : h('div', { class: 'card' }, list.length ? h('div', { class: 'empty' }, T('No results')) : empty('users', T('No subscribers yet'), T('A subscriber signs in with a username and password, and you add balance in GB'))));
    };
    q.addEventListener('input', draw); draw();
    return { title: T('Subscribers'), sub: list.length ? counted(list.length, T('1 subscriber'), T('2 subscribers'), T('subscribers'), T('subscriber')) : '', body: [list.length > 5 && q, box], add: can('operator') && addBtn(T('New subscriber'), 'subs/new') };
  },

  async online(id) {
    if (id) { scheduleOnlineRefresh(); return sessionPage(id); }
    const list = await call('GET', '/sessions');
    list.sort((a, b) => Number(b.live_download_bps || 0) - Number(a.live_download_bps || 0));
    cache.sessions = Object.fromEntries(list.map((s) => [s.id, s]));
    scheduleOnlineRefresh();
    return {
      title: T('Online now::2'), sub: list.length ? devices(list.length) : T('Nobody'),
      action: h('button', { class: 'iconbtn', type: 'button', 'aria-label': T('Refresh'), onclick: render }, icon('sync', 20)),
      body: [list.length ? h('div', { class: 'rlist' }, list.map((s, n) => rcard({ href: 'online/' + s.id, ic: s.kind === 'voucher' ? 'card' : 'users', tone: TONES[n % 4],
        title: s.name || s.device_mac,
        sub: h('span', { class: 'rc-sub-line' },
          h('span', {}, (s.kind === 'voucher' ? T('with a card') : T('subscriber')) + ' · ' + ago(s.started_at)),
          s.device_ip ? h('span', { class: 'rc-sub-ip mono' }, s.device_ip) : null),
        status: h('span', { class: 'rc-st ' + (s.unlimited ? 'new' : s.remaining_bytes > 0 ? 'live' : 'done') }, s.unlimited ? T('Unlimited::2') : T('left ') + size(s.remaining_bytes)),
        stats: [
          ['↓ ' + liveSpeed(s.live_download_bps), T('Down'), 'down'],
          ['↑ ' + liveSpeed(s.live_upload_bps), T('Up'), 'up'],
          [size(Number(s.download_bytes || 0) + Number(s.upload_bytes || 0)), T('Usage')],
        ] })))
        : h('div', { class: 'card' }, empty('wifi', T('Nobody is online'), T('As soon as someone signs in with a card or account, they\'ll show up here')))],
    };
  },

  async stats(seg, sub) {
    if (seg === 'ledger' && sub === 'new' && can('owner')) return entryForm();
    if (seg === 'ledger' && sub === 'fixed' && can('owner')) return fixedForm();
    if (seg === 'ledger') return moneyPage();
    return statsPage(seg);
  },

  // Old links (المزيد) keep working: money moved under the statistics tab, the rest under settings.
  async more(sub, id) {
    const to = sub === 'money' ? 'stats/ledger' + (id ? '/' + id : '') : 'settings' + (sub ? '/' + sub + (id ? '/' + id : '') : '');
    location.replace('#' + to); return { title: '', body: [] };
  },

  async networks() {
    if (!fas.on) { location.replace('#home'); return { title: '', body: [] }; }
    await loadNetworks();
    return { title: T('Networks'), sub: T('Choose the network you want to manage'), back: 'home', body: [networkList()] };
  },

  async settings(sub, id) {
    if (sub === 'packages') { location.replace('#cards/packages' + (id ? '/' + id : '')); return { title: '', body: [] }; }
    if (sub === 'bans' && id === 'new') return banForm();
    if (sub === 'admins' && id === 'new') return adminForm();
    if (sub === 'password') return passwordForm();
    if (sub === 'portal') return portalForm();
    if (sub === 'family') return familyForm();
    if (sub === 'design') return designPage();
    if (sub && MORE[sub]) return MORE[sub]();
    const links = [['portal', T('Sign-in page'), 'wifi', T('Network name and scrolling banner')], ['design', T('Card design'), 'print', T('Background, colours and logo for printing')], ['family', T('Family filter'), 'shield', T('Blocks adult sites and forces safe search')], ['bans', T('Blocked devices'), 'ban', T('Devices that can\'t join the network')], ['system', T('Router status'), 'cpu', T('Memory, storage and cloud')],
      can('owner') && ['admins', T('Admins'), 'shield', T('Who can open the dashboard')],
      can('owner') && !fas.on && ['wan', T('Internet (WAN)'), 'bolt', T('PPPoE, DHCP or static IP internet setup')],
      can('owner') && !fas.on && ['wireless', T('Wireless (Wi-Fi)'), 'wifi', T('2.4 GHz & 5 GHz Wi-Fi name, password and channel')],
      can('owner') && !fas.on && ['admin-macs', T('Admin devices (MAC)'), 'pc', T('Devices allowed to open SSH, LuCI and this dashboard')]].filter(Boolean);
    return {
      title: T('Settings'), back: 'home',
      body: [
        h('div', { class: 'list' }, h('div', { class: 'item static' }, h('span', { class: 'badge' }, me.username.slice(0, 1).toUpperCase()),
          h('span', { class: 'grow' }, h('span', { class: 't ltr' }, me.username), h('span', { class: 's' }, ROLE[me.role] + (entity.name ? ' · ' + entity.name : ''))))),
        group_(T('Network'), h('div', { class: 'list' }, links.map(([id, t, ic, s]) => h('a', { class: 'item', href: '#settings/' + id },
          h('span', { class: 'badge' }, icon(ic, 20)), h('span', { class: 'grow' }, h('span', { class: 't' }, t), h('span', { class: 's' }, s)), h('span', { class: 'chev' }, icon('chev', 18)))))),
        group_(T('Language'), h('div', { class: 'card lang-pick' }, options(LANGS.map((l) => [l.code, h('span', { lang: l.code, dir: l.dir }, l.name)]), lang, (c) => { if (c !== lang) setLang(c); }))),
        group_(T('App'), h('div', { class: 'list' }, h('a', { class: 'item', href: '#settings/app' }, h('span', { class: 'badge' }, icon('phone', 20)),
          h('span', { class: 'grow' }, h('span', { class: 't' }, T('Mobile app')), h('span', { class: 's' }, standalone() ? T('Installed and running as an app') : T('Optional: install the dashboard as an app on your home screen'))), h('span', { class: 'chev' }, icon('chev', 18))))),
        group_(T('Connection mode'), h('div', { class: 'list' },
          h('div', { class: 'item static' }, h('span', { class: 'badge ' + (fas.isLocalFAS ? 'local-fas' : fas.on ? 'fas' : 'ok') }, icon(fas.isLocalFAS ? 'shield' : fas.on ? 'sync' : 'home', 20)),
            h('span', { class: 'grow' }, h('span', { class: 't' }, fas.isLocalFAS ? T('You\'re on Local FAS now') : fas.on ? T('You\'re on FAS now') : T('You\'re on local now')),
              h('span', { class: 's' }, fas.isLocalFAS ? T('Router UI with cloud data through bagod') : fas.on ? T('Through the cloud, from anywhere. Numbers can lag up to 30 seconds') : T('From the router itself, with live numbers'))), modePill()),
          fas.on && h('button', { type: 'button', class: 'item', onclick: switchMode }, h('span', { class: 'badge' }, icon('home', 20)),
            h('span', { class: 'grow' }, h('span', { class: 't' }, T('Switch to local')),
              h('span', { class: 's' }, T('When you\'re on the router\'s network: faster, with live numbers'))), h('span', { class: 'chev' }, icon('chev', 18))),
          !fas.isLocalFAS && fas.canLocalFAS && h('button', { type: 'button', class: 'item', onclick: () => pickMode('local_fas') }, h('span', { class: 'badge local-fas' }, icon('shield', 20)),
            h('span', { class: 'grow' }, h('span', { class: 't' }, T('Switch to Local FAS')),
              h('span', { class: 's' }, T('Router UI with cloud data through bagod'))), h('span', { class: 'chev' }, icon('chev', 18))),
          !fas.hosted && (externalFasUrl()
            ? h('button', { type: 'button', class: 'item', onclick: () => pickMode('fas') }, h('span', { class: 'badge fas' }, icon('sync', 20)),
              h('span', { class: 'grow' }, h('span', { class: 't' }, T('Switch to FAS')),
                h('span', { class: 's' }, T('When you\'re away from the router: through the cloud'))), h('span', { class: 'chev' }, icon('chev', 18)))
            : h('div', { class: 'item static' }, h('span', { class: 'badge' }, icon('sync', 20)),
              h('span', { class: 'grow' }, h('span', { class: 't' }, T('Switch to FAS')), h('span', { class: 's' }, T('Set cloud.fas_url or open the external FAS dashboard once from this device'))))),
          fas.on && h('a', { class: 'item', href: '#networks' }, h('span', { class: 'badge' }, icon('wifi', 20)),
            h('span', { class: 'grow' }, h('span', { class: 't' }, T('Switch network')), h('span', { class: 's' }, fas.networks.length + T(' networks on this account'))), h('span', { class: 'chev' }, icon('chev', 18))))),
        group_(T('Your account'), h('div', { class: 'list' },
          h('a', { class: 'item', href: '#settings/password' }, h('span', { class: 'badge' }, icon('key', 20)), h('span', { class: 'grow t' }, T('Change password')), h('span', { class: 'chev' }, icon('chev', 18))),
          h('button', { type: 'button', class: 'item', onclick: async () => { await call('POST', '/auth/logout', {}).catch(() => {}); showLogin(); } },
            h('span', { class: 'badge' }, icon('out', 20)), h('span', { class: 'grow t' }, T('Sign out'))))),
      ],
    };
  },
};

// ---------- archive (no delete): batches and packages can be archived and brought back ----------
// Archived ones only leave the lists; their cards keep working and the statistics keep them.
const allBatches = () => call('GET', '/batches?archived=1');
const allPackages = () => call('GET', '/packages?archived=1');
const archBtn = (on, onclick) => btn(on ? T('Restore from archive') : T('Archive it'), onclick, on ? 'soft' : 'plain', on ? 'sync' : 'box');
const archLink = (href, n, what) => h('a', { class: 'archlink', href: '#' + href }, h('span', { class: 'badge' }, icon('box', 20)),
  h('span', { class: 'grow' }, h('span', { class: 't' }, T('Archive')), h('span', { class: 's' }, n ? counted(n, what[0], what[1], what[2], what[3]) + T(' Archived') : T('Nothing archived'))), h('span', { class: 'chev' }, icon('chev', 18)));
async function archiveBatch(b, on) {
  if (on && !(await ask(T('The batch will leave the batches list and go to the archive. Its cards keep working, statistics aren\'t affected, and you can restore it any time.'), { title: T('Archive the batch?'), ok: T('Archive it'), danger: false }))) return;
  await act(() => call('POST', '/batches/' + b.id + '/archive', { archived: on }), on ? T('Batch archived') : T('Batch restored'), on ? 'cards' : 'cards/batch/' + b.id);
}
async function archivePackage(p, on) {
  if (on && !(await ask(T('The package will leave the choices and go to the archive. Its existing cards keep working, statistics aren\'t affected, and you can restore it any time.'), { title: T('Archive the package?'), ok: T('Archive it'), danger: false }))) return;
  await act(() => call('PUT', '/packages/' + p.id, { ...p, archived: on }), on ? T('Package archived') : T('Package restored'), on ? 'cards/packages' : 'cards/packages/' + p.id);
}
async function archivePage(kind) {
  if (kind === 'batches') {
    const [all, packages] = await Promise.all([call('GET', '/batches?archived=1'), allPackages().catch(() => [])]);
    const list = (all || []).filter((b) => b.archived);
    const pn = Object.fromEntries(packages.map((p) => [p.id, p.name]));
    return { title: T('Archived batches'), sub: list.length ? counted(list.length, T('1 batch'), T('2 batches'), T('batches::2'), T('batches')) : '', back: 'cards',
      body: [list.length ? h('div', { class: 'rlist arch' }, list.map((b) => batchCard(b, pn[b.package_id], { tone: 'gray',
        acts: [h('a', { class: 'btn plain sm', href: '#cards/batch/' + b.id }, T('Open')), can('operator') && btn(T('Restore'), () => archiveBatch(b, false), 'soft sm', 'sync')] })))
        : h('div', { class: 'card' }, empty('box', T('The archive is empty'), T('Batches you archive come here, and you can restore them any time')))] };
  }
  const [pk, bs] = await Promise.all([allPackages(), allBatches().catch(() => [])]), list = pk.filter((p) => p.archived);
  return { title: T('Archived packages'), sub: list.length ? counted(list.length, T('1 package'), T('2 packages'), T('packages::2'), T('packages')) : '', back: 'cards/packages',
    body: [list.length ? h('div', { class: 'rlist arch' }, list.map((p) => packageCard(p, bs.filter((b) => b.package_id === p.id), { tone: 'gray',
      acts: [h('a', { class: 'btn plain sm', href: '#cards/packages/' + p.id }, T('Open')), can('operator') && btn(T('Restore'), () => archivePackage(p, false), 'soft sm', 'sync')] })))
      : h('div', { class: 'card' }, empty('box', T('The archive is empty'), T('Packages you archive come here, and you can restore them any time')))] };
}

// ---------- cards ----------
// Number box with − / + and an optional unit; any value in [min,max] is allowed.
function stepper(value, { min, max, step = 1, unitLabel, onchange }) {
  const input = numIn(value, { inputmode: 'numeric', step, min, max });
  const set = (v) => { v = Math.min(max, Math.max(min, Math.round(Number(v) || min))); input.value = v; onchange(v); };
  input.addEventListener('change', () => set(input.value));
  input.addEventListener('input', () => { const v = Number(input.value); if (v >= min && v <= max) onchange(Math.round(v)); });
  const wrap = h('div', { class: 'stepper' },
    h('button', { type: 'button', 'aria-label': T('Less'), onclick: () => set(Number(input.value) - step) }, '−'),
    unitLabel ? unit(input, unitLabel) : input,
    h('button', { type: 'button', 'aria-label': T('More'), onclick: () => set(Number(input.value) + step) }, '+'));
  wrap.set = (v) => { input.value = v; };
  return wrap;
}
const section = (title, ...kids) => h('section', { class: 'box section' }, h('h3', {}, title), ...kids);
const UNITS = { day: [1, T('1 day')], week: [7, T('Week')], month: [30, T('Month')] };

async function issuePage() {
  const [all, batches] = await Promise.all([call('GET', '/packages'), allBatches().catch(() => [])]);
  const packages = all.filter((p) => !p.archived);
  // Automatic name «batch N»: the next number after the batches already made.
  const nextNo = Math.max(batches.length, ...batches.map((b) => Number((/^batch (\d+)$/i.exec(b.name || '') || [0, 0])[1]))) + 1;
  if (!packages.length) return { title: T('New cards'), back: 'cards', body: [h('div', { class: 'card' }, empty('box', T('You need a package first'), T('A card takes its speed, limit and price from its package')), link(T('Create a package'), 'cards/packages/new', 'block'))] };
  const d = mem.get('issue', { pkg: '', count: 20, len: 12, valid: 1, vunit: 'month', open: true, name: '' });
  if (d.days && !d.vunit) { d.valid = d.days; d.vunit = 'day'; }
  if (!packages.some((p) => p.id === d.pkg)) d.pkg = packages[0].id;
  const pkgOf = () => packages.find((p) => p.id === d.pkg);
  // The card's price is the package's (shown, not editable). The batch only has a cost.
  const cost = { amount: 0, cat: mem.get('issue.cost', { cat: 'printing' }).cat };
  const summary = h('p', { class: 'recap' });
  const validDays = () => (d.open ? 3650 : Math.min(3650, d.valid * UNITS[d.vunit][0]));
  let recap = () => {
    summary.textContent = '«' + (name.value.trim() || 'batch ' + nextNo) + T('»: will create ') + cards(d.count) + T(' of «') + pkgOf().name + T('» at a selling price of ') + money(pkgOf().price_minor) + T(' per card (from the package), each card ') + digits(d.len) +
      (d.open ? T(', with no validity limit.') : T(', valid for ') + counted(d.valid, UNITS[d.vunit][1], { day: T('2 days'), week: T('2 weeks'), month: T('2 months') }[d.vunit], { day: T('days'), week: T('weeks'), month: T('months') }[d.vunit], UNITS[d.vunit][1]) + '.')
      + (cost.amount > 0 ? T(' Batch cost ') + amt(Math.round(cost.amount * 100)) + ' (' + CCAT[cost.cat] + T('), that\'s ') + amt(Math.round(cost.amount * 100 / d.count)) + T(' per card, and it will be recorded as an expense.') : T(' No cost.'));
    priceNote.textContent = money(pkgOf().price_minor);
  };

  const priceNote = h('b', { class: 'num' });
  const costIn = numIn('', { min: 0, placeholder: '0' });
  costIn.addEventListener('input', () => { cost.amount = Number(costIn.value || 0); recap(); });
  const costCat = options(Object.entries(CCAT), cost.cat, (v) => { cost.cat = v; recap(); });
  const countBox = stepper(d.count, { min: 1, max: 1000, step: 10, unitLabel: T('cards'), onchange: (v) => { d.count = v; quick.set(v); recap(); } });
  const quick = options([10, 20, 50, 100, 200, 500].map((n) => [n, String(n)]), d.count, (n) => { d.count = n; countBox.set(n); recap(); });
  const lenBox = stepper(d.len, { min: 4, max: 16, unitLabel: T('digits'), onchange: (v) => { d.len = v; lenQuick.set(v); recap(); } });
  const lenQuick = options([4, 8, 12, 16].map((n) => [n, String(n)]), d.len, (n) => { d.len = n; lenBox.set(n); recap(); });
  const validBox = stepper(d.valid, { min: 1, max: 365, onchange: (v) => { d.valid = v; recap(); } });
  const unitPick = options(Object.entries(UNITS).map(([k, [, l]]) => [k, l]), d.vunit, (k) => { d.vunit = k; recap(); });
  const validWrap = h('div', { class: 'group' }, validBox, unitPick);
  const openSw = switchRow(T('No validity limit'), T('The card stays valid until someone uses it'), d.open, (v) => { d.open = v; validWrap.hidden = v; recap(); });
  validWrap.hidden = d.open;
  const name = h('input', { dir: 'auto', value: 'batch ' + nextNo, maxlength: 80 });
  const err = errBox();
  const submit = btn(T('Create the cards'), async () => {
    if (!(d.count >= 1 && d.count <= 1000)) { err.textContent = T('The number of cards is from 1 to 1000'); return; }
    if (!(cost.amount >= 0)) { err.textContent = T('The cost isn\'t valid'); return; }
    if (!name.value.trim()) name.value = 'batch ' + nextNo;
    submit.disabled = true; err.textContent = '';
    try {
      const r = await call('POST', '/batches', { package_id: d.pkg, name: name.value.trim(), count: d.count, code_length: d.len, valid_days: validDays(),
        cost: { amount_minor: Math.round(cost.amount * 100), category: cost.cat } });
      mem.set('issue.cost', { cat: cost.cat });
      mem.set('issue', { pkg: d.pkg, count: d.count, len: d.len, valid: d.valid, vunit: d.vunit, open: d.open });
      cache.issued = r.result;
      if (r.result.cost_error) toast(T('The cards were created, but the cost wasn\'t recorded: ') + msg(new Error(r.result.cost_error)));
      go('cards/done/' + r.result.batch.id);
    } catch (e) { submit.disabled = false; err.textContent = msg(e); }
  }, 'block', 'check');
  const tick = confirmTick(submit);
  const recap0 = recap;
  recap = () => { recap0(); tick.reset(); };
  name.addEventListener('input', () => recap());
  recap();

  return {
    title: T('New cards'), back: 'cards',
    body: [
      section(T('Package'), packagePicker(packages, d.pkg, (v) => { d.pkg = v; recap(); }),
        h('div', { class: 'pricefix' }, icon('coin', 18), h('span', { class: 'grow' }, T('Card selling price')), priceNote, h('small', {}, T('From the package')))),
      section(T('Number of cards'), countBox, quick),
      section(T('Card number'), field(T('Number of digits'), h('div', { class: 'group' }, lenBox, lenQuick), T('4 to 16 digits; more digits are harder to guess'))),
      section(T('Validity'), h('div', { class: 'box-in' }, openSw), validWrap, h('p', { class: 'hint' }, T('How long the card stays valid before its first use. The usage time itself comes from the package.'))),
      section(T('Batch name'), field(T('Name'), name, T('Filled in automatically with the next number; you can change it'))),
      section(T('Batch cost'), field(T('Total cost'), unit(costIn, cur()), T('Optional: what this batch cost you (printing, service cost…). It\'s recorded as an expense in the statistics and doesn\'t change the card price.')), costCat),
      h('div', { class: 'recap-box' }, h('b', {}, T('Summary')), summary, h('small', { class: 'hint' }, T('Your choices will be remembered for next time.')), tick),
      err,
    ],
    bar: [submit],
  };
}

// The one bottom sheet in the app: pick a package, with search.
function packagePicker(packages, value, onpick) {
  const face = h('button', { type: 'button', class: 'picker', 'aria-haspopup': 'dialog' });
  const drawFace = () => {
    const p = packages.find((x) => x.id === value);
    face.replaceChildren(h('span', { class: 'badge' }, icon('box', 20)), h('span', { class: 'grow' }, h('b', {}, p.name), h('small', {}, pkgLine(p))), h('span', { class: 'price' }, money(p.price_minor)), h('span', { class: 'chev' }, icon('chev', 18)));
  };
  face.addEventListener('click', () => {
    const q = h('input', { type: 'search', placeholder: T('Find a package') });
    const listBox = h('div', { class: 'scroll' });
    const close = () => { scrim.remove(); document.removeEventListener('keydown', esc); face.focus(); };
    const esc = (e) => { if (e.key === 'Escape') close(); };
    const draw = () => {
      const v = q.value.trim().toLowerCase();
      const f = packages.filter((p) => !v || p.name.toLowerCase().includes(v) || pkgLine(p).includes(v));
      listBox.replaceChildren(...(f.length ? f.map((p) => h('button', { type: 'button', class: 'choice' + (p.id === value ? ' on' : ''), onclick: () => { value = p.id; onpick(p.id); drawFace(); close(); } },
        h('span', { class: 'dot' }), h('span', { class: 'grow' }, h('b', {}, p.name), h('small', {}, pkgLine(p))), h('span', { class: 'price' }, money(p.price_minor))))
        : [h('div', { class: 'empty' }, T('No package with this name'))]));
    };
    q.addEventListener('input', draw); draw();
    const sheet = h('div', { class: 'sheet', role: 'dialog', 'aria-modal': 'true', 'aria-label': T('Choose the package') },
      h('div', { class: 'grab' }), h('div', { class: 'head' }, h('h2', {}, T('Choose the package')), h('button', { type: 'button', class: 'iconbtn', 'aria-label': T('Close'), onclick: () => close() }, '×')),
      h('div', { class: 'search' }, icon('search', 20), q), listBox);
    const scrim = h('div', { class: 'scrim', onclick: (e) => { if (e.target === scrim) close(); } }, sheet);
    document.body.append(scrim); document.addEventListener('keydown', esc);
  });
  drawFace();
  return face;
}

async function donePage(batchId) {
  batchId = Number(batchId);
  let data = cache.issued && cache.issued.batch.id === batchId ? cache.issued : null;
  if (!data) {
    const b = (await allBatches()).find((x) => x.id === batchId);
    if (!b) throw new Error('not_found');
    data = { batch: b, vouchers: await call('GET', '/batches/' + batchId + '/codes') };
  }
  const { batch, vouchers } = data;
  return {
    title: bname(batch), back: 'cards',
    body: [
      h('div', { class: 'done' }, h('div', { class: 'tick' }, icon('check', 44)), h('h2', {}, T('Created ') + cards(vouchers.length)), h('p', { class: 'muted' }, money(batch.price_minor) + T(' per card · print them now, or later from the batch'))),
      h('div', { class: 'codes' }, vouchers.slice(0, 300).map((c) => h('span', { class: 'code' }, group(c.code)))),
    ],
    bar: [link(T('Print them'), 'cards/batch/' + batch.id + '/print', '', 'print'), btn(T('Copy all'), () => copy(vouchers), 'soft', 'copy'), link(T('Open the batch'), 'cards/batch/' + batch.id, 'plain')],
  };
}
async function copy(list) {
  try { await navigator.clipboard.writeText(list.map((c) => c.code).join('\n')); toast(T('Copied ') + cards(list.length)); } catch { toast(T('Copying isn\'t available in this browser')); }
}

// ---------- detail kit: hero, sections, spec chips, copy rows, sensitive actions (bash-app detail screens) ----------
// A rich list card: head (icon, title, line, status), chips, an optional usage meter and a stats strip.
function rcard({ href, ic, letter, tone = 'blue', title, sub, status, chips = [], meter: m, stats = [], acts }) {
  const bar = m && h('i'); if (bar) bar.style.width = pctOf(m.used, m.total) + '%';
  const body = [
    h('div', { class: 'rc-head' }, h('span', { class: 'rc-ic' }, letter || icon(ic, 22)),
      h('span', { class: 'rc-title' }, h('b', {}, title), sub && h('small', {}, sub)), status || null, href && h('span', { class: 'chev' }, icon('chev', 18))),
    chips.filter(Boolean).length ? h('div', { class: 'rc-chips' }, chips.filter(Boolean).map(([ci, t, cls]) => h('span', { class: 'rc-chip ' + (cls || '') }, icon(ci, 14), t))) : null,
    m ? h('div', { class: 'rc-meter' + (m.used >= m.total && m.total ? ' full' : '') }, h('div', { class: 'rc-mt' }, h('span', {}, m.label), h('b', {}, pctOf(m.used, m.total) + '%')), h('span', { class: 'rc-bar' }, bar)) : null,
    stats.length ? h('div', { class: 'rc-stats' }, stats.map(([v, l, cls]) => h('div', { class: cls || '' }, h('span', {}, l), h('b', { class: 'num' }, v)))) : null,
    acts ? h('div', { class: 'rc-acts' }, acts) : null,
  ];
  return h(href ? 'a' : 'div', { class: 'rcard tone-' + tone + (status ? '' : ''), ...(href ? { href: '#' + href } : {}) }, ...body);
}
const rstate = (used, total, active = true) => !active ? h('span', { class: 'rc-st off' }, T('Paused::2'))
  : total && used >= total ? h('span', { class: 'rc-st done' }, T('Used up')) : used ? h('span', { class: 'rc-st live' }, T('Active::2')) : h('span', { class: 'rc-st new' }, T('New'));
const profit = (n) => (n < 0 ? '- ' : '') + amt(Math.abs(n));
function batchCard(b, pkgName, opts = {}) {
  const income = b.used_count * b.price_minor, cost = b.cost_minor || 0;
  return rcard({ href: opts.acts ? null : 'cards/batch/' + b.id, ic: 'card', tone: opts.tone || 'blue', title: opts.title || bname(b),
    sub: [b.id && '#' + b.id, pkgName && T('Package «') + pkgName + '»', money(b.price_minor) + T(' per card'), ago(b.created_at)].filter(Boolean).join(' · '),
    status: opts.acts ? null : rstate(b.used_count, b.voucher_count, b.active !== false),
    meter: { used: b.used_count, total: b.voucher_count, label: T('Used ') + b.used_count + T(' of ') + cards(b.voucher_count) },
    stats: [[amt(income), T('Income')], [cost ? amt(cost) : '—', T('Cost')], [profit(income - cost), T('Profit'), income - cost < 0 ? 'bad' : 'ok']], acts: opts.acts });
}
function packageCard(p, mine, opts = {}) {
  const total = mine.reduce((a, b) => a + b.voucher_count, 0), used = mine.reduce((a, b) => a + b.used_count, 0);
  return rcard({ href: opts.acts ? null : 'cards/packages/' + p.id, ic: 'box', tone: opts.tone || 'violet', title: p.name,
    sub: [p.id && '#' + p.id, mine.length ? counted(mine.length, T('1 batch'), T('2 batches'), T('batches::2'), T('batches')) : T('No cards from it yet')].filter(Boolean).join(' · '),
    status: h('span', { class: 'rc-price' }, money(p.price_minor)),
    chips: [['down', p.limit_bytes ? size(p.limit_bytes) : T('Unlimited')], ['bolt', speed(p.download_bps)], ['clock', p.duration_seconds ? dur(p.duration_seconds) : T('No time limit')], p.schedule && p.schedule.length ? ['clock', T('Scheduled'), 'warn'] : null],
    meter: total ? { used, total, label: T('sold ') + used + T(' of ') + cards(total) + T(' · income ') + amt(used * p.price_minor) } : null, acts: opts.acts });
}
const TONES = ['blue', 'green', 'amber', 'violet'];

const pctOf = (a, b) => Math.max(0, Math.min(100, Math.round((Number(a) / Math.max(1, Number(b))) * 100)));
// Progress meter: "used of limit" with the percentage; light = inside the blue hero.
function meter(used, limit, { label = T('Usage'), fmt = size, light = false, usedWord = T('used'), none = T('Unlimited') } = {}) {
  const cls = 'meter' + (light ? ' light' : '');
  if (!limit) return h('div', { class: cls }, h('div', { class: 'm-top' }, h('span', {}, label), h('b', { class: 'num' }, fmt(used))), h('div', { class: 'm-foot' }, h('span', {}, none)));
  const p = pctOf(used, limit), bar = h('i');
  bar.style.width = p + '%';
  return h('div', { class: cls + (p >= 90 ? ' hot' : '') },
    h('div', { class: 'm-top' }, h('span', {}, label), h('b', { class: 'num' }, p + '%')),
    h('div', { class: 'm-track' }, bar),
    h('div', { class: 'm-foot' }, h('span', {}, usedWord + ' ', h('b', { class: 'num' }, fmt(used))), h('span', {}, T('of '), h('b', { class: 'num' }, fmt(limit)))));
}
async function copyText(text, ok = T('Copied')) {
  try { await navigator.clipboard.writeText(text); toast(ok); } catch { toast(T('Copying isn\'t available in this browser')); }
}
// Detail hero: icon or avatar, a small kicker, the big title (or a card code with a copy button), status, meter, numbers.
function dhero({ ic, avatar, kicker, title, code, sub, status, live, m, stats }) {
  const mark = avatar ? h('span', { class: 'dh-mark avatar' }, avatar) : h('span', { class: 'dh-mark' }, icon(ic, 26));
  const head = code
    ? h('div', { class: 'dh-code' }, h('b', { class: 'num ltr' }, group(code)), h('button', { type: 'button', class: 'dh-copy', 'aria-label': T('Copy the number'), onclick: () => copyText(code, T('Card number copied')) }, icon('copy', 18)))
    : h('h2', { class: 'dh-title' }, title);
  return h('section', { class: 'dhero' },
    h('div', { class: 'dh-top' }, mark,
      h('div', { class: 'grow' }, h('span', { class: 'dh-kicker' }, live && h('i', { class: 'dot' }), kicker), !code && head, sub && h('span', { class: 'dh-sub' }, sub)),
      status || null),
    code ? head : null,
    m || null,
    stats && h('div', { class: 'dh-stats' }, stats.filter(Boolean).map(([v, l]) => h('div', {}, h('b', { class: 'num' }, v), h('span', {}, l)))));
}
// A titled section card (icon + title, optional link/button on the other side).
const sec = (title, ic, end, ...kids) => h('section', { class: 'dsec' },
  h('div', { class: 'dsec-h' }, h('span', { class: 'dsec-ic' }, icon(ic, 18)), h('h3', {}, title), end || null), ...kids);
const spec = (ic, label, value, tone) => h('div', { class: 'spec' + (tone ? ' ' + tone : '') }, h('span', { class: 'sp-ic' }, icon(ic, 18)), h('span', { class: 'sp-l' }, label), h('b', {}, value));
const specs = (...items) => h('div', { class: 'specs' }, items.filter(Boolean));
const copyRow = (ic, label, value) => h('div', { class: 'crow' }, h('span', { class: 'sp-ic' }, icon(ic, 18)),
  h('span', { class: 'grow' }, h('span', { class: 'sp-l' }, label), h('b', { class: 'mono' }, value || '—')),
  value && h('button', { type: 'button', class: 'iconbtn sm', 'aria-label': T('Copy'), onclick: () => copyText(value) }, icon('copy', 17)));
const dangerZone = (...kids) => kids.some(Boolean) && h('section', { class: 'dsec danger-zone' },
  h('div', { class: 'dsec-h' }, h('span', { class: 'dsec-ic' }, icon('alert', 18)), h('h3', {}, T('Sensitive actions'))), h('div', { class: 'dz-acts' }, kids.filter(Boolean)));
const heroPill = (text, tone = '') => h('span', { class: 'hpill ' + tone }, text);
function left(t) {
  if (!t || String(t).startsWith('0001')) return '—';
  const m = Math.round((new Date(t) - Date.now()) / 60000);
  if (m <= 0) return T('Used up');
  if (m < 60) return counted(m, T('1 minute'), T('2 minutes'), T('minutes'), T('1 minute'));
  const hr = Math.round(m / 60);
  return hr < 48 ? hours(hr) : days(Math.round(hr / 24));
}
const TONE = { active: 'ok', unused: '', ready: '', paused: 'warn', revoked: 'bad', exhausted: 'bad', expired: 'bad' };
const statePill = (s) => heroPill((STATE[s] || [s])[0], TONE[s] || '');
const devIcon = (t) => (t === 'mobile' || !DTYPE[t] ? 'phone' : t);

async function costForm(id) {
  id = Number(id);
  const b = (await allBatches()).find((x) => x.id === id);
  if (!b) throw new Error('not_found');
  let cat = mem.get('issue.cost', { cat: 'printing' }).cat;
  const amount = numIn('', { min: 0, placeholder: '0' });
  const note = h('input', { placeholder: T('Cost::2 ') + b.name, maxlength: 200 });
  const err = errBox();
  return {
    title: T('Batch cost'), sub: bname(b), back: 'cards/batch/' + id,
    body: [h('div', { class: 'form' },
      b.cost_minor ? h('p', { class: 'insight' }, icon('coin', 18), h('span', {}, T('already recorded for it ') + amt(b.cost_minor) + T('. What you enter will be added to it.'))) : null,
      field(T('Amount'), unit(amount, cur()), T('The total cost for the batch, not per card')),
      field(T('Type::2'), options(Object.entries(CCAT), cat, (v) => { cat = v; })),
      field(T('Note'), note, T('Optional')),
      h('p', { class: 'hint' }, T('Recorded as today\'s expense in finance, and doesn\'t change the card\'s selling price. If you make a mistake, delete it from «All expenses».')), err)],
    bar: [btn(T('Record the cost'), async () => {
      const a = Math.round(Number(amount.value) * 100);
      if (!(a > 0)) { err.textContent = T('Enter the amount'); return; }
      await act(() => call('POST', '/batches/' + id + '/cost', { amount_minor: a, category: cat, note: note.value.trim() }), T('Cost recorded'), 'cards/batch/' + id);
    }, '', 'check')],
  };
}

async function batchPage(id) {
  id = Number(id);
  const op = can('operator');
  const [batches, list, codes, packages] = await Promise.all([allBatches(), call('GET', '/vouchers?limit=1000&batch=' + encodeURIComponent(id)),
    op ? call('GET', '/batches/' + encodeURIComponent(id) + '/codes').catch(() => []) : [], allPackages().catch(() => [])]);
  const b = batches.find((x) => x.id === id);
  if (!b) throw new Error('not_found');
  const p = packages.find((x) => x.id === b.package_id);
  const byId = Object.fromEntries(codes.map((c) => [c.id, c.code]));
  for (const v of list) { v.code = byId[v.id]; cache.vouchers[v.id] = v; }
  const count = (st) => list.filter((v) => st.includes(v.state)).length;
  const fresh = count(['unused']), live = count(['active']), done = list.length - fresh - live;
  const box = h('div');
  const show = (f) => {
    const pick = f === 'all' ? list : list.filter((v) => (f === 'unused' ? v.state === 'unused' : f === 'active' ? v.state === 'active' : !['unused', 'active'].includes(v.state)));
    box.replaceChildren(pick.length ? h('div', { class: 'list' }, pick.map(voucherItem)) : h('div', { class: 'card empty' }, T('No cards here')));
  };
  show('all');
  return {
    title: T('Batch details'), back: b.archived ? 'cards/archive' : 'cards',
    body: [
      dhero({ ic: 'card', kicker: T('batches') + (p ? T(' of «') + p.name + '»' : '') + (b.archived ? T(' · archived') : ''), title: bname(b), sub: [b.id && '#' + b.id, cards(b.voucher_count) + T(' · created ') + date(b.created_at)].filter(Boolean).join(' · '),
        status: heroPill(money(b.price_minor)),
        m: meter(b.used_count, b.voucher_count, { label: T('Usage rate'), fmt: (n) => cards(n), light: true, usedWord: T('Used') }),
        stats: [[b.voucher_count, T('All cards')], [b.used_count, T('Used::2')], [amt(b.used_count * b.price_minor), T('Income')], [amt(b.cost_minor || 0), T('Cost')]] }),
      sec(T('Batch accounts'), 'coin', op && h('a', { class: 'dsec-link', href: '#cards/batch/' + id + '/cost' }, b.cost_minor ? T('Add a cost') : T('Record the cost')), specs(b.id && spec('card', T('Batch ID'), '#' + b.id), spec('coin', T('Card selling price (from the package)'), money(b.price_minor)), spec('print', T('Batch cost'), b.cost_minor ? amt(b.cost_minor) : T('None')),
        spec('box', T('Cost per card'), b.cost_minor ? amt(Math.round(b.cost_minor / Math.max(1, b.voucher_count))) : '—'),
        spec('chart', T('Profit so far'), (b.used_count * b.price_minor - (b.cost_minor || 0) < 0 ? '- ' : '') + amt(Math.abs(b.used_count * b.price_minor - (b.cost_minor || 0))), b.used_count * b.price_minor - (b.cost_minor || 0) < 0 ? 'bad' : 'ok'))),
      p && sec(T('Package'), 'box', h('a', { class: 'dsec-link', href: '#cards/packages/' + p.id }, T('Open the package')),
        specs(spec('down', T('Balance'), p.limit_bytes ? size(p.limit_bytes) : T('Unlimited')), spec('bolt', T('Speed'), speed(p.download_bps)),
          spec('clock', T('Duration'), p.duration_seconds ? dur(p.duration_seconds) : T('No time limit')), spec('coin', T('Card price'), money(b.price_minor)))),
      sec(T('Cards'), 'card', h('span', { class: 'dsec-count' }, cards(list.length)),
        options([['all', T('All ') + list.length], ['unused', T('New ') + fresh], ['active', T('Active::2 ') + live], ['done', T('Used up ') + done]], 'all', show)),
      box,
      op && h('section', { class: 'dsec' }, h('div', { class: 'dsec-h' }, h('span', { class: 'dsec-ic' }, icon('box', 18)), h('h3', {}, T('Archive'))),
        h('p', { class: 'dsec-empty' }, b.archived ? T('This batch is archived and hidden from the batches list. Its cards work normally.') : T('When you\'re done with this batch, archive it to keep the list tidy. The cards keep working and the statistics stay the same.')),
        archBtn(b.archived, () => archiveBatch(b, !b.archived))),
      can('owner') && dangerZone(
        btn(T('Delete batch'), async () => {
          if (!(await ask(T('This batch and all its cards will be deleted permanently, and any online devices using these cards will be disconnected. Continue?'), { title: T('Delete batch?'), ok: T('Delete batch'), danger: true }))) return;
          await act(() => call('DELETE', '/batches/' + b.id), T('Batch deleted'), b.archived ? 'cards/archive' : 'cards');
        }, 'danger', 'trash')),
    ],
    bar: op && [link(T('Print the cards'), 'cards/batch/' + id + '/print', '', 'print'), btn(T('Copy the numbers'), () => copy(codes), 'soft', 'copy')],
  };
}
function voucherItem(v) {
  cache.vouchers[v.id] = v;
  const used = v.limit_bytes ? pctOf(v.consumed_bytes, v.limit_bytes) : 0, bar = h('i');
  bar.style.width = used + '%';
  return h('a', { class: 'item vitem', href: '#cards/card/' + v.id },
    h('span', { class: 'grow' }, h('span', { class: 'row2' }, v.code ? h('span', { class: 't code' }, group(v.code)) : h('span', { class: 't' }, v.label), pill(v.state)),
      h('span', { class: 's' }, v.bound_mac ? h('span', { class: 'mono' }, v.bound_mac) : T('Not linked to a device'), ' · ' + size(v.consumed_bytes) + (v.limit_bytes ? T(' of ') + size(v.limit_bytes) : '')),
      v.limit_bytes && v.consumed_bytes ? h('span', { class: 'progress' }, bar) : null),
    h('span', { class: 'chev' }, icon('chev', 18)));
}
async function voucherPage(id) {
  const v = cache.vouchers[id];
  if (!v) { location.replace('#cards'); return { title: T('Cards'), body: [] }; }
  const p = (await allPackages().catch(() => [])).find((x) => x.id === v.package_id);
  const back = v.batch_id ? 'cards/batch/' + v.batch_id : 'cards/search';
  const st = (status, ok) => act(() => call('POST', '/vouchers/' + v.id + '/status', { status }), ok, back);
  const op = can('operator');
  const remain = v.limit_bytes ? Math.max(0, v.limit_bytes - v.consumed_bytes) : 0;
  return {
    title: T('Card details'), back,
    body: [
      dhero({ ic: 'card', kicker: v.label || T('cards'), code: v.code, title: v.code ? null : v.label, status: statePill(v.state),
        m: meter(v.consumed_bytes, v.limit_bytes, { light: true }),
        stats: [[v.limit_bytes ? size(remain) : T('Unlimited::2'), T('Balance left')], v.expires_at ? [left(v.expires_at), T('Time left')] : [p && p.duration_seconds ? dur(p.duration_seconds) : T('No time limit'), v.punched_at ? T('Time left') : T('Duration')], [money(v.price_minor), T('Price')]] }),
      sec(T('Device'), 'phone', null, v.bound_mac ? copyRow('wifi', T('Device address (MAC)'), v.bound_mac) : h('p', { class: 'dsec-empty' }, T('Nobody has used this card yet; the first device that signs in with it gets linked to it.'))),
      sec(T('Activity'), 'clock', null, specs(spec('clock', T('First use'), when(v.punched_at)), spec('alert', T('Ends'), when(v.expires_at)),
        spec('check', T('Valid until'), date(v.valid_until)), spec('down', T('used'), size(v.consumed_bytes)))),
      p && sec(T('Package'), 'box', h('a', { class: 'dsec-link', href: '#cards/packages/' + p.id }, p.name),
        specs(spec('down', T('Balance'), p.limit_bytes ? size(p.limit_bytes) : T('Unlimited')), spec('clock', T('Duration'), p.duration_seconds ? dur(p.duration_seconds) : T('No time limit')),
          spec('bolt', T('Download speed'), speed(p.download_bps)), spec('bolt', T('Upload speed'), speed(p.upload_bps)), schedSpec(p.schedule))),
      op && dangerZone(
        v.status === 'ready' && btn(T('Pause the card'), () => st('paused', T('Card paused')), 'plain', 'ban'),
        v.status === 'paused' && btn(T('Resume the card'), () => st('ready', T('Card resumed')), 'soft', 'check'),
        v.bound_mac && btn(T('Unlink from the device'), async () => (await ask(T('The card will be unlinked from this device and can be used on another one. Continue?'))) && act(() => call('POST', '/vouchers/' + v.id + '/reset-device', {}), T('Unlinked from the device'), back), 'plain', 'sync'),
        v.status !== 'revoked' && btn(T('Cancel the card permanently'), async () => (await ask(T('The card will be cancelled and can\'t be restored. Continue?'))) && st('revoked', T('Card cancelled')), 'danger', 'alert')),
    ],
  };
}

// ---------- card designer + printing ----------
// A design is saved on the router per package ('default' = every package without its own), images go
// to the router as files (assets) and the design names them. Everything is drawn by one function,
// ticket(), for the live preview, the style thumbnails and the printed sheets, so what you see is what prints.
const TPL = {
  grid_10: { cols: 5, rows: 2, o: 'land' },
  grid_15: { cols: 5, rows: 3, o: 'land' },
  grid_20: { cols: 5, rows: 4, o: 'land' },
  grid_25: { cols: 5, rows: 5, o: 'land' },
  grid_30: { cols: 5, rows: 6, o: 'port' },
  grid_40: { cols: 5, rows: 8, o: 'port' },
  grid_45: { cols: 5, rows: 9, o: 'port' },
  grid_50: { cols: 5, rows: 10, o: 'port' },
};
// printed card size in mm: the A4 page split into the grid, minus 5pt (1.76mm) on every side of each card, as the bash app does
const CARD_M = 2 * 5 * 25.4 / 72;
const cardMM = (t) => { const [W, H] = t.o === 'land' ? [297, 210] : [210, 297]; return [W / t.cols - CARD_M, H / t.rows - CARD_M]; };
const tplMM = (t) => { const [w, h] = cardMM(t); return Math.round(w) + '×' + Math.round(h) + T(' mm'); };
const tplRatio = (t) => { const [w, h] = cardMM(t); return w / h; };
const imgPx = (t) => { const r = tplRatio(t); return r >= 1 ? '1200 × ' + Math.round(1200 / r) : Math.round(1200 * r) + ' × 1200'; };
const COLORS = [['#0f1b2d', T('Navy')], ['#000000', T('Black')], ['#ffffff', T('White')], ['#d62839', T('Red')], ['#0d6f49', T('Green')], ['#1f6fb2', T('Blue')], ['#e07a00', T('Orange')], ['#c9a227', T('Gold')]];
// two backgrounds: a plain colour, or a picture (the picture stays saved while plain is picked)
const LOOKS = {
  plain: { title: T('Plain'), d: {} },
  photo: { title: T('Photo'), d: { accent: '#ffffff', band: false } },
};
const DESIGN = { v: 1, tpl: 'grid_20', look: 'plain', radius: 45, frame: false, frameW: 3, frameR: 12, bg: '', paper: '#ffffff', accent: '#1f6fb2', ink: '#0f1b2d', codeBg: '#ffffff', codeFrame: true, codeFw: 2, frameC: '', band: false, dim: 0, grad: false,
  size: 100, y: 70, showName: true, showInfo: true, showPrice: false, footer: '', logo: '',
  showTop: true, yTop: 10, kTop: 100, yInfo: 27, kInfo: 100, showFoot: true, yFoot: 93, kFoot: 100 };
// what can be dragged and tapped on the card: its place (y, 0 = top … 100 = bottom) and size (k, %)
const ELEMS = {
  top: { title: T('Package'), sub: T('Package name and logo'), on: 'showTop', y: 'yTop', k: 'kTop', ic: 'card' },
  info: { title: T('Quota'), sub: T('Size and duration'), on: 'showInfo', y: 'yInfo', k: 'kInfo', ic: 'chart' },
  code: { title: T('Code'), sub: T('Must be easy to read'), y: 'y', k: 'size', ic: 'key' },
  foot: { title: T('Details'), sub: T('Phone or shop name, and the price'), on: 'showFoot', y: 'yFoot', k: 'kFoot', ic: 'edit' },
};
const normDesign = (d) => { const x = { ...DESIGN, ...(d || {}) }; if (!TPL[x.tpl]) x.tpl = DESIGN.tpl; x.size = Math.min(140, Math.max(60, +x.size || 100)); x.y = Math.min(100, Math.max(0, Number.isFinite(+x.y) ? +x.y : (x.pos === 'center' ? 50 : 78))); x.dim = 0; x.footer = String(x.footer || '').slice(0, 40); if (x.look !== 'photo') x.look = 'plain';
  if (d && d.showTop === undefined && !d.showName && !d.logo) x.showTop = false;
  if (d && d.codeBg === undefined && d.plate) { x.codeFrame = d.plate === 'outline'; x.codeBg = d.plate === 'none' ? 'transparent' : '#ffffff'; }
  delete x.plate; x.band = false; if (!/^#[0-9a-f]{6}$/i.test(x.frameC || '')) x.frameC = x.accent; if (x.codeBg !== 'transparent' && !/^#[0-9a-f]{6}$/i.test(x.codeBg)) x.codeBg = '#ffffff'; x.codeFrame = !!x.codeFrame;
  for (const [k, lo, hi] of [['radius', 0, 100], ['frameW', 1, 10], ['frameR', 0, 30], ['codeFw', 1, 8], ['yTop', 0, 100], ['yInfo', 0, 100], ['yFoot', 0, 100], ['kTop', 60, 160], ['kInfo', 60, 160], ['kFoot', 60, 160]]) x[k] = Math.min(hi, Math.max(lo, Number.isFinite(+x[k]) ? +x[k] : DESIGN[k])); x.frame = !!x.frame; return x; };
const photoOf = (d) => (d.look === 'photo' && d.bg) || ''; // the picture stays saved while another look is picked
const assetUrl = (id) => (!id ? '' : id.startsWith('data:') ? id : API + '/assets/' + id);
// light or dark text on a colour (WCAG relative luminance)
const onColor = (hex) => { const n = parseInt(String(hex).slice(1), 16); const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
  const L = 0.2126 * f(n >> 16 & 255) + 0.7152 * f(n >> 8 & 255) + 0.0722 * f(n & 255); return L > 0.36 ? '#0f1b2d' : '#ffffff'; };

async function loadDesigns() {
  if (fas.on) return mem.get('designs', {}); // FAS: this device only (images live on the router)
  return (await call('GET', '/designs').catch(() => ({ designs: {} }))).designs || {};
}
const designFor = (all, pkg) => normDesign(all[pkg] || all[''] || legacyDesign(pkg));
function legacyDesign(pkg) { // print options this browser remembered before designs were saved on the router
  const o = mem.raw('print.' + pkg) || mem.raw('print.last'); if (!o) return null;
  try { const p = JSON.parse(o); return { tpl: p.tpl, ink: p.color && p.color !== '#000000' ? p.color : DESIGN.ink, showName: p.showName !== false }; } catch { return null; }
}
async function saveDesign(pkg, d) {
  if (fas.on) { const all = mem.get('designs', {}); if (d) all[pkg] = d; else delete all[pkg]; mem.set('designs', all); return; }
  await call('PUT', '/designs/' + (pkg || 'default'), d || {});
}
async function uploadImage(file, kind) {
  const data = await shrink(file, kind === 'logo' ? 480 : 1400, kind === 'logo' ? 'image/png' : 'image/jpeg');
  if (fas.on) return data;
  return (await call('POST', '/assets', { data })).id;
}

// One card. info = { name, line, price } from the package.
function ticket(code, d, info, blank, edit) {
  const t = h('div', { class: 'ticket tk' + (blank ? ' blank' : '') + (photoOf(d) ? ' has-img' : '') + (d.band ? ' band' : '') + (d.grad ? ' grad' : '') + (d.codeFrame ? ' code-framed' : '') });
  const s = t.style;
  s.setProperty('--paper', d.paper); s.setProperty('--accent', d.accent); s.setProperty('--ink', d.ink); s.setProperty('--on', onColor(d.paper));
  s.setProperty('--codek', d.size / 100); s.setProperty('--y', d.y); s.setProperty('--cr', d.radius / 100); s.setProperty('--fw', d.frameW); s.setProperty('--fr', d.frameR); s.setProperty('--ar', tplRatio(TPL[d.tpl])); s.setProperty('--cbg', d.codeBg); s.setProperty('--cfw', d.codeFw); s.setProperty('--fc', d.frameC); s.setProperty('--dim', d.dim / 100);
  if (photoOf(d)) s.backgroundImage = `url("${assetUrl(photoOf(d))}")`;
  if (d.frame) t.append(h('i', { class: 'tk-frame', 'aria-hidden': 'true' }));
  if (blank) return t;
  const el = (key, cls, ...kids) => { if (!kids.some(Boolean)) return '';
    const e = h('div', { class: 'tk-el ' + cls, 'data-el': key }, ...kids); e.style.setProperty('--y', d[ELEMS[key].y]); e.style.setProperty('--k', d[ELEMS[key].k] / 100); return e; };
  // in the editor a hidden part stays on the card, faded, so a tap brings it back
  const ghost = (key, on, make, fallback) => { if (on) { const e = make(); if (e || !edit) return e; }
    if (!edit) return ''; const e = make() || el(key, '', fallback); e.classList.add('ghost'); return e; };
  t.append(
    ghost('top', d.showTop, () => el('top', 'tk-top', d.logo && h('img', { class: 'tk-logo', src: assetUrl(d.logo), alt: '' }), d.showName && info.name && h('b', { class: 'tk-name' }, info.name)), h('b', { class: 'tk-name' }, info.name || T('Package'))),
    ghost('info', d.showInfo, () => el('info', 'tk-info', info.line), info.line || T('Quota')),
    el('code', 'tk-code', group(code, 4)),
    ghost('foot', d.showFoot, () => el('foot', 'tk-foot', d.footer && h('span', {}, d.footer), d.showPrice && info.price && h('b', {}, info.price)), h('span', {}, T('Details'))));
  return t;
}
function sheets(list, d, info, padBlank) {
  const t = TPL[d.tpl], per = t.cols * t.rows, out = [];
  for (let i = 0; i < list.length; i += per) {
    const page = h('div', { class: 'sheetA4 ' + t.o + ' g' + per });
    page.style.gridTemplateColumns = `repeat(${t.cols},1fr)`; page.style.gridTemplateRows = `repeat(${t.rows},minmax(0,1fr))`;
    const chunk = list.slice(i, i + per);
    for (const c of chunk) page.append(ticket(c.code, d, info));
    if (padBlank) for (let k = chunk.length; k < per; k++) page.append(ticket('', d, info, true));
    out.push(page);
  }
  return out;
}
const pkgInfo = (p, fallback) => p ? { name: p.name, line: [p.limit_bytes ? size(p.limit_bytes) : '', p.duration_seconds ? dur(p.duration_seconds) : ''].filter(Boolean).join(' · ') || pkgLine(p), price: p.price_minor ? money(p.price_minor) : '' }
  : { name: fallback || T('1 GB package'), line: T('1 GB · 1 day'), price: money(500) };

// The designer: the card itself is the editor. Drag any part up or down; tap it for its options.
// Under it, two steps for the whole card: the sheet, then the background. Saves itself.
function designer({ all, pkg, info, sample, onChange }) {
  let d = designFor(all, pkg), own = !!all[pkg], timer = 0, selected = '';
  const state = h('span', { class: 'dz-state', 'aria-live': 'polite' });
  const persist = () => { clearTimeout(timer); state.textContent = T('Saving…'); state.className = 'dz-state busy';
    timer = setTimeout(async () => { try { await saveDesign(pkg, d); all[pkg] = d; own = true; drawScope(); state.textContent = T('Saved'); state.className = 'dz-state ok'; }
      catch (e) { state.textContent = T('Not saved, try again'); state.className = 'dz-state bad'; toast(msg(e)); } }, 500); };
  const set = (patch, quiet) => { d = normDesign({ ...d, ...patch }); draw(); if (!quiet) persist(); };

  // ----- the card on stage: drag to move, tap to edit -----
  const stage = h('div', { class: 'dz-stage one' });
  const drawStage = () => {
    const t = TPL[d.tpl];
    const tk = ticket(sample[0] || '12345678', d, info); tk.classList.add('big'); tk.style.aspectRatio = String(tplRatio(t));
    tk.style.width = Math.round(Math.min(340, stage.clientWidth || 340, innerHeight * 0.3 * tplRatio(t))) + 'px';
    for (const e of tk.querySelectorAll('[data-el]')) {
      const key = e.dataset.el, E = ELEMS[key];
      e.tabIndex = 0; e.setAttribute('role', 'button'); e.setAttribute('aria-label', E.title + T(': drag it up or down, or tap it to edit'));
      if (key === selected) e.classList.add('sel');
      e.onkeydown = (ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); open(key); }
        if (ev.key === 'ArrowUp' || ev.key === 'ArrowDown') { ev.preventDefault(); set({ [E.y]: d[E.y] + (ev.key === 'ArrowUp' ? -2 : 2) }); stage.querySelector(`[data-el=${key}]`)?.focus(); } };
      e.onpointerdown = (ev) => {
        ev.preventDefault(); e.setPointerCapture(ev.pointerId);
        const box = tk.getBoundingClientRect(), y0 = ev.clientY; let moved = false, y = d[E.y];
        e.onpointermove = (mv) => {
          if (!moved && Math.abs(mv.clientY - y0) < 5) return;
          moved = true; e.classList.add('drag');
          y = Math.round(Math.min(100, Math.max(0, (mv.clientY - box.top) / box.height * 100)));
          e.style.setProperty('--y', y);
        };
        e.onpointerup = () => { e.onpointermove = e.onpointerup = null; if (moved) { selected = key; set({ [E.y]: y }); drawSheet(); } else open(key); };
        e.onpointercancel = () => { e.onpointermove = e.onpointerup = null; drawStage(); };
      };
    }
    stage.replaceChildren(tk);
    // hidden parts leave the card; a small chip brings each one back
    const off = Object.entries(ELEMS).filter(([k, E]) => E.on && !d[E.on]);
    hiddenRow.replaceChildren(...off.map(([k, E]) => h('button', { type: 'button', class: 'dz-back', onclick: () => { set({ [E.on]: true }); open(k); } }, icon('plus', 14), E.title)));
    hiddenRow.hidden = !off.length;
  };
  const hiddenRow = h('div', { class: 'dz-hidden', 'aria-label': T('Hidden parts') });
  const sizeNote = h('span', { class: 'dz-size' });
  const preview = h('div', { class: 'dz-preview' }, stage, hiddenRow, h('div', { class: 'dz-bar' }, sizeNote, state));

  // ----- controls -----
  const swatches = (key, label, clear) => {
    const wrap = h('div', { class: 'swatches' + (clear ? ' with-clear' : ''), role: 'radiogroup', 'aria-label': label });
    const custom = h('input', { type: 'color', 'aria-label': label + T(': another colour'), oninput: (e) => set({ [key]: e.target.value }, true), onchange: (e) => set({ [key]: e.target.value }) });
    wrap.draw = () => { custom.value = d[key] === 'transparent' ? '#ffffff' : d[key]; wrap.replaceChildren(clear ? h('button', { type: 'button', role: 'radio', class: 'sw-clear' + (d[key] === 'transparent' ? ' on' : ''), 'aria-checked': String(d[key] === 'transparent'), 'aria-label': T('Transparent'), title: T('Transparent'), onclick: () => set({ [key]: 'transparent' }) }) : '', ...COLORS.map(([c, n]) => { const b = h('button', { type: 'button', role: 'radio', 'aria-checked': String(c === d[key]), 'aria-label': n, title: n, class: c === d[key] ? 'on' : '', onclick: () => set({ [key]: c }) }); b.style.background = c; return b; }),
      h('label', { class: 'sw-custom' + (COLORS.some(([c]) => c === d[key]) || d[key] === 'transparent' ? '' : ' on'), title: T('Another colour') }, icon('edit', 18), custom)); };
    return wrap;
  };
  // a compact stepper on one line: label · − value + (hold a button to keep going)
  const knob = (label, key, min, max, step, fmt) => {
    const out = h('output', { class: 'num' });
    let t0 = 0, rep = 0;
    const bump = (dir) => { const v = Math.min(max, Math.max(min, Math.round((d[key] + dir * step) / step) * step)); if (v !== d[key]) set({ [key]: v }, true); };
    const stop = () => { clearTimeout(t0); clearInterval(rep); if (t0 || rep) persist(); t0 = rep = 0; };
    const b = (dir, ic, name) => h('button', { type: 'button', class: 'kb', 'aria-label': label + ' ' + name,
      onpointerdown: (e) => { e.preventDefault(); bump(dir); t0 = setTimeout(() => { rep = setInterval(() => bump(dir), 70); }, 380); },
      onpointerup: stop, onpointerleave: stop, onpointercancel: stop,
      onkeydown: (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); bump(dir); persist(); } } }, icon(ic, 16));
    const el = h('div', { class: 'dz-knob', role: 'group', 'aria-label': label }, h('span', { class: 'kl' }, label), h('span', { class: 'kc' }, b(-1, 'minus', T('Less')), out, b(1, 'plus', T('More'))));
    el.draw = () => { out.textContent = fmt(d[key]); }; return el;
  };
  const pct = (v) => v + '%';

  // images
  const pick = (kind) => h('input', { type: 'file', accept: 'image/jpeg,image/png,image/webp', hidden: true, onchange: async (e) => {
    const f = e.target.files[0]; e.target.value = ''; if (!f) return;
    if (f.size > 15e6) { toast(T('The image is too large')); return; }
    state.textContent = T('Uploading the image…'); state.className = 'dz-state busy';
    try { const id = await uploadImage(f, kind); set(kind === 'logo' ? { logo: id, showTop: true } : d.look === 'photo' ? { bg: id } : { ...LOOKS.photo.d, bg: id, look: 'photo' }); }
    catch (err) { state.textContent = ''; toast(err.message === 'image_too_large' ? T('The image is too large for the router; try a smaller one') : T('This image can\'t be used')); }
  } });
  const bgFile = pick('bg'), logoFile = pick('logo');
  // one tidy row: thumbnail · name and size · change · remove
  const imgPicker = (kind, file, title) => {
    const thumb = h('button', { type: 'button', class: 'thumb' + (kind === 'logo' ? ' logo' : ''), 'aria-label': title, onclick: () => file.click() }), hint = h('small', { class: 'hint' });
    const lbl = h('span', {});
    const rm = h('button', { type: 'button', class: 'iconbtn sm danger', 'aria-label': T('Remove ') + title, title: T('Remove it'), onclick: () => set(kind === 'logo' ? { logo: '' } : { bg: '', look: 'plain', accent: d.accent === '#ffffff' ? DESIGN.accent : d.accent }) }, icon('trash', 18));
    const el = h('div', { class: 'bgpick' }, thumb, h('div', { class: 'grow' }, h('b', {}, title), hint),
      h('button', { type: 'button', class: 'btn soft sm', onclick: () => file.click() }, icon('image', 18), lbl), rm, file);
    el.draw = () => { const v = kind === 'logo' ? d.logo : d.bg; thumb.style.backgroundImage = v ? `url("${assetUrl(v)}")` : ''; thumb.classList.toggle('none', !v); lbl.textContent = v ? T('Change it') : T('Choose'); rm.hidden = !v;
      hint.textContent = kind === 'bg' ? imgPx(TPL[d.tpl]) + ' px' : 'PNG'; if (kind === 'bg') el.hidden = d.look !== 'photo'; };
    return el;
  };
  const bgPick = imgPicker('bg', bgFile, T('Background image')), logoPick = imgPicker('logo', logoFile, T('Logo'));
  const swit = (key, t, sub) => { const r = switchRow(t, sub, d[key], (v) => set({ [key]: v })); r.draw = () => { r.querySelector('input').checked = !!d[key]; }; return r; };

  // ----- the sheet that opens when a part is tapped -----
  const sheet = h('div', { class: 'dz-sheet', role: 'dialog', 'aria-modal': 'false', hidden: true });
  const close = () => { selected = ''; sheet.hidden = true; drawStage(); };
  const parts = {};
  const sizeR = {};
  for (const [key, E] of Object.entries(ELEMS)) sizeR[key] = knob(T('Size'), E.k, 60, key === 'code' ? 140 : 160, 5, pct);
  const inkSw = swatches('ink', T('Number colour')), accentSw2 = swatches('accent', T('Text colour')), accentSw3 = swatches('accent', T('Text colour')), accentSw4 = swatches('accent', T('Text colour'));
  const codeBgSw = swatches('codeBg', T('Code background'), true);
  const codeR = knob(T('Corners'), 'radius', 0, 100, 5, (v) => v ? v + '%' : T('Sharp')), codeFw = knob(T('Thickness'), 'codeFw', 1, 8, 1, (v) => String(v));
  const codeFrameSw = swit('codeFrame', T('Frame around the code'));
  const codeFrameOpts = h('div', { class: 'dz-sub dz-knobs' }, codeFw, codeR);
  const footer = h('input', { maxlength: 40, placeholder: T('Info: 01000000000'), value: d.footer, oninput: (e) => set({ footer: e.target.value }) });
  const onSw = { top: swit('showTop', T('Show on the card')), info: swit('showInfo', T('Show on the card')), foot: swit('showFoot', T('Show on the card')) };
  const nameSw = swit('showName', T('Package name')), priceSw = swit('showPrice', T('Price'));
  parts.top = [h('div', { class: 'box' }, onSw.top, nameSw), logoPick, field(T('Text colour'), accentSw2)];
  parts.info = [h('div', { class: 'box' }, onSw.info), field(T('Text colour'), accentSw3)];
  parts.code = [field(T('Code and frame colour'), inkSw), field(T('Background'), codeBgSw), h('div', { class: 'box' }, codeFrameSw), codeFrameOpts];
  parts.foot = [h('div', { class: 'box' }, onSw.foot, priceSw), field(T('Text'), footer), field(T('Text colour'), accentSw4)];
  function open(key) {
    selected = key; const E = ELEMS[key];
    sheet.replaceChildren(h('div', { class: 'dz-sheet-h' }, h('span', { class: 'dsec-ic' }, icon(E.ic, 18)), h('b', { class: 'grow' }, E.title),
      h('button', { type: 'button', class: 'iconbtn sm', 'aria-label': T('Close::2'), onclick: close }, icon('x', 18))),
      h('div', { class: 'dz-sheet-b' }, sizeR[key], ...parts[key]));
    sheet.hidden = false; drawSheet(); drawStage();
    sheet.querySelector('.dz-sheet-h button').focus({ preventScroll: true });
  }
  const drawSheet = () => {
    if (sheet.hidden) return;
    for (const k of Object.keys(ELEMS)) sizeR[k].draw();
    for (const r of [...Object.values(onSw), nameSw, priceSw]) r.draw();
    inkSw.draw(); accentSw2.draw(); accentSw3.draw(); accentSw4.draw(); codeBgSw.draw(); codeR.draw(); codeFw.draw(); codeFrameSw.draw(); codeFrameOpts.hidden = !d.codeFrame; logoPick.draw();
    if (document.activeElement !== footer) footer.value = d.footer;
  };
  sheet.onkeydown = (e) => { if (e.key === 'Escape') close(); };

  // ----- steps for the whole card -----
  const looks = h('div', { class: 'dz-looks', role: 'radiogroup', 'aria-label': T('Background') });
  const drawLooks = () => looks.replaceChildren(...Object.entries(LOOKS).map(([k, l]) => {
    const sd = normDesign({ ...d, ...l.d, look: k });
    const mini = ticket(sample[0] || '12345678', { ...sd, showInfo: false, showFoot: false }, info); mini.style.aspectRatio = String(tplRatio(TPL[d.tpl]));
    return h('button', { type: 'button', role: 'radio', 'aria-checked': String(d.look === k), class: d.look === k ? 'on' : '',
      onclick: () => { if (k === 'photo' && !d.bg) { bgFile.click(); return; } set(k === 'photo' ? { ...l.d, look: k } : { look: k, accent: d.accent === '#ffffff' && d.paper === '#ffffff' ? DESIGN.accent : d.accent }); } }, mini, h('span', {}, l.title));
  }));
  const tpls = h('div', { class: 'tpls', role: 'radiogroup', 'aria-label': T('Cards per sheet') });
  const drawTpls = () => tpls.replaceChildren(...Object.entries(TPL).map(([k, t]) => h('button', { type: 'button', role: 'radio', 'aria-checked': String(k === d.tpl), 'aria-label': cards(t.cols * t.rows) + T(' per sheet'), class: k === d.tpl ? 'on' : '',
    onclick: () => set({ tpl: k }) }, miniGrid(t), h('b', { class: 'num tp-n' }, String(t.cols * t.rows)))));
  const paperSw = swatches('paper', T('Card colour')), frameSwatch = swatches('frameC', T('Frame colour'));
  const frameW = knob(T('Thickness'), 'frameW', 1, 10, 1, (v) => String(v)), frameR = knob(T('Corners'), 'frameR', 0, 30, 1, (v) => v ? String(v) : T('Sharp'));
  const frameOpts = h('div', { class: 'dz-sub' }, field(T('Colour'), frameSwatch), h('div', { class: 'dz-knobs' }, frameW, frameR));
  const frameSw = swit('frame', T('Frame around the card'));
  const paperRow = field(T('Card colour'), paperSw);

  const scopeBox = h('div', { class: 'dz-scope' });
  const drawScope = () => scopeBox.replaceChildren(pkg && own ? h('button', { type: 'button', class: 'linkbtn', onclick: async () => { if (!(await ask(T('This goes back to the general design and removes this package\'s changes.'), { title: T('Back to the general design?'), ok: T('Reset it') }))) return;
    try { await saveDesign(pkg, null); delete all[pkg]; own = false; d = designFor(all, pkg); draw(); drawScope(); toast(T('Back to the general design')); } catch (e) { toast(msg(e)); } } }, icon('sync', 16), T('Reset to the general design')) : '');

  const STEPS = [
    [T('Sheet'), 'print', T('Cards per A4 sheet'), [tpls, scopeBox]],
    [T('Background'), 'image', T('Plain colour or photo, and the frame'), [looks, bgPick, paperRow, h('div', { class: 'box' }, frameSw), frameOpts]],
  ];
  let step = +(sessionStorage.getItem('bago.dzstep') || 0) || 0;
  const stepper = h('div', { class: 'dz-steps', role: 'tablist', 'aria-label': T('The whole card') });
  const panel = h('section', { class: 'dsec dz-panel', role: 'tabpanel' });
  const drawStep = () => {
    stepper.replaceChildren(...STEPS.map(([t, ic], i) => h('button', { type: 'button', role: 'tab', 'aria-selected': String(i === step), class: i === step ? 'on' : '', onclick: () => { step = i; try { sessionStorage.setItem('bago.dzstep', i); } catch { /* off */ } drawStep(); } },
      icon(ic, 18), h('span', {}, t))));
    if (!STEPS[step]) step = 0;
    const [t, ic, sub, kids] = STEPS[step];
    panel.replaceChildren(...kids);
  };

  const draw = () => {
    drawStage(); drawSheet(); drawLooks(); drawTpls(); paperSw.draw(); frameSwatch.draw(); bgPick.draw(); frameW.draw(); frameR.draw(); frameSw.draw();
    frameOpts.hidden = !d.frame; paperRow.hidden = !!photoOf(d);
    sizeNote.textContent = cards(TPL[d.tpl].cols * TPL[d.tpl].rows) + T(' per sheet · ') + tplMM(TPL[d.tpl]); onChange && onChange(d);
  };
  drawStep(); draw(); drawScope();
  return { body: [preview, stepper, panel, sheet], get: () => d, refresh: () => onChange && onChange(d) };
}

async function printPage(id) {
  id = Number(id);
  const [batches, codes, packages, all] = await Promise.all([allBatches(), call('GET', '/batches/' + encodeURIComponent(id) + '/codes'), allPackages().catch(() => []), loadDesigns()]);
  const batch = batches.find((x) => x.id === id);
  if (!batch) throw new Error('not_found');
  const p = packages.find((x) => x.id === batch.package_id);
  const info = pkgInfo(p, batch.name);
  const fresh = codes.filter((c) => !c.used);
  const dz = designer({ all, pkg: batch.package_id ? String(batch.package_id) : '', info, sample: fresh.map((c) => c.code).concat(codes.map((c) => c.code)).slice(0, 50) });
  return {
    title: T('Design and print cards'), sub: bname(batch), back: 'cards/batch/' + id,
    body: dz.body,
    bar: [btn(T('Print'), () => printDialog(batch, fresh, codes, dz.get(), info), '', 'print')],
  };
}
// The last window before printing: what will be printed, then print. Only new (unused) cards print.
function printDialog(batch, fresh, every, d, info) {
  const t = TPL[d.tpl], per = t.cols * t.rows;
  let which = fresh.length ? 'new' : 'all';
  const list = () => (which === 'new' ? fresh : every);
  const close = () => { scrim.remove(); document.body.classList.remove('dialog-open'); };
  const go = () => {
    close();
    document.getElementById('pagecss').href = t.o === 'port' ? '/print-port.css' : '/print-land.css';
    document.getElementById('print').replaceChildren(...sheets(list(), d, info, false));
    const imgs = [photoOf(d), d.logo].filter(Boolean).map((x) => new Promise((ok) => { const i = new Image(); i.onload = i.onerror = ok; i.src = assetUrl(x); }));
    Promise.all(imgs).then(() => setTimeout(() => window.print(), 80));
  };
  const line = (k, v) => h('div', { class: 'kv-row' }, h('span', {}, k), h('b', {}, v));
  const used = every.length - fresh.length;
  const seg = (k, t, n) => [k, h('span', { class: 'pw' }, h('b', {}, t), h('small', {}, cards(n)))];
  const pick = used ? options([seg('new', T('New only'), fresh.length), seg('all', T('All'), every.length)], which, (v) => { which = v; draw(); }) : null;
  if (pick) { pick.classList.add('pr-which'); pick.setAttribute('aria-label', T('What to print?')); }
  const okBtn = h('button', { type: 'button', class: 'btn', onclick: go }, icon('print', 20), T('Print'));
  const big = h('div'), lines = h('div', { class: 'list pr-lines' });
  const draw = () => {
    const n = list().length, pages = Math.ceil(n / per), last = n % per;
    okBtn.disabled = !n;
    big.replaceChildren(n ? h('div', { class: 'pr-big' }, h('div', {}, h('b', { class: 'num' }, String(n)), h('span', {}, T('cards to print'))), h('div', {}, h('b', { class: 'num' }, String(pages)), h('span', {}, pages === 1 ? T('A4 sheet') : T('A4 sheets'))))
      : h('p', {}, T('All cards in this batch have been used; there are no new cards to print.')));
    lines.replaceChildren(...[line(T('Package'), info.name || '—'), line(T('Batch'), bname(batch)),
      line(T('Per sheet'), cards(per) + (t.o === 'land' ? T(' · landscape') : T(' · portrait'))), line(T('Card size'), tplMM(t)),
      which === 'new' && used ? line(T('Used, won\'t be printed'), cards(used)) : null,
      last && pages > 1 ? line(T('Last sheet'), cards(last) + T(' only')) : null].filter(Boolean));
  };
  draw();
  const box = h('div', { class: 'dialog pr-dialog', role: 'dialog', 'aria-modal': 'true', 'aria-label': T('Print summary') },
    pick, big, lines,
    h('p', { class: 'hint' }, T('Choose A4 paper in the printer settings.')),
    h('div', { class: 'actions' }, okBtn, h('button', { type: 'button', class: 'btn soft', onclick: close }, T('Back'))));
  const scrim = h('div', { class: 'scrim center', onclick: (e) => { if (e.target === scrim) close(); }, onkeydown: (e) => { if (e.key === 'Escape') close(); } }, box);
  document.body.append(scrim); document.body.classList.add('dialog-open'); okBtn.focus();
}
// Settings → card design: the default design, or one package's, with sample numbers.
async function designPage() {
  const [packages, all] = await Promise.all([allPackages().catch(() => []), loadDesigns()]);
  const live = packages.filter((p) => !p.archived);
  const sel = location.hash.split('/')[2] || '';
  const p = live.find((x) => String(x.id) === sel);
  const picker = h('select', { 'aria-label': T('Which package is this design for'), onchange: (e) => { location.hash = '#settings/design' + (e.target.value ? '/' + e.target.value : ''); } },
    h('option', { value: '' }, T('General design (all packages)')), live.map((x) => h('option', { value: x.id, selected: String(x.id) === sel }, x.name + (all[x.id] ? T(' · custom') : ''))));
  const dz = designer({ all, pkg: p ? String(p.id) : '', info: pkgInfo(p || live[0], null), sample: ['48213907', '90317256', '11873420', '67402918', '35590172', '20946631', '78125504', '43069988'].concat(Array(42).fill(0).map((_, i) => String(10000000 + i * 7919337 % 89999999))) });
  return { title: T('Card design'), sub: T('Changes show right away'), back: 'settings', body: [field(T('Designing for'), picker), ...dz.body] };
}
function miniGrid(t) {
  const m = h('span', { class: 'mini ' + t.o }); m.style.gridTemplateColumns = `repeat(${t.cols},1fr)`;
  for (let i = 0; i < t.cols * t.rows; i++) m.append(h('i'));
  return m;
}
// Downscale an uploaded image in the browser (FileReader → data URL: CSP allows data: images, not blob:).
function shrink(file, max = 1400, type = 'image/jpeg') {
  return new Promise((resolve, reject) => {
    const rd = new FileReader();
    rd.onerror = () => reject(new Error('bad image'));
    rd.onload = () => {
      const img = new Image();
      img.onload = () => {
        const k = Math.min(1, max / Math.max(img.width, img.height));
        const c = document.createElement('canvas'); c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
        c.getContext('2d').drawImage(img, 0, 0, c.width, c.height);
        resolve(c.toDataURL(type, 0.88));
      };
      img.onerror = () => reject(new Error('bad image'));
      img.src = rd.result;
    };
    rd.readAsDataURL(file);
  });
}

// ---------- subscribers ----------
async function getCustomer(id) {
  const c = (await call('GET', '/customers')).find((x) => x.id === id);
  if (!c) throw new Error('not_found');
  return c;
}
async function customerForm(id) {
  const c = id ? await getCustomer(id) : null;
  const d = c ? { dev: c.max_devices, down: c.download_bps / 1e6, up: c.upload_bps / 1e6 } : mem.get('customer', { dev: 2, down: 8, up: 2 });
  const u = h('input', { dir: 'ltr', autocapitalize: 'none', placeholder: 'ahmed', value: c ? c.username : '', disabled: !!c });
  const n = h('input', { placeholder: T('Ahmed Mohamed'), value: c ? c.display_name : '' });
  const p = h('input', { type: 'password', autocomplete: 'new-password', dir: 'ltr', placeholder: c ? T('Leave it empty if you\'re not changing it') : '' });
  const dev = numIn(d.dev, { inputmode: 'numeric', step: 1, min: 1, max: 50 });
  const down = numIn(d.down, { min: 0.1 });
  const up = numIn(d.up, { min: 0.1 });
  let sched = c ? c.schedule || null : null;
  const err = errBox();
  const back = c ? 'subs/' + c.id : 'subs';
  const save = async () => {
    err.textContent = '';
    const body = { display_name: n.value.trim(), max_devices: Number(dev.value), download_bps: Math.round(Number(down.value) * 1e6), upload_bps: Math.round(Number(up.value) * 1e6) };
    try {
      if (c) {
        await call('PUT', '/customers/' + c.id, { ...body, schedule: sched, active: c.active, ...(p.value ? { password: p.value } : {}) });
        toast(T('Saved')); go(back);
      } else {
        const r = await call('POST', '/customers', { ...body, schedule: sched, username: u.value.trim().toLowerCase(), password: p.value });
        mem.set('customer', { dev: body.max_devices, down: Number(down.value), up: Number(up.value) });
        toast(T('Subscriber added')); go(r.result && r.result.id ? 'subs/' + r.result.id : 'subs');
      }
    } catch (e) { err.textContent = msg(e); }
  };
  return {
    title: c ? T('Edit subscriber') : T('New subscriber'), back,
    body: [h('div', { class: 'form' },
      field(T('Username'), u, c ? T('Can\'t be changed') : T('In English; the subscriber signs in with it')),
      field(T('Subscriber name'), n),
      field(c ? T('New password::2') : T('Password'), p, T('At least 8 characters')),
      field(T('Allowed devices'), unit(dev, T('devices'))),
      h('div', { class: 'grid2' }, field(T('Download speed'), unit(down, T('MB'))), field(T('Upload speed'), unit(up, T('MB')))),
      field(T('Working hours'), scheduleEditor(sched, (v) => { sched = v; }), T('The account won\'t work outside these hours')),
      err)],
    bar: [btn(c ? T('Save changes') : T('Add subscriber'), save, '', 'check')],
  };
}

async function customerPage(id) {
  const c = await getCustomer(id);
  const op = can('operator');
  const save = (patch, ok) => act(() => call('PUT', '/customers/' + c.id, { display_name: c.display_name, max_devices: c.max_devices, download_bps: c.download_bps, upload_bps: c.upload_bps, schedule: c.schedule || null, active: c.active, ...patch }), ok);
  const now = Date.now();
  const live = c.grants.filter((g) => g.active && (!g.expires_at || new Date(g.expires_at) > now) && new Date(g.starts_at) <= now);
  const hasUnlimited = !!c.unlimited || live.some((g) => g.limit_bytes <= 0);
  const lim = live.reduce((a, g) => a + (g.limit_bytes > 0 ? g.limit_bytes : 0), 0), used = live.reduce((a, g) => a + g.consumed_bytes, 0);
  const bound = c.devices.filter((d) => d.device_mac).length;
  return {
    title: T('Subscriber details'), back: 'subs',
    action: op && h('a', { class: 'iconbtn', href: '#subs/' + c.id + '/edit', 'aria-label': T('Edit') }, icon('edit', 20)),
    body: [
      dhero({ avatar: (c.display_name || c.username).slice(0, 1).toUpperCase(), kicker: T('subscriber'), title: c.display_name || c.username, sub: h('span', { class: 'ltr' }, c.username),
        status: c.active ? heroPill(hasUnlimited || c.remaining_bytes > 0 ? T('Active') : T('No balance'), hasUnlimited || c.remaining_bytes > 0 ? 'ok' : 'warn') : heroPill(T('Paused'), 'warn'),
        m: hasUnlimited ? h('div', { class: 'meter light' }, h('div', { class: 'm-top' }, h('span', {}, T('Active balance')), h('b', {}, T('Unlimited')))) : lim ? meter(used, lim, { label: T('Active balance'), light: true }) : h('div', { class: 'meter light' }, h('div', { class: 'm-top' }, h('span', {}, T('Balance')), h('b', {}, T('No active balance')))),
        stats: [[hasUnlimited ? T('Unlimited::2') : size(c.remaining_bytes), T('Left')], [bound + T(' of ') + c.max_devices, T('Devices')], [speed(c.download_bps), T('Speed')]] }),
      op && h('div', { class: 'actions' }, link(T('Add balance'), 'subs/' + c.id + '/grant', '', 'plus'),
        btn(c.active ? T('Pause the account') : T('Resume the account'), () => save({ active: !c.active }, c.active ? T('Account paused') : T('Account resumed')), c.active ? 'plain' : 'soft', c.active ? 'ban' : 'check')),
      sec(T('Balance'), 'down', h('span', { class: 'dsec-count' }, counted(c.grants.length, T('1 balance'), T('2 balances'), T('balances::2'), T('balances'))),
        c.grants.length ? h('div', { class: 'glist' }, c.grants.map((g) => {
          const hasExp = !!g.expires_at;
          const exp = hasExp && new Date(g.expires_at) <= now, unlim = g.limit_bytes <= 0, on = g.active && !exp && (unlim || g.consumed_bytes < g.limit_bytes);
          const timeLbl = !hasExp ? T('No time limit') : (exp ? T('Expired ') + date(g.expires_at) : T('Ends ') + date(g.expires_at) + T(' · left ') + left(g.expires_at));
          return h('div', { class: 'gitem' + (on ? '' : ' off') },
            h('div', { class: 'row2' }, h('b', { class: 'num' }, unlim ? T('Unlimited') : size(g.limit_bytes)), on ? pill('active') : pill(exp ? 'expired' : g.active ? 'exhausted' : 'paused')),
            unlim ? h('div', { class: 'meter' }, h('div', { class: 'm-top' }, h('span', {}, timeLbl), h('b', { class: 'num' }, size(g.consumed_bytes))))
              : meter(g.consumed_bytes, g.limit_bytes, { label: timeLbl }),
            op && !exp && h('button', { type: 'button', class: 'btn plain sm', onclick: () => act(() => call('POST', '/grants/' + g.id + '/active', { active: !g.active }), g.active ? T('Balance paused') : T('Balance resumed')) }, g.active ? T('Pause this balance') : T('Resume this balance')));
        })) : h('p', { class: 'dsec-empty' }, T('No balance yet; tap «Add balance».'))),
      sec(T('Devices'), 'phone', h('span', { class: 'dsec-count' }, bound + T(' of ') + c.max_devices),
        c.devices.length ? h('div', { class: 'dlist' }, c.devices.map((d) => {
          const main = d.role === 'primary', locked = main && c.devices.length > 1, isBound = !!d.device_mac;
          const type = DTYPE[d.device_type] ? d.device_type : 'mobile';
          return h('div', { class: 'ditem' }, h('span', { class: 'sp-ic' + (main && isBound ? ' brand' : '') }, icon(devIcon(type), 20)),
            h('span', { class: 'grow' }, h('span', { class: 'row2' }, h('b', {}, d.label || DTYPE[type]), isBound ? (main ? h('span', { class: 'pill brand' }, T('Primary')) : null) : h('span', { class: 'pill warn' }, T('Waiting for the device'))),
              h('span', { class: 's' }, DTYPE[type], isBound ? ' · ' : '', isBound && h('span', { class: 'mono' }, d.device_mac)),
              locked && op && h('span', { class: 's hint' }, T('To remove it, make another device primary first')),
              op && (!main || !locked) && h('span', { class: 'acts' }, !main && isBound && h('button', { type: 'button', class: 'btn soft sm', onclick: () => act(() => call('POST', '/devices/' + d.id + '/primary', {}), T('Now the primary device')) }, T('Make primary')),
                !locked && h('button', { type: 'button', class: 'btn plain sm', onclick: async () => (await ask(T('This device will be removed from the account. Continue?'))) && act(() => call('POST', '/devices/' + d.id + '/unbind', {}), T('Device removed')) }, T('Remove it::2')))));
        })) : h('p', { class: 'dsec-empty' }, T('No devices yet; the first device to sign in will be recorded here.'))),
      sec(T('Account details'), 'users', op && h('a', { class: 'dsec-link', href: '#subs/' + c.id + '/edit' }, T('Edit')),
        specs(spec('users', T('Username'), h('span', { class: 'ltr' }, c.username)), spec('phone', T('Max devices'), devices(c.max_devices)),
          spec('down', T('Download speed'), speed(c.download_bps)), spec('up', T('Upload speed'), speed(c.upload_bps)), schedSpec(c.schedule))),
      can('owner') && dangerZone(
        btn(T('Delete subscriber'), async () => {
          if (!(await ask(T('This subscriber, their balances and bound devices will be deleted permanently, and any online sessions will be disconnected. Continue?'), { title: T('Delete subscriber?'), ok: T('Delete subscriber'), danger: true }))) return;
          await act(() => call('DELETE', '/customers/' + c.id), T('Subscriber deleted'), 'subs');
        }, 'danger', 'trash')),
    ],
  };
}

async function grantForm(id) {
  const c = await getCustomer(id);
  const DUR_UNITS = { min: [60, T('1 minute')], hour: [3600, T('1 hour')], day: [86400, T('1 day')], month: [2592000, T('Month')] };
  const d = mem.get('grant', { mode: 'limited', gb: 10, dmode: 'custom', dval: 1, dunit: 'month', price: 0 });
  if (!d.mode) d.mode = 'limited';
  if (!d.dmode) d.dmode = 'custom';
  if (!d.dval || d.dval < 1) d.dval = 1;
  if (!d.dunit || !DUR_UNITS[d.dunit]) d.dunit = 'month';
  let dmode = d.dmode;
  let dval = d.dval;
  let dunit = d.dunit;
  const gb = numIn(d.gb, { min: 0.1 });
  const quick = options([5, 10, 20, 50, 100].map((n) => [n, n + T(' GB')]), d.gb, (v) => { gb.value = v; });
  gb.addEventListener('input', () => quick.set(Number(gb.value)));
  const limitedBox = h('div', { class: 'group' }, unit(gb, T('GB')), quick);
  limitedBox.hidden = d.mode === 'unlimited';
  const modeOpt = options([['limited', T('Limited')], ['unlimited', T('Unlimited')]], d.mode, (v) => {
    d.mode = v;
    limitedBox.hidden = v === 'unlimited';
  });
  const durBox = stepper(dval, { min: 1, max: 1440, onchange: (v) => { dval = v; } });
  const durUnitPick = options(Object.entries(DUR_UNITS).map(([k, [, l]]) => [k, l]), dunit, (u) => { dunit = u; });
  const customDurWrap = h('div', { class: 'group' }, durBox, durUnitPick);
  customDurWrap.hidden = dmode !== 'custom';
  const durModeOpt = options([['unlimited', T('No time limit')], ['custom', T('Custom')]], dmode, (v) => {
    dmode = v;
    customDurWrap.hidden = v !== 'custom';
  });
  const price = numIn(d.price);
  const err = errBox();
  return {
    title: T('Add balance'), sub: c.display_name || c.username, back: 'subs/' + c.id,
    body: [h('div', { class: 'form' },
      field(T('Balance'), h('div', { class: 'group' }, modeOpt, limitedBox)),
      field(T('The balance stays active for'), h('div', { class: 'group' }, durModeOpt, customDurWrap)),
      field(T('Price'), unit(price, cur()), T('Optional, for income figures')),
      h('p', { class: 'hint' }, T('Your last choice will be the default next time.')), err)],
    bar: [btn(T('Add the balance'), async () => {
      d.price = Number(price.value || 0);
      d.dmode = dmode;
      d.dval = dval;
      d.dunit = dunit;
      let limitBytes = 0;
      if (d.mode !== 'unlimited') {
        d.gb = Number(gb.value);
        if (!(d.gb > 0)) { err.textContent = T('Enter the balance in GB'); return; }
        limitBytes = Math.round(d.gb * GB);
      }
      const durationSeconds = dmode === 'custom' ? Math.round(dval * DUR_UNITS[dunit][0]) : 0;
      const r = await act(() => call('POST', '/customers/' + c.id + '/grants', { limit_bytes: limitBytes, duration_seconds: durationSeconds, price_minor: Math.round(d.price * 100) }), T('Balance added'), 'subs/' + c.id);
      if (r) mem.set('grant', d);
    }, '', 'plus')],
  };
}

// ---------- online ----------
async function sessionPage(id) {
  const s = (await call('GET', '/sessions')).find((x) => x.id === id) || cache.sessions[id];
  if (!s) { location.replace('#online'); return { title: T('Online'), body: [] }; }
  const op = can('operator');
  const usedNow = s.upload_bytes + s.download_bytes;
  return {
    title: T('Session details'), back: 'online',
    action: h('button', { class: 'iconbtn', type: 'button', 'aria-label': T('Refresh'), onclick: render }, icon('sync', 20)),
    body: [
      dhero({ ic: s.kind === 'voucher' ? 'card' : 'users', kicker: T('Online now'), live: true, title: s.name || s.device_mac, sub: (s.kind === 'voucher' ? T('Signed in with a card') : T('subscriber')) + T(' · signed in ') + ago(s.started_at),
        status: heroPill(s.unlimited ? T('Unlimited::2') : T('left ') + size(s.remaining_bytes)),
        m: s.unlimited ? null : meter(usedNow, usedNow + s.remaining_bytes, { label: T('This session\'s usage of the balance'), light: true }),
        stats: [[liveSpeed(s.live_download_bps), T('Downloading now')], [liveSpeed(s.live_upload_bps), T('Uploading now')], [size(usedNow), T('used')]] }),
      sec(T('Device'), 'phone', null, h('div', { class: 'crows' }, copyRow('wifi', T('Device address (MAC)'), s.device_mac), copyRow('cpu', T('IP address'), s.device_ip))),
      sec(T('Session'), 'clock', s.kind === 'customer' && h('a', { class: 'dsec-link', href: '#subs/' + s.principal_id }, T('Subscriber page')),
        specs(spec('clock', T('Signed in'), ago(s.started_at)), spec('alert', T('Ends::2'), s.deadline ? T('in ') + left(s.deadline) : T('with the balance')),
          spec('bolt', T('Speed'), speed(s.download_bps) + ' / ' + speed(s.upload_bps)),
          spec('down', T('Downloaded'), size(s.download_bytes)), spec('up', T('Uploaded'), size(s.upload_bytes)))),
      op && dangerZone(
        btn(T('Disconnect now'), () => act(() => call('POST', '/sessions/' + s.id + '/kick', {}), T('Disconnected'), 'online'), 'plain', 'out'),
        btn(T('Block this device'), async () => (await ask(T('This device will be blocked from the network. Continue?'))) && act(() => call('POST', '/restrictions', { target_kind: 'mac', target: s.device_mac, reason: 'banned' }), T('Device blocked'), 'online'), 'danger', 'ban')),
    ],
  };
}
async function packagePage(id) {
  id = Number(id);
  const [packages, batches] = await Promise.all([allPackages(), allBatches()]);
  const p = packages.find((x) => x.id === id);
  if (!p) throw new Error('not_found');
  const mine = batches.filter((b) => b.package_id === id);
  const total = mine.reduce((a, b) => a + b.voucher_count, 0), used = mine.reduce((a, b) => a + b.used_count, 0);
  const op = can('operator');
  return {
    title: T('Package details'), back: p.archived ? 'cards/packages/archive' : 'cards/packages',
    action: op && h('a', { class: 'iconbtn', href: '#cards/packages/' + id + '/edit', 'aria-label': T('Edit') }, icon('edit', 20)),
    body: [
      dhero({ ic: 'box', kicker: p.archived ? T('Package · archived') : T('packages'), title: p.name, sub: [p.id && '#' + p.id, pkgLine(p)].filter(Boolean).join(' · '), status: heroPill(money(p.price_minor)),
        m: total ? meter(used, total, { label: T('Used cards'), fmt: (n) => cards(n), light: true, usedWord: T('Used') }) : null,
        stats: [[mine.length, T('batches::2')], [total, T('All cards')], [used, T('Used::2')], [total - used, T('Available')]] }),
      sec(T('Package specs'), 'box', op && h('a', { class: 'dsec-link', href: '#cards/packages/' + id + '/edit' }, T('Edit')),
        specs(p.id && spec('box', T('Package ID'), '#' + p.id), spec('down', T('Balance'), p.limit_bytes ? size(p.limit_bytes) : T('Unlimited')), spec('clock', T('Duration'), p.duration_seconds ? dur(p.duration_seconds) : T('No time limit')),
          spec('bolt', T('Download speed'), speed(p.download_bps)), spec('up', T('Upload speed'), speed(p.upload_bps)), spec('coin', T('Card price'), money(p.price_minor)), spec('coin', T('Card income'), money(used * p.price_minor)), schedSpec(p.schedule))),
      sec(T('Batches'), 'card', h('span', { class: 'dsec-count' }, counted(mine.length, T('1 batch'), T('2 batches'), T('batches::2'), T('batches'))),
        mine.length ? h('div', { class: 'rlist' }, mine.map((b, n) => batchCard(b, null, { tone: TONES[n % 4] }))) : h('p', { class: 'dsec-empty' }, T('No cards from this package yet.'))),
      op && h('section', { class: 'dsec' }, h('div', { class: 'dsec-h' }, h('span', { class: 'dsec-ic' }, icon('box', 18)), h('h3', {}, T('Archive'))),
        h('p', { class: 'dsec-empty' }, p.archived ? T('This package is archived and hidden from the choices. Its existing cards work normally.') : T('Archive a package you won\'t issue cards from anymore. Existing cards keep working and the statistics stay the same.')),
        archBtn(p.archived, () => archivePackage(p, !p.archived))),
    ],
    bar: op && !p.archived && [btn(T('New cards from this package'), () => { mem.set('issue', { ...mem.get('issue', {}), pkg: id }); go('cards/new'); }, '', 'plus')],
  };
}

// ---------- weekly schedule (same format as superwifi-go: [{days:[sat..fri], from:"HH:MM", to:"HH:MM"|"24:00"}]) ----------
const SDAYS = [['sat', T('Saturday')], ['sun', T('Sunday')], ['mon', T('Monday')], ['tue', T('Tuesday')], ['wed', T('Wednesday')], ['thu', T('Thursday')], ['fri', T('Friday')]];
const ALLD = SDAYS.map((d) => d[0]);
const SPRESETS = [
  ['always', T('All the time'), T('The card or account works 24 hours a day'), null],
  ['day', T('From 8 AM to midnight'), T('Every day'), [{ days: ALLD, from: '08:00', to: '24:00' }]],
  ['night', T('Closed at night'), T('Every day from 7 AM to 1 AM'), [{ days: ALLD, from: '07:00', to: '01:00' }]],
  ['week', T('Except Friday'), T('Saturday to Thursday, 8 AM to midnight'), [{ days: ALLD.slice(0, 6), from: '08:00', to: '24:00' }]],
];
function tword(t) {
  if (t === '24:00' || t === '00:00') return T('Midnight');
  const [hh, mm] = t.split(':').map(Number);
  if (hh === 12 && !mm) return T('Noon');
  const n = (hh % 12 || 12) + (mm ? ':' + String(mm).padStart(2, '0') : '');
  return n + ' ' + (hh < 5 ? T('at night') : hh < 12 ? T('in the morning') : hh < 15 ? T('noon') : hh < 17 ? T('afternoon') : hh < 20 ? T('evening') : T('at night'));
}
function daysText(days) {
  if (days.length === 7) return T('Every day');
  const idx = SDAYS.map((d, i) => (days.includes(d[0]) ? i : -1)).filter((i) => i >= 0);
  const runs = [];
  for (const i of idx) { const r = runs[runs.length - 1]; if (r && r[1] === i - 1) r[1] = i; else runs.push([i, i]); }
  return runs.map(([a, b]) => (a === b ? SDAYS[a][1] : b === a + 1 ? SDAYS[a][1] + T(' and') + SDAYS[b][1] : T('of ') + SDAYS[a][1] + T(' to::2') + SDAYS[b][1].slice(2))).join(T(', '));
}
const schedText = (rules) => (!rules || !rules.length ? T('All the time') : rules.map((r) => daysText(r.days) + T(' of ') + tword(r.from) + T(' to ') + tword(r.to)).join(' · '));
const sameRules = (a, b) => JSON.stringify(a || null) === JSON.stringify(b || null);
// Editor: one tap on a ready choice, or "مواعيد مخصوصة" to pick days and hours. onchange(rules|null).
function scheduleEditor(value, onchange) {
  let rules = value && value.length ? JSON.parse(JSON.stringify(value)) : null;
  let mode = (SPRESETS.find((p) => sameRules(p[3], rules)) || ['custom'])[0];
  const wrap = h('div', { class: 'sched' });
  const summary = h('p', { class: 'sched-sum' });
  const emit = () => { summary.replaceChildren(icon('clock', 18), h('span', {}, schedText(rules))); onchange(rules); };
  const ruleBox = h('div', { class: 'sched-rules' });
  const drawRules = () => {
    ruleBox.replaceChildren(...rules.map((r, i) => {
      const from = h('input', { type: 'time', value: r.from, step: 900, onchange: (e) => { r.from = e.target.value || '00:00'; emit(); } });
      const to = h('input', { type: 'time', value: r.to === '24:00' ? '00:00' : r.to, step: 900, onchange: (e) => { const v = e.target.value || '00:00'; r.to = v === '00:00' ? '24:00' : v; emit(); } });
      return h('div', { class: 'srule' },
        h('div', { class: 'row2' }, h('b', {}, T('Period ') + (i + 1)), rules.length > 1 && h('button', { type: 'button', class: 'btn plain sm', onclick: () => { rules.splice(i, 1); drawRules(); emit(); } }, T('Remove it'))),
        h('div', { class: 'sdays' }, SDAYS.map(([d, label]) => h('button', { type: 'button', class: r.days.includes(d) ? 'on' : '', 'aria-pressed': String(r.days.includes(d)), onclick: (e) => {
          if (r.days.includes(d)) { if (r.days.length === 1) return; r.days = r.days.filter((x) => x !== d); } else r.days = ALLD.filter((x) => x === d || r.days.includes(x));
          e.currentTarget.classList.toggle('on'); emit();
        } }, label.replace(T('the'), '')))),
        h('div', { class: 'grid2' }, h('label', { class: 'stime' }, h('span', {}, T('From')), from), h('label', { class: 'stime' }, h('span', {}, T('To')), to)),
        h('small', { class: 'hint' }, T('If «to» is earlier than «from», the period ends the next day. 12:00 AM = midnight.')));
    }), rules.length < 14 ? h('button', { type: 'button', class: 'btn soft sm', onclick: () => { rules.push({ days: ['fri'], from: '14:00', to: '24:00' }); drawRules(); emit(); } }, icon('plus', 18), T('Add another period')) : null);
  };
  const choices = h('div');
  const drawChoices = () => choices.replaceChildren(choiceList([...SPRESETS.map(([id, t, s]) => ({ value: id, title: t, sub: s })), { value: 'custom', title: T('Custom hours'), sub: T('Pick the days and hours yourself') }], mode, (v) => {
    mode = v;
    if (v === 'custom') { if (!rules) rules = [{ days: [...ALLD], from: '08:00', to: '24:00' }]; } else rules = JSON.parse(JSON.stringify(SPRESETS.find((p) => p[0] === v)[3]));
    ruleBox.hidden = v !== 'custom'; if (v === 'custom') drawRules(); emit();
  }));
  drawChoices();
  ruleBox.hidden = mode !== 'custom'; if (mode === 'custom') drawRules();
  wrap.append(choices, ruleBox, summary); emit();
  return wrap;
}
const schedSpec = (rules) => h('div', { class: 'spec wide' + (rules && rules.length ? ' sched-on' : '') }, h('span', { class: 'sp-ic' }, icon('clock', 18)), h('span', { class: 'sp-l' }, T('Working hours')), h('b', {}, schedText(rules)));

// ---------- money: expenses, other income and fixed monthly costs (superwifi-go finance) ----------
const CCAT = { printing: T('Card printing'), system: T('Service cost'), other: T('Other things') };
const FCAT = { internet: T('Internet package'), landline: T('Landline'), repair: T('Repair'), system: T('System subscription'), printing: T('Card printing'), hardware: T('devices::2'), other: T('Other things'), other_income: T('Other income') };
const FICON = { internet: 'wifi', landline: 'phone', repair: 'edit', system: 'shield', printing: 'print', hardware: 'cpu', other: 'box', other_income: 'coin' };
const ECATS = ['internet', 'landline', 'repair', 'system', 'printing', 'hardware', 'other'];
const dayText = (d) => new Date(d + 'T12:00:00').toLocaleDateString(L.locale, { weekday: 'long', day: 'numeric', month: 'long' });
async function moneyPage() {
  const f = await call('GET', '/finance');
  const owner = can('owner');
  const live = f.recurring.filter((c) => !c.ends_on || c.ends_on >= f.today);
  const monthly = live.reduce((a, c) => a + c.amount_minor, 0);
  return {
    title: T('Expenses'), sub: T('Deducted from income in net profit'), back: 'stats/money',
    body: [
      h('section', { class: 'dsec' }, h('div', { class: 'dsec-h' }, h('span', { class: 'dsec-ic' }, icon('clock', 18)), h('h3', {}, T('Fixed monthly expenses')),
        owner && h('a', { class: 'dsec-link', href: '#stats/ledger/fixed' }, T('Add'))),
        live.length ? h('div', { class: 'dlist' }, live.map((c) => h('div', { class: 'ditem' }, h('span', { class: 'sp-ic' }, icon(FICON[c.category] || 'box', 20)),
          h('span', { class: 'grow' }, h('span', { class: 'row2' }, h('b', {}, FCAT[c.category] || c.category), h('b', { class: 'num' }, amt(c.amount_minor) + T(' / month'))),
            h('span', { class: 's' }, T('of ') + date(c.starts_on + 'T12:00:00') + (c.ends_on ? T(' until ') + date(c.ends_on + 'T12:00:00') : ''))),
            owner && !c.ends_on && h('button', { type: 'button', class: 'iconbtn sm rowact', 'aria-label': T('Stop this expense'), title: T('Stop it'), onclick: async () =>
              (await ask(T('This expense stops from today; past amounts stay counted. If the amount changed, stop it and add a new one with the new amount.'), { title: T('Stop the fixed expense?'), ok: T('Stop it') }))
              && act(() => call('POST', '/finance/recurring/' + c.id + '/end', { ends_on: f.today }), T('Expense stopped')) }, icon('stop', 18)))))
          : h('p', { class: 'dsec-empty' }, T('None. Add the internet package, landline and system subscription here once, and they\'ll be spread over the days of the month in the statistics.')),
        monthly > 0 && h('p', { class: 'insight' }, icon('coin', 18), h('span', {}, T('Total ') + amt(monthly) + T(' per month, about ') + amt(monthly / 30) + T(' per day')))),
      h('section', { class: 'dsec' }, h('div', { class: 'dsec-h' }, h('span', { class: 'dsec-ic' }, icon('out', 18)), h('h3', {}, T('Last 90 days')),
        h('span', { class: 'dsec-count' }, counted(f.entries.length, T('1 item'), T('2 items'), T('items::2'), T('items')))),
        f.entries.length ? h('div', { class: 'dlist' }, f.entries.map((e) => h('div', { class: 'ditem' }, h('span', { class: 'sp-ic' + (e.direction === 'income' ? ' brand' : '') }, icon(FICON[e.category] || 'box', 20)),
          h('span', { class: 'grow' }, h('span', { class: 'row2' }, h('b', {}, FCAT[e.category] || e.category), h('b', { class: 'num ' + (e.direction === 'income' ? 'ok-t' : 'bad-t') }, (e.direction === 'income' ? '+ ' : '- ') + amt(e.amount_minor))),
            h('span', { class: 's' }, dayText(e.day) + (e.note ? ' · ' + e.note : ''))),
            owner && h('button', { type: 'button', class: 'iconbtn sm rowact danger', 'aria-label': T('Delete this expense'), title: T('Delete'), onclick: async () =>
              (await ask(T('This expense will be removed from the accounts and statistics. Continue?'), { title: T('Delete the expense?'), ok: T('Delete it') })) && act(() => call('DELETE', '/finance/entries/' + e.id), T('Removed')) }, icon('trash', 18)))))
          : h('p', { class: 'dsec-empty' }, T('No expenses recorded yet.'))),
    ],
    bar: owner && [link(T('Record an expense'), 'stats/ledger/new', '', 'plus')],
  };
}
function entryForm() {
  const d = { cat: 'internet', ...mem.get('money.entry', {}), dir: 'expense' };
  if (!ECATS.includes(d.cat)) d.cat = 'internet';
  const amount = numIn('', { min: 0, placeholder: '0' });
  const day = h('input', { type: 'date', value: new Date().toLocaleDateString('en-CA'), max: new Date().toLocaleDateString('en-CA') });
  const note = h('input', { placeholder: T('e.g. cable replacement'), maxlength: 200 });
  const err = errBox();
  const catBox = h('div');
  const drawCats = () => catBox.replaceChildren(d.dir === 'expense' ? field(T('Expense type'), options(ECATS.map((c) => [c, FCAT[c]]), d.cat, (v) => { d.cat = v; })) : h('span'));
  drawCats();
  return {
    title: T('Record an expense'), back: 'stats/ledger',
    body: [h('div', { class: 'form' },
      catBox,
      field(T('Amount'), unit(amount, cur())),
      field(T('Day'), day),
      field(T('Note'), note, T('Optional')), err)],
    bar: [btn(T('Save'), async () => {
      const a = Math.round(Number(amount.value) * 100);
      if (!(a > 0)) { err.textContent = T('Enter the amount'); return; }
      const body = { direction: 'expense', category: d.cat, amount_minor: a, day: day.value, note: note.value.trim() };
      if (await act(() => call('POST', '/finance/entries', body), T('Recorded'), 'stats/ledger')) mem.set('money.entry', d);
    }, '', 'check')],
  };
}
function fixedForm() {
  let cat = 'internet';
  const amount = numIn('', { min: 0, placeholder: '0' });
  const start = h('input', { type: 'date', value: new Date().toLocaleDateString('en-CA') });
  const err = errBox();
  return {
    title: T('Fixed monthly expense'), back: 'stats/ledger',
    body: [h('div', { class: 'form' },
      field(T('Type'), options(ECATS.map((c) => [c, FCAT[c]]), cat, (v) => { cat = v; })),
      field(T('Monthly amount'), unit(amount, cur()), T('Spread over the days of the month in the statistics')),
      field(T('Starts on'), start), err)],
    bar: [btn(T('Save'), async () => {
      const a = Math.round(Number(amount.value) * 100);
      if (!(a > 0)) { err.textContent = T('Enter the amount'); return; }
      await act(() => call('POST', '/finance/recurring', { category: cat, amount_minor: a, starts_on: start.value }), T('Saved'), 'stats/ledger');
    }, '', 'check')],
  };
}

// ---------- statistics (modelled on the go app's stats screen) ----------
const PERIODS = [['today', T('Today')], ['7d', T('7 days')], ['30d', T('30 days')], ['month', T('This month')]];
const WDAYS = [T('Sunday'), T('Monday'), T('Tuesday'), T('Wednesday'), T('Thursday'), T('Friday'), T('Saturday')];
const WORDER = [6, 0, 1, 2, 3, 4, 5]; // the week starts on Saturday
function hourWord(hr) {
  const n = hr % 12 || 12;
  return n + ' ' + (hr < 5 ? T('at night') : hr < 12 ? T('in the morning') : hr < 15 ? T('noon') : hr < 17 ? T('afternoon') : hr < 20 ? T('evening') : T('at night'));
}
function delta(cur, prev) {
  cur = Number(cur); prev = Number(prev);
  if (!prev) return cur ? h('span', { class: 'delta up' }, T('New::2')) : null;
  const p = Math.round(((cur - prev) / prev) * 100);
  if (p === 0) return h('span', { class: 'delta' }, T('Same as before'));
  return h('span', { class: 'delta ' + (p > 0 ? 'up' : 'down') }, (p > 0 ? '▲ ' : '▼ ') + Math.abs(p) + '%');
}
const kpi = (ic, label, value, d, sub) => h('div', { class: 'kpi' }, h('div', { class: 'k-top' }, h('span', { class: 'sp-ic' }, icon(ic, 18)), d || null),
  h('b', { class: 'num' }, value), h('span', { class: 'k-l' }, label), sub && h('span', { class: 'k-s' }, sub));
const shortDay = (d) => new Date(d + 'T12:00:00').toLocaleDateString(L.locale, { day: 'numeric', month: 'short' });
// Vertical bars per day (stacked when there are two series); tapping a day shows its numbers.
function dayBars(daily, series, describe, grouped = false) {
  const max = Math.max(1, ...daily.map((d) => (grouped ? Math.max(...series.map((s) => Number(d[s.key] || 0))) : series.reduce((a, s) => a + Number(d[s.key] || 0), 0))));
  const cap = h('div', { class: 'vb-cap' }, T('Tap any day to see its numbers'));
  const every = daily.length > 14 ? 5 : daily.length > 7 ? 2 : 1;
  const cols = daily.map((d, i) => {
    const col = h('button', { type: 'button', class: 'vb', 'aria-label': shortDay(d.day) + ': ' + describe(d), onclick: () => {
      cols.forEach((c) => c.classList.remove('on')); col.classList.add('on');
      cap.replaceChildren(h('b', {}, new Date(d.day + 'T12:00:00').toLocaleDateString(L.locale, { weekday: 'long', day: 'numeric', month: 'long' })), ' · ' + describe(d));
    } }, grouped
      ? h('span', { class: 'vb-group' }, series.map((s) => { const seg = h('i', { class: s.cls }); seg.style.height = ((Number(d[s.key] || 0) / max) * 100).toFixed(1) + '%'; return h('span', { class: 'vb-stack' }, seg); }))
      : h('span', { class: 'vb-stack' }, series.map((s) => { const seg = h('i', { class: s.cls }); seg.style.height = ((Number(d[s.key] || 0) / max) * 100).toFixed(1) + '%'; return seg; })),
    h('span', { class: 'vb-l' }, (daily.length - 1 - i) % every === 0 ? String(new Date(d.day + 'T12:00:00').getDate()) : ''));
    return col;
  });
  return h('div', { class: 'vbars-wrap' }, h('div', { class: 'vbars' + (daily.length > 14 ? ' dense' : '') }, cols), cap);
}
const legend = (...items) => h('div', { class: 'legend' }, items.map(([cls, t]) => h('span', {}, h('i', { class: cls }), t)));
function heatmap(heat) {
  let best = [0, 0, 0];
  for (let d = 0; d < 7; d++) for (let hr = 0; hr < 24; hr++) if (heat[d][hr] > best[0]) best = [heat[d][hr], d, hr];
  const max = Math.max(1, best[0]);
  const grid = h('div', { class: 'heat' },
    WORDER.map((d) => [h('span', { class: 'hm-d' }, WDAYS[d].replace(T('the'), '')),
      ...heat[d].map((n, hr) => h('i', { class: 'l' + (n ? Math.min(4, Math.ceil((n / max) * 4)) : 0), title: WDAYS[d] + ' ' + hourWord(hr) + ': ' + n })) ]),
    h('span'), ...[0, 6, 12, 18].map((hr) => h('span', { class: 'hm-h' }, hourWord(hr))));
  return h('div', {}, grid,
    h('div', { class: 'heat-scale' }, h('span', {}, T('Quiet')), [0, 1, 2, 3, 4].map((l) => h('i', { class: 'l' + l })), h('span', {}, T('Busy'))),
    best[0] ? h('p', { class: 'insight' }, icon('bolt', 18), h('span', {}, T('Busiest time: day ') + WDAYS[best[1]] + T(' Clock ') + hourWord(best[2]) + ' (' + counted(best[0], T('1 session'), T('2 sessions'), T('sessions::2'), T('sessions')) + ')')) : null);
}
function donut(parts, { fmt = (n) => n, center, unit = T('users') } = {}) {
  const total = parts.reduce((a, p) => a + p[1], 0) || 1, r = 42, c = 2 * Math.PI * r;
  const svg = document.createElementNS(SVGNS, 'svg');
  svg.setAttribute('viewBox', '0 0 100 100'); svg.setAttribute('class', 'donut-svg'); svg.setAttribute('aria-hidden', 'true');
  let off = 0;
  for (const [, n, cls] of [['', total, 'dn-track'], ...parts]) {
    const el = document.createElementNS(SVGNS, 'circle');
    for (const [k, v] of Object.entries({ cx: 50, cy: 50, r, class: cls })) el.setAttribute(k, v);
    if (cls !== 'dn-track') { const len = (n / total) * c; el.setAttribute('stroke-dasharray', len.toFixed(2) + ' ' + c.toFixed(2)); el.setAttribute('stroke-dashoffset', (-off).toFixed(2)); off += len; }
    svg.append(el);
  }
  return h('div', { class: 'donut' }, h('div', { class: 'dn-box' }, svg, h('div', { class: 'dn-text' + (center ? ' small' : '') }, h('b', { class: 'num' }, center || String(parts.reduce((a, p) => a + p[1], 0))), h('span', {}, unit))),
    h('div', { class: 'dn-legend' }, parts.map(([label, n, cls]) => h('div', {}, h('i', { class: cls }), h('span', { class: 'grow' }, label), h('b', { class: 'num' }, fmt(n)), h('small', {}, Math.round((n / total) * 100) + '%')))));
}
function hbars(rows) {
  const max = Math.max(1, ...rows.map((r) => r.value));
  return h('div', { class: 'hbars' }, rows.map((r, i) => {
    const bar = h('i'); bar.style.width = Math.max(2, (r.value / max) * 100).toFixed(1) + '%';
    return h(r.href ? 'a' : 'div', { class: 'hb', href: r.href || null }, h('span', { class: 'hb-n' }, i + 1),
      h('span', { class: 'grow' }, h('span', { class: 'row2' }, h('b', {}, r.title), h('span', { class: 'num' }, r.label)), h('span', { class: 'hb-track' }, bar), r.sub && h('span', { class: 's' }, r.sub)));
  }));
}
async function statsPage(seg = 'traffic') {
  if (!['traffic', 'users', 'money'].includes(seg)) seg = 'traffic';
  const st = mem.get('stats', { period: '7d' });
  const { report: r } = await call('GET', '/stats/report?period=' + st.period);
  const total = r.download_bytes + r.upload_bytes, prevTotal = r.prev_download_bytes + r.prev_upload_bytes;
  const tabs = h('div', { class: 'tabs-seg three' }, [['traffic', T('Usage')], ['users', T('Users')], ['money', T('Finance')]].map(([id, t]) => h('a', { href: '#stats/' + id, class: seg === id ? 'on' : '' }, t)));
  const periods = options(PERIODS, st.period, (v) => { mem.set('stats', { period: v }); render(); });
  periods.classList.add('periods');
  const range = h('p', { class: 'range' }, r.days === 1 ? T('Today ') + date(r.from) : T('of ') + shortDay(r.from) + T(' to ') + shortDay(r.to), T(' · compared with the previous period'));
  const one = r.days === 1;
  let body;
  if (seg === 'traffic') {
    body = [
      h('div', { class: 'kpis' }, kpi('down', T('Download::2'), size(r.download_bytes), delta(r.download_bytes, r.prev_download_bytes)),
        kpi('up', T('Upload'), size(r.upload_bytes), delta(r.upload_bytes, r.prev_upload_bytes)),
        kpi('users', T('Average per user'), size(r.users ? total / r.users : 0), delta(r.users ? total / r.users : 0, r.prev_users ? prevTotal / r.prev_users : 0)),
        kpi('clock', T('Daily average::2'), size(total / r.days), delta(total, prevTotal))),
      !one && h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Daily usage')), h('b', { class: 'num' }, size(total))),
        legend(['s-down', T('Download')], ['s-up', T('Up')]),
        dayBars(r.daily, [{ key: 'download_bytes', cls: 's-down' }, { key: 'upload_bytes', cls: 's-up' }], (d) => T('Download ') + size(d.download_bytes) + T(' · upload ') + size(d.upload_bytes))),
      r.packages.some((p) => p.bytes) && h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Usage by package'))),
        hbars(r.packages.filter((p) => p.bytes).sort((a, b) => b.bytes - a.bytes).map((p) => ({ title: p.name || T('Deleted package'), value: p.bytes, label: size(p.bytes), sub: Math.round((p.bytes / Math.max(1, total)) * 100) + T('% of usage') })))),
    ];
  } else if (seg === 'users') {
    const peakDay = r.daily.reduce((a, d) => (d.sessions > a.sessions ? d : a), r.daily[0]);
    body = [
      h('div', { class: 'kpis' }, kpi('users', T('Users'), r.users, delta(r.users, r.prev_users)),
        kpi('wifi', T('Sign-ins'), r.sessions, delta(r.sessions, r.prev_sessions)),
        kpi('clock', T('sign-ins per day'), trim(r.sessions / r.days), delta(r.sessions, r.prev_sessions)),
        kpi('bolt', T('Busiest day'), peakDay && peakDay.sessions ? shortDay(peakDay.day) : '—', null, peakDay && peakDay.sessions ? counted(peakDay.sessions, T('1 session'), T('2 sessions'), T('sessions::2'), T('sessions')) : '')),
      h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('User types'))),
        donut([[T('cards::2'), r.voucher_users, 's-down'], [T('subscribers'), r.customer_users, 's-ok']])),
      h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Busy hours')), h('small', {}, T('By sign-in time'))), heatmap(r.heat)),
      !one && h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Daily sign-ins')), h('b', { class: 'num' }, r.sessions)),
        dayBars(r.daily, [{ key: 'sessions', cls: 's-down' }], (d) => counted(d.sessions, T('1 session'), T('2 sessions'), T('sessions::2'), T('sessions')))),
      r.top.length && h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Top users by usage'))),
        hbars(r.top.map((u) => ({ title: u.name || (u.kind === 'voucher' ? T('cards') : T('subscriber')), value: u.bytes, label: size(u.bytes),
          sub: u.kind === 'voucher' ? h('span', {}, T('card · '), h('span', { class: 'mono' }, u.note || '')) : h('span', {}, T('subscriber · '), h('span', { class: 'ltr' }, u.note || '')),
          href: u.kind === 'customer' ? '#subs/' + u.id : null })))),
    ];
  } else {
    const m = r.money, best = [...r.packages].sort((a, b) => b.revenue_minor - a.revenue_minor);
    const profitTone = m.profit_minor < 0 ? 'bad' : 'ok';
    body = [
      h('section', { class: 'profit ' + profitTone }, h('div', { class: 'row2' }, h('span', {}, T('Net profit')), delta(m.profit_minor, m.prev_profit_minor)),
        h('b', { class: 'num' }, (m.profit_minor < 0 ? '- ' : '') + amt(Math.abs(m.profit_minor))),
        h('div', { class: 'pf-split' }, h('span', {}, T('Income '), h('b', { class: 'num' }, amt(m.income_minor))), h('span', {}, T('Expenses '), h('b', { class: 'num' }, amt(m.expenses_minor))))),
      h('div', { class: 'kpis' }, kpi('coin', T('Income'), amt(m.income_minor), delta(m.income_minor, m.prev_income_minor)),
        kpi('out', T('Expenses'), amt(m.expenses_minor), delta(m.expenses_minor, m.prev_expenses_minor), m.fixed_minor ? T('of which fixed ') + amt(m.fixed_minor) : ''),
        kpi('card', T('cards activated'), r.cards_activated, delta(r.cards_activated, r.prev_cards_activated)),
        kpi('box', T('Average card price'), amt(r.cards_activated ? r.revenue_minor / r.cards_activated : 0))),
      !one && h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Daily income and expenses'))),
        legend(['s-ok', T('Signed in')], ['s-bad', T('Expenses::2')]),
        dayBars(m.daily, [{ key: 'income_minor', cls: 's-ok' }, { key: 'expense_minor', cls: 's-bad' }], (d) => T('Signed in ') + amt(d.income_minor) + T(' · expenses ') + amt(d.expense_minor), true)),
      h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Expenses')), h('a', { class: 'dsec-link', href: '#stats/ledger' }, T('Details'))),
        m.expenses_by_category.length ? hbars(m.expenses_by_category.map((x) => ({ title: FCAT[x.category] || x.category, value: x.amount_minor, label: amt(x.amount_minor) })))
          : h('p', { class: 'dsec-empty' }, T('No expenses recorded in this period. Record the internet package, landline and repairs to get the right net profit.'))),
      h('section', { class: 'card chart' }, h('div', { class: 'ch-h' }, h('h3', {}, T('Package income'))),
        best.length ? hbars(best.map((p) => ({ title: p.name || T('Deleted package'), value: p.revenue_minor || p.cards_activated, label: amt(p.revenue_minor),
          sub: cards(p.cards_activated) + T(' · usage ') + size(p.bytes), href: p.id ? '#cards/packages/' + p.id : null }))) : h('p', { class: 'dsec-empty' }, T('No cards were activated in this period.'))),
      h('p', { class: 'hint center' }, T('Income = the card price when it\'s activated + subscribers\' balance price. Expenses = what you record + fixed expenses spread over the days of the month.')),
    ];
  }
  return { title: T('Statistics and finance'), sub: PERIODS.find((p) => p[0] === st.period)[1], body: [tabs, periods, range, ...body],
    bar: seg === 'money' && can('owner') && [link(T('Record an expense'), 'stats/ledger/new', '', 'plus'), link(T('All expenses'), 'stats/ledger', 'soft', 'coin')] };
}

// ---------- more ----------
const MORE = {
  async app() {
    const ios = /iphone|ipad|ipod/i.test(navigator.userAgent), trusted = window.isSecureContext && app.sw === 'ok';
    const steps = (title, list) => h('section', { class: 'box section' }, h('h3', {}, title), h('ol', { class: 'steps' }, list.map((x) => h('li', {}, x))));
    const state = standalone() ? ['ok', 'check', T('The dashboard is running as an app'), T('You opened it from its icon on the home screen.')]
      : trusted ? ['brand', 'phone', T('Ready to install'), ios ? T('From the share button choose «Add to Home Screen».') : T('Tap «Install the app» below.')]
        : ['brand', 'phone', T('The dashboard works normally in the browser'), T('Installing it as an app is optional. If you want to, install the router certificate once first, because the browser won\'t allow installing without it.')];
    return {
      title: T('Mobile app'), back: 'settings',
      body: [
        h('div', { class: 'card appstate ' + state[0] }, h('span', { class: 'dlg-icon' }, icon(state[1], 26)), h('div', {}, h('b', {}, state[2]), h('p', { class: 'hint' }, state[3]))),
        !standalone() && trusted && !ios && (app.prompt ? btn(T('Install the app'), async () => { app.prompt.prompt(); const r = await app.prompt.userChoice; if (r.outcome === 'accepted') { app.prompt = null; toast(T('Installed')); render(); } }, 'block', 'plus')
          : h('p', { class: 'hint' }, T('If the install button doesn\'t show: open the browser menu (⋮) and choose «Install app» or «Add to Home screen».'))),
        !trusted && steps(T('Optional: 1. Install the router certificate (once)'), [
          h('span', {}, T('Download the certificate here: '), h('a', { href: '/bago-ca.crt', class: 'inline-link', download: 'bago-router-ca.crt' }, T('Router certificate'))),
          ios ? T('Open Settings > «Profile Downloaded» > Install.') : T('Open Settings > Security > Encryption & credentials > Install a certificate > CA certificate, and pick the file.'),
          ios ? T('Then: Settings > General > About > Certificate Trust Settings, and turn on «bago router CA».') : T('If asked, confirm that you want to install it.'),
          T('Close the browser and open the dashboard again; the lock next to the address will be fine.')]),
        !standalone() && steps(trusted ? T('How to install') : T('2. Install the app'), ios
          ? [T('Open the dashboard in Safari.'), T('Tap the share button.'), T('Choose «Add to Home Screen».')]
          : [T('Open the dashboard in Chrome.'), T('Tap «Install the app» here, or from the browser menu (⋮) choose «Install app».'), T('You\'ll find the «Network» icon on your home screen; it opens without the browser bar.')]),
        h('p', { class: 'hint center' }, T('The app works on the router\'s network only, and keeps opening even if the connection drops for a moment.')),
      ],
    };
  },
  async packages() {
    const [all, bs] = await Promise.all([allPackages(), allBatches().catch(() => [])]), list = all.filter((p) => !p.archived), arch = all.length - list.length;
    const op = can('operator');
    return {
      title: T('Cards'), sub: list.length ? counted(list.length, T('1 package'), T('2 packages'), T('packages::2'), T('packages')) : '',
      body: [list.length ? h('div', { class: 'rlist' }, list.map((p, n) => packageCard(p, bs.filter((b) => b.package_id === p.id), { tone: TONES[n % 4] })))
        : h('div', { class: 'card' }, empty('box', T('No packages'), T('A package sets the card\'s speed, limit and price'))),
        all.length && archLink('cards/packages/archive', arch, [T('1 package'), T('2 packages'), T('packages::2'), T('packages')])],
      add: op && addBtn(T('New package'), 'cards/packages/new'),
    };
  },
  async bans() {
    const [list, people] = await Promise.all([call('GET', '/restrictions'), call('GET', '/customers?limit=500').catch(() => [])]);
    const names = Object.fromEntries((people || []).map((c) => [c.id, c.display_name || c.username]));
    const who = (r) => r.device_mac ? h('span', { class: 't mono ltr', dir: 'ltr' }, r.device_mac)
      : r.customer_id ? h('span', { class: 't' }, T('Subscriber: ') + (names[r.customer_id] || T('Deleted')))
      : h('span', { class: 't' }, T('cards'));
    const op = can('operator');
    return {
      title: T('Blocked devices'), back: 'settings',
      body: [list.length ? h('div', { class: 'rlist' }, list.map((r) => rcard({ ic: r.device_mac ? 'phone' : r.customer_id ? 'users' : 'card', tone: 'amber',
        title: who(r), sub: (r.reason && r.reason !== 'banned' ? r.reason : T('Blocked')) + (r.expires_at ? T(' · until ') + when(r.expires_at) : ''),
        status: h('span', { class: 'rc-st ' + (r.expires_at ? 'done' : 'off') }, r.expires_at ? T('Temporary') : T('Permanent')),
        acts: op && [btn(T('Unblock'), () => act(() => call('DELETE', '/restrictions/' + r.id), T('Unblocked')), 'soft sm', 'check')] })))
        : h('div', { class: 'card' }, empty('ban', T('No blocked devices'), T('You can block a device from the online page or from here')))],
      add: op && addBtn(T('Block a device'), 'settings/bans/new'),
    };
  },
  async system() {
    const s = await call('GET', '/system/status'); const sync = s.sync || {}; const host = s.host || {};
    if (sync.mode === 'fas') {
      const r = s.router || {};
      return {
        title: T('Router status'), back: 'settings', sub: T('From the cloud'),
        body: [
          h('div', { class: 'list' }, row(T('Router'), r.name || '—'), row(T('Connected to the cloud'), r.online ? T('Yes') : T('No')),
            row(T('Last seen'), r.last_seen_at ? ago(r.last_seen_at) : '—'), row(T('Last time it sent numbers'), r.last_push_at ? ago(r.last_push_at) : '—'),
            row(T('Changes that haven\'t reached the router yet'), String(Math.max(0, (sync.head_rev || 0) - (sync.pull_rev || 0)))), row(T('Router version'), r.agent_version || '—')),
          h('div', { class: 'card' }, T('Memory, storage and CPU load show in local mode only, from the router itself.')),
        ],
      };
    }
    return {
      title: T('Router status'), back: 'settings',
      body: [
        h('div', { class: 'tiles' }, h('div', {}, h('b', { class: 'num' }, host.mem_available_mb ?? '—'), h('span', {}, T('MB free memory'))),
          h('div', {}, h('b', { class: 'num' }, host.data_free_mb ?? '—'), h('span', {}, T('MB free storage'))), h('div', {}, h('b', { class: 'num' }, host.load_1m ?? '—'), h('span', {}, T('CPU load')))),
        h('div', { class: 'list' }, row(T('Running for'), hours(Math.max(0, Math.round(s.uptime_seconds / 3600)))), row(T('Max online users'), s.engine.max_sessions),
          row(T('Clock'), s.engine.clock_synced ? T('Correct') : T('Not correct')), row(T('Cloud'), sync.mode === 'offline' ? T('No cloud') : sync.last_error ? T('Not connected') : T('Connected')),
          row(T('Last sync'), sync.last_pull ? ago(sync.last_pull) : '—'), row(T('Changes waiting to be sent'), s.pending_ops)),
        sync.last_error ? h('div', { class: 'card err' }, sync.last_error) : null,
        can('operator') && sync.mode !== 'offline' && btn(T('Sync with the cloud now'), () => act(() => call('POST', '/system/sync', {}), T('Sync requested')), 'soft block', 'sync'),
      ],
    };
  },
  async admins() {
    if (!can('owner')) throw new Error('role_required:owner');
    const list = await call('GET', '/admins');
    return {
      title: T('Admins'), back: 'settings',
      body: [h('div', { class: 'rlist' }, list.map((a, n) => rcard({ letter: a.username.slice(0, 1).toUpperCase(), tone: a.active ? TONES[n % 4] : 'gray',
        title: h('span', { class: 'ltr' }, a.username), sub: ROLE[a.role] + (a.id === me.id ? T(' · that\'s you') : ''),
        status: h('span', { class: 'rc-st ' + (a.active ? 'live' : 'off') }, a.active ? T('Active') : T('Paused')),
        acts: !fas.on && a.id !== me.id && [btn(a.active ? T('Stop it') : T('Enable'), () => act(() => call('PATCH', '/admins/' + a.id, { active: !a.active }), a.active ? T('Stopped') : T('Enabled')), 'soft sm', a.active ? 'ban' : 'check')] }))),
        fas.on && h('div', { class: 'card' }, T('These are the network\'s members in the cloud. Router admins are added in local mode.'))],
      add: !fas.on && addBtn(T('New admin'), 'settings/admins/new'),
    };
  },
  async 'admin-macs'() {
    if (!can('owner')) throw new Error('role_required:owner');
    if (fas.on) return { title: T('Admin devices (MAC)'), back: 'settings', body: [h('div', { class: 'card' }, T('This can only be done on the router itself (local mode)'))] };
    const data = await call('GET', '/admin-macs');
    const macs = data.macs || [];
    const cur = data.current_mac || '';
    const input = h('input', { dir: 'ltr', autocapitalize: 'none', spellcheck: 'false', placeholder: 'aa:bb:cc:dd:ee:ff' });
    const err = errBox();
    const addMAC = async (val) => {
      err.textContent = '';
      const mac = String(val || '').trim();
      if (!mac) { err.textContent = T('The device address (MAC) isn\'t valid'); return; }
      try {
        await call('POST', '/admin-macs', { mac });
        toast(T('Saved'));
        render();
      } catch (e) { err.textContent = msg(e); }
    };
    const rmMAC = async (mac) => {
      if (await ask(mac, { title: T('Remove admin device'), ok: T('Remove'), danger: true })) {
        await act(() => call('DELETE', '/admin-macs/' + encodeURIComponent(mac)), T('Removed'));
      }
    };
    const canAddCurrent = cur && !macs.includes(cur);
    return {
      title: T('Admin devices (MAC)'),
      sub: T('Devices allowed to open SSH, LuCI and this dashboard'),
      back: 'settings',
      body: [
        h('div', { class: 'form' },
          field(T('Add MAC address'), input, T('Format: aa:bb:cc:dd:ee:ff (turn off Private/Random MAC on admin devices)')),
          err,
          h('div', { class: 'acts' },
            btn(T('Add'), () => addMAC(input.value), '', 'plus'),
            canAddCurrent && btn(T('Add this device') + ' (' + cur + ')', () => addMAC(cur), 'soft', 'pc'))),
        h('div', { class: 'rlist' }, macs.map((m, n) => {
          const isCur = cur && m === cur;
          const locked = isCur || macs.length <= 1;
          return rcard({
            ic: 'pc', tone: isCur ? 'mint' : TONES[n % 4],
            title: h('span', { class: 'mono ltr', dir: 'ltr' }, m),
            sub: isCur ? T('This device') + (data.current_ip ? ' · ' + data.current_ip : '') : T('Admin device'),
            status: h('span', { class: 'rc-st live' }, isCur ? T('This device') : T('Allowed')),
            acts: !locked && [btn(T('Remove'), () => rmMAC(m), 'soft sm danger', 'trash')],
          });
        })),
        h('p', { class: 'hint' }, T('Changes apply right away and are saved in /etc/bago/node.json. For safety, you can\'t remove the last MAC or this device.')),
      ],
    };
  },
  async wan() {
    if (!can('owner')) throw new Error('role_required:owner');
    if (fas.on) return { title: T('Internet (WAN)'), back: 'settings', body: [h('div', { class: 'card' }, T('This can only be done on the router itself (local mode)'))] };
    const data = await call('GET', '/network/wan');
    const cfg = data.config || {};
    const st = data.status || {};
    let proto = cfg.proto || 'dhcp';
    const userIn = h('input', { dir: 'ltr', autocapitalize: 'none', spellcheck: 'false', value: cfg.username || '', placeholder: 'isp-username' });
    const passIn = h('input', { type: 'password', dir: 'ltr', autocomplete: 'new-password', placeholder: cfg.has_password ? T('Leave empty to keep current password') : '' });
    const ipIn = h('input', { dir: 'ltr', value: cfg.ipaddr || '', placeholder: '192.168.0.2' });
    const maskIn = h('input', { dir: 'ltr', value: cfg.netmask || '255.255.255.0', placeholder: '255.255.255.0' });
    const gwIn = h('input', { dir: 'ltr', value: cfg.gateway || '', placeholder: '192.168.0.1' });
    const dnsIn = h('input', { dir: 'ltr', value: cfg.dns || '', placeholder: '1.1.1.1 8.8.8.8' });
    const pppoeBox = h('div', { class: 'group' }, field(T('PPPoE username'), userIn), field(T('PPPoE password'), passIn));
    const staticBox = h('div', { class: 'group' },
      field(T('IP address'), ipIn),
      field(T('Netmask'), maskIn),
      field(T('Gateway'), gwIn),
      field(T('DNS servers'), dnsIn, T('Optional, separate with spaces')));
    const syncBoxes = () => {
      pppoeBox.hidden = proto !== 'pppoe';
      staticBox.hidden = proto !== 'static';
    };
    syncBoxes();
    const err = errBox();
    const protoPick = options([['dhcp', T('DHCP (Auto)')], ['pppoe', 'PPPoE'], ['static', T('Static IP')]], proto, (v) => { proto = v; syncBoxes(); });
    return {
      title: T('Internet (WAN)'),
      sub: st.up ? T('Connected') + (st.l3_device ? ' · ' + st.l3_device : '') : T('Disconnected'),
      back: 'settings',
      body: [
        h('div', { class: 'list' },
          row(T('Status'), h('span', { class: 'pill ' + (st.up ? 'ok' : 'bad') }, st.up ? T('Connected') : T('Disconnected'))),
          row(T('Interface'), h('span', { class: 'mono ltr' }, st.l3_device || cfg.device || '—')),
          row(T('IPv4 address'), h('span', { class: 'mono ltr' }, st.ipv4 || '—')),
          row(T('Uptime'), st.uptime ? dur(st.uptime) : '—')),
        data.mock && h('p', { class: 'hint' }, T('Demo mode: changes are simulated locally and not sent to OpenWrt.')),
        h('div', { class: 'form' },
          field(T('Connection type'), protoPick),
          pppoeBox,
          staticBox,
          err),
        h('p', { class: 'hint' }, T('Saving reloads the WAN connection. LAN (192.168.1.1) and this dashboard (10.0.0.2) stay reachable.')),
      ],
      bar: [btn(T('Save & Apply'), async () => {
        err.textContent = '';
        try {
          await call('PUT', '/network/wan', {
            proto, username: userIn.value.trim(), password: passIn.value,
            ipaddr: ipIn.value.trim(), netmask: maskIn.value.trim(), gateway: gwIn.value.trim(), dns: dnsIn.value.trim(),
          });
          toast(T('Saved — reconnecting internet'));
          setTimeout(() => { if (location.hash === '#settings/wan') render(); }, 1500);
        } catch (e) { err.textContent = msg(e); }
      }, '', 'check')],
    };
  },
  async wireless() {
    if (!can('owner')) throw new Error('role_required:owner');
    if (fas.on) return { title: T('Wireless (Wi-Fi)'), back: 'settings', body: [h('div', { class: 'card' }, T('This can only be done on the router itself (local mode)'))] };
    const data = await call('GET', '/network/wireless');
    const radios = data.radios || [];
    const cards = radios.map((rd) => {
      let enabled = !!rd.enabled;
      let enc = rd.encryption === 'psk2' ? 'psk2' : 'none';
      const ssidIn = h('input', { dir: 'ltr', value: rd.ssid || '', placeholder: 'SuperWiFi' });
      const keyIn = h('input', { type: 'password', dir: 'ltr', autocomplete: 'new-password', placeholder: rd.has_key ? T('Leave empty to keep current password') : T('At least 8 characters') });
      const countryIn = h('input', { dir: 'ltr', maxlength: 2, value: rd.country || '', placeholder: 'BD' });
      const chIn = h('input', { dir: 'ltr', value: rd.channel || 'auto', placeholder: 'auto' });
      const keyWrap = field(T('Wi-Fi password (WPA2)'), keyIn);
      keyWrap.hidden = enc !== 'psk2';
      const encPick = options([['none', T('Open (No password)')], ['psk2', 'WPA2-PSK']], enc, (v) => {
        enc = v;
        keyWrap.hidden = v !== 'psk2';
      });
      const err = errBox();
      const bandLbl = rd.band === '5g' ? '5 GHz' : rd.band === '2g' ? '2.4 GHz' : (rd.band || rd.radio);
      return h('section', { class: 'card form' },
        h('div', { class: 'row2' },
          h('b', {}, bandLbl + ' · ' + rd.radio),
          h('span', { class: 'pill ' + (rd.up ? 'ok' : rd.enabled ? 'warn' : '') }, rd.up ? T('On') : rd.enabled ? T('Starting') : T('Off'))),
        switchRow(T('Enable Wi-Fi'), rd.iface || rd.radio, enabled, (v) => { enabled = v; }),
        field(T('Wi-Fi name (SSID)'), ssidIn),
        field(T('Security'), encPick, T('Keep Open for automatic captive portal sign-in')),
        keyWrap,
        h('div', { class: 'grid2' }, field(T('Country code'), countryIn, 'BD / US'), field(T('Channel'), chIn, 'auto / 1 / 36')),
        err,
        h('div', { class: 'acts' }, btn(T('Save & Apply'), async () => {
          err.textContent = '';
          try {
            await call('PUT', '/network/wireless', {
              radio: rd.radio, iface: rd.iface, enabled,
              ssid: ssidIn.value.trim(), encryption: enc, key: keyIn.value,
              country: countryIn.value.trim().toUpperCase(), channel: chIn.value.trim(),
            });
            toast(T('Saved — reloading Wi-Fi'));
            setTimeout(() => { if (location.hash === '#settings/wireless') render(); }, 1500);
          } catch (e) { err.textContent = msg(e); }
        }, '', 'check')));
    });
    return {
      title: T('Wireless (Wi-Fi)'),
      sub: radios.length ? radios.length + ' ' + T('radios') : T('No Wi-Fi radios found'),
      back: 'settings',
      body: [
        data.mock && h('p', { class: 'hint' }, T('Demo mode: changes are simulated locally and not sent to OpenWrt.')),
        ...(cards.length ? cards : [h('div', { class: 'card' }, empty('wifi', T('No Wi-Fi radios found'), T('Check OpenWrt wireless config in LuCI')))]),
        h('p', { class: 'hint' }, T('Note: phones connected to this Wi-Fi may disconnect briefly while Wi-Fi reloads.')),
      ],
    };
  },
};

async function packageForm(id) {
  id = id ? Number(id) : 0;
  const p = id ? (await allPackages()).find((x) => x.id === id) : null;
  if (id && !p) throw new Error('not_found');
  const DUR_UNITS = { min: [60, T('1 minute')], hour: [3600, T('1 hour')], day: [86400, T('1 day')], month: [2592000, T('Month')] };
  const saved = p ? null : mem.get('package', { down: 4, up: 1, quota: 1, qunit: 'gb', hours: 24, price: 5 });
  const initQuota = () => {
    let bytes = 0;
    if (p) bytes = p.limit_bytes || 0;
    else if (saved.quota !== undefined) bytes = saved.quota > 0 ? Math.round(saved.quota * (saved.qunit === 'mb' ? MB : GB)) : 0;
    else bytes = (saved.gb || 0) > 0 ? Math.round(saved.gb * GB) : 0;
    if (!bytes) return { mode: 'unlimited', quota: 1, qunit: 'gb' };
    if (bytes < GB || bytes % (GB / 10) !== 0) {
      return { mode: 'custom', quota: Number((bytes / MB).toFixed(1)), qunit: 'mb' };
    }
    return { mode: 'custom', quota: Number((bytes / GB).toFixed(1)), qunit: 'gb' };
  };
  const initDur = () => {
    const secs = p ? (p.duration_seconds || 0) : Math.round((saved.hours || 0) * 3600);
    if (!secs) return { mode: 'unlimited', val: 1, unit: 'day' };
    if (secs % 2592000 === 0) return { mode: 'custom', val: secs / 2592000, unit: 'month' };
    if (secs % 86400 === 0) return { mode: 'custom', val: secs / 86400, unit: 'day' };
    if (secs % 3600 === 0) return { mode: 'custom', val: secs / 3600, unit: 'hour' };
    return { mode: 'custom', val: Math.max(1, Math.round(secs / 60)), unit: 'min' };
  };
  const q0 = initQuota();
  const dur0 = initDur();
  const d = p
    ? { down: p.download_bps / 1e6, up: p.upload_bps / 1e6, quota: q0.quota, qunit: q0.qunit, price: p.price_minor / 100 }
    : { down: saved.down, up: saved.up, quota: q0.quota, qunit: q0.qunit, price: saved.price };
  const name = h('input', { placeholder: T('e.g. 1 GB package'), value: p ? p.name : '' });
  const quotaIn = numIn(d.quota || '', { placeholder: T('Unlimited') });
  let qmode = q0.mode;
  let qunit = d.qunit;
  const quotaUnitTag = h('span', {}, qunit === 'mb' ? T('MB') : T('GB'));
  const quotaBox = h('div', { class: 'unit' }, quotaIn, quotaUnitTag);
  const price = numIn(d.price);
  const down = numIn(d.down, { min: 0.1 });
  const up = numIn(d.up, { min: 0.1 });
  let dmode = dur0.mode;
  let dval = dur0.val;
  let dunit = dur0.unit;
  let sched = p ? p.schedule || null : null;
  const err = errBox();
  const summary = h('p', { class: 'recap' });
  let tick = null;
  const limitBytes = () => {
    if (qmode !== 'custom') return null;
    const q = Number(quotaIn.value || 0);
    return q > 0 ? Math.round(q * (qunit === 'mb' ? MB : GB)) : null;
  };
  const durationSeconds = () => {
    if (dmode !== 'custom') return null;
    return dval > 0 ? Math.round(dval * DUR_UNITS[dunit][0]) : null;
  };
  const recap = () => {
    const lim = limitBytes(), secs = durationSeconds(), pr = Math.round(Number(price.value || 0) * 100);
    summary.textContent = '«' + (name.value.trim() || T('Unnamed')) + '»: ' + (lim ? size(lim) : T('with no usage limit')) + T(', download speed ') + trim(Number(down.value || 0)) + T(' MB and upload ') + trim(Number(up.value || 0)) + T(' MB, ')
      + (secs ? T('for ') + dur(secs) : T('No time limit')) + T(', ') + schedText(sched) + T(', and the card price ') + (pr ? amt(pr) : T('Free')) + '.';
    if (tick) tick.reset();
  };
  const quotaUnitPick = options([['gb', T('GB')], ['mb', T('MB')]], qunit, (u) => {
    qunit = u;
    quotaUnitTag.textContent = u === 'mb' ? T('MB') : T('GB');
    recap();
  });
  const customQuotaWrap = h('div', { class: 'group' }, quotaBox, quotaUnitPick);
  customQuotaWrap.hidden = qmode !== 'custom';
  const durBox = stepper(dval, { min: 1, max: 1440, onchange: (v) => { dval = v; recap(); } });
  const durUnitPick = options(Object.entries(DUR_UNITS).map(([k, [, l]]) => [k, l]), dunit, (u) => { dunit = u; recap(); });
  const customDurWrap = h('div', { class: 'group' }, durBox, durUnitPick);
  customDurWrap.hidden = dmode !== 'custom';
  for (const el of [name, quotaIn, price, down, up]) el.addEventListener('input', recap);
  const save = btn(T('Save the package'), async () => {
      if ([...name.value.trim()].length < 4) { err.textContent = T('The package name must be at least 4 characters'); name.focus(); return; }
      const q = qmode === 'custom' ? Number(quotaIn.value || 0) : 0;
      if (q < 0) { err.textContent = T('Some details aren\'t right, please check them'); quotaIn.focus(); return; }
      const lim = limitBytes();
      const secs = durationSeconds();
      const v = { down: Number(down.value), up: Number(up.value), quota: q, qunit, hours: secs ? secs / 3600 : 0, price: Number(price.value || 0) };
      const body = { name: name.value.trim(), download_bps: Math.round(v.down * 1e6), upload_bps: Math.round(v.up * 1e6), limit_bytes: lim,
        duration_seconds: secs, price_minor: Math.round(v.price * 100), schedule: sched };
      const r = await act(() => (p ? call('PUT', '/packages/' + p.id, { ...p, ...body }) : call('POST', '/packages', body)), T('Package saved'), p ? 'cards/packages/' + p.id : 'cards/packages');
      if (r && !p) mem.set('package', v);
  }, '', 'check');
  tick = confirmTick(save);
  recap();
  return {
    title: p ? T('Edit package') : T('New package'), back: p ? 'cards/packages/' + p.id : 'cards/packages',
    body: [h('div', { class: 'form' },
      field(T('Package name'), name, T('Required, at least 4 characters')),
      field(T('Balance'), h('div', { class: 'group' },
        options([['unlimited', T('Unlimited')], ['custom', T('Custom')]], qmode, (v) => {
          qmode = v;
          customQuotaWrap.hidden = v !== 'custom';
          recap();
        }),
        customQuotaWrap)),
      field(T('Card selling price'), unit(price, cur()), T('All the package\'s cards sell at this price')),
      h('div', { class: 'grid2' }, field(T('Download speed'), unit(down, T('MB'))), field(T('Upload speed'), unit(up, T('MB')))),
      field(T('The card works for'), h('div', { class: 'group' },
        options([['unlimited', T('No time limit')], ['custom', T('Custom')]], dmode, (v) => {
          dmode = v;
          customDurWrap.hidden = v !== 'custom';
          recap();
        }),
        customDurWrap), T('The time starts from the first sign-in with the card')),
      field(T('Working hours'), scheduleEditor(sched, (v) => { sched = v; summary.isConnected && recap(); }), T('Applies to cards issued from now on')),
      h('div', { class: 'recap-box' }, h('b', {}, T('Summary')), summary, tick),
      err)],
    bar: [save],
  };
}
function banForm() {
  const mac = h('input', { dir: 'ltr', placeholder: 'aa:bb:cc:dd:ee:ff', autocapitalize: 'none' });
  const reason = h('input', { placeholder: T('e.g. misuse') });
  let hrs = 0;
  return {
    title: T('Block a device'), back: 'settings/bans',
    body: [h('div', { class: 'form' }, field(T('Device address (MAC)'), mac), field(T('Reason'), reason, T('Optional')),
      field(T('Block duration'), options([[1, T('1 hour')], [24, T('1 day')], [168, T('Week')], [0, T('Permanent')]], 0, (v) => { hrs = v; })))],
    bar: [btn(T('Block the device'), () => act(() => call('POST', '/restrictions', { target_kind: 'mac', target: mac.value.trim(), reason: reason.value.trim() || 'banned', minutes: hrs * 60 }), T('Device blocked'), 'settings/bans'), 'danger', 'ban')],
  };
}
function adminForm() {
  const u = h('input', { dir: 'ltr', autocapitalize: 'none' });
  const p = h('input', { type: 'password', autocomplete: 'new-password', dir: 'ltr' });
  let role = 'operator';
  return {
    title: T('New admin'), back: 'settings/admins',
    body: [h('div', { class: 'form' }, field(T('Username'), u, T('In English')), field(T('Password'), p, T('At least 8 characters')),
      field(T('Validity'), choiceList([{ value: 'viewer', title: T('Viewer only'), sub: T('Views without changing anything') }, { value: 'operator', title: T('Operator'), sub: T('Creates cards and manages subscribers') }, { value: 'owner', title: T('Owner'), sub: T('Everything, including admins') }], role, (v) => { role = v; })))],
    bar: [btn(T('Add the admin'), () => act(() => call('POST', '/admins', { username: u.value.trim().toLowerCase(), password: p.value, role }), T('Admin added'), 'settings/admins'), '', 'check')],
  };
}
// Portal presentation: the network name in the portal's top bar, ticker, and More-tab contact details.
async function portalForm() {
  const p = await call('GET', '/portal');
  const title = h('input', { type: 'text', value: p.title || '', maxlength: 120, placeholder: T('e.g. Al-Nour network') });
  const text = h('textarea', { rows: 3, maxlength: 600 }); text.value = p.reminder_text || '';
  const wa = h('input', { type: 'tel', value: p.support_whatsapp || '', maxlength: 40, dir: 'ltr', placeholder: '+880 1XXX-XXXXXX' });
  const email = h('input', { type: 'email', value: p.support_email || '', maxlength: 120, dir: 'ltr', placeholder: 'support@example.com' });
  let on = p.reminder_enabled !== false;
  const textField = field(T('Reminder text'), text, T('Shown in the scrolling banner under the top bar'));
  const sync = () => { textField.hidden = !on; };
  const err = errBox();
  sync();
  return {
    title: T('Sign-in page'), back: 'settings',
    body: [h('div', { class: 'form' },
      field(T('Network name'), title, T('Shown at the top of the sign-in page')),
      switchRow(T('Scrolling banner'), T('A verse or reminder that scrolls across the page'), on, (v) => { on = v; sync(); }),
      textField,
      field(T('WhatsApp support number'), wa, T('Shown in the More tab on the captive portal (leave empty to hide)')),
      field(T('Support email'), email, T('Shown in the More tab on the captive portal (leave empty to hide)')),
      err)],
    bar: can('operator') ? [btn(T('Save'), async () => {
      try {
        await call('PUT', '/portal', {
          ...p,
          title: title.value.trim(),
          reminder_enabled: on,
          reminder_text: text.value.trim() || p.reminder_text,
          support_whatsapp: wa.value.trim(),
          support_email: email.value.trim(),
        });
        toast(T('Saved; it will show on the sign-in page right away')); location.hash = '#settings';
      } catch (e) { err.textContent = msg(e); }
    }, '', 'check')] : null,
  };
}

// Family filter (as in the bash system): family-safe DNS, forced SafeSearch, encrypted DNS blocked.
async function familyForm() {
  const f = await call('GET', '/family');
  let on = f.enabled !== false, provider = f.provider || 'cleanbrowsing';
  const PROVIDERS = [
    { value: 'cleanbrowsing', title: 'CleanBrowsing', sub: T('The default, as in the bash system') },
    { value: 'cloudflare', title: 'Cloudflare', sub: T('Fast; blocks adult and harmful content') },
    { value: 'adguard', title: 'AdGuard', sub: T('Blocks adult content and ads too') },
    { value: 'opendns', title: 'OpenDNS FamilyShield', sub: T('By Cisco') },
  ];
  const opts = h('div', { class: 'form' }, field(T('Filter provider'), choiceList(PROVIDERS, provider, (v) => { provider = v; })));
  const sync = () => { opts.hidden = !on; };
  const err = errBox();
  sync();
  return {
    title: T('Family filter'), back: 'settings',
    body: [h('div', { class: 'form' },
      switchRow(T('Family filter on'), T('Blocks adult sites for everyone online and forces safe search on Google, Bing and DuckDuckGo. YouTube keeps working normally.'), on, (v) => { on = v; sync(); })),
      opts,
      h('p', { class: 'hint' }, T('So nobody can get around the filter, the router blocks encrypted DNS (Private DNS) on customers\' devices. Admin devices are not affected.')),
      err],
    bar: can('operator') ? [btn(T('Save'), async () => {
      try {
        await call('PUT', '/family', { enabled: on, provider });
        toast(on ? T('Family filter is on') : T('Family filter is off')); location.hash = '#settings';
      } catch (e) { err.textContent = msg(e); }
    }, '', 'check')] : null,
  };
}

function passwordForm() {
  const p = h('input', { type: 'password', autocomplete: 'new-password', dir: 'ltr' });
  const err = errBox();
  return {
    title: T('Change password'), back: 'settings',
    body: [h('div', { class: 'form' }, field(T('New password'), p, T('At least 8 characters')), h('p', { class: 'hint' }, T('You\'ll be signed out on all devices; sign in again with the new one.')), err)],
    bar: [btn(T('Change password'), async () => { try { await call('POST', '/auth/password', { password: p.value }); toast(T('Changed; sign in again')); showLogin(); } catch (e) { err.textContent = msg(e); } }, '', 'check')],
  };
}

// ---------- web app ----------
const app = { sw: 'unsupported', prompt: null };
function standalone() { return matchMedia('(display-mode: standalone)').matches || navigator.standalone === true; }
if ('serviceWorker' in navigator && window.isSecureContext) {
  app.sw = 'pending';
  navigator.serviceWorker.register('/sw.js', { scope: '/' }).then(() => { app.sw = 'ok'; }, () => { app.sw = 'failed'; });
}
window.addEventListener('beforeinstallprompt', (e) => { e.preventDefault(); app.prompt = e; if (route()[0] === 'settings') render(); });
window.addEventListener('appinstalled', () => { app.prompt = null; toast(T('The app was installed on the home screen')); });
document.documentElement.classList.toggle('standalone', standalone());

// Live pages refresh themselves while they are on screen and nothing is being typed.
setInterval(() => {
  const tab = route();
  const live = (tab[0] === 'home' || (tab[0] === 'online' && !tab[1])) && !document.querySelector('.scrim');
  const typing = document.activeElement && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName);
  if (me && live && !typing && document.visibilityState === 'visible') render();
}, 15000);

window.addEventListener('afterprint', () => document.getElementById('print').replaceChildren());
rememberFasUrl();
const pendingRecovery = consumeRecoveryHash();
loadConfig().then(() => {
  if (pendingRecovery && (fas.canLocalFAS || fas.hosted)) {
    fas.mode = fas.canLocalFAS ? 'local_fas' : 'fas';
    if (pendingRecovery.token) showFasReset('', true, false, pendingRecovery.token);
    else showFasReset('', true, false, '', pendingRecovery.error || 'invalid_otp');
    return;
  }
  return boot().then(() => { if (!me && !document.querySelector('.login')) showLogin(); });
});
