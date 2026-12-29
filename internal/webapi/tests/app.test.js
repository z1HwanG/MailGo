// Lightweight source-function regression tests (no browser or dependencies).
// Run: node internal/webapi/tests/app.test.js
'use strict';

const assert = require('assert');
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'static', 'app.js'), 'utf8');

function fn(name) {
  let idx = source.indexOf('function ' + name + '(');
  const asyncIdx = source.lastIndexOf('async ', idx);
  if (asyncIdx === idx - 6) idx = asyncIdx;
  let depth = 0;
  const start = source.indexOf('{', idx);
  for (let i = start; i < source.length; i++) {
    if (source[i] === '{') depth++;
    else if (source[i] === '}' && --depth === 0) return source.slice(idx, i + 1);
  }
  throw new Error('missing function ' + name);
}

function harness(fetchImpl) {
  const els = new Map(), rmBtns = [], calls = { compose: [], toast: [] };
  const $ = (id) => {
    if (!els.has(id)) {
      const classes = new Set();
      els.set(id, {
        value: '', innerHTML: '', innerText: '', textContent: '', disabled: false, setAttribute() {}, removeAttribute() {},
        classList: { add(c) { classes.add(c); }, remove(c) { classes.delete(c); }, toggle() {}, contains(c) { return classes.has(c); } },
      });
    }
    return els.get(id);
  };
  const sb = {
    console, Number, String, Map, Set, Promise, setTimeout: () => {}, clearInterval() {}, setInterval: () => {},
    File: class { constructor(parts, name, opts = {}) { this.name = name; this.type = opts.type; this.size = 3; } },
    FormData: class { constructor() { this.items = []; } append(...a) { this.items.push(a); } },
    state: { email: 'me@example.com', folder: 'Drafts', quickView: '', query: 'q', selectedId: null, messages: [] },
    composeFiles: [], COMPOSE_INPUT_IDS: [], COMPOSE_CONTROL_IDS: [], draftSessionSeq: 0,
    document: {
      querySelector: () => null,
      querySelectorAll: (s) => {
        if (s !== '[data-rmatt]') return [];
        if (!rmBtns.length && sb.composeFiles.length) {
          rmBtns.push(...sb.composeFiles.map((_, i) => ({ dataset: { rmatt: String(i) } })));
        }
        return rmBtns;
      },
    },
    window: { innerWidth: 1200 }, $,
    fetch: fetchImpl || (async () => ({ ok: true, blob: async () => ({ size: 3 }) })),
    toast: (...a) => calls.toast.push(a),
    resetComposeControls() {}, setComposeMode() {}, markComposeEdited() { sb.state.compose.dirty = true; sb.state.compose.editVersion++; },
    closeCurrentDetail() {}, hasFlag: () => true, loadFolders: () => ({ catch() {} }),
    extractTextFromHTML: (s) => s, esc: (s) => String(s || ''), formatBytes: String, formatDateFull: String,
    analyzeEmailHTML: () => ({ text: '', hasRemote: false, hasVisible: false }), plainTextToEmailHTML: (s) => s,
    initialsFromEmail: () => 'A', avatarColor: () => '#000',
    renderAuthBadges() {}, renderBodyView() {}, renderAttachments() {}, updateStarBtn() {},
    openCompose(opts) {
      vm.runInContext('openMessageSeq++;', sb);
      $('msgDetail').classList.remove('detail-loading');
      calls.compose.push(opts);
      sb.composeFiles = [...(opts.files || [])];
      sb.state.compose = { draftId: opts.draftId || 0, isHTML: true, dirty: false, editVersion: 0 };
      $('toInput').value = opts.to || ''; $('ccInput').value = opts.cc || ''; $('bodyInput').value = opts.text || '';
      rmBtns.length = 0;
      sb.renderComposeAttachments();
    },
  };
  vm.createContext(sb);
  vm.runInContext('let openMessageSeq = 0;', sb);
  for (const name of [
    'addressEmailOf', 'splitAddressInput', 'replyAllFields',
    'quoteBlock', 'replyToMessage', 'loadMessageAttachmentFiles', 'renderComposeAttachments', 'buildComposeForm', 'openDraft', 'openMessage', 'loadVersion',
  ]) vm.runInContext(fn(name), sb);
  return { sb, $, rmBtns, calls };
}

function uiHarness(extra = {}) {
  const calls = {
    api: [], toast: [], compose: [], dialogs: [], stepMessage: [],
    loadMessages: 0, showLogin: 0, showMailMode: 0, closeMobileSidebar: 0,
    clearSelection: 0, resetSearchInput: 0, showApp: 0,
  };
  const els = new Map();
  const documentListeners = {};
  let activeElement = null;
  let mailboxHtmlCache = '';
  let mailboxCache = [];
  let folderHtmlCache = '';
  let folderCache = [];
  const initialClasses = {
    accountMenu: ['hidden'],
    accountMailboxSection: ['hidden'],
    backToMyMailboxBtn: ['hidden'],
    accountMenuBadge: ['hidden'],
    composeModal: ['hidden'],
    dialogModal: ['hidden'],
    adminView: ['hidden'],
    loginView: ['hidden'],
    sidebarBackdrop: ['hidden'],
    clearSearchBtn: ['hidden'],
    listNotice: ['hidden'],
    batchBar: ['hidden'],
    adminPageDesc: ['hidden'],
  };

  function createElement(id, classes = []) {
    const set = new Set(classes);
    const attrs = {};
    const el = {
      id, tagName: String(id || 'div').toUpperCase(), value: '', innerHTML: '', innerText: '', textContent: '',
      disabled: false, title: '', checked: false, dataset: {}, style: {}, parentElement: null,
      classList: {
        add(...cs) { cs.forEach((c) => set.add(c)); },
        remove(...cs) { cs.forEach((c) => set.delete(c)); },
        toggle(c, force) {
          const on = force === undefined ? !set.has(c) : !!force;
          if (on) set.add(c); else set.delete(c);
          return on;
        },
        contains(c) { return set.has(c); },
      },
      setAttribute(name, value) { attrs[name] = String(value); },
      getAttribute(name) { return Object.prototype.hasOwnProperty.call(attrs, name) ? attrs[name] : null; },
      removeAttribute(name) { delete attrs[name]; },
      addEventListener() {},
      removeEventListener() {},
      appendChild(child) { child.parentElement = el; return child; },
      focus() { activeElement = el; },
      click() { if (typeof el.onclick === 'function') el.onclick(); },
      contains(node) { return node === el; },
      getBoundingClientRect() { return { top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0 }; },
      querySelector() { return null; },
      querySelectorAll() { return []; },
      remove() {},
    };
    return el;
  }

  function parseButtonTags(html) {
    const out = [];
    const tagRe = /<button\b([^>]*)>/gi;
    let m;
    while ((m = tagRe.exec(html))) {
      const attrs = {};
      const attrRe = /([a-zA-Z_:][-a-zA-Z0-9_:.]*)(?:="([^"]*)")?/g;
      let a;
      while ((a = attrRe.exec(m[1]))) attrs[a[1]] = a[2] === undefined ? '' : a[2];
      out.push({ attrs, tag: m[0] });
    }
    return out;
  }

  function parseFolderButtons() {
    const html = String(getEl('folderNav').innerHTML || '');
    if (html === folderHtmlCache) return folderCache;
    folderHtmlCache = html;
    folderCache = [];
    for (const { attrs } of parseButtonTags(html)) {
      const classes = (attrs.class || '').split(/\s+/).filter(Boolean);
      if (!attrs['data-folder'] || !classes.includes('nav-item')) continue;
      const btn = createElement('folder-' + attrs['data-folder'], classes);
      btn.dataset.folder = attrs['data-folder'];
      btn.setAttribute('aria-pressed', attrs['aria-pressed'] || 'false');
      folderCache.push(btn);
    }
    return folderCache;
  }

  function parseMailboxOptions() {
    const html = String(getEl('accountMailboxList').innerHTML || '');
    if (html === mailboxHtmlCache) return mailboxCache;
    mailboxHtmlCache = html;
    mailboxCache = [];
    for (const { attrs, tag } of parseButtonTags(html)) {
      if (attrs.role !== 'menuitemradio' || attrs['data-mailbox-idx'] === undefined) continue;
      const btn = createElement('mailbox-option-' + attrs['data-mailbox-idx'], (attrs.class || '').split(/\s+/).filter(Boolean));
      btn.dataset.mailboxIdx = attrs['data-mailbox-idx'];
      btn.setAttribute('role', 'menuitemradio');
      btn.setAttribute('aria-checked', attrs['aria-checked'] || 'false');
      if (/\sdisabled(?=[\s/>])/.test(tag)) btn.disabled = true;
      mailboxCache.push(btn);
    }
    return mailboxCache;
  }

  function accountMenuItems() {
    const items = [...parseMailboxOptions()];
    for (const id of ['backToMyMailboxBtn', 'changePassBtn', 'logoutBtn']) items.push(getEl(id));
    return items.filter((el) => !el.classList.contains('hidden') && !el.disabled);
  }

  function getEl(id) {
    if (!els.has(id)) {
      const el = createElement(id, initialClasses[id] || []);
      els.set(id, el);
      if (id === 'accountMailboxList') {
        el.querySelectorAll = (sel) => (sel === '[data-mailbox-idx]' ? parseMailboxOptions() : []);
        el.querySelector = (sel) => {
          if (sel.includes('.account-mailbox-option') && sel.includes('aria-checked="true"')) {
            return parseMailboxOptions().find((btn) => btn.classList.contains('account-mailbox-option')
              && btn.getAttribute('aria-checked') === 'true'
              && !(sel.includes(':not(:disabled)') && btn.disabled)) || null;
          }
          return null;
        };
      } else if (id === 'accountMenu') {
        el.querySelectorAll = (sel) => (sel.includes('.account-menu-item') ? accountMenuItems() : []);
        el.querySelector = (sel) => (sel.includes('.account-menu-item') ? (accountMenuItems()[0] || null) : null);
        el.contains = (node) => !!node && (node === el || accountMenuItems().includes(node));
      } else if (id === 'accountMenuWrap') {
        el.contains = (node) => {
          if (!node) return false;
          if (node === el) return true;
          for (const child of els.values()) if (child === node) return true;
          return accountMenuItems().includes(node);
        };
      }
    }
    return els.get(id);
  }

  const document = {
    documentElement: { dataset: { theme: '' } },
    body: createElement('body'),
    getElementById: (id) => getEl(id),
    querySelector: () => null,
    querySelectorAll: (sel) => {
      if (sel === '[data-quickview]') return extra.quickviewButtons || [];
      if (sel === '#folderNav [data-folder]') return parseFolderButtons();
      return [];
    },
    createElement: (tag) => createElement(tag),
    addEventListener(type, handler) { (documentListeners[type] ||= []).push(handler); },
  };
  Object.defineProperty(document, 'activeElement', { get: () => activeElement, set: (el) => { activeElement = el; } });

  const themeStore = new Map(Object.entries(extra.themeStorage || {}));
  const localStorage = {
    getItem: (key) => (themeStore.has(key) ? themeStore.get(key) : null),
    setItem: (key, value) => themeStore.set(key, String(value)),
    removeItem: (key) => themeStore.delete(key),
  };
  const state = Object.assign({
    email: '', account: '', canSwitch: false, isAdmin: false, folder: 'INBOX', quickView: '', filter: 'all',
    query: '', offset: 0, limit: 30, total: 0, stats: {}, folders: [], messages: [], warnings: [],
    selectedId: null, selectedIds: new Set(), currentMsg: null, mode: 'mail', adminTab: 'overview',
  }, extra.state || {});
  const sb = {
    console, Number, String, Map, Set, Promise, URLSearchParams, AbortController,
    setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
    localStorage,
    window: { innerWidth: extra.innerWidth || 1200, innerHeight: extra.innerHeight || 800, matchMedia: () => ({ matches: false }), addEventListener() {}, getSelection: () => null },
    location: { origin: 'https://mail.example' },
    document, $: getEl, state,
    esc: (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])),
    ICONS: { inbox: '', send: '', file: '', trash: '', folder: '' },
    initialsFromEmail: (raw) => String(raw || '?').trim().charAt(0).toUpperCase() || '?',
    avatarColor: () => '#000',
    folderLabel: (f) => ({ INBOX: '收件箱', Sent: '已发送', Drafts: '草稿箱', Trash: '已删除' })[f] || f,
    folderIcon: () => 'folder',
    formatBytes: String,
    formatDateShort: String,
    hasFlag: (flags, target) => (flags || []).some((f) => String(f).toLowerCase() === String(target).toLowerCase()),
    toast: (...args) => calls.toast.push(args),
    api: async (path, opts = {}) => {
      calls.api.push({ path, opts });
      if (path === '/api/mailboxes') return { mailboxes: extra.mailboxes || [] };
      if (path === '/api/version') return { version: extra.version || 'v0.0.1' };
      return {};
    },
    formDialog: async (opts) => {
      calls.dialogs.push(opts);
      return extra.dialogResult || null;
    },
    loadMessages: () => { calls.loadMessages++; return Promise.resolve(); },
    stepMessage: (delta) => calls.stepMessage.push(delta),
    openCompose: (opts) => calls.compose.push(opts),
    showLogin: () => {
      calls.showLogin++;
      Object.assign(state, { email: '', account: '', canSwitch: false, isAdmin: false, folders: [], messages: [], total: 0, query: '', filter: 'all', offset: 0, mode: 'mail', quickView: '' });
      getEl('loginView').classList.remove('hidden');
      getEl('appView').classList.add('hidden');
    },
    showMailMode: () => {
      calls.showMailMode++;
      vm.runInContext('__showMailMode()', sb);
    },
    refreshMe: async () => state,
    showApp: () => { calls.showApp++; },
    loadFolders: () => Promise.resolve(),
    closeMobileSidebar: () => {
      calls.closeMobileSidebar++;
      getEl('sidebar').classList.remove('open');
      getEl('sidebarBackdrop').classList.add('hidden');
    },
    clearSelection: () => { calls.clearSelection++; },
    resetSearchInput: () => {
      calls.resetSearchInput++;
      getEl('searchInput').value = '';
      getEl('clearSearchBtn').classList.add('hidden');
    },
    closeContextMenu: () => {},
    closeCurrentDetail: () => {},
    renderBatchBar: () => {},
    renderListNotice: () => {},
  };

  vm.createContext(sb);
  vm.runInContext(
    "let mailboxList = []; let accountMenuOpen = false; let mailboxSwitching = false; let mailboxSwitchSeq = 0; " +
    "let folderNavHTML = ''; let messageListHTML = ''; let searchTimer = null; " +
    "let messageListRequest = null; let dialogResolve = null; const starPending = new Map();",
    sb
  );
  for (const name of [
    'applyTheme', 'toggleTheme',
    'canSwitchMailboxes', 'loginAccount', 'isViewingOtherMailbox', 'isAccountMenuOpen', 'closeAccountMenu',
    'updateAccountTrigger', 'renderAccountMenu', 'openAccountMenu', 'handleAccountMenuTriggerKeydown',
    'handleAccountMenuKeydown', 'handleAccountDocumentPointerDown', 'setupAccountMenu', 'switchToMailbox',
    'handleLogout', 'handleChangePassword',
    'syncFilterControl', 'listScopeLabel', 'formatListRange', 'updateListSummary', 'renderMessageList',
    'renderBatchBar', 'syncSelectAllBox', 'updateStarBtn', 'syncListItemFlags', 'toggleMessageStar',
    'updateFolderNavCounts',
    'updateFolderHeader', 'applyFilterSelection', 'openQuickView', 'renderFolderNav', 'syncShellLayout',
    'handleGlobalKeydown',
  ]) vm.runInContext(fn(name), sb);
  vm.runInContext(fn('showMailMode').replace('function showMailMode(', 'function __showMailMode('), sb);
  vm.runInContext(fn('loadMessages').replace('async function loadMessages(', 'async function __loadMessages('), sb);
  const actualLoadMessages = sb.__loadMessages;
  sb.loadMessages = (...args) => { calls.loadMessages++; return actualLoadMessages(...args); };
  for (const name of ['fitAccountMenu', 'handleViewportResize', 'focusAccountEntry']) {
    if (source.includes('function ' + name + '(')) vm.runInContext(fn(name), sb);
  }

  return { sb, $: getEl, calls, document, els, loadMessages: sb.__loadMessages };
}

function deferredSwitchHarness(extra) {
  const ui = uiHarness(extra);
  const mailboxes = extra.mailboxes || [];
  const baseApi = ui.sb.api;
  let settle;
  ui.sb.api = (path, opts = {}) => {
    if (path === '/api/mailboxes') return Promise.resolve({ mailboxes });
    if (path === '/api/switch-mailbox') {
      ui.calls.api.push({ path, opts });
      return new Promise((resolve, reject) => { settle = { resolve, reject }; });
    }
    return baseApi(path, opts);
  };
  return { ui, getSettle: () => settle };
}

(async () => {
  const h = harness();
  const draft = {
    id: 12, folder: 'Drafts', to: '"Doe, John" <john@example.com>', cc: 'cc@example.com',
    subject: 'S', body: 'B', attachments: [{ index: 0, filename: 'report.pdf', content_type: 'application/pdf' }],
  };
  h.sb.api = async () => draft;
  await h.sb.openDraft(12);
  const form = h.sb.buildComposeForm();
  assert.strictEqual(form.items.filter((i) => i[0] === 'attachments').length, 1);
  assert.strictEqual(form.items.find((i) => i[0] === 'draft_id')[1], '12');
  assert.strictEqual(form.items.find((i) => i[0] === 'to')[1], '"Doe, John" <john@example.com>');
  assert.strictEqual(h.rmBtns.length, 1);
  h.rmBtns[0].onclick();
  assert.strictEqual(h.sb.state.compose.dirty, true, 'removing attachment marks draft dirty');
  assert.strictEqual(h.sb.composeFiles.length, 0);

  const fail = harness(async () => ({ ok: false, status: 404 }));
  fail.sb.api = async () => draft;
  await fail.sb.openDraft(12);
  assert.strictEqual(fail.calls.compose.length, 0);
  assert(fail.calls.toast.some((t) => String(t[0]).includes('阻止')));

  let release;
  const slow = harness(async () => { await new Promise((r) => { release = r; }); return { ok: true, blob: async () => ({}) }; });
  slow.sb.api = async () => draft;
  const pending = slow.sb.openDraft(12);
  await new Promise((r) => setTimeout(r, 5));
  slow.sb.openCompose({ to: 'fresh@example.com' });
  release();
  await pending;
  assert.strictEqual(slow.calls.compose.length, 1, 'stale draft response ignored after new compose');

  const ra = h.sb.replyAllFields({
    from: 's@example.com', to: 'me@example.com, "Doe, John" <john@example.com>',
    cc: 'cc@example.com, john@example.com, ME@example.com',
  });
  assert.deepStrictEqual(JSON.parse(JSON.stringify(ra)), { to: 's@example.com, "Doe, John" <john@example.com>', cc: 'cc@example.com' });
  assert.deepStrictEqual(JSON.parse(JSON.stringify(h.sb.splitAddressInput('"john doe"@example.com, user@example.com (Name)'))),
    ['"john doe"@example.com', 'user@example.com (Name)']);

  await h.sb.openMessage(12);
  assert.strictEqual(h.sb.state.compose.draftId, 12);
  assert.strictEqual(h.$('msgDetail').classList.contains('detail-loading'), false, 'opening a draft clears detail loading state');
  const normal = harness();
  normal.sb.api = async () => ({ id: 32, folder: 'INBOX', subject: 'n', from: 'a@b.co', body: 'hi', html: '' });
  await normal.sb.openMessage(32);
  assert.strictEqual(normal.sb.state.currentMsg.id, 32);
  assert.strictEqual(normal.calls.compose.length, 0, 'INBOX message must not open in draft editor');

  let releaseFwd;
  const fwd = harness(async () => {
    await new Promise((r) => { releaseFwd = r; });
    return { ok: true, blob: async () => ({}) };
  });
  fwd.sb.state.currentMsg = {
    id: 55, from: 'a@b.co', subject: 'FW', body: 'hi', attachments: [{ index: 0, filename: 'a.txt' }],
  };
  fwd.sb.replyToMessage('forward');
  await new Promise((r) => setTimeout(r, 5));
  fwd.sb.openCompose({ to: 'other@example.com' });
  releaseFwd();
  await new Promise((r) => setTimeout(r, 10));
  assert.strictEqual(fwd.calls.compose.length, 1, 'stale forward attachments must not overwrite new compose');

  for (const [version, want] of [
    ['v0.0.10', 'v0.0.10'],
    ['0.0.10', 'v0.0.10'],
    ['dev', 'dev'],
    ['dev-f1aeff5', 'dev-f1aeff5'],
    ['', ''],
  ]) {
    const vh = harness();
    vh.sb.api = async (path) => (path === '/api/version' ? { version } : {});
    await vh.sb.loadVersion();
    assert.strictEqual(vh.$('appVersion').textContent, want, `sidebar version for ${JSON.stringify(version)}`);
    assert.strictEqual(vh.$('loginVersion').textContent, want, `login version for ${JSON.stringify(version)}`);
  }

  // T2: list range/summary reflects filter, search, and quick view scope.
  const listUi = uiHarness({
    state: { total: 57, offset: 30, limit: 20, filter: 'unread', query: '发票' },
  });
  assert.strictEqual(listUi.sb.listScopeLabel(), '未读 · 搜索“发票”');
  assert.strictEqual(listUi.sb.formatListRange(), '未读 · 搜索“发票” · 31-50 / 共 57 封');
  listUi.sb.state.folder = 'Sent';
  listUi.sb.state.offset = 40;
  listUi.sb.state.quickView = 'unread';
  listUi.sb.applyFilterSelection('starred');
  assert.strictEqual(listUi.sb.state.filter, 'starred');
  assert.strictEqual(listUi.sb.state.quickView, '', 'filter change clears quick-view mode');
  assert.strictEqual(listUi.sb.state.folder, 'Sent', 'filter change preserves folder');
  assert.strictEqual(listUi.sb.state.query, '发票', 'filter change preserves search');
  assert.strictEqual(listUi.sb.state.offset, 0);
  assert.strictEqual(listUi.$('filterSelect').value, 'starred');
  assert.strictEqual(listUi.calls.loadMessages, 1);

  const quickUi = uiHarness({
    state: { folder: 'Sent', query: 'hello', filter: 'unread', quickView: 'unread', offset: 40, total: 80 },
  });
  quickUi.$('searchInput').value = 'hello';
  quickUi.$('clearSearchBtn').classList.remove('hidden');
  quickUi.sb.openQuickView('starred');
  assert.strictEqual(quickUi.sb.state.quickView, 'starred');
  assert.strictEqual(quickUi.sb.state.folder, 'INBOX', 'quick view jumps to INBOX');
  assert.strictEqual(quickUi.sb.state.filter, 'starred');
  assert.strictEqual(quickUi.sb.state.query, '');
  assert.strictEqual(quickUi.sb.state.offset, 0);
  assert.strictEqual(quickUi.$('searchInput').value, '');
  assert(quickUi.$('clearSearchBtn').classList.contains('hidden'));
  assert.strictEqual(quickUi.calls.resetSearchInput, 1);
  assert.strictEqual(quickUi.calls.showMailMode, 1);
  assert.strictEqual(quickUi.calls.loadMessages, 1);

  const emptyUi = uiHarness({ state: { total: 0, offset: 60, limit: 30, messages: [] } });
  emptyUi.$('prevPageBtn').disabled = false;
  emptyUi.$('nextPageBtn').disabled = false;
  emptyUi.sb.state.mode = 'mail';
  const zeroOffsets = [];
  emptyUi.sb.api = async (path) => {
    zeroOffsets.push(Number(new URL(path, 'https://mail.example').searchParams.get('offset')));
    return { total: 0, messages: [], stats: {} };
  };
  await emptyUi.loadMessages();
  assert.deepStrictEqual(zeroOffsets, [60], 'zero total does not refetch');
  assert.strictEqual(emptyUi.sb.state.offset, 0, 'empty list normalizes offset');
  assert.strictEqual(emptyUi.$('listRangeText').textContent, '0 封邮件');
  assert.strictEqual(emptyUi.$('prevPageBtn').disabled, true);
  assert.strictEqual(emptyUi.$('nextPageBtn').disabled, true);
  assert(emptyUi.$('msgList').innerHTML.includes('这里空空如也'));

  // T2: an out-of-range page response refetches the last valid page instead of rendering a clamped empty page.
  for (const [startOffset, total, lastOffset, range] of [
    [30, 30, 0, '1-30 / 共 30 封'],
    [60, 50, 30, '31-50 / 共 50 封'],
  ]) {
    const clampUi = uiHarness({ state: { total: 45, offset: startOffset, limit: 30, messages: [] } });
    const offsets = [];
    clampUi.sb.api = async (path) => {
      const offset = Number(new URL(path, 'https://mail.example').searchParams.get('offset'));
      offsets.push(offset);
      return {
        total,
        messages: offset === lastOffset ? [{ id: 1, folder: 'INBOX', from: 'a@b.co', subject: 's', date: '', flags: ['\\Seen'] }] : [],
        stats: {},
      };
    };
    await clampUi.loadMessages();
    assert.deepStrictEqual(offsets, [startOffset, lastOffset], 'out-of-range offset refetches last valid page once');
    assert.strictEqual(clampUi.sb.state.offset, lastOffset);
    assert.strictEqual(clampUi.sb.state.total, total);
    assert.strictEqual(clampUi.sb.state.messages.length, 1);
    assert.strictEqual(clampUi.$('listRangeText').textContent, range);
    assert(clampUi.$('msgList').innerHTML.includes('data-id="1"'));
    assert.strictEqual(clampUi.$('prevPageBtn').disabled, lastOffset <= 0);
    assert.strictEqual(clampUi.$('nextPageBtn').disabled, true);
  }

  const normalUi = uiHarness({ state: { total: 45, offset: 30, limit: 30, messages: [] } });
  const normalOffsets = [];
  normalUi.sb.api = async (path) => {
    normalOffsets.push(Number(new URL(path, 'https://mail.example').searchParams.get('offset')));
    return { total: 45, messages: [{ id: 2, folder: 'INBOX', from: 'a@b.co', subject: 'n', date: '', flags: ['\\Seen'] }], stats: {} };
  };
  await normalUi.loadMessages();
  assert.deepStrictEqual(normalOffsets, [30], 'normal last page does not refetch');
  assert.strictEqual(normalUi.$('listRangeText').textContent, '31-45 / 共 45 封');
  assert.strictEqual(normalUi.$('prevPageBtn').disabled, false);
  assert.strictEqual(normalUi.$('nextPageBtn').disabled, true);

  const retryCapUi = uiHarness({ state: { total: 100, offset: 100, limit: 1, messages: [] } });
  const retryCapOffsets = [];
  retryCapUi.sb.api = async (path) => {
    const offset = Number(new URL(path, 'https://mail.example').searchParams.get('offset'));
    retryCapOffsets.push(offset);
    if (retryCapOffsets.length <= 2) return { total: Math.max(1, offset), messages: [], stats: {} };
    return { total: 99, messages: [{ id: 9, folder: 'INBOX', from: 'a@b.co', subject: 'ok', date: '', flags: ['\\Seen'] }], stats: {} };
  };
  await retryCapUi.loadMessages();
  assert.deepStrictEqual(retryCapOffsets, [100, 99], 'clamp refetch is bounded to one corrective retry');
  assert.strictEqual(retryCapUi.sb.state.offset, 98);
  assert(retryCapUi.$('listRangeText').textContent.includes('结果已变化'));
  assert(!retryCapUi.$('listRangeText').textContent.includes('99-99'));
  assert(retryCapUi.$('msgList').innerHTML.includes('结果已变化'));
  assert.strictEqual(retryCapUi.$('prevPageBtn').disabled, false, 'previous page stays usable after stale result');
  assert.strictEqual(retryCapUi.$('nextPageBtn').disabled, true);
  retryCapUi.sb.state.offset = Math.max(0, retryCapUi.sb.state.offset - retryCapUi.sb.state.limit);
  await retryCapUi.loadMessages();
  assert.strictEqual(retryCapUi.$('listRangeText').textContent, '98-98 / 共 99 封');
  assert.strictEqual(retryCapUi.sb.state.messages.length, 1);
  assert.strictEqual(retryCapUi.$('nextPageBtn').disabled, false);

  // T2: local unstar removal on the last page refetches the valid page with filter/search params.
  for (const [query, range] of [
    ['', '星标 · 1-30 / 共 30 封'],
    ['发票', '星标 · 搜索“发票” · 1-30 / 共 30 封'],
  ]) {
    const rows = Array.from({ length: 30 }, (_, i) => ({
      id: i + 1, folder: 'INBOX', from: 'a@b.co', subject: 's' + i, date: '', flags: ['\\Seen', '\\Flagged'],
    }));
    const starUi = uiHarness({
      state: {
        folder: 'INBOX', filter: 'starred', quickView: '', query, offset: 30, limit: 30, total: 31,
        messages: [{ id: 31, folder: 'INBOX', from: 'a@b.co', subject: 'last', date: '', flags: ['\\Seen', '\\Flagged'] }],
        selectedIds: new Set([31]), currentMsg: { id: 31, folder: 'INBOX', flags: ['\\Seen', '\\Flagged'] },
      },
    });
    const listRequests = [];
    starUi.sb.api = async (path, opts = {}) => {
      starUi.calls.api.push({ path, opts });
      if (path === '/api/messages/31' && opts.method === 'PATCH') return {};
      if (path.startsWith('/api/messages?')) {
        const url = new URL(path, 'https://mail.example');
        const params = {
          offset: Number(url.searchParams.get('offset')),
          starred: url.searchParams.get('starred'),
          q: url.searchParams.get('q'),
          folder: url.searchParams.get('folder'),
        };
        listRequests.push(params);
        return { total: 30, messages: params.offset === 0 ? rows : [], stats: {} };
      }
      return {};
    };
    await starUi.sb.toggleMessageStar(31);
    assert.deepStrictEqual(listRequests,
      [{ offset: 0, starred: '1', q: query || null, folder: 'INBOX' }],
      'unstar last page refetches valid page with filter/search params');
    assert.strictEqual(starUi.sb.state.offset, 0);
    assert.strictEqual(starUi.sb.state.total, 30);
    assert.strictEqual(starUi.sb.state.messages.length, 30);
    assert.strictEqual(starUi.$('listRangeText').textContent, range);
    assert.strictEqual((starUi.$('msgList').innerHTML.match(/class="msg-item/g) || []).length, 30, 'rendered rows match range');
    assert.strictEqual(starUi.$('prevPageBtn').disabled, true);
    assert.strictEqual(starUi.$('nextPageBtn').disabled, true);
    assert.strictEqual(starUi.sb.state.currentMsg.id, 31, 'open detail remains while list refreshes');
    assert(!starUi.sb.state.currentMsg.flags.includes('\\Flagged'));
    assert.strictEqual(starUi.$('starMsgBtn').textContent, '☆');
    assert.strictEqual(starUi.calls.toast.length, 0);
  }

  let resolveStaleRetry;
  const staleUi = uiHarness({ state: { folder: 'INBOX', offset: 60, limit: 30, messages: [] } });
  staleUi.sb.api = (path) => {
    const url = new URL(path, 'https://mail.example');
    const folder = url.searchParams.get('folder');
    const offset = Number(url.searchParams.get('offset'));
    if (folder === 'INBOX' && offset === 60) return Promise.resolve({ total: 50, messages: [], stats: {} });
    if (folder === 'INBOX' && offset === 30) return new Promise((resolve) => { resolveStaleRetry = resolve; });
    return Promise.resolve({ total: 1, messages: [{ id: 7, folder: 'Sent', from: 'x@y.co', subject: 'new', date: '', flags: ['\\Seen'] }], stats: {} });
  };
  const staleFirst = staleUi.loadMessages();
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.strictEqual(typeof resolveStaleRetry, 'function');
  staleUi.sb.state.folder = 'Sent';
  staleUi.sb.state.offset = 0;
  await staleUi.loadMessages();
  assert.strictEqual(staleUi.sb.state.messages[0].id, 7);
  resolveStaleRetry({ total: 50, messages: [{ id: 1, folder: 'INBOX', from: 'old@x', subject: 'stale', date: '', flags: [] }], stats: {} });
  await staleFirst;
  assert.strictEqual(staleUi.sb.state.messages[0].id, 7, 'stale retry response cannot overwrite a newer context');

  const unreadEmpty = uiHarness({ state: { quickView: 'unread', filter: 'unread', total: 0 } });
  assert.strictEqual(unreadEmpty.sb.formatListRange(), '未读邮件 · 0 封邮件');

  // T2: folder navigation keeps unseen primary and total secondary badges.
  const folderUi = uiHarness({
    state: {
      mode: 'mail', folder: 'INBOX',
      folders: [
        { name: 'INBOX', total: 12, unseen: 3 },
        { name: 'Sent', total: 5, unseen: 0 },
      ],
    },
  });
  folderUi.sb.renderFolderNav();
  const folderHtml = folderUi.$('folderNav').innerHTML;
  const inboxHtml = folderHtml.slice(folderHtml.indexOf('data-folder="INBOX"'), folderHtml.indexOf('data-folder="Sent"'));
  const sentHtml = folderHtml.slice(folderHtml.indexOf('data-folder="Sent"'), folderHtml.indexOf('data-folder="Drafts"'));
  assert(inboxHtml.includes('<span class="nav-badge">3</span>'), 'unseen count stays primary badge');
  assert(sentHtml.includes('<span class="nav-badge soft">5</span>'), 'total count stays secondary badge');

  const folderClickUi = uiHarness({
    state: {
      mode: 'mail', folder: 'INBOX', quickView: 'unread', filter: 'starred', query: 'hello', offset: 60, total: 90,
      folders: [{ name: 'INBOX', total: 12, unseen: 3 }, { name: 'Sent', total: 5, unseen: 0 }],
    },
  });
  folderClickUi.$('searchInput').value = 'hello';
  folderClickUi.$('clearSearchBtn').classList.remove('hidden');
  folderClickUi.$('filterSelect').value = 'starred';
  folderClickUi.sb.renderFolderNav();
  const clickSent = folderClickUi.document.querySelectorAll('#folderNav [data-folder]').find((el) => el.dataset.folder === 'Sent');
  assert(clickSent);
  clickSent.onclick({ target: { closest: () => null } });
  assert.strictEqual(folderClickUi.sb.state.folder, 'Sent');
  assert.strictEqual(folderClickUi.sb.state.quickView, '');
  assert.strictEqual(folderClickUi.sb.state.filter, 'all');
  assert.strictEqual(folderClickUi.sb.state.query, '');
  assert.strictEqual(folderClickUi.sb.state.offset, 0);
  assert.strictEqual(folderClickUi.$('searchInput').value, '');
  assert(folderClickUi.$('clearSearchBtn').classList.contains('hidden'));
  assert.strictEqual(folderClickUi.$('filterSelect').value, 'all');
  assert.strictEqual(folderClickUi.$('folderTitle').textContent, '已发送');
  const afterClick = folderClickUi.document.querySelectorAll('#folderNav [data-folder]');
  const sentNow = afterClick.find((el) => el.dataset.folder === 'Sent');
  const inboxNow = afterClick.find((el) => el.dataset.folder === 'INBOX');
  assert(sentNow.classList.contains('active'));
  assert.strictEqual(sentNow.getAttribute('aria-pressed'), 'true');
  assert(!inboxNow.classList.contains('active'));
  assert.strictEqual(inboxNow.getAttribute('aria-pressed'), 'false');
  assert.strictEqual(folderClickUi.calls.resetSearchInput, 1);
  assert.strictEqual(folderClickUi.calls.clearSelection, 1);
  assert.strictEqual(folderClickUi.calls.closeMobileSidebar, 1);
  assert.strictEqual(folderClickUi.calls.loadMessages, 1);

  const layoutUi = uiHarness({ state: { isAdmin: true, mode: 'admin' }, innerWidth: 861 });
  layoutUi.sb.syncShellLayout();
  assert(!layoutUi.$('sidebarAdminNav').classList.contains('hidden'));
  assert.strictEqual(layoutUi.$('adminNavList').parentElement, layoutUi.$('sidebarAdminSlot'));
  assert(layoutUi.$('mobileAdminMenuBtn').classList.contains('hidden'));
  assert(!layoutUi.$('accountMenuWrap').classList.contains('hidden'));
  assert(!layoutUi.$('accountMenuBtn').classList.contains('hidden'));
  layoutUi.sb.window.innerWidth = 860;
  layoutUi.sb.syncShellLayout();
  assert(layoutUi.$('sidebarAdminNav').classList.contains('hidden'));
  assert.strictEqual(layoutUi.$('adminNavList').parentElement, layoutUi.$('adminSubnavHome'));
  assert(!layoutUi.$('mobileAdminMenuBtn').classList.contains('hidden'));
  assert(!layoutUi.$('accountMenuWrap').classList.contains('hidden'));
  assert(!layoutUi.$('accountMenuBtn').classList.contains('hidden'));

  // T3: the account menu works without mailbox switching permission.
  const singleUi = uiHarness({
    state: { email: 'me@example.com', account: 'me@example.com', canSwitch: false, isAdmin: false },
  });
  await singleUi.sb.setupAccountMenu();
  assert.strictEqual(singleUi.calls.api.filter((c) => c.path === '/api/mailboxes').length, 0,
    'single mailbox does not fetch /api/mailboxes');
  assert(singleUi.$('accountMailboxSection').classList.contains('hidden'));
  singleUi.sb.updateAccountTrigger();
  assert.strictEqual(singleUi.$('currentUser').textContent, 'me@example.com');
  assert.strictEqual(singleUi.$('accountIdentityHint').textContent, '');
  assert(singleUi.$('accountMenuBadge').classList.contains('hidden'));
  assert(singleUi.$('backToMyMailboxBtn').classList.contains('hidden'));
  assert.strictEqual(singleUi.$('changePassAccount').textContent, 'me@example.com');
  assert.strictEqual(singleUi.$('logoutAccount').textContent, 'me@example.com');
  singleUi.sb.openAccountMenu(true);
  assert(!singleUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(singleUi.$('accountMenuBtn').getAttribute('aria-expanded'), 'true');
  assert.strictEqual(singleUi.document.activeElement, singleUi.$('changePassBtn'),
    'first focusable menu action receives focus when there are no mailbox options');
  singleUi.sb.closeAccountMenu(true);
  assert(singleUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(singleUi.$('accountMenuBtn').getAttribute('aria-expanded'), 'false');
  assert.strictEqual(singleUi.document.activeElement, singleUi.$('accountMenuBtn'));

  // T3: managed multi-mailbox account menu, selection, keyboard, outside click, and admin/mobile layout.
  const managedUi = uiHarness({
    state: {
      email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true,
    },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  await managedUi.sb.setupAccountMenu();
  assert(managedUi.calls.api.some((c) => c.path === '/api/mailboxes'), 'managed user loads mailboxes');
  assert(managedUi.sb.isViewingOtherMailbox());
  assert.strictEqual(managedUi.$('currentUser').textContent, 'other@example.com');
  assert.strictEqual(managedUi.$('accountIdentityHint').textContent, '代管中 · 登录账号 me@example.com');
  assert(!managedUi.$('accountMenuBadge').classList.contains('hidden'));
  assert(!managedUi.$('backToMyMailboxBtn').classList.contains('hidden'));
  assert.strictEqual(managedUi.$('backToMyMailboxText').textContent, '返回我的邮箱（me@example.com）');
  assert.strictEqual(managedUi.$('changePassAccount').textContent, 'me@example.com');
  assert.strictEqual(managedUi.$('logoutAccount').textContent, 'me@example.com');
  assert(!managedUi.$('accountMailboxSection').classList.contains('hidden'));
  const mailboxHtml = managedUi.$('accountMailboxList').innerHTML;
  assert.strictEqual((mailboxHtml.match(/role="menuitemradio"/g) || []).length, 3);
  assert(mailboxHtml.includes('我的'));
  const options = managedUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]');
  assert.strictEqual(options.length, 3);
  assert.strictEqual(options[0].getAttribute('aria-checked'), 'false');
  assert.strictEqual(options[1].getAttribute('aria-checked'), 'true');
  assert(options[1].classList.contains('selected'));
  assert.strictEqual(options[2].getAttribute('aria-checked'), 'false');

  managedUi.sb.openAccountMenu(true);
  assert.strictEqual(managedUi.document.activeElement, options[1], 'selected mailbox option receives focus');
  const keyState = {};
  const menuKey = (key) => {
    const ev = {
      key, stopPropagation() { keyState.stopped = true; }, preventDefault() { keyState.prevented = true; },
    };
    managedUi.sb.handleAccountMenuKeydown(ev);
    keyState.prevented = false; keyState.stopped = false;
  };
  menuKey('ArrowDown');
  assert.strictEqual(managedUi.document.activeElement, options[2]);
  menuKey('End');
  assert.strictEqual(managedUi.document.activeElement, managedUi.$('logoutBtn'));
  menuKey('Home');
  assert.strictEqual(managedUi.document.activeElement, options[0]);
  menuKey('ArrowUp');
  assert.strictEqual(managedUi.document.activeElement, managedUi.$('logoutBtn'), 'arrow navigation wraps');
  menuKey('Escape');
  assert(managedUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(managedUi.document.activeElement, managedUi.$('accountMenuBtn'), 'Escape returns focus to trigger');

  managedUi.sb.openAccountMenu(false);
  managedUi.sb.handleAccountDocumentPointerDown({ target: managedUi.$('accountMenuBtn') });
  assert(!managedUi.$('accountMenu').classList.contains('hidden'), 'pointerdown inside account menu keeps it open');
  managedUi.sb.handleAccountDocumentPointerDown({ target: managedUi.document.createElement('div') });
  assert(managedUi.$('accountMenu').classList.contains('hidden'), 'outside pointerdown closes account menu');

  // T3: menu height follows actual space above the trigger and adapts on viewport resize.
  const shortUi = uiHarness({
    state: { email: 'me@example.com', account: 'me@example.com' }, innerWidth: 740, innerHeight: 320,
  });
  shortUi.$('sidebar').getBoundingClientRect = () => ({ top: 10, bottom: 310, height: 300 });
  shortUi.$('accountMenuBtn').getBoundingClientRect = () => ({ top: 170, bottom: 214, height: 44 });
  shortUi.sb.openAccountMenu(false);
  const firstMax = parseInt(shortUi.$('accountMenu').style.maxHeight, 10);
  assert(firstMax > 0 && firstMax <= 146, `short viewport constrains menu, got ${firstMax}`);
  assert.strictEqual(typeof shortUi.sb.handleViewportResize, 'function');
  shortUi.sb.window.innerHeight = 360;
  shortUi.$('accountMenuBtn').getBoundingClientRect = () => ({ top: 210, bottom: 254, height: 44 });
  shortUi.sb.handleViewportResize();
  const secondMax = parseInt(shortUi.$('accountMenu').style.maxHeight, 10);
  assert(secondMax > firstMax && secondMax <= 186, `resize re-fits menu, got ${secondMax}`);

  // T3: mailbox switching pending keeps the menu and login actions available, restores state, and ignores late responses.
  const pendingHarness = deferredSwitchHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  const pendingUi = pendingHarness.ui;
  await pendingUi.sb.setupAccountMenu();
  const pendingSwitch = pendingUi.sb.switchToMailbox('third@example.com');
  assert.strictEqual(pendingUi.$('accountMenuBtn').disabled, false, 'account trigger stays enabled during switch');
  pendingUi.sb.openAccountMenu(true);
  assert(!pendingUi.$('accountMenu').classList.contains('hidden'), 'menu reopens while switching');
  const pendingOptions = pendingUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]');
  assert.strictEqual(pendingOptions.length, 3);
  assert(pendingOptions.every((o) => o.disabled), 'mailbox options guarded while switching');
  assert.strictEqual(pendingUi.$('backToMyMailboxBtn').disabled, true, 'return-to-own option guarded while switching');
  assert.strictEqual(pendingUi.$('changePassBtn').disabled, false);
  assert.strictEqual(pendingUi.$('logoutBtn').disabled, false);
  assert.strictEqual(pendingUi.document.activeElement, pendingUi.$('changePassBtn'),
    'reopened pending menu focuses an available login action');
  const focusClose = pendingUi.sb.setupAccountMenu();
  assert(pendingUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(pendingUi.document.activeElement, pendingUi.$('accountMenuBtn'),
    'closing a focused menu during pending returns focus to trigger');
  await focusClose;
  pendingUi.sb.openAccountMenu(true);
  assert.strictEqual(pendingUi.document.activeElement, pendingUi.$('changePassBtn'));
  pendingUi.$('searchInput').focus();
  const awayClose = pendingUi.sb.setupAccountMenu();
  assert(pendingUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(pendingUi.document.activeElement, pendingUi.$('searchInput'),
    'closing the menu does not steal focus from another control');
  await awayClose;
  pendingUi.sb.openAccountMenu(true);
  pendingUi.$('searchInput').focus();
  pendingHarness.getSettle().reject(new Error('switch failed'));
  await pendingSwitch;
  assert(pendingUi.calls.toast.some((t) => String(t[0]).includes('switch failed')));
  assert.strictEqual(pendingUi.document.activeElement, pendingUi.$('searchInput'), 'late failure does not steal focus');
  assert(pendingUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]').every((o) => !o.disabled));
  assert.strictEqual(pendingUi.$('backToMyMailboxBtn').disabled, false);
  assert(!pendingUi.$('accountMenu').classList.contains('hidden'), 'menu remains open after failure restore');

  const successHarness = deferredSwitchHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  const successUi = successHarness.ui;
  await successUi.sb.setupAccountMenu();
  const successSwitch = successUi.sb.switchToMailbox('third@example.com');
  successUi.sb.openAccountMenu(false);
  successUi.$('searchInput').focus();
  successHarness.getSettle().resolve({});
  await successSwitch;
  assert.strictEqual(successUi.calls.showApp, 1);
  assert(successUi.calls.toast.some((t) => String(t[0]).includes('已切换到 third@example.com')));
  assert.strictEqual(successUi.document.activeElement, successUi.$('searchInput'), 'late success does not steal focus');
  assert(successUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]').every((o) => !o.disabled));

  const logoutHarness = deferredSwitchHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  const logoutPendingUi = logoutHarness.ui;
  await logoutPendingUi.sb.setupAccountMenu();
  const logoutPendingSwitch = logoutPendingUi.sb.switchToMailbox('third@example.com');
  await logoutPendingUi.sb.handleLogout();
  logoutHarness.getSettle().resolve({});
  await logoutPendingSwitch;
  assert.strictEqual(logoutPendingUi.calls.showApp, 0, 'late switch response after logout does not restore app UI');
  assert(logoutPendingUi.calls.toast.every((t) => !String(t[0]).includes('已切换到')));
  assert.strictEqual(logoutPendingUi.sb.state.email, '');

  const changedHarness = deferredSwitchHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  const changedSessionUi = changedHarness.ui;
  await changedSessionUi.sb.setupAccountMenu();
  const changedSwitch = changedSessionUi.sb.switchToMailbox('third@example.com');
  Object.assign(changedSessionUi.sb.state, { email: 'new@example.com', account: 'new@example.com' });
  changedHarness.getSettle().resolve({});
  await changedSwitch;
  assert.strictEqual(changedSessionUi.calls.showApp, 0, 'late switch response ignores a changed session');

  // T3: keyboard/mouse mailbox activation returns focus to the visible trigger or mobile entry.
  const focusUi = uiHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true, mode: 'mail' },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  await focusUi.sb.setupAccountMenu();
  focusUi.sb.openAccountMenu(true);
  const focusOptions = focusUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]');
  assert.strictEqual(focusUi.document.activeElement, focusOptions[1]);
  focusOptions[1].onclick();
  assert(focusUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(focusUi.document.activeElement, focusUi.$('accountMenuBtn'),
    'activating the current mailbox returns focus to trigger');
  assert.strictEqual(focusUi.calls.api.filter((c) => c.path === '/api/switch-mailbox').length, 0);

  const mobileFocusUi = uiHarness({
    innerWidth: 800,
    state: { email: 'me@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true, mode: 'mail' },
    mailboxes: ['me@example.com', 'other@example.com'],
  });
  mobileFocusUi.$('sidebar').classList.add('open');
  await mobileFocusUi.sb.setupAccountMenu();
  mobileFocusUi.sb.openAccountMenu(true);
  const mobileOptions = mobileFocusUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]');
  mobileOptions[1].onclick();
  assert(!mobileFocusUi.$('sidebar').classList.contains('open'));
  assert.strictEqual(mobileFocusUi.document.activeElement, mobileFocusUi.$('openSidebarBtn'),
    'closing the mobile sidebar returns focus to the visible mobile entry');

  const mobileAdminHarness = deferredSwitchHarness({
    innerWidth: 800,
    state: { email: 'me@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true, mode: 'admin' },
    mailboxes: ['me@example.com', 'other@example.com'],
  });
  const mobileAdminUi = mobileAdminHarness.ui;
  mobileAdminUi.$('sidebar').classList.add('open');
  mobileAdminUi.$('mobileAdminMenuBtn').classList.remove('hidden');
  await mobileAdminUi.sb.setupAccountMenu();
  mobileAdminUi.sb.openAccountMenu(true);
  const adminOptions = mobileAdminUi.$('accountMailboxList').querySelectorAll('[data-mailbox-idx]');
  adminOptions[1].onclick();
  assert.strictEqual(mobileAdminUi.document.activeElement, mobileAdminUi.$('mobileAdminMenuBtn'),
    'mobile admin selection returns focus to admin menu entry');
  mobileAdminUi.sb.showMailMode();
  assert(mobileAdminUi.$('mobileAdminMenuBtn').classList.contains('hidden'));
  assert.strictEqual(mobileAdminUi.document.activeElement, mobileAdminUi.$('openSidebarBtn'),
    'hiding the focused mobile admin entry returns focus to visible mail entry');
  mobileAdminHarness.getSettle().resolve({});
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.strictEqual(mobileAdminUi.document.activeElement, mobileAdminUi.$('openSidebarBtn'),
    'late switch completion keeps focus on visible entry');
  mobileAdminUi.sb.state.mode = 'admin';
  mobileAdminUi.$('mobileAdminMenuBtn').classList.remove('hidden');
  mobileAdminUi.$('searchInput').focus();
  mobileAdminUi.sb.showMailMode();
  assert(mobileAdminUi.$('mobileAdminMenuBtn').classList.contains('hidden'));
  assert.strictEqual(mobileAdminUi.document.activeElement, mobileAdminUi.$('searchInput'),
    'hiding mobile admin entry does not steal focus from another control');

  // T3: mailbox switching is denied unless both canSwitch and admin are true.
  for (const deniedState of [
    { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: false },
    { email: 'other@example.com', account: 'me@example.com', canSwitch: false, isAdmin: true },
  ]) {
    const denied = uiHarness({ state: deniedState, mailboxes: ['me@example.com', 'other@example.com'] });
    assert.strictEqual(denied.sb.canSwitchMailboxes(), false);
    await denied.sb.setupAccountMenu();
    assert.strictEqual(denied.calls.api.filter((c) => c.path === '/api/mailboxes').length, 0);
    assert(denied.$('accountMailboxSection').classList.contains('hidden'));
    assert(denied.$('backToMyMailboxBtn').classList.contains('hidden'));
    assert(!denied.$('accountMenuBadge').classList.contains('hidden'), 'viewing another mailbox is still indicated');
    await denied.sb.switchToMailbox('me@example.com');
    assert.strictEqual(denied.calls.api.filter((c) => c.path === '/api/switch-mailbox').length, 0,
      'unauthorized mailbox switch is ignored');
  }

  const switchingUi = uiHarness({
    state: {
      email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true,
      folder: 'Sent', quickView: 'unread', filter: 'starred', query: 'x', offset: 20, total: 20,
    },
    mailboxes: ['me@example.com', 'other@example.com', 'third@example.com'],
  });
  await switchingUi.sb.setupAccountMenu();
  await switchingUi.sb.switchToMailbox('third@example.com');
  const switchCall = switchingUi.calls.api.find((c) => c.path === '/api/switch-mailbox');
  assert(switchCall && switchCall.opts.body.email === 'third@example.com');
  assert.strictEqual(switchingUi.sb.state.folder, 'INBOX');
  assert.strictEqual(switchingUi.sb.state.quickView, '');
  assert.strictEqual(switchingUi.sb.state.filter, 'all');
  assert.strictEqual(switchingUi.sb.state.query, '');
  assert.strictEqual(switchingUi.sb.state.offset, 0);
  assert.strictEqual(switchingUi.$('filterSelect').value, 'all');
  assert.strictEqual(switchingUi.calls.showApp, 1);
  assert(switchingUi.calls.toast.some((t) => String(t[0]).includes('third@example.com')));

  // T3: change password and logout stay bound to the login account while viewing another mailbox.
  const passUi = uiHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true },
    dialogResult: ['oldpass', 'newpass123', 'newpass123'],
  });
  passUi.sb.openAccountMenu(false);
  await passUi.sb.handleChangePassword();
  assert(passUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(passUi.calls.dialogs.length, 1);
  assert(passUi.calls.dialogs[0].text.includes('me@example.com'));
  assert(!passUi.calls.dialogs[0].text.includes('other@example.com'));
  const passCall = passUi.calls.api.find((c) => c.opts.method === 'POST');
  assert(passCall, 'password form posts to API');
  assert(Object.values(passCall.opts.body).includes('oldpass'));
  assert(Object.values(passCall.opts.body).includes('newpass123'));

  const logoutUi = uiHarness({
    state: { email: 'other@example.com', account: 'me@example.com', canSwitch: true, isAdmin: true },
  });
  logoutUi.sb.openAccountMenu(false);
  await logoutUi.sb.handleLogout();
  assert(logoutUi.$('accountMenu').classList.contains('hidden'));
  assert(logoutUi.calls.api.some((c) => c.path === '/api/logout' && c.opts.method === 'POST'));
  assert.strictEqual(logoutUi.calls.showLogin, 1);

  // T6: theme toggle updates DOM state, storage, icon, and accessible label.
  const themeUi = uiHarness();
  themeUi.sb.applyTheme('light');
  assert.strictEqual(themeUi.document.documentElement.dataset.theme, 'light');
  assert.strictEqual(themeUi.$('themeToggleBtn').textContent, '🌙');
  assert.strictEqual(themeUi.$('themeToggleBtn').getAttribute('aria-label'), '切换到深色主题');
  themeUi.sb.toggleTheme();
  assert.strictEqual(themeUi.document.documentElement.dataset.theme, 'dark');
  assert.strictEqual(themeUi.sb.localStorage.getItem('mailgo_theme'), 'dark');
  assert.strictEqual(themeUi.$('themeToggleBtn').textContent, '☀️');
  assert.strictEqual(themeUi.$('themeToggleBtn').getAttribute('aria-label'), '切换到浅色主题');
  themeUi.sb.toggleTheme();
  assert.strictEqual(themeUi.document.documentElement.dataset.theme, 'light');
  assert.strictEqual(themeUi.sb.localStorage.getItem('mailgo_theme'), 'light');
  assert.strictEqual(themeUi.$('themeToggleBtn').textContent, '🌙');
  assert.strictEqual(themeUi.$('themeToggleBtn').getAttribute('aria-label'), '切换到深色主题');

  // Shortcuts: C / / R J K, Escape, and input/select/account-menu guards.
  const shortcutUi = uiHarness({
    state: { mode: 'mail', messages: [{ id: 1 }, { id: 2 }], selectedId: 1 },
  });
  const press = (key, tagName = 'DIV') => {
    const ev = {
      key, target: { tagName, isContentEditable: false },
      prevented: false, preventDefault() { this.prevented = true; },
    };
    shortcutUi.sb.handleGlobalKeydown(ev);
    return ev;
  };
  assert.strictEqual(press('c').prevented, true);
  assert.strictEqual(shortcutUi.calls.compose.length, 1);
  const slashEv = press('/');
  assert.strictEqual(slashEv.prevented, true);
  assert.strictEqual(shortcutUi.document.activeElement, shortcutUi.$('searchInput'));
  press('r');
  assert.strictEqual(shortcutUi.calls.loadMessages, 1);
  press('j');
  press('k');
  assert.deepStrictEqual(shortcutUi.calls.stepMessage, [1, -1]);
  assert.strictEqual(press('c', 'INPUT').prevented, false);
  assert.strictEqual(press('c', 'TEXTAREA').prevented, false);
  assert.strictEqual(press('/', 'SELECT').prevented, false);
  assert.strictEqual(shortcutUi.calls.compose.length, 1, 'shortcuts ignore input, textarea, and select targets');

  const menuShortcutUi = uiHarness({
    state: { email: 'me@example.com', account: 'me@example.com', mode: 'mail', messages: [{ id: 1 }] },
  });
  menuShortcutUi.sb.openAccountMenu(false);
  const menuPress = (key) => {
    const ev = { key, target: { tagName: 'DIV', isContentEditable: false }, prevented: false, preventDefault() { this.prevented = true; } };
    menuShortcutUi.sb.handleGlobalKeydown(ev);
    return ev;
  };
  menuPress('c');
  assert.strictEqual(menuShortcutUi.calls.compose.length, 0, 'shortcuts disabled while account menu is open');
  assert.strictEqual(menuPress('Escape').prevented, true);
  assert(menuShortcutUi.$('accountMenu').classList.contains('hidden'));
  assert.strictEqual(menuShortcutUi.document.activeElement, menuShortcutUi.$('accountMenuBtn'));

  const indexHtml = fs.readFileSync(path.join(__dirname, '..', 'static', 'index.html'), 'utf8');
  for (const token of ['id="filterSelect"', 'id="accountMenu"', 'id="themeToggleBtn"']) assert(indexHtml.includes(token));
  assert(indexHtml.includes('role="menu"'));

  // Batch 2 T7/T14: queue markup keeps existing columns and actions, labels mobile cards, and marks machine data.
  const queueUi = uiHarness({ state: { mode: 'admin', adminTab: 'queue' } });
  queueUi.sb.api = async (path) => {
    if (path !== '/api/admin/queue?limit=100') return {};
    return {
      stats: { pending: 1, retrying: 2, in_progress: 0, failed: 1, partial: 0, delivered: 3, unknown: 0 },
      items: [
        {
          id: 42, sender: 'sender@example.com', original_recipients: ['very-long-recipient@example.com'],
          outcome: 'failed', attempts: 4, last_error: '550 permanent <rejected>', can_retry: true, in_progress: false,
        },
        { id: 43, sender: 'a@example.com', recipients: ['b@example.com'], in_progress: true, attempts: 1 },
      ],
    };
  };
  Object.assign(queueUi.sb, {
    formatDateFull: String,
    adminRunIsCurrent: () => true,
    adminErr: (e) => { throw e; },
  });
  vm.runInContext(fn('renderAdminQueue'), queueUi.sb);
  await queueUi.sb.renderAdminQueue({});
  const queueHtml = queueUi.$('adminContent').innerHTML;
  for (const token of [
    'class="data-table queue-table"', 'class="queue-status-col"', 'class="queue-id mono tabular" data-label="ID"',
    'class="queue-route mono" data-label="发件人 → 收件人"', 'class="queue-status" data-label="状态"',
    'class="queue-error" data-label="重试次数 / 最后错误"', 'class="queue-actions" data-label="操作"',
    'class="queue-route-values"', 'class="queue-status-values"', 'class="queue-error-values"',
    'data-retry-q="42"', 'data-del-q="42"', 'class="queue-attempts mono tabular"',
  ]) assert(queueHtml.includes(token), `queue markup missing ${token}`);
  assert(queueHtml.includes('&lt;rejected&gt;'), 'queue error text is escaped');
  assert(!queueHtml.includes('data-del-q="43"'), 'in-progress queue jobs keep delete disabled');

  for (const token of [
    'class="usage-quota mono tabular"', 'class="muted small mono"', 'class="muted small tabular"',
  ]) assert(source.includes(token), `machine-data markup missing ${token}`);
  const notifySource = fn('renderAdminNotify');
  assert(notifySource.includes('<div class="notify-layout">'), 'notify form is wrapped in the constrained layout');
  assert(!notifySource.includes('<span class="spacer"></span>'), 'notify actions stay left aligned without a spacer');

  for (const token of [
    'id="emptyRead"', '<kbd>C</kbd> 写邮件', '<kbd>/</kbd> 搜索', '<kbd>R</kbd> 刷新',
    '<kbd>J</kbd>/<kbd>K</kbd> 上下封', '<kbd>Esc</kbd> 返回列表',
  ]) assert(indexHtml.includes(token), `reading empty state missing ${token}`);

  const styleCss = fs.readFileSync(path.join(__dirname, '..', 'static', 'style.css'), 'utf8');
  for (const [name, value] of [['space-1', '4px'], ['space-2', '8px'], ['space-3', '12px'], ['space-4', '16px'], ['space-5', '24px'], ['space-6', '32px'], ['space-7', '48px'], ['space-8', '64px'], ['radius-card', '20px'], ['radius-button', '12px'], ['radius-input', '12px'], ['radius-badge', '8px']]) {
    assert(styleCss.includes(`--${name}: ${value};`), `missing scale token --${name}`);
  }
  assert(styleCss.includes('font-family: var(--font-mono);') && styleCss.includes('font-variant-numeric: tabular-nums;'), 'machine-data utilities exist');
  assert(/\.stat-value\s*\{[^}]*font-variant-numeric:\s*tabular-nums/.test(styleCss), 'stat values use tabular numerals');
  assert(/\.data-table\s*\{[^}]*font-variant-numeric:\s*tabular-nums/.test(styleCss), 'table numbers use tabular numerals');
  assert(/\.dns-code\s*\{[^}]*font-family:\s*var\(--font-mono\)/.test(styleCss), 'DNS records use monospace');
  assert(/\.dns-check-item \.found\s*\{[^}]*font-family:\s*var\(--font-mono\)/.test(styleCss), 'DNS check values use monospace');

  assert(/\.tag\s*\{[^}]*white-space:\s*nowrap/.test(styleCss), 'status badges never wrap');
  assert(/\.queue-id\s*\{[^}]*white-space:\s*nowrap/.test(styleCss), 'queue IDs never wrap');
  assert(/\.queue-status-col,\s*\.queue-status\s*\{[^}]*min-width:\s*112px/.test(styleCss), 'queue status column has a minimum width');
  assert(/\.queue-actions-col,\s*\.queue-actions\s*\{[^}]*min-width:\s*136px/.test(styleCss), 'queue action column has a minimum width');

  assert(/\.admin-topbar\s*\{[^}]*padding:\s*var\(--space-5\) var\(--space-5\)/.test(styleCss), 'admin title uses the shared left baseline');
  assert(/\.admin-content\s*\{[^}]*padding:\s*var\(--space-4\) var\(--space-5\)/.test(styleCss), 'admin cards use the shared left baseline');
  assert(/\.notify-layout\s*\{[^}]*max-width:\s*640px/.test(styleCss), 'notification form is limited to 640px');
  assert(/\.notify-fields \.field\s*\{[^}]*flex-direction:\s*column/.test(styleCss), 'notification fields stack in one left-aligned column');
  assert(/\.notify-channel-grid\s*\{[^}]*grid-template-columns:\s*repeat\(auto-fit,\s*minmax\(min\(100%,\s*200px\),\s*1fr\)\)/.test(styleCss), 'notification channel grid adapts to container width');
  assert(!/\.notify-channel-grid[^}]*grid-template-columns:\s*repeat\(2,/.test(styleCss), 'notification channel grid is not forced to two columns');
  assert(!styleCss.includes('.notify-actions .spacer'), 'notification actions no longer push buttons to the right');
  assert(/\.empty-state\s*\{[^}]*padding:\s*var\(--space-5\) var\(--space-6\) var\(--space-8\)/.test(styleCss), 'reading empty state sits above the vertical center');
  assert(/\.empty-art\s*\{[^}]*width:\s*72px;\s*height:\s*72px/.test(styleCss), 'reading empty-state icon block is smaller');
  assert(/\.empty-art svg\s*\{[^}]*width:\s*32px;\s*height:\s*32px/.test(styleCss), 'reading empty-state icon is smaller');
  assert(/\.usage-quota\s*\{[^}]*white-space:\s*nowrap/.test(styleCss), 'desktop usage quota keeps tabular nowrap');
  assert(/\.data-table\.queue-table td\.queue-route,\s*\.data-table\.queue-table td\.queue-status,\s*\.data-table\.queue-table td\.queue-error\s*\{[^}]*flex-direction:\s*column[^}]*text-align:\s*left/.test(styleCss), 'mobile queue route/status/error stack label and content');
  assert(/\.data-table\.queue-table \.queue-route-values,\s*\.data-table\.queue-table \.queue-status-values,\s*\.data-table\.queue-table \.queue-error-values\s*\{[^}]*display:\s*flex[^}]*flex-direction:\s*column[^}]*width:\s*100%/.test(styleCss), 'mobile queue multi-part cells use one vertical container');
  assert(/\.data-table\.queue-table \.queue-route-values > div\s*\{[^}]*overflow-wrap:\s*anywhere/.test(styleCss), 'mobile queue addresses wrap');
  assert(/\.data-table\.queue-table \.queue-error-detail\s*\{[^}]*max-width:\s*100%/.test(styleCss), 'mobile queue errors wrap');
  assert(/\.data-table:not\(\.keep-table\) td\.usage-cell\s*\{[^}]*flex-wrap:\s*wrap/.test(styleCss), 'mobile usage cell wraps instead of clipping');
  assert(/\.data-table:not\(\.keep-table\) td\.usage-cell \.usage-quota\s*\{[^}]*white-space:\s*normal[^}]*overflow-wrap:\s*anywhere/.test(styleCss), 'mobile usage quota can wrap');
  assert(/\.data-table:not\(\.keep-table\) td\.usage-cell \.progress-mini\s*\{[^}]*flex:\s*1 0 100%[^}]*width:\s*100%[^}]*margin-left:\s*0/.test(styleCss), 'mobile usage progress bar takes its own row');
  const rawSpacing = [...styleCss.matchAll(/(?:padding|margin|gap)(?:-[a-z]+)?\s*:\s*([^;{}]+);/g)]
    .filter(([, value]) => /(?<![\w-])([4-9]|\d{2,})px/.test(value));
  assert.strictEqual(rawSpacing.length, 0, `spacing declarations should reference the scale: ${rawSpacing.map((m) => m[0]).join(' | ')}`);
  assert.strictEqual((styleCss.match(/\{/g) || []).length, (styleCss.match(/\}/g) || []).length, 'CSS braces stay balanced');

  console.log('Webmail source regression tests passed');
})().catch((err) => { console.error(err); process.exit(1); });
