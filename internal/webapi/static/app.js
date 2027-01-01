'use strict';

const ICONS = {
  inbox: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="22 12 16 12 14 15 10 15 8 12 2 12"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/></svg>',
  send: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><line x1="22" y1="2" x2="11" y2="13"/><polygon points="22 2 15 22 11 13 2 9 22 2"/></svg>',
  file: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/></svg>',
  trash: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="3 6 5 6 21 6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/></svg>',
  folder: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/></svg>',
  'folder-input': '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4l2 3h8a2 2 0 0 1 2 2v2"/><path d="M14 10h8m-3-3 3 3-3 3" transform="translate(0,0)"/></svg>',
  star: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>',
  mail: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="16" rx="2"/><path d="m22 7-10 6L2 7"/></svg>',
  'mail-open': '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21.2 8.4c.5.38.8.97.8 1.6v10a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V10a2 2 0 0 1 .8-1.6l8-6a2 2 0 0 1 2.4 0l8 6Z"/><path d="m22 10-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 10"/></svg>',
  shield: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/></svg>',
  refresh: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12a9 9 0 1 1-2.64-6.36L21 8"/><polyline points="21 3 21 8 16 8"/></svg>',
  search: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>',
  reply: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="9 17 4 12 9 7"/><path d="M20 18v-2a4 4 0 0 0-4-4H4"/></svg>',
  forward: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><polyline points="15 17 20 12 15 7"/><path d="M4 18v-2a4 4 0 0 0 4-4h12"/></svg>',
  paperclip: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/></svg>',
  gauge: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 14l4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0z"/></svg>',
  users: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg>',
  globe: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M2 12h20"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/></svg>',
  bell: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/></svg>',
  archive: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="5" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"/><path d="M10 12h4"/></svg>',
  sun: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"/></svg>',
  moon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>',
};

const state = {
  email: '',
  account: '',
  canSwitch: false,
  isAdmin: false,
  folder: 'INBOX',
  quickView: '',
  filter: 'all',
  query: '',
  offset: 0,
  limit: 30,
  total: 0,
  stats: {},
  folders: [],
  messages: [],
  warnings: [],
  selectedId: null,
  selectedIds: new Set(),
  currentMsg: null,
  htmlBody: '',
  remoteImages: false,
  mode: 'mail',
  adminTab: 'overview',
  compose: null,
  autoSaveTimer: null,
};

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

// --- Motion scale & numeric transitions ---
const MOTION_MS = { fast: 120, base: 180, slow: 240, stat: 360 };
const numberMotionFrames = new Map();
const motionCleanups = new WeakMap();
let motionTokenSeq = 0;
let overviewStatsSnapshot = null;
let overviewStatsContext = '';
let storageMotionContext = '';
let storageMotionUsed = null;
let storageMotionQuota = null;
let storageMotionHasQuota = false;

function prefersReducedMotion() {
  try {
    const mq = typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia('(prefers-reduced-motion: reduce)') : null;
    return !!(mq && mq.matches);
  } catch (_) { return false; }
}

function releaseMotionCleanup(el, cls, token) {
  if (!el || !el.classList) return false;
  const map = motionCleanups.get(el);
  const state = map && map.get(cls);
  if (!state) return false;
  if (token !== undefined && state.token !== token) return false;
  if (state.timer && typeof clearTimeout === 'function') clearTimeout(state.timer);
  if (state.onEnd && typeof el.removeEventListener === 'function') {
    el.removeEventListener('animationend', state.onEnd);
    el.removeEventListener('animationcancel', state.onEnd);
  }
  map.delete(cls);
  if (!map.size) motionCleanups.delete(el);
  state.clear();
  return true;
}

function cancelMotionClass(el, cls) {
  if (!el || !el.classList) return;
  if (releaseMotionCleanup(el, cls)) return;
  el.classList.remove(cls);
  if (el.style && typeof el.style.removeProperty === 'function') el.style.removeProperty('--refill-y');
}

function beginMotionCleanup(el, cls) {
  const token = ++motionTokenSeq;
  const state = { token, timer: 0, onEnd: null };
  state.clear = () => {
    el.classList.remove(cls);
    if (el.style && typeof el.style.removeProperty === 'function') el.style.removeProperty('--refill-y');
  };
  let map = motionCleanups.get(el);
  if (!map) { map = new Map(); motionCleanups.set(el, map); }
  map.set(cls, state);
  if (typeof el.addEventListener === 'function') {
    state.onEnd = (event) => {
      if (event && event.target && event.target !== el) return;
      releaseMotionCleanup(el, cls, token);
    };
    el.addEventListener('animationend', state.onEnd);
    el.addEventListener('animationcancel', state.onEnd);
  }
  if (typeof setTimeout === 'function') {
    state.timer = setTimeout(() => releaseMotionCleanup(el, cls, token), MOTION_MS.base);
  }
  return token;
}

function replayMotionClass(el, cls) {
  if (!el || !el.classList) return;
  cancelMotionClass(el, cls);
  if (prefersReducedMotion()) return;
  void el.offsetWidth;
  el.classList.add(cls);
  beginMotionCleanup(el, cls);
}

function stopNumberMotion(key, finish) {
  const motion = numberMotionFrames.get(key);
  if (!motion) return;
  motion.stopped = true;
  if (motion.frame && typeof cancelAnimationFrame === 'function') cancelAnimationFrame(motion.frame);
  numberMotionFrames.delete(key);
  if (finish && typeof motion.apply === 'function') {
    motion.current = motion.end;
    motion.apply(motion.end);
  }
}

function animateNumberValue(key, to, apply, opts) {
  opts = opts || {};
  const prev = numberMotionFrames.get(key);
  if (prev) stopNumberMotion(key);
  const end = Number(to);
  const startFrom = prev ? Number(prev.current) : (opts.from !== undefined ? Number(opts.from) : end);
  if (!Number.isFinite(startFrom) || !Number.isFinite(end) || startFrom === end || prefersReducedMotion()
      || typeof requestAnimationFrame !== 'function' || typeof cancelAnimationFrame !== 'function') {
    apply(end);
    return false;
  }
  const duration = opts.duration != null ? opts.duration : MOTION_MS.stat;
  const motion = { current: startFrom, frame: 0, stopped: false, end, apply };
  numberMotionFrames.set(key, motion);
  const clock = typeof performance !== 'undefined' && typeof performance.now === 'function' ? performance : null;
  let startedAt = clock ? clock.now() : null;
  const finish = () => {
    motion.stopped = true;
    numberMotionFrames.delete(key);
    motion.current = end;
    apply(end);
  };
  apply(startFrom);
  const step = (now) => {
    if (motion.stopped || numberMotionFrames.get(key) !== motion) return;
    if (prefersReducedMotion()) { finish(); return; }
    if (startedAt === null) startedAt = now;
    const t = Math.min(1, Math.max(0, (now - startedAt) / duration));
    if (t >= 1) { finish(); return; }
    motion.current = startFrom + (end - startFrom) * (1 - Math.pow(1 - t, 3));
    apply(motion.current);
    motion.frame = requestAnimationFrame(step);
  };
  motion.frame = requestAnimationFrame(step);
  return true;
}

function resetStorageMotion() {
  stopNumberMotion('storage');
  storageMotionContext = '';
  storageMotionUsed = null;
  storageMotionQuota = null;
  storageMotionHasQuota = false;
}

function updateStorageVisual(used, quota, context) {
  const usedBytes = Number(used);
  const quotaBytes = Number(quota);
  const hasQuota = quotaBytes > 0;
  const sameContext = storageMotionContext === context;
  const prevUsed = sameContext ? storageMotionUsed : null;
  const prevQuota = sameContext ? storageMotionQuota : null;
  const prevHasQuota = sameContext ? storageMotionHasQuota : false;
  storageMotionContext = context;
  storageMotionUsed = usedBytes;
  storageMotionQuota = quotaBytes;
  storageMotionHasQuota = hasQuota;
  const fill = $('storageBarFill');
  const text = $('storageText');
  const formatter = typeof formatBytes === 'function' ? formatBytes : null;
  const apply = (value) => {
    const pct = hasQuota ? Math.max(1, Math.min(100, (value / quotaBytes) * 100)) : 2;
    if (fill) fill.style.width = pct + '%';
    if (text && formatter) {
      const usedText = formatter(Math.round(value));
      text.textContent = hasQuota ? `${usedText} / ${formatter(quotaBytes)}` : usedText;
    }
  };
  if (!fill && !text) return;
  if (sameContext && prevHasQuota === hasQuota && prevUsed === usedBytes && prevQuota === quotaBytes) {
    if (prefersReducedMotion()) { stopNumberMotion('storage'); apply(usedBytes); }
    return;
  }
  if (!hasQuota || !prevHasQuota || prevUsed == null || prevQuota !== quotaBytes
      || !Number.isFinite(usedBytes) || !Number.isFinite(prevUsed) || prefersReducedMotion()) {
    stopNumberMotion('storage');
    apply(usedBytes);
    return;
  }
  if (prevUsed === usedBytes) {
    if (prefersReducedMotion()) { stopNumberMotion('storage'); apply(usedBytes); }
    return;
  }
  animateNumberValue('storage', usedBytes, apply, { from: prevUsed, duration: MOTION_MS.stat });
}

function resetOverviewStatMotion() {
  for (const key of ['users', 'domains', 'messages', 'queue_pending']) stopNumberMotion('overview:' + key, true);
  overviewStatsSnapshot = null;
  overviewStatsContext = '';
}

function resetMotionState() {
  resetOverviewStatMotion();
  resetStorageMotion();
}

function applyOverviewStatMotion(content, stats) {
  const context = `${state.email || ''}|${state.account || ''}`;
  let prev = overviewStatsSnapshot;
  if (overviewStatsContext !== context) {
    for (const key of ['users', 'domains', 'messages', 'queue_pending']) stopNumberMotion('overview:' + key, true);
    overviewStatsContext = context;
    prev = null;
  }
  overviewStatsSnapshot = stats;
  if (!content || typeof content.querySelector !== 'function') {
    for (const key of ['users', 'domains', 'messages', 'queue_pending']) stopNumberMotion('overview:' + key, true);
    return;
  }
  for (const key of ['users', 'domains', 'messages', 'queue_pending']) {
    const el = content.querySelector(`[data-stat="${key}"] .stat-value`);
    if (!el) { stopNumberMotion('overview:' + key, true); continue; }
    const a = prev ? Number(prev[key]) : NaN;
    const b = Number(stats[key]);
    if (!Number.isFinite(a) || !Number.isFinite(b)) { stopNumberMotion('overview:' + key); continue; }
    if (a === b) {
      stopNumberMotion('overview:' + key);
      el.textContent = String(stats[key]);
      continue;
    }
    animateNumberValue('overview:' + key, b, (value) => { el.textContent = String(Math.round(value)); }, { from: a, duration: MOTION_MS.stat });
  }
}

function captureRowTops(list) {
  const tops = new Map();
  if (!list || typeof list.querySelectorAll !== 'function') return tops;
  list.querySelectorAll('.msg-item').forEach((el) => {
    const id = el && el.dataset ? el.dataset.id : '';
    if (!id || typeof el.getBoundingClientRect !== 'function') return;
    const rect = el.getBoundingClientRect();
    if (rect) tops.set(String(id), rect.top);
  });
  return tops;
}

function applyRowRefill(list, oldTops) {
  if (!list || typeof list.querySelectorAll !== 'function') return;
  const reduced = prefersReducedMotion();
  const entries = [];
  list.querySelectorAll('.msg-item').forEach((el) => {
    const id = el && el.dataset ? String(el.dataset.id) : '';
    if (!id || typeof el.getBoundingClientRect !== 'function') return;
    const rect = el.getBoundingClientRect();
    if (rect) entries.push({ el, id, top: rect.top });
  });
  for (const { el, id, top } of entries) {
    cancelMotionClass(el, 'motion-refill');
    if (reduced) continue;
    const oldTop = oldTops ? oldTops.get(id) : undefined;
    const delta = oldTop === undefined ? 0 : oldTop - top;
    if (oldTop !== undefined && Math.abs(delta) < 0.5) continue;
    if (el.style && typeof el.style.setProperty === 'function') el.style.setProperty('--refill-y', delta.toFixed(1) + 'px');
    el.classList.add('motion-refill');
    beginMotionCleanup(el, 'motion-refill');
  }
}

function hydrateIcons(root = document) {
  root.querySelectorAll('[data-icon]').forEach((el) => {
    el.innerHTML = ICONS[el.dataset.icon] || '';
  });
}

async function api(path, opts = {}) {
  const isForm = typeof FormData !== 'undefined' && opts.body instanceof FormData;
  const headers = { 'X-Requested-With': 'XMLHttpRequest', ...(opts.headers || {}) };
  if (opts.body && !isForm && typeof opts.body !== 'string') {
    headers['Content-Type'] = 'application/json';
    opts = { ...opts, body: JSON.stringify(opts.body) };
  } else if (opts.body && !isForm && !headers['Content-Type']) {
    headers['Content-Type'] = 'application/json';
  }
  const res = await fetch(path, { ...opts, headers, credentials: 'same-origin' });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    if (res.status === 401 && path !== '/api/login' && path !== '/api/me') showLogin();
    throw new Error(data.error || `请求失败 (${res.status})`);
  }
  return data;
}

// --- Toasts & Modal dialogs ---
function toast(message, type = 'success', duration = 3400) {
  const el = document.createElement('div');
  el.className = `toast ${type}`;
  el.innerHTML = `<span>${type === 'success' ? '✓' : type === 'error' ? '!' : type === 'warn' ? '⚠' : 'ℹ'}</span><div>${esc(message)}</div>`;
  $('toastContainer').appendChild(el);
  setTimeout(() => {
    if (prefersReducedMotion()) { el.remove(); return; }
    el.classList.add('is-leaving');
    setTimeout(() => el.remove(), MOTION_MS.base);
  }, duration);
}

function announce(message) {
  const el = $('srAnnouncer');
  if (el) el.textContent = String(message || '');
}

function copyTextWithFeedback(btn, value, label = '内容') {
  if (!btn) return Promise.resolve(false);
  const text = value == null ? '' : String(value);
  const labelText = label || '内容';
  const previous = btn.__copyState;
  if (previous && previous.timer) clearTimeout(previous.timer);
  const state = { token: previous ? previous.token + 1 : 1, timer: null };
  btn.__copyState = state;
  const setBase = () => {
    if (btn.isConnected === false) return;
    btn.textContent = '复制';
    btn.classList.remove('copied');
  };
  const fail = (message) => {
    setBase();
    announce(message);
    toast(message, 'error', 5200);
    return false;
  };
  if (!text.trim()) return Promise.resolve(fail('复制失败：没有可复制的内容'));
  const clipboard = typeof navigator !== 'undefined' ? navigator.clipboard : null;
  if (!clipboard || typeof clipboard.writeText !== 'function') {
    return Promise.resolve(fail('复制失败：当前浏览器不支持剪贴板'));
  }
  btn.textContent = '复制中…';
  let request;
  try { request = Promise.resolve(clipboard.writeText(text)); }
  catch (_) { return Promise.resolve(fail('复制失败：无法写入剪贴板，请检查浏览器权限')); }
  return request.then(() => {
    if (btn.__copyState !== state || btn.isConnected === false) return false;
    btn.textContent = '✓ 已复制';
    btn.classList.add('copied');
    announce(`已复制${labelText}`);
    toast(`已复制${labelText}`);
    state.timer = setTimeout(() => {
      if (btn.__copyState !== state) return;
      setBase();
      delete btn.__copyState;
    }, 1500);
    return true;
  }, () => {
    if (btn.__copyState !== state) return false;
    return fail('复制失败：无法写入剪贴板，请检查浏览器权限');
  });
}

function bindCopyButton(btn, getValue, label) {
  if (!btn) return;
  btn.type = 'button';
  btn.textContent = '复制';
  btn.onclick = () => {
    if (btn.disabled) return Promise.resolve(false);
    return copyTextWithFeedback(btn, getValue(), label);
  };
}

function runAsyncAction(btn, opts) {
  opts = opts || {};
  if (!btn) return Promise.resolve(false);
  const previous = btn.__asyncState;
  if (previous && previous.busy) return Promise.resolve(false);
  if (previous && previous.timer) clearTimeout(previous.timer);
  const idleText = opts.idleText != null ? opts.idleText : String(btn.textContent || '');
  const state = { token: previous ? previous.token + 1 : 1, busy: true, timer: null, idleText };
  btn.__asyncState = state;
  const current = () => !opts.isCurrent || opts.isCurrent();
  const restore = () => {
    state.busy = false;
    state.timer = null;
    if (btn.isConnected === false) return;
    btn.disabled = false;
    btn.textContent = idleText;
    btn.classList.remove('is-busy', 'is-complete');
    btn.removeAttribute('aria-busy');
  };
  btn.disabled = true;
  btn.textContent = opts.pendingText || '处理中…';
  btn.setAttribute('aria-busy', 'true');
  btn.classList.add('is-busy');
  const failAction = (err) => {
    restore();
    if (current()) {
      const message = opts.errorMessage ? opts.errorMessage(err) : (err && err.message ? err.message : '操作失败');
      if (!opts.silentError) {
        toast(message, 'error', opts.errorDuration || 5200);
        announce(message);
      }
      if (opts.onError) opts.onError(err);
    }
    return undefined;
  };
  let task;
  try { task = Promise.resolve(opts.action()); }
  catch (err) { return Promise.resolve(failAction(err)); }
  return task.then((result) => {
    if (!current()) { restore(); return result; }
    if (opts.onSuccess) opts.onSuccess(result);
    const message = typeof opts.successMessage === 'function' ? opts.successMessage(result) : opts.successMessage;
    const announcement = typeof opts.successAnnouncement === 'function' ? opts.successAnnouncement(result) : opts.successAnnouncement;
    if (message) toast(message);
    if (announcement || message) announce(announcement || message);
    btn.classList.remove('is-busy');
    btn.classList.add('is-complete');
    btn.removeAttribute('aria-busy');
    btn.textContent = opts.successText || '✓ 已完成';
    const delay = opts.successDuration != null ? opts.successDuration : 1500;
    const finish = () => {
      if (btn.__asyncState !== state) return;
      restore();
      if (opts.afterSuccess && current()) opts.afterSuccess(result);
    };
    if (delay > 0) state.timer = setTimeout(finish, delay); else finish();
    return result;
  }, failAction);
}

let dialogResolve = null;
function openDialog({ title, text = '', fields = [], okText = '确定', cancelText = '取消', danger = false }) {
  $('dialogTitle').textContent = title;
  $('dialogText').textContent = text;
  $('dialogText').classList.toggle('hidden', !text);
  $('dialogFields').innerHTML = fields.map((f, i) => {
    if (f.type === 'select') {
      return `<label>${esc(f.label)}<select id="dlgField${i}">${(f.options || []).map((o) => `<option value="${esc(o.value)}" ${o.value === f.value ? 'selected' : ''}>${esc(o.label)}</option>`).join('')}</select></label>`;
    }
    if (f.type === 'checkbox') {
      return `<label class="check-label"><input type="checkbox" id="dlgField${i}" ${f.value ? 'checked' : ''}> ${esc(f.label)}</label>`;
    }
    const tp = f.type || 'text';
    const val = f.value ?? '';
    return `<label>${esc(f.label)}<input type="${tp}" id="dlgField${i}" value="${esc(val)}" placeholder="${esc(f.placeholder || '')}"></label>`;
  }).join('');
  const okBtn = $('dialogOkBtn');
  okBtn.textContent = okText;
  okBtn.className = 'btn ' + (danger ? 'danger' : 'primary');
  $('dialogCancelBtn').textContent = cancelText;
  $('dialogModal').classList.remove('hidden');
  setTimeout(() => {
    const first = $('dialogFields').querySelector('input,select');
    if (first) first.focus();
  }, 30);
  return new Promise((resolve) => { dialogResolve = resolve; });
}

function closeDialog(result) {
  if (!dialogResolve) return;
  const fn = dialogResolve;
  dialogResolve = null;
  $('dialogModal').classList.add('hidden');
  fn(result);
}

async function confirmBox(title, text, okText = '确定', danger = true) {
  const r = await openDialog({ title, text, okText, danger });
  return !!r;
}

async function formDialog(opts) {
  const r = await openDialog(opts);
  if (!r) return null;
  const values = (opts.fields || []).map((f, i) => {
    const el = $(`dlgField${i}`);
    if (f.type === 'checkbox') return !!(el && el.checked);
    return el ? el.value : '';
  });
  return values;
}

$('dialogOkBtn').onclick = () => closeDialog(true);
$('dialogCancelBtn').onclick = () => closeDialog(false);
$('dialogModal').addEventListener('click', (e) => { if (e.target === $('dialogModal')) closeDialog(false); });

// --- Theme & helpers ---
function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  const toggle = $('themeToggleBtn');
  toggle.innerHTML = theme === 'dark' ? ICONS.sun : ICONS.moon;
  toggle.setAttribute('aria-label', theme === 'dark' ? '切换到浅色主题' : '切换到深色主题');
}
function toggleTheme() {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  localStorage.setItem('mailgo_theme', next);
  applyTheme(next);
}
applyTheme(localStorage.getItem('mailgo_theme') || (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'));
$('themeToggleBtn').onclick = () => {
  if (isAccountMenuOpen()) closeAccountMenu(false);
  toggleTheme();
};

const AVATAR_COLORS = ['#4f46e5', '#2563eb', '#0369a1', '#7c3aed', '#4338ca', '#075985', '#7e22ce', '#1d4ed8'];
function avatarColor(str) {
  let h = 0;
  for (const ch of String(str || '')) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return AVATAR_COLORS[h % AVATAR_COLORS.length];
}
function initialsFromEmail(raw) {
  const s = String(raw || '?').replace(/^"|"$/g, '');
  const match = s.match(/^([^<]*?)\s*</);
  const name = (match ? match[1].trim() : s.split('@')[0]) || '?';
  return (name[0] || '?').toUpperCase();
}
function decodeRfc2047(raw) {
  const text = String(raw || '');
  const wordRe = /=\?([^?\s]+)\?([bBqQ])\?([^?]*)\?=/g;
  const decodeWord = (match) => {
    const charset = String(match[1]).toLowerCase().replace(/\*.*$/, '');
    const encoding = String(match[2]).toUpperCase();
    const payload = String(match[3]);
    const label = ({
      'utf-8': 'utf-8',
      'utf8': 'utf-8',
      'us-ascii': 'utf-8',
      'ascii': 'utf-8',
      'iso-8859-1': 'iso-8859-1',
      'latin1': 'iso-8859-1',
      'latin-1': 'iso-8859-1',
      'gb2312': 'gbk',
      'gbk': 'gbk',
      'gb18030': 'gb18030',
      'big5': 'big5',
      'big5-hkscs': 'big5',
    })[charset];
    if (!label || typeof TextDecoder !== 'function') return null;
    try {
      let bytes;
      if (encoding === 'B') {
        const binary = atob(payload.replace(/\s+/g, ''));
        bytes = [];
        for (let i = 0; i < binary.length; i++) bytes.push(binary.charCodeAt(i));
      } else {
        bytes = [];
        for (let i = 0; i < payload.length; i++) {
          const ch = payload[i];
          if (ch === '_') bytes.push(0x20);
          else if (ch === '=' && /^[0-9a-fA-F]{2}$/.test(payload.slice(i + 1, i + 3))) {
            bytes.push(parseInt(payload.slice(i + 1, i + 3), 16));
            i += 2;
          } else {
            bytes.push(ch.charCodeAt(0) & 0xff);
          }
        }
      }
      return new TextDecoder(label, { fatal: true }).decode(new Uint8Array(bytes));
    } catch (_) {
      return null;
    }
  };
  const tokens = [];
  let last = 0;
  let match;
  while ((match = wordRe.exec(text))) {
    tokens.push({ type: 'text', value: text.slice(last, match.index) });
    tokens.push({ type: 'word', raw: match[0], decoded: decodeWord(match) });
    last = match.index + match[0].length;
  }
  if (!tokens.some((token) => token.type === 'word')) return text;
  tokens.push({ type: 'text', value: text.slice(last) });
  let out = '';
  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i];
    if (token.type === 'word') {
      out += token.decoded !== null ? token.decoded : token.raw;
    } else if (token.value) {
      const prev = tokens[i - 1];
      const next = tokens[i + 1];
      const betweenDecoded = prev && prev.type === 'word' && prev.decoded !== null
        && next && next.type === 'word' && next.decoded !== null;
      out += /^\s+$/.test(token.value) && betweenDecoded ? '' : token.value;
    }
  }
  return out;
}
function messageSenderLabel(raw) {
  const text = String(raw || '').trim();
  if (!text) return '未知发件人';
  const match = text.match(/^(.*)<([^<>]*)>\s*$/);
  if (match) {
    let name = match[1].trim();
    if (name.length >= 2 && name[0] === '"' && name[name.length - 1] === '"') {
      name = name.slice(1, -1).replace(/\\(.)/g, '$1');
    }
    name = decodeRfc2047(name).trim();
    if (name) return name;
    const address = match[2].trim();
    return address || '未知发件人';
  }
  const decoded = decodeRfc2047(text).trim();
  return decoded || '未知发件人';
}
function messagePreviewSnippet(raw) {
  const text = String(raw || '').replace(/\s+/g, ' ').trim();
  if (!text) return '';
  const chars = Array.from(text);
  const closers = new Set(['"', "'", '”', '’', '」', '』', '》', '）', ')', '】', ']']);
  const abbrev = /^(?:dr|mr|mrs|ms|prof|sr|jr|st|vs|etc|inc|ltd|co|no|fig|vol|dept|approx|ave|blvd|rd)$/i;
  let end = chars.length;
  for (let i = 0; i < chars.length; i++) {
    const ch = chars[i];
    const next = chars[i + 1];
    const sentenceEnd = ch === '。' || ch === '！' || ch === '？' || ch === '!' || ch === '?'
      || (ch === '.' && (next === undefined || next === ' ' || closers.has(next)));
    if (!sentenceEnd) continue;
    if (ch === '.') {
      const before = chars.slice(0, i).join('').trimEnd();
      const token = (before.match(/([A-Za-z0-9.]+)$/) || [''])[0];
      if (token
        && ((token.length === 1 && /[A-Za-z]/.test(token))
          || /^\d{1,3}$/.test(token)
          || abbrev.test(token)
          || /^(?:[A-Za-z]\.)+[A-Za-z]$/.test(token))) {
        continue;
      }
    }
    end = i + 1;
    while (end < chars.length && closers.has(chars[end])) end++;
    break;
  }
  let out = chars.slice(0, end).join('').trim();
  const max = 80;
  if (Array.from(out).length > max) {
    out = Array.from(out).slice(0, max).join('').replace(/…$/, '') + '…';
  }
  return out;
}
function formatBytes(n) {
  n = Number(n || 0);
  if (n < 1024) return n + ' B';
  if (n < 1048576) return (n / 1024).toFixed(1) + ' KB';
  if (n < 1073741824) return (n / 1048576).toFixed(1) + ' MB';
  return (n / 1073741824).toFixed(2) + ' GB';
}
function formatDateShort(iso) {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return '';
  const now = new Date();
  if (d.toDateString() === now.toDateString()) return d.toTimeString().slice(0, 5);
  const sameYear = d.getFullYear() === now.getFullYear();
  return sameYear ? `${d.getMonth() + 1}月${d.getDate()}日` : `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`;
}
function formatDateFull(iso) {
  const d = new Date(iso);
  return isNaN(d.getTime()) ? '' : d.toLocaleString('zh-CN', { hour12: false });
}
function formatDateYMD(iso) {
  const d = new Date(iso);
  return isNaN(d.getTime()) ? '' : `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
}
function hasFlag(flags, target) {
  return (flags || []).some((f) => String(f).toLowerCase() === target.toLowerCase());
}
function folderLabel(f) {
  return ({ INBOX: '收件箱', Sent: '已发送', Drafts: '草稿箱', Trash: '已删除' })[f] || f;
}
function folderIcon(f) {
  if (f === 'INBOX') return 'inbox';
  if (f === 'Sent') return 'send';
  if (f === 'Drafts') return 'file';
  if (f === 'Trash') return 'trash';
  return 'folder';
}

// --- Safe HTML rendering ---
function sanitizeCSS(css, allowRemote = false) {
  let out = String(css || '');
  out = out.replace(/<\/style/gi, '<\\/style');
  out = out.replace(/@import[^;]+;?/gi, '');
  out = out.replace(/expression\s*\([^)]*\)/gi, '');
  out = out.replace(/javascript\s*:/gi, '');
  out = out.replace(/-moz-binding\s*:[^;]+;?/gi, '');
  out = out.replace(/behavior\s*:[^;]+;?/gi, '');
  if (!allowRemote) out = out.replace(/url\s*\([^)]*\)/gi, 'none');
  else out = out.replace(/url\s*\(\s*['"]?\s*javascript:[^)]*\)/gi, 'none');
  return out;
}

function plainTextToEmailHTML(text) {
  return `<div style="white-space:pre-wrap;word-break:break-word;font:14.5px/1.7 -apple-system,BlinkMacSystemFont,'Segoe UI','Microsoft YaHei',sans-serif;color:#1e293b">${esc(text || '')}</div>`;
}

function analyzeEmailHTML(html, needText) {
  if (!html || !html.trim()) return { text: '', hasVisible: false, hasRemote: false };
  const doc = new DOMParser().parseFromString(html, 'text/html');
  const hasVisible = !!doc.body.querySelector('img,table,hr,svg,video,canvas');
  const hasRemote = [...doc.querySelectorAll('img[src]')].some((el) => /^https?:\/\//i.test(el.getAttribute('src') || ''));
  doc.querySelectorAll('script,style,noscript').forEach((el) => el.remove());
  const text = needText ? (doc.body.textContent || '').replace(/\n{3,}/g, '\n\n').trim() : '';
  const visible = hasVisible || (doc.body.textContent || '').trim().length > 0;
  return { text, hasVisible: visible, hasRemote };
}

function safeEmailHTML(html, allowRemote = false) {
  const doc = new DOMParser().parseFromString(html || '', 'text/html');
  doc.querySelectorAll('script, iframe, frame, object, embed, form, input, button, textarea, select, option, meta, link, base, audio, video').forEach((el) => el.remove());
  const styleText = [...doc.querySelectorAll('style')].map((el) => sanitizeCSS(el.textContent, allowRemote)).filter((s) => s.trim()).join('\n');
  doc.querySelectorAll('style').forEach((el) => {
    el.remove();
  });
  doc.body.querySelectorAll('*').forEach((el) => {
    for (const attr of [...el.attributes]) {
      const name = attr.name.toLowerCase();
      const value = attr.value.trim();
      if (name.startsWith('on') || ['srcdoc', 'formaction', 'action', 'method', 'target', 'ping'].includes(name)) {
        el.removeAttribute(attr.name);
      }
      if (name === 'style') {
        const kept = sanitizeCSS(value, allowRemote).trim();
        if (kept) el.setAttribute('style', kept); else el.removeAttribute('style');
      }
      if (name === 'href' || name === 'xlink:href') {
        if (!/^(https?:|mailto:)/i.test(value)) el.removeAttribute(attr.name);
      }
      if (name === 'src' && !/^data:image\/(png|jpe?g|gif|webp);base64,/i.test(value)) {
        if (allowRemote && /^https?:\/\//i.test(value)) continue;
        el.removeAttribute(attr.name);
      }
      if (name === 'srcset' || name === 'background') el.removeAttribute(attr.name);
    }
    if (el.tagName === 'A' && el.getAttribute('href')) {
      el.setAttribute('target', '_blank');
      el.setAttribute('rel', 'noopener noreferrer nofollow');
    }
    if (el.tagName === 'IMG' && !el.getAttribute('src')) {
      el.style.maxWidth = '120px';
    }
  });
  const cspImg = allowRemote ? 'img-src https: http: data:;' : 'img-src data:;';
  const csp = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; ${cspImg} style-src 'unsafe-inline'; font-src data:; form-action 'none'">`;
  const baseStyle = `<style>
    html{background:#fff}body{margin:0;padding:4px 2px;color:#1e293b;background:#fff;font:14.5px/1.7 -apple-system,BlinkMacSystemFont,"Segoe UI","Microsoft YaHei",sans-serif;word-break:break-word;overflow-wrap:anywhere}
    img{max-width:100%!important;height:auto}a{color:#4f46e5;text-decoration:underline}
    blockquote{border-left:3px solid #c7d2fe;margin:10px 0;padding:4px 12px;color:#475569}
    table{max-width:100%;border-collapse:collapse}pre{white-space:pre-wrap}hr{border:0;border-top:1px solid #e2e8f0}
  </style>`;
  return `<!doctype html><html><head><meta charset="utf-8">${csp}${baseStyle}${styleText ? `<style>${styleText}</style>` : ''}</head><body>${doc.body.innerHTML}</body></html>`;
}

function extractTextFromHTML(html) {
  const doc = new DOMParser().parseFromString(html || '', 'text/html');
  doc.querySelectorAll('script,style').forEach((el) => el.remove());
  return (doc.body.textContent || '').replace(/\n{3,}/g, '\n\n').trim();
}

function hasRemoteImages(html) {
  const doc = new DOMParser().parseFromString(html || '', 'text/html');
  return [...doc.querySelectorAll('img[src]')].some((el) => /^https?:\/\//i.test(el.getAttribute('src') || ''));
}

function renderBodyView() {
  const frame = $('dHtml');
  const html = state.htmlBody || plainTextToEmailHTML(state.plainBody || '(无正文内容)');
  frame.srcdoc = safeEmailHTML(html, state.remoteImages);
  $('dHtml').classList.remove('hidden');
  $('dBody').classList.add('hidden');
  const hints = [];
  if (state.bodyTruncated) hints.push('邮件正文超过大小上限，已截断显示');
  const remote = typeof state.hasRemoteImages === 'boolean' ? state.hasRemoteImages : hasRemoteImages(html);
  $('loadRemoteImagesBtn').classList.toggle('hidden', !remote || state.remoteImages);
  if (remote && !state.remoteImages) {
    hints.push('为保护隐私，已拦截远程图片');
  }
  $('bodyViewModeHint').textContent = hints.join(' · ');
}

// --- Auth ---
function showLogin() {
  if (messageListRequest) { messageListRequest.abort(); messageListRequest = null; }
  resetMotionState();
  cancelMotionClass($('msgDetail'), 'motion-enter');
  cancelMotionClass($('emptyRead'), 'motion-enter');
  cancelMotionClass($('mailView'), 'motion-enter');
  cancelMotionClass($('adminView'), 'motion-enter');
  clearTimeout(searchTimer);
  searchTimer = null;
  clearSelection(false);
  state.email = '';
  state.account = '';
  state.canSwitch = false;
  state.isAdmin = false;
  state.folders = [];
  state.messages = [];
  state.total = 0;
  state.filter = 'all';
  state.query = '';
  state.offset = 0;
  state.stats = {};
  state.warnings = [];
  state.selectedId = null;
  state.selectedIds.clear();
  state.currentMsg = null;
  state.mode = 'mail';
  state.quickView = '';
  folderNavHTML = '';
  messageListHTML = '';
  mailboxList = [];
  mailboxSwitching = false;
  mailboxSwitchSeq++;
  state.listStale = false;
  closeAccountMenu();
  closeContextMenu(false);
  closeCurrentDetail();
  closeMobileSidebar();
  clearSelection(false);
  renderBatchBar();
  resetSearchInput();
  syncFilterControl();
  if ($('msgList')) $('msgList').innerHTML = '';
  if ($('listRangeText')) $('listRangeText').textContent = '0 封邮件';
  if ($('listNotice')) $('listNotice').classList.add('hidden');
  if ($('folderNav')) $('folderNav').innerHTML = '';
  $('appView').classList.add('hidden');
  $('loginView').classList.remove('hidden');
  switchLoginTab('login');
  loadRegisterOptions();
}

function showApp() {
  $('loginView').classList.add('hidden');
  $('appView').classList.remove('hidden');
  $('adminNavWrap').classList.toggle('hidden', !state.isAdmin);
  setupAccountMenu();
  showMailMode();
  loadFolders().catch((err) => {
    if (state.email) toast('加载邮箱文件夹失败：' + err.message, 'error');
  });
}

async function loadVersion() {
  try {
    const data = await api('/api/version');
    const raw = data && data.version ? String(data.version).trim() : '';
    const text = !raw ? '' : (raw.startsWith('v') || !/^\d/.test(raw) ? raw : 'v' + raw);
    if ($('loginVersion')) $('loginVersion').textContent = text;
    if ($('appVersion')) $('appVersion').textContent = text;
  } catch (_) {}
}

async function refreshMe(knownMe) {
  const me = knownMe || await api('/api/me');
  state.email = me.email;
  state.account = me.account || me.email;
  state.canSwitch = !!me.can_switch;
  state.isAdmin = me.is_admin;
  const quota = Number(me.quota_bytes || 0);
  const used = Number(me.used_bytes || 0);
  const account = state.account || state.email;
  const viewingOther = !!account && state.email !== account;
  updateStorageVisual(used, quota, `${state.email || ''}|${account || ''}`);
  $('storageLabel').textContent = viewingOther ? '代管邮箱空间' : '邮箱空间';
  $('storageLabel').title = viewingOther ? `${state.email} 的邮箱空间` : `${state.email || account} 的邮箱空间`;
  $('storageText').title = `${state.email}：已用 ${formatBytes(used)}${quota > 0 ? ' / 配额 ' + formatBytes(quota) : ''}`;
  return me;
}

function switchLoginTab(tab) {
  const isLogin = tab === 'login';
  $('loginTabBtn').classList.toggle('active', isLogin);
  $('registerTabBtn').classList.toggle('active', !isLogin);
  $('loginForm').classList.toggle('hidden', !isLogin);
  $('registerForm').classList.toggle('hidden', isLogin);
  $('loginForm').inert = !isLogin;
  $('registerForm').inert = isLogin;
  $('loginForm').setAttribute('aria-hidden', String(!isLogin));
  $('registerForm').setAttribute('aria-hidden', String(isLogin));
  $('loginTitle').textContent = isLogin ? '欢迎回来' : '注册新邮箱';
  $('loginSubtitle').textContent = isLogin ? '登录你的 MailGO 邮箱账户' : '使用管理员已开放的域名注册邮箱';
  $('loginErr').textContent = '';
  $('registerErr').textContent = '';
}

$('loginTabBtn').onclick = () => switchLoginTab('login');
$('registerTabBtn').onclick = () => switchLoginTab('register');

async function loadRegisterOptions() {
  const hint = $('registerHint');
  const inviteWrap = $('registerInviteWrap');
  try {
    const o = await api('/api/registration/options');
    $('registerTabBtn').disabled = false;
    const domains = (o.domains || []).map((d) => typeof d === 'string' ? { name: d, registration_enabled: true } : d).filter((d) => d && d.name);
    const select = $('registerDomainSelect');
    const previousSelect = select ? select.value : '';
    const available = domains.filter((d) => d.registration_enabled !== false);
    const preferred = available.some((d) => d.name === previousSelect) ? previousSelect : '';
    const selectedName = preferred || (available[0] ? available[0].name : '');
    if (select) {
      select.innerHTML = domains.map((d) => `<option value="${esc(d.name)}" ${d.name === selectedName ? 'selected' : ''} ${d.registration_enabled === false ? 'disabled' : ''}>${esc(d.name)}${d.registration_enabled === false ? '（未开放注册）' : ''}</option>`).join('') || '<option value="">暂无已配置的邮箱域名</option>';
    }
    hint.textContent = (o.approval_required ? '注册后需管理员审核' : '注册后可直接登录')
      + (o.invite_required ? ' · 需要邀请码' : '')
      + (!o.enabled ? ' · 所选域名提交时会校验是否开放注册' : '');
    inviteWrap.classList.toggle('hidden', !o.invite_required);
    $('registerInvite').required = !!o.invite_required;
  } catch (_) {
    hint.textContent = '';
  }
}

$('registerForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('registerErr').textContent = '';
  const local = $('registerLocal').value.trim().toLowerCase();
  const picked = $('registerDomainSelect').value;
  if (!/^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$/.test(local) || local.includes('..')) {
    $('registerErr').textContent = '邮箱名称需为 3-32 位小写字母、数字或 . _ -，且以字母或数字开头结尾';
    return;
  }
  if (!picked) { $('registerErr').textContent = '请选择要注册的域名'; return; }
  const email = local + '@' + picked;
  const pass = $('registerPass').value;
  if (pass.length < 8) { $('registerErr').textContent = '密码长度至少 8 位'; return; }
  if (pass !== $('registerPass2').value) { $('registerErr').textContent = '两次输入的密码不一致'; return; }
  const btn = $('registerBtn');
  btn.disabled = true;
  btn.textContent = '正在注册…';
  try {
    const data = await api('/api/register', {
      method: 'POST',
      body: { email, 'password': pass, invite_code: $('registerInvite').value.trim() },
    });
    $('registerPass').value = '';
    $('registerPass2').value = '';
    if (data.logged_in) {
      Object.assign(state, { email: data.email, isAdmin: false, folder: 'INBOX', quickView: '', filter: 'all', query: '', offset: 0, selectedId: null });
      resetSearchInput();
      await refreshMe();
      showApp();
      toast('注册成功，已自动登录');
      loadMessages();
    } else {
      toast(data.message || '注册成功，请等待管理员审核', 'success', 5200);
      switchLoginTab('login');
      $('loginEmail').value = email;
    }
  } catch (err) {
    $('registerErr').textContent = err.message;
  } finally {
    btn.disabled = false;
    btn.textContent = '注册邮箱';
  }
});

let mailboxList = [];
let accountMenuOpen = false;
let mailboxSwitching = false;
let mailboxSwitchSeq = 0;

function canSwitchMailboxes() {
  return !!(state.canSwitch && state.isAdmin);
}

function loginAccount() {
  return state.account || state.email || '';
}

function isViewingOtherMailbox() {
  const account = loginAccount();
  return !!(state.email && account && state.email !== account);
}

function isAccountMenuOpen() {
  return accountMenuOpen && !$('accountMenu').classList.contains('hidden');
}

function closeAccountMenu(returnFocus = false) {
  const focusInside = $('accountMenu').contains(document.activeElement);
  accountMenuOpen = false;
  $('accountMenu').classList.add('hidden');
  $('accountMenuBtn').setAttribute('aria-expanded', 'false');
  if (returnFocus || focusInside) focusAccountEntry();
}

function focusAccountEntry() {
  const sidebarOpen = $('sidebar').classList.contains('open');
  const visibleSidebar = window.innerWidth > 860 || sidebarOpen;
  let target = visibleSidebar ? $('accountMenuBtn') : (state.mode === 'admin' ? $('mobileAdminMenuBtn') : $('openSidebarBtn'));
  if (!target || target.disabled || target.classList.contains('hidden')) target = $('accountMenuBtn');
  if (target) target.focus();
}

function fitAccountMenu() {
  const menu = $('accountMenu');
  if (!menu || menu.classList.contains('hidden')) return;
  const btn = $('accountMenuBtn');
  const sidebar = $('sidebar');
  if (!btn || !sidebar || typeof btn.getBoundingClientRect !== 'function' || typeof sidebar.getBoundingClientRect !== 'function') return;
  const topLimit = Math.max(8, sidebar.getBoundingClientRect().top + 8);
  const bottom = btn.getBoundingClientRect().top - 6;
  const available = Math.max(0, Math.floor(bottom - topLimit));
  const vh = window.innerHeight || 0;
  const cap = vh <= 540 ? 250 : vh <= 700 ? Math.min(300, Math.floor(vh * 0.52)) : Math.min(360, Math.floor(vh * 0.6));
  menu.style.maxHeight = Math.max(0, Math.min(cap, available)) + 'px';
}

function updateAccountTrigger() {
  const account = loginAccount();
  const viewingOther = isViewingOtherMailbox();
  const viewed = state.email || account;
  $('currentUser').textContent = viewed;
  $('currentUser').title = viewingOther ? `当前查看：${viewed}（代管中）` : `登录账号：${account}`;
  $('userAvatar').textContent = initialsFromEmail(viewed);
  $('userAvatar').style.background = avatarColor(viewed);
  $('accountIdentityHint').textContent = viewingOther ? `代管中 · 登录账号 ${account}` : '';
  $('accountMenuBtn').title = viewingOther ? `账户菜单（当前代管 ${viewed}）` : '账户菜单';
  $('accountMenuCurrent').textContent = viewed;
  $('accountMenuLogin').textContent = account;
  $('accountMenuBadge').classList.toggle('hidden', !viewingOther);
  $('changePassAccount').textContent = account;
  $('logoutAccount').textContent = account;
  $('changePassBtn').title = `修改登录账号 ${account} 的密码`;
  $('logoutBtn').title = `退出登录账号 ${account}`;
  const back = $('backToMyMailboxBtn');
  const canReturn = viewingOther && canSwitchMailboxes();
  back.classList.toggle('hidden', !canReturn);
  if (canReturn) {
    back.title = `返回我的邮箱（${account}）`;
    $('backToMyMailboxText').textContent = `返回我的邮箱（${account}）`;
  }
}

function renderAccountMenu() {
  const allowSwitch = canSwitchMailboxes();
  const viewingOther = isViewingOtherMailbox();
  const switching = mailboxSwitching;
  const list = allowSwitch ? mailboxList : [];
  const showSwitch = allowSwitch && (list.length > 1 || (viewingOther && list.length > 0));
  $('backToMyMailboxBtn').disabled = switching;
  $('accountMailboxSection').classList.toggle('hidden', !showSwitch);
  const listEl = $('accountMailboxList');
  if (!showSwitch) {
    listEl.innerHTML = '';
    return;
  }
  listEl.innerHTML = list.map((em, i) => {
    const current = em === state.email;
    const own = em === loginAccount();
    return `<button type="button" role="menuitemradio" aria-checked="${current}" class="account-menu-item account-mailbox-option ${current ? 'selected' : ''}" data-mailbox-idx="${i}" title="${esc(em)}"${switching ? ' disabled' : ''}>
      <span class="mailbox-opt-avatar" style="background:${avatarColor(em)}">${esc(initialsFromEmail(em))}</span>
      <span class="mailbox-opt-text"><span class="mailbox-opt-email">${esc(em)}</span>${own ? '<span class="mailbox-own-tag">我的</span>' : ''}</span>
      <span class="mailbox-check ${current ? '' : 'placeholder'}" aria-hidden="true">✓</span>
    </button>`;
  }).join('');
  listEl.querySelectorAll('[data-mailbox-idx]').forEach((btn) => {
    btn.onclick = () => {
      const target = mailboxList[Number(btn.dataset.mailboxIdx)];
      closeAccountMenu(false);
      switchToMailbox(target);
      focusAccountEntry();
    };
  });
}

function openAccountMenu(focusSelected = true) {
  updateAccountTrigger();
  renderAccountMenu();
  accountMenuOpen = true;
  $('accountMenu').classList.remove('hidden');
  $('accountMenuBtn').setAttribute('aria-expanded', 'true');
  fitAccountMenu();
  if (focusSelected) {
    const selected = $('accountMailboxList').querySelector('.account-mailbox-option[aria-checked="true"]:not(:disabled)')
      || $('accountMenu').querySelector('.account-menu-item:not(.hidden):not(:disabled)');
    if (selected) selected.focus();
  }
}

function handleAccountMenuTriggerKeydown(e) {
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    openAccountMenu(true);
  } else if (e.key === 'Escape' && isAccountMenuOpen()) {
    e.preventDefault();
    closeAccountMenu(true);
  }
}

function handleAccountMenuKeydown(e) {
  const items = [...$('accountMenu').querySelectorAll('.account-menu-item:not(.hidden):not(:disabled)')];
  if (e.key === 'Escape') {
    e.preventDefault();
    e.stopPropagation();
    closeAccountMenu(true);
    return;
  }
  if (!items.length) return;
  const idx = items.indexOf(document.activeElement);
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const next = e.key === 'ArrowDown'
      ? (idx < 0 ? 0 : (idx + 1) % items.length)
      : (idx < 0 ? items.length - 1 : (idx - 1 + items.length) % items.length);
    items[next].focus();
  } else if (e.key === 'Home' || e.key === 'End') {
    e.preventDefault();
    items[e.key === 'Home' ? 0 : items.length - 1].focus();
  } else if (e.key === 'Tab') {
    closeAccountMenu(false);
  }
}

function handleAccountDocumentPointerDown(e) {
  if (isAccountMenuOpen() && !$('accountMenuWrap').contains(e.target)) closeAccountMenu(false);
}

function setupAccountMenu() {
  closeAccountMenu(false);
  updateAccountTrigger();
  renderAccountMenu();
  if (!canSwitchMailboxes()) {
    mailboxList = [];
    renderAccountMenu();
    return;
  }
  return api('/api/mailboxes').then((data) => {
    const list = [...(data.mailboxes || [])];
    if (state.email && !list.includes(state.email)) list.unshift(state.email);
    mailboxList = list;
    updateAccountTrigger();
    renderAccountMenu();
  }).catch(() => {
    mailboxList = state.email ? [state.email] : [];
    updateAccountTrigger();
    renderAccountMenu();
  });
}

$('accountMenuBtn').onclick = () => {
  if (isAccountMenuOpen()) closeAccountMenu(false);
  else openAccountMenu(true);
};
$('accountMenuBtn').onkeydown = handleAccountMenuTriggerKeydown;
$('accountMenu').onkeydown = handleAccountMenuKeydown;
document.addEventListener('pointerdown', handleAccountDocumentPointerDown);

async function switchToMailbox(target) {
  if (!canSwitchMailboxes() || !target || target === state.email || mailboxSwitching) return;
  closeAccountMenu(false);
  closeMobileSidebar();
  mailboxSwitching = true;
  const switchSeq = ++mailboxSwitchSeq;
  const session = loginAccount();
  const isCurrent = () => switchSeq === mailboxSwitchSeq && mailboxSwitching && loginAccount() === session;
  clearTimeout(searchTimer);
  try {
    await api('/api/switch-mailbox', { method: 'POST', body: { email: target } });
    if (!isCurrent() || !state.email) return;
    if (messageListRequest) { messageListRequest.abort(); messageListRequest = null; }
    clearSelection(false);
    state.selectedIds.clear();
    state.messages = [];
    messageListHTML = '';
    closeCurrentDetail();
    renderMessageList();
    Object.assign(state, { folder: 'INBOX', quickView: '', filter: 'all', query: '', offset: 0, selectedId: null, currentMsg: null });
    resetSearchInput();
    syncFilterControl();
    await refreshMe();
    if (!isCurrent()) return;
    showApp();
    await loadFolders();
    if (!isCurrent()) return;
    await loadMessages(true);
    if (!isCurrent()) return;
    toast('已切换到 ' + target);
  } catch (err) {
    if (!isCurrent()) return;
    toast(err.message, 'error');
    renderFolderNav();
    loadMessages(true).catch(() => {});
  } finally {
    if (switchSeq === mailboxSwitchSeq) {
      mailboxSwitching = false;
      updateAccountTrigger();
      renderAccountMenu();
    }
  }
}

$('backToMyMailboxBtn').onclick = () => {
  if (!canSwitchMailboxes() || mailboxSwitching) return;
  closeAccountMenu(false);
  switchToMailbox(loginAccount());
  focusAccountEntry();
};
$('mailWorkspaceBtn').onclick = () => { showMailMode(); closeMobileSidebar(); };
$('adminBackToMailBtn').onclick = () => showMailMode();

function stepMessage(delta) {
  if (!state.messages.length) return;
  const idx = state.messages.findIndex((m) => m.id === state.selectedId);
  const base = idx === -1 ? (delta > 0 ? -1 : 0) : idx;
  const next = Math.max(0, Math.min(state.messages.length - 1, base + delta));
  if (state.messages[next]) openMessage(state.messages[next].id);
}
$('prevMsgBtn').onclick = () => stepMessage(-1);
$('nextMsgBtn').onclick = () => stepMessage(1);

$('loginForm').addEventListener('submit', async (e) => {
  e.preventDefault();
  $('loginErr').textContent = '';
  const btn = $('loginBtn');
  btn.disabled = true;
  btn.textContent = '正在登录…';
  try {
    const me = await api('/api/login', { method: 'POST', body: { email: $('loginEmail').value.trim(), 'password': $('loginPass').value } });
    Object.assign(state, { email: me.email, isAdmin: me.is_admin, folder: 'INBOX', quickView: '', filter: 'all', query: '', offset: 0, selectedId: null });
    resetSearchInput();
    $('loginPass').value = '';
    await refreshMe();
    showApp();
    loadMessages();
  } catch (err) {
    $('loginErr').textContent = err.message;
  } finally {
    btn.disabled = false;
    btn.textContent = '登录邮箱';
  }
});

$('toggleLoginPass').onclick = () => {
  setLoginPassVisible($('loginPass').type === 'password');
};
function setLoginPassVisible(visible) {
  $('loginPass').type = visible ? 'text' : 'password';
  const btn = $('toggleLoginPass');
  if (!btn) return;
  const label = visible ? '隐藏密码' : '显示密码';
  btn.setAttribute('aria-label', label);
  btn.setAttribute('aria-pressed', String(!!visible));
  btn.title = label;
}

async function handleLogout() {
  mailboxSwitchSeq++;
  mailboxSwitching = false;
  closeAccountMenu(false);
  try { await api('/api/logout', { method: 'POST' }); } catch (_) {}
  showLogin();
}

async function handleChangePassword() {
  closeAccountMenu(false);
  const account = loginAccount();
  const vals = await formDialog({
    title: '修改登录密码',
    text: `修改登录账号 ${account} 的密码。修改后请使用新密码重新登录其他邮件客户端（IMAP / SMTP）。新密码至少 8 位。`,
    okText: '保存密码',
    fields: [
      { label: '当前密码', type: 'password', placeholder: '输入当前密码' },
      { label: '新密码', type: 'password', placeholder: '至少 8 位' },
      { label: '确认新密码', type: 'password', placeholder: '再次输入新密码' },
    ],
  });
  if (!vals) return;
  if (vals[1].length < 8) return toast('新密码长度至少 8 位', 'error');
  if (vals[1] !== vals[2]) return toast('两次输入的新密码不一致', 'error');
  try {
    await api('/api/password', { method: 'POST', body: { old_password: vals[0], new_password: vals[1] } });
    toast('密码已更新');
  } catch (e) { toast(e.message, 'error'); }
}

$('logoutBtn').onclick = handleLogout;
$('changePassBtn').onclick = handleChangePassword;

// --- Folders & views ---
let folderLoadPromise = null;
let folderLoadEmail = '';

function loadFolders() {
  const requestEmail = state.email;
  if (folderLoadPromise && folderLoadEmail === requestEmail) return folderLoadPromise;
  folderLoadEmail = requestEmail;
  folderLoadPromise = api('/api/folders')
    .then((data) => {
      if (state.email !== requestEmail) return;
      state.folders = data.folders || [];
      folderNavHTML = '';
      renderFolderNav();
    })
    .finally(() => {
      folderLoadPromise = null;
      folderLoadEmail = '';
    });
  return folderLoadPromise;
}

function renderFolderNav() {
  const known = new Set(state.folders.map((f) => f.name));
  ['INBOX', 'Sent', 'Drafts', 'Trash'].forEach((f) => { if (!known.has(f)) state.folders.push({ name: f, total: 0, unseen: 0 }); });
  const html = state.folders.map((f) => {
    const isCustom = !['INBOX', 'Sent', 'Drafts', 'Trash'].includes(f.name);
    const active = state.mode === 'mail' && !state.quickView && state.folder === f.name;
    const delBtn = isCustom
      ? `<span class="nav-del" role="button" tabindex="0" data-del-folder="${esc(f.name)}" title="删除文件夹「${esc(folderLabel(f.name))}」" aria-label="删除文件夹 ${esc(folderLabel(f.name))}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2m3 0v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/></svg></span>`
      : '';
    return `<button type="button" class="nav-item ${active ? 'active' : ''}" data-folder="${esc(f.name)}" aria-pressed="${active}" title="${esc(folderLabel(f.name))}">
      <span class="nav-ico">${ICONS[folderIcon(f.name)]}</span>
      <span class="nav-label">${esc(folderLabel(f.name))}</span>
      ${delBtn}
      ${f.unseen ? `<span class="nav-badge">${f.unseen > 99 ? '99+' : f.unseen}</span>` : `<span class="nav-badge soft">${f.total || 0}</span>`}
    </button>`;
  }).join('');
  document.querySelectorAll('[data-quickview]').forEach((btn) => {
    const active = state.mode === 'mail' && state.quickView === btn.dataset.quickview;
    btn.classList.toggle('active', active);
    btn.setAttribute('aria-pressed', String(active));
  });
  const inAdmin = state.mode === 'admin';
  $('adminTabBtn').classList.toggle('active', inAdmin);
  $('adminTabBtn').setAttribute('aria-pressed', String(inAdmin));
  $('mailWorkspaceBtn').classList.toggle('active', !inAdmin);
  $('mailWorkspaceBtn').setAttribute('aria-pressed', String(!inAdmin));
  $('composeBtn').classList.toggle('hidden', state.mode === 'admin');
  syncShellLayout();
  if (html === folderNavHTML) return;
  folderNavHTML = html;
  $('folderNav').innerHTML = html;

  const deleteFolder = async (name) => {
    if (!(await confirmBox('删除文件夹', `确定删除文件夹「${name}」吗？其中的邮件也会被删除。`, '删除'))) return;
    try {
      await api('/api/folders?name=' + encodeURIComponent(name), { method: 'DELETE' });
      if (state.folder === name) state.folder = 'INBOX';
      await loadFolders();
      loadMessages();
      toast('文件夹已删除');
    } catch (err) { toast(err.message, 'error'); }
  };
  document.querySelectorAll('#folderNav [data-folder]').forEach((el) => {
    el.onclick = (e) => {
      if (e.target.closest('[data-del-folder]')) return;
      state.folder = el.dataset.folder;
      state.quickView = '';
      state.filter = 'all';
      state.query = '';
      resetSearchInput();
      state.offset = 0;
      clearSelection(false);
      closeMobileSidebar();
      showMailMode();
      loadMessages();
    };
  });
  document.querySelectorAll('#folderNav [data-del-folder]').forEach((el) => {
    el.onclick = async (e) => {
      e.stopPropagation();
      e.preventDefault();
      await deleteFolder(el.dataset.delFolder);
    };
    el.onkeydown = async (e) => {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        e.stopPropagation();
        await deleteFolder(el.dataset.delFolder);
      }
    };
  });
}

$('newFolderBtn').onclick = async () => {
  const vals = await formDialog({ title: '新建邮箱文件夹', okText: '创建', fields: [{ label: '文件夹名称', placeholder: '例如：工作、订阅' }] });
  if (!vals || !vals[0].trim()) return;
  try {
    const r = await api('/api/folders', { method: 'POST', body: { name: vals[0].trim() } });
    await loadFolders();
    toast(`文件夹「${r.name}」已创建`);
  } catch (e) { toast(e.message, 'error'); }
};

function syncFilterControl() {
  const select = $('filterSelect');
  if (select && select.value !== state.filter) select.value = state.filter;
}

function applyFilterSelection(value) {
  state.filter = ['all', 'unread', 'starred'].includes(value) ? value : 'all';
  state.quickView = '';
  state.offset = 0;
  syncFilterControl();
  updateFolderHeader();
  loadMessages();
}

function openQuickView(view) {
  state.quickView = view;
  state.folder = 'INBOX';
  state.filter = view === 'unread' ? 'unread' : 'starred';
  state.query = '';
  resetSearchInput();
  state.offset = 0;
  clearSelection(false);
  closeMobileSidebar();
  showMailMode();
  loadMessages();
}

document.querySelectorAll('[data-quickview]').forEach((btn) => {
  btn.onclick = () => openQuickView(btn.dataset.quickview);
});

if ($('filterSelect')) {
  $('filterSelect').onchange = () => applyFilterSelection($('filterSelect').value);
}

function showMailMode() {
  const wasAdmin = state.mode === 'admin';
  state.mode = 'mail';
  cancelMotionClass($('adminView'), 'motion-enter');
  $('mailView').classList.remove('hidden');
  $('adminView').classList.add('hidden');
  $('mailNavScroll').classList.remove('hidden');
  if (wasAdmin) resetOverviewStatMotion();
  document.querySelectorAll('.admin-tab').forEach((b) => b.classList.toggle('active', b.dataset.atab === state.adminTab));
  updateFolderHeader();
  renderFolderNav();
  syncShellLayout();
  if (wasAdmin) replayMotionClass($('mailView'), 'motion-enter');
}

function syncShellLayout() {
  const isAdmin = state.mode === 'admin';
  const desktopAdmin = isAdmin && window.innerWidth > 860;
  const mobileAdmin = isAdmin && window.innerWidth <= 860;
  $('composeBtn').classList.toggle('hidden', isAdmin);
  $('mailNavScroll').classList.toggle('hidden', isAdmin);
  $('workspaceSwitch').classList.toggle('hidden', !state.isAdmin);
  $('adminNavWrap').classList.toggle('hidden', !state.isAdmin);
  $('mailWorkspaceBtn').classList.toggle('active', !isAdmin);
  $('mailWorkspaceBtn').setAttribute('aria-pressed', String(!isAdmin));
  $('adminTabBtn').classList.toggle('active', isAdmin);
  $('adminTabBtn').setAttribute('aria-pressed', String(isAdmin));
  $('sidebarAdminNav').classList.toggle('hidden', !desktopAdmin);
  const navList = $('adminNavList');
  if (desktopAdmin) {
    if (navList.parentElement !== $('sidebarAdminSlot')) $('sidebarAdminSlot').appendChild(navList);
  } else if (navList.parentElement !== $('adminSubnavHome')) {
    $('adminSubnavHome').appendChild(navList);
  }
  document.body.classList.toggle('mode-admin', isAdmin);
  const mobileAdminBtn = $('mobileAdminMenuBtn');
  if (mobileAdminBtn) {
    const hide = !mobileAdmin;
    const focused = document.activeElement === mobileAdminBtn;
    mobileAdminBtn.classList.toggle('hidden', hide);
    if (hide && focused) focusAccountEntry();
  }
}
function handleViewportResize() {
  if (!$('appView').classList.contains('hidden')) syncShellLayout();
  fitAccountMenu();
}
window.addEventListener('resize', handleViewportResize);

function updateFolderHeader() {
  const title = state.quickView === 'unread' ? '未读邮件' : state.quickView === 'starred' ? '星标邮件' : folderLabel(state.folder);
  $('folderTitle').textContent = state.query ? `搜索：${state.query}` : title;
  syncFilterControl();
}

let messageListRequest = null;
let folderNavHTML = '';
let messageListHTML = '';

async function loadMessages(silent = false, options) {
  if (state.mode !== 'mail') return;
  if (!silent) updateFolderHeader();
  if (messageListRequest) messageListRequest.abort();
  const controller = new AbortController();
  controller.refill = !!(options && options.refill);
  messageListRequest = controller;
  try {
    let data;
    for (let attempt = 0; attempt < 2; attempt++) {
      const params = new URLSearchParams({ folder: state.folder, limit: String(state.limit), offset: String(state.offset) });
      if (state.filter === 'unread') params.set('unread', '1');
      if (state.filter === 'starred') params.set('starred', '1');
      if (state.query) params.set('q', state.query);
      data = await api('/api/messages?' + params.toString(), { signal: controller.signal });
      if (messageListRequest !== controller) return;
      const total = data.total || 0;
      if (total > 0 && state.offset >= total && attempt === 0) {
        const lastOffset = Math.max(0, (Math.ceil(total / state.limit) - 1) * state.limit);
        if (lastOffset !== state.offset) {
          state.offset = lastOffset;
          continue;
        }
      }
      break;
    }
    const total = data.total || 0;
    state.listStale = total > 0 && state.offset >= total;
    if (state.listStale) state.offset = Math.max(0, (Math.ceil(total / state.limit) - 1) * state.limit);
    state.messages = data.messages || [];
    state.total = total;
    state.stats = data.stats || {};
    state.warnings = Array.isArray(data.warnings) ? data.warnings : [];
    renderMessageList(controller.refill ? { refill: true } : undefined);
    updateFolderNavCounts();
  } catch (e) {
    if (e.name !== 'AbortError' && messageListRequest === controller && !silent) {
      messageListHTML = '';
      state.warnings = [];
      renderListNotice();
      $('msgList').innerHTML = `<div class="list-empty"><strong>加载失败</strong>${esc(e.message)}</div>`;
    }
  } finally {
    if (messageListRequest === controller) messageListRequest = null;
  }
}

function updateFolderNavCounts() {
  const map = new Map();
  for (const [name, st] of Object.entries(state.stats || {})) map.set(name, st);
  for (const f of state.folders) {
    if (map.has(f.name)) {
      const st = map.get(f.name);
      f.unseen = st.unseen || 0;
      f.total = st.total || 0;
    }
  }
  renderFolderNav();
}

function renderListNotice() {
  const notice = $('listNotice');
  if (!notice) return;
  const warnings = state.warnings || [];
  notice.classList.toggle('hidden', !warnings.length);
  notice.textContent = warnings.join('；');
}

function listScopeLabel() {
  const parts = [];
  if (state.quickView === 'unread') parts.push('未读邮件');
  else if (state.quickView === 'starred') parts.push('星标邮件');
  else if (state.filter === 'unread') parts.push('未读');
  else if (state.filter === 'starred') parts.push('星标');
  if (state.query) parts.push(`搜索“${state.query}”`);
  return parts.join(' · ');
}

function formatListRange() {
  const scope = listScopeLabel();
  const stale = '结果已变化，请刷新或翻页';
  if (state.listStale) return scope ? `${scope} · ${stale}` : stale;
  if (!state.total) return scope ? `${scope} · 0 封邮件` : '0 封邮件';
  const start = state.offset + 1;
  const end = Math.min(state.offset + state.limit, state.total);
  const range = `${start}-${end} / 共 ${state.total} 封`;
  return scope ? `${scope} · ${range}` : range;
}

function updateListSummary() {
  if (state.listStale) {
    $('listRangeText').textContent = formatListRange();
    $('prevPageBtn').disabled = state.offset <= 0;
    $('nextPageBtn').disabled = state.offset + state.limit >= state.total;
    return;
  }
  if (state.total <= 0) state.offset = 0;
  else if (state.offset >= state.total) state.offset = Math.max(0, (Math.ceil(state.total / state.limit) - 1) * state.limit);
  $('listRangeText').textContent = formatListRange();
  $('prevPageBtn').disabled = state.offset <= 0;
  $('nextPageBtn').disabled = state.offset + state.limit >= state.total;
}

function renderMessageList(options) {
  const list = $('msgList');
  renderListNotice();
  updateListSummary();

  if (!state.messages.length) {
    let html;
    if (state.listStale) {
      html = '<div class="list-empty"><strong>结果已变化</strong>当前页已超出范围，请刷新或翻页查看最新列表。</div>';
    } else {
      const filteredView = state.quickView === 'unread' || state.quickView === 'starred'
        || state.filter === 'unread' || state.filter === 'starred';
      let title, detail;
      if (state.query) {
        title = '没有找到匹配的邮件';
        detail = filteredView
          ? '试试其他关键词，在搜索框中按 Esc 清除搜索，或将筛选切回「全部」。'
          : '试试其他关键词，或在搜索框中按 Esc 清除搜索。';
      } else if (filteredView) {
        title = '当前筛选下没有邮件';
        detail = '将筛选切回「全部」，或在侧栏切换其他文件夹查看。';
      } else {
        title = '这个文件夹还没有邮件';
        detail = state.folder === 'Drafts'
          ? '在侧栏点击「写邮件」开始撰写第一封邮件。'
          : '按 R 刷新，或在侧栏切换其他文件夹查看。';
      }
      html = `<div class="list-empty"><strong>${title}</strong>${detail}</div>`;
    }
    if (html !== messageListHTML) { list.innerHTML = html; messageListHTML = html; }
    renderBatchBar();
    return;
  }
  const html = state.messages.map((m) => {
    const seen = hasFlag(m.flags, '\\Seen');
    const starred = hasFlag(m.flags, '\\Flagged');
    const active = m.id === state.selectedId;
    const checked = state.selectedIds.has(m.id);
    return `<div class="msg-item ${active ? 'active' : ''} ${seen ? '' : 'unread'}" data-id="${m.id}">
      <label class="msg-check" data-stop="1"><input type="checkbox" data-check="${m.id}" ${checked ? 'checked' : ''}></label>
      <div class="msg-body" data-open="${m.id}">
        <div class="msg-top">
          <span class="msg-sender">${esc(messageSenderLabel(m.from))}</span>
          <span class="msg-time">${formatDateShort(m.date)}</span>
        </div>
        <div class="msg-subj-row">
          ${seen ? '' : '<span class="unread-dot"></span>'}
          <span class="msg-subj">${esc(m.subject || '(无主题)')}</span>
          <button class="msg-star ${starred ? 'on' : ''}" data-star="${m.id}" title="星标">${starred ? '★' : '☆'}</button>
        </div>
        <div class="msg-bottom">
          ${m.has_attachment ? `<span class="attach-mini" title="含附件">${ICONS.paperclip}</span>` : ''}
          <span class="msg-preview">${esc(messagePreviewSnippet(m.preview))}</span>
        </div>
      </div>
    </div>`;
  }).join('');
  if (html === messageListHTML) {
    renderBatchBar();
    return;
  }
  const refill = !!(options && options.refill);
  const oldTops = refill ? captureRowTops(list) : null;
  messageListHTML = html;
  list.innerHTML = html;
  if (refill) applyRowRefill(list, oldTops);

  list.querySelectorAll('[data-open]').forEach((el) => {
    el.onclick = () => openMessage(Number(el.dataset.open));
  });
  list.querySelectorAll('[data-check]').forEach((cb) => {
    cb.onchange = (e) => {
      e.stopPropagation();
      const id = Number(cb.dataset.check);
      if (cb.checked) state.selectedIds.add(id); else state.selectedIds.delete(id);
      renderBatchBar();
      syncSelectAllBox();
    };
  });
  list.querySelectorAll('[data-star]').forEach((btn) => {
    btn.onclick = async (e) => {
      e.stopPropagation();
      toggleMessageStar(Number(btn.dataset.star));
    };
  });
  renderBatchBar();
}

function renderBatchBar() {
  const n = state.selectedIds.size;
  $('batchBar').classList.toggle('hidden', n === 0);
  $('selectedCount').textContent = n ? `已选 ${n}` : '';
}

function syncSelectAllBox() {
  const ids = state.messages.map((m) => m.id);
  $('selectAllCheck').checked = ids.length > 0 && ids.every((id) => state.selectedIds.has(id));
}

function clearSelection(rerender = true) {
  state.selectedIds.clear();
  renderBatchBar();
  if (rerender) renderMessageList(); else syncSelectAllBox();
}

$('selectAllCheck').onchange = () => {
  if ($('selectAllCheck').checked) state.messages.forEach((m) => state.selectedIds.add(m.id));
  else state.messages.forEach((m) => state.selectedIds.delete(m.id));
  renderMessageList();
};
$('clearSelectionBtn').onclick = () => clearSelection();

async function batchAction(action, value) {
  const ids = [...state.selectedIds];
  if (!ids.length) return;
  if (action === 'delete' && state.folder === 'Trash') {
    if (!(await confirmBox('彻底删除邮件', '已选邮件位于「已删除」，彻底删除后无法恢复，确定继续吗？', '彻底删除'))) return;
  }
  try {
    await api('/api/messages/batch', { method: 'POST', body: { ids, action, value: value || '' } });
    if (state.currentMsg && ids.includes(state.currentMsg.id)) {
      if (action === 'delete' || (action === 'move' && state.currentMsg.folder !== value)) closeCurrentDetail();
    }
    clearSelection(false);
    const refill = action === 'delete' || action === 'move';
    await loadMessages(true, refill ? { refill: true } : undefined);
    toast('批量操作已完成');
  } catch (e) { toast(e.message, 'error'); }
}

document.querySelectorAll('[data-batch]').forEach((btn) => {
  btn.onclick = () => batchAction(btn.dataset.batch);
});

$('batchMoveBtn').onclick = () => pickFolderDialog('移动选中的邮件', async (dest) => {
  await batchAction('move', dest);
});

async function pickFolderDialog(title, onPick) {
  const opts = ['INBOX', 'Sent', 'Trash', ...state.folders.map((f) => f.name)].filter((v, i, a) => a.indexOf(v) === i).map((f) => ({ value: f, label: folderLabel(f) }));
  const vals = await formDialog({ title, okText: '移动', fields: [{ label: '目标文件夹', type: 'select', options: opts }] });
  if (!vals) return;
  try { await onPick(vals[0]); } catch (e) { toast(e.message, 'error'); }
}

let searchTimer = null;
function resetSearchInput() {
  clearTimeout(searchTimer);
  searchTimer = null;
  $('searchInput').value = '';
  $('clearSearchBtn').classList.add('hidden');
}
$('searchInput').addEventListener('input', () => {
  $('clearSearchBtn').classList.toggle('hidden', !$('searchInput').value);
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    searchTimer = null;
    state.query = $('searchInput').value.trim();
    state.offset = 0;
    state.quickView = '';
    showMailMode();
    loadMessages();
  }, 280);
});
$('searchInput').addEventListener('keydown', (e) => {
  if (e.key !== 'Escape' || !$('searchInput').value) return;
  e.preventDefault();
  resetSearchInput();
  state.query = '';
  state.offset = 0;
  loadMessages();
});
$('clearSearchBtn').onclick = () => {
  resetSearchInput();
  state.query = '';
  state.offset = 0;
  loadMessages();
  $('searchInput').focus();
};

$('refreshBtn').onclick = () => {
  loadMessages();
  refreshMe().catch(() => {});
};
$('prevPageBtn').onclick = () => {
  state.offset = Math.max(0, state.offset - state.limit);
  loadMessages();
};
$('nextPageBtn').onclick = () => {
  if (state.offset + state.limit < state.total) {
    state.offset += state.limit;
    loadMessages();
  }
};

// --- Reading messages ---
let openMessageSeq = 0;
async function openMessage(id) {
  const seq = ++openMessageSeq;
  const wasDetailOpen = !$('msgDetail').classList.contains('hidden');
  const scrollBox = document.querySelector('#msgDetail .detail-scroll');
  if (scrollBox) scrollBox.scrollTop = 0;
  state.selectedId = Number(id);
  state.remoteImages = false;
  document.querySelectorAll('.msg-item').forEach((el) => el.classList.toggle('active', Number(el.dataset.id) === state.selectedId));
  if (window.innerWidth <= 860) $('readPane').classList.add('mobile-open');
  cancelMotionClass($('emptyRead'), 'motion-enter');
  $('emptyRead').classList.add('hidden');
  $('msgDetail').classList.remove('hidden');
  if (!wasDetailOpen) replayMotionClass($('msgDetail'), 'motion-enter');
  $('dSubject').textContent = '加载中…';
  $('msgDetail').classList.add('detail-loading');
  $('msgDetail').setAttribute('aria-busy', 'true');
  try {
    const m = await api('/api/messages/' + id);
    if (seq !== openMessageSeq || state.selectedId !== Number(id)) return;
    if (state.folder === 'Drafts' && !state.quickView && m.folder === 'Drafts') {
      await openDraft(Number(id), m);
      return;
    }
    state.currentMsg = m;
    const posIdx = state.messages.findIndex((item) => item.id === m.id);
    $('msgPositionText').textContent = posIdx >= 0 ? `${posIdx + 1} / ${state.messages.length}` : `${state.messages.length} 封`;
    $('prevMsgBtn').disabled = posIdx <= 0;
    $('nextMsgBtn').disabled = posIdx === -1 || posIdx >= state.messages.length - 1;
    const rawHtml = (m.html || '').trim();
    const htmlInfo = analyzeEmailHTML(rawHtml, !m.body);
    const plainText = m.body || (rawHtml ? htmlInfo.text : '');
    state.plainBody = plainText;
    state.bodyTruncated = !!m.body_truncated;
    state.hasRemoteImages = htmlInfo.hasRemote;
    state.htmlBody = htmlInfo.hasVisible ? rawHtml : plainTextToEmailHTML(plainText || '(无正文内容)');
    $('dSubject').textContent = m.subject || '(无主题)';
    $('dFromName').textContent = m.from || '未知发件人';
    $('dFromAddr').textContent = '';
    const fromDisplay = m.from || '';
    const match = fromDisplay.match(/^([^<]*)<(.*)>$/);
    if (match) {
      $('dFromName').textContent = match[1].trim().replace(/^"|"$/g, '') || match[2];
      $('dFromAddr').textContent = '<' + match[2] + '>';
    }
    $('dAvatar').textContent = initialsFromEmail(m.from);
    $('dAvatar').style.background = avatarColor(m.from);
    const recips = [];
    if (m.to) recips.push('收件人：' + m.to);
    if (m.cc) recips.push('抄送：' + m.cc);
    $('dRecipients').textContent = recips.join('  ·  ');
    $('dDate').textContent = formatDateFull(m.date || new Date().toISOString());
    renderAuthBadges(m.auth);
    $('dBody').textContent = plainText || '(无正文内容)';
    renderBodyView();
    renderAttachments(m);
    updateStarBtn(m);
    $('quickReplyInput').value = '';

    // Mark local list item read without full reload flash.
    const item = state.messages.find((x) => x.id === m.id);
    if (item && !hasFlag(item.flags, '\\Seen')) {
      item.flags = [...(item.flags || []), '\\Seen'];
      const node = document.querySelector(`.msg-item[data-id="${m.id}"]`);
      if (node) node.classList.remove('unread');
      const dot = node && node.querySelector('.unread-dot');
      if (dot) dot.remove();
      loadFolders().catch(() => {});
    }
  } catch (e) {
    if (seq !== openMessageSeq) return;
    if (state.selectedId === Number(id)) closeCurrentDetail();
    toast(e.message, 'error');
  } finally {
    if (seq === openMessageSeq && state.selectedId === Number(id)) {
      $('msgDetail').classList.remove('detail-loading');
      $('msgDetail').removeAttribute('aria-busy');
    }
  }
}

function renderAuthBadges(auth) {
  if (!auth) { $('dAuthBadges').innerHTML = ''; return; }
  const lower = auth.toLowerCase();
  const items = [
    ['spf', 'SPF'], ['dkim', 'DKIM'], ['dmarc', 'DMARC'],
  ].map(([key, label]) => {
    const re = new RegExp(key + '=(pass|fail|neutral|softfail|none|temperror|permerror|policy)', 'i');
    const match = lower.match(re);
    if (!match) return '';
    const v = match[1].toLowerCase();
    const cls = v === 'pass' ? 'pass' : (v === 'fail' || v === 'softfail') ? 'fail' : 'neutral';
    return `<span class="auth-pill ${cls}">${label} ${v.toUpperCase()}</span>`;
  }).filter(Boolean);
  $('dAuthBadges').innerHTML = items.join('');
}

function renderAttachments(m) {
  const list = m.attachments || [];
  $('dAttachmentsWrap').classList.toggle('hidden', !list.length);
  $('dAttachmentsTitle').textContent = `附件（${list.length}）`;
  $('dAttachments').innerHTML = list.map((a) => {
    const ext = (a.filename.split('.').pop() || 'file').slice(0, 4);
    return `<a class="attachment-card" href="/api/messages/${m.id}/attachments/${a.index}" target="_blank" rel="noopener" download="${esc(a.filename)}">
      <div class="attach-icon">${esc(ext)}</div>
      <div class="attach-meta"><div class="attach-name">${esc(a.filename)}</div><div class="attach-size">${formatBytes(a.size || 0)} · ${esc(a.content_type || '文件')}</div></div>
    </a>`;
  }).join('');
}

function updateStarBtn(m) {
  const on = hasFlag(m.flags, '\\Flagged');
  $('starMsgBtn').textContent = on ? '★' : '☆';
  $('starMsgBtn').classList.toggle('active-star', on);
}

function syncListItemFlags(id, flags, removeRow) {
  const node = document.querySelector(`.msg-item[data-id="${id}"]`);
  const seen = hasFlag(flags, '\\Seen');
  const starred = hasFlag(flags, '\\Flagged');
  if (removeRow) {
    if (!node && !state.messages.some((item) => item.id === id)) return;
    if (node) node.remove();
    state.messages = state.messages.filter((item) => item.id !== id);
    state.selectedIds.delete(id);
    messageListHTML = '';
    state.total = Math.max(0, state.total - 1);
    state.offset = Math.min(state.offset, Math.max(0, (Math.ceil(state.total / state.limit) - 1) * state.limit));
    const expected = Math.min(state.limit, state.total - state.offset);
    if (state.total > 0 && state.messages.length < expected) {
      renderBatchBar();
      syncSelectAllBox();
      return loadMessages(true);
    }
    updateListSummary();
    renderBatchBar();
    syncSelectAllBox();
    if (!state.messages.length) renderMessageList();
    return;
  }
  if (!node) return;
  node.classList.toggle('unread', !seen);
  const dot = node.querySelector('.unread-dot');
  if (!seen && !dot) {
    const row = document.createElement('span');
    row.className = 'unread-dot';
    node.querySelector('.msg-subj-row')?.prepend(row);
  } else if (seen && dot) dot.remove();
  const starBtn = node.querySelector('.msg-star');
  if (starBtn) {
    starBtn.textContent = starred ? '★' : '☆';
    starBtn.classList.toggle('on', starred);
  }
  messageListHTML = '';
}

const starPending = new Map();

async function toggleMessageStar(id) {
  if (!id || starPending.has(id)) return;
  const item = state.messages.find((x) => x.id === id);
  const detailMsg = state.currentMsg && state.currentMsg.id === id ? state.currentMsg : null;
  const currentFlags = (detailMsg || item || {}).flags || [];
  const on = !hasFlag(currentFlags, '\\Flagged');
  const prevFlags = [...currentFlags];
  const nextFlags = on ? [...prevFlags.filter((f) => f !== '\\Flagged'), '\\Flagged'] : prevFlags.filter((f) => f !== '\\Flagged');
  const token = Symbol('star');
  starPending.set(id, token);
  if (item) item.flags = nextFlags;
  if (detailMsg) {
    detailMsg.flags = nextFlags;
    updateStarBtn(detailMsg);
  }
  syncListItemFlags(id, nextFlags, false);
  try {
    await api('/api/messages/' + id, { method: 'PATCH', body: { flagged: on } });
    if (starPending.get(id) !== token) return;
    if (!on) {
      state.selectedIds.delete(id);
      renderBatchBar();
      syncSelectAllBox();
    }
    if (state.filter === 'starred' && !on) {
      const reload = syncListItemFlags(id, nextFlags, true);
      if (reload) await reload;
      loadFolders().catch(() => {});
    }
  } catch (e) {
    if (starPending.get(id) === token) {
      if (item) item.flags = [...prevFlags];
      if (detailMsg && state.currentMsg === detailMsg) {
        detailMsg.flags = [...prevFlags];
        updateStarBtn(detailMsg);
      }
      syncListItemFlags(id, prevFlags, false);
      toast(e.message, 'error');
    }
  } finally {
    if (starPending.get(id) === token) starPending.delete(id);
  }
}

$('loadRemoteImagesBtn').onclick = () => { state.remoteImages = true; renderBodyView(); };

$('backToListBtn').onclick = () => {
  $('readPane').classList.remove('mobile-open');
  cancelMotionClass($('msgDetail'), 'motion-enter');
  state.selectedId = null;
};

$('starMsgBtn').onclick = async () => {
  if (!state.currentMsg) return;
  toggleMessageStar(state.currentMsg.id);
};

$('markUnreadBtn').onclick = async () => {
  if (!state.currentMsg) return;
  const m = state.currentMsg;
  const id = m.id;
  try {
    await api('/api/messages/' + id, { method: 'PATCH', body: { seen: false } });
    m.flags = (m.flags || []).filter((f) => f !== '\\Seen');
    const item = state.messages.find((x) => x.id === id);
    if (item) item.flags = [...m.flags];
    syncListItemFlags(id, m.flags, false);
    loadFolders().catch(() => {});
    toast('已标为未读');
  } catch (e) { toast(e.message, 'error'); }
};

$('moveMsgBtn').onclick = () => {
  if (!state.currentMsg) return;
  moveMessageWithPrompt(state.currentMsg.id, true);
};

function moveMessageWithPrompt(id, closeDetailOnSuccess = false) {
  pickFolderDialog('移动邮件到…', async (dest) => {
    await api('/api/messages/' + id + '/move', { method: 'POST', body: { folder: dest } });
    state.selectedIds.delete(id);
    if (closeDetailOnSuccess && state.currentMsg && state.currentMsg.id === id) closeCurrentDetail();
    await loadMessages(true, { refill: true });
    syncSelectAllBox();
    toast('邮件已移动到「' + folderLabel(dest) + '」');
  });
}

$('deleteMsgBtn').onclick = () => deleteCurrentMessage(false);

async function deleteCurrentMessage(permanent, target = state.currentMsg) {
  const m = target || state.currentMsg;
  if (!m) return;
  const id = m.id;
  const isPermanent = permanent || m.folder === 'Trash';
  if (isPermanent) {
    if (!(await confirmBox('彻底删除邮件', '彻底删除后无法恢复，确定继续吗？', '彻底删除'))) return;
  }
  try {
    const r = await api('/api/messages/' + id + (isPermanent ? '?permanent=1' : ''), { method: 'DELETE' });
    state.selectedIds.delete(id);
    if (state.currentMsg && state.currentMsg.id === id) closeCurrentDetail();
    await loadMessages(true, { refill: true });
    syncSelectAllBox();
    toast(r.permanent ? '邮件已彻底删除' : '邮件已移入「已删除」');
  } catch (e) { toast(e.message, 'error'); }
}

function closeCurrentDetail() {
  const hadDetail = !$('msgDetail').classList.contains('hidden');
  state.currentMsg = null;
  state.selectedId = null;
  $('msgDetail').classList.add('hidden');
  cancelMotionClass($('msgDetail'), 'motion-enter');
  $('emptyRead').classList.remove('hidden');
  $('readPane').classList.remove('mobile-open');
  document.querySelectorAll('.msg-item.active').forEach((el) => el.classList.remove('active'));
  if (hadDetail) replayMotionClass($('emptyRead'), 'motion-enter');
}

// --- Reply / Forward / Quick Reply ---
function addressEmailOf(s) {
  const text = String(s || '').trim();
  const match = text.match(/<([^<>]+)>\s*$/);
  return (match ? match[1] : text).trim().toLowerCase();
}

function splitAddressInput(raw) {
  const out = [];
  let cur = '', quote = false, angle = 0, escaped = false;
  for (const ch of String(raw || '')) {
    if (escaped) { cur += ch; escaped = false; continue; }
    if (ch === '\\' && quote) { cur += ch; escaped = true; continue; }
    if (ch === '"') quote = !quote;
    if (!quote) {
      if (ch === '<') angle++;
      if (ch === '>' && angle > 0) angle--;
      if (angle === 0 && (ch === ',' || ch === ';' || ch === '\n' || ch === '\r')) {
        if (cur.trim()) out.push(cur.trim());
        cur = '';
        continue;
      }
    }
    cur += ch;
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}

function replyAllFields(m) {
  const self = (state.email || '').toLowerCase();
  const seen = new Set();
  const addUnique = (list, raw) => {
    const email = addressEmailOf(raw);
    if (email && email !== self && !seen.has(email)) {
      seen.add(email);
      list.push(raw);
    }
  };
  const to = [];
  addUnique(to, m.reply_to || m.from || '');
  splitAddressInput(m.to).forEach((a) => addUnique(to, a));
  const cc = [];
  splitAddressInput(m.cc).forEach((a) => addUnique(cc, a));
  return { to: to.join(', '), cc: cc.join(', ') };
}

function replyAddress(m, all = false) {
  if (all) return replyAllFields(m).to;
  return (m.reply_to || m.from || '').trim();
}

function quoteBlock(m, forward = false) {
  const headText = forward
    ? `---------- 转发的邮件 ----------\n发件人：${m.from}\n日期：${formatDateFull(m.date)}\n主题：${m.subject}\n收件人：${m.to || ''}`
    : `在 ${formatDateFull(m.date)}，${m.from} 写道：`;
  const headHTML = forward
    ? `<hr><div style="color:#64748b;font-size:13px"><b>---------- 转发的邮件 ----------</b><br>发件人：${esc(m.from)}<br>日期：${esc(formatDateFull(m.date))}<br>主题：${esc(m.subject)}<br>收件人：${esc(m.to || '')}</div>`
    : `<p style="color:#64748b;font-size:13px">在 ${esc(formatDateFull(m.date))}，${esc(m.from)} 写道：</p>`;
  const bodyHTML = m.html || `<div>${esc(m.body || '').replace(/\n/g, '<br>')}</div>`;
  const bodyText = m.body || extractTextFromHTML(m.html || '');
  return {
    text: '\n\n\n' + headText + '\n' + bodyText.split('\n').map((l) => '> ' + l).join('\n'),
    html: `<div><br><br></div><blockquote style="margin:0;padding-left:12px;border-left:2px solid #cbd5e1">${headHTML}${bodyHTML}</blockquote>`,
  };
}

function replyToMessage(mode = 'reply') {
  const m = state.currentMsg;
  if (!m) return;
  if (mode === 'forward') {
    const seq = ++openMessageSeq;
    const q = quoteBlock(m, true);
    loadMessageAttachmentFiles(m).then((files) => {
      if (seq !== openMessageSeq) return;
      openCompose({ to: '', subject: 'Fwd: ' + (m.subject || ''), text: q.text, html: '<div></div>' + q.html, is_html: true, replyId: m.id, files });
    }).catch((e) => {
      if (seq === openMessageSeq) toast('转发附件读取失败，已取消本次转发：' + e.message, 'error', 5000);
    });
    return;
  }
  const q = quoteBlock(m, false);
  const subj = (m.subject || '').replace(/^(Re|回复)[:：]\s*/i, '');
  const all = mode === 'replyAll' ? replyAllFields(m) : { cc: '' };
  openCompose({
    to: replyAddress(m, mode === 'replyAll'),
    cc: all.cc,
    subject: 'Re: ' + subj,
    text: q.text,
    html: '<div></div>' + q.html,
    is_html: true,
    replyId: m.id,
    inReplyTo: m.message_id || '',
  });
}

$('replyBtn').onclick = () => replyToMessage('reply');
$('replyAllBtn').onclick = () => replyToMessage('replyAll');
$('forwardBtn').onclick = () => replyToMessage('forward');

async function sendQuickReply() {
  const m = state.currentMsg;
  const text = $('quickReplyInput').value.trim();
  if (!m || !text) return;
  const btn = $('quickReplySendBtn');
  btn.disabled = true;
  try {
    const subj = (m.subject || '').replace(/^(Re|回复)[:：]\s*/i, '');
    await api('/api/send', {
      method: 'POST',
      body: {
        to: [m.reply_to || m.from],
        subject: 'Re: ' + subj,
        text: text + '\n\n' + (m.body || '').split('\n').map((l) => '> ' + l).join('\n'),
        is_html: false,
        reply_id: m.id,
        in_reply_to: m.message_id || '',
      },
    });
    $('quickReplyInput').value = '';
    toast('回复已发送');
    loadMessages(true);
  } catch (e) { toast(e.message, 'error'); }
  finally { btn.disabled = false; }
}
$('quickReplySendBtn').onclick = sendQuickReply;
$('quickReplyInput').addEventListener('keydown', (e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendQuickReply(); } });

// --- Compose modal ---
let composeFiles = [];
let draftSessionSeq = 0;
const COMPOSE_INPUT_IDS = ['toInput', 'ccInput', 'bccInput', 'subjectInput', 'bodyInput'];
const COMPOSE_CONTROL_IDS = ['attachInput', 'saveDraftBtn', 'togglePlainCompose'];

function openCompose(opts = {}) {
  openMessageSeq++;
  $('msgDetail').classList.remove('detail-loading');
  $('msgDetail').removeAttribute('aria-busy');
  clearInterval(state.autoSaveTimer);
  composeFiles = opts.files ? [...opts.files] : [];
  state.compose = {
    sessionId: ++draftSessionSeq,
    draftId: opts.draftId || 0,
    replyId: opts.replyId || 0,
    inReplyTo: opts.inReplyTo || '',
    isHTML: opts.is_html !== false,
    dirty: false,
    editVersion: 0,
    savedVersion: 0,
    pendingSave: null,
    pendingTransition: null,
    locked: false,
    attachmentsReady: opts.attachmentsReady !== false,
  };
  resetComposeControls();
  $('composeTitle').textContent = opts.title || (state.compose.draftId ? '编辑草稿' : '写邮件');
  $('toInput').value = opts.to || '';
  $('ccInput').value = opts.cc || '';
  $('bccInput').value = opts.bcc || '';
  $('ccRow').classList.toggle('hidden', !opts.cc);
  $('bccRow').classList.toggle('hidden', !opts.bcc);
  $('subjectInput').value = opts.subject || '';
  $('bodyRichInput').innerHTML = opts.html || (opts.text ? esc(opts.text).replace(/\n/g, '<br>') : '');
  $('bodyInput').value = opts.text || extractTextFromHTML(opts.html || '');
  $('sendMsg').textContent = '';
  $('draftStatus').textContent = '';
  setComposeMode(state.compose.isHTML && !opts.forcePlain);
  renderComposeAttachments();
  $('composeModal').classList.remove('hidden');
  setTimeout(() => { if (!$('toInput').value) $('toInput').focus(); else $('bodyRichInput').focus(); }, 40);

  ['toInput', 'ccInput', 'bccInput', 'subjectInput', 'bodyInput'].forEach((id) => {
    $(id).oninput = markComposeEdited;
  });
  $('bodyRichInput').oninput = markComposeEdited;
  state.autoSaveTimer = setInterval(() => {
    if (state.compose && state.compose.dirty) saveDraft(true).catch(() => {});
  }, 45000);
}

function resetComposeControls() {
  const sendBtn = $('sendBtn');
  sendBtn.disabled = false;
  sendBtn.textContent = '发送';
  $('sendMsg').textContent = '';
  $('draftStatus').textContent = '';
  setComposeEditing(false);
}

function markComposeEdited() {
  if (state.compose && !state.compose.locked) {
    state.compose.dirty = true;
    state.compose.editVersion++;
  }
}

function setComposeEditing(locked) {
  if (state.compose) state.compose.locked = locked;
  COMPOSE_INPUT_IDS.forEach((id) => { $(id).disabled = locked; });
  COMPOSE_CONTROL_IDS.forEach((id) => { $(id).disabled = locked; });
  $('bodyRichInput').contentEditable = locked ? 'false' : 'true';
}

function setComposeMode(htmlMode) {
  if (!state.compose) return;
  if (htmlMode && !state.compose.isHTML) {
    $('bodyRichInput').innerHTML = esc($('bodyInput').value).replace(/\n/g, '<br>');
  } else if (!htmlMode && state.compose.isHTML) {
    $('bodyInput').value = extractTextFromHTML($('bodyRichInput').innerHTML);
  }
  state.compose.isHTML = htmlMode;
  $('bodyRichInput').classList.toggle('hidden', !htmlMode);
  $('bodyInput').classList.toggle('hidden', htmlMode);
  document.querySelector('.editor-toolbar').classList.toggle('hidden', false);
  document.querySelectorAll('.editor-toolbar [data-cmd], .editor-toolbar .tool-sep').forEach((el) => el.classList.toggle('hidden', !htmlMode));
  $('insertLinkBtn').classList.toggle('hidden', !htmlMode);
  $('togglePlainCompose').textContent = htmlMode ? '纯文本' : '富文本';
}

$('togglePlainCompose').onclick = () => {
  if (state.compose) setComposeMode(!state.compose.isHTML);
};

document.querySelectorAll('.tool-btn[data-cmd]').forEach((btn) => {
  btn.addEventListener('mousedown', (e) => e.preventDefault());
  btn.onclick = () => {
    $('bodyRichInput').focus();
    document.execCommand(btn.dataset.cmd, false, btn.dataset.val || null);
    markComposeEdited();
  };
});

$('insertLinkBtn').onclick = async () => {
  const vals = await formDialog({ title: '插入超链接', okText: '插入', fields: [{ label: '链接地址', value: 'https://', placeholder: 'https://example.com' }] });
  if (!vals || !vals[0].trim()) return;
  const url = vals[0].trim();
  if (!/^https?:\/\//i.test(url)) return toast('仅支持 http/https 链接', 'warn');
  $('bodyRichInput').focus();
  document.execCommand('createLink', false, url);
  markComposeEdited();
};

$('toggleCcBtn').onclick = () => $('ccRow').classList.toggle('hidden');
$('toggleBccBtn').onclick = () => $('bccRow').classList.toggle('hidden');

$('composeBtn').onclick = () => openCompose({});

$('closeCompose').onclick = () => {
  void closeCompose({ discard: false }).catch(() => {});
};
$('discardDraftBtn').onclick = () => {
  void closeCompose({ discard: true }).catch(() => {});
};

function closeComposeModal() {
  clearInterval(state.autoSaveTimer);
  $('composeModal').classList.add('hidden');
  state.compose = null;
  composeFiles = [];
}

$('composeModal').addEventListener('click', (e) => { if (e.target === $('composeModal')) $('closeCompose').click(); });

function hasComposeContent() {
  const text = state.compose && state.compose.isHTML ? $('bodyRichInput').innerText : $('bodyInput').value;
  return !!($('toInput').value.trim() || $('ccInput').value.trim() || $('bccInput').value.trim() || $('subjectInput').value.trim() || text.trim() || composeFiles.length);
}

function addComposeFiles(fileList) {
  let total = composeFiles.reduce((s, f) => s + f.size, 0);
  for (const f of fileList) {
    if (total + f.size > 16 * 1024 * 1024) {
      toast(`附件「${f.name}」超出 16MB 总大小限制，已跳过`, 'warn', 4500);
      continue;
    }
    total += f.size;
    composeFiles.push(f);
  }
  $('attachInput').value = '';
  markComposeEdited();
  renderComposeAttachments();
}

function renderComposeAttachments() {
  $('attachList').innerHTML = composeFiles.map((f, i) => `<span class="attach-pill"><span>${esc(f.name)}</span><span class="muted">(${formatBytes(f.size)})</span><button type="button" data-rmatt="${i}" title="移除">✕</button></span>`).join('');
  document.querySelectorAll('[data-rmatt]').forEach((btn) => {
    btn.onclick = () => { composeFiles.splice(Number(btn.dataset.rmatt), 1); markComposeEdited(); renderComposeAttachments(); };
  });
}

async function loadMessageAttachmentFiles(m) {
  const list = m.attachments || [];
  if (!list.length) return [];
  const files = [];
  for (const a of list) {
    const res = await fetch(`/api/messages/${m.id}/attachments/${a.index}`, { credentials: 'same-origin' });
    if (!res.ok) throw new Error(`附件「${a.filename}」下载失败 (${res.status})`);
    const blob = await res.blob();
    files.push(new File([blob], a.filename || 'attachment', { type: a.content_type || blob.type || 'application/octet-stream' }));
  }
  return files;
}

$('attachInput').onchange = () => addComposeFiles([...$('attachInput').files]);

const dropzone = $('composeDropzone');
$('composeCard').addEventListener('dragover', (e) => { e.preventDefault(); dropzone.classList.remove('hidden'); });
$('composeCard').addEventListener('dragleave', (e) => { if (e.target === $('composeCard') || e.relatedTarget === null) dropzone.classList.add('hidden'); });
$('composeCard').addEventListener('drop', (e) => {
  e.preventDefault();
  dropzone.classList.add('hidden');
  if (e.dataTransfer && e.dataTransfer.files) addComposeFiles([...e.dataTransfer.files]);
});

function buildComposeForm() {
  const form = new FormData();
  form.append('to', $('toInput').value);
  form.append('cc', $('ccInput').value);
  form.append('bcc', $('bccInput').value);
  form.append('subject', $('subjectInput').value);
  form.append('is_html', state.compose && state.compose.isHTML ? '1' : '0');
  if (state.compose && state.compose.isHTML) {
    const html = $('bodyRichInput').innerHTML;
    form.append('html', html);
    form.append('text', extractTextFromHTML(html));
  } else {
    form.append('text', $('bodyInput').value);
  }
  form.append('in_reply_to', (state.compose && state.compose.inReplyTo) || '');
  form.append('reply_id', String((state.compose && state.compose.replyId) || 0));
  form.append('draft_id', String((state.compose && state.compose.draftId) || 0));
  composeFiles.forEach((f) => form.append('attachments', f, f.name));
  return form;
}

async function saveDraft(silent = false, options = {}) {
  if (!state.compose || (state.compose.pendingTransition && !options.allowDuringTransition)) return null;
  if (state.compose.attachmentsReady === false) {
    if (!silent) toast('原草稿附件尚未完整加载，已阻止保存以避免丢失附件', 'error', 5000);
    return null;
  }
  if (state.compose.pendingSave) return state.compose.pendingSave;
  if (!hasComposeContent()) {
    if (!silent) toast('草稿内容为空，未保存', 'info');
    return null;
  }
  const sessionId = state.compose.sessionId;
  const savedVersion = state.compose.editVersion;
  $('draftStatus').textContent = '正在保存草稿…';
  const request = (async () => {
    try {
      const r = await api('/api/drafts', { method: 'POST', body: buildComposeForm() });
      if (!state.compose || state.compose.sessionId !== sessionId) return null;
      state.compose.draftId = Number(r.id) || state.compose.draftId;
      if (state.compose.editVersion === savedVersion) {
        state.compose.dirty = false;
        state.compose.savedVersion = savedVersion;
      }
      $('draftStatus').textContent = '草稿已保存 ' + new Date().toTimeString().slice(0, 5);
      if (!silent) toast('草稿已保存');
      if (state.folder === 'Drafts') loadMessages(true);
      return state.compose.draftId;
    } catch (e) {
      if (state.compose && state.compose.sessionId === sessionId) {
        $('draftStatus').textContent = '保存失败';
        if (!silent) toast(e.message, 'error');
      }
      throw e;
    } finally {
      if (state.compose && state.compose.sessionId === sessionId && state.compose.pendingSave === request) {
        state.compose.pendingSave = null;
      }
    }
  })();
  state.compose.pendingSave = request;
  return request;
}

async function closeCompose({ discard = false }) {
  const currentCompose = state.compose;
  if (!currentCompose || currentCompose.pendingTransition) return currentCompose.pendingTransition;
  const sessionId = currentCompose.sessionId;
  currentCompose.pendingTransition = 'close';
  setComposeEditing(true);
  const finishClose = async () => {
    if (!state.compose || state.compose.sessionId !== sessionId) return;
    let draftId = currentCompose.draftId;
    if (discard) {
      if (draftId) {
        try { await api('/api/drafts/' + draftId, { method: 'DELETE' }); } catch (_) {}
      }
    } else if (currentCompose.dirty && hasComposeContent()) {
      try {
        await saveDraft(true, { allowDuringTransition: true });
      } catch (_) {
        return;
      }
      if (!state.compose || state.compose.sessionId !== sessionId) return;
    }
    closeComposeModal();
    if (discard && draftId && state.folder === 'Drafts') loadMessages(true);
  };
  const pendingClose = (async () => {
    try {
      if (currentCompose.pendingSave) {
        try { await currentCompose.pendingSave; } catch (_) {}
        if (!state.compose || state.compose.sessionId !== sessionId) return;
      }
      await finishClose();
    } finally {
      if (state.compose && state.compose.sessionId === sessionId && state.compose.pendingTransition === pendingClose) {
        state.compose.pendingTransition = null;
        state.compose.locked = false;
        setComposeEditing(false);
      }
    }
  })();
  currentCompose.pendingTransition = pendingClose;
  return pendingClose;
}

async function sendComposeMessage() {
  const currentCompose = state.compose;
  if (!currentCompose || currentCompose.pendingTransition) return;
  if (!$('toInput').value.trim() && !$('ccInput').value.trim() && !$('bccInput').value.trim()) {
    return toast('请至少填写一个收件人、抄送或密送地址', 'warn');
  }
  const btn = $('sendBtn');
  const sessionId = currentCompose.sessionId;
  currentCompose.pendingTransition = 'send';
  setComposeEditing(true);
  btn.disabled = true;
  btn.textContent = '发送中…';
  $('sendMsg').textContent = '';
  try {
    if (currentCompose.pendingSave) {
      try { await currentCompose.pendingSave; } catch (_) {}
      if (!state.compose || state.compose.sessionId !== sessionId) return;
    }
    await api('/api/send', { method: 'POST', body: buildComposeForm() });
    if (state.compose && state.compose.sessionId === sessionId) {
      closeComposeModal();
    }
    toast('邮件已提交投递');
    await loadMessages(true);
    refreshMe().catch(() => {});
  } catch (e) {
    if (state.compose && state.compose.sessionId === sessionId) {
      $('sendMsg').textContent = e.message;
      toast(e.message, 'error');
    }
  } finally {
    if (state.compose && state.compose.sessionId === sessionId) {
      state.compose.pendingTransition = null;
      state.compose.locked = false;
      setComposeEditing(false);
      btn.disabled = false;
      btn.textContent = '发送';
    }
  }
}

$('sendBtn').onclick = () => sendComposeMessage().catch(() => {});

async function openDraft(id, preloaded) {
  const seq = preloaded ? openMessageSeq : ++openMessageSeq;
  try {
    const m = preloaded || await api('/api/messages/' + id);
    if (seq !== openMessageSeq) return;
    if (m.folder && m.folder !== 'Drafts') return;
    const files = await loadMessageAttachmentFiles(m);
    if (seq !== openMessageSeq) return;
    openCompose({
      draftId: id,
      title: '编辑草稿',
      to: splitAddressInput(m.to).join(', '),
      cc: splitAddressInput(m.cc).join(', '),
      bcc: splitAddressInput(m.bcc).join(', '),
      subject: m.subject || '',
      text: m.body || '',
      html: m.html || '',
      forcePlain: !m.html,
      files,
      attachmentsReady: true,
    });
  } catch (e) {
    if (seq === openMessageSeq) toast('草稿加载失败，已阻止打开以避免覆盖原草稿：' + e.message, 'error', 5000);
  }
}

$('saveDraftBtn').onclick = () => saveDraft(false).catch(() => {});

function parseAddrStrings(s) {
  return splitAddressInput(s);
}

// --- Admin console ---
document.querySelectorAll('.admin-tab').forEach((btn) => {
  btn.onclick = () => { state.adminTab = btn.dataset.atab; loadAdminTab(); };
});
$('adminTabBtn').onclick = () => {
  openAdminMode();
};

const ADMIN_META = {
  overview: ['系统概览', ''],
  users: ['用户与注册', ''],
  domains: ['域名与 DNS', '配置邮件域名、DKIM 签名与 MX/SPF/DMARC 解析检测'],
  queue: ['投递队列', '查看外发邮件投递状态、失败原因与重投任务'],
  notify: ['消息通知', '配置 Bark、企业微信、钉钉、飞书、Telegram 或 Webhook 新邮件推送'],
  backups: ['备份与恢复', '创建 Maildir 备份、查看历史备份与恢复数据'],
};

function openAdminMode() {
  const wasAdmin = state.mode === 'admin';
  state.mode = 'admin';
  cancelMotionClass($('mailView'), 'motion-enter');
  $('mailView').classList.add('hidden');
  $('adminView').classList.remove('hidden');
  $('mailNavScroll').classList.add('hidden');
  closeMobileSidebar();
  renderFolderNav();
  syncShellLayout();
  resetOverviewStatMotion();
  if (!wasAdmin) replayMotionClass($('adminView'), 'motion-enter');
  loadAdminTab();
}
$('adminRefreshBtn').onclick = () => loadAdminTab();

let adminRenderSeq = 0;
let currentAdminRun = { tab: '', seq: 0 };

function applyAdminTableLabels(root = $('adminContent')) {
  root.querySelectorAll('.data-table tbody').forEach((tbody) => {
    const labels = [...tbody.closest('table').querySelectorAll('thead th')].map((th) => th.textContent.trim());
    tbody.querySelectorAll('tr').forEach((tr) => {
      [...tr.children].forEach((td, i) => { if (labels[i] && !td.dataset.label) td.dataset.label = labels[i]; });
    });
  });
}

function reloadAdminTab(tab = state.adminTab) {
  if (state.adminTab !== tab || state.mode !== 'admin') return Promise.resolve();
  return loadAdminTab();
}

function adminRunIsCurrent(ctx) {
  return ctx && state.mode === 'admin' && state.adminTab === ctx.tab && adminRenderSeq === ctx.seq;
}

const adminPending = new Map();
function trackAdminPending(key, promise) {
  if (!promise || typeof promise.then !== 'function') return promise;
  let set = adminPending.get(key);
  if (!set) { set = new Set(); adminPending.set(key, set); }
  set.add(promise);
  const cleanup = () => {
    const current = adminPending.get(key);
    if (!current || !current.has(promise)) return;
    current.delete(promise);
    if (!current.size) adminPending.delete(key);
  };
  promise.then(cleanup, cleanup);
  return promise;
}
function hasAdminPending(key) {
  const set = adminPending.get(key);
  return !!(set && set.size);
}
async function waitForAdminPending(keys) {
  while (true) {
    const waits = [];
    for (const key of keys) {
      const set = adminPending.get(key);
      if (set) for (const promise of set) waits.push(promise.catch(() => {}));
    }
    if (!waits.length) return;
    await Promise.all(waits);
  }
}

function loadAdminTab() {
  const seq = ++adminRenderSeq;
  const requestedTab = state.adminTab;
  if (requestedTab !== 'overview') resetOverviewStatMotion();
  const ctx = { tab: requestedTab, seq };
  document.querySelectorAll('.admin-tab').forEach((b) => b.classList.toggle('active', b.dataset.atab === state.adminTab));
  const meta = ADMIN_META[state.adminTab] || ADMIN_META.overview;
  $('adminPageTitle').textContent = meta[0];
  const desc = meta[1] || '';
  $('adminPageDesc').textContent = desc;
  $('adminPageDesc').classList.toggle('hidden', !desc);
  const content = $('adminContent');
  content.classList.add('admin-content-loading');
  content.setAttribute('aria-busy', 'true');
  if (!content.children.length) {
    content.innerHTML = '<div class="card admin-loading-card"><span class="loading-spinner"></span><span>正在加载…</span></div>';
  }
  const map = { overview: renderAdminOverview, users: renderAdminUsers, domains: renderAdminDomains, queue: renderAdminQueue, notify: renderAdminNotify, backups: renderAdminBackups };
  currentAdminRun = ctx;
  return Promise.resolve((map[requestedTab] || renderAdminOverview)(ctx)).finally(() => {
    if (state.adminTab !== requestedTab || seq !== adminRenderSeq) return;
    content.classList.remove('admin-content-loading');
    content.removeAttribute('aria-busy');
    applyAdminTableLabels(content);
  });
}

function adminErr(e) {
  resetOverviewStatMotion();
  const content = $('adminContent');
  content.classList.remove('admin-content-loading');
  content.removeAttribute('aria-busy');
  content.innerHTML = `<div class="card admin-error-card" role="alert"><p class="danger-text">加载失败：${esc(e.message)}</p><button type="button" class="btn ghost sm" id="adminRetryBtn">重新加载</button></div>`;
  $('adminRetryBtn').onclick = () => loadAdminTab();
}

async function renderAdminOverview(ctx = currentAdminRun) {
  try {
    await waitForPendingBackupSettingsSave();
    const [s, backupSettings] = await Promise.all([
      api('/api/admin/stats'),
      api('/api/admin/backup-settings'),
    ]);
    if (!adminRunIsCurrent(ctx)) return;
    $('adminContent').innerHTML = `
      <div class="stat-grid">
        <div class="stat-card" data-stat="users"><div class="stat-label">邮箱账户</div><div class="stat-value">${s.users}</div></div>
        <div class="stat-card" data-stat="domains"><div class="stat-label">邮件域名</div><div class="stat-value">${s.domains}</div></div>
        <div class="stat-card" data-stat="messages"><div class="stat-label">索引邮件</div><div class="stat-value">${s.messages}</div></div>
        <div class="stat-card" data-stat="queue_pending"><div class="stat-label">外发队列</div><div class="stat-value">${s.queue_pending}</div>${Number(s.queue_failed || 0) > 0 ? `<div class="stat-sub danger-text">${s.queue_failed} 封投递失败</div>` : ''}</div>
      </div>
      <div class="card">
        <div class="card-head"><div><h3>运行配置</h3><p class="muted small" style="margin:4px 0 0">以下为服务器当前配置值；TLS / DKIM 标签仅表示配置是否齐备，不代表 SMTP / IMAP 连通性或实时投递探测结果。</p></div></div>
        <div class="kv-grid">
          <div class="kv-row"><span>服务主机名</span><strong>${esc(s.hostname)}</strong></div>
          <div class="kv-row"><span>TLS / STARTTLS 证书</span><span class="tag ${s.tls_enabled ? 'green' : 'amber'}">${s.tls_enabled ? '已配置' : '未配置'}</span></div>
          <div class="kv-row"><span>DKIM 签名</span><span class="tag ${s.dkim_enabled ? 'green' : 'amber'}">${s.dkim_enabled ? '已配置' : '未配置'}</span></div>
          <div class="kv-row"><span>智能中继 (RELAY_HOST)</span><strong>${s.relay_host ? esc(s.relay_host) : '直连对方 MX'}</strong></div>
        </div>
        <div class="backup-policy-section">
          <div class="backup-policy-section-head">
            <h4>自动备份策略</h4>
            <span class="muted small">保存后重新计算下一次自动备份时间</span>
          </div>
          ${backupSettingsEditorHTML(backupSettings, {
            interval: 'admOverviewBackupIntervalValue',
            unit: 'admOverviewBackupIntervalUnit',
            keep: 'admOverviewBackupKeep',
            save: 'admOverviewSaveBackupSettingsBtn',
          })}
        </div>
      </div>
      <div class="card">
        <h3>邮件客户端接入信息</h3>
        <div class="kv-grid">
          <div class="kv-row"><span>SMTP 发信端口</span><strong>25 (MTA) / 587 (STARTTLS 提交)</strong></div>
          <div class="kv-row"><span>IMAP 收信端口</span><strong>143 (STARTTLS) / 993 (SSL/TLS)</strong></div>
          <div class="kv-row"><span>Webmail 入口</span><strong>${esc(location.origin)}</strong></div>
        </div>
        <p class="muted small">客户端登录用户名为完整邮箱地址。若启用 TLS 证书，客户端请开启 SSL/TLS 或 STARTTLS。</p>
      </div>`;
    applyOverviewStatMotion($('adminContent'), {
      users: Number(s.users), domains: Number(s.domains), messages: Number(s.messages), queue_pending: Number(s.queue_pending),
    });
    bindBackupSettingsEditor($('adminContent'), backupSettings, ctx);
  } catch (e) { if (adminRunIsCurrent(ctx)) adminErr(e); }
}

function regInviteUsageText(reg) {
  if (!reg || !reg.invite_code) return '当前未启用邀请码（留空则不校验邀请码）；设置邀请码后“单码可用次数”才会生效。';
  const used = Number(reg.invite_used || 0);
  const limit = Number(reg.invite_limit || 0);
  if (limit > 0) return `当前邀请码已用 ${used} / ${limit} 人，剩余 ${reg.invite_remaining ?? Math.max(0, limit - used)} 人。`;
  return `当前邀请码已用 ${used} 人，当前不限可用次数。`;
}

async function renderAdminUsers(ctx = currentAdminRun) {
  try {
    await waitForAdminPending(['registrationWrite', 'batchDomains', 'domainRegistration']);
    if (!adminRunIsCurrent(ctx)) return;
    const [users, reg, allDomains] = await Promise.all([api('/api/admin/users'), api('/api/admin/registration'), api('/api/admin/domains')]);
    if (!adminRunIsCurrent(ctx)) return;
    $('adminContent').innerHTML = `
      <div class="card">
        <div class="card-head"><h3>自助注册限制</h3><span class="muted small">是否开放注册只由「域名与 DNS」中勾选的域名决定</span></div>
        <div class="reg-settings-grid">
          <section class="reg-settings-group">
            <div class="reg-settings-group-head">
              <strong>邀请码</strong>
              <span class="muted small">留空不启用</span>
            </div>
            <div class="reg-invite-row">
              <div class="reg-field reg-invite-code-field">
                <label class="reg-field-label" for="regInvite">邀请码</label>
                <div class="reg-invite-input-row">
                  <input id="regInvite" type="text" maxlength="64" autocomplete="off" placeholder="留空则不需要邀请码" value="${esc(reg.invite_code || '')}">
                  <button id="regCopyInviteBtn" class="copy-btn" type="button" aria-label="复制邀请码">复制</button>
                </div>
              </div>
              <button id="regGenInviteBtn" class="btn ghost reg-invite-gen-btn" type="button">随机生成</button>
              <label class="reg-field reg-invite-uses-field">
                <span class="reg-field-label">单码可用次数（0 不限）</span>
                <input id="regInviteLimit" type="number" min="0" max="100000" step="1" value="${reg.invite_limit ?? 0}">
              </label>
            </div>
            <p id="regInviteUsage" class="muted small reg-usage-text">${regInviteUsageText(reg)}</p>
          </section>
          <section class="reg-settings-group">
            <div class="reg-settings-group-head">
              <strong>人数上限与审核</strong>
              <span class="muted small">独立于邀请码</span>
            </div>
            <div class="reg-account-row">
              <label class="reg-field reg-max-users-field">
                <span class="reg-field-label">用户总数上限（0 不限）</span>
                <input id="regMaxUsers" type="number" min="0" step="1" value="${reg.max_users ?? 0}">
              </label>
              <label class="check-label reg-approval-label"><input type="checkbox" id="regApproval" ${reg.approval_required ? 'checked' : ''}> 注册后需管理员审核</label>
              <button id="admSaveRegBtn" class="btn primary reg-save-btn" type="button">保存注册设置</button>
            </div>
          </section>
        </div>
        <div class="form-row" style="margin-top:12px">
          <span id="regOpenDomainsSummary" class="muted small">当前开放注册的域名：${(allDomains || []).filter((d) => d.registration_enabled).map((d) => esc(d.name)).join('、') || '无（登录页仍可进入注册，提交时提示未开放）'}</span>
          <div class="spacer"></div>
          <button id="regOpenAllBtn" class="btn ghost sm">全部域名开放注册</button>
          <button id="regCloseAllBtn" class="btn ghost sm">全部关闭</button>
        </div>
        <p class="muted small" style="margin:8px 0 0">单码可用次数指同一个邀请码可成功注册的人数，0 表示不限；随机生成会立即保存并替换当前邀请码。限制：邮箱前缀 3-32 位，禁用 admin/postmaster 等保留名；密码至少 8 位且含字母和数字；同一 IP 每小时最多创建 3 个账号。</p>
      </div>
      <div class="card">
        <div class="card-head"><h3>创建新邮箱用户</h3></div>
        <div class="form-row">
          <input id="admNewEmail" type="email" placeholder="user@example.com">
          <input id="admNewPass" type="password" placeholder="初始密码（至少 8 位）">
          <label class="check-label"><input type="checkbox" id="admNewAdmin"> 管理员</label>
          <button id="admCreateUserBtn" class="btn primary">创建用户</button>
        </div>
      </div>
      <div class="card">
        <div class="card-head"><h3>现有用户（${users.length}）</h3></div>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>邮箱</th><th>角色 / 状态</th><th>用量 / 配额</th><th>邮件数</th><th style="text-align:right">操作</th></tr></thead>
          <tbody>${users.map((u) => `<tr>
            <td><strong>${esc(u.email)}</strong></td>
            <td><span class="tag ${u.is_admin ? 'blue' : ''}">${u.is_admin ? '管理员' : '普通用户'}</span>
              ${u.status === 'pending' ? '<span class="tag amber">待审核</span>' : u.status === 'disabled' ? '<span class="tag red">已禁用</span>' : '<span class="tag green">正常</span>'}</td>
            <td class="usage-cell"><span class="usage-quota mono tabular">${formatBytes(u.used_bytes)} / ${formatBytes(u.quota_bytes)}</span><span class="progress-mini"><div style="width:${Math.min(100, (u.used_bytes / u.quota_bytes) * 100)}%"></div></span></td>
            <td class="tabular">${u.message_count || 0}</td>
            <td style="text-align:right;white-space:nowrap">
              ${u.status === 'pending' ? `<button class="btn primary sm" data-approve-user="${esc(u.email)}">通过</button>` : ''}
              ${u.email !== state.account && u.status !== 'pending' ? `<button class="btn ghost sm" data-toggle-user="${esc(u.email)}" data-status="${u.status || 'active'}">${u.status === 'disabled' ? '启用' : '禁用'}</button>` : ''}
              <button class="btn ghost sm" data-edit-user="${esc(u.email)}" data-admin="${u.is_admin ? 1 : 0}" data-quota="${Math.round((u.quota_bytes || 0) / 1048576)}">管理</button>
              ${u.email !== state.account ? `<button class="btn danger sm" data-del-user="${esc(u.email)}">删除</button>` : ''}
            </td>
          </tr>`).join('') || '<tr><td colspan="5" class="muted">尚无用户。填写上方「创建新邮箱用户」表单并点击「创建用户」创建第一个账号。</td></tr>'}</tbody>
        </table></div>
      </div>`;
    const readNonNegativeInt = (input, label, max) => {
      const raw = input.value.trim();
      if (raw === '') {
        toast(`${label}不能为空；如需不限请明确填 0`, 'error');
        input.focus();
        return null;
      }
      const value = Number(raw);
      if (!Number.isSafeInteger(value) || value < 0 || (max !== undefined && value > max)) {
        toast(max !== undefined ? `${label}需为 0-${max} 的整数（0 表示不限）` : `${label}需为非负整数（0 表示不限）`, 'error');
        input.focus();
        return null;
      }
      return value;
    };
    const summaryEl = $('regOpenDomainsSummary');
    const updateOpenDomainsSummary = () => {
      if (!adminRunIsCurrent(ctx) || (summaryEl && summaryEl.isConnected === false)) return;
      const names = (allDomains || []).filter((d) => d.registration_enabled).map((d) => d.name).join('、');
      if (summaryEl) summaryEl.textContent = `当前开放注册的域名：${names || '无（登录页仍可进入注册，提交时提示未开放）'}`;
    };
    let regFormVersion = 0;
    $('regInvite').oninput = () => { regFormVersion++; };
    $('regInviteLimit').oninput = () => { regFormVersion++; };
    $('regMaxUsers').oninput = () => { regFormVersion++; };
    $('regApproval').onchange = () => { regFormVersion++; };
    const lockInviteEditing = (otherButtonId) => {
      ['regInvite', 'regInviteLimit', 'regCopyInviteBtn'].forEach((id) => { const el = $(id); if (el) el.disabled = true; });
      const other = $(otherButtonId);
      if (other) other.disabled = true;
    };
    const unlockInviteEditing = (otherButtonId) => {
      ['regInvite', 'regInviteLimit', 'regCopyInviteBtn'].forEach((id) => { const el = $(id); if (el) el.disabled = false; });
      const other = $(otherButtonId);
      if (other) other.disabled = false;
    };
    bindCopyButton($('regCopyInviteBtn'), () => $('regInvite').value.trim(), '邀请码');
    $('admSaveRegBtn').onclick = () => {
      const btn = $('admSaveRegBtn');
      if ((btn.__asyncState && btn.__asyncState.busy) || hasAdminPending('registrationWrite')) return;
      const inviteLimit = readNonNegativeInt($('regInviteLimit'), '单码可用次数', 100000);
      if (inviteLimit === null) return;
      const maxUsers = readNonNegativeInt($('regMaxUsers'), '用户总数上限');
      if (maxUsers === null) return;
      const inviteCode = $('regInvite').value.trim();
      const payload = {
        approval_required: $('regApproval').checked,
        invite_code: inviteCode,
        invite_limit: inviteCode ? inviteLimit : 0,
        max_users: maxUsers,
      };
      const requestVersion = regFormVersion;
      let editedDuringSave = false;
      lockInviteEditing('regGenInviteBtn');
      const task = runAsyncAction(btn, {
        idleText: '保存注册设置',
        pendingText: '保存中…',
        successText: '✓ 已保存',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: async () => {
          await api('/api/admin/registration', { method: 'PUT', body: payload });
          return api('/api/admin/registration');
        },
        onSuccess: (saved) => {
          const actual = saved || {};
          editedDuringSave = regFormVersion !== requestVersion;
          reg.invite_code = actual.invite_code != null ? String(actual.invite_code) : payload.invite_code;
          reg.invite_limit = actual.invite_limit != null ? Number(actual.invite_limit) : payload.invite_limit;
          reg.invite_used = actual.invite_used != null ? Number(actual.invite_used) : Number(reg.invite_used || 0);
          reg.invite_remaining = actual.invite_remaining !== undefined ? actual.invite_remaining : reg.invite_remaining;
          reg.max_users = actual.max_users != null ? Number(actual.max_users) : payload.max_users;
          reg.approval_required = actual.approval_required != null ? !!actual.approval_required : payload.approval_required;
          $('regInvite').value = reg.invite_code;
          $('regInviteLimit').value = String(reg.invite_limit);
          $('regInviteUsage').textContent = regInviteUsageText(reg);
        },
        successMessage: () => editedDuringSave ? '注册设置已保存；保存期间的新输入尚未保存' : '注册设置已保存',
        successAnnouncement: () => editedDuringSave ? '注册设置已保存；新输入尚未保存' : '注册设置已保存',
      });
      trackAdminPending('registrationWrite', task);
      task.finally(() => {
        if (adminRunIsCurrent(ctx)) unlockInviteEditing('regGenInviteBtn');
      });
    };
    $('regGenInviteBtn').onclick = async () => {
      const btn = $('regGenInviteBtn');
      if ((btn.__asyncState && btn.__asyncState.busy) || btn.__confirming || hasAdminPending('registrationWrite')) return;
      const limitInput = $('regInviteLimit');
      const uses = readNonNegativeInt(limitInput, '单码可用次数', 100000);
      if (uses === null) return;
      btn.__confirming = true;
      let confirmed = true;
      try {
        if (reg.invite_code) {
          confirmed = await confirmBox(
            '生成并替换邀请码',
            `继续将立即生成并保存一个 12 位新邀请码（单码可用次数 ${uses === 0 ? '不限' : uses + ' 人'}），当前邀请码会立刻失效，旧码的已用份数不会保留。确定继续吗？`,
            '生成并替换'
          );
        }
      } finally { btn.__confirming = false; }
      if (!confirmed || hasAdminPending('registrationWrite')) return;
      lockInviteEditing('admSaveRegBtn');
      const task = runAsyncAction(btn, {
        idleText: '随机生成',
        pendingText: '生成中…',
        successText: '✓ 已生成',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: () => api('/api/admin/registration/invite', { method: 'POST', body: { uses } }),
        onSuccess: (generated) => {
          $('regInvite').value = generated.invite_code;
          limitInput.value = String(generated.invite_limit);
          reg.invite_code = generated.invite_code;
          reg.invite_limit = generated.invite_limit;
          reg.invite_used = generated.invite_used != null ? Number(generated.invite_used) : 0;
          reg.invite_remaining = generated.invite_remaining;
          $('regInviteUsage').textContent = regInviteUsageText({
            invite_code: generated.invite_code,
            invite_limit: generated.invite_limit,
            invite_used: reg.invite_used,
            invite_remaining: generated.invite_remaining,
          });
        },
        successMessage: '邀请码已生成并保存',
        successAnnouncement: '邀请码已生成并保存',
      });
      trackAdminPending('registrationWrite', task);
      task.finally(() => {
        if (adminRunIsCurrent(ctx)) unlockInviteEditing('admSaveRegBtn');
      });
    };
    async function setAllDomainsRegistration(open, btn) {
      if (!allDomains.length) { toast('尚未添加任何域名', 'warn'); return; }
      if (!btn || hasAdminPending('batchDomains')) return;
      const otherBtn = $(open ? 'regCloseAllBtn' : 'regOpenAllBtn');
      if (otherBtn) otherBtn.disabled = true;
      let succeeded = 0;
      const total = allDomains.length;
      const task = runAsyncAction(btn, {
        idleText: open ? '全部域名开放注册' : '全部关闭',
        pendingText: open ? '正在开放…' : '正在关闭…',
        successText: '✓ 已完成',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: async () => {
          for (const d of allDomains) {
            try {
              await api('/api/admin/domains/' + encodeURIComponent(d.name), { method: 'PATCH', body: { registration_enabled: open } });
              d.registration_enabled = open;
              succeeded++;
              updateOpenDomainsSummary();
            } catch (err) {
              const detail = err && err.message ? err.message : '请求失败';
              if (succeeded > 0) throw new Error(`已更新 ${succeeded} / ${total} 个域名，其余更新失败：${detail}`);
              throw err;
            }
          }
          return succeeded;
        },
        successMessage: open ? '已全部开放域名注册' : '已全部关闭域名注册；登录页仍可进入注册，但提交时会提示该域名未开放',
        successAnnouncement: open ? '已全部开放域名注册' : '已全部关闭域名注册',
      });
      trackAdminPending('batchDomains', task);
      task.finally(() => {
        if (adminRunIsCurrent(ctx) && otherBtn) otherBtn.disabled = false;
      });
    }
    $('regOpenAllBtn').onclick = () => setAllDomainsRegistration(true, $('regOpenAllBtn'));
    $('regCloseAllBtn').onclick = () => setAllDomainsRegistration(false, $('regCloseAllBtn'));
    document.querySelectorAll('[data-approve-user]').forEach((btn) => {
      btn.onclick = async () => {
        try {
          await api('/api/admin/users/' + encodeURIComponent(btn.dataset.approveUser), { method: 'PATCH', body: { status: 'active' } });
          toast('已通过审核');
          reloadAdminTab('users');
        } catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-toggle-user]').forEach((btn) => {
      btn.onclick = async () => {
        const next = btn.dataset.status === 'disabled' ? 'active' : 'disabled';
        try {
          await api('/api/admin/users/' + encodeURIComponent(btn.dataset.toggleUser), { method: 'PATCH', body: { status: next } });
          toast(next === 'disabled' ? '账号已禁用' : '账号已启用');
          reloadAdminTab('users');
        } catch (e) { toast(e.message, 'error'); }
      };
    });
    $('admCreateUserBtn').onclick = async () => {
      try {
        await api('/api/admin/users', { method: 'POST', body: { email: $('admNewEmail').value.trim(), 'password': $('admNewPass').value, is_admin: $('admNewAdmin').checked } });
        toast('用户创建成功');
        reloadAdminTab('users');
      } catch (e) { toast(e.message, 'error'); }
    };
    document.querySelectorAll('[data-del-user]').forEach((btn) => {
      btn.onclick = async () => {
        const em = btn.dataset.delUser;
        if (!(await confirmBox('删除邮箱账户', `将永久删除账户 ${em} 及其所有邮件文件，确定吗？`, '永久删除'))) return;
        try { await api('/api/admin/users/' + encodeURIComponent(em), { method: 'DELETE' }); toast('用户已删除'); reloadAdminTab('users'); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-edit-user]').forEach((btn) => {
      btn.onclick = async () => {
        const em = btn.dataset.editUser;
        const vals = await formDialog({
          title: '管理用户 ' + em,
          text: '密码留空则保持不变。',
          okText: '保存修改',
          fields: [
            { label: '重置密码（留空不改）', type: 'password', placeholder: '至少 8 位' },
            { label: '邮箱配额 (MB)', type: 'number', value: btn.dataset.quota },
            { label: '管理员权限', type: 'checkbox', value: btn.dataset.admin === '1' },
          ],
        });
        if (!vals) return;
        const quotaRaw = String(vals[1] ?? '').trim();
        const quotaMB = Number(quotaRaw);
        if (!quotaRaw || !Number.isSafeInteger(quotaMB) || quotaMB <= 0 || quotaMB > Math.floor(Number.MAX_SAFE_INTEGER / 1048576)) {
          toast('邮箱配额需为大于 0 的整数 MB，且不能超过服务端 int64 字节范围', 'error');
          return;
        }
        try {
          await api('/api/admin/users/' + encodeURIComponent(em), {
            method: 'PATCH',
            body: { 'password': vals[0] || '', quota_mb: quotaMB, is_admin: !!vals[2] },
          });
          toast('用户信息已更新');
          reloadAdminTab('users');
        } catch (e) { toast(e.message, 'error'); }
      };
    });
  } catch (e) { if (adminRunIsCurrent(ctx)) adminErr(e); }
}

async function renderAdminDomains(ctx = currentAdminRun) {
  try {
    await waitForAdminPending(['batchDomains', 'domainRegistration']);
    if (!adminRunIsCurrent(ctx)) return;
    const domains = await api('/api/admin/domains');
    if (!adminRunIsCurrent(ctx)) return;
    $('adminContent').innerHTML = `
      <div class="card">
        <div class="card-head"><h3>添加邮件域名</h3></div>
        <div class="form-row">
          <input id="admNewDomain" placeholder="example.com">
          <button id="admAddDomainBtn" class="btn primary">添加域名</button>
        </div>
        <p class="muted small" style="margin-bottom:0">提示：新建域名后，请点击「DNS 解析指引」配置 MX、SPF、DKIM 与 DMARC 记录。</p>
      </div>
      <div class="card">
        <div class="card-head"><h3>已配置域名（${domains.length}）</h3></div>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>域名</th><th>账户数</th><th>DKIM</th><th>开放注册</th><th>添加时间</th><th style="text-align:right">操作</th></tr></thead>
          <tbody>${domains.map((d) => `<tr>
            <td><strong>${esc(d.name)}</strong></td>
            <td>${d.user_count}</td>
            <td>${d.dkim_enabled ? `<span class="tag green">已生成</span><div class="muted small mono">${esc(d.dkim_selector || 'mailgo')}._domainkey</div>` : '<span class="tag amber">未生成</span>'}</td>
            <td><label class="check-label"><input type="checkbox" data-reg-domain="${esc(d.name)}" ${d.registration_enabled ? 'checked' : ''}> 允许</label></td>
            <td style="white-space:nowrap">${formatDateYMD(d.created_at)}</td>
            <td style="text-align:right;white-space:nowrap">
              <button class="btn ghost sm" data-dns="${esc(d.name)}">DNS 指引</button>
              <button class="btn ghost sm" data-check-dns="${esc(d.name)}">检测解析</button>
              <button class="btn ghost sm" data-dkim="${esc(d.name)}">${d.dkim_enabled ? '轮换 DKIM' : '生成 DKIM'}</button>
              <button class="btn danger sm" data-del-domain="${esc(d.name)}">删除</button>
            </td>
          </tr>`).join('') || '<tr><td colspan="6" class="muted">尚无域名。在上方输入域名并点击「添加域名」。</td></tr>'}</tbody>
        </table></div>
      </div>
      <div id="dnsCheckBox"></div>
      <div id="dnsGuideBox"></div>`;
    $('admAddDomainBtn').onclick = async () => {
      try { await api('/api/admin/domains', { method: 'POST', body: { domain: $('admNewDomain').value.trim() } }); toast('域名已添加'); reloadAdminTab('domains'); }
      catch (e) { toast(e.message, 'error'); }
    };
    document.querySelectorAll('[data-del-domain]').forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmBox('删除域名', '删除域名不会删除已有用户，但可能无法继续接收发往该域名的邮件。确定删除吗？', '删除'))) return;
        try { await api('/api/admin/domains/' + encodeURIComponent(btn.dataset.delDomain), { method: 'DELETE' }); reloadAdminTab('domains'); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-dns]').forEach((btn) => {
      btn.onclick = () => showDNSGuide(btn.dataset.dns, ctx);
    });
    document.querySelectorAll('[data-check-dns]').forEach((btn) => {
      btn.onclick = () => showDNSCheck(btn.dataset.checkDns);
    });
    document.querySelectorAll('[data-dkim]').forEach((btn) => {
      btn.onclick = async () => {
        const domain = btn.dataset.dkim;
        if (!(await confirmBox('生成 DKIM 密钥', `将为 ${domain} 生成新的 2048 位 RSA 密钥并替换旧密钥，旧 DNS 记录需同步更新。确定继续吗？`, '生成'))) return;
        try {
          await api('/api/admin/domains/' + encodeURIComponent(domain) + '/dkim', { method: 'POST', body: { selector: 'mailgo' } });
          toast('DKIM 密钥已生成，请将新的 TXT 记录添加到 DNS');
          await reloadAdminTab('domains');
          await showDNSGuide(domain);
          $('dnsGuideBox').scrollIntoView({ behavior: 'smooth', block: 'start' });
        } catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-reg-domain]').forEach((el) => {
      let committed = !!el.checked;
      let pending = false;
      el.onchange = async () => {
        if (pending || hasAdminPending('domainRegistration')) {
          el.checked = committed;
          return;
        }
        const next = !!el.checked;
        const domain = el.dataset.regDomain;
        pending = true;
        el.disabled = true;
        el.setAttribute('aria-busy', 'true');
        el.classList.add('is-busy');
        const isCurrent = () => adminRunIsCurrent(ctx) && el.isConnected !== false;
        const request = api('/api/admin/domains/' + encodeURIComponent(domain), { method: 'PATCH', body: { registration_enabled: next } });
        trackAdminPending('domainRegistration', request);
        try {
          await request;
          committed = next;
          if (isCurrent()) {
            el.checked = committed;
            toast(committed
              ? '已允许该域名注册，登录页已可注册该域名邮箱'
              : '已关闭该域名注册（关闭后登录页仍可进入注册，但提交时提示未开放）');
            announce(committed ? `已允许 ${domain} 注册` : `已关闭 ${domain} 注册`);
          }
        } catch (e) {
          if (isCurrent()) {
            el.checked = committed;
            toast(e.message, 'error');
            announce(`${domain} 开放注册更新失败：${e.message}`);
          }
        } finally {
          pending = false;
          if (isCurrent()) {
            el.disabled = false;
            el.removeAttribute('aria-busy');
            el.classList.remove('is-busy');
          }
        }
      };
    });
    if (domains.length) await showDNSGuide(domains[0].name, ctx);
  } catch (e) { if (adminRunIsCurrent(ctx)) adminErr(e); }
}

async function showDNSGuide(domain, ctx) {
  const box = $('dnsGuideBox');
  if (!box) return;
  if (!box.dataset) box.dataset = {};
  const seq = (Number(box.dataset.dnsSeq) || 0) + 1;
  box.dataset.dnsSeq = String(seq);
  const isCurrent = () => (!ctx || typeof adminRunIsCurrent !== 'function' || adminRunIsCurrent(ctx))
    && $('dnsGuideBox') === box && String(box.dataset.dnsSeq) === String(seq);
  try {
    const data = await api('/api/admin/dns?domain=' + encodeURIComponent(domain));
    if (!isCurrent()) return;
    box.innerHTML = `<div class="card">
      <div class="card-head"><h3>${esc(domain)} 的 DNS 解析指引</h3><span class="muted small">点击记录值即可复制</span></div>
      ${data.records.map((r, i) => `<div class="dns-record">
        <div class="dns-record-head">
          <div class="dns-record-meta"><span class="tag blue">${esc(r.type)}</span><code>${esc(r.host)}</code><span class="muted small">${esc(r.note || '')}</span></div>
          <button type="button" id="dnsCopy${i}" class="copy-btn" aria-label="复制记录值">复制</button>
        </div>
        <div class="dns-code" id="dnsVal${i}" title="点击复制">${esc(r.value)}</div>
      </div>`).join('')}
    </div>`;
    data.records.forEach((r, i) => {
      const copyBtn = $(`dnsCopy${i}`);
      bindCopyButton(copyBtn, () => r.value, '记录值');
      $(`dnsVal${i}`).onclick = () => copyBtn.onclick();
    });
  } catch (e) {
    if (!isCurrent()) return;
    toast(e.message, 'error');
  }
}

async function showDNSCheck(domain) {
  const box = $('dnsCheckBox');
  box.innerHTML = `<div class="card"><div class="card-head"><h3>${esc(domain)} 的 DNS 解析检测</h3><span class="muted small">正在查询 DNS…</span></div></div>`;
  try {
    const data = await api('/api/admin/dns/check?domain=' + encodeURIComponent(domain));
    const s = data.summary || {};
    const checkedRaw = data.checked_at ? String(data.checked_at).trim() : '';
    const checkedTime = checkedRaw ? (formatDateFull(checkedRaw) || checkedRaw) : '';
    const checkedLabel = checkedTime ? `本次检测：${checkedTime}` : '本次检测已完成';
    const statusTag = { ok: '<span class="tag green">通过</span>', warn: '<span class="tag amber">警告</span>', fail: '<span class="tag red">未通过</span>' };
    box.innerHTML = `<div class="card">
      <div class="card-head">
        <h3>${esc(domain)} 的 DNS 解析检测</h3>
        <span class="muted small tabular">通过 ${s.ok || 0} · 警告 ${s.warn || 0} · 未通过 ${s.fail || 0} · ${esc(checkedLabel)}</span>
      </div>
      <p class="muted small" style="margin:0 0 10px">检测范围：MX、A/AAAA、SPF、DKIM、DMARC。结果为本次实时 DNS 查询，不保存历史记录。</p>
      <div class="dns-check-list">${(data.items || []).map((it) => `<div class="dns-check-item">
        <div class="head">${statusTag[it.status] || ''}<strong>${esc(it.label)}</strong><span class="muted small">${esc(it.detail || '')}</span></div>
        ${it.expected ? `<div class="found">期望：${esc(it.expected)}</div>` : ''}
        ${(it.found && it.found.length) ? `<div class="found">实际：${it.found.map((v) => esc(v)).join('<br>')}</div>` : ''}
      </div>`).join('')}</div>
    </div>`;
  } catch (e) {
    box.innerHTML = '';
    toast(e.message, 'error');
  }
}

async function renderAdminQueue(ctx = currentAdminRun) {
  try {
    const data = await api('/api/admin/queue?limit=100');
    const st = Object.assign({ pending: 0, retrying: 0, in_progress: 0, failed: 0, partial: 0, delivered: 0, unknown: 0 }, data.stats || {});
    const items = data.items || [];
    if (!adminRunIsCurrent(ctx)) return;
    $('adminContent').innerHTML = `
      <div class="stat-grid">
        <div class="stat-card"><div class="stat-label">等待投递 / 重试</div><div class="stat-value">${st.pending + st.retrying}</div></div>
        <div class="stat-card"><div class="stat-label">正在投递</div><div class="stat-value">${st.in_progress}</div></div>
        <div class="stat-card"><div class="stat-label">投递成功</div><div class="stat-value">${st.delivered}</div></div>
        <div class="stat-card"><div class="stat-label">部分完成（含拒收）</div><div class="stat-value">${st.partial}</div></div>
        <div class="stat-card"><div class="stat-label">投递失败</div><div class="stat-value">${st.failed}</div></div>
        <div class="stat-card"><div class="stat-label">历史结果未知</div><div class="stat-value">${st.unknown}</div></div>
      </div>
      <div class="card">
        <div class="card-head"><h3>外发队列详情</h3><span class="muted small">后台每 15 秒自动轮询，新提交邮件会立即唤醒投递</span></div>
        <p class="muted small" style="margin:0 0 10px">若反复出现 <code>i/o timeout</code> 或连接失败，通常是服务器/云厂商封禁了 25 端口出站，请在部署环境配置 <code>RELAY_HOST</code>（587 中继）后重试。</p>
        <div class="table-wrap"><table class="data-table queue-table">
          <thead><tr><th>ID</th><th>发件人 → 收件人</th><th class="queue-status-col">状态</th><th>重试次数 / 最后错误</th><th class="queue-actions-col" style="text-align:right">操作</th></tr></thead>
          <tbody>${items.map((q) => {
            const outcome = q.in_progress ? 'processing' : (q.outcome || 'unknown');
            const statusTags = {
              pending: '<span class="tag amber">排队中</span>',
              processing: '<span class="tag blue">投递中</span>',
              retrying: '<span class="tag amber">等待重试</span>',
              delivered: '<span class="tag green">已投递</span>',
              partial: '<span class="tag amber">部分完成</span>',
              failed: '<span class="tag red">投递失败</span>',
              unknown: '<span class="tag">历史结果未知</span>',
            };
            const statusTag = statusTags[outcome] || statusTags.unknown;
            const nextHint = (outcome === 'pending' || outcome === 'retrying') && q.last_error && q.next_attempt_at ? `<div class="muted small">下次重试：${esc(formatDateFull(q.next_attempt_at))}</div>` : '';
            const recipients = (q.original_recipients && q.original_recipients.length) ? q.original_recipients : (q.recipients || []);
            return `<tr>
            <td class="queue-id mono tabular" data-label="ID">#${q.id}</td>
            <td class="queue-route mono" data-label="发件人 → 收件人"><div class="queue-route-values"><div>${esc(q.sender)}</div><div class="muted small">→ ${esc(recipients.join(', '))}</div></div></td>
            <td class="queue-status" data-label="状态"><div class="queue-status-values">${statusTag}${nextHint}</div></td>
            <td class="queue-error" data-label="重试次数 / 最后错误"><div class="queue-error-values"><div class="queue-attempts mono tabular">${q.attempts} 次</div><div class="muted small queue-error-detail">${esc(q.last_error || '—')}</div></div></td>
            <td class="queue-actions" data-label="操作">
              ${q.can_retry ? `<button class="btn ghost sm" data-retry-q="${q.id}">重投</button>` : ''}
              ${q.in_progress ? '' : `<button class="btn danger sm" data-del-q="${q.id}">删除</button>`}
            </td>
          </tr>`;
          }).join('') || '<tr><td colspan="5" class="muted">外发队列为空。点击「返回邮箱」写邮件，新提交的邮件会显示在这里。</td></tr>'}</tbody>
        </table></div>
      </div>`;
    document.querySelectorAll('[data-retry-q]').forEach((btn) => {
      btn.onclick = async () => {
        try { await api(`/api/admin/queue/${btn.dataset.retryQ}/retry`, { method: 'POST' }); toast('已加入立即投递队列'); setTimeout(() => { if (state.mode === 'admin' && state.adminTab === 'queue') reloadAdminTab('queue'); }, 600); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-del-q]').forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmBox('移除外发任务', '删除后该邮件将不会继续投递给外部收件人，确定删除吗？', '删除'))) return;
        try { await api('/api/admin/queue/' + btn.dataset.delQ, { method: 'DELETE' }); toast('队列任务已删除'); reloadAdminTab('queue'); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
  } catch (e) { if (adminRunIsCurrent(ctx)) adminErr(e); }
}

async function renderAdminNotify(ctx = currentAdminRun) {
  try {
    await waitForAdminPending(['notify']);
    if (!adminRunIsCurrent(ctx)) return;
    const loaded = await api('/api/admin/notify');
    const channels = [
      { id: 'bark', title: 'Bark', desc: 'iPhone 系统推送', icon: '<path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/>', color: '#f59e0b', fields: ['barkUrl'] },
      { id: 'wecom', title: '企业微信', desc: '推送到企业微信群', icon: '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/><path d="M8 9h8M8 12.5h5"/>', color: '#2aae67', fields: ['wecomUrl'] },
      { id: 'dingtalk', title: '钉钉', desc: '推送到钉钉群', icon: '<path d="M3 11l18-5v12L3 14v-3z"/><path d="M11.6 16.8a3 3 0 1 1-5.8-1.6"/>', color: '#1e88e5', fields: ['dingtalkUrl', 'dingtalkSecret'] },
      { id: 'feishu', title: '飞书', desc: '推送到飞书群', icon: '<path d="M20.24 12.24a6 6 0 0 0-8.49-8.49L5 10.5V19h8.5z"/><line x1="16" y1="8" x2="2" y2="22"/><line x1="17.5" y1="15" x2="9" y2="15"/>', color: '#3370ff', fields: ['feishuUrl', 'feishuSecret'] },
      { id: 'telegram', title: 'Telegram', desc: 'Telegram 机器人推送', icon: '<line x1="22" y1="2" x2="11" y2="13"/><polygon points="22 2 15 22 11 13 2 9 22 2"/>', color: '#2aabee', fields: ['telegramToken', 'telegramChat'] },
      { id: 'webhook', title: 'Webhook', desc: '推送到你自己的服务', icon: '<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>', color: '#8b5cf6', fields: ['webhookUrl'] },
    ];
    const fieldKeys = {
      barkUrl: 'bark_url', feishuUrl: 'feishu_url', feishuSecret: 'feishu_secret',
      telegramToken: 'telegram_token', telegramChat: 'telegram_chat_id',
      webhookUrl: 'webhook_url', wecomUrl: 'wecom_url',
      dingtalkUrl: 'dingtalk_url', dingtalkSecret: 'dingtalk_secret',
    };
    const defaults = Object.fromEntries(channels.map((ch) => [ch.id, ch.title]));
    const optionalFields = new Set(['feishuSecret', 'dingtalkSecret']);
    const sensitiveFields = new Set(['barkUrl', 'feishuUrl', 'feishuSecret', 'telegramToken', 'webhookUrl', 'wecomUrl', 'dingtalkUrl', 'dingtalkSecret']);
    const copyableFields = new Set(['barkUrl', 'feishuUrl', 'webhookUrl', 'wecomUrl', 'dingtalkUrl']);
    const eyeSvg = '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M1 12s4-7 11-7 11 7 11 7-4 7-11 7-11-7-11-7z"/><circle cx="12" cy="12" r="3"/></svg>';
    const fromRow = (row) => ({
      enabled: !!row.enabled,
      provider: row.provider || 'bark',
      name: row.name || '',
      bark_url: row.bark_url || '',
      feishu_url: row.feishu_url || '',
      feishu_secret: row.feishu_secret || '',
      telegram_token: row.telegram_token || '',
      telegram_chat_id: row.telegram_chat_id || '',
      webhook_url: row.webhook_url || '',
      wecom_url: row.wecom_url || '',
      dingtalk_url: row.dingtalk_url || '',
      dingtalk_secret: row.dingtalk_secret || '',
    });
    const pickChannel = (provider, row) => {
      const ch = channels.find((item) => item.id === provider);
      const data = fromRow(row || {});
      if (!row) {
        ch.fields.forEach((id) => { data[fieldKeys[id]] = loaded[fieldKeys[id]] || ''; });
      }
      return { ...data, name: data.name || ch.title };
    };
    const channelRows = Array.isArray(loaded.channels) ? loaded.channels : null;
    const serverDrafts = {};
    channels.forEach((ch) => {
      const row = channelRows ? channelRows.find((item) => item.provider === ch.id) : null;
      if (channelRows && row) {
        serverDrafts[ch.id] = { ...fromRow(row), name: row.name || ch.title };
      } else if (channelRows) {
        serverDrafts[ch.id] = { ...fromRow({}), provider: ch.id, name: ch.title };
      } else {
        const legacyRow = { ...loaded, provider: ch.id, enabled: !!loaded.enabled && (loaded.provider || 'bark') === ch.id, name: (loaded.provider || 'bark') === ch.id ? loaded.name : '' };
        serverDrafts[ch.id] = pickChannel(ch.id, legacyRow);
      }
    });
    const help = {
      bark: '1. 安装 Bark，复制包含设备 Key 的推送地址。\n2. 粘贴到下方 Webhook 地址，保存后发送测试。',
      wecom: '1. 群设置 → 群机器人 → 添加机器人。\n2. 复制机器人 Webhook 地址。\n3. 粘贴到下方 Webhook 地址。',
      dingtalk: '1. 群设置 → 智能群助手 → 添加机器人 → 自定义机器人。\n2. 复制 Webhook 地址，如开启签名校验同时复制密钥。\n3. 粘贴到下方对应输入框。',
      feishu: '1. 群设置 → 群机器人 → 添加机器人 → 自定义机器人。\n2. 复制 Webhook 地址。\n3. 如果开启了「签名校验」，同时复制密钥。',
      telegram: '1. 通过 @BotFather 创建机器人并复制 Bot Token。\n2. 获取你的用户 ID 或群组 ID。\n3. 粘贴到下方 Token 与 Chat ID。',
      webhook: '1. 在你的服务中准备一个接收 POST JSON 的地址。\n2. MailGO 会推送 event、title、text、mailbox、from、subject、preview 字段。',
    };
    let active = loaded.provider || 'bark';
    if (!channels.some((ch) => ch.id === active)) active = 'bark';
    const drafts = {};
    channels.forEach((ch) => { drafts[ch.id] = { ...serverDrafts[ch.id] }; });
    const escapeId = (id) => id.charAt(0).toUpperCase() + id.slice(1);
    const inputId = (id) => 'notify' + escapeId(id);
    const isConfigured = (ch, data) => ch.fields.filter((id) => !optionalFields.has(id)).every((id) => !!data[fieldKeys[id]]);
    const cardsHtml = () => channels.map((ch) => {
      const data = drafts[ch.id];
      return `<div class="notify-channel ${ch.id === active ? 'active' : ''}" data-card="${ch.id}">
        <button type="button" class="notify-channel-select" data-channel="${ch.id}" aria-label="编辑 ${esc(ch.title)}">
          <span class="notify-channel-icon" style="background:${ch.color}"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ch.icon}</svg></span>
          <span class="notify-channel-text">
            <strong>${esc(data.name || ch.title)}</strong>
            <small>${data.enabled ? '已启用' : isConfigured(ch, data) ? '已配置 · 未启用' : ch.desc}</small>
          </span>
        </button>
        <label class="notify-switch-row" title="独立启用或停用 ${esc(ch.title)}">
          <input type="checkbox" data-toggle="${ch.id}" ${data.enabled ? 'checked' : ''}>
          <span class="notify-switch"></span>
        </label>
      </div>`;
    }).join('');
    const labels = {
      feishuSecret: '签名密钥', dingtalkSecret: '签名密钥',
      telegramToken: 'Bot Token', telegramChat: 'Chat ID',
    };
    const placeholders = {
      barkUrl: 'https://api.day.app/你的设备Key',
      feishuUrl: 'https://open.feishu.cn/open-apis/bot/v2/hook/...',
      feishuSecret: '没开启签名校验时留空',
      telegramToken: '123456:ABC-DEF...',
      telegramChat: '你的用户 ID 或群组 ID',
      webhookUrl: 'https://example.com/hook',
      wecomUrl: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...',
      dingtalkUrl: 'https://oapi.dingtalk.com/robot/send?access_token=...',
      dingtalkSecret: '没开启签名校验时留空',
    };
    const helpHtml = channels.map((ch) => {
      const isActive = ch.id === active;
      return `<pre class="notify-help${isActive ? ' active' : ''}" data-provider="${ch.id}"${isActive ? '' : ' inert aria-hidden="true"'}>${esc(help[ch.id] || '')}</pre>`;
    }).join('');
    const providerFieldsHtml = channels.map((ch) => {
      const isActive = ch.id === active;
      return `
      <div id="notify${escapeId(ch.id)}Fields" class="notify-provider-fields${isActive ? ' active' : ''}" data-provider="${ch.id}"${isActive ? '' : ' inert aria-hidden="true"'}>
        ${ch.fields.map((id) => {
          const label = labels[id] || 'Webhook 地址';
          const sensitive = sensitiveFields.has(id);
          const type = sensitive ? 'password' : 'text';
          return `<div class="field notify-field">
            <div class="notify-field-head">
              <label for="${inputId(id)}">${label}</label>
              ${copyableFields.has(id) ? `<button type="button" id="notifyCopy${escapeId(id)}" class="copy-btn" aria-label="复制${label}">复制</button>` : ''}
            </div>
            <div class="notify-input-wrap">
              <input id="${inputId(id)}" type="${type}" autocomplete="off" placeholder="${esc(placeholders[id])}">
              ${sensitive ? `<button type="button" id="notifyEye${escapeId(id)}" class="secret-toggle" aria-label="显示${label}" aria-pressed="false">${eyeSvg}</button>` : ''}
            </div>
          </div>`;
        }).join('')}
      </div>`;
    }).join('');
    if (!adminRunIsCurrent(ctx)) return;
    $('adminContent').innerHTML = `
      <div class="card notify-card">
        <div class="card-head">
          <div><h3>新邮件消息通知</h3><p class="muted small" style="margin:4px 0 0">每个渠道独立配置和启停，新邮件可同时推送到多个已启用渠道。</p></div>
          <span id="notifySummary" class="muted small"></span>
        </div>
        <div class="notify-layout">
          <h4 class="notify-section-title">通知渠道</h4>
          <div id="notifyChannelGrid" class="notify-channel-grid">${cardsHtml()}</div>
          <h4 class="notify-section-title">连接信息</h4>
          <div id="notifyHelpStack" class="notify-help-stack">${helpHtml}</div>
          <div class="notify-fields">
            <label class="field">渠道名称<input id="notifyName" maxlength="80" placeholder="通知渠道名称"></label>
            <label class="check-label notify-switch-row"><input type="checkbox" id="notifyEnabled"><span class="notify-switch"></span><span>启用此渠道</span></label>
            <div id="notifyProviderStack" class="notify-provider-stack">${providerFieldsHtml}</div>
          </div>
          <div class="form-row notify-actions">
            <button id="notifyTestBtn" class="btn ghost">测试当前渠道</button>
            <button id="notifyTestAllBtn" class="btn subtle">测试全部已启用</button>
            <button id="notifyDeleteBtn" class="btn danger">清除此渠道</button>
            <button id="notifyCancelBtn" class="btn subtle">撤销修改</button>
            <button id="notifySaveBtn" class="btn primary">保存全部渠道</button>
          </div>
        </div>
      </div>`;

    let notifyEditVersion = 0;
    let notifyActionPending = false;
    const readFormInto = (provider) => {
      const draft = drafts[provider];
      if (!draft) return;
      draft.name = $('notifyName').value.trim();
      draft.enabled = $('notifyEnabled').checked;
      Object.entries(fieldKeys).forEach(([id, key]) => { draft[key] = $(inputId(id)).value.trim(); });
    };
    const setFieldMasked = (id, masked) => {
      if (!sensitiveFields.has(id)) return;
      const input = $(inputId(id));
      const eye = $(`notifyEye${escapeId(id)}`);
      const label = labels[id] || 'Webhook 地址';
      if (input) input.type = masked ? 'password' : 'text';
      if (eye) {
        eye.setAttribute('aria-pressed', masked ? 'false' : 'true');
        eye.setAttribute('aria-label', `${masked ? '显示' : '隐藏'}${label}`);
      }
    };
    const maskAllFields = () => {
      sensitiveFields.forEach((id) => setFieldMasked(id, true));
    };
    const writeFormFrom = (provider) => {
      const draft = drafts[provider];
      if (!draft) return;
      $('notifyName').value = draft.name || defaults[provider] || '';
      $('notifyEnabled').checked = !!draft.enabled;
      Object.entries(fieldKeys).forEach(([id, key]) => { $(inputId(id)).value = draft[key] || ''; });
      maskAllFields();
    };
    const setStackActive = (selector, activeId) => {
      document.querySelectorAll(selector).forEach((el) => {
        const isActive = el.dataset.provider === activeId;
        el.classList.toggle('active', isActive);
        el.toggleAttribute('inert', !isActive);
        if (isActive) el.removeAttribute('aria-hidden');
        else el.setAttribute('aria-hidden', 'true');
      });
    };
    const syncFields = () => {
      document.querySelectorAll('#notifyChannelGrid [data-card]').forEach((card) => {
        card.classList.toggle('active', card.dataset.card === active);
      });
      setStackActive('#notifyHelpStack .notify-help', active);
      setStackActive('#notifyProviderStack .notify-provider-fields', active);
    };
    const notifyConflictIds = (activeAction) => {
      const otherButtonId = activeAction === 'save' ? 'notifyDeleteBtn' : activeAction === 'delete' ? 'notifySaveBtn' : '';
      return ['notifyCancelBtn', otherButtonId].filter(Boolean);
    };
    const setNotifyConflicts = (locked, activeAction) => {
      notifyConflictIds(activeAction).forEach((id) => { const el = $(id); if (el) el.disabled = locked; });
      document.querySelectorAll('#notifyChannelGrid [data-channel]').forEach((btn) => { if (btn) btn.disabled = locked; });
    };
    const bindCards = () => {
      document.querySelectorAll('#notifyChannelGrid [data-channel]').forEach((btn) => {
        btn.disabled = notifyActionPending;
        btn.onclick = () => {
          if (btn.dataset.channel === active || notifyActionPending || hasAdminPending('notify')) return;
          readFormInto(active);
          active = btn.dataset.channel;
          writeFormFrom(active);
          renderCards();
          syncFields();
        };
      });
      document.querySelectorAll('#notifyChannelGrid [data-toggle]').forEach((toggle) => {
        toggle.onchange = () => {
          readFormInto(active);
          notifyEditVersion++;
          drafts[toggle.dataset.toggle].enabled = toggle.checked;
          renderCards();
          if (toggle.dataset.toggle === active) $('notifyEnabled').checked = toggle.checked;
        };
      });
    };
    const renderCards = () => {
      const focused = document.activeElement;
      const focusKind = focused && focused.dataset
        ? (focused.dataset.channel ? 'channel' : focused.dataset.toggle ? 'toggle' : '')
        : '';
      const focusId = focusKind ? focused.dataset[focusKind] : '';
      $('notifyChannelGrid').innerHTML = cardsHtml();
      bindCards();
      if (focusKind) {
        const selector = focusKind === 'channel'
          ? `#notifyChannelGrid [data-channel="${focusId}"]`
          : `#notifyChannelGrid [data-toggle="${focusId}"]`;
        const next = document.querySelector(selector);
        if (next) next.focus();
      }
      const enabledCount = channels.filter((ch) => drafts[ch.id].enabled).length;
      $('notifySummary').textContent = `已启用 ${enabledCount} / ${channels.length} 个渠道`;
    };
    const updateServerDrafts = (resp) => {
      const list = Array.isArray(resp && resp.channels) ? resp.channels : [];
      channels.forEach((ch) => {
        const row = list.find((item) => item.provider === ch.id);
        if (row) serverDrafts[ch.id] = { ...fromRow(row), name: row.name || ch.title };
      });
    };
    const applyResponse = (resp, preserveDraft = false) => {
      updateServerDrafts(resp);
      if (!preserveDraft) {
        channels.forEach((ch) => { drafts[ch.id] = { ...serverDrafts[ch.id] }; });
        writeFormFrom(active);
      } else {
        maskAllFields();
      }
      renderCards();
      syncFields();
    };
    const applyDeleteResponse = (resp, provider) => {
      updateServerDrafts(resp);
      const ch = channels.find((item) => item.id === provider);
      const list = Array.isArray(resp && resp.channels) ? resp.channels : [];
      const row = list.find((item) => item.provider === provider);
      const cleared = { ...(row ? { ...fromRow(row), name: row.name || ch.title } : { ...fromRow({}), provider, name: ch.title }) };
      Object.keys(fieldKeys).forEach((id) => { cleared[fieldKeys[id]] = ''; });
      cleared.enabled = false;
      serverDrafts[provider] = cleared;
      drafts[provider] = { ...cleared };
      if (active === provider) writeFormFrom(provider);
      else maskAllFields();
      renderCards();
      syncFields();
    };
    $('notifyEnabled').onchange = () => {
      notifyEditVersion++;
      drafts[active].enabled = $('notifyEnabled').checked;
      renderCards();
    };
    $('notifyName').oninput = () => {
      notifyEditVersion++;
      drafts[active].name = $('notifyName').value;
      const cardTitle = document.querySelector(`#notifyChannelGrid [data-card="${active}"] .notify-channel-text strong`);
      if (cardTitle) cardTitle.textContent = drafts[active].name || defaults[active] || '';
    };
    Object.entries(fieldKeys).forEach(([id, key]) => {
      $(inputId(id)).oninput = () => {
        notifyEditVersion++;
        drafts[active][key] = $(inputId(id)).value;
      };
    });
    sensitiveFields.forEach((id) => {
      const eye = $(`notifyEye${escapeId(id)}`);
      if (!eye) return;
      eye.onclick = () => {
        const input = $(inputId(id));
        if (!input) return;
        const reveal = input.type === 'password';
        setFieldMasked(id, !reveal);
      };
    });
    copyableFields.forEach((id) => {
      const copyBtn = $(`notifyCopy${escapeId(id)}`);
      bindCopyButton(copyBtn, () => $(inputId(id)).value.trim(), labels[id] || '推送地址');
    });
    writeFormFrom(active);
    renderCards();
    syncFields();

    const collectAll = () => {
      readFormInto(active);
      return channels.map((ch) => ({ ...drafts[ch.id], provider: ch.id, name: drafts[ch.id].name || defaults[ch.id] }));
    };
    $('notifySaveBtn').onclick = () => {
      const btn = $('notifySaveBtn');
      if ((btn.__asyncState && btn.__asyncState.busy) || notifyActionPending || hasAdminPending('notify')) return;
      const payload = collectAll();
      const requestVersion = notifyEditVersion;
      let editedDuringSave = false;
      notifyActionPending = true;
      setNotifyConflicts(true, 'save');
      const task = runAsyncAction(btn, {
        idleText: '保存全部渠道',
        pendingText: '保存中…',
        successText: '✓ 已保存',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: () => api('/api/admin/notify', { method: 'PUT', body: { channels: payload } }),
        onSuccess: (resp) => {
          editedDuringSave = notifyEditVersion !== requestVersion;
          applyResponse(resp, editedDuringSave);
        },
        successMessage: () => editedDuringSave ? '通知设置已保存；保存期间的新输入尚未保存' : '通知设置已保存',
        successAnnouncement: () => editedDuringSave ? '通知设置已保存；新输入尚未保存' : '通知设置已保存',
      });
      trackAdminPending('notify', task);
      task.finally(() => {
        if (!adminRunIsCurrent(ctx)) return;
        notifyActionPending = false;
        setNotifyConflicts(false, 'save');
      });
    };
    $('notifyCancelBtn').onclick = () => {
      if (notifyActionPending || hasAdminPending('notify')) return;
      channels.forEach((ch) => { drafts[ch.id] = { ...serverDrafts[ch.id] }; });
      writeFormFrom(active);
      renderCards();
      syncFields();
      toast('已恢复到上次保存的配置');
    };
    $('notifyDeleteBtn').onclick = async () => {
      const btn = $('notifyDeleteBtn');
      if ((btn.__asyncState && btn.__asyncState.busy) || btn.__confirming || notifyActionPending || hasAdminPending('notify')) return;
      const ch = channels.find((item) => item.id === active);
      btn.__confirming = true;
      let confirmed = false;
      try {
        confirmed = await confirmBox('清除通知渠道', `将清除「${ch.title}」的地址、密钥并停用该渠道，其他渠道的配置和启停状态会保留。确定继续吗？`, '清除');
      } finally { btn.__confirming = false; }
      if (!confirmed || notifyActionPending || hasAdminPending('notify')) return;
      const provider = active;
      notifyActionPending = true;
      setNotifyConflicts(true, 'delete');
      const task = runAsyncAction(btn, {
        idleText: '清除此渠道',
        pendingText: '清除中…',
        successText: '✓ 已清除',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: () => api('/api/admin/notify', { method: 'DELETE', body: { provider } }),
        onSuccess: (resp) => { applyDeleteResponse(resp, provider); },
        successMessage: '通知渠道已清除',
        successAnnouncement: '通知渠道已清除',
      });
      trackAdminPending('notify', task);
      task.finally(() => {
        if (!adminRunIsCurrent(ctx)) return;
        notifyActionPending = false;
        setNotifyConflicts(false, 'delete');
      });
    };
    $('notifyTestBtn').onclick = () => {
      const btn = $('notifyTestBtn');
      if (btn.__asyncState && btn.__asyncState.busy) return;
      readFormInto(active);
      const provider = active;
      const targetName = drafts[provider].name || defaults[provider] || (channels.find((ch) => ch.id === provider) || {}).title || provider;
      const channelPayload = { ...drafts[provider], provider, name: drafts[provider].name || defaults[provider] };
      runAsyncAction(btn, {
        idleText: '测试当前渠道',
        pendingText: '发送中…',
        successText: '✓ 已发送',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: () => api('/api/admin/notify/test', { method: 'POST', body: { channel: channelPayload } }),
        successMessage: `当前渠道「${targetName}」测试通知已发送，请检查接收端`,
        successAnnouncement: `当前渠道「${targetName}」测试通知已发送`,
        errorMessage: (err) => `测试「${targetName}」失败：${err && err.message ? err.message : '未知错误'}`,
      });
    };
    $('notifyTestAllBtn').onclick = () => {
      const btn = $('notifyTestAllBtn');
      if (btn.__asyncState && btn.__asyncState.busy) return;
      readFormInto(active);
      const payloads = channels.filter((ch) => drafts[ch.id].enabled).map((ch) => ({ ...drafts[ch.id], provider: ch.id, name: drafts[ch.id].name || defaults[ch.id] }));
      if (!payloads.length) {
        toast('没有已启用的通知渠道', 'warn');
        announce('没有已启用的通知渠道');
        return;
      }
      runAsyncAction(btn, {
        idleText: '测试全部已启用',
        pendingText: '发送中…',
        successText: '✓ 已发送',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: async () => {
          const results = await Promise.all(payloads.map((channel) => (
            api('/api/admin/notify/test', { method: 'POST', body: { channel } })
              .then(() => ({ channel, ok: true }), (err) => ({ channel, ok: false, err }))
          )));
          const failed = results.filter((r) => !r.ok);
          if (failed.length) {
            const names = failed.map((r) => r.channel.name || r.channel.provider).join('、');
            const reason = failed[0].err && failed[0].err.message ? failed[0].err.message : '未知错误';
            throw new Error(`${failed.length} 个渠道的测试通知发送失败（${names}）：${reason}`);
          }
          return results;
        },
        successMessage: '已向所有已启用渠道发送测试通知',
        successAnnouncement: '已向所有已启用渠道发送测试通知',
      });
    };
  } catch (e) { if (adminRunIsCurrent(ctx)) adminErr(e); }
}

const BACKUP_INTERVAL_UNITS = [
  { value: 1, label: '秒' },
  { value: 60, label: '分钟' },
  { value: 3600, label: '小时' },
  { value: 86400, label: '天' },
];
const MAX_BACKUP_INTERVAL_SECONDS = 10 * 365 * 24 * 60 * 60;
let backupSettingsSavePromise = null;

async function waitForPendingBackupSettingsSave() {
  if (!backupSettingsSavePromise) return;
  try { await backupSettingsSavePromise; } catch (_) {}
}

function backupIntervalParts(seconds) {
  const total = Math.max(0, Math.floor(Number(seconds) || 0));
  if (total === 0) return { value: 0, unit: 3600 };
  for (const unit of [86400, 3600, 60]) {
    if (total % unit === 0) return { value: total / unit, unit };
  }
  return { value: total, unit: 1 };
}

function backupEncryptionModeHTML(settings) {
  const mode = settings && settings.encryption_mode;
  if (mode === 'encrypted') {
    return '<p class="backup-policy-hint"><span class="tag green">新备份模式：已加密</span> 已配置备份加密密钥。</p>';
  }
  if (mode === 'blocked') {
    return '<p class="backup-policy-hint"><span class="tag amber">新备份模式：禁止创建</span> <span class="danger-text">未设置 BACKUP_ENCRYPTION_KEY，默认禁止创建新备份；请配置该密钥并离线保存密钥副本。</span></p>';
  }
  if (mode === 'plaintext') {
    return '<p class="backup-policy-hint"><span class="tag amber">新备份模式：明文（未加密）</span> <span class="danger-text">管理员已明确选择明文备份，归档将包含密码哈希与 DKIM 私钥，存在泄露风险。</span></p>';
  }
  return '';
}

function backupSettingsEditorHTML(settings, ids) {
  const parts = backupIntervalParts(settings && settings.interval_seconds);
  const keep = Math.max(0, Math.floor(Number(settings && settings.keep) || 0));
  const unitOptions = BACKUP_INTERVAL_UNITS.map((unit) =>
    `<option value="${unit.value}" ${parts.unit === unit.value ? 'selected' : ''}>${unit.label}</option>`
  ).join('');
  return `<div class="backup-policy-editor" data-backup-settings>
    <div class="backup-policy-row">
      <label class="backup-policy-field">
        <span class="backup-policy-label">自动备份间隔</span>
        <span class="backup-policy-inputs">
          <input id="${ids.interval}" type="number" min="0" step="1" inputmode="numeric" value="${parts.value}" data-backup-interval aria-label="自动备份间隔数值">
          <select id="${ids.unit}" data-backup-unit aria-label="自动备份间隔单位">${unitOptions}</select>
        </span>
      </label>
      <label class="backup-policy-field">
        <span class="backup-policy-label">备份保留份数</span>
        <input id="${ids.keep}" type="number" min="0" max="100000" step="1" inputmode="numeric" value="${keep}" data-backup-keep aria-label="备份保留份数">
      </label>
      <button type="button" id="${ids.save}" class="btn primary sm" data-backup-save>保存</button>
    </div>
    <p class="backup-policy-hint muted small">间隔填 0 可关闭自动备份，保留份数填 0 可保留全部备份。</p>
    ${backupEncryptionModeHTML(settings)}
  </div>`;
}

function bindBackupSettingsEditor(root, settings, ctx) {
  const editor = root && root.querySelector ? root.querySelector('[data-backup-settings]') : null;
  if (!editor) return;
  const intervalInput = editor.querySelector('[data-backup-interval]');
  const unitSelect = editor.querySelector('[data-backup-unit]');
  const keepInput = editor.querySelector('[data-backup-keep]');
  const saveBtn = editor.querySelector('[data-backup-save]');
  if (!intervalInput || !unitSelect || !keepInput || !saveBtn) return;
  const apply = (data) => {
    const parts = backupIntervalParts(data && data.interval_seconds);
    intervalInput.value = String(parts.value);
    unitSelect.value = String(parts.unit);
    keepInput.value = String(Math.max(0, Math.floor(Number(data && data.keep) || 0)));
  };
  apply(settings);
  saveBtn.onclick = async () => {
    if (backupSettingsSavePromise || saveBtn.disabled) return;
    const rawInterval = intervalInput.value.trim();
    const rawKeep = keepInput.value.trim();
    if (!rawInterval) {
      toast('请输入自动备份间隔，0 表示关闭自动备份', 'error');
      intervalInput.focus();
      return;
    }
    if (!rawKeep) {
      toast('请输入备份保留份数，0 表示保留全部历史备份', 'error');
      keepInput.focus();
      return;
    }
    const value = Number(rawInterval);
    const unit = Number(unitSelect.value);
    const keep = Number(rawKeep);
    if (!Number.isInteger(value) || value < 0) {
      toast('自动备份间隔需为不小于 0 的整数', 'error');
      intervalInput.focus();
      return;
    }
    if (!BACKUP_INTERVAL_UNITS.some((item) => item.value === unit)) {
      toast('请选择有效的备份间隔单位', 'error');
      unitSelect.focus();
      return;
    }
    if (!Number.isInteger(keep) || keep < 0 || keep > 100000) {
      toast('备份保留份数需为 0-100000 的整数', 'error');
      keepInput.focus();
      return;
    }
    const intervalSeconds = value * unit;
    if (!Number.isSafeInteger(intervalSeconds) || intervalSeconds > MAX_BACKUP_INTERVAL_SECONDS) {
      toast('自动备份间隔需在 0 到 10 年之间', 'error');
      intervalInput.focus();
      return;
    }
    intervalInput.disabled = true;
    unitSelect.disabled = true;
    keepInput.disabled = true;
    saveBtn.disabled = true;
    saveBtn.textContent = '保存中…';
    saveBtn.classList.add('is-busy');
    saveBtn.setAttribute('aria-busy', 'true');
    const request = api('/api/admin/backup-settings', {
      method: 'PUT',
      body: { interval_seconds: intervalSeconds, keep },
    });
    backupSettingsSavePromise = request;
    try {
      const saved = await request;
      if (backupSettingsSavePromise === request) backupSettingsSavePromise = null;
      if (!adminRunIsCurrent(ctx) || saveBtn.isConnected === false) return;
      apply(saved);
      saveBtn.classList.remove('is-busy');
      saveBtn.classList.add('is-complete');
      saveBtn.removeAttribute('aria-busy');
      saveBtn.textContent = '✓ 已保存';
      toast('备份策略已保存并生效');
      announce('备份策略已保存并生效');
      setTimeout(() => {
        if (!adminRunIsCurrent(ctx) || saveBtn.isConnected === false) return;
        intervalInput.disabled = false;
        unitSelect.disabled = false;
        keepInput.disabled = false;
        saveBtn.disabled = false;
        saveBtn.textContent = '保存';
        saveBtn.classList.remove('is-complete');
      }, 1500);
    } catch (err) {
      if (backupSettingsSavePromise === request) backupSettingsSavePromise = null;
      if (!adminRunIsCurrent(ctx) || saveBtn.isConnected === false) return;
      intervalInput.disabled = false;
      unitSelect.disabled = false;
      keepInput.disabled = false;
      saveBtn.disabled = false;
      saveBtn.textContent = '保存';
      saveBtn.classList.remove('is-busy', 'is-complete');
      saveBtn.removeAttribute('aria-busy');
      toast(err.message, 'error');
      announce(err.message);
    }
  };
}

function backupRowsHTML(backups, blocked = false) {
  return backups.map((b) => {
    const enc = b.encrypted === true ? '<span class="tag green">已加密</span>'
      : b.encrypted === false ? '<span class="tag amber">明文</span>' : '<span class="muted">未知</span>';
    return `<tr>
    <td><strong>${esc(b.name)}</strong></td>
    <td>${formatBytes(b.size_bytes)}</td>
    <td>${formatDateFull(b.created_at)}</td>
    <td>${enc}</td>
    <td style="text-align:right;white-space:nowrap">
      <a class="btn ghost sm" href="/api/admin/backups/${encodeURIComponent(b.name)}/download" download>下载</a>
      <button class="btn ghost sm" data-verify-bk="${esc(b.name)}">校验</button>
      <button class="btn subtle sm" data-restore-bk="${esc(b.name)}">恢复</button>
      <button class="btn danger sm" data-del-bk="${esc(b.name)}">删除</button>
    </td>
  </tr>`;
  }).join('') || `<tr><td colspan="5" class="muted">${blocked ? '尚未设置 BACKUP_ENCRYPTION_KEY，请先配置密钥并离线保存后再创建备份。' : '尚无备份。点击「立即创建备份」创建第一份备份。'}</td></tr>`;
}

async function renderAdminBackups(ctx = currentAdminRun) {
  try {
    await waitForPendingBackupSettingsSave();
    await waitForAdminPending(['backupCreate']);
    if (!adminRunIsCurrent(ctx)) return;
    const [backups, backupSettings] = await Promise.all([
      api('/api/admin/backups'),
      api('/api/admin/backup-settings'),
    ]);
    if (!adminRunIsCurrent(ctx)) return;
    const blocked = !!(backupSettings && backupSettings.encryption_mode === 'blocked');
    $('adminContent').innerHTML = `
      <div class="card">
        <div class="card-head">
          <div><h3>自动备份策略</h3><p class="muted small" style="margin:4px 0 0">修改后立即持久化并重新计算下一次自动备份，间隔设为 0 表示关闭自动备份。</p></div>
        </div>
        ${backupSettingsEditorHTML(backupSettings, {
          interval: 'admBackupIntervalValue',
          unit: 'admBackupIntervalUnit',
          keep: 'admBackupKeep',
          save: 'admSaveBackupSettingsBtn',
        })}
      </div>
      <div class="card">
        <div class="card-head">
          <div><h3>数据备份与恢复</h3><p class="muted small" style="margin:4px 0 0">备份包含完整 Maildir 邮件文件与账户/域名配置，带 SHA-256 完整性清单。</p></div>
          <button id="admBackupNowBtn" class="btn primary"${blocked ? ' disabled' : ''}>立即创建备份</button>
        </div>
        <div class="table-wrap"><table class="data-table keep-table">
          <thead><tr><th>备份文件</th><th>大小</th><th>创建时间</th><th>加密状态</th><th style="text-align:right">操作</th></tr></thead>
          <tbody id="backupListBody">${backupRowsHTML(backups, blocked)}</tbody>
        </table></div>
      </div>`;
    $('admBackupNowBtn').disabled = blocked;
    const bindBackupRowActions = () => {
      const body = $('backupListBody');
      if (!body) return;
      body.querySelectorAll('[data-verify-bk]').forEach((btn) => {
        btn.onclick = async () => {
          try {
            const r = await api(`/api/admin/backups/${encodeURIComponent(btn.dataset.verifyBk)}/verify`, { method: 'POST' });
            toast(`完整性校验通过（${r.files} 个文件）`);
          } catch (e) { toast(e.message, 'error', 6000); }
        };
      });
      body.querySelectorAll('[data-restore-bk]').forEach((btn) => {
        btn.onclick = async () => {
          const name = btn.dataset.restoreBk;
          if (!(await confirmBox('确认恢复备份', `将校验并合并/覆盖备份 ${name} 中的账号配置和邮件文件，并重建索引。\n确定继续吗？`, '开始恢复'))) return;
          toast('正在恢复备份，请稍候…', 'info', 60000);
          try {
            const r = await api(`/api/admin/backups/${encodeURIComponent(name)}/restore`, { method: 'POST' });
            toast(`恢复完成：恢复 ${r.restored_files} 个文件（新增索引 ${r.indexed_messages}，更新 ${r.updated_messages}，无需更新 ${r.unchanged_messages}，跳过 ${r.skipped_files}，恢复失败 ${r.failed_files}，索引失败 ${r.index_failures}）`, 'success', 8000);
          } catch (e) { toast(e.message, 'error', 6000); }
        };
      });
      body.querySelectorAll('[data-del-bk]').forEach((btn) => {
        btn.onclick = async () => {
          if (!(await confirmBox('删除备份文件', '确定删除备份 ' + btn.dataset.delBk + ' 吗？', '删除'))) return;
          try { await api('/api/admin/backups/' + encodeURIComponent(btn.dataset.delBk), { method: 'DELETE' }); toast('备份已删除'); reloadAdminTab('backups'); }
          catch (e) { toast(e.message, 'error'); }
        };
      });
    };
    bindBackupSettingsEditor($('adminContent'), backupSettings, ctx);
    bindBackupRowActions();
    const refreshBackupList = async () => {
      const list = await api('/api/admin/backups');
      if (!adminRunIsCurrent(ctx)) return;
      const body = $('backupListBody');
      if (body) {
        body.innerHTML = backupRowsHTML(Array.isArray(list) ? list : [], blocked);
        bindBackupRowActions();
      }
      if (typeof applyAdminTableLabels === 'function') applyAdminTableLabels($('adminContent'));
    };
    $('admBackupNowBtn').onclick = (e) => {
      const btn = e && e.currentTarget ? e.currentTarget : $('admBackupNowBtn');
      if (blocked || (btn.__asyncState && btn.__asyncState.busy) || hasAdminPending('backupCreate')) return;
      const task = runAsyncAction(btn, {
        idleText: '立即创建备份',
        pendingText: '正在备份…',
        successText: '✓ 已备份',
        isCurrent: () => adminRunIsCurrent(ctx),
        action: () => api('/api/admin/backups', { method: 'POST' }),
        successMessage: '备份创建成功',
        successAnnouncement: '备份创建成功',
        onSuccess: () => {
          const refresh = refreshBackupList().catch((err) => {
            if (adminRunIsCurrent(ctx)) toast(err.message, 'error');
          });
          trackAdminPending('backupCreate', refresh);
        },
      });
      trackAdminPending('backupCreate', task);
    };
  } catch (e) { if (adminRunIsCurrent(ctx)) adminErr(e); }
}

// --- Mobile sidebar & shortcuts ---
function closeMobileSidebar() {
  $('sidebar').classList.remove('open');
  $('sidebarBackdrop').classList.add('hidden');
}
$('openSidebarBtn').onclick = () => { $('sidebar').classList.add('open'); $('sidebarBackdrop').classList.remove('hidden'); };
if ($('mobileAdminMenuBtn')) $('mobileAdminMenuBtn').onclick = () => { $('sidebar').classList.add('open'); $('sidebarBackdrop').classList.remove('hidden'); };
$('closeMobileSidebar').onclick = closeMobileSidebar;
$('sidebarBackdrop').onclick = closeMobileSidebar;

function handleGlobalKeydown(e) {
  if (e.key === 'Escape') {
    if (isAccountMenuOpen()) { e.preventDefault(); closeAccountMenu(true); return; }
    if (dialogResolve) { closeDialog(false); return; }
    if (!$('composeModal').classList.contains('hidden')) { $('closeCompose').click(); return; }
    if (!$('dialogModal').classList.contains('hidden')) { closeDialog(false); return; }
    closeMobileSidebar();
    $('readPane').classList.remove('mobile-open');
    cancelMotionClass($('msgDetail'), 'motion-enter');
    return;
  }
  if (dialogResolve && e.key === 'Enter' && e.target.tagName !== 'TEXTAREA') {
    e.preventDefault(); closeDialog(true); return;
  }
  const tag = (e.target.tagName || '').toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select' || e.target.isContentEditable || e.ctrlKey || e.metaKey || e.altKey) return;
  if (isAccountMenuOpen() || $('sidebar').classList.contains('open') || !$('composeModal').classList.contains('hidden') || !$('adminView').classList.contains('hidden')) return;
  if (state.mode !== 'mail') return;
  if (e.key === '/') { e.preventDefault(); $('searchInput').focus(); }
  else if (e.key === 'c' || e.key === 'C') { e.preventDefault(); openCompose({}); }
  else if (e.key === 'r' || e.key === 'R') { e.preventDefault(); loadMessages(); }
  else if ((e.key === 'j' || e.key === 'k') && state.messages.length) {
    e.preventDefault();
    stepMessage(e.key === 'j' ? 1 : -1);
  }
}
document.addEventListener('keydown', handleGlobalKeydown);

// Auto refresh folder counts quietly every 45s while in mail view.
setInterval(() => {
  if (state.email && state.mode === 'mail' && !messageListRequest && $('composeModal').classList.contains('hidden') && document.visibilityState === 'visible') {
    loadMessages(true);
  }
}, 45000);

hydrateIcons();
loadVersion();
api('/api/me').then(async (me) => {
  Object.assign(state, { email: me.email, isAdmin: me.is_admin });
  await refreshMe(me);
  showApp();
  loadMessages();
}).catch(() => { showLogin(); });

// --- Webmail context menu ---
const CONTEXT_MENU_NATIVE_SELECTOR = 'input, textarea, select, a[href], [contenteditable]';
const CONTEXT_MENU_FOCUSABLE_SELECTOR = 'button, a[href], input, select, textarea, [tabindex]';

let contextMenuEl = null;
let contextMenuTrigger = null;

function ensureContextMenu() {
  if (contextMenuEl && contextMenuEl.isConnected) return contextMenuEl;
  const menu = document.createElement('div');
  menu.id = 'webmailContextMenu';
  menu.className = 'context-menu hidden';
  menu.setAttribute('role', 'menu');
  menu.setAttribute('aria-label', '快捷操作');
  menu.tabIndex = -1;
  document.body.appendChild(menu);
  contextMenuEl = menu;
  return menu;
}

function hasContextMenuTextSelection(target) {
  const sel = window.getSelection ? window.getSelection() : null;
  if (!sel || sel.isCollapsed || !sel.rangeCount || !sel.toString().trim()) return false;
  try {
    if (sel.getRangeAt(0).intersectsNode(target)) return true;
  } catch (_) {}
  const anchor = sel.anchorNode;
  const focus = sel.focusNode;
  return !!((anchor && target.contains(anchor)) || (focus && target.contains(focus)));
}

function shouldUseNativeContextMenu(target) {
  if (!(target instanceof Element)) return true;
  if (target.closest(CONTEXT_MENU_NATIVE_SELECTOR)) return true;
  if (hasContextMenuTextSelection(target)) return true;
  const container = target.closest('#msgList .msg-item, .detail-header-card, #folderNav .nav-item, .folder-nav .nav-item, #adminContent .data-table tbody tr');
  if (container && hasContextMenuTextSelection(container)) return true;
  const app = $('appView');
  if (!app || app.classList.contains('hidden')) return true;
  if ($('dialogModal') && !$('dialogModal').classList.contains('hidden')) return true;
  if ($('composeModal') && !$('composeModal').classList.contains('hidden')) return true;
  return false;
}

function closeContextMenu(restoreFocus = false) {
  const menu = contextMenuEl;
  const trigger = contextMenuTrigger;
  contextMenuTrigger = null;
  if (!menu || menu.classList.contains('hidden')) return;
  menu.classList.add('hidden');
  menu.innerHTML = '';
  if (!restoreFocus || !trigger || !trigger.isConnected) return;
  try {
    if (trigger.matches(CONTEXT_MENU_FOCUSABLE_SELECTOR)) {
      trigger.focus({ preventScroll: true });
      return;
    }
    trigger.setAttribute('tabindex', '-1');
    trigger.classList.add('context-menu-focus-target');
    trigger.focus({ preventScroll: true });
    trigger.addEventListener('blur', () => {
      trigger.removeAttribute('tabindex');
      trigger.classList.remove('context-menu-focus-target');
    }, { once: true });
  } catch (_) {}
}

function placeContextMenu(menu, x, y) {
  const margin = 8;
  menu.style.left = '0px';
  menu.style.top = '0px';
  const rect = menu.getBoundingClientRect();
  const vw = document.documentElement.clientWidth || window.innerWidth;
  const vh = document.documentElement.clientHeight || window.innerHeight;
  let left = x;
  let top = y;
  if (left + rect.width + margin > vw) left = x - rect.width;
  if (top + rect.height + margin > vh) top = y - rect.height;
  left = Math.max(margin, Math.min(left, vw - rect.width - margin));
  top = Math.max(margin, Math.min(top, vh - rect.height - margin));
  menu.style.left = Math.round(left) + 'px';
  menu.style.top = Math.round(top) + 'px';
}

function openContextMenu(descriptor, x, y, trigger) {
  const menu = ensureContextMenu();
  menu.innerHTML = '';
  if (descriptor.title) {
    const title = document.createElement('div');
    title.className = 'context-menu-title';
    title.textContent = descriptor.title;
    menu.appendChild(title);
  }
  descriptor.entries.forEach((entry) => {
    if (entry.separator) {
      const sep = document.createElement('div');
      sep.className = 'context-menu-separator';
      sep.setAttribute('role', 'separator');
      menu.appendChild(sep);
      return;
    }
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'context-menu-item' + (entry.danger ? ' danger' : '');
    btn.setAttribute('role', 'menuitem');
    btn.tabIndex = -1;
    btn.textContent = entry.label;
    btn.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      closeContextMenu(false);
      try { entry.action(); } catch (err) { toast(err.message || String(err), 'error'); }
    });
    menu.appendChild(btn);
  });
  const firstItem = menu.querySelector('.context-menu-item:not(:disabled)');
  if (!firstItem) {
    menu.classList.add('hidden');
    return;
  }
  contextMenuTrigger = trigger;
  menu.classList.remove('hidden');
  placeContextMenu(menu, x, y);
  firstItem.focus({ preventScroll: true });
}

async function setMessageSeenFromContextMenu(id, seen) {
  try {
    const r = await api('/api/messages/' + id, { method: 'PATCH', body: { seen } });
    const item = state.messages.find((m) => m.id === id);
    const currentFlags = (item || (state.currentMsg && state.currentMsg.id === id ? state.currentMsg : null) || {}).flags || [];
    const flags = Array.isArray(r.flags)
      ? r.flags
      : [...currentFlags.filter((f) => String(f).toLowerCase() !== '\\seen'), ...(seen ? ['\\Seen'] : [])];
    if (item) item.flags = [...flags];
    if (state.currentMsg && state.currentMsg.id === id) state.currentMsg.flags = [...flags];
    if (seen && state.filter === 'unread') state.selectedIds.delete(id);
    syncListItemFlags(id, flags, false);
    await loadMessages(true);
    syncSelectAllBox();
    loadFolders().catch(() => {});
    toast(seen ? '已标为已读' : '已标为未读');
  } catch (e) {
    toast(e.message, 'error');
  }
}

function buildMessageListContextMenu(row) {
  const id = Number(row.dataset.id);
  const msg = state.messages.find((m) => m.id === id);
  if (!msg) return null;
  if (state.selectedIds.size > 1 && state.selectedIds.has(id)) {
    const batchButton = (action) => document.querySelector(`#batchBar [data-batch="${action}"]`);
    return {
      title: `已选 ${state.selectedIds.size} 封邮件`,
      entries: [
        { label: '标为已读', action: () => batchButton('read')?.click() },
        { label: '标为未读', action: () => batchButton('unread')?.click() },
        { label: '加星标', action: () => batchButton('star')?.click() },
        { label: '移动到…', action: () => $('batchMoveBtn')?.click() },
        { separator: true },
        { label: permanentTrashLabel(state.folder === 'Trash'), danger: true, action: () => batchButton('delete')?.click() },
        { separator: true },
        { label: '取消选择', action: () => $('clearSelectionBtn')?.click() },
      ],
    };
  }
  const seen = hasFlag(msg.flags, '\\Seen');
  const starred = hasFlag(msg.flags, '\\Flagged');
  const checked = state.selectedIds.has(id);
  return {
    title: msg.subject || '(无主题)',
    entries: [
      { label: '打开邮件', action: () => openMessage(id) },
      { label: checked ? '取消选中' : '选中邮件', action: () => row.querySelector('[data-check]')?.click() },
      { label: starred ? '取消星标' : '加星标', action: () => row.querySelector('[data-star]')?.click() },
      { label: seen ? '标为未读' : '标为已读', action: () => setMessageSeenFromContextMenu(id, !seen) },
      { label: '移动到…', action: () => moveMessageWithPrompt(id, !!(state.currentMsg && state.currentMsg.id === id)) },
      { separator: true },
      {
        label: permanentTrashLabel(state.folder === 'Trash'),
        danger: true,
        action: () => deleteCurrentMessage(false, state.currentMsg && state.currentMsg.id === id ? state.currentMsg : { id, folder: state.folder }),
      },
    ],
  };
}

function permanentTrashLabel(inTrash) {
  return inTrash ? '彻底删除' : '删除';
}

function buildDetailContextMenu() {
  const detail = $('msgDetail');
  if (!detail || detail.classList.contains('hidden') || detail.classList.contains('detail-loading')) return null;
  const m = state.currentMsg;
  if (!m) return null;
  const starred = hasFlag(m.flags, '\\Flagged');
  return {
    title: m.subject || '(无主题)',
    entries: [
      { label: '回复', action: () => $('replyBtn')?.click() },
      { label: '回复全部', action: () => $('replyAllBtn')?.click() },
      { label: '转发', action: () => $('forwardBtn')?.click() },
      { separator: true },
      { label: starred ? '取消星标' : '加星标', action: () => $('starMsgBtn')?.click() },
      { label: '标为未读', action: () => $('markUnreadBtn')?.click() },
      { label: '移动到…', action: () => $('moveMsgBtn')?.click() },
      { separator: true },
      { label: permanentTrashLabel(m.folder === 'Trash'), danger: true, action: () => $('deleteMsgBtn')?.click() },
    ],
  };
}

function buildFolderContextMenu(item, isQuickView) {
  if (isQuickView) {
    const label = item.querySelector('.nav-label')?.textContent.trim() || '视图';
    return {
      title: label,
      entries: [
        { label: '打开视图', action: () => item.click() },
        { label: '新建文件夹', action: () => $('newFolderBtn')?.click() },
        { separator: true },
        { label: '刷新邮件列表', action: () => $('refreshBtn')?.click() },
      ],
    };
  }
  const name = item.dataset.folder || '';
  const delBtn = item.querySelector('[data-del-folder]');
  const entries = [
    { label: '打开文件夹', action: () => item.click() },
    { label: '新建文件夹', action: () => $('newFolderBtn')?.click() },
  ];
  if (delBtn) entries.push({ label: '删除文件夹', danger: true, action: () => delBtn.click() });
  entries.push(
    { separator: true },
    { label: '刷新邮件列表', action: () => $('refreshBtn')?.click() },
  );
  return { title: folderLabel(name), entries };
}

function appendDangerContextItem(entries, label, button) {
  if (!button || button.disabled) return;
  if (entries.length) entries.push({ separator: true });
  entries.push({ label, danger: true, action: () => button.click() });
}

function buildAdminRowContextMenu(row) {
  if (!row || row.querySelector('td[colspan]')) return null;
  const title = (row.cells && row.cells[0] ? row.cells[0].textContent : '').trim();
  const entries = [];

  if (row.querySelector('[data-approve-user], [data-toggle-user], [data-edit-user], [data-del-user]')) {
    const approve = row.querySelector('[data-approve-user]');
    if (approve && !approve.disabled) entries.push({ label: '通过审核', action: () => approve.click() });
    const toggle = row.querySelector('[data-toggle-user]');
    if (toggle && !toggle.disabled) {
      entries.push({
        label: toggle.dataset.status === 'disabled' ? '启用账户' : '禁用账户',
        action: () => toggle.click(),
      });
    }
    const edit = row.querySelector('[data-edit-user]');
    if (edit && !edit.disabled) entries.push({ label: '管理用户', action: () => edit.click() });
    appendDangerContextItem(entries, '删除用户', row.querySelector('[data-del-user]'));
  } else if (row.querySelector('[data-dns], [data-check-dns], [data-dkim], [data-del-domain]')) {
    const dns = row.querySelector('[data-dns]');
    if (dns && !dns.disabled) entries.push({ label: '查看 DNS 指引', action: () => dns.click() });
    const check = row.querySelector('[data-check-dns]');
    if (check && !check.disabled) entries.push({ label: '检测 DNS 解析', action: () => check.click() });
    const dkim = row.querySelector('[data-dkim]');
    if (dkim && !dkim.disabled) {
      entries.push({
        label: dkim.textContent.trim() || '生成 DKIM',
        action: () => dkim.click(),
      });
    }
    const reg = row.querySelector('[data-reg-domain]');
    if (reg && !reg.disabled) {
      entries.push({
        label: reg.checked ? '关闭注册' : '允许注册',
        action: () => reg.click(),
      });
    }
    appendDangerContextItem(entries, '删除域名', row.querySelector('[data-del-domain]'));
  } else if (row.querySelector('[data-retry-q], [data-del-q]')) {
    const retry = row.querySelector('[data-retry-q]');
    if (retry && !retry.disabled) entries.push({ label: '立即重投', action: () => retry.click() });
    appendDangerContextItem(entries, '删除队列任务', row.querySelector('[data-del-q]'));
  } else if (row.querySelector('[data-verify-bk], [data-restore-bk], [data-del-bk]')) {
    const download = row.querySelector('a[href*="/api/admin/backups/"][download]');
    if (download) entries.push({ label: '下载备份', action: () => download.click() });
    const verify = row.querySelector('[data-verify-bk]');
    if (verify && !verify.disabled) entries.push({ label: '校验完整性', action: () => verify.click() });
    const restore = row.querySelector('[data-restore-bk]');
    if (restore && !restore.disabled) entries.push({ label: '恢复备份', action: () => restore.click() });
    appendDangerContextItem(entries, '删除备份', row.querySelector('[data-del-bk]'));
  }

  return entries.length ? { title, entries } : null;
}

function buildWebmailContextMenu(target) {
  if (state.mode === 'mail') {
    const msgRow = target.closest('#msgList .msg-item[data-id]');
    if (msgRow) return buildMessageListContextMenu(msgRow);
    if (target.closest('.detail-header-card')) return buildDetailContextMenu();
    const folderItem = target.closest('#folderNav .nav-item[data-folder]');
    if (folderItem) return buildFolderContextMenu(folderItem, false);
    const quickItem = target.closest('.folder-nav .nav-item[data-quickview]');
    if (quickItem) return buildFolderContextMenu(quickItem, true);
  }
  if (state.mode === 'admin') {
    const adminRow = target.closest('#adminContent .data-table tbody tr');
    if (adminRow) return buildAdminRowContextMenu(adminRow);
  }
  return null;
}

document.addEventListener('contextmenu', (e) => {
  if (e.defaultPrevented) return;
  const target = e.target instanceof Element ? e.target : e.target && e.target.parentElement;
  if (!target) return;
  if (contextMenuEl && contextMenuEl.contains(target)) {
    e.preventDefault();
    closeContextMenu(false);
    return;
  }
  if (shouldUseNativeContextMenu(target)) {
    closeContextMenu(false);
    return;
  }
  const descriptor = buildWebmailContextMenu(target);
  if (!descriptor || !descriptor.entries || !descriptor.entries.length) {
    closeContextMenu(false);
    return;
  }
  e.preventDefault();
  let x = e.clientX || 0;
  let y = e.clientY || 0;
  if (!x && !y) {
    const rect = target.getBoundingClientRect();
    x = rect.left + Math.min(24, Math.max(0, rect.width / 2));
    y = rect.top + Math.min(24, Math.max(0, rect.height / 2));
  }
  openContextMenu(descriptor, x, y, target);
});

document.addEventListener('pointerdown', (e) => {
  if (!contextMenuEl || contextMenuEl.classList.contains('hidden')) return;
  if (!contextMenuEl.contains(e.target)) closeContextMenu(false);
}, true);

document.addEventListener('keydown', (e) => {
  if (!contextMenuEl || contextMenuEl.classList.contains('hidden')) return;
  const items = [...contextMenuEl.querySelectorAll('.context-menu-item:not(:disabled)')];
  if (!items.length) {
    closeContextMenu(false);
    return;
  }
  const current = items.indexOf(document.activeElement);
  if (e.key === 'Escape') {
    e.preventDefault();
    e.stopImmediatePropagation();
    closeContextMenu(true);
    return;
  }
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End') {
    e.preventDefault();
    e.stopImmediatePropagation();
    let next = current;
    if (e.key === 'Home') next = 0;
    else if (e.key === 'End') next = items.length - 1;
    else if (e.key === 'ArrowDown') next = current < 0 ? 0 : (current + 1) % items.length;
    else next = current < 0 ? items.length - 1 : (current - 1 + items.length) % items.length;
    items[next].focus({ preventScroll: true });
    return;
  }
  if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault();
    e.stopImmediatePropagation();
    const item = items[current] || items[0];
    if (item) item.click();
    return;
  }
  if (e.key === 'Tab') {
    closeContextMenu(true);
    e.stopImmediatePropagation();
    return;
  }
  e.stopImmediatePropagation();
}, true);

window.addEventListener('resize', () => closeContextMenu(false));
window.addEventListener('blur', () => closeContextMenu(false));
window.addEventListener('scroll', (e) => {
  if (!contextMenuEl || contextMenuEl.classList.contains('hidden')) return;
  if (e.target instanceof Node && contextMenuEl.contains(e.target)) return;
  closeContextMenu(false);
}, true);
