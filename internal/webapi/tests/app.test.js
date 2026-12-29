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

  console.log('Webmail source regression tests passed');
})().catch((err) => { console.error(err); process.exit(1); });
