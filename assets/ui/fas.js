// Mode & FAS data layer with three choices:
//   * local:     router UI + router SQLite API (/admin/api/v1).
//   * local_fas: router UI + bagod backend adapter (/admin/api/v1 with X-Bago-Mode: local_fas).
//                Tokens, keys, and Supabase calls stay strictly on bagod (CSP default-src 'self').
//   * fas:       external hosted copy (static files + fas-config.json) when away from the router.

const KEY = { mode: 'bago.mode', session: 'bago.fas.session', network: 'bago.fas.network' };
const store = {
  get(k, area = localStorage) { try { return JSON.parse(area.getItem(k)); } catch { return null; } },
  set(k, v, area = localStorage) { try { if (v === null || v === undefined) area.removeItem(k); else area.setItem(k, JSON.stringify(v)); } catch { /* disabled */ } },
};

let cfg = null;      // { backend: true, local, local_fas, fas_url } OR static { supabase_url, anon_key, local_url }
let session = null;  // static hosted mode only (never stored in browser for local_fas)
let backendUser = null;
let backendCSRF = '';
let selectedNetworkID = null;
let networks = [];

export const fas = {
  get config() { return cfg; },
  get localBackend() { return !!(cfg && cfg.backend); },
  get hosted() { return !!(cfg && !cfg.backend); },
  get canLocalFAS() { return !!(cfg && cfg.backend && cfg.local_fas); },
  get externalURL() { return (cfg && cfg.fas_url) || ''; },
  // 'local' | 'local_fas' | 'fas' | null (per tab).
  get mode() {
    const m = store.get(KEY.mode, sessionStorage);
    if (cfg && cfg.backend) {
      if (m === 'local_fas' && cfg.local_fas) return 'local_fas';
      return 'local';
    }
    if (cfg) return m;
    return 'local';
  },
  set mode(v) { store.set(KEY.mode, v, sessionStorage); },
  get isLocalFAS() { return !!(cfg && cfg.backend && cfg.local_fas && store.get(KEY.mode, sessionStorage) === 'local_fas'); },
  get on() { return this.isLocalFAS || (!!cfg && !cfg.backend && store.get(KEY.mode, sessionStorage) === 'fas'); },
  get networks() { return networks; },
  get network() {
    const id = cfg && cfg.backend ? selectedNetworkID : store.get(KEY.network);
    return networks.find((n) => n.id === id) || null;
  },
  get user() { return cfg && cfg.backend ? backendUser : (session && session.user); },
  get csrf() { return backendCSRF; },
  set csrf(v) { backendCSRF = v || ''; },
};

// Detects whether the page is served by bagod (preferred) or as a static hosted copy.
export async function loadConfig() {
  try {
    const mr = await fetch('/admin/api/v1/modes', { cache: 'no-store', credentials: 'same-origin' });
    if (mr.ok) {
      const m = await mr.json();
      if (m && typeof m.local === 'boolean') {
        cfg = { backend: true, local: m.local, local_fas: !!m.local_fas, fas_url: typeof m.fas_url === 'string' ? m.fas_url : '' };
        session = null;
        return cfg;
      }
    }
  } catch { /* fallback to static hosted config */ }
  try {
    const r = await fetch('/fas-config.json', { cache: 'no-store' });
    if (!r.ok) return null;
    const c = await r.json();
    if (c && typeof c.supabase_url === 'string' && typeof c.anon_key === 'string') {
      cfg = { supabase_url: c.supabase_url.replace(/\/+$/, ''), anon_key: c.anon_key, local_url: c.local_url || 'https://10.0.0.2' };
    }
  } catch { /* offline router without /modes */ }
  session = cfg ? store.get(KEY.session) : null;
  return cfg;
}

function fail(code) { const e = new Error(code); e.code = code; return e; }

async function backendJSON(method, path, body) {
  const headers = {};
  if (method !== 'GET' && backendCSRF) headers['X-CSRF-Token'] = backendCSRF;
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  let r;
  try {
    r = await fetch('/admin/api/v1' + path, {
      method,
      credentials: 'same-origin',
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch { throw fail('cloud_down'); }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw fail((data.error && data.error.code) || ('http_' + r.status));
  return data;
}

// Restores an existing bagod local_fas session after a page refresh.
export async function loadSession() {
  if (!fas.isLocalFAS) return null;
  try {
    const r = await backendJSON('GET', '/fas/me');
    backendUser = r.user || null;
    backendCSRF = r.csrf_token || '';
    selectedNetworkID = r.selected_id || null;
    return backendUser;
  } catch (e) {
    if (e.message === 'login_required') { backendUser = null; backendCSRF = ''; selectedNetworkID = null; networks = []; return null; }
    throw e;
  }
}

async function auth(path, body, token) {
  let r;
  try {
    r = await fetch(cfg.supabase_url + '/auth/v1' + path, {
      method: body === undefined ? 'GET' : (path === '/user' ? 'PUT' : 'POST'),
      headers: { apikey: cfg.anon_key, 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch { throw fail('cloud_down'); }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) {
    const code = data.error_code || data.code || data.error || '';
    const detail = String(code) + ' ' + String(data.msg || data.error_description || '');
    if (code === 'otp_expired' || /token has expired|otp_expired/i.test(detail)) throw fail('invalid_otp');
    if (r.status === 429 || code === 'over_email_send_rate_limit' || code === 'over_request_rate_limit') throw fail('rate_limited');
    if (r.status === 400 && /invalid/i.test(detail)) throw fail('invalid_credentials');
    if (code === 'weak_password' || code === 'same_password') throw fail(code === 'same_password' ? 'same_password' : 'invalid_password');
    throw fail(typeof code === 'string' && code ? code : 'http_' + r.status);
  }
  return data;
}

function keep(data) {
  session = { access_token: data.access_token, refresh_token: data.refresh_token,
    expires_at: data.expires_at || Math.floor(Date.now() / 1000) + (data.expires_in || 3600), user: { id: data.user.id, email: data.user.email } };
  store.set(KEY.session, session);
}

export async function signIn(email, password) {
  if (fas.isLocalFAS) {
    const r = await backendJSON('POST', '/fas/login', { email, password });
    backendUser = r.user || null;
    backendCSRF = r.csrf_token || '';
    selectedNetworkID = null;
    networks = [];
    return;
  }
  keep(await auth('/token?grant_type=password', { email, password }));
}

export async function requestPasswordReset(email) {
  if (fas.isLocalFAS) {
    await backendJSON('POST', '/fas/recover', { email });
    return;
  }
  const redirect = encodeURIComponent(location.origin + '/');
  await auth('/recover?redirect_to=' + redirect, { email });
}

// Extracts either a recovery access_token (from a pasted redirect URL, hash, or raw JWT)
// or a 6-10 digit OTP code.
export function parseRecoveryInput(raw) {
  const s = String(raw || '').trim();
  if (!s) return { error: 'invalid_otp' };
  const hashIdx = s.indexOf('#');
  const queryIdx = s.indexOf('?');
  const frag = hashIdx >= 0 ? s.slice(hashIdx + 1) : (queryIdx >= 0 ? s.slice(queryIdx + 1) : (s.includes('=') ? s : ''));
  if (frag) {
    const q = new URLSearchParams(frag);
    if (q.get('error') || q.get('error_code')) return { error: 'invalid_otp' };
    const tok = q.get('access_token');
    if (tok && tok.split('.').length === 3) return { recoveryToken: tok };
  }
  if (s.split('.').length === 3 && !/\s/.test(s)) return { recoveryToken: s };
  const code = s.replace(/[\s-]+/g, '');
  if (/^[0-9]{6,10}$/.test(code)) return { code };
  return { error: 'invalid_otp' };
}

export async function resetPassword({ email = '', code = '', recoveryToken = '', password }) {
  if (fas.isLocalFAS) {
    const body = recoveryToken ? { recovery_token: recoveryToken, password } : { email, code, password };
    const r = await backendJSON('POST', '/fas/reset', body);
    if (r.relogin) return { relogin: true };
    backendUser = r.user || null;
    backendCSRF = r.csrf_token || '';
    selectedNetworkID = null;
    networks = [];
    return { relogin: false };
  }
  if (recoveryToken) {
    const user = await auth('/user', undefined, recoveryToken);
    await auth('/user', { password }, recoveryToken);
    await auth('/logout', {}, recoveryToken).catch(() => {});
    try {
      keep(await auth('/token?grant_type=password', { email: user.email, password }));
      return { relogin: false };
    } catch {
      return { relogin: true };
    }
  }
  const data = await auth('/verify', { type: 'recovery', email, token: code });
  try {
    await auth('/user', { password }, data.access_token);
  } catch (e) {
    if (data.access_token) await auth('/logout', {}, data.access_token).catch(() => {});
    throw e;
  }
  keep(data);
  return { relogin: false };
}

export async function signOut() {
  if (fas.isLocalFAS) {
    await backendJSON('POST', '/fas/logout', {}).catch(() => {});
    backendUser = null; backendCSRF = ''; selectedNetworkID = null; networks = [];
    return;
  }
  const t = session && session.access_token;
  session = null; networks = [];
  store.set(KEY.session, null);
  if (t) await auth('/logout', {}, t).catch(() => {});
}

let refreshing = null;
async function token() {
  if (!session) throw fail('login_required');
  if (session.expires_at - 60 > Date.now() / 1000) return session.access_token;
  refreshing = refreshing || auth('/token?grant_type=refresh_token', { refresh_token: session.refresh_token })
    .then(keep, (e) => { session = null; store.set(KEY.session, null); throw e.message === 'cloud_down' ? e : fail('login_required'); })
    .finally(() => { refreshing = null; });
  await refreshing;
  return session.access_token;
}

async function rpc(name, args) {
  const t = await token();
  let r;
  try {
    r = await fetch(cfg.supabase_url + '/rest/v1/rpc/' + name, {
      method: 'POST',
      headers: { apikey: cfg.anon_key, Authorization: 'Bearer ' + t, 'Content-Type': 'application/json', 'Content-Profile': 'swbago_admin', 'Accept-Profile': 'swbago_admin' },
      body: JSON.stringify(args),
    });
  } catch { throw fail('cloud_down'); }
  const data = await r.json().catch(() => ({}));
  if (r.status === 401 || /JWT|auth_required/.test(data.message || '')) { session = null; store.set(KEY.session, null); throw fail('login_required'); }
  if (!r.ok) {
    const m = String(data.message || '').match(/[a-z][a-z0-9_:]{2,63}/);
    throw fail(m ? m[0] : 'http_' + r.status);
  }
  return data;
}

// The networks this account may manage; keeps the chosen one if it is still there.
export async function loadNetworks() {
  if (fas.isLocalFAS) {
    const r = await backendJSON('GET', '/fas/networks');
    if (r.user) backendUser = r.user;
    networks = r.networks || [];
    selectedNetworkID = r.selected_id || null;
    return networks;
  }
  const r = await rpc('dash_networks', {});
  networks = r.networks || [];
  if (!fas.network) store.set(KEY.network, networks.length === 1 ? networks[0].id : null);
  return networks;
}

export async function chooseNetwork(id) {
  if (fas.isLocalFAS) {
    const r = await backendJSON('POST', '/fas/network', { entity_id: id });
    selectedNetworkID = r.selected_id || id;
    return;
  }
  store.set(KEY.network, id);
}

// Is the router's own dashboard reachable from here (on its network)? Static hosted mode only.
export function probeLocal(ms = 1800) {
  if (!cfg || cfg.backend) return Promise.resolve(false);
  return new Promise((done) => {
    const img = new Image();
    const t = setTimeout(() => { img.src = ''; done(false); }, ms);
    img.onload = () => { clearTimeout(t); done(true); };
    img.onerror = () => { clearTimeout(t); done(false); };
    img.src = cfg.local_url.replace(/\/+$/, '') + '/icons/favicon.png?probe=' + Date.now();
  });
}

// Open the router's own dashboard. The hash tells it where the hosted web app lives.
export function goLocal() {
  location.href = cfg.local_url.replace(/\/+$/, '') + '/#fas=' + encodeURIComponent(location.origin + location.pathname);
}

// The FAS adapter: same signature and answers as app.js call() against the router.
export async function fasCall(method, path, body) {
  if (fas.isLocalFAS) {
    if (path === '/auth/logout') { await signOut(); return { ok: true }; }
    const headers = { 'X-Bago-Mode': 'local_fas' };
    if (method !== 'GET' && backendCSRF) headers['X-CSRF-Token'] = backendCSRF;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    let r;
    try {
      r = await fetch('/admin/api/v1' + path, {
        method,
        credentials: 'same-origin',
        headers,
        body: body !== undefined ? JSON.stringify(body) : undefined,
      });
    } catch { throw fail('cloud_down'); }
    const data = await r.json().catch(() => ({}));
    if (!r.ok) {
      const code = (data.error && data.error.code) || ('http_' + r.status);
      if (code === 'login_required') { backendUser = null; backendCSRF = ''; selectedNetworkID = null; networks = []; }
      throw fail(code);
    }
    if (path === '/auth/me' && data.csrf_token) backendCSRF = data.csrf_token;
    return data;
  }
  if (path === '/auth/logout') { await signOut(); return { ok: true }; }
  if (path === '/auth/password') {
    await auth('/user', { password: body && body.password }, await token());
    return { saved: true, relogin: false };
  }
  const n = fas.network;
  if (!n) throw fail('network_required');
  const u = new URL(path, 'https://x');
  const query = {};
  u.searchParams.forEach((v, k) => { query[k] = v; });
  return rpc('dash', { p_entity: n.id, p_method: method, p_path: u.pathname, p_query: query, p_body: body === undefined ? {} : body });
}
