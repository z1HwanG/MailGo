// Lightweight source-function regression tests (no browser or dependencies).
// Run: node internal/webapi/tests/app.test.js
'use strict';

const assert = require('assert');
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'static', 'app.js'), 'utf8');
const productionMotionConst = () => {
  const match = source.match(/const MOTION_MS = \{[^}]*\};/);
  if (!match) throw new Error('missing production MOTION_MS');
  return match[0];
};

function fn(name) {
  let idx = source.indexOf('function ' + name + '(');
  if (idx < 0) throw new Error('missing function ' + name);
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
  vm.runInContext('let openMessageSeq = 0; const motionCleanups = new WeakMap(); let motionTokenSeq = 0;', sb);
  for (const name of ['prefersReducedMotion', 'releaseMotionCleanup', 'cancelMotionClass', 'beginMotionCleanup', 'replayMotionClass']) vm.runInContext(fn(name), sb);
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
      toggleAttribute(name, force) { if (force === undefined ? !Object.prototype.hasOwnProperty.call(attrs, name) : !!force) attrs[name] = ''; else delete attrs[name]; },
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
    querySelector: (sel) => (typeof extra.querySelector === 'function' ? extra.querySelector(sel) : null),
    querySelectorAll: (sel) => {
      if (typeof extra.querySelectorAll === 'function') return extra.querySelectorAll(sel);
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
    atob: (value) => Buffer.from(String(value), 'base64').toString('binary'),
    TextDecoder: global.TextDecoder || require('util').TextDecoder,
    setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {},
    localStorage,
    window: { innerWidth: extra.innerWidth || 1200, innerHeight: extra.innerHeight || 800, matchMedia: () => ({ matches: false }), addEventListener() {}, getSelection: () => null },
    navigator: extra.navigator || {},
    location: { origin: 'https://mail.example' },
    document, $: getEl, state,
    esc: (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])),
    ICONS: {
      inbox: '', send: '', file: '', trash: '', folder: '',
      moon: '<svg data-theme-icon="moon"></svg>', sun: '<svg data-theme-icon="sun"></svg>',
    },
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
    productionMotionConst() +
    "const numberMotionFrames = new Map(); const motionCleanups = new WeakMap(); let motionTokenSeq = 0;" +
    "let overviewStatsSnapshot = null; let overviewStatsContext = '';" +
    "let storageMotionContext = ''; let storageMotionUsed = null; let storageMotionQuota = null; let storageMotionHasQuota = false;" +
    "let openMessageSeq = 0; let mailboxList = []; let accountMenuOpen = false; let mailboxSwitching = false; let mailboxSwitchSeq = 0; " +
    "let folderNavHTML = ''; let messageListHTML = ''; let searchTimer = null; " +
    "let messageListRequest = null; let dialogResolve = null; const starPending = new Map();",
    sb
  );
  for (const name of ['prefersReducedMotion', 'releaseMotionCleanup', 'cancelMotionClass', 'beginMotionCleanup', 'replayMotionClass',
    'stopNumberMotion', 'animateNumberValue', 'updateStorageVisual', 'resetOverviewStatMotion', 'resetStorageMotion', 'resetMotionState',
    'applyOverviewStatMotion', 'captureRowTops', 'applyRowRefill']) {
    vm.runInContext(fn(name), sb);
  }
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
  for (const name of ['decodeRfc2047', 'messageSenderLabel', 'messagePreviewSnippet', 'setLoginPassVisible']) {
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

function fakeTimers() {
  let now = 0;
  let seq = 0;
  const timers = new Map();
  return {
    setTimeout(fn, ms) {
      const id = ++seq;
      timers.set(id, { fn, at: now + Number(ms || 0) });
      return id;
    },
    clearTimeout(id) { timers.delete(id); },
    advance(ms) {
      now += ms;
      let ran = true;
      while (ran) {
        ran = false;
        for (const [id, timer] of [...timers]) {
          if (timer.at <= now) {
            timers.delete(id);
            ran = true;
            timer.fn();
          }
        }
      }
    },
    pending() { return timers.size; },
  };
}

function fakeButton(id, text) {
  const classes = new Set();
  const attrs = {};
  return {
    id, textContent: text || '', value: '', type: '', disabled: false, isConnected: true,
    classList: {
      add(...cs) { cs.forEach((c) => classes.add(c)); },
      remove(...cs) { cs.forEach((c) => classes.delete(c)); },
      contains(c) { return classes.has(c); },
    },
    setAttribute(name, value) { attrs[name] = String(value); },
    getAttribute(name) { return Object.prototype.hasOwnProperty.call(attrs, name) ? attrs[name] : null; },
    removeAttribute(name) { delete attrs[name]; },
  };
}

function helperHarness() {
  const timers = fakeTimers();
  const calls = { toast: [] };
  const live = { textContent: '' };
  const sb = {
    console, Number, String, Map, Set, Promise, navigator: {},
    setTimeout: timers.setTimeout, clearTimeout: timers.clearTimeout,
    $: (id) => (id === 'srAnnouncer' ? live : {}),
    toast: (...args) => calls.toast.push(args),
  };
  vm.createContext(sb);
  for (const name of ['announce', 'copyTextWithFeedback', 'bindCopyButton', 'runAsyncAction']) {
    vm.runInContext(fn(name), sb);
  }
  return { sb, calls, live, timers };
}

function notifyHarness(loaded, extra = {}) {
  const ids = ['bark', 'wecom', 'dingtalk', 'feishu', 'telegram', 'webhook'];
  const cardEls = {}, channelEls = {}, toggleEls = {}, helpEls = {}, fieldEls = {}, titleEls = {};
  const timers = fakeTimers();
  const copyWrites = [];
  const ui = uiHarness({
    state: { mode: 'admin', adminTab: 'notify' },
    navigator: { clipboard: { writeText: async (value) => { copyWrites.push(value); } } },
    querySelectorAll(sel) {
      if (sel === '#notifyChannelGrid [data-card]') return ids.map((id) => cardEls[id]);
      if (sel === '#notifyChannelGrid [data-channel]') return ids.map((id) => channelEls[id]);
      if (sel === '#notifyChannelGrid [data-toggle]') return ids.map((id) => toggleEls[id]);
      if (sel === '#notifyHelpStack .notify-help') return ids.map((id) => helpEls[id]);
      if (sel === '#notifyProviderStack .notify-provider-fields') return ids.map((id) => fieldEls[id]);
      return [];
    },
    querySelector(sel) {
      const channel = sel.match(/data-channel="([^"]+)"/);
      if (channel && channelEls[channel[1]]) return channelEls[channel[1]];
      const card = sel.match(/data-card="([^"]+)"\] \.notify-channel-text strong/);
      if (card && titleEls[card[1]]) return titleEls[card[1]];
      return null;
    },
  });
  for (const id of ids) {
    cardEls[id] = ui.$('card-' + id); cardEls[id].dataset.card = id;
    channelEls[id] = ui.$('channel-' + id); channelEls[id].dataset.channel = id;
    toggleEls[id] = ui.$('toggle-' + id); toggleEls[id].dataset.toggle = id;
    helpEls[id] = ui.$('help-' + id); helpEls[id].dataset.provider = id;
    fieldEls[id] = ui.$('fields-' + id); fieldEls[id].dataset.provider = id;
    titleEls[id] = ui.$('title-' + id);
  }
  ui.sb.setTimeout = timers.setTimeout;
  ui.sb.clearTimeout = timers.clearTimeout;
  ui.sb.adminRunIsCurrent = () => (extra.isCurrent ? extra.isCurrent() : true);
  ui.sb.adminErr = (e) => { throw e; };
  ui.sb.confirmBox = extra.confirmBox || (async () => true);
  ui.sb.api = async (path, opts = {}) => {
    ui.calls.api.push({ path, opts });
    if (path === '/api/admin/notify' && !opts.method) return loaded;
    if (extra.api) return extra.api(path, opts);
    return {};
  };
  vm.runInContext('const adminPending = new Map();', ui.sb);
  for (const name of [
    'trackAdminPending', 'hasAdminPending', 'waitForAdminPending',
    'announce', 'copyTextWithFeedback', 'bindCopyButton', 'runAsyncAction', 'renderAdminNotify',
  ]) {
    vm.runInContext(fn(name), ui.sb);
  }
  return { ui, timers, copyWrites, cardEls, channelEls, toggleEls, helpEls, fieldEls, titleEls, apiCalls: ui.calls.api };
}

function adminPageHarness(extra = {}) {
  const timers = fakeTimers();
  const ui = uiHarness(Object.assign({ state: { mode: 'admin', adminTab: extra.tab || 'users' } }, extra));
  ui.sb.setTimeout = timers.setTimeout;
  ui.sb.clearTimeout = timers.clearTimeout;
  ui.timers = timers;
  ui.sb.formatBytes = String;
  ui.sb.formatDateFull = String;
  ui.sb.formatDateYMD = String;
  ui.sb.adminErr = (e) => { throw e; };
  ui.sb.confirmBox = extra.confirmBox || (async () => true);
  ui.sb.reloadAdminTab = extra.reloadAdminTab || (() => Promise.resolve());
  ui.sb.navigator = extra.navigator || {};
  return ui;
}

function loadAdminPending(ui) {
  vm.runInContext('const adminPending = new Map();', ui.sb);
  for (const name of [
    'trackAdminPending', 'hasAdminPending', 'waitForAdminPending',
    'announce', 'copyTextWithFeedback', 'bindCopyButton', 'runAsyncAction', 'regInviteUsageText',
  ]) {
    vm.runInContext(fn(name), ui.sb);
  }
}

const flushMicrotasks = () => new Promise((resolve) => setImmediate(resolve));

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
  normal.sb.api = async () => ({ id: 32, folder: 'INBOX', subject: 'n', from: 'alice@example.com', body: 'hi', html: '' });
  await normal.sb.openMessage(32);
  assert.strictEqual(normal.sb.state.currentMsg.id, 32);
  assert.strictEqual(normal.calls.compose.length, 0, 'INBOX message must not open in draft editor');

  let releaseFwd;
  const fwd = harness(async () => {
    await new Promise((r) => { releaseFwd = r; });
    return { ok: true, blob: async () => ({}) };
  });
  fwd.sb.state.currentMsg = {
    id: 55, from: 'alice@example.com', subject: 'FW', body: 'hi', attachments: [{ index: 0, filename: 'a.txt' }],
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
  assert(emptyUi.$('msgList').innerHTML.includes('这个文件夹还没有邮件'));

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
        messages: offset === lastOffset ? [{ id: 1, folder: 'INBOX', from: 'alice@example.com', subject: 's', date: '', flags: ['\\Seen'] }] : [],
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
    return { total: 45, messages: [{ id: 2, folder: 'INBOX', from: 'alice@example.com', subject: 'n', date: '', flags: ['\\Seen'] }], stats: {} };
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
    return { total: 99, messages: [{ id: 9, folder: 'INBOX', from: 'alice@example.com', subject: 'ok', date: '', flags: ['\\Seen'] }], stats: {} };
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
      id: i + 1, folder: 'INBOX', from: 'alice@example.com', subject: 's' + i, date: '', flags: ['\\Seen', '\\Flagged'],
    }));
    const starUi = uiHarness({
      state: {
        folder: 'INBOX', filter: 'starred', quickView: '', query, offset: 30, limit: 30, total: 31,
        messages: [{ id: 31, folder: 'INBOX', from: 'alice@example.com', subject: 'last', date: '', flags: ['\\Seen', '\\Flagged'] }],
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
    return Promise.resolve({ total: 1, messages: [{ id: 7, folder: 'Sent', from: 'bob@example.com', subject: 'new', date: '', flags: ['\\Seen'] }], stats: {} });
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
  assert.strictEqual(themeUi.$('themeToggleBtn').innerHTML, themeUi.sb.ICONS.moon);
  assert(!/[🌙☀️]/u.test(themeUi.$('themeToggleBtn').innerHTML), 'light theme uses a line icon, not an emoji');
  assert.strictEqual(themeUi.$('themeToggleBtn').getAttribute('aria-label'), '切换到深色主题');
  themeUi.sb.toggleTheme();
  assert.strictEqual(themeUi.document.documentElement.dataset.theme, 'dark');
  assert.strictEqual(themeUi.sb.localStorage.getItem('mailgo_theme'), 'dark');
  assert.strictEqual(themeUi.$('themeToggleBtn').innerHTML, themeUi.sb.ICONS.sun);
  assert.strictEqual(themeUi.$('themeToggleBtn').getAttribute('aria-label'), '切换到浅色主题');
  themeUi.sb.toggleTheme();
  assert.strictEqual(themeUi.document.documentElement.dataset.theme, 'light');
  assert.strictEqual(themeUi.sb.localStorage.getItem('mailgo_theme'), 'light');
  assert.strictEqual(themeUi.$('themeToggleBtn').innerHTML, themeUi.sb.ICONS.moon);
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
  assert(/\.app\s*\{[^}]*height:\s*100vh;\s*height:\s*100dvh;/.test(styleCss), 'app height tracks the dynamic mobile viewport with a vh fallback');
  assert(/\.admin-view\s*\{[^}]*min-height:\s*0/.test(styleCss), 'admin view can shrink inside the app flex row');
  assert(/\.admin-main\s*\{[^}]*min-height:\s*0/.test(styleCss), 'admin main can shrink inside the admin column');
  assert(/\.admin-main\s*\{\s*display:\s*contents;\s*\}/.test(styleCss), 'mobile admin main yields its children to the admin shell column');
  assert(/\.admin-topbar\s*\{[^}]*order:\s*1/.test(styleCss), 'mobile admin header renders first');
  assert(/\.admin-subnav\s*\{[^}]*order:\s*2/.test(styleCss), 'mobile admin tabs render below the header');
  assert(/\.admin-content\s*\{[^}]*order:\s*3[^}]*min-height:\s*0[^}]*overflow-y:\s*auto[^}]*overscroll-behavior:\s*contain/.test(styleCss), 'mobile admin content scrolls below the tabs');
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

  // Batch 3 T19/T20: copy feedback, async action states, sensitive notification fields, and immediate switch rollback.
  {
    const h = helperHarness();
    const writes = [];
    const resolvers = [];
    h.sb.navigator.clipboard = {
      writeText(value) {
        writes.push(value);
        return new Promise((resolve, reject) => resolvers.push({ resolve, reject }));
      },
    };
    const btn = fakeButton('copy', '复制');
    h.sb.bindCopyButton(btn, () => 'https://secret.example/PRIVATE_TOKEN', '推送地址');
    const first = btn.onclick();
    const second = btn.onclick();
    assert.strictEqual(writes.length, 2, 'each explicit click invokes clipboard once');
    resolvers[0].resolve();
    await first;
    assert.strictEqual(btn.textContent, '复制中…', 'stale copy response cannot show success');
    resolvers[1].resolve();
    await second;
    assert.strictEqual(btn.textContent, '✓ 已复制');
    assert(h.live.textContent.includes('已复制推送地址'));
    assert(!h.live.textContent.includes('PRIVATE_TOKEN'));
    assert(!h.calls.toast.some((t) => String(t[0]).includes('PRIVATE_TOKEN')));
    h.timers.advance(1499);
    assert.strictEqual(btn.textContent, '✓ 已复制');
    h.timers.advance(1);
    assert.strictEqual(btn.textContent, '复制', 'copy feedback restores after about 1500ms');

    const fail = helperHarness();
    fail.sb.navigator.clipboard = { writeText: async () => { throw new Error('denied PRIVATE_TOKEN'); } };
    const failedBtn = fakeButton('copy-fail', '复制');
    failedBtn.onclick = () => fail.sb.copyTextWithFeedback(failedBtn, 'https://secret.example/PRIVATE_TOKEN', '推送地址');
    await failedBtn.onclick();
    const failTexts = fail.calls.toast.map((t) => String(t[0])).concat(fail.live.textContent);
    assert(failTexts.some((text) => text.includes('复制失败')));
    assert(!failTexts.some((text) => text.includes('PRIVATE_TOKEN')));
    assert.strictEqual(failedBtn.textContent, '复制', 'failed copy does not show success state');

    const unavailable = helperHarness();
    const unavailableBtn = fakeButton('copy-na', '复制');
    unavailableBtn.onclick = () => unavailable.sb.copyTextWithFeedback(unavailableBtn, 'https://secret.example/PRIVATE_TOKEN', '推送地址');
    await unavailableBtn.onclick();
    assert(unavailable.live.textContent.includes('不支持剪贴板'));
    assert(!unavailable.live.textContent.includes('PRIVATE_TOKEN'));
  }
  {
    const h = helperHarness();
    let actionCount = 0;
    let resolveAction = null;
    let successCount = 0;
    const saveBtn = fakeButton('save', '保存');
    saveBtn.onclick = () => h.sb.runAsyncAction(saveBtn, {
      idleText: '保存', pendingText: '保存中…', successText: '✓ 已保存',
      action: () => { actionCount++; return new Promise((resolve) => { resolveAction = resolve; }); },
      onSuccess: () => { successCount++; },
      successMessage: '保存成功',
    });
    const first = saveBtn.onclick();
    const second = saveBtn.onclick();
    assert.strictEqual(actionCount, 1, 'duplicate clicks during pending submit only once');
    assert(saveBtn.disabled && saveBtn.textContent === '保存中…');
    resolveAction('ok');
    await first;
    await second;
    assert.strictEqual(saveBtn.textContent, '✓ 已保存');
    assert.strictEqual(successCount, 1);
    assert(h.live.textContent === '保存成功');
    h.timers.advance(1499);
    assert(saveBtn.disabled);
    h.timers.advance(1);
    assert(!saveBtn.disabled);
    assert.strictEqual(saveBtn.textContent, '保存');

    const retry = helperHarness();
    let attempts = 0;
    const retryBtn = fakeButton('retry', '保存');
    retryBtn.onclick = () => retry.sb.runAsyncAction(retryBtn, {
      idleText: '保存', pendingText: '保存中…', successText: '✓ 已保存',
      action: () => { attempts++; return attempts === 1 ? Promise.reject(new Error('网络错误')) : Promise.resolve('ok'); },
      successMessage: '保存成功',
    });
    await retryBtn.onclick();
    assert.strictEqual(retryBtn.textContent, '保存');
    assert(!retryBtn.disabled);
    assert(retry.calls.toast.some((t) => t[0] === '网络错误' && t[1] === 'error'));
    await retryBtn.onclick();
    assert.strictEqual(attempts, 2, 'failed action can be retried');
    assert.strictEqual(retryBtn.textContent, '✓ 已保存');

    const stale = helperHarness();
    let current = true;
    let resolveStale = null;
    let staleApplied = 0;
    const staleBtn = fakeButton('stale', '保存');
    staleBtn.onclick = () => stale.sb.runAsyncAction(staleBtn, {
      idleText: '保存', pendingText: '保存中…', successText: '✓ 已保存',
      isCurrent: () => current,
      action: () => new Promise((resolve) => { resolveStale = resolve; }),
      onSuccess: () => { staleApplied++; },
    });
    const stalePending = staleBtn.onclick();
    current = false;
    resolveStale('late');
    await stalePending;
    assert.strictEqual(staleApplied, 0, 'stale success cannot update a new view');
    assert.strictEqual(staleBtn.textContent, '保存');
  }
  {
    const secretUrl = 'https://api.day.app/SECRET_KEY';
    const dingUrl = 'https://oapi.dingtalk.com/robot/send?access_token=DING_SECRET';
    const dingSecret = 'DING_KEY';
    const loaded = {
      provider: 'bark',
      channels: [
        { provider: 'bark', name: 'Bark', enabled: false, bark_url: secretUrl },
        { provider: 'dingtalk', name: '钉钉', enabled: true, dingtalk_url: dingUrl, dingtalk_secret: dingSecret },
        { provider: 'webhook', name: 'Webhook', enabled: false, webhook_url: 'https://hooks.example/PRIVATE_PATH' },
      ],
    };
    let saveMode = 'defer';
    let resolveSave = null;
    const nh = notifyHarness(loaded, {
      api: async (path, opts = {}) => {
        if (path === '/api/admin/notify' && opts.method === 'PUT') {
          if (saveMode === 'reject') throw new Error('保存失败');
          return new Promise((resolve) => { resolveSave = () => resolve({ channels: opts.body.channels }); });
        }
        return {};
      },
    });
    const ui = nh.ui;
    await ui.sb.renderAdminNotify({ tab: 'notify', seq: 1 });
    const markup = ui.$('adminContent').innerHTML;
    for (const token of [
      'id="notifyBarkUrl" type="password"',
      'id="notifyDingtalkSecret" type="password"',
      'id="notifyEyeBarkUrl"', 'aria-label="显示Webhook 地址"',
      'id="notifyCopyBarkUrl"', 'aria-label="复制Webhook 地址"',
    ]) assert(markup.includes(token), `notification markup missing ${token}`);
    assert(!markup.includes('SECRET_KEY') && !markup.includes('DING_SECRET') && !markup.includes('DING_KEY'),
      'sensitive values are not rendered into admin HTML or attributes');
    assert.strictEqual(ui.$('notifyBarkUrl').value, secretUrl);
    assert.strictEqual(ui.$('notifyBarkUrl').type, 'password');
    ui.$('notifyEyeBarkUrl').onclick();
    assert.strictEqual(ui.$('notifyBarkUrl').type, 'text');
    assert.strictEqual(ui.$('notifyBarkUrl').value, secretUrl, 'revealing keeps input value intact');
    assert.strictEqual(ui.$('notifyEyeBarkUrl').getAttribute('aria-label'), '隐藏Webhook 地址');
    nh.channelEls.dingtalk.onclick();
    assert.strictEqual(ui.$('notifyBarkUrl').type, 'password', 'switching channel restores mask');
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'password');
    assert.strictEqual(ui.$('notifyDingtalkUrl').value, dingUrl);
    assert.strictEqual(ui.$('notifyDingtalkSecret').value, dingSecret);
    assert.strictEqual(ui.$('notifyDingtalkUrl').value.includes('DING_SECRET'), true);
    assert.strictEqual(nh.copyWrites.length, 0, 'copying requires an explicit user action');
    await ui.$('notifyCopyDingtalkUrl').onclick();
    assert.deepStrictEqual(nh.copyWrites, [dingUrl]);
    assert.strictEqual(ui.$('notifyCopyDingtalkUrl').textContent, '✓ 已复制');
    assert(ui.$('srAnnouncer').textContent.includes('已复制推送地址'));
    assert(!ui.$('srAnnouncer').textContent.includes('DING_SECRET'));
    nh.timers.advance(1500);
    assert.strictEqual(ui.$('notifyCopyDingtalkUrl').textContent, '复制');

    const beforeToggle = ui.calls.api.length;
    nh.toggleEls.dingtalk.checked = false;
    nh.toggleEls.dingtalk.onchange();
    assert.strictEqual(ui.calls.api.length, beforeToggle, 'notification channel switch stays a local draft change');
    assert.strictEqual(ui.$('notifySummary').textContent, '已启用 0 / 6 个渠道');
    nh.toggleEls.dingtalk.checked = true;
    nh.toggleEls.dingtalk.onchange();
    assert.strictEqual(ui.$('notifySummary').textContent, '已启用 1 / 6 个渠道');

    const saveBtn = ui.$('notifySaveBtn');
    const countSaves = () => ui.calls.api.filter((c) => c.path === '/api/admin/notify' && c.opts.method === 'PUT').length;
    saveBtn.onclick();
    saveBtn.onclick();
    await flushMicrotasks();
    assert.strictEqual(countSaves(), 1, 'notification save prevents duplicate submission');
    assert(saveBtn.disabled);
    assert.strictEqual(saveBtn.textContent, '保存中…');
    const dingInput = ui.$('notifyDingtalkUrl');
    dingInput.value = 'https://new.example/NEW_SECRET';
    dingInput.oninput();
    resolveSave();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(saveBtn.textContent, '✓ 已保存');
    assert.strictEqual(dingInput.value, 'https://new.example/NEW_SECRET', 'save response must not overwrite new input');
    assert(ui.calls.toast.some((t) => String(t[0]).includes('新输入尚未保存')));
    const saveCall = ui.calls.api.find((c) => c.path === '/api/admin/notify' && c.opts.method === 'PUT');
    const savedDing = saveCall.opts.body.channels.find((c) => c.provider === 'dingtalk');
    assert.strictEqual(savedDing.dingtalk_url, dingUrl, 'save submits the real draft value');
    assert.strictEqual(savedDing.dingtalk_secret, dingSecret, 'mask never replaces the real secret');
    nh.timers.advance(1500);
    assert(!saveBtn.disabled && saveBtn.textContent === '保存全部渠道');

    ui.$('notifyCancelBtn').onclick();
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'password');
    assert.strictEqual(ui.$('notifyDingtalkUrl').value, dingUrl);
    ui.$('notifyEyeDingtalkUrl').onclick();
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'text');
    saveBtn.onclick();
    await flushMicrotasks();
    resolveSave();
    await flushMicrotasks();
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'password', 'successful save restores hidden state');
    assert.strictEqual(saveBtn.textContent, '✓ 已保存');
    nh.timers.advance(1500);

    saveMode = 'reject';
    saveBtn.onclick();
    await flushMicrotasks();
    await flushMicrotasks();
    assert(!saveBtn.disabled);
    assert.strictEqual(saveBtn.textContent, '保存全部渠道');
    assert(ui.calls.toast.some((t) => t[0] === '保存失败' && t[1] === 'error'));
    saveMode = 'defer';
    const savesBeforeRetry = countSaves();
    saveBtn.onclick();
    await flushMicrotasks();
    assert.strictEqual(countSaves(), savesBeforeRetry + 1, 'failed save remains retryable');
    resolveSave();
    await flushMicrotasks();
  }
  {
    let regEl = null;
    const patchCalls = [];
    let patches = [];
    const ui = uiHarness({
      state: { mode: 'admin', adminTab: 'domains' },
      querySelectorAll(sel) {
        if (sel === '[data-reg-domain]') return [regEl];
        return [];
      },
    });
    regEl = ui.$('reg-domain-check');
    regEl.dataset.regDomain = 'example.com';
    regEl.checked = false;
    ui.sb.formatDateYMD = String;
    ui.sb.adminRunIsCurrent = () => true;
    ui.sb.adminErr = (e) => { throw e; };
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/domains' && !opts.method) {
        return [{ name: 'example.com', user_count: 1, dkim_enabled: false, registration_enabled: false, created_at: '2026-01-01' }];
      }
      if (path === '/api/admin/dns?domain=example.com') return { records: [{ type: 'TXT', host: '@', value: 'v=spf1', note: '' }] };
      if (path === '/api/admin/domains/example.com' && opts.method === 'PATCH') {
        patchCalls.push(opts);
        return new Promise((resolve, reject) => patches.push({ resolve, reject }));
      }
      return {};
    };
    for (const name of ['announce', 'copyTextWithFeedback', 'bindCopyButton', 'showDNSGuide', 'renderAdminDomains']) {
      vm.runInContext(fn(name), ui.sb);
    }
    vm.runInContext('const adminPending = new Map();', ui.sb);
    for (const name of ['trackAdminPending', 'hasAdminPending', 'waitForAdminPending']) vm.runInContext(fn(name), ui.sb);
    await ui.sb.renderAdminDomains({ tab: 'domains', seq: 1 });
    assert(ui.$('dnsGuideBox').innerHTML.includes('id="dnsCopy0"'), 'DNS guide provides an explicit copy button');
    regEl.checked = true;
    const pending = regEl.onchange();
    assert.strictEqual(patchCalls.length, 1);
    assert(regEl.disabled, 'immediate switch waits for server confirmation');
    assert.strictEqual(regEl.getAttribute('aria-busy'), 'true');
    regEl.onchange();
    assert.strictEqual(patchCalls.length, 1, 'pending immediate switch ignores repeat changes');
    assert.strictEqual(regEl.checked, false, 'repeat change while pending keeps submitted state');
    patches[0].reject(new Error('域名设置失败'));
    await pending;
    assert.strictEqual(regEl.checked, false, 'failed immediate switch rolls back');
    assert(!regEl.disabled);
    assert(ui.calls.toast.some((t) => t[0] === '域名设置失败' && t[1] === 'error'));
    assert(ui.$('srAnnouncer').textContent.includes('example.com') && ui.$('srAnnouncer').textContent.includes('失败'),
      'domain switch failure is announced with the affected domain');
    regEl.checked = true;
    const retry = regEl.onchange();
    assert.strictEqual(patchCalls.length, 2, 'failed immediate switch can be retried');
    assert(regEl.disabled);
    patches[1].resolve({ ok: true });
    await retry;
    assert.strictEqual(regEl.checked, true);
    assert(!regEl.disabled);
    assert(ui.$('srAnnouncer').textContent.includes('example.com') && ui.$('srAnnouncer').textContent.includes('已允许'),
      'domain switch success is announced with the affected domain');

    const dnsDeferred = [];
    ui.sb.api = async (path) => {
      if (path.startsWith('/api/admin/dns?')) return new Promise((resolve, reject) => dnsDeferred.push({ resolve, reject }));
      return {};
    };
    const staleGuide = ui.sb.showDNSGuide('example.com', { tab: 'domains', seq: 1 });
    const freshGuide = ui.sb.showDNSGuide('example.com', { tab: 'domains', seq: 1 });
    dnsDeferred[1].resolve({ records: [] });
    await freshGuide;
    dnsDeferred[0].reject(new Error('stale dns failure'));
    await staleGuide;
    assert(!ui.calls.toast.some((t) => String(t[0]).includes('stale dns failure')),
      'stale DNS guide failure is ignored like a stale success');

    const usersSource = fn('renderAdminUsers');
    assert(usersSource.includes('id="regCopyInviteBtn"'));
    assert(usersSource.includes("bindCopyButton($('regCopyInviteBtn')"));
    const dnsSource = fn('showDNSGuide');
    assert(dnsSource.includes('id="dnsCopy${i}"'));
    assert(dnsSource.includes('bindCopyButton(copyBtn, () => r.value'));
  }

  // T20 follow-up real-handler regressions (fake API/timers only; no real requests).
  {
    const regData = { invite_code: 'OLDCODE', invite_limit: 5, invite_used: 2, invite_remaining: 3, approval_required: false, max_users: 10 };
    const domains = [{ name: 'a.test', registration_enabled: false }];
    let activeSeq = 1;
    let inviteCalls = 0;
    let putCalls = 0;
    let releaseInvite = null;
    let releasePut = null;
    let confirmCalls = 0;
    let confirmResult = true;
    const writes = [];
    const ui = adminPageHarness({
      tab: 'users',
      querySelectorAll: () => [],
      navigator: { clipboard: { writeText: async (v) => writes.push(v) } },
      confirmBox: async () => { confirmCalls++; return confirmResult; },
    });
    loadAdminPending(ui);
    vm.runInContext(fn('renderAdminUsers'), ui.sb);
    ui.sb.adminRunIsCurrent = (ctx) => ctx && ctx.tab === 'users' && ctx.seq === activeSeq;
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/users') return [];
      if (path === '/api/admin/domains') return domains.map((d) => ({ ...d }));
      if (path === '/api/admin/registration' && !opts.method) return { ...regData };
      if (path === '/api/admin/registration' && opts.method === 'PUT') {
        putCalls++;
        return new Promise((resolve) => {
          releasePut = () => {
            regData.invite_code = opts.body.invite_code;
            regData.invite_limit = opts.body.invite_limit;
            regData.invite_used = 3;
            regData.invite_remaining = 2;
            resolve({ ok: true });
          };
        });
      }
      if (path === '/api/admin/registration/invite') {
        inviteCalls++;
        return new Promise((resolve) => {
          releaseInvite = () => {
            regData.invite_code = 'NEWCODE';
            regData.invite_limit = opts.body.uses;
            regData.invite_used = 0;
            regData.invite_remaining = opts.body.uses;
            resolve({ invite_code: 'NEWCODE', invite_limit: opts.body.uses, invite_used: 0, invite_remaining: opts.body.uses });
          };
        });
      }
      return {};
    };
    await ui.sb.renderAdminUsers({ tab: 'users', seq: 1 });
    const emptyUsersHtml = ui.$('adminContent').innerHTML;
    assert(emptyUsersHtml.includes('尚无用户。填写上方「创建新邮箱用户」表单并点击「创建用户」创建第一个账号。'),
      'empty user list points to the existing create-user form');
    assert(!emptyUsersHtml.includes('暂无数据'));
    ui.$('regInviteLimit').value = '4';
    ui.$('regGenInviteBtn').onclick();
    await flushMicrotasks();
    assert(inviteCalls === 1, 'generate starts after confirmation');
    assert(ui.$('regInvite').disabled && ui.$('regInviteLimit').disabled && ui.$('admSaveRegBtn').disabled && ui.$('regCopyInviteBtn').disabled,
      'generate locks conflicting invite fields, save, and copy');
    ui.$('regMaxUsers').value = '77';
    ui.$('regMaxUsers').oninput();
    ui.$('regApproval').checked = true;
    ui.$('regApproval').onchange();
    ui.$('admSaveRegBtn').onclick();
    assert.strictEqual(putCalls, 0, 'save cannot overlap pending generate');
    releaseInvite();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(ui.$('regInvite').value, 'NEWCODE', 'generated code always replaces old code');
    assert.strictEqual(String(ui.$('regInviteLimit').value), '4');
    assert(ui.$('regInviteUsage').textContent.includes('已用 0 / 4') && ui.$('regInviteUsage').textContent.includes('剩余 4'));
    assert.strictEqual(ui.$('regMaxUsers').value, '77', 'unrelated edits survive generate');
    assert.strictEqual(ui.$('regApproval').checked, true, 'approval draft survives generate');
    await ui.$('regCopyInviteBtn').onclick();
    assert.deepStrictEqual(writes, ['NEWCODE'], 'copy target follows effective generated code');
    ui.timers.advance(1500);

    confirmCalls = 0;
    confirmResult = false;
    ui.$('admSaveRegBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(putCalls, 1);
    assert(ui.$('regGenInviteBtn').disabled, 'generate is locked during save');
    ui.$('regMaxUsers').value = '88';
    ui.$('regMaxUsers').oninput();
    ui.$('regGenInviteBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(confirmCalls, 0, 'generate cannot start confirmation while save is pending');
    releasePut();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(ui.$('regInvite').value, 'NEWCODE');
    assert(ui.$('regInviteUsage').textContent.includes('已用 3 / 4') && ui.$('regInviteUsage').textContent.includes('剩余 2'),
      'save applies real preserved invite_used/remaining instead of assuming zero');
    assert.strictEqual(ui.$('regMaxUsers').value, '88', 'unrelated save-time edits are preserved');
    assert(ui.calls.toast.every((t) => !String(t[0]).includes('新输入尚未保存') || String(t[0]).includes('保存期间的新输入尚未保存')),
      'blocked generate does not cause a false new-input warning');

    confirmCalls = 0;
    confirmResult = false;
    ui.$('regGenInviteBtn').onclick();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(confirmCalls, 1, 'synced reg.invite_code drives subsequent replace confirmation');
    assert.strictEqual(inviteCalls, 1, 'cancelled confirmation sends no request');
  }
  {
    const regData = { invite_code: 'KEEP', invite_limit: 5, invite_used: 2, invite_remaining: 3, approval_required: false, max_users: 10 };
    let activeSeq = 1;
    let getRegCalls = 0;
    let postCalls = 0;
    let releaseInvite = null;
    const ui = adminPageHarness({ tab: 'users', querySelectorAll: () => [] });
    loadAdminPending(ui);
    vm.runInContext(fn('renderAdminUsers'), ui.sb);
    ui.sb.adminRunIsCurrent = (ctx) => ctx && ctx.tab === 'users' && ctx.seq === activeSeq;
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/users') return [];
      if (path === '/api/admin/domains') return [{ name: 'a.test', registration_enabled: true }];
      if (path === '/api/admin/registration' && !opts.method) { getRegCalls++; return { ...regData }; }
      if (path === '/api/admin/registration/invite') {
        postCalls++;
        return new Promise((resolve) => {
          releaseInvite = () => {
            regData.invite_code = 'FRESH';
            regData.invite_limit = 3;
            regData.invite_used = 0;
            regData.invite_remaining = 3;
            resolve({ invite_code: 'FRESH', invite_limit: 3, invite_used: 0, invite_remaining: 3 });
          };
        });
      }
      return {};
    };
    await ui.sb.renderAdminUsers({ tab: 'users', seq: 1 });
    ui.$('regInviteLimit').value = '3';
    ui.$('regGenInviteBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(postCalls, 1);
    activeSeq = 2;
    const before = getRegCalls;
    const reenter = ui.sb.renderAdminUsers({ tab: 'users', seq: 2 });
    await flushMicrotasks();
    assert.strictEqual(getRegCalls, before, 're-entering users page waits for pending invite generation before fetching');
    releaseInvite();
    await flushMicrotasks();
    await flushMicrotasks();
    await reenter;
    assert(getRegCalls > before);
    assert(ui.$('adminContent').innerHTML.includes('value="FRESH"'), 're-entered page shows the effective invite code');
    assert(ui.$('adminContent').innerHTML.includes('已用 0 / 3'));
    assert.strictEqual(postCalls, 1, 'pending invite action cannot be duplicated');
  }
  {
    const domains = [
      { name: 'a.test', registration_enabled: false },
      { name: 'b.test', registration_enabled: false },
    ];
    const patchCalls = [];
    const patches = [];
    const ui = adminPageHarness({ tab: 'users', querySelectorAll: () => [] });
    loadAdminPending(ui);
    vm.runInContext(fn('renderAdminUsers'), ui.sb);
    ui.sb.adminRunIsCurrent = () => true;
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/users') return [];
      if (path === '/api/admin/domains' && !opts.method) return domains.map((d) => ({ ...d }));
      if (path.startsWith('/api/admin/domains/') && opts.method === 'PATCH') {
        patchCalls.push({ name: decodeURIComponent(path.split('/').pop()), opts });
        return new Promise((resolve, reject) => patches.push({ resolve, reject }));
      }
      if (path === '/api/admin/registration') return { invite_code: '', invite_limit: 0, invite_used: 0, approval_required: false, max_users: 10 };
      return {};
    };
    await ui.sb.renderAdminUsers({ tab: 'users', seq: 1 });
    ui.$('regMaxUsers').value = '88';
    ui.$('regMaxUsers').oninput();
    ui.$('regOpenAllBtn').onclick();
    ui.$('regOpenAllBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(patchCalls.length, 1, 'batch open prevents duplicate submission');
    assert(ui.$('regOpenAllBtn').disabled && ui.$('regCloseAllBtn').disabled, 'batch conflict buttons are locked');
    ui.$('regCloseAllBtn').onclick();
    assert.strictEqual(patchCalls.length, 1, 'batch close cannot overlap pending batch open');
    patches[0].resolve({ ok: true });
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(patchCalls.length, 2);
    assert(ui.$('regOpenDomainsSummary').textContent.includes('a.test'));
    assert(!ui.$('regOpenDomainsSummary').textContent.includes('b.test'), 'domain summary reflects partial batch progress in place');
    assert.strictEqual(ui.$('regMaxUsers').value, '88', 'unrelated registration draft survives batch updates');
    patches[1].reject(new Error('b failed'));
    await flushMicrotasks();
    await flushMicrotasks();
    assert(ui.$('regOpenDomainsSummary').textContent.includes('a.test') && !ui.$('regOpenDomainsSummary').textContent.includes('b.test'),
      'partial batch failure reflects only successful domains');
    assert(ui.calls.toast.some((t) => String(t[0]).includes('已更新 1 / 2') && t[1] === 'error'));
    assert.strictEqual(ui.$('regMaxUsers').value, '88');
  }
  {
    const backups = [{ name: 'old.zip', size_bytes: 5, created_at: '2026-01-01' }];
    let activeSeq = 1;
    let getBackupsCalls = 0;
    let postCalls = 0;
    let releasePost = null;
    let settingsResponse = { interval_seconds: 3600, keep: 5 };
    const ui = adminPageHarness({ tab: 'backups', querySelectorAll: () => [] });
    loadAdminPending(ui);
    vm.runInContext(
      "let backupSettingsSavePromise = null; const BACKUP_INTERVAL_UNITS = [{ value: 1, label: '秒' }, { value: 60, label: '分钟' }, { value: 3600, label: '小时' }, { value: 86400, label: '天' }]; const MAX_BACKUP_INTERVAL_SECONDS = 315360000;",
      ui.sb
    );
    for (const name of ['backupRowsHTML', 'backupEncryptionModeHTML', 'backupIntervalParts', 'backupSettingsEditorHTML', 'bindBackupSettingsEditor', 'waitForPendingBackupSettingsSave', 'renderAdminBackups']) {
      vm.runInContext(fn(name), ui.sb);
    }
    const intervalInput = ui.$('admBackupIntervalValue');
    const unitSelect = ui.$('admBackupIntervalUnit');
    const keepInput = ui.$('admBackupKeep');
    const saveBtn = ui.$('admSaveBackupSettingsBtn');
    const editor = {
      querySelector(sel) {
        if (sel === '[data-backup-interval]') return intervalInput;
        if (sel === '[data-backup-unit]') return unitSelect;
        if (sel === '[data-backup-keep]') return keepInput;
        if (sel === '[data-backup-save]') return saveBtn;
        return null;
      },
    };
    ui.$('adminContent').querySelector = (sel) => (sel === '[data-backup-settings]' ? editor : null);
    ui.sb.adminRunIsCurrent = (ctx) => ctx && ctx.tab === 'backups' && ctx.seq === activeSeq;
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/backups' && !opts.method) { getBackupsCalls++; return backups.map((b) => ({ ...b })); }
      if (path === '/api/admin/backups' && opts.method === 'POST') {
        postCalls++;
        const name = 'new' + postCalls + '.zip';
        return new Promise((resolve) => {
          releasePost = () => {
            backups.unshift({ name, size_bytes: 9, created_at: '2026-01-02' });
            resolve({ name });
          };
        });
      }
      if (path === '/api/admin/backup-settings') return settingsResponse;
      return {};
    };
    await ui.sb.renderAdminBackups({ tab: 'backups', seq: 1 });
    const nowBtn = ui.$('admBackupNowBtn');
    nowBtn.onclick({ currentTarget: nowBtn });
    nowBtn.onclick({ currentTarget: nowBtn });
    await flushMicrotasks();
    assert.strictEqual(postCalls, 1, 'backup creation prevents duplicate submission');
    activeSeq = 2;
    const before = getBackupsCalls;
    const reenter = ui.sb.renderAdminBackups({ tab: 'backups', seq: 2 });
    await flushMicrotasks();
    assert.strictEqual(getBackupsCalls, before, 're-entering backups page waits for pending creation before fetching');
    releasePost();
    await flushMicrotasks();
    await flushMicrotasks();
    await reenter;
    assert(getBackupsCalls > before);
    assert(ui.$('adminContent').innerHTML.includes('new1.zip') && ui.$('adminContent').innerHTML.includes('old.zip'),
      're-entered backups page shows the new backup after pending creation');
    assert.strictEqual(intervalInput.value, '1');
    assert.strictEqual(keepInput.value, '5', 're-render fetches the saved policy snapshot');
    // Same-page creation while editing policy keeps unsaved policy values and refreshes list in place.
    activeSeq = 3;
    await ui.sb.renderAdminBackups({ tab: 'backups', seq: 3 });
    intervalInput.value = '11';
    unitSelect.value = '3600';
    keepInput.value = '13';
    nowBtn.onclick({ currentTarget: nowBtn });
    await flushMicrotasks();
    releasePost();
    await flushMicrotasks();
    await flushMicrotasks();
    assert(ui.$('backupListBody').innerHTML.includes('new2.zip') && ui.$('backupListBody').innerHTML.includes('new1.zip'),
      'same-page backup refresh shows the new backup in place');
    assert.strictEqual(intervalInput.value, '11');
    assert.strictEqual(unitSelect.value, '3600');
    assert.strictEqual(keepInput.value, '13', 'backup list refresh preserves unsaved policy inputs');
    settingsResponse = { interval_seconds: 3600, keep: 5, encryption_mode: 'blocked' };
    backups.length = 0;
    activeSeq = 4;
    await ui.sb.renderAdminBackups({ tab: 'backups', seq: 4 });
    assert.strictEqual(nowBtn.disabled, true, 'blocked backup mode disables the create button');
    nowBtn.onclick({ currentTarget: nowBtn });
    assert.strictEqual(postCalls, 2, 'blocked create handler never posts a backup');
    const blockedEmpty = ui.sb.backupRowsHTML([], true);
    assert(blockedEmpty.includes('请先配置密钥并离线保存') && !blockedEmpty.includes('点击「立即创建备份」'));
    settingsResponse = { interval_seconds: 3600, keep: 5 };
    activeSeq = 5;
    await ui.sb.renderAdminBackups({ tab: 'backups', seq: 5 });
    assert.strictEqual(nowBtn.disabled, false, 'legacy backend without encryption_mode keeps create enabled');
    assert(ui.sb.backupRowsHTML([], false).includes('点击「立即创建备份」'), 'non-blocked empty list keeps the original create hint');
  }
  {
    const loaded = {
      provider: 'dingtalk',
      channels: [
        { provider: 'bark', name: 'Bark', enabled: false, bark_url: 'https://api.day.app/BARK_SECRET' },
        { provider: 'dingtalk', name: '钉钉', enabled: true, dingtalk_url: 'https://oapi.dingtalk.com/robot/send?access_token=DING_SECRET', dingtalk_secret: 'DING_KEY' },
        { provider: 'webhook', name: 'Webhook', enabled: false, webhook_url: 'https://hooks.example/OLD_HOOK' },
      ],
    };
    let putCalls = 0;
    let deleteCalls = 0;
    let releasePut = null;
    let releaseDelete = null;
    const nh = notifyHarness(loaded, {
      api: async (path, opts = {}) => {
        if (path === '/api/admin/notify' && opts.method === 'PUT') {
          putCalls++;
          return new Promise((resolve) => { releasePut = () => resolve({ channels: opts.body.channels }); });
        }
        if (path === '/api/admin/notify' && opts.method === 'DELETE') {
          deleteCalls++;
          return new Promise((resolve) => {
            releaseDelete = () => resolve({
              channels: [
                { provider: 'bark', name: 'Bark', enabled: false, bark_url: 'https://api.day.app/BARK_SECRET' },
                { provider: 'dingtalk', name: '钉钉', enabled: false, dingtalk_url: '', dingtalk_secret: '' },
                { provider: 'webhook', name: 'Webhook', enabled: false, webhook_url: 'https://hooks.example/SERVER_HOOK' },
              ],
            });
          });
        }
        return {};
      },
    });
    const ui = nh.ui;
    await ui.sb.renderAdminNotify({ tab: 'notify', seq: 1 });
    nh.channelEls.dingtalk.onclick();
    ui.$('notifyEyeDingtalkUrl').onclick();
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'text');
    ui.$('notifySaveBtn').onclick();
    ui.$('notifySaveBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(putCalls, 1);
    assert(ui.$('notifyCancelBtn').disabled && ui.$('notifyDeleteBtn').disabled && nh.channelEls.webhook.disabled,
      'save locks conflicting cancel/channel/clear actions');
    nh.channelEls.webhook.onclick();
    assert.strictEqual(ui.$('notifyDingtalkUrl').value.includes('DING_SECRET'), true, 'channel switch is ignored while save is pending');
    ui.$('notifyDingtalkUrl').value = 'https://new.example/NEW_SECRET';
    ui.$('notifyDingtalkUrl').oninput();
    releasePut();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(ui.$('notifyDingtalkUrl').value, 'https://new.example/NEW_SECRET', 'unsaved notice edit is preserved');
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'password', 'save success always re-masks even with new input');
    assert.strictEqual(ui.$('notifyDingtalkUrl').disabled, false);
    assert.strictEqual(ui.$('notifyCancelBtn').disabled, false);

    // Prepare unrelated unsaved webhook draft, then delete active dingtalk while editing it.
    nh.channelEls.webhook.onclick();
    ui.$('notifyWebhookUrl').value = 'https://hooks.example/UNSAVED_HOOK';
    ui.$('notifyWebhookUrl').oninput();
    nh.channelEls.dingtalk.onclick();
    const deleteBtn = ui.$('notifyDeleteBtn');
    deleteBtn.onclick();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(deleteCalls, 1);
    assert(ui.$('notifyCancelBtn').disabled && ui.$('notifySaveBtn').disabled && nh.channelEls.webhook.disabled);
    ui.$('notifyDingtalkSecret').value = 'TEMP_DELETE_EDIT';
    ui.$('notifyDingtalkSecret').oninput();
    releaseDelete();
    await flushMicrotasks();
    await flushMicrotasks();
    assert.strictEqual(ui.$('notifyDingtalkUrl').value, '');
    assert.strictEqual(ui.$('notifyDingtalkSecret').value, '', 'delete success clears old values even after pending edit');
    assert.strictEqual(ui.$('notifyDingtalkUrl').type, 'password');
    const beforeCopy = nh.copyWrites.length;
    await ui.$('notifyCopyDingtalkUrl').onclick();
    assert.strictEqual(nh.copyWrites.length, beforeCopy, 'cleared channel cannot copy old push address');
    nh.channelEls.webhook.onclick();
    assert.strictEqual(ui.$('notifyWebhookUrl').value, 'https://hooks.example/UNSAVED_HOOK', 'other unsaved channel draft is preserved');
  }
  {
    let testCalls = [];
    let releaseTest = null;
    const loaded = {
      provider: 'dingtalk',
      channels: [
        { provider: 'dingtalk', name: '钉钉', enabled: true, dingtalk_url: 'https://oapi.dingtalk.com/robot/send?access_token=DING_SECRET', dingtalk_secret: 'DING_KEY' },
        { provider: 'webhook', name: 'Webhook', enabled: true, webhook_url: 'https://hooks.example/HOOK' },
      ],
    };
    const nh = notifyHarness(loaded, {
      api: async (path, opts = {}) => {
        if (path !== '/api/admin/notify/test') return {};
        testCalls.push(opts.body.channel);
        if (opts.body.channel.provider === 'dingtalk') {
          return new Promise((resolve, reject) => { releaseTest = { resolve, reject }; });
        }
        if (opts.body.channel.provider === 'webhook') {
          return Promise.reject(new Error('webhook down'));
        }
        return Promise.resolve({ ok: true });
      },
    });
    const ui = nh.ui;
    await ui.sb.renderAdminNotify({ tab: 'notify', seq: 1 });
    const normalApi = ui.sb.api;
    ui.$('notifyTestBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(testCalls.length, 1);
    nh.channelEls.webhook.onclick();
    releaseTest.resolve({ ok: true });
    await flushMicrotasks();
    await flushMicrotasks();
    releaseTest = null;
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/notify/test') {
        testCalls.push(opts.body.channel);
        return Promise.reject(new Error((opts.body.channel.provider || 'channel') + ' down'));
      }
      return normalApi(path, opts);
    };
    assert(ui.calls.toast.some((t) => String(t[0]).includes('钉钉') && String(t[0]).includes('测试通知已发送')),
      'current-channel test success is attributed to the captured channel');
    const beforeAll = testCalls.length;
    ui.$('notifyTestAllBtn').onclick();
    await flushMicrotasks();
    await flushMicrotasks();
    await flushMicrotasks();
    assert(testCalls.length > beforeAll, 'test-all dispatches enabled channels');
    assert.strictEqual(testCalls[beforeAll].provider, 'dingtalk', 'test-all includes the active dingtalk channel');
    assert(testCalls.slice(beforeAll).some((c) => c.provider === 'webhook'), 'test-all includes the enabled webhook channel');
    const allErrorToast = ui.calls.toast.find((t) => t[1] === 'error');
    assert(allErrorToast && String(allErrorToast[0]).includes('2 个渠道') && String(allErrorToast[0]).includes('钉钉') && String(allErrorToast[0]).includes('Webhook'),
      `all-channel test failure reports failed channel identities, got toasts=${JSON.stringify(ui.calls.toast)} calls=${testCalls.length} before=${beforeAll} text=${ui.$('notifyTestAllBtn').textContent}`);
    assert(!ui.$('notifyTestAllBtn').disabled, 'failed test-all remains retryable');
    nh.toggleEls.dingtalk.checked = false;
    nh.toggleEls.dingtalk.onchange();
    nh.toggleEls.webhook.checked = false;
    nh.toggleEls.webhook.onchange();
    const beforeNone = testCalls.length;
    ui.$('notifyTestAllBtn').onclick();
    await flushMicrotasks();
    assert.strictEqual(testCalls.length, beforeNone, 'no-enabled test-all sends nothing');
    assert(ui.calls.toast.some((t) => String(t[0]).includes('没有已启用的通知渠道') && t[1] === 'warn'));
  }

  // Backup row actions survive in-place tbody refresh (real production handlers, mock DOM).
  {
    const backups = [{ name: 'row1.zip', size_bytes: 5, created_at: '2026-01-01' }];
    let verifyCalls = 0;
    let restoreCalls = 0;
    let deleteCalls = 0;
    let confirmCalls = 0;
    let confirmResult = false;
    let releasePost = null;
    let postCalls = 0;
    const ui = adminPageHarness({
      tab: 'backups',
      querySelectorAll: () => [],
      confirmBox: async () => { confirmCalls++; return confirmResult; },
    });
    loadAdminPending(ui);
    vm.runInContext(
      "let backupSettingsSavePromise = null; const BACKUP_INTERVAL_UNITS = [{ value: 1, label: '秒' }, { value: 60, label: '分钟' }, { value: 3600, label: '小时' }, { value: 86400, label: '天' }]; const MAX_BACKUP_INTERVAL_SECONDS = 315360000;",
      ui.sb
    );
    for (const name of ['backupRowsHTML', 'backupEncryptionModeHTML', 'backupIntervalParts', 'backupSettingsEditorHTML', 'bindBackupSettingsEditor', 'waitForPendingBackupSettingsSave', 'renderAdminBackups']) {
      vm.runInContext(fn(name), ui.sb);
    }
    const intervalInput = ui.$('admBackupIntervalValue');
    const unitSelect = ui.$('admBackupIntervalUnit');
    const keepInput = ui.$('admBackupKeep');
    const saveBtn = ui.$('admSaveBackupSettingsBtn');
    const editor = {
      querySelector(sel) {
        if (sel === '[data-backup-interval]') return intervalInput;
        if (sel === '[data-backup-unit]') return unitSelect;
        if (sel === '[data-backup-keep]') return keepInput;
        if (sel === '[data-backup-save]') return saveBtn;
        return null;
      },
    };
    ui.$('adminContent').querySelector = (sel) => (sel === '[data-backup-settings]' ? editor : null);
    const tbody = ui.$('backupListBody');
    let cachedHtml = null;
    const rowCache = {};
    tbody.querySelectorAll = (sel) => {
      const html = String(tbody.innerHTML || '');
      if (html !== cachedHtml) {
        cachedHtml = html;
        rowCache['[data-verify-bk]'] = [];
        rowCache['[data-restore-bk]'] = [];
        rowCache['[data-del-bk]'] = [];
        for (const [name, attr, kind] of [
          ['row1.zip', 'data-verify-bk', 'verifyBk'],
          ['row1.zip', 'data-restore-bk', 'restoreBk'],
          ['row1.zip', 'data-del-bk', 'delBk'],
          ['row2.zip', 'data-verify-bk', 'verifyBk'],
          ['row2.zip', 'data-restore-bk', 'restoreBk'],
          ['row2.zip', 'data-del-bk', 'delBk'],
          ['row3.zip', 'data-verify-bk', 'verifyBk'],
          ['row3.zip', 'data-restore-bk', 'restoreBk'],
          ['row3.zip', 'data-del-bk', 'delBk'],
        ]) {
          if (html.includes(`${attr}="${name}"`)) {
            rowCache[`[${attr}]`].push({
              dataset: { [kind]: name },
              disabled: false,
              onclick: null,
              click() { return this.onclick ? this.onclick() : undefined; },
            });
          }
        }
      }
      return rowCache[sel] || [];
    };
    ui.sb.adminRunIsCurrent = () => true;
    ui.sb.api = async (path, opts = {}) => {
      if (path === '/api/admin/backups' && !opts.method) {
        return backups.map((b) => ({ ...b }));
      }
      if (path === '/api/admin/backups' && opts.method === 'POST') {
        postCalls++;
        const name = 'row' + (postCalls + 1) + '.zip';
        return new Promise((resolve) => {
          releasePost = () => {
            backups.unshift({ name, size_bytes: 5, created_at: '2026-01-02' });
            resolve({ name });
          };
        });
      }
      if (path === '/api/admin/backup-settings') return { interval_seconds: 3600, keep: 5 };
      if (path.endsWith('/verify')) { verifyCalls++; return { files: 1 }; }
      if (path.endsWith('/restore')) { restoreCalls++; return {}; }
      if (opts.method === 'DELETE' && path.startsWith('/api/admin/backups/')) { deleteCalls++; return { ok: true }; }
      return {};
    };
    await ui.sb.renderAdminBackups({ tab: 'backups', seq: 1 });
    intervalInput.value = '11';
    const refreshRows = async () => {
      const nowBtn = ui.$('admBackupNowBtn');
      nowBtn.onclick({ currentTarget: nowBtn });
      await flushMicrotasks();
      releasePost();
      await flushMicrotasks();
      await flushMicrotasks();
      ui.timers.advance(1500);
    };
    await refreshRows();
    await refreshRows();
    assert.strictEqual(postCalls, 2);
    assert.strictEqual(intervalInput.value, '11', 'repeated list refresh keeps policy draft');
    assert(tbody.innerHTML.includes('data-verify-bk="row3.zip"') && tbody.innerHTML.includes('data-del-bk="row3.zip"'));
    const verifyBtn = tbody.querySelectorAll('[data-verify-bk]').find((b) => b.dataset.verifyBk === 'row3.zip');
    assert(verifyBtn && typeof verifyBtn.onclick === 'function', 'refreshed row has a verify handler');
    verifyBtn.click();
    await flushMicrotasks();
    assert.strictEqual(verifyCalls, 1, 'verify on a refreshed row calls the API exactly once');
    const restoreBtn = tbody.querySelectorAll('[data-restore-bk]').find((b) => b.dataset.restoreBk === 'row3.zip');
    assert(restoreBtn && typeof restoreBtn.onclick === 'function', 'refreshed row has a restore handler');
    confirmResult = false;
    await restoreBtn.click();
    await flushMicrotasks();
    assert.strictEqual(confirmCalls, 1, 'restore still confirms before acting');
    assert.strictEqual(restoreCalls, 0, 'cancelled restore does nothing');
    const deleteBtn = tbody.querySelectorAll('[data-del-bk]').find((b) => b.dataset.delBk === 'row3.zip');
    assert(deleteBtn && typeof deleteBtn.onclick === 'function', 'refreshed row has a delete handler');
    await deleteBtn.click();
    await flushMicrotasks();
    assert.strictEqual(confirmCalls, 2, 'delete still confirms before acting');
    assert.strictEqual(deleteCalls, 0, 'cancelled delete does nothing');
    assert.strictEqual(intervalInput.value, '11', 'row actions keep unsaved policy draft');
  }

  // Batch 4 T12: configuration, live statistics, and this-run DNS checks are labeled accurately.
  {
    const ovUi = uiHarness({ state: { mode: 'admin', adminTab: 'overview' } });
    Object.assign(ovUi.sb, {
      adminRunIsCurrent: () => true,
      adminErr: (e) => { throw e; },
      waitForPendingBackupSettingsSave: async () => {},
      backupSettingsEditorHTML: () => '<div data-backup-settings></div>',
      bindBackupSettingsEditor: () => {},
    });
    vm.runInContext(fn('renderAdminOverview'), ovUi.sb);
    ovUi.sb.api = async (path) => {
      if (path === '/api/admin/stats') {
        return {
          users: 2, domains: 1, messages: 7, queue_pending: 0, queue_failed: 0,
          hostname: 'mail.example', tls_enabled: true, dkim_enabled: false, relay_host: '',
        };
      }
      if (path === '/api/admin/backup-settings') return { interval_seconds: 3600, keep: 5 };
      return {};
    };
    await ovUi.sb.renderAdminOverview({ tab: 'overview', seq: 1 });
    const overviewHtml = ovUi.$('adminContent').innerHTML;
    assert(overviewHtml.includes('<div class="stat-label">邮箱账户</div><div class="stat-value">2</div>'),
      'overview keeps real database statistics');
    assert(overviewHtml.includes('运行配置') && overviewHtml.includes('不代表 SMTP / IMAP 连通性'),
      'overview labels configuration instead of claiming SMTP/IMAP probes');
    assert(overviewHtml.includes('TLS / STARTTLS 证书') && overviewHtml.includes('已配置') && overviewHtml.includes('未配置'),
      'certificate and DKIM tags describe configured state');
    assert(overviewHtml.includes('直连对方 MX'));
    for (const token of ['系统状态正常', '全部通过', '上次检查', '最近一封邮件已于']) {
      assert(!overviewHtml.includes(token), `overview must not fabricate status text: ${token}`);
    }

    const dnsUi = uiHarness({ state: { mode: 'admin', adminTab: 'domains' } });
    const formatted = [];
    dnsUi.sb.formatDateFull = (iso) => {
      formatted.push(iso);
      return iso === '2026-12-30T09:05:00Z' ? '2026/12/30 09:05:00' : '';
    };
    vm.runInContext(fn('showDNSCheck'), dnsUi.sb);
    dnsUi.sb.api = async (path) => {
      if (!path.startsWith('/api/admin/dns/check')) return {};
      return {
        checked_at: '2026-12-30T09:05:00Z',
        summary: { ok: 3, warn: 1, fail: 1 },
        items: [{ key: 'mx', label: 'MX 邮件交换记录', status: 'ok', detail: 'MX 已指向本机邮件主机名' }],
      };
    };
    await dnsUi.sb.showDNSCheck('example.com');
    const dnsHtml = dnsUi.$('dnsCheckBox').innerHTML;
    assert.deepStrictEqual(formatted, ['2026-12-30T09:05:00Z'], 'DNS check formats the API checked_at value');
    assert(dnsHtml.includes('通过 3 · 警告 1 · 未通过 1'), 'DNS check shows the real summary counts');
    assert(dnsHtml.includes('本次检测：2026/12/30 09:05:00'), 'DNS check labels the timestamp as this run');
    assert(dnsHtml.includes('检测范围：MX、A/AAAA、SPF、DKIM、DMARC'));
    assert(dnsHtml.includes('不保存历史记录'), 'DNS check does not imply persisted history');
    assert(!dnsHtml.includes('上次检查'));

    dnsUi.sb.api = async () => ({ checked_at: '', summary: { ok: 0, warn: 0, fail: 0 }, items: [] });
    await dnsUi.sb.showDNSCheck('example.com');
    const dnsNoTime = dnsUi.$('dnsCheckBox').innerHTML;
    assert(dnsNoTime.includes('本次检测已完成') && !dnsNoTime.includes('本次检测：'),
      'missing checked_at falls back without an empty timestamp placeholder');
  }

  // Batch 4 T13: list sender display names and first-sentence previews stay escaped and preserve body labels.
  {
    const ui = uiHarness({
      state: {
        messages: [
          { id: 1, from: '"Doe, John" <john@example.com>', preview: 'First sentence. Second sentence.', subject: 'S1', flags: ['\\Seen'], date: '' },
          { id: 2, from: '=?utf-8?q?J=C3=B6hn_Doe?= <john@example.com>', preview: 'Hello world. Second sentence.', subject: 'S2', flags: ['\\Seen'], date: '' },
          { id: 3, from: '<pure@example.com>', preview: '<b>Escaped</b> & "quotes". Later', subject: 'S3', flags: ['\\Seen'], date: '' },
          { id: 4, from: 'plain@example.com', preview: '> From: Carol\n> Subject: Quote\n> 引用第一句。引用第二句。', subject: 'S4', flags: ['\\Seen'], date: '' },
          { id: 5, from: '', preview: '<img src=x onerror=alert(1)>. Later', subject: 'S5', flags: ['\\Seen'], date: '' },
          { id: 6, from: '=?UTF-8?B?5byg5LiJ?= <zhang@example.com>', preview: 'Base64 name. Later', subject: 'S6', flags: ['\\Seen'], date: '' },
          { id: 7, from: '"John \\"Q\\" Doe" <j@example.com>', preview: '', subject: 'S7', flags: ['\\Seen'], date: '' },
        ],
      },
    });
    ui.$('msgList').innerHTML = '';
    ui.sb.renderMessageList();
    const html = ui.$('msgList').innerHTML;
    const senders = [...html.matchAll(/<span class="msg-sender">([\s\S]*?)<\/span>/g)].map((m) => m[1]);
    const previews = [...html.matchAll(/<span class="msg-preview">([\s\S]*?)<\/span>/g)].map((m) => m[1]);
    assert.deepStrictEqual(senders, [
      'Doe, John', 'Jöhn Doe', 'pure@example.com', 'plain@example.com',
      '未知发件人', '张三', 'John &quot;Q&quot; Doe',
    ]);
    assert.strictEqual(previews[0], 'First sentence.');
    assert.strictEqual(previews[1], 'Hello world.');
    assert.strictEqual(previews[2], '&lt;b&gt;Escaped&lt;/b&gt; &amp; &quot;quotes&quot;.');
    assert(previews[3].includes('From: Carol') && previews[3].includes('Subject: Quote')
      && previews[3].includes('引用第一句。') && !previews[3].includes('引用第二句'),
      'forwarded From/Subject lines are preserved while truncating after the first sentence');
    assert(previews[4].includes('&lt;img') && !html.includes('<img src=x'), 'preview content is escaped');
    assert.strictEqual(previews[5], 'Base64 name.');
    assert.strictEqual(ui.calls.api.length, 0, 'list rendering does not fetch raw messages per row');
    assert.strictEqual(ui.sb.messagePreviewSnippet('From: Alice Actual body. Next sentence.'), 'From: Alice Actual body.');
    assert.strictEqual(ui.sb.messagePreviewSnippet('Hi Dr. Smith, e.g. this is one. Next sentence.'), 'Hi Dr. Smith, e.g. this is one.');
    assert.strictEqual(ui.sb.messagePreviewSnippet('1. First item. Second item.'), '1. First item.');
    assert.strictEqual(ui.sb.messagePreviewSnippet('他说「你好。」然后走了。'), '他说「你好。」');
    assert.strictEqual(ui.sb.messagePreviewSnippet('He said "Hi." Then left.'), 'He said "Hi."');
    assert.strictEqual(ui.sb.messagePreviewSnippet('Complete first sentence. Second sentence.'), 'Complete first sentence.');
    assert.strictEqual(ui.sb.messagePreviewSnippet('A'.repeat(89) + '. Second'), 'A'.repeat(80) + '…');
    assert.strictEqual(ui.sb.messagePreviewSnippet('A'.repeat(90)), 'A'.repeat(80) + '…');
    assert.strictEqual(ui.sb.decodeRfc2047('=?utf-8?q?Doe=2C_John?= =?utf-8?q?_Smith?='), 'Doe, John Smith');
    assert.strictEqual(ui.sb.messageSenderLabel('"Doe, John" <john@example.com>'), 'Doe, John');
    assert.strictEqual(ui.sb.messageSenderLabel('<pure@example.com>'), 'pure@example.com');
    assert.strictEqual(ui.sb.messageSenderLabel('plain@example.com'), 'plain@example.com');
    assert.strictEqual(ui.sb.decodeRfc2047('=?gb2312?q?=D5=C5=C8=FD?='), '张三');
    assert.strictEqual(ui.sb.decodeRfc2047('=?gbk?q?=D5=C5=C8=FD?='), '张三');
    assert.strictEqual(ui.sb.decodeRfc2047('=?gb18030?q?=95=32=82=36?='), '𠀀');
    assert.strictEqual(ui.sb.decodeRfc2047('=?big5?q?=B1=69=A4=54?='), '張三');
    assert.strictEqual(ui.sb.decodeRfc2047('=?x-unknown?q?Hello?= =?utf-8?q?World?='), '=?x-unknown?q?Hello?= World');
    assert.strictEqual(ui.sb.decodeRfc2047('=?x-unknown?q?Hello?= =?x-unknown?q?World?='), '=?x-unknown?q?Hello?= =?x-unknown?q?World?=');
  }

  // Batch 4 T15: emoji controls become line icons and default avatars stay in the blue-purple palette.
  {
    assert(!/[🌙☀️👁📎]/u.test(indexHtml + source), 'emoji control glyphs are removed from the Webmail UI');
    const loginToggleTag = indexHtml.match(/<button[^>]*id="toggleLoginPass"[^>]*>/)[0];
    assert(loginToggleTag.includes('aria-label="显示密码"') && loginToggleTag.includes('aria-pressed="false"'));
    assert(/<button[^>]*id="toggleLoginPass"[^>]*>[\s\S]*?<svg[\s\S]*?aria-hidden="true"[\s\S]*?<\/button>/.test(indexHtml),
      'login password toggle uses an aria-hidden line SVG');
    assert(indexHtml.includes('<span data-icon="paperclip"></span> 添加附件'), 'attachment control keeps its text with the shared line icon');
    assert(/moon:\s*'<svg[^']*stroke="currentColor"/.test(source) && /sun:\s*'<svg[^']*stroke="currentColor"/.test(source),
      'theme line icons follow the existing SVG style');

    const paletteMatch = source.match(/const AVATAR_COLORS = (\[[^\]]+\]);/);
    assert(paletteMatch, 'avatar palette declaration exists');
    const palette = JSON.parse(paletteMatch[1].replace(/'/g, '"'));
    assert.strictEqual(palette.length, 8);
    const hue = (hex) => {
      const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255);
      const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
      if (!d) return 0;
      let h;
      if (max === r) h = ((g - b) / d) % 6;
      else if (max === g) h = (b - r) / d + 2;
      else h = (r - g) / d + 4;
      h *= 60;
      return h < 0 ? h + 360 : h;
    };
    assert(palette.every((hex) => { const h = hue(hex); return h >= 185 && h <= 290; }),
      `avatar palette must stay blue-purple, got ${palette.join(', ')}`);
    assert(!palette.includes('#0ea5e9'), 'bright sky blue with low white-text contrast is removed');
    const whiteContrast = (hex) => {
      const channels = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
        .map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
      const luminance = 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
      return 1.05 / (luminance + 0.05);
    };
    for (const hex of palette) {
      assert(whiteContrast(hex) >= 4.5, `${hex} white-text contrast ${whiteContrast(hex).toFixed(2)} must be >= 4.5`);
    }
    const colorSb = {};
    vm.createContext(colorSb);
    vm.runInContext(`const AVATAR_COLORS = ${paletteMatch[1]};` + fn('avatarColor'), colorSb);
    for (const addr of ['a@example.com', 'b@example.com', 'c@example.com', 'd@example.com', 'e@example.com', 'f@example.com', 'g@example.com', 'h@example.com']) {
      assert(palette.includes(colorSb.avatarColor(addr)), `avatar color for ${addr} stays in palette`);
    }

    const passUi = uiHarness();
    assert.strictEqual(typeof passUi.sb.setLoginPassVisible, 'function', 'login password toggle helper exists');
    passUi.$('loginPass').type = 'password';
    passUi.sb.setLoginPassVisible(true);
    assert.strictEqual(passUi.$('loginPass').type, 'text');
    assert.strictEqual(passUi.$('toggleLoginPass').getAttribute('aria-label'), '隐藏密码');
    assert.strictEqual(passUi.$('toggleLoginPass').getAttribute('aria-pressed'), 'true');
    assert.strictEqual(passUi.$('toggleLoginPass').title, '隐藏密码');
    passUi.sb.setLoginPassVisible(false);
    assert.strictEqual(passUi.$('loginPass').type, 'password');
    assert.strictEqual(passUi.$('toggleLoginPass').getAttribute('aria-label'), '显示密码');
    assert.strictEqual(passUi.$('toggleLoginPass').getAttribute('aria-pressed'), 'false');
    assert.strictEqual(passUi.$('toggleLoginPass').title, '显示密码');
  }

  // Batch 4 T17: empty states distinguish filters and point to real existing actions.
  {
    const cases = [
      {
        state: { folder: 'INBOX', filter: 'all', quickView: '', query: '', total: 0, messages: [] },
        must: ['这个文件夹还没有邮件', '按 R 刷新', '在侧栏切换其他文件夹'], mustNot: ['当前筛选下没有邮件', '暂无数据'],
      },
      {
        state: { folder: 'INBOX', filter: 'starred', quickView: 'starred', query: '', total: 0, messages: [] },
        must: ['当前筛选下没有邮件', '「全部」', '在侧栏切换其他文件夹'], mustNot: ['这个文件夹还没有邮件', '新邮件到达', '暂无数据'],
      },
      {
        state: { folder: 'INBOX', filter: 'all', quickView: '', query: 'missing', total: 0, messages: [] },
        must: ['没有找到匹配的邮件', '在搜索框中按 Esc 清除搜索'], mustNot: ['或按 Esc 清除搜索', '新邮件到达', '暂无数据'],
      },
      {
        state: { folder: 'INBOX', filter: 'unread', quickView: '', query: 'missing', total: 0, messages: [] },
        must: ['没有找到匹配的邮件', '在搜索框中按 Esc 清除搜索', '「全部」'], mustNot: ['新邮件到达', '暂无数据'],
      },
      {
        state: { folder: 'Drafts', filter: 'all', quickView: '', query: '', total: 0, messages: [] },
        must: ['在侧栏点击「写邮件」开始撰写第一封邮件。'], mustNot: ['新邮件到达', '暂无数据'],
      },
    ];
    for (const c of cases) {
      const ui = uiHarness({ state: c.state });
      ui.$('msgList').innerHTML = '';
      ui.sb.renderMessageList();
      const html = ui.$('msgList').innerHTML;
      for (const token of c.must) assert(html.includes(token), `empty list missing ${token}: ${html}`);
      for (const token of c.mustNot) assert(!html.includes(token), `empty list should not include ${token}: ${html}`);
    }

    const queueUi = uiHarness({ state: { mode: 'admin', adminTab: 'queue' } });
    Object.assign(queueUi.sb, { formatDateFull: String, adminRunIsCurrent: () => true, adminErr: (e) => { throw e; } });
    queueUi.sb.api = async () => ({ stats: {}, items: [] });
    vm.runInContext(fn('renderAdminQueue'), queueUi.sb);
    await queueUi.sb.renderAdminQueue({});
    const queueBody = queueUi.$('adminContent').innerHTML.match(/<tbody>([\s\S]*?)<\/tbody>/)[1];
    assert(queueBody.includes('外发队列为空') && queueBody.includes('「返回邮箱」写邮件'));
    assert(!queueBody.includes('暂无数据') && !/\d{4}/.test(queueBody), 'empty queue does not fabricate a delivery time');

    const backupUi = uiHarness();
    vm.runInContext(fn('backupRowsHTML'), backupUi.sb);
    const backupEmpty = backupUi.sb.backupRowsHTML([]);
    assert(backupEmpty.includes('尚无备份') && backupEmpty.includes('「立即创建备份」'));
    assert(!backupEmpty.includes('暂无数据') && !/\d{4}/.test(backupEmpty), 'empty backups do not fabricate a timestamp');
    vm.runInContext(fn('backupEncryptionModeHTML'), backupUi.sb);
    const encHtml = backupUi.sb.backupEncryptionModeHTML({ encryption_mode: 'encrypted' });
    assert(encHtml.includes('新备份模式：已加密') && encHtml.includes('已配置备份加密密钥'));
    const blockedHtml = backupUi.sb.backupEncryptionModeHTML({ encryption_mode: 'blocked' });
    assert(blockedHtml.includes('BACKUP_ENCRYPTION_KEY') && blockedHtml.includes('离线保存') && blockedHtml.includes('禁止创建'));
    const plainHtml = backupUi.sb.backupEncryptionModeHTML({ encryption_mode: 'plaintext' });
    assert(plainHtml.includes('明文') && plainHtml.includes('风险'));
    assert.strictEqual(backupUi.sb.backupEncryptionModeHTML({}), '', 'missing encryption_mode does not misreport mode');
    const withKey = backupUi.sb.backupEncryptionModeHTML({ encryption_mode: 'encrypted', encryption_key: 'secret-passphrase', BACKUP_ENCRYPTION_KEY: 'secret-passphrase' });
    assert(!withKey.includes('secret-passphrase') && !plainHtml.includes('secret-passphrase'), 'encryption UI never renders key material');
    Object.assign(backupUi.sb, { formatBytes: String, formatDateFull: String });
    const rowsHtml = backupUi.sb.backupRowsHTML([
      { name: 'enc.zip', encrypted: true }, { name: 'plain.zip', encrypted: false }, { name: 'legacy.zip' },
    ]);
    assert(rowsHtml.includes('>已加密</span>') && rowsHtml.includes('>明文</span>') && rowsHtml.includes('>未知</span>'));
    assert(rowsHtml.includes('/api/admin/backups/enc.zip/download') && rowsHtml.includes('data-restore-bk="legacy.zip"') && rowsHtml.includes('data-verify-bk="plain.zip"'),
      'legacy restore, download, and verify actions remain available');

    assert(fn('renderAdminDomains').includes('尚无域名。在上方输入域名并点击「添加域名」。'),
      'empty domain list points to the existing add-domain form');
  }

  // Batch 5 T18/T21/T22: restrained motion tokens, numeric tweens, and motion-safe pane/list transitions.
  {
    const motionCss = fs.readFileSync(path.join(__dirname, '..', 'static', 'style.css'), 'utf8');
    for (const token of [
      '--motion-fast: 120ms;', '--motion-base: 180ms;', '--motion-slow: 240ms;',
      '--ease-out: cubic-bezier(0.22, 1, 0.36, 1);', '--ease-in-out: cubic-bezier(0.65, 0, 0.35, 1);', '--ease-linear: linear;',
    ]) assert(motionCss.includes(token), `missing motion token ${token}`);
    assert.strictEqual((motionCss.match(/cubic-bezier\(/g) || []).length, 2, 'easing curves live only in the shared tokens');
    const timingDecls = motionCss.match(/\b(?:transition|animation)(?:-[a-z]+)?\s*:[^;{}]+/g) || [];
    for (const decl of timingDecls) {
      if (/\bnone\b|0\.01ms|0s !important/.test(decl)) continue;
      assert(!/\d+(?:\.\d+)?m?s\b/.test(decl), `raw motion duration in ${decl}`);
      const withoutVars = decl.replace(/var\(--[a-z-]+\)/g, '');
      assert(!/cubic-bezier|\blinear\b|\bease(?:-in|-out|-in-out)?\b/.test(withoutVars), `raw motion curve in ${decl}`);
      assert(/var\(--motion-(?:fast|base|slow)\)/.test(decl), `motion declaration must use one of the three interactive duration tokens: ${decl}`);
    }
    assert(motionCss.includes('animation: spin calc(var(--motion-slow) * 5) var(--ease-linear) infinite'), 'spinner derives its loop period from the slow token with shared linear easing');
    assert(motionCss.includes('animation: loadingSweep calc(var(--motion-slow) * 5) var(--ease-linear) infinite'), 'loading sweep derives its loop period from the slow token with shared linear easing');
    assert(motionCss.includes('animation: pulse calc(var(--motion-slow) * 5) var(--ease-in-out) infinite'), 'skeleton pulse derives its loop period and stays gentle');
    assert(!motionCss.includes('--motion-loop') && !/\b1200ms\b/.test(motionCss), 'loading loop period is derived instead of hardcoded');
    assert(/@media \(prefers-reduced-motion: reduce\)\s*\{[^}]*animation:\s*none\s*!important[^}]*transition-duration:\s*(?:0\.01ms|\.01ms)\s*!important/.test(motionCss),
      'reduced-motion CSS disables animations and transitions');
    assert(/\.motion-enter\s*\{[^}]*animation:[^}]*var\(--motion-base\)/.test(motionCss), 'pane/view enter uses the base motion token');
    assert(/\.msg-item\.motion-refill\s*\{[^}]*animation:[^}]*var\(--motion-base\)/.test(motionCss), 'list refill uses the base motion token');
    const refillKeyframes = motionCss.match(/@keyframes rowRefill\s*\{[\s\S]*?\n\}/);
    assert(refillKeyframes && /transform:/.test(refillKeyframes[0]) && /opacity:/.test(refillKeyframes[0]) && !/height|top:|margin/.test(refillKeyframes[0]),
      'list refill animates transform/opacity only');
    assert(/\.toast\.is-leaving\s*\{[^}]*opacity:\s*0/.test(motionCss), 'toast fade-out uses a CSS state class');
    assert(/#storageText\s*\{[^}]*font-variant-numeric:\s*tabular-nums/.test(motionCss), 'storage usage text uses tabular numerals');

    const fakeFrames = () => {
      let now = 0, seq = 0;
      const pending = new Map(), canceled = [];
      return {
        requestAnimationFrame(cb) { const id = ++seq; pending.set(id, cb); return id; },
        cancelAnimationFrame(id) { if (pending.delete(id)) canceled.push(id); },
        step(ms, times = 1) {
          for (let i = 0; i < times; i++) {
            now += ms;
            const batch = [...pending.entries()];
            pending.clear();
            for (const [, cb] of batch) cb(now);
          }
        },
        pending() { return pending.size; },
        current() { return now; },
        canceled,
      };
    };
    const bootMotion = (sb, names) => {
      vm.runInContext(
        productionMotionConst() +
        "const numberMotionFrames = new Map(); const motionCleanups = new WeakMap(); let motionTokenSeq = 0;" +
        "let overviewStatsSnapshot = null; let overviewStatsContext = '';" +
        "let storageMotionContext = ''; let storageMotionUsed = null; let storageMotionQuota = null; let storageMotionHasQuota = false;",
        sb
      );
      for (const name of names) vm.runInContext(fn(name), sb);
    };
    const makeMotion = (opts = {}) => {
      const frames = fakeFrames();
      const timers = fakeTimers();
      const sb = {
        console, state: { email: 'me@example.com', account: 'me@example.com' },
        window: { matchMedia: () => ({ matches: !!opts.reduced }) }, $: () => null,
        requestAnimationFrame: frames.requestAnimationFrame,
        cancelAnimationFrame: frames.cancelAnimationFrame,
        performance: { now: () => frames.current() },
        setTimeout: timers.setTimeout, clearTimeout: timers.clearTimeout,
      };
      vm.createContext(sb);
      sb.frames = frames;
      sb.timers = timers;
      sb.setReduced = (on) => { sb.window.matchMedia = () => ({ matches: !!on }); };
      return sb;
    };
    const makeMotionEl = (top = 0) => {
      const classes = new Set(), props = {}, listeners = {};
      const el = {
        offsetWidth: 0, props, listeners, _top: top,
        classList: {
          add(c) { classes.add(c); }, remove(c) { classes.delete(c); }, contains(c) { return classes.has(c); },
        },
        style: {
          setProperty(k, v) { props[k] = v; },
          removeProperty(k) { delete props[k]; },
          has(k) { return Object.prototype.hasOwnProperty.call(props, k); },
        },
        addEventListener(type, fn) { (listeners[type] ||= new Set()).add(fn); },
        removeEventListener(type, fn) { if (listeners[type]) listeners[type].delete(fn); },
        dispatch(type) { for (const fn of [...(listeners[type] || [])]) fn({ type, target: el }); },
        listenerCount() { return Object.values(listeners).reduce((n, set) => n + set.size, 0); },
        getBoundingClientRect() { return { top: this._top }; },
      };
      return el;
    };

    // T21: number tween only runs on real changes, uses 360ms frames, can be interrupted, and cleans up.
    {
      const sb = makeMotion();
      bootMotion(sb, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue']);
      assert.strictEqual(vm.runInContext('MOTION_MS.stat', sb), 360, 'stat numbers use the 360ms motion duration');
      const values = [];
      const push = (v) => values.push(v);
      sb.animateNumberValue('k', 100, push, { from: 0 });
      assert.strictEqual(values[0], 0, 'tween starts from the previous value');
      sb.frames.step(180);
      assert(values.at(-1) > 0 && values.at(-1) < 100, 'tween is mid-flight at 180ms');
      sb.frames.step(180);
      assert.strictEqual(values.at(-1), 100, 'tween lands exactly on the target at 360ms');
      assert.strictEqual(sb.frames.pending(), 0, 'finished tween leaves no scheduled frame');
      assert.strictEqual(vm.runInContext('numberMotionFrames.size', sb), 0, 'finished tween releases its map entry');

      values.length = 0;
      sb.animateNumberValue('k', 100, push, { from: 0 });
      sb.frames.step(180);
      const mid = values.at(-1);
      values.length = 0;
      sb.animateNumberValue('k', 200, push);
      assert.strictEqual(values[0], mid, 'interrupted tween resumes from the currently displayed value');
      assert(sb.frames.canceled.length >= 1, 'interrupted tween cancels its old frame');
      sb.frames.step(180);
      sb.frames.step(180);
      assert.strictEqual(values.at(-1), 200, 'interrupted tween still lands on the latest target');
      assert.strictEqual(sb.frames.pending(), 0);

      values.length = 0;
      sb.animateNumberValue('same', 7, push, { from: 7 });
      assert.deepStrictEqual(values, [7], 'equal value skips tweening');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.setReduced(true);
      values.length = 0;
      sb.animateNumberValue('reduced', 50, push, { from: 0 });
      assert.deepStrictEqual(values, [50], 'reduced motion jumps directly to the final value');
      assert.strictEqual(sb.frames.pending(), 0);
      sb.setReduced(false);

      for (const api of ['requestAnimationFrame', 'cancelAnimationFrame']) {
        const direct = makeMotion();
        bootMotion(direct, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue']);
        direct[api] = undefined;
        const seen = [];
        direct.animateNumberValue('missing', 42, (v) => seen.push(v), { from: 0 });
        assert.deepStrictEqual(seen, [42], `missing ${api} falls back to the final value`);
        assert.strictEqual(direct.frames.pending(), 0);
      }
    }

    // T21: mailbox usage text number and percentage bar tween together only after a real change in the same mailbox context.
    {
      const sb = makeMotion();
      bootMotion(sb, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue', 'resetStorageMotion', 'updateStorageVisual']);
      vm.runInContext(fn('formatBytes'), sb);
      let fillSets = 0, textSets = 0;
      const fill = { style: { _w: '', get width() { return this._w; }, set width(v) { this._w = v; fillSets++; } } };
      const text = { _t: '', get textContent() { return this._t; }, set textContent(v) { this._t = v; textSets++; } };
      sb.$ = (id) => (id === 'storageBarFill' ? fill : id === 'storageText' ? text : null);
      sb.updateStorageVisual(10, 100, 'a|a');
      assert.strictEqual(fill.style.width, '10%');
      assert.strictEqual(text.textContent, '10 B / 100 B');
      assert.strictEqual(sb.frames.pending(), 0, 'first storage usage renders directly');
      const firstFillSets = fillSets, firstTextSets = textSets;
      sb.updateStorageVisual(10, 100, 'a|a');
      assert.strictEqual(fillSets, firstFillSets, 'unchanged percentage does not touch the bar or start a tween');
      assert.strictEqual(textSets, firstTextSets, 'unchanged used value does not touch the number');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.updateStorageVisual(50, 100, 'a|a');
      assert.strictEqual(fill.style.width, '10%', 'changed percentage starts from the old width');
      assert.strictEqual(text.textContent, '10 B / 100 B', 'changed used number starts from the old value');
      assert.strictEqual(sb.frames.pending(), 1);
      sb.frames.step(180);
      const mid = parseFloat(fill.style.width);
      assert(mid > 10 && mid < 50, 'storage percentage animates between values');
      assert.strictEqual(text.textContent, '45 B / 100 B', 'visible used number animates in sync with the bar');
      sb.frames.step(180);
      assert.strictEqual(fill.style.width, '50%', 'storage percentage lands on the exact final width');
      assert.strictEqual(text.textContent, '50 B / 100 B', 'visible used number lands on the formatter output');
      assert.strictEqual(sb.frames.pending(), 0);
      assert.strictEqual(vm.runInContext('numberMotionFrames.size', sb), 0);

      sb.updateStorageVisual(80, 100, 'a|a');
      sb.frames.step(180);
      const rapidMid = parseFloat(fill.style.width), rapidText = text.textContent;
      assert.strictEqual(rapidText, '76 B / 100 B', 'sub-1024 intermediate frames round bytes for formatting');
      sb.updateStorageVisual(20, 100, 'a|a');
      assert.strictEqual(parseFloat(fill.style.width), rapidMid, 'rapid storage updates resume from the displayed width');
      assert.strictEqual(text.textContent, rapidText, 'rapid storage updates resume from the displayed used number');
      assert(sb.frames.canceled.length >= 1, 'rapid storage updates cancel the old frame');
      sb.frames.step(180);
      sb.frames.step(180);
      assert.strictEqual(fill.style.width, '20%');
      assert.strictEqual(text.textContent, '20 B / 100 B');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.updateStorageVisual(80, 100, 'a|a');
      sb.frames.step(180);
      sb.updateStorageVisual(30, 100, 'b|b');
      assert.strictEqual(fill.style.width, '30%', 'switch to another mailbox renders directly with no stale value');
      assert.strictEqual(text.textContent, '30 B / 100 B');
      assert.strictEqual(sb.frames.pending(), 0, 'old mailbox frame is cancelled on switch');

      sb.updateStorageVisual(10, 0, 'c|c');
      assert.strictEqual(fill.style.width, '2%', 'no quota renders the default bar directly');
      assert.strictEqual(text.textContent, '10 B', 'no quota shows only the used formatter output');
      assert.strictEqual(sb.frames.pending(), 0);
      sb.updateStorageVisual(10, 100, 'c|c');
      assert.strictEqual(fill.style.width, '10%', 'quota appearing after no quota renders directly');
      assert.strictEqual(text.textContent, '10 B / 100 B');
      assert.strictEqual(sb.frames.pending(), 0);
      sb.updateStorageVisual(10, 100, 'c|c');
      assert.strictEqual(fill.style.width, '10%', 'repeated boundary keeps final value');

      sb.updateStorageVisual(10, 100, 'g|g');
      sb.updateStorageVisual(20, 200, 'g|g');
      assert.strictEqual(fill.style.width, '10%', 'quota change renders the new real quota directly');
      assert.strictEqual(text.textContent, '20 B / 200 B');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.setReduced(true);
      sb.updateStorageVisual(10, 100, 'd|d');
      sb.updateStorageVisual(60, 100, 'd|d');
      assert.strictEqual(fill.style.width, '60%', 'reduced motion storage updates immediately');
      assert.strictEqual(text.textContent, '60 B / 100 B');
      assert.strictEqual(sb.frames.pending(), 0);
      sb.setReduced(false);

      sb.updateStorageVisual(10, 100, 'e|e');
      sb.requestAnimationFrame = undefined;
      sb.updateStorageVisual(60, 100, 'e|e');
      assert.strictEqual(fill.style.width, '60%', 'missing requestAnimationFrame falls back to the final width');
      assert.strictEqual(text.textContent, '60 B / 100 B');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.requestAnimationFrame = sb.frames.requestAnimationFrame;
      sb.updateStorageVisual(10, 100, 'f|f');
      sb.updateStorageVisual(80, 100, 'f|f');
      sb.frames.step(180);
      sb.resetStorageMotion();
      assert.strictEqual(sb.frames.pending(), 0, 'reset cancels active storage frames');

      const sub = makeMotion();
      bootMotion(sub, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue', 'resetStorageMotion', 'updateStorageVisual']);
      vm.runInContext(fn('formatBytes'), sub);
      const subFill = { style: { width: '' } };
      const subText = { textContent: '' };
      sub.$ = (id) => (id === 'storageBarFill' ? subFill : id === 'storageText' ? subText : null);
      sub.updateStorageVisual(100, 1000, 'sub|sub');
      assert.strictEqual(subText.textContent, '100 B / 1000 B');
      sub.updateStorageVisual(347, 1000, 'sub|sub');
      sub.frames.step(180);
      assert.strictEqual(subText.textContent, '316 B / 1000 B', 'fractional under-1KiB interpolation rounds only the text input');
      assert(Math.abs(parseFloat(subFill.style.width) - 31.6125) < 1e-9, 'progress bar keeps the unrounded interpolated percentage');
      sub.frames.step(180);
      assert.strictEqual(subText.textContent, '347 B / 1000 B', 'final used bytes stay exact');
      assert(Math.abs(parseFloat(subFill.style.width) - 34.7) < 1e-9, 'final progress percentage stays exact');
      assert.strictEqual(sub.frames.pending(), 0);
    }

    // T21: overview KPIs animate only changed values, isolate accounts/tabs, and never touch list badges.
    {
      const sb = makeMotion();
      bootMotion(sb, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue', 'resetOverviewStatMotion', 'applyOverviewStatMotion']);
      const els = { users: { textContent: '0' }, domains: { textContent: '0' }, messages: { textContent: '0' }, queue_pending: { textContent: '0' } };
      const content = { querySelector(sel) { const m = sel.match(/data-stat="([^"]+)"/); return m ? (els[m[1]] || null) : null; } };
      const stats = (users, domains = 1, messages = 7, queue_pending = 0) => ({ users, domains, messages, queue_pending });
      Object.assign(els, { users: { textContent: '2' }, domains: { textContent: '1' }, messages: { textContent: '7' }, queue_pending: { textContent: '0' } });
      sb.applyOverviewStatMotion(content, stats(2));
      assert.strictEqual(sb.frames.pending(), 0, 'first overview render shows final values without animation');

      Object.assign(els, { users: { textContent: '5' }, domains: { textContent: '1' }, messages: { textContent: '7' }, queue_pending: { textContent: '0' } });
      sb.applyOverviewStatMotion(content, stats(5));
      assert.strictEqual(sb.frames.pending(), 1, 'only the changed KPI starts a tween');
      assert.strictEqual(els.users.textContent, '2', 'changed KPI starts from its previous value');
      assert.strictEqual(els.domains.textContent, '1', 'unchanged KPIs are untouched');
      sb.frames.step(60);
      assert(Number(els.users.textContent) > 2 && Number(els.users.textContent) < 5);
      sb.frames.step(300);
      assert.strictEqual(els.users.textContent, '5');
      assert.strictEqual(sb.frames.pending(), 0);
      assert.strictEqual(vm.runInContext('numberMotionFrames.size', sb), 0);

      els.users.textContent = '5';
      sb.applyOverviewStatMotion(content, stats(5));
      assert.strictEqual(sb.frames.pending(), 0, 'refresh with unchanged KPI values does not re-animate');

      els.users.textContent = '10';
      sb.applyOverviewStatMotion(content, stats(10));
      sb.frames.step(180);
      const mid = Number(els.users.textContent);
      els.users.textContent = '20';
      sb.applyOverviewStatMotion(content, stats(20));
      assert.strictEqual(Number(els.users.textContent), mid, 'rapid overview refresh interrupts from current value');
      assert(sb.frames.canceled.length >= 1);
      sb.frames.step(180);
      sb.frames.step(180);
      assert.strictEqual(els.users.textContent, '20');
      assert.strictEqual(sb.frames.pending(), 0);

      els.users.textContent = '8';
      sb.state.email = 'other@example.com';
      sb.applyOverviewStatMotion(content, stats(8));
      assert.strictEqual(els.users.textContent, '8', 'account switch renders directly without carrying old KPI motion');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.state.email = 'me@example.com';
      sb.state.account = 'boss@example.com';
      els.users.textContent = '9';
      sb.applyOverviewStatMotion(content, stats(9));
      assert.strictEqual(els.users.textContent, '9', 'managed mailbox switch renders directly');
      assert.strictEqual(sb.frames.pending(), 0);

      sb.setReduced(true);
      els.users.textContent = '12';
      sb.applyOverviewStatMotion(content, stats(12));
      assert.strictEqual(els.users.textContent, '12', 'reduced motion jumps to the final KPI');
      assert.strictEqual(sb.frames.pending(), 0);
      sb.setReduced(false);

      els.users.textContent = '30';
      sb.applyOverviewStatMotion(content, stats(30));
      sb.frames.step(100);
      assert(Number(els.users.textContent) > 12 && Number(els.users.textContent) < 30, 'leaving overview starts from a mid-flight value');
      sb.resetOverviewStatMotion();
      assert.strictEqual(sb.frames.pending(), 0, 'leaving overview cancels active KPI frames');
      assert.strictEqual(els.users.textContent, '30', 'leaving overview lands on the real final KPI');

      sb.state.email = 'node@example.com';
      sb.state.account = 'node@example.com';
      els.users.textContent = '1';
      sb.applyOverviewStatMotion(content, stats(1));
      els.users.textContent = '5';
      sb.applyOverviewStatMotion(content, stats(5));
      assert.strictEqual(sb.frames.pending(), 1);
      sb.applyOverviewStatMotion({ querySelector: () => null }, stats(9));
      assert.strictEqual(sb.frames.pending(), 0, 'missing KPI nodes cancel old frames');
      assert.strictEqual(vm.runInContext('numberMotionFrames.size', sb), 0);

      const direct = makeMotion();
      bootMotion(direct, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue', 'resetOverviewStatMotion', 'applyOverviewStatMotion']);
      direct.requestAnimationFrame = undefined;
      const el = { textContent: '1' };
      const content2 = { querySelector: (sel) => (String(sel).includes('data-stat="users"') ? el : null) };
      direct.applyOverviewStatMotion(content2, stats(1));
      el.textContent = '4';
      direct.applyOverviewStatMotion(content2, stats(4));
      assert.strictEqual(el.textContent, '4', 'missing animation API shows the final KPI directly');
      assert.strictEqual(direct.frames.pending(), 0);
      assert(fn('renderAdminOverview').includes('data-stat="users"') && fn('renderAdminOverview').includes('applyOverviewStatMotion('),
        'overview markup and render path wire KPI motion');
      assert(!fn('renderFolderNav').includes('animateNumberValue') && !fn('renderAdminQueue').includes('animateNumberValue'),
        'mailbox badges and queue table numbers are not animated');
    }

    // T21: overview failures clean current KPI frames and land old DOM on the true target; stale failures cannot reset newer motion.
    {
      const sb = makeMotion();
      bootMotion(sb, ['prefersReducedMotion', 'stopNumberMotion', 'animateNumberValue', 'resetOverviewStatMotion', 'applyOverviewStatMotion', 'adminErr']);
      for (const name of ['adminErr', 'renderAdminOverview']) vm.runInContext(fn(name), sb);
      let currentCtx = null, html = '';
      const statEls = {};
      const content = {
        classList: { add() {}, remove() {} }, setAttribute() {}, removeAttribute() {},
        querySelector(sel) { const m = String(sel).match(/data-stat="([^"]+)"/); return m ? (statEls[m[1]] || null) : null; },
      };
      Object.defineProperty(content, 'innerHTML', {
        get() { return html; },
        set(v) {
          html = v;
          for (const key of Object.keys(statEls)) delete statEls[key];
          const re = /<div class="stat-card" data-stat="([^"]+)"[\s\S]*?<div class="stat-value">([^<]*)<\/div>/g;
          let m;
          while ((m = re.exec(v))) statEls[m[1]] = { textContent: m[2] };
        },
      });
      sb.$ = (id) => (id === 'adminContent' ? content : { onclick: null });
      sb.location = { origin: 'https://mail.example' };
      sb.esc = (v) => String(v);
      sb.state.email = 'me@example.com';
      sb.state.account = 'me@example.com';
      sb.adminRunIsCurrent = (ctx) => ctx === currentCtx;
      sb.waitForPendingBackupSettingsSave = async () => {};
      sb.backupSettingsEditorHTML = () => '';
      sb.bindBackupSettingsEditor = () => {};
      const statReqs = [];
      sb.api = (path) => {
        if (path === '/api/admin/stats') return new Promise((resolve, reject) => statReqs.push({ resolve, reject }));
        if (path === '/api/admin/backup-settings') return Promise.resolve({ interval_seconds: 3600, keep: 5 });
        return Promise.resolve({});
      };
      const stats = (users) => ({ users, domains: 1, messages: 7, queue_pending: 0, queue_failed: 0, hostname: 'h', tls_enabled: false, dkim_enabled: false, relay_host: '' });
      const ctx0 = { tab: 'overview', seq: 0 };
      currentCtx = ctx0;
      const p0 = sb.renderAdminOverview(ctx0);
      await flushMicrotasks();
      statReqs[0].resolve(stats(2));
      await p0;
      assert.strictEqual(statEls.users.textContent, '2');
      const oldCtx = { tab: 'overview', seq: 1 }, newCtx = { tab: 'overview', seq: 2 };
      currentCtx = newCtx;
      const pOld = sb.renderAdminOverview(oldCtx);
      const pNew = sb.renderAdminOverview(newCtx);
      await flushMicrotasks();
      statReqs[2].resolve(stats(5));
      await pNew;
      assert.strictEqual(sb.frames.pending(), 1, 'new overview refresh starts KPI animation');
      assert.strictEqual(statEls.users.textContent, '2');
      sb.frames.step(60);
      const midText = statEls.users.textContent;
      assert(Number(midText) > 2 && Number(midText) < 5);
      statReqs[1].reject(new Error('stale failure'));
      await pOld;
      assert.strictEqual(sb.frames.pending(), 1, 'stale failed request does not cancel the newer KPI animation');
      assert.strictEqual(statEls.users.textContent, midText, 'stale failure does not reset newer KPI display');
      assert(!html.includes('加载失败'));

      const failCtx = { tab: 'overview', seq: 3 };
      currentCtx = failCtx;
      const pFail = sb.renderAdminOverview(failCtx);
      await flushMicrotasks();
      const oldEl = statEls.users;
      statReqs[3].reject(new Error('refresh failed'));
      await pFail;
      assert.strictEqual(sb.frames.pending(), 0, 'current overview failure cancels KPI frames');
      assert.strictEqual(vm.runInContext('numberMotionFrames.size', sb), 0, 'current overview failure clears KPI frame entries');
      assert.strictEqual(oldEl.textContent, '5', 'current overview failure lands old DOM on the true final KPI');
      assert(html.includes('加载失败'));
    }

    // T22: list refill is transform/opacity only, skipped for unchanged rows and reduced motion.
    {
      const sb = makeMotion();
      bootMotion(sb, ['prefersReducedMotion', 'captureRowTops', 'applyRowRefill', 'cancelMotionClass', 'releaseMotionCleanup', 'beginMotionCleanup']);
      const makeRow = (id, top) => {
        const classes = new Set(), props = {};
        return {
          dataset: { id: String(id) }, _top: top, props,
          classList: { add(c) { classes.add(c); }, remove(c) { classes.delete(c); }, contains(c) { return classes.has(c); } },
          style: { setProperty(k, v) { props[k] = v; }, removeProperty(k) { delete props[k]; } },
          getBoundingClientRect() { return { top: this._top }; },
        };
      };
      const makeList = (rows) => ({ rows, querySelectorAll(sel) { return sel === '.msg-item' ? rows : []; } });
      const before = makeList([makeRow(1, 0), makeRow(2, 60), makeRow(3, 120)]);
      const tops = sb.captureRowTops(before);
      assert.deepStrictEqual(Array.from(tops, (entry) => [String(entry[0]), Number(entry[1])]), [['1', 0], ['2', 60], ['3', 120]]);
      const after = makeList([makeRow(1, 0), makeRow(3, 60)]);
      sb.applyRowRefill(after, tops);
      assert(!after.rows[0].classList.contains('motion-refill'), 'unchanged first row does not animate');
      assert(after.rows[1].classList.contains('motion-refill'), 'row filling the deleted gap animates');
      assert.strictEqual(after.rows[1].props['--refill-y'], '60.0px', 'row starts from its previous visual position');

      const toppedUp = makeList([makeRow(1, 0), makeRow(3, 60), makeRow(4, 120)]);
      sb.applyRowRefill(toppedUp, tops);
      assert.strictEqual(toppedUp.rows[2].props['--refill-y'], '0.0px', 'newly fetched row fades in from its target position');
      assert(toppedUp.rows[2].classList.contains('motion-refill'));

      sb.setReduced(true);
      const reducedRows = makeList([makeRow(3, 60)]);
      sb.applyRowRefill(reducedRows, tops);
      assert(!reducedRows.rows[0].classList.contains('motion-refill'), 'reduced motion skips list refill animation');
      assert.strictEqual(reducedRows.rows[0].props['--refill-y'], undefined);
    }

    // T22 cleanup: completion, cancel, replay, and reduced motion leave no classes, inline offsets, timers, or stale callbacks.
    {
      const sb = makeMotion();
      bootMotion(sb, ['prefersReducedMotion', 'replayMotionClass', 'cancelMotionClass', 'releaseMotionCleanup', 'beginMotionCleanup', 'applyRowRefill']);
      const el = makeMotionEl();
      sb.replayMotionClass(el, 'motion-enter');
      assert(el.classList.contains('motion-enter') && el.listenerCount() === 2 && sb.timers.pending() === 1, 'enter starts one cleanup listener pair and timer');
      const oldEnter = [...(el.listeners.animationend || [])][0];
      sb.replayMotionClass(el, 'motion-enter');
      assert(el.classList.contains('motion-enter') && el.listenerCount() === 2 && sb.timers.pending() === 1, 'replay replaces previous listener and timer');
      oldEnter({ type: 'animationend', target: el });
      assert(el.classList.contains('motion-enter'), 'old animation callback cannot clear a replayed animation');
      el.dispatch('animationend');
      assert(!el.classList.contains('motion-enter') && el.listenerCount() === 0 && sb.timers.pending() === 0, 'animationend removes class, listeners, and timer');
      sb.replayMotionClass(el, 'motion-enter');
      const cancelled = [...(el.listeners.animationend || [])][0];
      sb.cancelMotionClass(el, 'motion-enter');
      assert(!el.classList.contains('motion-enter') && el.listenerCount() === 0 && sb.timers.pending() === 0, 'early hide/cancel clears enter state');
      sb.replayMotionClass(el, 'motion-enter');
      cancelled({ type: 'animationend', target: el });
      assert(el.classList.contains('motion-enter'), 'cancelled callback cannot clear the next animation');
      el.dispatch('animationcancel');
      assert(!el.classList.contains('motion-enter') && el.listenerCount() === 0 && sb.timers.pending() === 0, 'animationcancel cleans up');
      sb.setReduced(true);
      sb.replayMotionClass(el, 'motion-enter');
      assert(!el.classList.contains('motion-enter') && el.listenerCount() === 0, 'reduced motion cleans old state and starts no animation');
      sb.setReduced(false);

      const row = makeMotionEl(0);
      row.dataset = { id: '1' };
      const list = (rows) => ({ querySelectorAll: (sel) => (sel === '.msg-item' ? rows : []) });
      const tops = new Map([['1', 120]]);
      sb.applyRowRefill(list([row]), tops);
      assert(row.classList.contains('motion-refill') && row.props['--refill-y'] === '120.0px' && row.listenerCount() === 2 && sb.timers.pending() === 1);
      const oldRowEnd = [...(row.listeners.animationend || [])][0];
      sb.applyRowRefill(list([row]), new Map([['1', 80]]));
      assert(row.props['--refill-y'] === '80.0px' && row.listenerCount() === 2 && sb.timers.pending() === 1, 'repeated refill replaces cleanup without accumulating');
      oldRowEnd({ type: 'animationend', target: row });
      assert(row.classList.contains('motion-refill') && row.props['--refill-y'] === '80.0px', 'old row callback cannot clear new offset');
      row.dispatch('animationend');
      assert(!row.classList.contains('motion-refill') && row.props['--refill-y'] === undefined && row.listenerCount() === 0 && sb.timers.pending() === 0, 'row animationend removes class, inline offset, listener, timer');
      sb.applyRowRefill(list([row]), new Map([['1', 30]]));
      sb.cancelMotionClass(row, 'motion-refill');
      assert(!row.classList.contains('motion-refill') && row.props['--refill-y'] === undefined && row.listenerCount() === 0 && sb.timers.pending() === 0, 'row cancel clears inline offset');
      sb.applyRowRefill(list([row]), new Map([['1', 10]]));
      assert(row.props['--refill-y'] === '10.0px');
      sb.timers.advance(179);
      assert(row.classList.contains('motion-refill'), 'row refill stays until its 180ms duration');
      sb.timers.advance(1);
      assert(!row.classList.contains('motion-refill') && row.props['--refill-y'] === undefined && row.listenerCount() === 0, 'row timeout fallback cleans hidden or detached rows');
      sb.applyRowRefill(list([row]), new Map([['1', 40]]));
      sb.setReduced(true);
      sb.applyRowRefill(list([row]), new Map([['1', 20]]));
      assert(!row.classList.contains('motion-refill') && row.props['--refill-y'] === undefined && row.listenerCount() === 0 && sb.timers.pending() === 0, 'reduced motion immediately clears refill residue');
      sb.setReduced(false);
    }

    // T22 + T18: pane/view transitions replay without queuing; reduce and API fallbacks still switch state.
    {
      const loadPane = (ui) => {
        Object.assign(ui.sb, {
          formatDateFull: String, analyzeEmailHTML: () => ({ text: '', hasRemote: false, hasVisible: false }),
          plainTextToEmailHTML: (s) => s, renderBodyView() {}, renderAttachments() {}, updateStarBtn() {},
          renderAuthBadges() {}, initialsFromEmail: () => 'A', avatarColor: () => '#000',
          loadFolders: () => Promise.resolve(), openDraft: () => {}, loadAdminTab() {},
        });
        for (const name of ['openMessage', 'closeCurrentDetail', 'openAdminMode']) {
          vm.runInContext(fn(name), ui.sb);
        }
      };
      const ui = uiHarness({ state: { email: 'me@example.com', account: 'me@example.com', messages: [{ id: 1 }, { id: 2 }] } });
      loadPane(ui);
      ui.$('msgDetail').classList.add('hidden');
      const seenIds = [];
      ui.sb.api = async (path) => {
        const id = Number(String(path).split('/').pop());
        seenIds.push(id);
        return { id, subject: 'S' + id, from: 'a@example.com', date: '', body: 'body', folder: 'INBOX', flags: [] };
      };
      const first = ui.sb.openMessage(1);
      assert(!ui.$('msgDetail').classList.contains('hidden'), 'opening detail updates DOM immediately');
      assert(ui.$('msgDetail').classList.contains('motion-enter'), 'opening the reading pane replays the enter transition');
      await first;
      ui.$('msgDetail').classList.remove('motion-enter');
      await ui.sb.openMessage(2);
      assert(!ui.$('msgDetail').classList.contains('motion-enter'), 'J/K message switching does not replay the pane transition');
      assert.deepStrictEqual(seenIds, [1, 2], 'rapid sequential opens still resolve each requested message');
      ui.sb.closeCurrentDetail();
      assert(ui.$('msgDetail').classList.contains('hidden') && !ui.$('emptyRead').classList.contains('hidden'));
      assert(!ui.$('msgDetail').classList.contains('motion-enter'), 'closing detail clears its enter class');
      assert(ui.$('emptyRead').classList.contains('motion-enter'), 'closing detail fades the empty reading state back in');

      ui.$('adminView').classList.remove('hidden');
      ui.$('mailView').classList.add('hidden');
      ui.sb.state.mode = 'admin';
      ui.sb.showMailMode();
      assert(ui.$('mailView').classList.contains('motion-enter'), 'switching from admin back to mail fades the mail view in');
      ui.$('mailView').classList.remove('motion-enter');
      ui.sb.state.mode = 'mail';
      ui.sb.openAdminMode();
      assert(ui.$('adminView').classList.contains('motion-enter'), 'switching to admin fades the admin view in');

      const reduced = uiHarness({ state: { email: 'me@example.com', messages: [{ id: 1 }] } });
      reduced.sb.window.matchMedia = () => ({ matches: true });
      loadPane(reduced);
      reduced.$('msgDetail').classList.add('hidden');
      reduced.sb.api = async () => ({ id: 1, subject: 'S', from: 'a', date: '', body: 'b', folder: 'INBOX', flags: [] });
      await reduced.sb.openMessage(1);
      assert(!reduced.$('msgDetail').classList.contains('hidden') && !reduced.$('msgDetail').classList.contains('motion-enter'),
        'reduced motion opens the reading pane immediately without a transition');
      reduced.sb.closeCurrentDetail();
      assert(reduced.$('emptyRead').classList.contains('motion-enter') === false, 'reduced motion close shows the empty state directly');
      reduced.$('mailView').classList.add('hidden');
      reduced.sb.state.mode = 'mail';
      reduced.sb.openAdminMode();
      assert(!reduced.$('adminView').classList.contains('motion-enter'), 'reduced motion switches panels without animating');
      assert(!reduced.$('adminView').classList.contains('hidden'));

      const rapid = uiHarness({ state: { email: 'me@example.com', messages: [{ id: 1 }, { id: 2 }, { id: 3 }] } });
      loadPane(rapid);
      const timers = fakeTimers();
      rapid.sb.setTimeout = timers.setTimeout;
      rapid.sb.clearTimeout = timers.clearTimeout;
      rapid.$('msgDetail').classList.add('hidden');
      const pending = {};
      rapid.sb.api = (path) => new Promise((resolve) => { pending[String(path)] = resolve; });
      const msg = (id, subject) => ({ id, subject, from: 'a@example.com', date: '', body: subject, folder: 'INBOX', flags: ['\\Seen'] });
      const p1 = rapid.sb.openMessage(1);
      const p2 = rapid.sb.openMessage(2);
      assert(!rapid.$('msgDetail').classList.contains('hidden') && rapid.$('msgDetail').classList.contains('motion-enter'));
      assert.strictEqual(timers.pending(), 1, 'rapid sequential opens keep one pane animation timer');
      pending['/api/messages/2'](msg(2, 'Second'));
      await flushMicrotasks();
      assert.strictEqual(rapid.$('dSubject').textContent, 'Second');
      pending['/api/messages/1'](msg(1, 'First'));
      await p1;
      await flushMicrotasks();
      assert.strictEqual(rapid.$('dSubject').textContent, 'Second', 'late first response cannot overwrite the newest open');
      timers.advance(180);
      assert(!rapid.$('msgDetail').classList.contains('motion-enter'), 'rapid open animation cleans up at 180ms');
      assert.strictEqual(timers.pending(), 0);

      rapid.sb.closeCurrentDetail();
      assert(rapid.$('emptyRead').classList.contains('motion-enter') && timers.pending() === 1, 'close starts empty-state fade');
      const p3 = rapid.sb.openMessage(3);
      assert(!rapid.$('emptyRead').classList.contains('motion-enter'), 're-show cancels the still-running empty-state fade');
      assert(rapid.$('msgDetail').classList.contains('motion-enter') && timers.pending() === 1, 're-show leaves only the detail animation timer');
      rapid.sb.closeCurrentDetail();
      assert(!rapid.$('msgDetail').classList.contains('motion-enter'), 'early close cancels the detail animation');
      assert(rapid.$('emptyRead').classList.contains('motion-enter') && timers.pending() === 1);
      pending['/api/messages/3'](msg(3, 'Third'));
      await p3;
      assert(rapid.$('msgDetail').classList.contains('hidden'), 'late response after close keeps the pane closed');
      timers.advance(180);
      assert(!rapid.$('emptyRead').classList.contains('motion-enter'), 'empty-state fade cleans up after its 180ms duration');
      assert.strictEqual(timers.pending(), 0);
    }

    // T22: only delete/move loads request refill motion; refresh and search renders do not animate rows.
    {
      const ui = uiHarness({ state: { email: 'me@example.com', messages: [], selectedIds: new Set() } });
      const loadCalls = [];
      ui.sb.loadMessages = (...args) => { loadCalls.push(args); return Promise.resolve(); };
      ui.sb.api = async () => ({ ok: true });
      for (const name of ['deleteCurrentMessage', 'moveMessageWithPrompt', 'batchAction', 'stepMessage']) vm.runInContext(fn(name), ui.sb);
      const lastLoad = () => loadCalls.at(-1);
      await ui.sb.deleteCurrentMessage(false, { id: 5, folder: 'INBOX' });
      assert.strictEqual(lastLoad()[0], true);
      assert.strictEqual(lastLoad()[1] && lastLoad()[1].refill, true, 'deleting a message requests list refill motion');
      ui.sb.pickFolderDialog = (title, onPick) => onPick('Trash');
      ui.sb.moveMessageWithPrompt(6, false);
      await flushMicrotasks();
      assert.strictEqual(lastLoad()[1] && lastLoad()[1].refill, true, 'moving a message requests list refill motion');
      ui.sb.state.selectedIds = new Set([7]);
      await ui.sb.batchAction('delete');
      assert.strictEqual(lastLoad()[1] && lastLoad()[1].refill, true, 'batch delete requests list refill motion');
      ui.sb.state.selectedIds = new Set([8]);
      await ui.sb.batchAction('read');
      assert.strictEqual(lastLoad()[1], undefined, 'flag-only batch action does not request row refill motion');

      const renderArgs = [];
      ui.sb.renderMessageList = (opts) => renderArgs.push(opts || {});
      ui.sb.api = async (path) => (path.startsWith('/api/messages?') ? { total: 1, messages: [{ id: 1, subject: 's', from: 'a', flags: [], date: '' }], stats: {} } : {});
      await ui.loadMessages(true);
      await ui.loadMessages(true, { refill: true });
      assert.strictEqual(renderArgs[0].refill, undefined, 'normal refresh does not flag row refill');
      assert.strictEqual(renderArgs[1].refill, true, 'explicit refill load passes the flag to rendering');
      assert(fn('renderMessageList').includes('captureRowTops(') && fn('renderMessageList').includes('applyRowRefill('),
        'message list render applies refill motion only in the flagged branch');
    }

    // T18: toast destroy timing matches the shared fade duration and skips it under reduced motion.
    {
      const ui = uiHarness();
      const timers = fakeTimers();
      ui.sb.setTimeout = timers.setTimeout;
      ui.sb.clearTimeout = timers.clearTimeout;
      vm.runInContext(fn('toast'), ui.sb);
      const made = [], removed = [];
      ui.sb.document.createElement = () => {
        const classes = new Set();
        const el = {
          className: '', innerHTML: '', style: {},
          classList: { add(c) { classes.add(c); }, remove(c) { classes.delete(c); }, contains(c) { return classes.has(c); } },
          remove() { removed.push(el); },
        };
        made.push(el);
        return el;
      };
      const container = ui.$('toastContainer');
      container.appendChild = () => {};
      ui.sb.toast('saved');
      timers.advance(3399);
      assert.strictEqual(made[0].classList.contains('is-leaving'), false);
      timers.advance(1);
      assert(made[0].classList.contains('is-leaving'), 'toast starts fading at its readable duration');
      assert.strictEqual(removed.length, 0, 'toast stays mounted for the fade-out');
      timers.advance(179);
      assert.strictEqual(removed.length, 0, 'toast is not removed before the 180ms fade completes');
      timers.advance(1);
      assert.strictEqual(removed.length, 1, 'toast is removed after the 180ms fade');

      ui.sb.window.matchMedia = () => ({ matches: true });
      ui.sb.toast('instant');
      timers.advance(3400);
      assert.strictEqual(removed.length, 2, 'reduced motion removes a toast as soon as its readable duration ends');
      assert.strictEqual(made[1].classList.contains('is-leaving'), false, 'reduced motion skips the fade class');

      const copyUi = helperHarness();
      copyUi.sb.navigator.clipboard = { writeText: async () => {} };
      const btn = fakeButton('copy-t', '复制');
      btn.onclick = () => copyUi.sb.copyTextWithFeedback(btn, 'value', '内容');
      await btn.onclick();
      copyUi.timers.advance(1499);
      assert.strictEqual(btn.textContent, '✓ 已复制', 'copy feedback remains a readable 1500ms state');
      copyUi.timers.advance(1);
      assert.strictEqual(btn.textContent, '复制');
    }
  }

  console.log('Webmail source regression tests passed');
})().catch((err) => { console.error(err); process.exit(1); });
