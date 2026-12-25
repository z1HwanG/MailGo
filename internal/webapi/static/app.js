let state = { email: '', isAdmin: false, folder: 'INBOX', selectedId: null };

async function api(path, opts = {}) {
  const isForm = typeof FormData !== 'undefined' && opts.body instanceof FormData;
  const headers = isForm
    ? { ...(opts.headers || {}) }
    : { 'Content-Type': 'application/json', ...(opts.headers || {}) };
  const res = await fetch(path, { ...opts, headers });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '请求失败');
  return data;
}

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

function showApp() {
  $('loginView').classList.add('hidden');
  $('appView').classList.remove('hidden');
  $('currentUser').textContent = state.email;
  $('adminNavWrap').classList.toggle('hidden', !state.isAdmin);
  loadMessages();
}

async function doLogin() {
  $('loginErr').textContent = '';
  try {
    const me = await api('/api/login', {
      method: 'POST',
      body: JSON.stringify({ email: $('loginEmail').value, password: $('loginPass').value }),
    });
    Object.assign(state, { email: me.email, isAdmin: me.is_admin, folder: 'INBOX' });
    showApp();
  } catch (e) {
    $('loginErr').textContent = e.message;
  }
}

function folderLabel(f) {
  return ({ INBOX: '收件箱', Sent: '已发送', Drafts: '草稿箱', Trash: '已删除' })[f] || f;
}

async function loadMessages() {
  $('mailView').classList.remove('hidden');
  $('adminView').classList.add('hidden');
  $('folderTitle').textContent = folderLabel(state.folder);
  try {
    const data = await api('/api/messages?folder=' + encodeURIComponent(state.folder));
    const folders = new Set(['INBOX', 'Sent', 'Drafts', 'Trash', ...(data.folders || [])]);
    $('folderNav').innerHTML = [...folders].map(f =>
      `<button class="nav-btn ${f === state.folder ? 'active' : ''}" data-folder="${esc(f)}">${esc(folderLabel(f))}</button>`
    ).join('');
    document.querySelectorAll('[data-folder]').forEach(b => {
      b.onclick = () => { state.folder = b.dataset.folder; loadMessages(); };
    });
    const list = (data.messages || []).reverse();
    $('msgList').innerHTML = list.length ? list.map(m => `
      <div class="msg-item ${m.id === state.selectedId ? 'active' : ''}" data-id="${m.id}">
        <div class="subj ${(m.flags || []).includes('\\Seen') ? '' : 'unread'}">${esc(m.subject)}</div>
        <div class="meta"><span>${esc(m.from || '')}</span><span>${(m.size / 1024).toFixed(1)}K</span></div>
      </div>`).join('') : '<div class="empty">暂无邮件</div>';
    document.querySelectorAll('.msg-item').forEach(el => {
      el.onclick = () => openMessage(el.dataset.id);
    });
  } catch (e) {
    $('msgList').innerHTML = `<div class="error" style="padding:16px">${esc(e.message)}</div>`;
  }
}

async function openMessage(id) {
  state.selectedId = Number(id);
  try {
    const m = await api('/api/messages/' + id);
    $('emptyRead').classList.add('hidden');
    $('msgDetail').classList.remove('hidden');
    $('dSubject').textContent = m.subject || '(无主题)';
    $('dFrom').textContent = '发件人：' + (m.from || '');
    $('dAuth').textContent = m.auth ? '认证结果：' + m.auth : '';
    $('dBody').textContent = m.body || '(无纯文本正文)';
    $('dAttachments').innerHTML = (m.attachments || []).map(a =>
      `<a class="attachment-link" href="/api/messages/${m.id}/attachments/${a.index}">${esc(a.filename)}</a>`
    ).join('');
    loadMessages();
  } catch (e) {
    alert(e.message);
  }
}

async function loadAdmin() {
  $('mailView').classList.add('hidden');
  $('adminView').classList.remove('hidden');
  try {
    const users = await api('/api/admin/users');
    $('userList').innerHTML = (users || []).map(u =>
      `<div class="table-row"><span>${esc(u.email)}</span><span class="muted">${u.is_admin ? '管理员' : '普通用户'}</span></div>`
    ).join('');
    const backups = await api('/api/admin/backups');
    $('backupList').innerHTML = (backups || []).map(b => `
      <div class="table-row">
        <span>${esc(b.name)} <span class="muted small">(${(b.size_bytes / 1024 / 1024).toFixed(2)} MB)</span></span>
        <span class="row" style="margin:0">
          <a href="/api/admin/backups/${encodeURIComponent(b.name)}/download" target="_blank"><button class="ghost small-btn">下载</button></a>
          <button class="danger small-btn" data-restore="${esc(b.name)}">恢复</button>
        </span>
      </div>`).join('') || '<div class="muted small">还没有备份</div>';
    document.querySelectorAll('[data-restore]').forEach(btn => {
      btn.onclick = async () => {
        if (!confirm('确定用备份 ' + btn.dataset.restore + ' 覆盖恢复数据吗？（账号和邮件文件会合并/覆盖，索引将重建）')) return;
        try {
          const r = await api('/api/admin/backups/' + encodeURIComponent(btn.dataset.restore) + '/restore', { method: 'POST' });
          alert(`恢复完成：${r.restored_files} 个文件，扫描了 ${r.restored_users} 个邮箱目录`);
        } catch (e) { alert(e.message); }
      };
    });
  } catch (e) {
    alert(e.message);
  }
}

$('loginBtn').onclick = doLogin;
$('loginPass').addEventListener('keydown', e => { if (e.key === 'Enter') doLogin(); });
$('logoutBtn').onclick = async () => { await api('/api/logout', { method: 'POST' }); location.reload(); };
$('refreshBtn').onclick = loadMessages;
$('adminTabBtn').onclick = loadAdmin;
$('composeBtn').onclick = () => {
  $('composeModal').classList.remove('hidden');
  $('sendMsg').textContent = '';
  $('attachList').innerHTML = '';
};
$('closeCompose').onclick = () => $('composeModal').classList.add('hidden');
$('attachInput').onchange = () => {
  const files = [...$('attachInput').files];
  $('attachList').innerHTML = files.length
    ? '已选择：' + files.map(f => `${esc(f.name)} (${(f.size / 1024).toFixed(1)}K)`).join('、')
    : '';
};
$('deleteMsgBtn').onclick = async () => {
  if (!state.selectedId) return;
  await api('/api/messages/' + state.selectedId, { method: 'DELETE' });
  state.selectedId = null;
  $('msgDetail').classList.add('hidden');
  $('emptyRead').classList.remove('hidden');
  loadMessages();
};
$('sendBtn').onclick = async () => {
  $('sendMsg').textContent = '发送中…';
  try {
    const form = new FormData();
    form.append('to', $('toInput').value);
    form.append('subject', $('subjectInput').value);
    form.append('text', $('bodyInput').value);
    for (const file of $('attachInput').files) {
      form.append('attachments', file, file.name);
    }
    await api('/api/send', { method: 'POST', body: form });
    $('sendMsg').textContent = '已提交投递';
    $('toInput').value = '';
    $('subjectInput').value = '';
    $('bodyInput').value = '';
    $('attachInput').value = '';
    $('attachList').innerHTML = '';
    setTimeout(() => { $('composeModal').classList.add('hidden'); }, 800);
    if (state.folder === 'Sent') loadMessages();
  } catch (e) { $('sendMsg').textContent = e.message; }
};
$('createUserBtn').onclick = async () => {
  try {
    await api('/api/admin/users', { method: 'POST', body: JSON.stringify({ email: $('newUserEmail').value, password: $('newUserPass').value, is_admin: $('newUserAdmin').checked }) });
    $('newUserEmail').value = ''; $('newUserPass').value = '';
    loadAdmin();
  } catch (e) { alert(e.message); }
};
$('createDomainBtn').onclick = async () => {
  try {
    await api('/api/admin/domains', { method: 'POST', body: JSON.stringify({ domain: $('newDomain').value }) });
    $('newDomain').value = '';
  } catch (e) { alert(e.message); }
};
$('createBackupBtn').onclick = async () => {
  try { await api('/api/admin/backups', { method: 'POST' }); loadAdmin(); }
  catch (e) { alert(e.message); }
};

api('/api/me').then(me => {
  Object.assign(state, { email: me.email, isAdmin: me.is_admin });
  showApp();
}).catch(() => {});
