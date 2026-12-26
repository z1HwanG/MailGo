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
    el.style.opacity = '0';
    el.style.transition = 'opacity .25s';
    setTimeout(() => el.remove(), 260);
  }, duration);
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
  $('themeToggleBtn').textContent = theme === 'dark' ? '☀️' : '🌙';
}
applyTheme(localStorage.getItem('mailgo_theme') || (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'));
$('themeToggleBtn').onclick = () => {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
  localStorage.setItem('mailgo_theme', next);
  applyTheme(next);
};

const AVATAR_COLORS = ['#4f46e5', '#0891b2', '#059669', '#d97706', '#dc2626', '#7c3aed', '#db2777', '#2563eb'];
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

function htmlHasVisibleContent(html) {
  if (!html || !html.trim()) return false;
  const doc = new DOMParser().parseFromString(html, 'text/html');
  if (doc.body.querySelector('img,table,hr,svg,video,canvas')) return true;
  doc.body.querySelectorAll('style,script,noscript').forEach((el) => el.remove());
  return (doc.body.textContent || '').trim().length > 0;
}

function safeEmailHTML(html, allowRemote = false, heightToken = '') {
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
  const csp = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; ${cspImg} style-src 'unsafe-inline'; font-src data:; ${heightToken ? `script-src 'nonce-${heightToken}';` : ''} form-action 'none'">`;
  const baseStyle = `<style>
    html{background:#fff}body{margin:0;padding:4px 2px;color:#1e293b;background:#fff;font:14.5px/1.7 -apple-system,BlinkMacSystemFont,"Segoe UI","Microsoft YaHei",sans-serif;word-break:break-word;overflow-wrap:anywhere}
    img{max-width:100%!important;height:auto}a{color:#4f46e5;text-decoration:underline}
    blockquote{border-left:3px solid #c7d2fe;margin:10px 0;padding:4px 12px;color:#475569}
    table{max-width:100%;border-collapse:collapse}pre{white-space:pre-wrap}hr{border:0;border-top:1px solid #e2e8f0}
  </style>`;
  // Source originates from our own generated document; report intrinsic height to the sandboxed parent frame.
  // Neutralize viewport-relative root heights so resizing the iframe cannot feed back into scrollHeight.
  const heightGuardStyle = heightToken ? `<style>html,body{height:auto!important;min-height:0!important;max-height:20000px!important;overflow:visible!important}</style>` : '';
  const heightScript = heightToken ? `<script nonce="${heightToken}">(function(){var t=${JSON.stringify(heightToken)},last=0,raf=0;function send(){raf=0;var h=Math.min(Math.max(Math.ceil(document.body.getBoundingClientRect().height),document.body.scrollHeight),20000);if(Math.abs(h-last)>1){last=h;parent.postMessage({type:'mailgo-body-height',token:t,height:h},'*')}}function h(){if(!raf)raf=requestAnimationFrame(send)}addEventListener('load',h);if(window.ResizeObserver)new ResizeObserver(h).observe(document.body);h()})();<\/script>` : '';
  return `<!doctype html><html><head><meta charset="utf-8">${csp}${baseStyle}${styleText ? `<style>${styleText}</style>` : ''}${heightGuardStyle}</head><body>${doc.body.innerHTML}${heightScript}</body></html>`;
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

const bodyHeightToken = (window.crypto && crypto.randomUUID) ? crypto.randomUUID() : String(Math.random()).slice(2);
let bodyRenderSeq = 0;

window.addEventListener('message', (e) => {
  const frame = $('dHtml');
  if (e.source !== frame.contentWindow || !e.data || e.data.token !== bodyHeightToken || e.data.type !== 'mailgo-body-height') return;
  const height = Math.min(Math.max(Number(e.data.height) || 0, 120), 20000);
  if (height && frame.style.height !== height + 'px') frame.style.height = height + 'px';
});

function renderBodyView() {
  const frame = $('dHtml');
  const html = state.htmlBody || plainTextToEmailHTML(state.plainBody || '(无正文内容)');
  const seq = ++bodyRenderSeq;
  frame.style.height = '380px';
  frame.onload = () => {
    if (seq !== bodyRenderSeq) return;
    try {
      const h = frame.contentDocument && frame.contentDocument.documentElement.scrollHeight;
      if (h) frame.style.height = Math.min(Math.max(h + 8, 120), 20000) + 'px';
    } catch (_) { /* opaque sandbox origin: height arrives via postMessage */ }
  };
  frame.srcdoc = safeEmailHTML(html, state.remoteImages, bodyHeightToken);
  $('dHtml').classList.remove('hidden');
  $('dBody').classList.add('hidden');
  const hints = [];
  if (state.bodyTruncated) hints.push('邮件正文超过大小上限，已截断显示');
  const remote = hasRemoteImages(html);
  $('loadRemoteImagesBtn').classList.toggle('hidden', !remote || state.remoteImages);
  if (remote && !state.remoteImages) {
    hints.push('为保护隐私，已拦截远程图片');
  }
  $('bodyViewModeHint').textContent = hints.join(' · ');
}

// --- Auth ---
function showLogin() {
  state.email = '';
  state.account = '';
  state.canSwitch = false;
  $('appView').classList.add('hidden');
  $('loginView').classList.remove('hidden');
  switchLoginTab('login');
  loadRegisterOptions();
}

function showApp() {
  $('loginView').classList.add('hidden');
  $('appView').classList.remove('hidden');
  $('currentUser').textContent = state.account || state.email;
  $('currentUser').title = '登录账户：' + (state.account || state.email);
  $('userAvatar').textContent = initialsFromEmail(state.account || state.email);
  $('userAvatar').style.background = avatarColor(state.email);
  $('adminNavWrap').classList.toggle('hidden', !state.isAdmin);
  setupMailboxSwitcher();
  showMailMode();
}

async function refreshMe(knownMe) {
  const me = knownMe || await api('/api/me');
  state.email = me.email;
  state.account = me.account || me.email;
  state.canSwitch = !!me.can_switch;
  state.isAdmin = me.is_admin;
  const quota = Number(me.quota_bytes || 0);
  const used = Number(me.used_bytes || 0);
  $('storageText').textContent = quota > 0 ? `${formatBytes(used)} / ${formatBytes(quota)}` : formatBytes(used);
  const pct = quota > 0 ? Math.max(1, Math.min(100, (used / quota) * 100)) : 2;
  $('storageBarFill').style.width = pct + '%';
  return me;
}

function switchLoginTab(tab) {
  const isLogin = tab === 'login';
  $('loginTabBtn').classList.toggle('active', isLogin);
  $('registerTabBtn').classList.toggle('active', !isLogin);
  $('loginForm').classList.toggle('hidden', !isLogin);
  $('registerForm').classList.toggle('hidden', isLogin);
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
    const previous = $('registerDomains').querySelector('input[type=checkbox]:checked');
    const selectedName = previous ? previous.value : (domains[0] ? domains[0].name : '');
    $('registerDomains').innerHTML = domains.map((d) => `<label class="domain-check">
      <input type="checkbox" value="${esc(d.name)}" ${d.name === selectedName ? 'checked' : ''}>
      <span>@${esc(d.name)}${d.registration_enabled === false ? '（暂未开放）' : ''}</span>
    </label>`).join('') || '<span class="muted small">暂无已配置的邮箱域名</span>';
    $('registerDomains').querySelectorAll('input[type=checkbox]').forEach((cb) => {
      cb.onchange = () => {
        if (!cb.checked) return;
        $('registerDomains').querySelectorAll('input[type=checkbox]').forEach((other) => {
          if (other !== cb) other.checked = false;
        });
      };
    });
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
  const picked = $('registerDomains').querySelector('input[type=checkbox]:checked');
  if (!/^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$/.test(local) || local.includes('..')) {
    $('registerErr').textContent = '邮箱名称需为 3-32 位小写字母、数字或 . _ -，且以字母或数字开头结尾';
    return;
  }
  if (!picked) { $('registerErr').textContent = '请选择要注册的域名'; return; }
  const email = local + '@' + picked.value;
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
      Object.assign(state, { email: data.email, isAdmin: false, folder: 'INBOX', quickView: '', filter: 'all', query: '' });
      $('searchInput').value = '';
      await refreshMe();
      showApp();
      toast('注册成功，已自动登录');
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

async function setupMailboxSwitcher() {
  const wrap = $('mailboxSwitchWrap');
  const sel = $('mailboxSwitch');
  if (!state.canSwitch) { wrap.classList.add('hidden'); return; }
  try {
    const data = await api('/api/mailboxes');
    const list = data.mailboxes || [];
    if (!list.includes(state.email)) list.unshift(state.email);
    const account = state.account || state.email;
    sel.innerHTML = list.map((em) => `<option value="${esc(em)}" ${em === state.email ? 'selected' : ''}>${esc(em)}${em === account ? '（我的）' : ''}</option>`).join('');
    const label = wrap.querySelector('label');
    if (label) label.textContent = '切换查看邮箱';
    const viewingOther = state.email !== account;
    $('accountBadge').classList.toggle('hidden', !viewingOther);
    $('backToMyMailboxBtn').classList.toggle('hidden', !viewingOther);
    $('ownerAccountLabel').textContent = account;
    wrap.classList.remove('hidden');
  } catch (_) {
    wrap.classList.add('hidden');
  }
}

async function switchToMailbox(target) {
  if (!target || target === state.email) return;
  try {
    await api('/api/switch-mailbox', { method: 'POST', body: { email: target } });
    toast('已切换到 ' + target);
    state.folder = 'INBOX';
    state.quickView = '';
    state.filter = 'all';
    state.query = '';
    state.offset = 0;
    state.selectedId = null;
    state.currentMsg = null;
    $('searchInput').value = '';
    await refreshMe();
    showApp();
    await loadFolders();
    await loadMessages(true);
  } catch (err) {
    toast(err.message, 'error');
    $('mailboxSwitch').value = state.email;
  }
}

$('mailboxSwitch').onchange = () => switchToMailbox($('mailboxSwitch').value);
$('backToMyMailboxBtn').onclick = () => switchToMailbox(state.account || state.email);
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
    Object.assign(state, { email: me.email, isAdmin: me.is_admin, folder: 'INBOX', quickView: '', filter: 'all', query: '' });
    $('searchInput').value = '';
    $('loginPass').value = '';
    await refreshMe();
    showApp();
  } catch (err) {
    $('loginErr').textContent = err.message;
  } finally {
    btn.disabled = false;
    btn.textContent = '登录邮箱';
  }
});

$('toggleLoginPass').onclick = () => {
  $('loginPass').type = $('loginPass').type === 'password' ? 'text' : 'password';
};

$('logoutBtn').onclick = async () => {
  try { await api('/api/logout', { method: 'POST' }); } catch (_) {}
  showLogin();
};

$('changePassBtn').onclick = async () => {
  const vals = await formDialog({
    title: '修改登录密码',
    text: '修改后请使用新密码重新登录其他邮件客户端（IMAP / SMTP）。新密码至少 8 位。',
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
};

// --- Folders & views ---
async function loadFolders() {
  const data = await api('/api/folders');
  state.folders = data.folders || [];
  renderFolderNav();
}

function renderFolderNav() {
  const known = new Set(state.folders.map((f) => f.name));
  ['INBOX', 'Sent', 'Drafts', 'Trash'].forEach((f) => { if (!known.has(f)) state.folders.push({ name: f, total: 0, unseen: 0 }); });
  const html = state.folders.map((f) => {
    const isCustom = !['INBOX', 'Sent', 'Drafts', 'Trash'].includes(f.name);
    const active = state.mode === 'mail' && !state.quickView && state.folder === f.name;
    return `<button class="nav-item ${active ? 'active' : ''}" data-folder="${esc(f.name)}">
      <span class="nav-ico">${ICONS[folderIcon(f.name)]}</span>
      <span class="nav-label">${esc(folderLabel(f.name))}</span>
      ${f.unseen ? `<span class="nav-badge">${f.unseen > 99 ? '99+' : f.unseen}</span>` : `<span class="nav-badge soft">${f.total || 0}</span>`}
      ${isCustom ? `<span class="nav-del icon-btn tiny" data-del-folder="${esc(f.name)}" title="删除文件夹">✕</span>` : ''}
    </button>`;
  }).join('');
  document.querySelectorAll('[data-quickview]').forEach((btn) => {
    btn.classList.toggle('active', state.mode === 'mail' && state.quickView === btn.dataset.quickview);
  });
  $('adminTabBtn').classList.toggle('active', state.mode === 'admin');
  $('mailWorkspaceBtn').classList.toggle('active', state.mode === 'mail');
  $('composeBtn').classList.toggle('hidden', state.mode === 'admin');
  $('mailboxSwitchWrap').classList.toggle('admin-dim', state.mode === 'admin');
  if (html === folderNavHTML) return;
  folderNavHTML = html;
  $('folderNav').innerHTML = html;

  document.querySelectorAll('#folderNav [data-folder]').forEach((el) => {
    el.onclick = (e) => {
      if (e.target.closest('[data-del-folder]')) return;
      state.folder = el.dataset.folder;
      state.quickView = '';
      state.filter = 'all';
      state.query = '';
      $('searchInput').value = '';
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
      const name = el.dataset.delFolder;
      if (!(await confirmBox('删除文件夹', `确定删除文件夹「${name}」吗？其中的邮件也会被删除。`, '删除'))) return;
      try {
        await api('/api/folders?name=' + encodeURIComponent(name), { method: 'DELETE' });
        if (state.folder === name) state.folder = 'INBOX';
        await loadFolders();
        loadMessages();
        toast('文件夹已删除');
      } catch (err) { toast(err.message, 'error'); }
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

document.querySelectorAll('[data-quickview]').forEach((btn) => {
  btn.onclick = () => {
    state.quickView = btn.dataset.quickview;
    state.folder = 'INBOX';
    state.filter = state.quickView === 'unread' ? 'unread' : 'starred';
    state.query = '';
    $('searchInput').value = '';
    state.offset = 0;
    clearSelection(false);
    closeMobileSidebar();
    showMailMode();
    loadMessages();
  };
});

document.querySelectorAll('.filter-chip').forEach((btn) => {
  btn.onclick = () => {
    state.filter = btn.dataset.filter;
    state.offset = 0;
    document.querySelectorAll('.filter-chip').forEach((b) => b.classList.toggle('active', b === btn));
    loadMessages();
  };
});

function showMailMode() {
  state.mode = 'mail';
  $('mailView').classList.remove('hidden');
  $('adminView').classList.add('hidden');
  $('mailNavScroll').classList.remove('hidden');
  document.querySelectorAll('.admin-tab').forEach((b) => b.classList.toggle('active', b.dataset.atab === state.adminTab));
  updateFolderHeader();
  renderFolderNav();
}

function updateFolderHeader() {
  const title = state.quickView === 'unread' ? '未读邮件' : state.quickView === 'starred' ? '星标邮件' : folderLabel(state.folder);
  $('folderTitle').textContent = state.query ? `搜索：${state.query}` : title;
  document.querySelectorAll('.filter-chip').forEach((b) => b.classList.toggle('active', b.dataset.filter === state.filter));
}

let messageListRequest = null;
let folderNavHTML = '';
let messageListHTML = '';

async function loadMessages(silent = false) {
  if (state.mode !== 'mail') return;
  if (!silent) updateFolderHeader();
  if (messageListRequest) messageListRequest.abort();
  const controller = new AbortController();
  messageListRequest = controller;
  try {
    const params = new URLSearchParams({ folder: state.folder, limit: String(state.limit), offset: String(state.offset) });
    if (state.filter === 'unread') params.set('unread', '1');
    if (state.filter === 'starred') params.set('starred', '1');
    if (state.query) params.set('q', state.query);
    const data = await api('/api/messages?' + params.toString(), { signal: controller.signal });
    if (messageListRequest !== controller) return;
    state.messages = data.messages || [];
    state.total = data.total || 0;
    state.stats = data.stats || {};
    $('folderCountBadge').textContent = state.total;
    renderMessageList();
    updateFolderNavCounts();
  } catch (e) {
    if (e.name !== 'AbortError' && messageListRequest === controller && !silent) {
      messageListHTML = '';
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

function renderMessageList() {
  const list = $('msgList');
  $('listRangeText').textContent = state.total ? `${state.offset + 1}-${Math.min(state.offset + state.limit, state.total)} / 共 ${state.total} 封` : '0 封邮件';
  const page = Math.floor(state.offset / state.limit) + 1;
  const pages = Math.max(1, Math.ceil(state.total / state.limit));
  $('pageIndicator').textContent = `${page}/${pages}`;
  $('prevPageBtn').disabled = state.offset <= 0;
  $('nextPageBtn').disabled = state.offset + state.limit >= state.total;
  $('folderCountBadge').textContent = state.total;

  if (!state.messages.length) {
    const html = `<div class="list-empty"><strong>${state.query ? '没有找到匹配的邮件' : '这里空空如也'}</strong>${state.query ? '试试其他关键词' : '新邮件到达后会自动显示在这里'}</div>`;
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
          <span class="msg-sender">${esc(m.from || '未知发件人').replace(/<.*>/, '').trim() || esc(m.from)}</span>
          <span class="msg-time">${formatDateShort(m.date)}</span>
        </div>
        <div class="msg-subj-row">
          ${seen ? '' : '<span class="unread-dot"></span>'}
          <span class="msg-subj">${esc(m.subject || '(无主题)')}</span>
          <button class="msg-star ${starred ? 'on' : ''}" data-star="${m.id}" title="星标">${starred ? '★' : '☆'}</button>
        </div>
        <div class="msg-bottom">
          ${m.has_attachment ? `<span class="attach-mini" title="含附件">${ICONS.paperclip}</span>` : ''}
          <span class="msg-preview">${esc(m.preview || '')}</span>
        </div>
      </div>
    </div>`;
  }).join('');
  if (html === messageListHTML) {
    renderBatchBar();
    return;
  }
  messageListHTML = html;
  list.innerHTML = html;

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
      const id = Number(btn.dataset.star);
      const m = state.messages.find((x) => x.id === id);
      if (!m) return;
      const on = !hasFlag(m.flags, '\\Flagged');
      m.flags = on ? [...m.flags, '\\Flagged'] : m.flags.filter((f) => f !== '\\Flagged');
      btn.textContent = on ? '★' : '☆';
      btn.classList.toggle('on', on);
      try { await api('/api/messages/' + id, { method: 'PATCH', body: { flagged: on } }); }
      catch (err) { toast(err.message, 'error'); }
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
  try {
    await api('/api/messages/batch', { method: 'POST', body: { ids, action, value: value || '' } });
    clearSelection(false);
    await loadMessages(true);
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
$('searchInput').addEventListener('input', () => {
  $('clearSearchBtn').classList.toggle('hidden', !$('searchInput').value);
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    state.query = $('searchInput').value.trim();
    state.offset = 0;
    state.quickView = '';
    showMailMode();
    loadMessages();
  }, 280);
});
$('clearSearchBtn').onclick = () => {
  $('searchInput').value = '';
  $('clearSearchBtn').classList.add('hidden');
  state.query = '';
  state.offset = 0;
  loadMessages();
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
async function openMessage(id) {
  if (state.folder === 'Drafts' && !state.quickView && !state.query) {
    return openDraft(Number(id));
  }
  state.selectedId = Number(id);
  state.remoteImages = false;
  document.querySelectorAll('.msg-item').forEach((el) => el.classList.toggle('active', Number(el.dataset.id) === state.selectedId));
  if (window.innerWidth <= 860) $('readPane').classList.add('mobile-open');
  $('emptyRead').classList.add('hidden');
  $('msgDetail').classList.remove('hidden');
  $('dSubject').textContent = '加载中…';
  try {
    const m = await api('/api/messages/' + id);
    if (state.selectedId !== Number(id)) return;
    state.currentMsg = m;
    const posIdx = state.messages.findIndex((item) => item.id === m.id);
    $('msgPositionText').textContent = posIdx >= 0 ? `${posIdx + 1} / ${state.messages.length}` : `${state.messages.length} 封`;
    $('prevMsgBtn').disabled = posIdx <= 0;
    $('nextMsgBtn').disabled = posIdx === -1 || posIdx >= state.messages.length - 1;
    const rawHtml = (m.html || '').trim();
    const plainText = m.body || (rawHtml ? extractTextFromHTML(rawHtml) : '');
    state.plainBody = plainText;
    state.bodyTruncated = !!m.body_truncated;
    state.htmlBody = htmlHasVisibleContent(rawHtml) ? rawHtml : plainTextToEmailHTML(plainText || '(无正文内容)');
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
    toast(e.message, 'error');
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

$('loadRemoteImagesBtn').onclick = () => { state.remoteImages = true; renderBodyView(); };

$('backToListBtn').onclick = () => {
  $('readPane').classList.remove('mobile-open');
  state.selectedId = null;
};

$('starMsgBtn').onclick = async () => {
  if (!state.currentMsg) return;
  const on = !hasFlag(state.currentMsg.flags, '\\Flagged');
  state.currentMsg.flags = on ? [...state.currentMsg.flags, '\\Flagged'] : state.currentMsg.flags.filter((f) => f !== '\\Flagged');
  updateStarBtn(state.currentMsg);
  try { await api('/api/messages/' + state.currentMsg.id, { method: 'PATCH', body: { flagged: on } }); } catch (e) { toast(e.message, 'error'); }
  loadMessages(true);
};

$('markUnreadBtn').onclick = async () => {
  if (!state.currentMsg) return;
  const id = state.currentMsg.id;
  try {
    await api('/api/messages/' + id, { method: 'PATCH', body: { seen: false } });
    state.currentMsg = null;
    closeCurrentDetail();
    await loadMessages(true);
    toast('已标为未读');
  } catch (e) { toast(e.message, 'error'); }
};

$('moveMsgBtn').onclick = () => {
  if (!state.currentMsg) return;
  const id = state.currentMsg.id;
  pickFolderDialog('移动邮件到…', async (dest) => {
    await api('/api/messages/' + id + '/move', { method: 'POST', body: { folder: dest } });
    closeCurrentDetail();
    await loadMessages(true);
    toast('邮件已移动到「' + folderLabel(dest) + '」');
  });
};

$('deleteMsgBtn').onclick = () => deleteCurrentMessage(false);

async function deleteCurrentMessage(permanent) {
  if (!state.currentMsg) return;
  const id = state.currentMsg.id;
  const m = state.currentMsg;
  if (permanent || m.folder === 'Trash') {
    if (!(await confirmBox('彻底删除邮件', '彻底删除后无法恢复，确定继续吗？', '彻底删除'))) return;
  }
  try {
    const r = await api('/api/messages/' + id + (permanent || m.folder === 'Trash' ? '?permanent=1' : ''), { method: 'DELETE' });
    closeCurrentDetail();
    await loadMessages(true);
    toast(r.permanent ? '邮件已彻底删除' : '邮件已移入「已删除」');
  } catch (e) { toast(e.message, 'error'); }
}

function closeCurrentDetail() {
  state.currentMsg = null;
  state.selectedId = null;
  $('msgDetail').classList.add('hidden');
  $('emptyRead').classList.remove('hidden');
  $('readPane').classList.remove('mobile-open');
  document.querySelectorAll('.msg-item.active').forEach((el) => el.classList.remove('active'));
}

// --- Reply / Forward / Quick Reply ---
function replyAddress(m, all = false) {
  const target = m.reply_to || m.from || '';
  const addrs = [target];
  if (all && m.to) {
    m.to.split(',').map((s) => s.trim()).forEach((a) => {
      const em = a.includes('<') ? (a.match(/<([^>]+)>/) || [])[1] : a;
      if (em && em.toLowerCase() !== state.email.toLowerCase() && !addrs.some((x) => x.includes(em))) addrs.push(a);
    });
  }
  return addrs.join(', ');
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
    const q = quoteBlock(m, true);
    openCompose({ to: '', subject: 'Fwd: ' + (m.subject || ''), text: q.text, html: '<div></div>' + q.html, is_html: true, replyId: m.id });
    return;
  }
  const q = quoteBlock(m, false);
  const subj = (m.subject || '').replace(/^(Re|回复)[:：]\s*/i, '');
  openCompose({
    to: replyAddress(m, mode === 'replyAll'),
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

function openCompose(opts = {}) {
  clearInterval(state.autoSaveTimer);
  composeFiles = opts.files ? [...opts.files] : [];
  state.compose = {
    draftId: opts.draftId || 0,
    replyId: opts.replyId || 0,
    inReplyTo: opts.inReplyTo || '',
    isHTML: opts.is_html !== false,
    dirty: false,
  };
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
    $(id).oninput = () => { if (state.compose) state.compose.dirty = true; };
  });
  $('bodyRichInput').oninput = () => { if (state.compose) state.compose.dirty = true; };
  state.autoSaveTimer = setInterval(() => {
    if (state.compose && state.compose.dirty) saveDraft(true);
  }, 45000);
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
    if (state.compose) state.compose.dirty = true;
  };
});

$('insertLinkBtn').onclick = async () => {
  const vals = await formDialog({ title: '插入超链接', okText: '插入', fields: [{ label: '链接地址', value: 'https://', placeholder: 'https://example.com' }] });
  if (!vals || !vals[0].trim()) return;
  const url = vals[0].trim();
  if (!/^https?:\/\//i.test(url)) return toast('仅支持 http/https 链接', 'warn');
  $('bodyRichInput').focus();
  document.execCommand('createLink', false, url);
  if (state.compose) state.compose.dirty = true;
};

$('toggleCcBtn').onclick = () => $('ccRow').classList.toggle('hidden');
$('toggleBccBtn').onclick = () => $('bccRow').classList.toggle('hidden');

$('composeBtn').onclick = () => openCompose({});
$('closeCompose').onclick = () => {
  if (state.compose && state.compose.dirty && hasComposeContent()) saveDraft(true).finally(closeComposeModal);
  else closeComposeModal();
};
$('discardDraftBtn').onclick = async () => {
  if (state.compose && state.compose.draftId) {
    try { await api('/api/drafts/' + state.compose.draftId, { method: 'DELETE' }); } catch (_) {}
  }
  closeComposeModal();
  if (state.folder === 'Drafts') loadMessages(true);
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
  return !!($('toInput').value.trim() || $('subjectInput').value.trim() || text.trim() || composeFiles.length);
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
  if (state.compose) state.compose.dirty = true;
  renderComposeAttachments();
}

function renderComposeAttachments() {
  $('attachList').innerHTML = composeFiles.map((f, i) => `<span class="attach-pill"><span>${esc(f.name)}</span><span class="muted">(${formatBytes(f.size)})</span><button type="button" data-rmatt="${i}" title="移除">✕</button></span>`).join('');
  document.querySelectorAll('[data-rmatt]').forEach((btn) => {
    btn.onclick = () => { composeFiles.splice(Number(btn.dataset.rmatt), 1); renderComposeAttachments(); };
  });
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

let draftSaving = false;
async function saveDraft(silent = false) {
  if (!state.compose || draftSaving) return;
  if (!hasComposeContent()) {
    if (!silent) toast('草稿内容为空，未保存', 'info');
    return;
  }
  draftSaving = true;
  $('draftStatus').textContent = '正在保存草稿…';
  try {
    const r = await api('/api/drafts', { method: 'POST', body: buildComposeForm() });
    if (state.compose) {
      state.compose.draftId = Number(r.id) || state.compose.draftId;
      state.compose.dirty = false;
    }
    $('draftStatus').textContent = '草稿已保存 ' + new Date().toTimeString().slice(0, 5);
    if (!silent) toast('草稿已保存');
    if (state.folder === 'Drafts') loadMessages(true);
  } catch (e) {
    $('draftStatus').textContent = '保存失败';
    if (!silent) toast(e.message, 'error');
  } finally { draftSaving = false; }
}

$('saveDraftBtn').onclick = () => saveDraft(false);

$('sendBtn').onclick = async () => {
  if (!state.compose) return;
  if (!$('toInput').value.trim() && !$('ccInput').value.trim() && !$('bccInput').value.trim()) {
    return toast('请至少填写一个收件人、抄送或密送地址', 'warn');
  }
  const btn = $('sendBtn');
  btn.disabled = true;
  btn.textContent = '发送中…';
  $('sendMsg').textContent = '';
  try {
    await api('/api/send', { method: 'POST', body: buildComposeForm() });
    closeComposeModal();
    toast('邮件已提交投递');
    await loadMessages(true);
    refreshMe().catch(() => {});
  } catch (e) {
    $('sendMsg').textContent = e.message;
    toast(e.message, 'error');
  } finally {
    btn.disabled = false;
    btn.textContent = '发送';
  }
};

async function openDraft(id) {
  try {
    const m = await api('/api/messages/' + id);
    const toArr = parseAddrStrings(m.to);
    openCompose({
      draftId: id,
      title: '编辑草稿',
      to: toArr.join(', '),
      cc: m.cc || '',
      bcc: m.bcc || '',
      subject: m.subject || '',
      text: m.body || '',
      html: m.html || '',
      forcePlain: !m.html,
    });
  } catch (e) { toast(e.message, 'error'); }
}

function parseAddrStrings(s) {
  if (!s) return [];
  return s.split(',').map((x) => x.trim()).filter(Boolean);
}

// --- Admin console ---
document.querySelectorAll('.admin-tab').forEach((btn) => {
  btn.onclick = () => { state.adminTab = btn.dataset.atab; loadAdminTab(); };
});
$('adminTabBtn').onclick = () => {
  openAdminMode();
};

const ADMIN_META = {
  overview: ['系统概览', '查看服务运行状态、收发配置与客户端接入信息'],
  users: ['用户与注册', '管理本地邮箱账户、配额、审核与自助注册策略'],
  domains: ['域名与 DNS', '配置邮件域名、DKIM 签名与 MX/SPF/DMARC 解析检测'],
  queue: ['投递队列', '查看外发邮件投递状态、失败原因与重投任务'],
  notify: ['消息通知', '配置 Bark、飞书、Telegram 或 Webhook 新邮件推送'],
  backups: ['备份与恢复', '创建 Maildir 备份、查看历史备份与恢复数据'],
};

function openAdminMode() {
  state.mode = 'admin';
  $('mailView').classList.add('hidden');
  $('adminView').classList.remove('hidden');
  $('mailNavScroll').classList.add('hidden');
  closeMobileSidebar();
  renderFolderNav();
  loadAdminTab();
}
$('adminRefreshBtn').onclick = () => loadAdminTab();

function loadAdminTab() {
  document.querySelectorAll('.admin-tab').forEach((b) => b.classList.toggle('active', b.dataset.atab === state.adminTab));
  const meta = ADMIN_META[state.adminTab] || ADMIN_META.overview;
  $('adminPageTitle').textContent = meta[0];
  $('adminPageDesc').textContent = meta[1];
  const map = { overview: renderAdminOverview, users: renderAdminUsers, domains: renderAdminDomains, queue: renderAdminQueue, notify: renderAdminNotify, backups: renderAdminBackups };
  (map[state.adminTab] || renderAdminOverview)();
}

function adminErr(e) {
  $('adminContent').innerHTML = `<div class="card"><p class="danger-text">加载失败：${esc(e.message)}</p></div>`;
}

async function renderAdminOverview() {
  try {
    const s = await api('/api/admin/stats');
    $('adminContent').innerHTML = `
      <div class="stat-grid">
        <div class="stat-card"><div class="stat-label">邮箱账户</div><div class="stat-value">${s.users}</div><div class="stat-sub">本地用户总数</div></div>
        <div class="stat-card"><div class="stat-label">邮件域名</div><div class="stat-value">${s.domains}</div><div class="stat-sub">已配置的本地域</div></div>
        <div class="stat-card"><div class="stat-label">索引邮件</div><div class="stat-value">${s.messages}</div><div class="stat-sub">数据库记录总数</div></div>
        <div class="stat-card"><div class="stat-label">外发队列</div><div class="stat-value">${s.queue_pending}</div><div class="stat-sub">${s.queue_failed ? s.queue_failed + ' 封投递失败' : '暂无失败任务'}</div></div>
      </div>
      <div class="card">
        <h3>运行配置状态</h3>
        <div class="kv-grid">
          <div class="kv-row"><span>服务主机名</span><strong>${esc(s.hostname)}</strong></div>
          <div class="kv-row"><span>TLS / STARTTLS</span><span class="tag ${s.tls_enabled ? 'green' : 'amber'}">${s.tls_enabled ? '已启用' : '未配置'}</span></div>
          <div class="kv-row"><span>DKIM 签名</span><span class="tag ${s.dkim_enabled ? 'green' : 'amber'}">${s.dkim_enabled ? '已启用' : '未配置'}</span></div>
          <div class="kv-row"><span>智能中继 (RELAY_HOST)</span><strong>${s.relay_host ? esc(s.relay_host) : '直连对方 MX'}</strong></div>
          <div class="kv-row"><span>自动备份间隔</span><strong>${esc(s.backup_interval)}</strong></div>
          <div class="kv-row"><span>备份保留份数</span><strong>${s.backup_keep === 0 ? '全部保留' : s.backup_keep + ' 份'}</strong></div>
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
  } catch (e) { adminErr(e); }
}

async function renderAdminUsers() {
  try {
    const [users, reg, allDomains] = await Promise.all([api('/api/admin/users'), api('/api/admin/registration'), api('/api/admin/domains')]);
    $('adminContent').innerHTML = `
      <div class="card">
        <div class="card-head"><h3>自助注册限制</h3><span class="muted small">是否开放注册只由「域名与 DNS」中勾选的域名决定</span></div>
        <div class="form-row">
          <label class="check-label"><input type="checkbox" id="regApproval" ${reg.approval_required ? 'checked' : ''}> 注册后需管理员审核</label>
          <input id="regInvite" placeholder="邀请码（留空则不需要）" value="${esc(reg.invite_code || '')}">
          <input id="regMaxUsers" type="number" min="0" placeholder="用户总数上限（0 不限）" value="${reg.max_users || 0}">
          <button id="admSaveRegBtn" class="btn primary">保存限制条件</button>
        </div>
        <div class="form-row" style="margin-top:10px">
          <span class="muted small">当前开放注册的域名：${(allDomains || []).filter((d) => d.registration_enabled).map((d) => esc(d.name)).join('、') || '无（登录页仍可进入注册，提交时提示未开放）'}</span>
          <div class="spacer"></div>
          <button id="regOpenAllBtn" class="btn ghost sm">全部域名开放注册</button>
          <button id="regCloseAllBtn" class="btn ghost sm">全部关闭</button>
        </div>
        <p class="muted small" style="margin:8px 0 0">限制：邮箱前缀 3-32 位，禁用 admin/postmaster 等保留名；密码至少 8 位且含字母和数字；同一 IP 每小时最多创建 3 个账号；可叠加邀请码、管理员审核与用户总数上限。</p>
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
            <td>${formatBytes(u.used_bytes)} / ${formatBytes(u.quota_bytes)}<span class="progress-mini"><div style="width:${Math.min(100, (u.used_bytes / u.quota_bytes) * 100)}%"></div></span></td>
            <td>${u.message_count || 0}</td>
            <td style="text-align:right;white-space:nowrap">
              ${u.status === 'pending' ? `<button class="btn primary sm" data-approve-user="${esc(u.email)}">通过</button>` : ''}
              ${u.email !== state.account && u.status !== 'pending' ? `<button class="btn ghost sm" data-toggle-user="${esc(u.email)}" data-status="${u.status || 'active'}">${u.status === 'disabled' ? '启用' : '禁用'}</button>` : ''}
              <button class="btn ghost sm" data-edit-user="${esc(u.email)}" data-admin="${u.is_admin ? 1 : 0}" data-quota="${Math.round((u.quota_bytes || 0) / 1048576)}">管理</button>
              ${u.email !== state.account ? `<button class="btn danger sm" data-del-user="${esc(u.email)}">删除</button>` : ''}
            </td>
          </tr>`).join('')}</tbody>
        </table></div>
      </div>`;
    $('admSaveRegBtn').onclick = async () => {
      try {
        await api('/api/admin/registration', {
          method: 'PUT',
          body: {
            approval_required: $('regApproval').checked,
            invite_code: $('regInvite').value.trim(),
            max_users: Number($('regMaxUsers').value) || 0,
          },
        });
        toast('注册限制条件已保存');
      } catch (e) { toast(e.message, 'error'); }
    };
    async function setAllDomainsRegistration(open) {
      if (!allDomains.length) { toast('尚未添加任何域名', 'warn'); return; }
      try {
        for (const d of allDomains) {
          await api('/api/admin/domains/' + encodeURIComponent(d.name), { method: 'PATCH', body: { registration_enabled: open } });
        }
        toast(open ? '已全部开放域名注册' : '已全部关闭域名注册；登录页仍可进入注册，但提交时会提示该域名未开放');
        renderAdminUsers();
      } catch (e) { toast(e.message, 'error'); }
    }
    $('regOpenAllBtn').onclick = () => setAllDomainsRegistration(true);
    $('regCloseAllBtn').onclick = () => setAllDomainsRegistration(false);
    document.querySelectorAll('[data-approve-user]').forEach((btn) => {
      btn.onclick = async () => {
        try {
          await api('/api/admin/users/' + encodeURIComponent(btn.dataset.approveUser), { method: 'PATCH', body: { status: 'active' } });
          toast('已通过审核');
          renderAdminUsers();
        } catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-toggle-user]').forEach((btn) => {
      btn.onclick = async () => {
        const next = btn.dataset.status === 'disabled' ? 'active' : 'disabled';
        try {
          await api('/api/admin/users/' + encodeURIComponent(btn.dataset.toggleUser), { method: 'PATCH', body: { status: next } });
          toast(next === 'disabled' ? '账号已禁用' : '账号已启用');
          renderAdminUsers();
        } catch (e) { toast(e.message, 'error'); }
      };
    });
    $('admCreateUserBtn').onclick = async () => {
      try {
        await api('/api/admin/users', { method: 'POST', body: { email: $('admNewEmail').value.trim(), 'password': $('admNewPass').value, is_admin: $('admNewAdmin').checked } });
        toast('用户创建成功');
        renderAdminUsers();
      } catch (e) { toast(e.message, 'error'); }
    };
    document.querySelectorAll('[data-del-user]').forEach((btn) => {
      btn.onclick = async () => {
        const em = btn.dataset.delUser;
        if (!(await confirmBox('删除邮箱账户', `将永久删除账户 ${em} 及其所有邮件文件，确定吗？`, '永久删除'))) return;
        try { await api('/api/admin/users/' + encodeURIComponent(em), { method: 'DELETE' }); toast('用户已删除'); renderAdminUsers(); }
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
        try {
          await api('/api/admin/users/' + encodeURIComponent(em), {
            method: 'PATCH',
            body: { 'password': vals[0] || '', quota_mb: Number(vals[1]) || 0, is_admin: !!vals[2] },
          });
          toast('用户信息已更新');
          renderAdminUsers();
        } catch (e) { toast(e.message, 'error'); }
      };
    });
  } catch (e) { adminErr(e); }
}

async function renderAdminDomains() {
  try {
    const domains = await api('/api/admin/domains');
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
            <td>${d.dkim_enabled ? `<span class="tag green">已生成</span><div class="muted small">${esc(d.dkim_selector || 'mailgo')}._domainkey</div>` : '<span class="tag amber">未生成</span>'}</td>
            <td><label class="check-label"><input type="checkbox" data-reg-domain="${esc(d.name)}" ${d.registration_enabled ? 'checked' : ''}> 允许</label></td>
            <td>${formatDateShort(d.created_at)}</td>
            <td style="text-align:right;white-space:nowrap">
              <button class="btn ghost sm" data-dns="${esc(d.name)}">DNS 指引</button>
              <button class="btn ghost sm" data-check-dns="${esc(d.name)}">检测解析</button>
              <button class="btn ghost sm" data-dkim="${esc(d.name)}">${d.dkim_enabled ? '轮换 DKIM' : '生成 DKIM'}</button>
              <button class="btn danger sm" data-del-domain="${esc(d.name)}">删除</button>
            </td>
          </tr>`).join('') || '<tr><td colspan="6" class="muted">暂无域名记录</td></tr>'}</tbody>
        </table></div>
      </div>
      <div id="dnsCheckBox"></div>
      <div id="dnsGuideBox"></div>`;
    $('admAddDomainBtn').onclick = async () => {
      try { await api('/api/admin/domains', { method: 'POST', body: { domain: $('admNewDomain').value.trim() } }); toast('域名已添加'); renderAdminDomains(); }
      catch (e) { toast(e.message, 'error'); }
    };
    document.querySelectorAll('[data-del-domain]').forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmBox('删除域名', '删除域名不会删除已有用户，但可能无法继续接收发往该域名的邮件。确定删除吗？', '删除'))) return;
        try { await api('/api/admin/domains/' + encodeURIComponent(btn.dataset.delDomain), { method: 'DELETE' }); renderAdminDomains(); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-dns]').forEach((btn) => {
      btn.onclick = () => showDNSGuide(btn.dataset.dns);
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
          await renderAdminDomains();
          await showDNSGuide(domain);
          $('dnsGuideBox').scrollIntoView({ behavior: 'smooth', block: 'start' });
        } catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-reg-domain]').forEach((el) => {
      el.onchange = async () => {
        try {
          await api('/api/admin/domains/' + encodeURIComponent(el.dataset.regDomain), { method: 'PATCH', body: { registration_enabled: el.checked } });
          toast(el.checked
            ? '已允许该域名注册，登录页已可注册该域名邮箱'
            : '已关闭该域名注册（关闭后登录页仍可进入注册，但提交时提示未开放）');
        } catch (e) { toast(e.message, 'error'); el.checked = !el.checked; }
      };
    });
    if (domains.length) await showDNSGuide(domains[0].name);
  } catch (e) { adminErr(e); }
}

async function showDNSGuide(domain) {
  try {
    const data = await api('/api/admin/dns?domain=' + encodeURIComponent(domain));
    $('dnsGuideBox').innerHTML = `<div class="card">
      <div class="card-head"><h3>${esc(domain)} 的 DNS 解析指引</h3><span class="muted small">点击记录值即可复制</span></div>
      ${data.records.map((r, i) => `<div class="dns-record">
        <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap"><span class="tag blue">${esc(r.type)}</span><code>${esc(r.host)}</code><span class="muted small">${esc(r.note || '')}</span></div>
        <div class="dns-code" id="dnsVal${i}" title="点击复制">${esc(r.value)}</div>
      </div>`).join('')}
    </div>`;
    data.records.forEach((r, i) => {
      $(`dnsVal${i}`).onclick = () => {
        navigator.clipboard && navigator.clipboard.writeText(r.value).then(() => toast('已复制记录值'));
      };
    });
  } catch (e) { toast(e.message, 'error'); }
}

async function showDNSCheck(domain) {
  const box = $('dnsCheckBox');
  box.innerHTML = `<div class="card"><div class="card-head"><h3>${esc(domain)} 的 DNS 解析检测</h3><span class="muted small">正在查询 DNS…</span></div></div>`;
  try {
    const data = await api('/api/admin/dns/check?domain=' + encodeURIComponent(domain));
    const s = data.summary || {};
    const statusTag = { ok: '<span class="tag green">通过</span>', warn: '<span class="tag amber">警告</span>', fail: '<span class="tag red">未通过</span>' };
    box.innerHTML = `<div class="card">
      <div class="card-head">
        <h3>${esc(domain)} 的 DNS 解析检测</h3>
        <span class="muted small">通过 ${s.ok || 0} · 警告 ${s.warn || 0} · 未通过 ${s.fail || 0} · ${esc(data.checked_at || '')}</span>
      </div>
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

async function renderAdminQueue() {
  try {
    const data = await api('/api/admin/queue?limit=100');
    const st = Object.assign({ pending: 0, retrying: 0, in_progress: 0, failed: 0, partial: 0, delivered: 0, unknown: 0 }, data.stats || {});
    const items = data.items || [];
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
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>ID</th><th>发件人 → 收件人</th><th>状态</th><th>重试次数 / 最后错误</th><th style="text-align:right">操作</th></tr></thead>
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
            <td>#${q.id}</td>
            <td><div>${esc(q.sender)}</div><div class="muted small">→ ${esc(recipients.join(', '))}</div></td>
            <td>${statusTag}${nextHint}</td>
            <td><div>${q.attempts} 次</div><div class="muted small" style="max-width:300px;word-break:break-all">${esc(q.last_error || '—')}</div></td>
            <td style="text-align:right;white-space:nowrap">
              ${q.can_retry ? `<button class="btn ghost sm" data-retry-q="${q.id}">重投</button>` : ''}
              ${q.in_progress ? '' : `<button class="btn danger sm" data-del-q="${q.id}">删除</button>`}
            </td>
          </tr>`;
          }).join('') || '<tr><td colspan="5" class="muted">外发队列为空</td></tr>'}</tbody>
        </table></div>
      </div>`;
    document.querySelectorAll('[data-retry-q]').forEach((btn) => {
      btn.onclick = async () => {
        try { await api(`/api/admin/queue/${btn.dataset.retryQ}/retry`, { method: 'POST' }); toast('已加入立即投递队列'); setTimeout(renderAdminQueue, 600); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
    document.querySelectorAll('[data-del-q]').forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmBox('移除外发任务', '删除后该邮件将不会继续投递给外部收件人，确定删除吗？', '删除'))) return;
        try { await api('/api/admin/queue/' + btn.dataset.delQ, { method: 'DELETE' }); toast('队列任务已删除'); renderAdminQueue(); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
  } catch (e) { adminErr(e); }
}

async function renderAdminNotify() {
  try {
    const c = await api('/api/admin/notify');
    const provider = c.provider || 'bark';
    $('adminContent').innerHTML = `
      <div class="card">
        <div class="card-head"><h3>新邮件消息通知</h3><span class="muted small">收到新邮件时推送到 Bark / 飞书 / Telegram / Webhook</span></div>
        <div class="form-row">
          <label class="check-label"><input type="checkbox" id="notifyEnabled" ${c.enabled ? 'checked' : ''}> 启用通知</label>
          <select id="notifyProvider">
            <option value="bark" ${provider === 'bark' ? 'selected' : ''}>Bark（iOS）</option>
            <option value="feishu" ${provider === 'feishu' ? 'selected' : ''}>飞书机器人</option>
            <option value="telegram" ${provider === 'telegram' ? 'selected' : ''}>Telegram Bot</option>
            <option value="webhook" ${provider === 'webhook' ? 'selected' : ''}>通用 Webhook</option>
          </select>
        </div>
        <div class="notify-fields" data-nprovider="bark">
          <label class="field">Bark 推送地址
            <input id="notifyBarkUrl" type="url" placeholder="https://api.day.app/你的设备Key" value="${esc(c.bark_url || '')}">
          </label>
          <p class="muted small" style="margin:0">填写包含设备 Key 的 Bark 地址，MailGO 会向该地址 POST JSON（title/body/group）。</p>
        </div>
        <div class="notify-fields" data-nprovider="feishu">
          <label class="field">飞书机器人 Webhook
            <input id="notifyFeishuUrl" type="url" placeholder="https://open.feishu.cn/open-apis/bot/v2/hook/..." value="${esc(c.feishu_url || '')}">
          </label>
        </div>
        <div class="notify-fields" data-nprovider="telegram">
          <label class="field">Bot Token
            <input id="notifyTelegramToken" type="text" placeholder="123456:ABC-DEF..." value="${esc(c.telegram_token || '')}">
          </label>
          <label class="field">Chat ID
            <input id="notifyTelegramChat" type="text" placeholder="你的用户 ID 或群组 ID（如 -1001234567890）" value="${esc(c.telegram_chat_id || '')}">
          </label>
        </div>
        <div class="notify-fields" data-nprovider="webhook">
          <label class="field">Webhook 地址
            <input id="notifyWebhookUrl" type="url" placeholder="https://example.com/hook" value="${esc(c.webhook_url || '')}">
          </label>
          <p class="muted small" style="margin:0">POST JSON：event=new_mail、title、text、mailbox、from、subject、preview。</p>
        </div>
        <div class="form-row" style="margin-top:14px">
          <button id="notifySaveBtn" class="btn primary">保存设置</button>
          <button id="notifyTestBtn" class="btn ghost">保存并发送测试</button>
        </div>
      </div>`;
    const syncFields = () => {
      const p = $('notifyProvider').value;
      document.querySelectorAll('[data-nprovider]').forEach((el) => el.classList.toggle('hidden', el.dataset.nprovider !== p));
    };
    $('notifyProvider').onchange = syncFields;
    syncFields();
    const collect = () => ({
      enabled: $('notifyEnabled').checked,
      provider: $('notifyProvider').value,
      bark_url: $('notifyBarkUrl').value.trim(),
      feishu_url: $('notifyFeishuUrl').value.trim(),
      telegram_token: $('notifyTelegramToken').value.trim(),
      telegram_chat_id: $('notifyTelegramChat').value.trim(),
      webhook_url: $('notifyWebhookUrl').value.trim(),
    });
    $('notifySaveBtn').onclick = async () => {
      try {
        await api('/api/admin/notify', { method: 'PUT', body: collect() });
        toast('通知设置已保存');
      } catch (e) { toast(e.message, 'error'); }
    };
    $('notifyTestBtn').onclick = async () => {
      const btn = $('notifyTestBtn');
      btn.disabled = true;
      try {
        await api('/api/admin/notify', { method: 'PUT', body: collect() });
        await api('/api/admin/notify/test', { method: 'POST' });
        toast('测试通知已发送，请检查接收端');
      } catch (e) { toast(e.message, 'error'); }
      finally { btn.disabled = false; }
    };
  } catch (e) { adminErr(e); }
}

async function renderAdminBackups() {
  try {
    const backups = await api('/api/admin/backups');
    $('adminContent').innerHTML = `
      <div class="card">
        <div class="card-head">
          <div><h3>数据备份与恢复</h3><p class="muted small" style="margin:4px 0 0">备份包含完整 Maildir 邮件文件与账户/域名配置，带 SHA-256 完整性清单。</p></div>
          <button id="admBackupNowBtn" class="btn primary">立即创建备份</button>
        </div>
        <div class="table-wrap"><table class="data-table">
          <thead><tr><th>备份文件</th><th>大小</th><th>创建时间</th><th style="text-align:right">操作</th></tr></thead>
          <tbody>${backups.map((b) => `<tr>
            <td><strong>${esc(b.name)}</strong></td>
            <td>${formatBytes(b.size_bytes)}</td>
            <td>${formatDateFull(b.created_at)}</td>
            <td style="text-align:right;white-space:nowrap">
              <a class="btn ghost sm" href="/api/admin/backups/${encodeURIComponent(b.name)}/download" download>下载</a>
              <button class="btn ghost sm" data-verify-bk="${esc(b.name)}">校验</button>
              <button class="btn subtle sm" data-restore-bk="${esc(b.name)}">恢复</button>
              <button class="btn danger sm" data-del-bk="${esc(b.name)}">删除</button>
            </td>
          </tr>`).join('') || '<tr><td colspan="4" class="muted">还没有备份文件，点击右上角立即备份</td></tr>'}</tbody>
        </table></div>
      </div>`;
    $('admBackupNowBtn').onclick = async (e) => {
      const btn = e.currentTarget;
      btn.disabled = true;
      btn.textContent = '正在备份…';
      try { await api('/api/admin/backups', { method: 'POST' }); toast('备份创建成功'); renderAdminBackups(); }
      catch (err) { toast(err.message, 'error'); btn.disabled = false; btn.textContent = '立即创建备份'; }
    };
    document.querySelectorAll('[data-verify-bk]').forEach((btn) => {
      btn.onclick = async () => {
        try {
          const r = await api(`/api/admin/backups/${encodeURIComponent(btn.dataset.verifyBk)}/verify`, { method: 'POST' });
          toast(`完整性校验通过（${r.files} 个文件）`);
        } catch (e) { toast(e.message, 'error', 6000); }
      };
    });
    document.querySelectorAll('[data-restore-bk]').forEach((btn) => {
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
    document.querySelectorAll('[data-del-bk]').forEach((btn) => {
      btn.onclick = async () => {
        if (!(await confirmBox('删除备份文件', '确定删除备份 ' + btn.dataset.delBk + ' 吗？', '删除'))) return;
        try { await api('/api/admin/backups/' + encodeURIComponent(btn.dataset.delBk), { method: 'DELETE' }); toast('备份已删除'); renderAdminBackups(); }
        catch (e) { toast(e.message, 'error'); }
      };
    });
  } catch (e) { adminErr(e); }
}

// --- Mobile sidebar & shortcuts ---
function closeMobileSidebar() {
  $('sidebar').classList.remove('open');
  $('sidebarBackdrop').classList.add('hidden');
}
$('openSidebarBtn').onclick = () => { $('sidebar').classList.add('open'); $('sidebarBackdrop').classList.remove('hidden'); };
$('closeMobileSidebar').onclick = closeMobileSidebar;
$('sidebarBackdrop').onclick = closeMobileSidebar;

document.addEventListener('keydown', (e) => {
  if (e.key === 'Escape') {
    if (dialogResolve) { closeDialog(false); return; }
    if (!$('composeModal').classList.contains('hidden')) { $('closeCompose').click(); return; }
    if (!$('dialogModal').classList.contains('hidden')) { closeDialog(false); return; }
    closeMobileSidebar();
    $('readPane').classList.remove('mobile-open');
    return;
  }
  if (dialogResolve && e.key === 'Enter' && e.target.tagName !== 'TEXTAREA') {
    e.preventDefault(); closeDialog(true); return;
  }
  const tag = (e.target.tagName || '').toLowerCase();
  if (tag === 'input' || tag === 'textarea' || tag === 'select' || e.target.isContentEditable || e.ctrlKey || e.metaKey || e.altKey) return;
  if (state.mode !== 'mail') return;
  if (e.key === '/') { e.preventDefault(); $('searchInput').focus(); }
  else if (e.key === 'c' || e.key === 'C') { e.preventDefault(); openCompose({}); }
  else if (e.key === 'r' || e.key === 'R') { e.preventDefault(); loadMessages(); }
  else if ((e.key === 'j' || e.key === 'k') && state.messages.length) {
    e.preventDefault();
    stepMessage(e.key === 'j' ? 1 : -1);
  }
});

// Auto refresh folder counts quietly every 45s while in mail view.
setInterval(() => {
  if (state.email && state.mode === 'mail' && !messageListRequest && $('composeModal').classList.contains('hidden') && document.visibilityState === 'visible') {
    loadMessages(true);
  }
}, 45000);

hydrateIcons();
api('/api/me').then(async (me) => {
  Object.assign(state, { email: me.email, isAdmin: me.is_admin });
  await refreshMe(me);
  showApp();
  loadMessages();
}).catch(() => { showLogin(); });
