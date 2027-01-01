let csrfToken = '';
let accounts = [];
let proxyOptions = [];
let adminProxies = [];
let bulkProxyAssignmentRows = [];
const bulkSelectedAccountIds = new Set();
let currentRole = null;
let currentUsername = '';
const isAdminPage = window.location.pathname === '/admin';
const hasSigninUi = () => Boolean($('signinView'));
const hasAdminUi = () => Boolean($('adminView'));

const $ = (id) => document.getElementById(id);

function escapeHtml(value) {
  return String(value ?? '').replace(/[&<>'"]/g, (ch) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', "'": '&#39;', '"': '&quot;'
  }[ch]));
}


function formatUtc8(value) {
  if (!value) return '';
  const source = new Date(value);
  if (Number.isNaN(source.getTime())) return String(value);
  const shifted = new Date(source.getTime() + 8 * 60 * 60 * 1000);
  const pad = (n) => String(n).padStart(2, '0');
  return `${shifted.getUTCFullYear()}-${pad(shifted.getUTCMonth() + 1)}-${pad(shifted.getUTCDate())} ${pad(shifted.getUTCHours())}:${pad(shifted.getUTCMinutes())}:${pad(shifted.getUTCSeconds())}`;
}

function toast(message, type = '') {
  const el = $('toast');
  el.textContent = message;
  el.className = `toast ${type}`;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => el.classList.add('hidden'), 4500);
}

async function apiResponseAllowError(path, options = {}) {
  const headers = {'Content-Type': 'application/json', ...(options.headers || {})};
  if (!['GET', 'HEAD', 'OPTIONS'].includes((options.method || 'GET').toUpperCase())) {
    headers['X-CSRF-Token'] = csrfToken;
  }
  const response = await fetch(path, {...options, headers});
  if (response.status === 204) return {data: null, response};
  const text = await response.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  if (response.status === 401) showLogin();
  return {data, response};
}

async function apiResponse(path, options = {}) {
  const {data, response} = await apiResponseAllowError(path, options);
  if (!response.ok) {
    if (response.status === 401) showLogin();
    const detail = data && data.detail ? data.detail : `HTTP ${response.status}`;
    throw new Error(detail);
  }
  return {data, response};
}

async function api(path, options = {}) {
  return (await apiResponse(path, options)).data;
}


let activeRowActionsMenu = null;

function rowActionsPanel(menu) {
  return menu ? menu.querySelector(':scope > .row-actions-items') : null;
}

function positionRowActionsMenu(menu) {
  const summary = menu.querySelector('summary');
  const panel = rowActionsPanel(menu);
  if (!summary || !panel) return;
  panel.style.left = '0px';
  panel.style.top = '0px';
  panel.style.maxHeight = '';
  panel.style.maxWidth = '';

  const margin = 8;
  const gap = 6;
  const viewportWidth = window.innerWidth;
  const viewportHeight = window.innerHeight;
  const anchor = summary.getBoundingClientRect();
  let width = panel.offsetWidth;
  let height = panel.offsetHeight;
  const belowSpace = viewportHeight - anchor.bottom - gap - margin;
  const aboveSpace = anchor.top - gap - margin;
  let openUp = false;

  if (height > belowSpace && aboveSpace > belowSpace) openUp = true;
  const availableSpace = openUp ? aboveSpace : belowSpace;
  if (height > availableSpace) {
    const viewportCap = Math.max(48, viewportHeight - margin * 2);
    const capped = Math.max(48, Math.min(viewportCap, availableSpace));
    panel.style.maxHeight = `${Math.floor(capped)}px`;
    height = Math.min(height, capped);
  }

  width = panel.offsetWidth;
  if (width + margin * 2 > viewportWidth) {
    panel.style.maxWidth = `${Math.max(96, viewportWidth - margin * 2)}px`;
    width = panel.offsetWidth;
  }
  let left = anchor.right - width;
  left = Math.max(margin, Math.min(left, viewportWidth - width - margin));
  let top = openUp ? anchor.top - gap - height : anchor.bottom + gap;
  top = Math.max(margin, Math.min(top, viewportHeight - height - margin));

  panel.style.left = `${Math.round(left)}px`;
  panel.style.top = `${Math.round(top)}px`;
  menu.classList.add('menu-positioned');
}

function closeRowActionsMenu(menu, options = {}) {
  if (!menu) return;
  const summary = menu.querySelector('summary');
  if (menu.open) menu.open = false;
  menu.classList.remove('menu-positioned');
  if (activeRowActionsMenu === menu) activeRowActionsMenu = null;
  if (options.restoreFocus && summary) summary.focus();
}

document.addEventListener('toggle', (event) => {
  const menu = event.target;
  if (!(menu instanceof HTMLDetailsElement) || !menu.classList.contains('row-actions-menu')) return;
  if (menu.open) {
    if (activeRowActionsMenu && activeRowActionsMenu !== menu) closeRowActionsMenu(activeRowActionsMenu);
    activeRowActionsMenu = menu;
    menu.rowActionsFocusGeneration = (menu.rowActionsFocusGeneration || 0) + 1;
    positionRowActionsMenu(menu);
  } else {
    menu.rowActionsFocusGeneration = (menu.rowActionsFocusGeneration || 0) + 1;
    menu.classList.remove('menu-positioned');
    if (activeRowActionsMenu === menu) activeRowActionsMenu = null;
  }
}, true);

document.addEventListener('click', (event) => {
  const menu = activeRowActionsMenu;
  if (!menu) return;
  if (!menu.isConnected) {
    activeRowActionsMenu = null;
    return;
  }
  const target = event.target;
  if (!(target instanceof Element)) return;
  if (!menu.contains(target)) {
    closeRowActionsMenu(menu);
    return;
  }
  if (target.closest('.row-actions-items button')) closeRowActionsMenu(menu);
});

document.addEventListener('keydown', (event) => {
  if (event.key !== 'Escape' || !activeRowActionsMenu) return;
  event.preventDefault();
  closeRowActionsMenu(activeRowActionsMenu, {restoreFocus: true});
});

document.addEventListener('focusout', (event) => {
  const menu = activeRowActionsMenu;
  if (!menu || !(event.target instanceof Node) || !menu.contains(event.target)) return;
  if (event.relatedTarget instanceof Node && menu.contains(event.relatedTarget)) return;
  const generation = menu.rowActionsFocusGeneration || 0;
  setTimeout(() => {
    if (activeRowActionsMenu === menu && menu.open && menu.rowActionsFocusGeneration === generation && menu.isConnected && !menu.contains(document.activeElement)) closeRowActionsMenu(menu);
  }, 0);
});

document.addEventListener('scroll', () => {
  if (activeRowActionsMenu) closeRowActionsMenu(activeRowActionsMenu);
}, true);

window.addEventListener('resize', () => {
  if (activeRowActionsMenu) closeRowActionsMenu(activeRowActionsMenu);
});

function showLogin() {
  $('loginPanel').classList.remove('hidden');
  $('appPanel').classList.add('hidden');
  $('logoutBtn').classList.add('hidden');
  $('mainNav').classList.add('hidden');
  $('sessionBadge').classList.add('hidden');
}

function showApp() {
  $('loginPanel').classList.add('hidden');
  $('appPanel').classList.remove('hidden');
  $('logoutBtn').classList.remove('hidden');
  $('mainNav').classList.remove('hidden');
}

function applyRole(role) {
  currentRole = role;
  const isAdmin = role === 'admin';
  if (isAdminPage && !isAdmin) {
    toast('管理员设置仅管理员可见', 'error');
    window.location.replace('/');
    return;
  }
  $('navAdmin').classList.toggle('hidden', !isAdmin);
  $('navSignin').classList.toggle('active', !isAdminPage);
  $('navAdmin').classList.toggle('active', isAdminPage);
  const who = currentUsername ? ` ${currentUsername}` : '';
  $('sessionBadge').textContent = isAdmin ? `欢迎管理员${who}` : `欢迎用户${who}`;
  $('sessionBadge').className = `badge ${isAdmin ? 'warn' : 'off'}`;
  if (hasAdminUi()) $('adminView').classList.toggle('hidden', !(isAdminPage && isAdmin));
  if (hasSigninUi()) $('signinView').classList.remove('hidden');
}

async function loadCurrentView() {
  const tasks = [];
  if (hasSigninUi()) {
    await loadTaskSchema();
    await loadProxyOptions();
    tasks.push(loadAccounts());
  }
  if (hasAdminUi() && isAdminPage && currentRole === 'admin') {
    tasks.push(loadNotificationSettings(), loadUsers(), loadAdminProxies(), loadBulkProxyAssignments(), loadNotificationAccountOptions(), loadNotificationEvents(), loadAuditLogs(), loadSchedulerExperimentSettings(), loadSchedulerStatus(), loadLogTokens(), loadAgentAnnouncements(), loadPlugins());
  }
  await Promise.all(tasks);
}

async function checkSession() {
  const data = await api('/api/auth/session');
  if (data.ok) {
    csrfToken = data.csrf_token;
    currentUsername = data.username || '';
    showApp();
    applyRole(data.role);
    await loadCurrentView();
  } else {
    showLogin();
  }
}

function credentialBadges(account) {
  const items = [
    ['国服', account.has_cn_cookie],
    ['SToken', account.has_stoken],
    ['国际服', account.has_os_cookie],
    ['云原神', account.cloud_token_status.cn_genshin],
    ['云绝区零', account.cloud_token_status.cn_zzz],
    ['国际云原神', account.cloud_token_status.os_genshin],
  ];
  return `<div class="badges">${items.map(([name, ok]) =>
    `<span class="badge${ok ? '' : ' off'}" title="只表示已保存该字段，不代表凭据有效或已完成签到">${name}${ok ? '已存' : '未填'}</span>`).join('')}</div>`;
}

const expandedAccountIds = new Set();

function taskStatusText(status) {
  return {
    success: '成功',
    partial: '部分失败',
    failed: '失败',
    captcha: '需要验证码',
    credential_expired: '登录状态失效',
    reauth_required: '需要重新授权',
    skipped: '未执行',
    running: '执行中',
  }[status] || '状态未知';
}

function statusClass(status) {
  return status === 'success' ? 'ok' : status === 'captcha' ? 'warn' : ['failed', 'credential_expired', 'reauth_required'].includes(status) ? 'err' : status === 'partial' ? 'warn' : 'off';
}

function statusBadge(account) {
  const status = account.latest_run?.status === 'running' ? 'running' : account.last_status || '未运行';
  const cls = statusClass(status);
  const time = account.last_run_at ? `<br><small>${escapeHtml(formatUtc8(account.last_run_at))}</small>` : '';
  if (!account.latest_run) return `<span class="badge ${cls}">${escapeHtml(status)}</span>${time}`;
  const expanded = expandedAccountIds.has(account.id);
  return `<button type="button" class="status-toggle" aria-expanded="${expanded}" title="点击${expanded ? '收起' : '展开'}最近签到明细" onclick="toggleAccountDetails(${account.id})"><span class="badge ${cls}">${escapeHtml(status)}</span><span class="detail-link">${expanded ? '收起明细 ▴' : '查看明细 ▾'}</span></button>${time}`;
}

function renderTaskDetailItems(tasks, running = false) {
  if (!Array.isArray(tasks) || !tasks.length) {
    return `<p class="muted detail-empty">${running ? '任务正在执行中，模块明细尚未产生。' : '这次运行没有留下模块明细；可能是旧版本产生的历史记录。'}</p>`;
  }
  return `<ul class="task-detail-list">${tasks.map((task) => {
    const name = escapeHtml(task.name || task.key || '未知模块');
    const status = escapeHtml(taskStatusText(task.status));
    const cls = statusClass(task.status);
    const reason = task.reason ? `<span class="task-reason">${escapeHtml(task.reason)}</span>` : '';
    return `<li><span class="badge ${cls}">${status}</span><strong>${name}</strong>${reason}</li>`;
  }).join('')}</ul>`;
}

function triggerText(triggerType) {
  return {manual: '手动执行', schedule: '自动首轮', retry: '自动重试', scheduled: '自动调度'}[triggerType] || triggerType || '未知触发';
}

function operationGuidance(account) {
  const entries = Array.isArray(account.latest_run?.guidance) ? account.latest_run.guidance : [];
  if (!entries.length) return '';
  return entries.map((entry) => `<div class="guidance-box ${escapeHtml(entry.tone || 'warn')}"><strong>${escapeHtml(entry.title || '处理')}提示：</strong>${escapeHtml(entry.text || '')}</div>`).join('');
}


function pluginImplementationText(impl) {
  if (!impl) return '';
  if (impl === 'builtin') return 'builtin';
  const parts = [];
  for (const [kind, value] of Object.entries(impl)) {
    if (value && typeof value === 'object') parts.push(`${kind}: ${value.id || '?'}@${value.version || '?'}${value.sha256 ? ' #' + String(value.sha256).slice(0, 12) : ''}`);
    else if (value) parts.push(`${kind}: ${value}`);
  }
  return parts.join(' · ');
}

function renderPluginDebug(runDetail) {
  if (currentRole !== 'admin' || !runDetail || !Array.isArray(runDetail.plugin_debug) || !runDetail.plugin_debug.length) return '';
  return `<div class="plugin-debug"><h4>插件调试（管理员可见）</h4>${runDetail.plugin_debug.map((debug) => {
    const entries = debug.transcript && Array.isArray(debug.transcript.entries) ? debug.transcript.entries : [];
    const rows = entries.map((entry) => {
      let line = entry.type || 'event';
      if (entry.request) line += ` ${entry.request.method || ''} ${entry.request.url || ''}`;
      if (entry.response) line += ` → HTTP ${entry.response.status}`;
      if (entry.status) line += ` → ${entry.status}`;
      return `<li><code>${escapeHtml(line)}</code><details><summary>详情</summary><pre>${escapeHtml(JSON.stringify(entry, null, 2).slice(0, 6000))}</pre></details></li>`;
    }).join('');
    const stderr = debug.stderr_safe ? `<details><summary>stderr 摘录</summary><pre>${escapeHtml(debug.stderr_safe)}</pre></details>` : '';
    const runtimeError = debug.runtime_error ? `<div class="plugin-runtime-error"><strong>失败原因：</strong><code>${escapeHtml(debug.runtime_error)}</code></div>` : '';
    return `<div class="plugin-debug-block"><strong>${escapeHtml(debug.kind)}</strong> ${escapeHtml(debug.plugin_id)}@${escapeHtml(debug.version)} · <span class="badge off">${escapeHtml(debug.status)}</span>${runtimeError}<ul>${rows}</ul>${stderr}</div>`;
  }).join('')}</div>`;
}

function networkEntryText(label, item) {
  if (!item) return '';
  const source = item.source === 'derived' && item.derived_from ? `，跟随${item.derived_from === 'bbs' ? '社区签到' : '游戏签到'}` : '';
  if (item.status === 'invalid') return `${label}：代理配置无效、缺失或已停用${source}`;
  if (item.mode === 'proxy') {
    const policy = item.failure_policy === 'fail_closed' ? '失败则停止' : '失败可回退严格直连';
    const fallback = item.fallback_used ? '，本次已回退严格直连' : '';
    return `${label}：显式代理「${item.proxy_name || item.proxy_id || '未知'}」（${policy}${fallback}）${source}`;
  }
  if (item.mode === 'direct') return `${label}：严格直连${source}`;
  return `${label}：系统默认${source}`;
}

function renderNetworkSummary(network) {
  if (!network || typeof network !== 'object') return '';
  const rows = [
    ['session_prep', '凭据补齐'],
    ['bbs', '社区签到'],
    ['game.cn', '游戏签到'],
  ].map(([key, label]) => networkEntryText(label, network[key])).filter(Boolean);
  if (!rows.length) return '';
  return `<div class="muted network-summary"><strong>本次网络出口：</strong>${rows.map((row) => `<div>${escapeHtml(row)}</div>`).join('')}</div>`;
}

function renderAccountDetails(account) {
  const run = account.latest_run || {};
  const tasks = Array.isArray(run.task_results) ? run.task_results : [];
  const trigger = escapeHtml(triggerText(run.trigger_type));
  const finished = run.finished_at ? escapeHtml(formatUtc8(run.finished_at)) : '尚未完成';
  return `<tr class="run-detail-row"><td colspan="4">
    <div class="run-detail-panel">
      <div class="run-detail-meta">运行记录 #${escapeHtml(run.id || '')} · ${trigger} · 完成时间：${finished}</div>
      ${renderTaskDetailItems(tasks, run.status === 'running')}
      ${renderNetworkSummary(run.network)}
      ${currentRole === 'admin' && run.impl ? `<div class="muted">本次实际执行实现：${escapeHtml(pluginImplementationText(run.impl))}</div>` : ''}
      ${operationGuidance(account)}
      ${renderPluginDebug(account._runDetail)}
    </div>
  </td></tr>`;
}

function renderAccounts() {
  const tbody = $('accountRows');
  if (!accounts.length) {
    tbody.innerHTML = '<tr><td colspan="4">还没有账号，请在右侧添加。</td></tr>';
    return;
  }
  tbody.innerHTML = accounts.map((account) => {
    const next = account.next_run_at ? `<br><small>下次自动执行：${escapeHtml(formatUtc8(account.next_run_at))}</small>` : `<br><small>下次自动执行：待规划</small>`;
    const detailRow = expandedAccountIds.has(account.id) ? renderAccountDetails(account) : '';
    return `
    <tr>
      <td><strong>${escapeHtml(account.display_name)}</strong><br>
        <small>${account.enabled ? '已启用' : '已停用'} · ${escapeHtml(account.stuid_masked || account.uid_masked || '未绑定UID')} · 创建者：${escapeHtml(account.created_by || '未知')}</small>${next}
      </td>
      <td>${credentialBadges(account)}${proxyAssignmentLine(account)}</td>
      <td>${statusBadge(account)}</td>
      <td>
        <div class="account-actions"><button class="small" title="真实执行一次签到；结果稍后写入最近签到结果" onclick="runAccount(${account.id})">立即签到</button>
        <button class="small secondary" onclick="editAccount(${account.id})">编辑</button>
        <button class="small danger" onclick="removeAccount(${account.id})">删除</button></div>
      </td>
    </tr>${detailRow}`;
  }).join('');
}

window.toggleAccountDetails = function toggleAccountDetails(id) {
  if (expandedAccountIds.has(id)) expandedAccountIds.delete(id);
  else expandedAccountIds.add(id);
  renderAccounts();
  const account = accounts.find((item) => item.id === id);
  if (expandedAccountIds.has(id) && currentRole === 'admin' && account && account.latest_run && !account._runDetail) {
    api(`/api/runs/${account.latest_run.id}`).then((detail) => {
      account._runDetail = detail;
      if (expandedAccountIds.has(id)) renderAccounts();
    }).catch(() => {});
  }
};

async function loadAccounts() {
  accounts = await api('/api/accounts');
  renderAccounts();
}

function accountProxyKinds() {
  return [
    {kind: 'bbs', prefix: 'bbs', label: '米游社社区签到'},
    {kind: 'game.cn', prefix: 'game', label: '国服游戏签到'},
  ];
}

function fillProxySelect(kind, selectedID, selectedName) {
  const item = accountProxyKinds().find((entry) => entry.kind === kind);
  const select = $(`${item.prefix}ProxySelect`);
  if (!select) return;
  const selected = selectedID ? String(selectedID) : '';
  const options = proxyOptions.map((proxy) => {
    const suffix = proxy.enabled ? '' : '（已停用）';
    return `<option value="${proxy.id}">${escapeHtml(proxy.name)}${suffix}</option>`;
  });
  if (selected && !proxyOptions.some((proxy) => String(proxy.id) === selected)) {
    const label = selectedName ? `${selectedName}（不存在或已删除）` : `代理 #${selected}（不存在或已删除）`;
    options.push(`<option value="${escapeHtml(selected)}">${escapeHtml(label)}</option>`);
  }
  select.innerHTML = '<option value="">请选择代理</option>' + options.join('');
  select.value = selected;
}

function syncProxyAssignmentControls() {
  if (!$('bbsProxyMode')) return;
  accountProxyKinds().forEach(({prefix}) => {
    const mode = $(`${prefix}ProxyMode`).value;
    const explicit = mode === 'proxy';
    $(`${prefix}ProxySelect`).disabled = !explicit;
    $(`${prefix}ProxyFailurePolicy`).disabled = !explicit;
  });
  const enabledCount = proxyOptions.filter((proxy) => proxy.enabled).length;
  if ($('proxySelectionHint')) {
    const availability = enabledCount ? `当前代理池有 ${enabledCount} 个可用代理。` : '当前代理池没有可用代理；如需使用显式代理，请联系管理员先在管理员设置中配置。';
    $('proxySelectionHint').textContent = `${availability} 只有代理连接建立阶段失败才会回退严格直连；连接建立后的请求失败不会重放，避免重复签到和混合出口。`;
  }
}

function fillProxyAssignmentForm(account) {
  if (!$('bbsProxyMode')) return;
  accountProxyKinds().forEach(({kind, prefix}) => {
    const assignment = account?.proxy_assignments?.[kind] || {};
    fillProxySelect(kind, assignment.proxy_id || '', assignment.proxy_name || '');
    $(`${prefix}ProxyMode`).value = ['system', 'direct', 'proxy'].includes(assignment.mode) ? assignment.mode : 'system';
    $(`${prefix}ProxyFailurePolicy`).value = ['fallback_direct', 'fail_closed'].includes(assignment.failure_policy) ? assignment.failure_policy : 'fallback_direct';
  });
  syncProxyAssignmentControls();
}

async function loadProxyOptions() {
  if (!hasSigninUi()) return;
  try {
    proxyOptions = await api('/api/proxies/options');
  } catch {
    proxyOptions = [];
  }
  if ($('bbsProxySelect') && !$('accountId').value) fillProxyAssignmentForm(null);
  else syncProxyAssignmentControls();
}

function proxyAssignmentProblem() {
  if (!$('bbsProxyMode')) return '';
  for (const {prefix, label} of accountProxyKinds()) {
    if ($(`${prefix}ProxyMode`).value !== 'proxy') continue;
    const id = Number($(`${prefix}ProxySelect`).value || 0);
    if (!id) return `请为${label}选择一个代理，或改用系统默认/严格直连。`;
    const proxy = proxyOptions.find((item) => item.id === id);
    if (!proxy) return `${label}当前绑定的代理已不存在，请重新选择。`;
    if (!proxy.enabled) return `${label}选择的代理「${proxy.name}」已停用，请改用其他代理或出口模式。`;
  }
  return '';
}

function buildProxyAssignments() {
  const out = {};
  accountProxyKinds().forEach(({kind, prefix}) => {
    const mode = $(`${prefix}ProxyMode`).value;
    const item = {mode, failure_policy: $(`${prefix}ProxyFailurePolicy`).value || 'fallback_direct'};
    if (mode === 'proxy') item.proxy_id = Number($(`${prefix}ProxySelect`).value || 0);
    out[kind] = item;
  });
  return out;
}

function proxyAssignmentText(label, assignment) {
  const item = assignment || {};
  if (item.mode === 'proxy') {
    const name = item.proxy_name || (item.proxy_id ? `代理 #${item.proxy_id}` : '未选择代理');
    const invalid = item.invalid ? '（不可用）' : '';
    return `${label}: ${name}${invalid}`;
  }
  if (item.mode === 'direct') return `${label}: 严格直连`;
  return `${label}: 系统默认`;
}

function proxyAssignmentLine(account) {
  const assignments = account.proxy_assignments || {};
  const text = accountProxyKinds().map(({kind, label}) => proxyAssignmentText(label, assignments[kind])).join(' · ');
  const invalid = accountProxyKinds().some(({kind}) => assignments[kind]?.invalid);
  return `<br><small class="${invalid ? 'proxy-test-error' : ''}">网络出口：${escapeHtml(text)}</small>`;
}

function checked(id) { return $(id).checked; }
function setChecked(id, value) { $(id).checked = Boolean(value); }
function valueOrUndefined(id) {
  const value = $(id).value.trim();
  return value === '' ? undefined : value;
}

function showFormFeedback(message, type) {
  const el = $('formFeedbackBanner');
  if (!el) return;
  el.textContent = message;
  el.className = `form-feedback ${type}`;
}

function hideFormFeedback() {
  const el = $('formFeedbackBanner');
  if (!el) return;
  el.textContent = '';
  el.classList.add('hidden');
  el.classList.remove('success', 'error');
}

const FALLBACK_TASK_SCHEMA = {
  bbs: {groups: [{
    key: 'mihoyobbs', name: '米游社社区签到', path: ['mihoyobbs'], type: 'key_list',
    enable_key: 'enable', default_enabled: true, list_key: 'checkin_list',
    items: [
      {key: '1', name: '崩坏 3', default: false}, {key: '2', name: '原神', default: false},
      {key: '3', name: '崩坏 2', default: false}, {key: '4', name: '未定事件簿', default: false},
      {key: '5', name: '大别野', default: true}, {key: '6', name: '星穹铁道', default: false},
      {key: '8', name: '绝区零', default: false}, {key: '9', name: '因缘精灵', default: false},
      {key: '10', name: '星布谷地', default: false},
    ],
  }]},
  'game.cn': {groups: [{
    key: 'games.cn', name: '国服游戏签到', path: ['games', 'cn'], type: 'bool_children',
    enable_key: 'enable', default_enabled: true, item_field: 'checkin',
    items: [
      {key: 'honkai2', name: '崩坏学园2（国服）', default: false},
      {key: 'honkai3rd', name: '崩坏3（国服）', default: false},
      {key: 'tears_of_themis', name: '未定事件簿（国服）', default: false},
      {key: 'genshin', name: '原神（国服）', default: true},
      {key: 'honkai_sr', name: '崩坏：星穹铁道（国服）', default: false},
      {key: 'zzz', name: '绝区零（国服）', default: false},
      {key: 'planet', name: '星布谷地（国服）', default: false},
    ],
  }]},
};

let globalTaskSchema = FALLBACK_TASK_SCHEMA;
let activeTaskSchema = FALLBACK_TASK_SCHEMA;
let currentSavedTaskConfig = {};

function deepClone(value) { return JSON.parse(JSON.stringify(value || {})); }
function schemaGroup(kind) {
  const schema = activeTaskSchema || FALLBACK_TASK_SCHEMA;
  return schema[kind]?.groups?.[0] || FALLBACK_TASK_SCHEMA[kind].groups[0];
}
function taskItemDomId(kind, key) {
  const clean = (value) => String(value).replace(/[^a-zA-Z0-9]+/g, '_');
  return `dynTask_${clean(kind)}_${clean(key)}`;
}
function dynamicTaskItemIds(kind) {
  return schemaGroup(kind).items.map((item) => taskItemDomId(kind, item.key));
}
function allDynamicTaskItemIds() { return [...dynamicTaskItemIds('bbs'), ...dynamicTaskItemIds('game.cn')]; }

const FORM_STATE_IDS = [
  'displayName', 'accountEnabled', 'notifyEnabled', 'notifyEmail',
  'notifyFailure', 'notifyCaptcha', 'notifyCredential', 'notifySuccess',
  'taskBbs', 'taskCn', 'taskOs', 'osGenshin', 'osHonkai3rd', 'osTears', 'osHonkaiSr', 'osZzz', 'osPlanet',
  'cloudCn', 'cloudCnGenshin', 'cloudCnZzz', 'cloudOs', 'cloudOsGenshin', 'webActivity',
  'bbsProxyMode', 'bbsProxySelect', 'bbsProxyFailurePolicy', 'gameProxyMode', 'gameProxySelect', 'gameProxyFailurePolicy',
  'uid', 'stuid', 'mid', 'stoken', 'cnCookie', 'osCookie', 'cloudGenshinCn', 'cloudZzzCn', 'cloudGenshinOs',
  'confirmCredentialChange',
];

let editSnapshot = null;
let qrContext = null;
let pendingExitAction = null;

function snapshotAccountForm() {
  const state = {};
  [...FORM_STATE_IDS, ...allDynamicTaskItemIds()].forEach((id) => {
    const el = $(id);
    if (!el) return;
    state[id] = el.type === 'checkbox' ? el.checked : el.value;
  });
  return JSON.stringify(state);
}

function hasUnsavedChanges() {
  return editSnapshot !== null && snapshotAccountForm() !== editSnapshot;
}

function closeExitEditModal() {
  if ($('exitEditModal')) $('exitEditModal').classList.add('hidden');
  pendingExitAction = null;
}

function requestExitEdit(action) {
  if (hasUnsavedChanges() && $('exitEditModal')) {
    pendingExitAction = action;
    $('exitEditModal').classList.remove('hidden');
    return;
  }
  action();
}

const TASK_GROUPS = {
  taskBbs: [],
  taskCn: [],
  taskOs: ['osGenshin','osHonkai3rd','osTears','osHonkaiSr','osZzz','osPlanet'],
  cloudCn: ['cloudCnGenshin','cloudCnZzz'],
  cloudOs: ['cloudOsGenshin'],
};

function renderDynamicTaskItems(schema) {
  if (!hasSigninUi()) return;
  activeTaskSchema = schema || globalTaskSchema || FALLBACK_TASK_SCHEMA;
  const renderItems = (kind, containerID) => {
    const container = $(containerID);
    if (!container) return;
    container.innerHTML = schemaGroup(kind).items.map((item) => {
      const id = taskItemDomId(kind, item.key);
      return `<label><input type="checkbox" id="${escapeHtml(id)}"> ${escapeHtml(item.name)}</label>`;
    }).join('');
  };
  renderItems('bbs', 'bbsForumItems');
  renderItems('game.cn', 'cnGameItems');
  TASK_GROUPS.taskBbs = dynamicTaskItemIds('bbs');
  TASK_GROUPS.taskCn = dynamicTaskItemIds('game.cn');
  syncTaskGroupState();
}

async function loadTaskSchema() {
  if (!hasSigninUi()) return;
  try {
    globalTaskSchema = await api('/api/task-schema');
  } catch {
    globalTaskSchema = FALLBACK_TASK_SCHEMA;
  }
  renderDynamicTaskItems(globalTaskSchema);
  if (!$('accountId') || !$('accountId').value) fillDynamicTaskForm(currentSavedTaskConfig);
}

function syncTaskGroupState() {
  Object.entries(TASK_GROUPS).forEach(([parent, children]) => {
    children.forEach((id) => { if ($(id)) $(id).disabled = !checked(parent); });
  });
}

function selectedBbsForums() {
  return schemaGroup('bbs').items.filter((item) => {
    const el = $(taskItemDomId('bbs', item.key));
    return el && el.checked;
  }).map((item) => /^\d+$/.test(item.key) ? Number(item.key) : item.key);
}

function setBbsForumSelection(ids) {
  const selected = new Set((Array.isArray(ids) ? ids : [5]).map((id) => String(id)));
  schemaGroup('bbs').items.forEach((item) => {
    const id = taskItemDomId('bbs', item.key);
    if ($(id)) setChecked(id, selected.has(String(item.key)));
  });
}

function getConfigPath(source, path) {
  let cur = source || {};
  for (const key of path || []) {
    if (!cur || typeof cur !== 'object') return {};
    cur = cur[key] || {};
  }
  return cur && typeof cur === 'object' ? cur : {};
}

function defaultListValues(group) {
  return group.items.filter((item) => item.default).map((item) => /^\d+$/.test(item.key) ? Number(item.key) : item.key);
}

function fillDynamicTaskForm(taskConfig) {
  const bbs = schemaGroup('bbs');
  const bbsCfg = getConfigPath(taskConfig, bbs.path);
  setChecked('taskBbs', bbsCfg[bbs.enable_key] ?? bbs.default_enabled);
  setBbsForumSelection(Array.isArray(bbsCfg[bbs.list_key]) ? bbsCfg[bbs.list_key] : defaultListValues(bbs));

  const games = schemaGroup('game.cn');
  const gamesCfg = getConfigPath(taskConfig, games.path);
  setChecked('taskCn', gamesCfg[games.enable_key] ?? games.default_enabled);
  games.items.forEach((item) => {
    const id = taskItemDomId('game.cn', item.key);
    if (!$(id)) return;
    const itemCfg = gamesCfg[item.key] || {};
    setChecked(id, itemCfg[games.item_field] ?? item.default);
  });
  syncTaskGroupState();
}

function ensureConfigPath(root, path) {
  let cur = root;
  for (const key of path) {
    if (!cur[key] || typeof cur[key] !== 'object') cur[key] = {};
    cur = cur[key];
  }
  return cur;
}

function writeDynamicTaskGroups(out) {
  const bbs = schemaGroup('bbs');
  const bbsCfg = ensureConfigPath(out, bbs.path);
  bbsCfg[bbs.enable_key] = checked('taskBbs');
  bbsCfg.checkin = checked('taskBbs');
  bbsCfg[bbs.list_key] = selectedBbsForums();

  const games = schemaGroup('game.cn');
  const gamesCfg = ensureConfigPath(out, games.path);
  gamesCfg[games.enable_key] = checked('taskCn');
  games.items.forEach((item) => {
    if (!gamesCfg[item.key] || typeof gamesCfg[item.key] !== 'object') gamesCfg[item.key] = {};
    gamesCfg[item.key][games.item_field] = checked(taskItemDomId('game.cn', item.key));
  });
}

function buildTaskConfig() {
  const out = deepClone(currentSavedTaskConfig);
  writeDynamicTaskGroups(out);
  if (!out.games || typeof out.games !== 'object') out.games = {};
  const existingOs = out.games.os && typeof out.games.os === 'object' ? out.games.os : {};
  out.games.os = {...existingOs, enable: checked('taskOs')};
  [['genshin','osGenshin'],['honkai3rd','osHonkai3rd'],['tears_of_themis','osTears'],['honkai_sr','osHonkaiSr'],['zzz','osZzz'],['planet','osPlanet']].forEach(([key, domID]) => {
    out.games.os[key] = {...(existingOs[key] || {}), checkin: checked(domID)};
  });
  const existingCloud = out.cloud_games && typeof out.cloud_games === 'object' ? out.cloud_games : {};
  const existingCloudCn = existingCloud.cn && typeof existingCloud.cn === 'object' ? existingCloud.cn : {};
  const existingCloudOs = existingCloud.os && typeof existingCloud.os === 'object' ? existingCloud.os : {};
  out.cloud_games = {...existingCloud};
  out.cloud_games.cn = {...existingCloudCn, enable: checked('cloudCn')};
  out.cloud_games.cn.genshin = {...(existingCloudCn.genshin || {}), enable: checked('cloudCnGenshin')};
  out.cloud_games.cn.zzz = {...(existingCloudCn.zzz || {}), enable: checked('cloudCnZzz')};
  out.cloud_games.os = {...existingCloudOs, enable: checked('cloudOs')};
  out.cloud_games.os.genshin = {...(existingCloudOs.genshin || {}), enable: checked('cloudOsGenshin')};
  out.web_activity = {enable: checked('webActivity'), activities: out.web_activity?.activities || []};
  return out;
}

const CREDENTIAL_FIELD_IDS = [
  'uid', 'stuid', 'mid', 'stoken', 'cnCookie',
  'osCookie', 'cloudGenshinCn', 'cloudZzzCn', 'cloudGenshinOs',
];

function setCredentialInputsEnabled(enabled) {
  CREDENTIAL_FIELD_IDS.forEach((id) => { $(id).disabled = !enabled; });
}

function setCredentialEditMode(editing) {
  if (!$('credentialLockPanel')) return;
  $('credentialLockPanel').classList.toggle('hidden', !editing);
  $('confirmCredentialChange').checked = false;
  setCredentialInputsEnabled(!editing);
  if ($('scanPanelTitle')) {
    if (editing) {
      $('scanPanelTitle').textContent = '扫码重新授权（推荐）';
      $('scanPanelHint').textContent = '凭据失效时无需手动填写，使用米游社 App 扫码确认后会立即更新当前账号的国服 Cookie 与 SToken，不需要再点击保存。注意：扫码会覆盖当前账号凭据，请确认扫码登录的是同一个米哈游账号。';
    } else {
      $('scanPanelTitle').textContent = '方式一：扫码授权添加（推荐）';
      $('scanPanelHint').textContent = '先填写上方“展示名”，再生成二维码；扫码确认后会使用该展示名自动创建账号，无需手动填写 Cookie 或 SToken。';
    }
  }
  if ($('manualPanelTitle')) {
    if (editing) {
      $('manualPanelTitle').textContent = '手动修改凭据';
      $('manualPanelHint').textContent = '不明白的字段不要填写；编辑时留空表示不修改，只有勾选下方“确认更改凭据”后填写的内容才会在保存时生效。';
    } else {
      $('manualPanelTitle').textContent = '方式二：手动填写凭据';
      $('manualPanelHint').textContent = '如果你不清楚如何填写 Cookie、SToken 或云游戏 Token，建议使用上方“扫码授权添加”；不明白的字段不要填写，留空不会创建有效凭据。';
    }
  }
  if ($('createQrBtn')) $('createQrBtn').textContent = editing ? '生成重新授权二维码' : '生成二维码';
  if ($('exitEditBtn')) $('exitEditBtn').classList.toggle('hidden', !editing);
  if ($('resetAccountForm')) $('resetAccountForm').classList.toggle('hidden', editing);
  if ($('saveAccountBtn')) $('saveAccountBtn').textContent = editing ? '保存修改' : '保存账号';
}

function buildCredentials() {
  const editingExistingAccount = Boolean($('accountId').value);
  if (editingExistingAccount && !checked('confirmCredentialChange')) return undefined;
  const credentials = {
    uid: valueOrUndefined('uid'),
    stuid: valueOrUndefined('stuid'),
    mid: valueOrUndefined('mid'),
    cn_cookie: valueOrUndefined('cnCookie'),
    stoken: valueOrUndefined('stoken'),
    os_cookie: valueOrUndefined('osCookie'),
    cloud_genshin_cn_token: valueOrUndefined('cloudGenshinCn'),
    cloud_zzz_cn_token: valueOrUndefined('cloudZzzCn'),
    cloud_genshin_os_token: valueOrUndefined('cloudGenshinOs'),
  };
  Object.keys(credentials).forEach((key) => credentials[key] === undefined && delete credentials[key]);
  return Object.keys(credentials).length ? credentials : undefined;
}

function resetAccountForm() {
  $('accountForm').reset();
  $('accountId').value = '';
  editSnapshot = null;
  hideFormFeedback();
  if ($('qrPanel')) $('qrPanel').classList.add('hidden');
  setCredentialEditMode(false);
  $('accountFormTitle').textContent = '添加账号';
  $('accountEnabled').checked = true;
  currentSavedTaskConfig = {};
  renderDynamicTaskItems(globalTaskSchema);
  fillDynamicTaskForm({});
  fillProxyAssignmentForm(null);
  $('notifyFailure').checked = true;
  $('notifyCaptcha').checked = true;
  $('notifyCredential').checked = true;
  syncTaskGroupState();
}

function fillAccountForm(account) {
  resetAccountForm();
  setCredentialEditMode(true);
  $('accountFormTitle').textContent = `编辑账号：${account.display_name}`;
  $('accountId').value = account.id;
  $('displayName').value = account.display_name;
  $('accountEnabled').checked = account.enabled;
  $('notifyEnabled').checked = account.notify_email_enabled;
  $('notifyEmail').value = account.notify_email || '';
  $('notifyFailure').checked = account.notify_on_failure;
  $('notifyCaptcha').checked = account.notify_on_captcha;
  $('notifyCredential').checked = account.notify_on_credential_expired;
  $('notifySuccess').checked = account.notify_on_success;

  const task = account.task_config || {};
  currentSavedTaskConfig = deepClone(task);
  renderDynamicTaskItems(account.task_schema || globalTaskSchema);
  fillDynamicTaskForm(task);
  setChecked('taskOs', task.games?.os?.enable);
  setChecked('osGenshin', task.games?.os?.genshin?.checkin);
  setChecked('osHonkai3rd', task.games?.os?.honkai3rd?.checkin);
  setChecked('osTears', task.games?.os?.tears_of_themis?.checkin);
  setChecked('osHonkaiSr', task.games?.os?.honkai_sr?.checkin);
  setChecked('osZzz', task.games?.os?.zzz?.checkin);
  setChecked('osPlanet', task.games?.os?.planet?.checkin);
  setChecked('cloudCn', task.cloud_games?.cn?.enable);
  setChecked('cloudCnGenshin', task.cloud_games?.cn?.genshin?.enable);
  setChecked('cloudCnZzz', task.cloud_games?.cn?.zzz?.enable);
  setChecked('cloudOs', task.cloud_games?.os?.enable);
  setChecked('cloudOsGenshin', task.cloud_games?.os?.genshin?.enable);
  setChecked('webActivity', task.web_activity?.enable);
  fillProxyAssignmentForm(account);
  syncTaskGroupState();
  editSnapshot = snapshotAccountForm();
}

window.editAccount = function editAccount(id) {
  const account = accounts.find((item) => item.id === id);
  if (!account) return;
  if (!confirm(`确定要编辑这个账号吗？
账号：${account.display_name}`)) return;
  if (account.created_by !== currentUsername && !confirm('这个配置并不是由你创建，确定要修改吗？确认后允许修改。')) return;
  requestExitEdit(() => fillAccountForm(account));
};

window.runAccount = async function runAccount(id) {
  try {
    const run = await api(`/api/accounts/${id}/run`, {method: 'POST', body: '{}'});
    toast(`已加入串行签到队列（运行记录 #${run.id}），将真实访问米哈游接口；结果不会立即显示，请稍后刷新查看“最近签到结果”。`, 'success');
    setTimeout(loadAccounts, 6000);
  } catch (error) { toast(error.message, 'error'); }
};

window.removeAccount = async function removeAccount(id) {
  const account = accounts.find((item) => item.id === id);
  if (!confirm(`确定删除 ${account ? account.display_name : id} 吗？加密凭据也会一并删除。`)) return;
  try {
    await api(`/api/accounts/${id}`, {method: 'DELETE'});
    toast('账号已删除', 'success');
    await loadAccounts();
  } catch (error) { toast(error.message, 'error'); }
};

const LEGACY_IMPORT_MAX_FILES = 50;
const LEGACY_IMPORT_MAX_FILE_SIZE = 256 * 1024;
let legacyImportItems = [];
let legacyImportSubmitting = false;

function legacyDisplayNameFromFilename(filename) {
  const stem = filename.replace(/\.ya?ml$/i, '').trim();
  return stem || 'legacy账号';
}

function updateLegacyImportControls() {
  if (!$('startLegacyImport')) return;
  const hasImportableContent = legacyImportItems.some((item) => Boolean(item.content));
  $('chooseLegacyYamlFiles').disabled = legacyImportSubmitting;
  $('clearLegacyImport').disabled = legacyImportSubmitting || !legacyImportItems.length;
  $('startLegacyImport').disabled = legacyImportSubmitting || !hasImportableContent;
  $('startLegacyImport').textContent = legacyImportSubmitting ? '导入中…' : '开始转换导入';
}

function legacyImportResultHtml(item) {
  if (!item.result) return '<span class="badge off">待导入</span>';
  const result = item.result;
  const warnings = (result.warnings || []).length ? `<br><small>警告：${escapeHtml(result.warnings.join('；'))}</small>` : '';
  if (result.status === 'failed') {
    return `<span class="badge err">失败</span><br><small>${escapeHtml(result.error || '转换失败')}</small>${warnings}`;
  }
  if (result.status === 'not_applied') {
    return `<span class="badge off">未应用（整批未导入）</span>${warnings}`;
  }
  if (result.status === 'created' || result.status === 'updated') {
    const actionText = result.status === 'updated' ? '已更新' : '已创建';
    return `<span class="badge ok">${actionText}</span> <small>账号 #${escapeHtml(result.account_id)}</small>${warnings}`;
  }
  return `<span class="badge warn">未知状态</span><br><small>${escapeHtml(result.status || 'missing status')}</small>${warnings}`;
}

function renderLegacyImportRows() {
  const tbody = $('legacyImportRows');
  if (!tbody) return;
  if (!legacyImportItems.length) {
    tbody.innerHTML = '<tr><td colspan="3">还没有选择 YAML 文件。</td></tr>';
    updateLegacyImportControls();
    return;
  }
  tbody.innerHTML = legacyImportItems.map((item, index) => `
    <tr>
      <td><strong>${escapeHtml(item.filename)}</strong></td>
      <td><input class="legacy-name-input" data-index="${index}" value="${escapeHtml(item.displayName)}" maxlength="80" ${item.content ? '' : 'disabled'}></td>
      <td>${legacyImportResultHtml(item)}</td>
    </tr>`
  ).join('');
  updateLegacyImportControls();
}

async function readLegacyYamlFiles(files) {
  const skipped = [];
  for (const file of files) {
    if (legacyImportItems.length >= LEGACY_IMPORT_MAX_FILES) {
      skipped.push(`${file.name}（超过每批 ${LEGACY_IMPORT_MAX_FILES} 个文件限制）`);
      continue;
    }
    if (!/\.ya?ml$/i.test(file.name) || file.size > LEGACY_IMPORT_MAX_FILE_SIZE) {
      skipped.push(`${file.name}（仅支持不超过 256 KiB 的 .yaml/.yml 文件）`);
      continue;
    }
    const content = await file.text();
    legacyImportItems.push({
      filename: file.name,
      displayName: legacyDisplayNameFromFilename(file.name),
      content,
      result: null,
    });
  }
  renderLegacyImportRows();
  if (skipped.length) toast(`已跳过 ${skipped.length} 个文件：\n${skipped.join('\n')}`, 'error');
  else if (files.length) toast(`已读取 ${files.length} 个 YAML 文件；请确认展示名后开始导入。`, 'success');
}

function clearLegacyImport() {
  legacyImportItems = [];
  renderLegacyImportRows();
}

async function submitLegacyYamlImport() {
  const itemsToImport = legacyImportItems.filter((item) => item.content);
  if (!itemsToImport.length) { toast('请先选择 YAML 文件', 'error'); return; }
  const emptyName = itemsToImport.find((item) => !item.displayName.trim());
  if (emptyName) { toast(`文件 ${emptyName.filename} 的展示名不能为空`, 'error'); return; }
  const normalizedNames = itemsToImport.map((item) => item.displayName.trim().toLowerCase());
  if (new Set(normalizedNames).size !== normalizedNames.length && !confirm('列表中存在重复展示名。批内重名将整批拒绝，所有账号都不会导入。确定仍要提交检查吗？')) return;
  if (checked('legacyImportOverwrite') && !confirm('覆盖同名账号是破坏性操作：legacy 文件中缺失或清空的凭据字段会清除旧值。确定继续吗？')) return;

  legacyImportSubmitting = true;
  updateLegacyImportControls();
  try {
    const {data: response, response: httpResponse} = await apiResponseAllowError('/api/accounts/import-legacy', {
      method: 'POST',
      body: JSON.stringify({
        update_existing: checked('legacyImportOverwrite'),
        items: itemsToImport.map((item) => ({
          filename: item.filename,
          display_name: item.displayName.trim(),
          content: item.content,
        })),
      }),
    });
    if (!response || !Array.isArray(response.results)) {
      throw new Error(`导入响应格式异常（HTTP ${httpResponse.status}）`);
    }
    response.results.forEach((result, index) => {
      const item = itemsToImport[index];
      if (!item) return;
      item.result = result;
      item.content = (result.status === 'created' || result.status === 'updated') ? '' : item.content;
    });
    renderLegacyImportRows();
    if (!httpResponse.ok || response.batch_status === 'rejected' || response.succeeded === 0) {
      toast(`YAML 整批未导入：${response.error || `HTTP ${httpResponse.status}`}`, 'error');
    } else {
      toast(`YAML 转换完成：成功 ${response.succeeded} 个，失败 ${response.failed} 个。`, 'success');
      await loadAccounts();
    }
  } catch (error) {
    toast(error.message, 'error');
  } finally {
    legacyImportSubmitting = false;
    updateLegacyImportControls();
  }
}

async function loadNotificationSettings() {
  const data = await api('/api/settings/notifications');
  $('smtpHost').value = data.smtp_host || '';
  $('smtpPort').value = data.smtp_port || 465;
  $('smtpUsername').value = data.smtp_username || '';
  $('smtpFrom').value = data.smtp_from || '';
  $('smtpUseTls').checked = data.smtp_use_tls;
  $('adminNotifyEnabled').checked = data.admin_notify_enabled;
  $('adminNotifyEmail').value = data.admin_notify_email || '';
  $('adminNotifyFailure').checked = data.admin_notify_on_failure;
  $('adminNotifyCaptcha').checked = data.admin_notify_on_captcha;
  $('adminNotifyCredential').checked = data.admin_notify_on_credential_expired;
  $('adminNotifyDigest').checked = data.admin_notify_digest;
  $('rateLimitMinutes').value = data.rate_limit_minutes || 360;
  $('publicBaseUrl').value = data.public_base_url || '';
}


const ADMIN_LOG_PAGE_SIZE = 10;
const auditLogState = {page: 1, allHistory: false, total: 0};
const notificationEventState = {page: 1, allHistory: false, total: 0};

function utc8TodayInput() {
  const shifted = new Date(Date.now() + 8 * 60 * 60 * 1000);
  const pad = (n) => String(n).padStart(2, '0');
  return `${shifted.getUTCFullYear()}-${pad(shifted.getUTCMonth() + 1)}-${pad(shifted.getUTCDate())}`;
}

function truncateText(value, maxLength) {
  const text = String(value ?? '');
  return text.length > maxLength ? `${text.slice(0, maxLength)}…` : text;
}

function collapsibleText(value, maxLength = 100) {
  const text = String(value ?? '').trim();
  if (!text) return '<small>—</small>';
  if (text.length <= maxLength) return `<small>${escapeHtml(text)}</small>`;
  return `<details class="json-details"><summary><small>${escapeHtml(truncateText(text, maxLength))}</small></summary><pre>${escapeHtml(text)}</pre></details>`;
}

function parseDetailJson(value) {
  if (typeof value !== 'string') return value || {};
  try { return JSON.parse(value); } catch { return value; }
}

function auditDetailCell(value, privilegedValue) {
  const parsed = parseDetailJson(value);
  const privileged = parseDetailJson(privilegedValue);
  const privilegedCompact = JSON.stringify(privileged ?? {});
  const hasPrivileged = privilegedCompact && privilegedCompact !== '{}' && privilegedCompact !== '""';
  const display = hasPrivileged ? {detail: parsed, detail_privileged: privileged} : parsed;
  const compact = JSON.stringify(display ?? {});
  if (!compact || compact === '{}' || compact === '""') return '<small>—</small>';
  return `<details class="json-details"><summary><small>${escapeHtml(truncateText(compact, 90))}</small></summary><pre>${escapeHtml(JSON.stringify(display, null, 2))}</pre></details>`;
}

function adminLogPages(total) {
  return Math.max(1, Math.ceil(total / ADMIN_LOG_PAGE_SIZE));
}

function renderAdminLogPagination(prefix, state) {
  const pages = adminLogPages(state.total);
  $(`${prefix}PageInfo`).textContent = `第 ${state.page} / ${pages} 页`;
  $(`${prefix}PrevPage`).disabled = state.page <= 1;
  $(`${prefix}NextPage`).disabled = state.page >= pages;
}

function syncAuditLogControls() {
  $('auditDate').disabled = auditLogState.allHistory;
  $('toggleAuditHistory').textContent = auditLogState.allHistory ? '返回按日查看' : '查看全部历史';
}

function syncNotificationLogControls() {
  $('notificationDate').disabled = notificationEventState.allHistory;
  $('toggleNotificationHistory').textContent = notificationEventState.allHistory ? '返回按日查看' : '查看全部历史';
}

function appendAdminLogDate(params, state, inputId) {
  if (state.allHistory) return '';
  const date = $(inputId).value || utc8TodayInput();
  $(inputId).value = date;
  params.set('date_from', date);
  params.set('date_to', date);
  return date;
}

function paginatedTotal(response, rows) {
  const header = response.headers.get('X-Total-Count');
  if (header === null) return rows.length;
  const raw = Number(header);
  return Number.isFinite(raw) && raw >= 0 ? raw : rows.length;
}

async function loadAuditLogs() {
  if (!$('auditRows')) return;
  syncAuditLogControls();
  const params = new URLSearchParams();
  params.set('limit', String(ADMIN_LOG_PAGE_SIZE));
  params.set('offset', String((auditLogState.page - 1) * ADMIN_LOG_PAGE_SIZE));
  params.set('include_read', $('showReadAudit').checked ? 'true' : 'false');
  const actor = $('auditActor').value.trim();
  const action = $('auditAction').value.trim();
  if (actor) params.set('actor', actor);
  if (action) params.set('action', action);
  const date = appendAdminLogDate(params, auditLogState, 'auditDate');
  const {data: rows, response} = await apiResponse(`/api/admin/audit-logs?${params.toString()}`);
  auditLogState.total = paginatedTotal(response, rows);
  const pages = adminLogPages(auditLogState.total);
  if (auditLogState.page > pages) {
    auditLogState.page = pages;
    return loadAuditLogs();
  }
  const scope = auditLogState.allHistory ? '全部历史' : `${date} 当天`;
  const readScope = $('showReadAudit').checked ? '包含查询/登录' : '不含查询/登录';
  $('auditMeta').textContent = `${scope}共 ${auditLogState.total} 条 · ${readScope}`;
  const tbody = $('auditRows');
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="6">当前筛选条件下暂无审计记录。</td></tr>';
  } else {
    tbody.innerHTML = rows.map((row) => `<tr>
      <td><small>${escapeHtml(formatUtc8(row.created_at))}</small></td><td>${escapeHtml(row.actor)}</td><td>${escapeHtml(row.action)}</td>
      <td>${escapeHtml(row.target_label || row.target_type || '—')}</td><td>${escapeHtml(row.ip || '—')}</td><td>${auditDetailCell(row.detail, row.detail_privileged)}</td>
    </tr>`).join('');
  }
  renderAdminLogPagination('audit', auditLogState);
}

function shortGroupKey(key) {
  if (!key) return '—';
  if (key === 'system' || key === 'direct') return key;
  return key.length > 18 ? `${key.slice(0, 18)}…` : key;
}

function groupTypeText(type) {
  return {system: 'system 出口', direct: 'direct 出口', proxy: '代理出口组'}[type] || type || '—';
}

function renderSchedulerExperiment(data) {
  if (!$('egressExperimentEnabled')) return;
  $('egressExperimentEnabled').checked = Boolean(data.egress_gap_experiment_enabled);
  const grouping = data.grouping || {};
  const groups = grouping.groups || [];
  const violations = grouping.capacity_violations || [];
  const labelWarnings = grouping.label_warnings || [];
  $('schedulerExperimentStatus').innerHTML = [
    `<span class="badge ${data.egress_gap_experiment_enabled ? 'warn' : 'off'}">${data.egress_gap_experiment_enabled ? '实验已开启' : '实验默认关闭'}</span>`,
    `<span class="badge ${grouping.valid ? 'ok' : 'err'}">${grouping.valid ? '分组容量合法' : '存在超限出口组'}</span>`,
    `<span class="badge off">出口组 ${groups.length} 个</span>`,
    '<span class="badge off">每组最多 9 个启用账号</span>',
    '<span class="badge off">retry 窗口不变</span>',
  ].join('');

  const warningHtml = [];
  if (grouping.system_direct_overlap_warning) {
    warningHtml.push(`<div class="guidance-box">${escapeHtml(grouping.system_direct_overlap_message || 'system 与 direct 两组可能共用同一宿主机公网 IP')}</div>`);
  }
  labelWarnings.forEach((warning) => {
    warningHtml.push(`<div class="guidance-box">${escapeHtml(warning.message)}：${escapeHtml((warning.proxy_names || []).join('、'))}</div>`);
  });
  violations.forEach((group) => {
    const names = (group.accounts || []).map((account) => `${account.display_name}#${account.id}`).join('、');
    warningHtml.push(`<div class="guidance-box err">出口组 ${escapeHtml(group.label || shortGroupKey(group.group_key))} 当前 ${escapeHtml(group.account_count)} 人，超过 9 人上限。请调整账号：${escapeHtml(names)}</div>`);
  });
  $('schedulerExperimentWarnings').innerHTML = warningHtml.join('');

  const tbody = $('egressGroupRows');
  if (!groups.length) {
    tbody.innerHTML = '<tr><td colspan="6">当前没有进入实验分组的启用账号；scope=none 账号不显示在这里。</td></tr>';
  } else {
    tbody.innerHTML = groups.map((group) => {
      const names = (group.accounts || []).map((account) => `${escapeHtml(account.display_name)}#${escapeHtml(account.id)}<small>（${escapeHtml(account.scope)}）</small>`).join('<br>');
      const state = group.over_capacity ? '<span class="badge err">超限</span>' : '<span class="badge ok">容量内</span>';
      return `<tr>
        <td>${escapeHtml(groupTypeText(group.group_type))}</td>
        <td>${escapeHtml(group.label || '—')}</td>
        <td><code>${escapeHtml(shortGroupKey(group.group_key))}</code></td>
        <td>${escapeHtml(group.account_count)}</td>
        <td>${names}</td>
        <td>${state}</td>
      </tr>`;
    }).join('');
  }

  const last = data.last_change;
  if (last && last.at) {
    const result = last.replan_result || {};
    const skipped = Object.keys(result.skipped_dates || {}).length;
    const errorText = last.error_category ? `；配置侧错误：${last.error_category}` : '';
    $('schedulerExperimentLastChange').textContent = `最近变更：${formatUtc8(last.at)}，开关=${last.egress_gap_experiment_enabled ? '开启' : '关闭'}，更新 job ${result.updated_jobs || 0} 个，跳过日期 ${skipped} 个${errorText}`;
  } else {
    $('schedulerExperimentLastChange').textContent = '尚无实验开关变更记录。';
  }
}

async function loadSchedulerExperimentSettings() {
  if (!$('egressExperimentEnabled')) return;
  const data = await api('/api/settings/scheduler');
  renderSchedulerExperiment(data);
}

function utc8MinuteOfDay(value) {
  const source = new Date(value);
  if (Number.isNaN(source.getTime())) return null;
  const shifted = new Date(source.getTime() + 8 * 60 * 60 * 1000);
  return shifted.getUTCHours() * 60 + shifted.getUTCMinutes();
}

function schedulerModeText(row) {
  if (row.schedule_mode === 'egress_gap_v1') return '同出口实验';
  if (row.egress_censored_reason === 'after_cutoff') return 'legacy（cutoff 回退）';
  return 'legacy';
}

function schedulerGroupText(row) {
  if (row.schedule_mode !== 'egress_gap_v1') return '—';
  return `${groupTypeText(row.egress_group_type)} ${shortGroupKey(row.egress_group_key)} / 第 ${row.egress_group_position || '?'} 位`;
}

function schedulerGapText(row) {
  if (row.schedule_mode !== 'egress_gap_v1') return row.slot_valid ? '分钟格' : '—';
  if ((row.egress_group_position || 0) <= 1) return `起点 +${row.egress_jitter_seconds || 0}s`;
  return `+${row.egress_gap_minutes || 0}m +${row.egress_jitter_seconds || 0}s`;
}

function schedulerNoAutoRetry(row) {
  const minute = utc8MinuteOfDay(row.scheduled_at);
  return row.wave === 'first' && row.schedule_mode === 'egress_gap_v1' && minute !== null && minute > 8 * 60 + 30;
}

async function loadSchedulerStatus() {
  if (!$('schedulerRows')) return;
  const data = await api('/api/admin/scheduler');
  const statusText = {
    pending: '待执行', queued: '执行中', succeeded: '成功', failed_final: '最终失败',
    retry_scheduled: '已安排重试', skipped: '已跳过',
  };
  const waveText = {first: '第一波', retry: '重试'};
  if ($('nextRunAt')) $('nextRunAt').textContent = data.next_run_at ? formatUtc8(data.next_run_at) : '暂无待执行调度';
  $('schedulerSummary').innerHTML = [
    `<span class="badge ${data.running ? 'ok' : 'err'}">${data.running ? '调度器运行中' : '调度器未运行'}</span>`,
    `<span class="badge off">时区 ${escapeHtml(data.timezone)}</span>`,
    `<span class="badge off">待发邮件 ${escapeHtml(data.pending_notifications)}</span>`,
    data.next_run_at ? `<span class="badge warn">下次预计执行（UTC+8）：${escapeHtml(formatUtc8(data.next_run_at))}</span>` : '<span class="badge off">暂无待执行调度</span>',
    data.jobs_truncated ? '<span class="badge warn">调度列表已截断，仅显示前 100 条</span>' : '',
    data.last_error ? `<span class="badge err">错误 ${escapeHtml(data.last_error)}</span>` : '',
  ].join('');
  const rows = data.jobs || [];
  if (!rows.length) {
    $('schedulerRows').innerHTML = '<tr><td colspan="8">当前没有待执行调度；服务会自动规划下一波。</td></tr>';
    return;
  }
  $('schedulerRows').innerHTML = rows.map((row) => {
    const state = statusText[row.status] || row.status;
    const cls = row.status === 'succeeded' ? 'ok' : row.status === 'failed_final' || row.status === 'skipped' ? 'err' : row.status === 'retry_scheduled' ? 'warn' : 'off';
    const result = [row.result_status, row.result_error_type].filter(Boolean).join(' / ');
    const noRetry = schedulerNoAutoRetry(row) ? '<br><span class="badge warn">无自动重试</span>' : '';
    return `<tr>
      <td>${escapeHtml(waveText[row.wave] || row.wave)}</td>
      <td>${escapeHtml(row.display_name)}</td>
      <td><small>${escapeHtml(formatUtc8(row.scheduled_at))}</small></td>
      <td>${escapeHtml(schedulerModeText(row))}</td>
      <td><small>${escapeHtml(schedulerGroupText(row))}</small></td>
      <td><small>${escapeHtml(schedulerGapText(row))}</small></td>
      <td><span class="badge ${cls}">${escapeHtml(state)}</span>${noRetry}</td>
      <td><small>${escapeHtml(result || '—')}</small></td>
    </tr>`;
  }).join('');
}

const NOTIFICATION_EVENT_LABELS = {
  failure: '失败',
  captcha: '验证码',
  credential_expired: '凭据失效/重新授权',
  success: '成功',
  test: '测试邮件',
  digest: '手动日报',
};
const NOTIFICATION_STATUS_LABELS = {
  pending: '待投递',
  sent: '已发送',
  failed: '失败',
};

async function loadNotificationAccountOptions() {
  const select = $('notificationAccountFilter');
  if (!select) return;
  const previous = select.value;
  const rows = await api('/api/accounts');
  select.innerHTML = '<option value="">全部账号</option><option value="0">系统/管理员</option>' + rows.map((account) =>
    `<option value="${account.id}">${escapeHtml(account.display_name)}</option>`).join('');
  if (previous && Array.from(select.options).some((option) => option.value === previous)) select.value = previous;
}

async function loadNotificationEvents() {
  if (!$('notificationEventRows')) return;
  syncNotificationLogControls();
  const params = new URLSearchParams();
  params.set('limit', String(ADMIN_LOG_PAGE_SIZE));
  params.set('offset', String((notificationEventState.page - 1) * ADMIN_LOG_PAGE_SIZE));
  const accountID = $('notificationAccountFilter').value;
  const eventType = $('notificationEventTypeFilter').value;
  const status = $('notificationStatusFilter').value;
  if (accountID !== '') params.set('account_id', accountID);
  if (eventType) params.set('event_type', eventType);
  if (status) params.set('status', status);
  const date = appendAdminLogDate(params, notificationEventState, 'notificationDate');
  const {data: rows, response} = await apiResponse(`/api/admin/notification-events?${params.toString()}`);
  notificationEventState.total = paginatedTotal(response, rows);
  const pages = adminLogPages(notificationEventState.total);
  if (notificationEventState.page > pages) {
    notificationEventState.page = pages;
    return loadNotificationEvents();
  }
  const scope = notificationEventState.allHistory ? '全部历史' : `${date} 当天`;
  $('notificationMeta').textContent = `${scope}共 ${notificationEventState.total} 条`;
  const tbody = $('notificationEventRows');
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="6">当前筛选条件下暂无通知记录。</td></tr>';
  } else {
    tbody.innerHTML = rows.map((row) => {
      const accountText = row.account_display_name || (row.account_id ? `账号 #${row.account_id}` : '系统/管理员');
      const eventText = NOTIFICATION_EVENT_LABELS[row.event_type] || row.event_type;
      const statusText = NOTIFICATION_STATUS_LABELS[row.status] || row.status;
      return `<tr>
        <td><small>${escapeHtml(formatUtc8(row.created_at))}</small></td>
        <td>${escapeHtml(accountText)}</td>
        <td>${escapeHtml(eventText)}</td>
        <td>${escapeHtml(row.recipient)}</td>
        <td><span class="badge ${row.status === 'sent' ? 'ok' : row.status === 'failed' ? 'err' : 'off'}">${escapeHtml(statusText)}</span></td>
        <td>${collapsibleText(row.error_message_safe || '', 90)}</td>
      </tr>`;
    }).join('');
  }
  renderAdminLogPagination('notification', notificationEventState);
}

async function loadAuditLogsSafely() {
  try { await loadAuditLogs(); } catch (error) { toast(error.message, 'error'); }
}

async function loadNotificationEventsSafely() {
  try { await loadNotificationEvents(); } catch (error) { toast(error.message, 'error'); }
}

async function applyAuditLogFilters() {
  auditLogState.page = 1;
  await loadAuditLogsSafely();
}

async function resetAuditLogFilters() {
  auditLogState.page = 1;
  auditLogState.allHistory = false;
  $('auditDate').value = utc8TodayInput();
  $('auditActor').value = '';
  $('auditAction').value = '';
  $('showReadAudit').checked = false;
  await loadAuditLogsSafely();
}

async function toggleAuditLogHistory() {
  auditLogState.allHistory = !auditLogState.allHistory;
  auditLogState.page = 1;
  await loadAuditLogsSafely();
}

async function changeAuditLogPage(delta) {
  auditLogState.page = Math.max(1, auditLogState.page + delta);
  await loadAuditLogsSafely();
}

async function applyNotificationLogFilters() {
  notificationEventState.page = 1;
  await loadNotificationEventsSafely();
}

async function resetNotificationLogFilters() {
  notificationEventState.page = 1;
  notificationEventState.allHistory = false;
  $('notificationDate').value = utc8TodayInput();
  $('notificationAccountFilter').value = '';
  $('notificationEventTypeFilter').value = '';
  $('notificationStatusFilter').value = '';
  await loadNotificationEventsSafely();
}

async function toggleNotificationLogHistory() {
  notificationEventState.allHistory = !notificationEventState.allHistory;
  notificationEventState.page = 1;
  await loadNotificationEventsSafely();
}

async function changeNotificationLogPage(delta) {
  notificationEventState.page = Math.max(1, notificationEventState.page + delta);
  await loadNotificationEventsSafely();
}

const LOG_TYPE_LABELS = {
  run_records: '签到运行',
  audit_logs: '行为审计',
  audit_logs_privileged: '高权限审计详情',
  notification_events: '通知记录',
  schedule_jobs: '调度任务',
  login_sessions: '扫码会话',
  plugin_diagnostics: '插件诊断',
  plugin_observations: '插件运维观测',
  plugin_debug_transcripts: '插件调试 transcript',
};

function selectedLogTypes() {
  return Array.from(document.querySelectorAll('.logTypeItem:checked')).map((input) => input.value);
}

const HIGH_PRIVILEGE_LOG_TYPES = new Set(['audit_logs_privileged', 'plugin_debug_transcripts']);

function regularLogTypeInputs() {
  return Array.from(document.querySelectorAll('.logTypeItem')).filter((input) => !HIGH_PRIVILEGE_LOG_TYPES.has(input.value));
}

function syncLogTypeAllState() {
  const all = $('logTypeAll');
  if (!all) return;
  const items = regularLogTypeInputs();
  all.checked = items.length > 0 && items.every((input) => input.checked);
}

function updateLogTokenControls() {
  if (!$('logTokenExpirePreset')) return;
  const customExpiry = $('logTokenExpirePreset').value === 'custom';
  $('logTokenExpireCustom').disabled = !customExpiry;
  const customDates = $('logTokenDateMode').value === 'custom';
  $('logTokenDateFrom').disabled = !customDates;
  $('logTokenDateTo').disabled = !customDates;
}

function logTokenState(token) {
  if (token.revoked_at) return ['已撤销', 'err'];
  if (token.usage_limit > 0 && token.use_count >= token.usage_limit) return ['已用完', 'off'];
  const expires = new Date(token.expires_at);
  if (!Number.isNaN(expires.getTime()) && expires.getTime() <= Date.now()) return ['已过期', 'err'];
  return ['有效', 'ok'];
}

function logTokenScopeText(token) {
  const types = (token.log_types || []).map((type) => escapeHtml(LOG_TYPE_LABELS[type] || type)).join('、');
  const dates = token.date_from && token.date_to ? `${token.date_from} 至 ${token.date_to}` : '全部日期';
  return `${types}<br><small>${escapeHtml(dates)}</small>`;
}

async function loadLogTokens() {
  if (!$('logTokenRows')) return;
  const rows = await api('/api/admin/log-access-tokens');
  const tbody = $('logTokenRows');
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="7">还没有日志访问令牌。</td></tr>';
    return;
  }
  tbody.innerHTML = rows.map((token) => {
    const [state, cls] = logTokenState(token);
    const usage = token.usage_limit === 0 ? `${token.use_count}/不限` : `${token.use_count}/${token.usage_limit}`;
    const canRevoke = state === '有效';
    return `<tr>
      <td><strong>${escapeHtml(token.name)}</strong><br><small>创建者：${escapeHtml(token.created_by)} · ${escapeHtml(formatUtc8(token.created_at))}</small></td>
      <td><code>${escapeHtml(token.token_prefix)}…</code></td>
      <td><small>${escapeHtml(formatUtc8(token.expires_at))}</small></td>
      <td>${escapeHtml(usage)}</td>
      <td>${logTokenScopeText(token)}</td>
      <td><span class="badge ${cls}">${escapeHtml(state)}</span></td>
      <td>${canRevoke ? `<button class="small danger" onclick="revokeLogToken(${token.id})">撤销</button>` : ''}</td>
    </tr>`;
  }).join('');
}

window.revokeLogToken = async function revokeLogToken(id) {
  if (!confirm('确认撤销这个日志访问令牌？撤销后使用该 token 的 agent 将立即无法继续查询。')) return;
  try {
    await api(`/api/admin/log-access-tokens/${id}/revoke`, {method: 'POST', body: '{}'});
    toast('日志访问令牌已撤销', 'success');
    await loadLogTokens();
  } catch (error) { toast(error.message, 'error'); }
};

async function copyCreatedLogToken() {
  await copyTextarea($('createdLogToken'), '令牌已复制。请只交给受信任的运维 agent。');
}

async function copyCreatedLogBriefing() {
  await copyTextarea($('createdLogBriefing'), '使用说明已复制（含令牌，整块按秘密处理）。');
}

function resetLogTokenFormState() {
  updateLogTokenControls();
  syncLogTypeAllState();
}

function buildLogTokenBriefing(created) {
  const origin = window.location.origin;
  const types = (created.log_types || []).map((type) => LOG_TYPE_LABELS[type] || type).join('、');
  const dates = created.date_from && created.date_to ? `${created.date_from} 至 ${created.date_to}` : '全部日期';
  const usage = created.usage_limit === 0 ? '有效期内不限次数' : `最多 ${created.usage_limit} 次成功查询`;
  return [
    '【mhy-signin 日志查询令牌与使用说明】',
    '',
    '1. 先读公开服务发现文档（无需认证，含完整接口说明与最新公告）：',
    `   curl ${origin}/api/agent`,
    `   Markdown 版本：${origin}/api/agent/guide.md`,
    '',
    '2. 查询日志（types 省略时默认查询本令牌授权的全部类型）：',
    `   curl -H "Authorization: Bearer ${created.token}" "${origin}/api/agent/logs"`,
    '',
    '3. 完整导出/翻页：首轮可先合并查询；若 results.<类型>.truncated=true，再对该类型显式单类型查询，并携带 before_id=<上一页 next_before_id> 逐页翻取，直到 truncated=false。每次翻页都会消耗一次使用次数，请确认本令牌次数预算足够。',
    '',
    '4. 本令牌授权范围：',
    `   - 日志类型：${types}`,
    `   - 日期范围：${dates}`,
    `   - 有效期至：${created.expires_at}（UTC）`,
    `   - 使用次数：${usage}`,
    '',
    '5. 安全规则：',
    '   - 令牌是秘密，只能放在 Authorization: Bearer 请求头中，不得放入 URL、日志、截图、issue 或 PR；',
    '   - 仅在 HTTPS 上使用；',
    ...((created.log_types || []).includes('audit_logs_privileged') ? ['   - 本令牌包含高权限审计详情权限：公开访问地址等非秘密配置原值可见；只允许交给当前配置排障所需的受信任 agent。'] : []),
    ...((created.log_types || []).includes('plugin_debug_transcripts') ? ['   - 本令牌包含高风险插件调试 transcript 权限：上游原始回执、设备标识和挑战材料可见；只允许交给当前开发排查所需的受信任 agent。'] : []),
    '   - 令牌过期、被撤销或次数用尽后接口返回 401，请联系管理员重新申请。',
  ].join('\n');
}

async function copyTextarea(input, okMessage) {
  if (!input || !input.value) return;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(input.value);
    } else {
      input.focus();
      input.select();
      document.execCommand('copy');
      input.blur();
    }
    toast(okMessage, 'success');
  } catch {
    input.focus();
    input.select();
    toast('自动复制失败，请手动复制选中文本', 'error');
  }
}

let editingAnnouncementId = null;

async function loadAgentAnnouncements() {
  if (!$('announcementRows')) return;
  const rows = await api('/api/admin/agent-announcements');
  const tbody = $('announcementRows');
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="4">当前没有公告。</td></tr>';
    return;
  }
  tbody.innerHTML = rows.map((item) => `<tr>
    <td><strong>${escapeHtml(item.title)}</strong></td>
    <td><small>${escapeHtml(item.body).replace(/\n/g, '<br>')}</small></td>
    <td><small>${escapeHtml(formatUtc8(item.created_at))}${item.updated_at !== item.created_at ? `<br>更新：${escapeHtml(formatUtc8(item.updated_at))}` : ''}</small></td>
    <td>
      <button class="small secondary" onclick="editAgentAnnouncement(${item.id})">编辑</button>
      <button class="small danger" onclick="deleteAgentAnnouncement(${item.id})">删除</button>
    </td>
  </tr>`).join('');
  window.announcementCache = rows;
}

function resetAnnouncementForm() {
  editingAnnouncementId = null;
  $('announcementTitle').value = '';
  $('announcementBody').value = '';
  $('announcementSubmit').textContent = '发布公告';
  $('announcementCancelEdit').classList.add('hidden');
}

window.editAgentAnnouncement = function editAgentAnnouncement(id) {
  const item = (window.announcementCache || []).find((row) => row.id === id);
  if (!item) return;
  editingAnnouncementId = id;
  $('announcementTitle').value = item.title;
  $('announcementBody').value = item.body;
  $('announcementSubmit').textContent = '保存公告修改';
  $('announcementCancelEdit').classList.remove('hidden');
  $('announcementTitle').focus();
};

window.deleteAgentAnnouncement = async function deleteAgentAnnouncement(id) {
  if (!confirm('确认删除这条公告？删除后公开发现页立即不再展示。')) return;
  try {
    await api(`/api/admin/agent-announcements/${id}`, {method: 'DELETE', body: '{}'});
    toast('公告已删除', 'success');
    if (editingAnnouncementId === id) resetAnnouncementForm();
    await loadAgentAnnouncements();
  } catch (error) { toast(error.message, 'error'); }
};

function renderUsers(users) {
  const tbody = $('userRows');
  const archivedTbody = $('archivedUserRows');
  const activeUsers = users.filter((user) => !user.archived_at);
  const archivedUsers = users.filter((user) => Boolean(user.archived_at));
  if (!activeUsers.length) {
    tbody.innerHTML = '<tr><td colspan="5">还没有未归档的登录用户。</td></tr>';
  } else {
    tbody.innerHTML = activeUsers.map((user) => {
      const status = `<span class="badge ${user.enabled ? 'ok' : 'err'}">${user.enabled ? '启用' : '停用'}</span>`;
      const actions = `<details class="row-actions-menu">
          <summary>操作</summary>
          <div class="row-actions-items">
            <button class="small secondary" onclick="toggleUser(${user.id}, ${user.enabled ? 'false' : 'true'})">${user.enabled ? '停用' : '启用'}</button>
            <button class="small secondary" onclick="setUserRole(${user.id}, '${user.role === 'admin' ? 'user' : 'admin'}')">${user.role === 'admin' ? '降为用户' : '设为管理员'}</button>
            <button class="small secondary" onclick="resetUserPassword(${user.id})">重置密码</button>
            <button class="small danger" onclick="archiveUser(${user.id})">归档删除</button>
          </div>
        </details>`;
      return `<tr>
        <td><strong>${escapeHtml(user.username)}</strong></td>
        <td><span class="badge ${user.role === 'admin' ? 'warn' : 'off'}">${user.role === 'admin' ? '管理员' : '用户'}</span></td>
        <td>${status}</td>
        <td><small>${escapeHtml(user.last_login_at ? formatUtc8(user.last_login_at) : '从未登录')}</small></td>
        <td>${actions}</td>
      </tr>`;
    }).join('');
  }
  $('archivedUserCount').textContent = String(archivedUsers.length);
  if (!archivedUsers.length) {
    archivedTbody.innerHTML = '<tr><td colspan="4">没有已归档用户。</td></tr>';
    return;
  }
  archivedTbody.innerHTML = archivedUsers.map((user) => `<tr>
    <td><strong>${escapeHtml(user.username)}</strong></td>
    <td><span class="badge ${user.role === 'admin' ? 'warn' : 'off'}">${user.role === 'admin' ? '管理员' : '用户'}</span></td>
    <td><small>${escapeHtml(formatUtc8(user.archived_at))}</small></td>
    <td><small>${escapeHtml(user.last_login_at ? formatUtc8(user.last_login_at) : '从未登录')}</small></td>
  </tr>`).join('');
}

async function loadUsers() {
  const users = await api('/api/admin/users');
  renderUsers(users);
}

window.toggleUser = async function toggleUser(id, enabled) {
  try {
    await api(`/api/admin/users/${id}`, {method: 'PATCH', body: JSON.stringify({enabled})});
    toast(enabled ? '用户已启用' : '用户已停用', 'success');
    await loadUsers();
  } catch (error) { toast(error.message, 'error'); }
};

window.setUserRole = async function setUserRole(id, role) {
  try {
    await api(`/api/admin/users/${id}`, {method: 'PATCH', body: JSON.stringify({role})});
    toast('用户角色已更新', 'success');
    await loadUsers();
  } catch (error) { toast(error.message, 'error'); }
};

window.archiveUser = async function archiveUser(id) {
  if (!confirm('确定归档删除该用户吗？用户记录会保留为审计归档，用户名会改为带用户 id 的归档名并释放原用户名；归档后不能登录，也不能通过 WebUI 恢复或物理删除。')) return;
  try {
    await api(`/api/admin/users/${id}`, {method: 'PATCH', body: JSON.stringify({archived: true})});
    toast('用户已归档删除，原用户名已释放', 'success');
    await loadUsers();
  } catch (error) { toast(error.message, 'error'); }
};

window.resetUserPassword = async function resetUserPassword(id) {
  const password = prompt('输入新密码（至少 8 位）。输入内容只会提交到服务端，不会回显。');
  if (!password) return;
  try {
    await api(`/api/admin/users/${id}`, {method: 'PATCH', body: JSON.stringify({password})});
    toast('密码已重置', 'success');
    await loadUsers();
  } catch (error) { toast(error.message, 'error'); }
};

function proxyEndpointText(proxy) {
  return `${proxy.scheme}://${proxy.host}:${proxy.port}`;
}

function proxyLastTestHtml(proxy) {
  if (!proxy.last_test_at) return '<span class="badge off">未测试</span>';
  const cls = proxy.last_test_ok ? 'ok' : 'err';
  const text = proxy.last_test_ok ? '可用' : '失败';
  const error = proxy.last_test_error_safe ? `<br><small class="proxy-test-error">${escapeHtml(proxy.last_test_error_safe)}</small>` : '';
  return `<span class="badge ${cls}">${text}</span><br><small>${escapeHtml(formatUtc8(proxy.last_test_at))}</small>${error}`;
}

function renderAdminProxies(rows) {
  const tbody = $('proxyRows');
  if (!tbody) return;
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="8">还没有代理。添加后，普通用户才能在账号代理配置中选择。</td></tr>';
    return;
  }
  tbody.innerHTML = rows.map((proxy) => {
    const auth = proxy.username ? `用户 ${escapeHtml(proxy.username)}${proxy.has_password ? ' + 密码' : '（无密码）'}` : '无认证';
    const status = `<span class="badge ${proxy.enabled ? 'ok' : 'err'}">${proxy.enabled ? '启用' : '停用'}</span>`;
    const counts = proxy.binding_counts || {};
    const sessionPrepWarning = counts.session_prep_non_proxy ? `<br><span class="badge warn">session_prep 异常 ${escapeHtml(counts.session_prep_non_proxy)}</span>` : '';
    const binding = `BBS ${escapeHtml(counts.bbs || 0)}<br>game.cn ${escapeHtml(counts.game_cn || 0)}<br>session_prep ${escapeHtml(counts.session_prep || 0)}${sessionPrepWarning}`;
    const inUse = Number(proxy.binding_count || 0) > 0;
    const inUseTitle = inUse ? '仍被账号绑定，不能停用或删除；请先调整账号代理配置' : '';
    const disableToggle = inUse && proxy.enabled ? ' disabled' : '';
    const disableDelete = inUse ? ' disabled' : '';
    const actions = `<details class="row-actions-menu">
      <summary>操作</summary>
      <div class="row-actions-items">
        <button class="small secondary" onclick="testProxy(${proxy.id})">测试连通性</button>
        <button class="small secondary" onclick="editProxy(${proxy.id})">编辑</button>
        <button class="small secondary" title="${escapeHtml(inUseTitle)}" onclick="toggleProxy(${proxy.id}, ${proxy.enabled ? 'false' : 'true'})"${disableToggle}>${proxy.enabled ? '停用' : '启用'}</button>
        <button class="small danger" title="${escapeHtml(inUseTitle)}" onclick="deleteProxy(${proxy.id})"${disableDelete}>删除</button>
      </div>
    </details>`;
    return `<tr>
      <td><strong>${escapeHtml(proxy.name)}</strong><br><small>#${proxy.id}</small></td>
      <td><span class="proxy-endpoint">${escapeHtml(proxyEndpointText(proxy))}</span></td>
      <td>${escapeHtml(proxy.egress_group_label || '—')}</td>
      <td><small>${binding}</small></td>
      <td>${auth}</td>
      <td>${status}</td>
      <td>${proxyLastTestHtml(proxy)}</td>
      <td>${actions}</td>
    </tr>`;
  }).join('');
}

async function loadAdminProxies() {
  if (!hasAdminUi() || currentRole !== 'admin' || !$('proxyRows')) return;
  adminProxies = await api('/api/admin/proxies');
  renderAdminProxies(adminProxies);
  fillBulkProxySelects();
}

function fillBulkProxySelects() {
  for (const prefix of ['bulkBbs', 'bulkGame']) {
    const select = $(`${prefix}Proxy`);
    if (!select) continue;
    const previous = select.value;
    select.innerHTML = adminProxies.map((proxy) => `<option value="${proxy.id}"${proxy.enabled ? '' : ' disabled'}>${escapeHtml(proxy.name)}${proxy.enabled ? '' : '（已停用）'}</option>`).join('');
    if (previous && Array.from(select.options).some((option) => option.value === previous && !option.disabled)) select.value = previous;
  }
}

function bulkModuleConfigText(config) {
  if (!config) return '—';
  const modeText = {system: 'system', direct: 'direct', proxy: 'proxy'}[config.mode] || config.mode || 'system';
  if (config.mode === 'proxy') {
    const policy = config.failure_policy === 'fail_closed' ? '失败停止' : '失败回退直连';
    return `proxy：${config.proxy_name || `#${config.proxy_id || '?'}`}（${policy}）`;
  }
  return modeText;
}

function bulkGroupText(row) {
  if (!row.group_key) return row.effective_scope === 'none' ? 'scope=none（legacy）' : '未进入启用分组';
  const label = row.group_label ? `「${row.group_label}」` : shortGroupKey(row.group_key);
  return `${groupTypeText(row.group_type)} ${label}`;
}

function visibleBulkAssignmentRows() {
  const query = ($('bulkAccountSearch')?.value || '').trim().toLowerCase();
  const onlyEnabled = Boolean($('bulkOnlyEnabled')?.checked);
  return bulkProxyAssignmentRows.filter((row) => {
    if (onlyEnabled && !row.enabled) return false;
    if (query && !String(row.display_name || '').toLowerCase().includes(query)) return false;
    return true;
  });
}

function updateBulkSelectionMeta() {
  if (!$('bulkSelectionMeta')) return;
  $('bulkSelectionMeta').textContent = `已选择 ${bulkSelectedAccountIds.size} 个账号；全选/清空只作用于当前筛选可见行（当前可见 ${visibleBulkAssignmentRows().length} 行）。`;
}

function renderBulkProxyAssignments() {
  const tbody = $('bulkAssignmentRows');
  if (!tbody) return;
  const rows = visibleBulkAssignmentRows();
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="8">当前筛选条件下没有账号。</td></tr>';
  } else {
    tbody.innerHTML = rows.map((row) => {
      const bbs = row.bbs || {};
      const game = row['game.cn'] || {};
      const sessionPrep = row.session_prep || {};
      const anomalies = [];
      if (bbs.invalid) anomalies.push('BBS 代理无效/停用');
      if (game.invalid) anomalies.push('game.cn 代理无效/停用');
      if (sessionPrep.exists && sessionPrep.mode_anomaly) anomalies.push('session_prep 异常绑定需 DBA 清理');
      if (sessionPrep.proxy_missing) anomalies.push('session_prep 引用缺失代理');
      const anomalyHtml = anomalies.length ? `<span class="badge warn">${escapeHtml(anomalies.join('；'))}</span>` : '<span class="badge ok">无</span>';
      return `<tr>
        <td><input type="checkbox" aria-label="选择 ${escapeHtml(row.display_name)}"${bulkSelectedAccountIds.has(row.account_id) ? ' checked' : ''} onchange="toggleBulkAccountSelection(${row.account_id}, this.checked)"></td>
        <td><strong>${escapeHtml(row.display_name)}</strong><br><small>#${row.account_id}</small></td>
        <td><span class="badge ${row.enabled ? 'ok' : 'off'}">${row.enabled ? '启用' : '禁用'}</span></td>
        <td>${escapeHtml(row.effective_scope || 'none')}</td>
        <td><small>${escapeHtml(bulkGroupText(row))}</small></td>
        <td><small>${escapeHtml(bulkModuleConfigText(bbs))}${bbs.invalid ? '；无效' : ''}</small></td>
        <td><small>${escapeHtml(bulkModuleConfigText(game))}${game.invalid ? '；无效' : ''}</small></td>
        <td>${anomalyHtml}</td>
      </tr>`;
    }).join('');
  }
  updateBulkSelectionMeta();
}

async function loadBulkProxyAssignments() {
  if (!hasAdminUi() || currentRole !== 'admin' || !$('bulkAssignmentRows')) return;
  bulkProxyAssignmentRows = await api('/api/admin/accounts/proxy-assignments');
  const existing = new Set(bulkProxyAssignmentRows.map((row) => row.account_id));
  Array.from(bulkSelectedAccountIds).forEach((id) => { if (!existing.has(id)) bulkSelectedAccountIds.delete(id); });
  renderBulkProxyAssignments();
}

window.toggleBulkAccountSelection = function toggleBulkAccountSelection(id, selected) {
  if (selected) bulkSelectedAccountIds.add(id);
  else bulkSelectedAccountIds.delete(id);
  updateBulkSelectionMeta();
};

function setBulkSelectionForVisible(selected) {
  visibleBulkAssignmentRows().forEach((row) => {
    if (selected) bulkSelectedAccountIds.add(row.account_id);
    else bulkSelectedAccountIds.delete(row.account_id);
  });
  renderBulkProxyAssignments();
}

function syncBulkModuleControls(prefix) {
  if (!$(`${prefix}Apply`)) return;
  const apply = checked(`${prefix}Apply`);
  const mode = $(`${prefix}Mode`)?.value || 'system';
  if ($(`${prefix}Mode`)) $(`${prefix}Mode`).disabled = !apply;
  if ($(`${prefix}Proxy`)) $(`${prefix}Proxy`).disabled = !apply || mode !== 'proxy';
  if ($(`${prefix}FailurePolicy`)) $(`${prefix}FailurePolicy`).disabled = !apply || mode !== 'proxy';
}

function collectBulkAssignmentPayload() {
  const accountIDs = Array.from(bulkSelectedAccountIds);
  if (!accountIDs.length) return {error: '请至少选择一个账号'};
  const assignments = {};
  const modules = [];
  const moduleSpecs = [
    ['bulkBbs', 'bbs', '米游社社区签到'],
    ['bulkGame', 'game.cn', '国服游戏签到'],
  ];
  for (const [prefix, kind, label] of moduleSpecs) {
    if (!checked(`${prefix}Apply`)) continue;
    const mode = $(`${prefix}Mode`).value;
    const item = {mode};
    if (mode === 'proxy') {
      const proxyID = Number($(`${prefix}Proxy`).value || 0);
      const failurePolicy = $(`${prefix}FailurePolicy`).value;
      if (!proxyID) return {error: `${label} 使用显式代理时必须选择代理`};
      if (!failurePolicy) return {error: `${label} 使用显式代理时必须显式选择 failure_policy`};
      item.proxy_id = proxyID;
      item.failure_policy = failurePolicy;
    } else if ($(`${prefix}FailurePolicy`).value) {
      item.failure_policy = $(`${prefix}FailurePolicy`).value;
    }
    assignments[kind] = item;
    modules.push({kind, label, item});
  }
  if (!modules.length) return {error: '请至少选择一个要应用的模块'};
  return {accountIDs, assignments, modules};
}

function resetProxyForm() {
  if (!$('proxyForm')) return;
  $('proxyForm').reset();
  $('proxyId').value = '';
  $('proxyEnabled').checked = true;
  $('proxyEgressGroupLabel').value = '';
  $('proxyPassword').placeholder = '编辑时留空表示不修改';
  $('proxyClearPassword').checked = false;
  $('proxyClearPasswordLabel').classList.add('hidden');
  $('saveProxyBtn').textContent = '添加代理';
  $('cancelProxyEdit').classList.add('hidden');
}

window.editProxy = function editProxy(id) {
  const proxy = adminProxies.find((item) => item.id === id);
  if (!proxy) return;
  $('proxyId').value = proxy.id;
  $('proxyName').value = proxy.name;
  $('proxyScheme').value = proxy.scheme;
  $('proxyHost').value = proxy.host;
  $('proxyPort').value = proxy.port;
  $('proxyUsername').value = proxy.username || '';
  $('proxyEgressGroupLabel').value = proxy.egress_group_label || '';
  $('proxyPassword').value = '';
  $('proxyPassword').placeholder = proxy.has_password ? '留空表示不修改；可勾选清除已保存密码' : '留空表示不设置密码';
  $('proxyEnabled').checked = proxy.enabled;
  $('proxyClearPassword').checked = false;
  $('proxyClearPasswordLabel').classList.toggle('hidden', !proxy.has_password);
  $('saveProxyBtn').textContent = '保存代理修改';
  $('cancelProxyEdit').classList.remove('hidden');
  $('proxyName').focus();
};

window.toggleProxy = async function toggleProxy(id, enabled) {
  try {
    await api(`/api/admin/proxies/${id}`, {method: 'PATCH', body: JSON.stringify({enabled})});
    toast(enabled ? '代理已启用，账号现在可以选择它' : '代理已停用', 'success');
    await loadAdminProxies();
  } catch (error) { toast(error.message, 'error'); }
};

window.deleteProxy = async function deleteProxy(id) {
  const proxy = adminProxies.find((item) => item.id === id);
  if (!confirm(`确定删除代理「${proxy ? proxy.name : id}」吗？如果仍有账号绑定，服务端会拒绝删除。`)) return;
  try {
    await api(`/api/admin/proxies/${id}`, {method: 'DELETE'});
    toast('代理已删除', 'success');
    if ($('proxyId') && Number($('proxyId').value) === id) resetProxyForm();
    await loadAdminProxies();
  } catch (error) { toast(error.message, 'error'); }
};

function renderProxyTestResult(data) {
  const box = $('proxyTestResult');
  if (!box) return;
  const rows = Array.isArray(data.results) ? data.results : [];
  box.innerHTML = `<strong>连通性测试${data.ok ? '通过' : '失败'}</strong><ul>${rows.map((item) => {
    const status = item.ok ? `<span class="badge ok">HTTP ${escapeHtml(item.status_code || '')}</span>` : `<span class="badge err">失败</span>`;
    const error = item.error_safe ? `<br><span class="proxy-test-error">${escapeHtml(item.error_safe)}</span>` : '';
    return `<li>${status} ${escapeHtml(item.label || item.kind)}（${escapeHtml(item.host || '')}） · ${escapeHtml(item.duration_ms)}ms${error}</li>`;
  }).join('')}</ul>`;
  box.classList.remove('hidden');
}

window.testProxy = async function testProxy(id) {
  try {
    const data = await api(`/api/admin/proxies/${id}/test`, {method: 'POST', body: JSON.stringify({kind: 'both'})});
    renderProxyTestResult(data);
    toast(data.ok ? '代理连通性测试通过' : '代理连通性测试失败，请查看页面中的安全错误摘要', data.ok ? 'success' : 'error');
    await loadAdminProxies();
  } catch (error) { toast(error.message, 'error'); }
};


let qrTimer = null;
const qrPollInFlight = new Set();
const qrAutoPatchStarted = new Set();
const qrPendingEnableAccounts = new Set();

function qrBeforeUnloadHandler(event) {
  if (!qrPendingEnableAccounts.size) return;
  event.preventDefault();
  event.returnValue = '';
}

function armQRPendingEnable(accountID) {
  if (!accountID) return;
  qrPendingEnableAccounts.add(Number(accountID));
  window.addEventListener('beforeunload', qrBeforeUnloadHandler);
}

function clearQRPendingEnable(accountID) {
  qrPendingEnableAccounts.delete(Number(accountID));
  if (!qrPendingEnableAccounts.size) window.removeEventListener('beforeunload', qrBeforeUnloadHandler);
}

function closeQREnableFailedModal() {
  if ($('qrEnableFailedModal')) $('qrEnableFailedModal').classList.add('hidden');
}

function qrUIDText(uid) {
  return uid ? `（UID：${uid}，请核对）` : '（UID 请核对）';
}

function enterQRCreatedEditRecovery(accountID, displayName, reason) {
  $('accountId').value = String(accountID);
  $('qrEnableFailedAck').dataset.accountId = String(accountID);
  setCredentialEditMode(true);
  $('accountFormTitle').textContent = `编辑账号：${displayName}`;
  editSnapshot = null;
  $('qrEnableFailedMessage').textContent = `账号已创建但未启用，不会自动签到。启用/配置保存失败原因：${reason}。凭据已保存，不会丢失；请返回编辑检查容量或配置后点击“保存修改”。`;
  $('qrEnableFailedModal').classList.remove('hidden');
  showFormFeedback(`扫码授权成功，但账号尚未启用：${reason}。请在弹窗中选择下一步。`, 'error');
}

function buildQRAutoPatchPayload(context) {
  const settingsPayload = {
    display_name: $('displayName').value.trim() || context.displayName,
    enabled: checked('accountEnabled'),
    task_config: buildTaskConfig(),
    proxy_assignments: buildProxyAssignments(),
    notify_email_enabled: checked('notifyEnabled'),
    notify_email: valueOrUndefined('notifyEmail'),
    notify_on_failure: checked('notifyFailure'),
    notify_on_captcha: checked('notifyCaptcha'),
    notify_on_credential_expired: checked('notifyCredential'),
    notify_on_success: checked('notifySuccess'),
  };
  if (!settingsPayload.notify_email) delete settingsPayload.notify_email;
  return settingsPayload;
}

async function handleQRCreatedAccount(sessionID, data, context) {
  $('qrPanel').classList.add('hidden');
  if (!data.account_id) {
    showFormFeedback(`扫码已确认，但账号写入失败：${data.message || '未知错误'}。当前表单配置已保留，请重新扫码或改用下方手动填写凭据。`, 'error');
    loadAccounts();
    return;
  }
  armQRPendingEnable(data.account_id);
  if (qrAutoPatchStarted.has(sessionID)) return;
  qrAutoPatchStarted.add(sessionID);
  try {
    const updated = await api(`/api/accounts/${data.account_id}`, {method: 'PATCH', body: JSON.stringify(buildQRAutoPatchPayload(context))});
    if (updated.enabled === true) clearQRPendingEnable(data.account_id);
    fillAccountForm(updated);
    showFormFeedback(`扫码授权成功，账号「${updated.display_name}」已创建。你在扫码前勾选的签到内容和通知设置已保留并保存；如需验证能否跑通，请点击列表中的“立即签到”。`, 'success');
  } catch (error) {
    enterQRCreatedEditRecovery(data.account_id, $('displayName').value.trim() || context.displayName || '扫码账号', error.message || '未知错误');
  }
  loadAccounts();
}

function handleQRExistingAccount(data, context) {
  $('qrPanel').classList.add('hidden');
  if (!data.account_id) {
    const target = context.mode === 'edit' ? '凭据写入失败' : '账号写入失败';
    showFormFeedback(`扫码已确认，但${target}：${data.message || '未知错误'}。请重新扫码，或改用下方手动填写凭据。`, 'error');
    loadAccounts();
    return;
  }
  const disabledHint = data.account_enabled === false ? '该账号当前为停用状态，不会自动签到；如需启用请进入编辑。' : '';
  if (context.mode === 'edit') {
    showFormFeedback(`扫码重新授权成功：已更新「${context.displayName}」的国服 Cookie 与 SToken（UID：${data.uid || '未知'}）。请核对 UID 是否为当前账号的米哈游 UID；如不一致说明扫错了账号，需要重新扫码授权。${disabledHint}`, 'success');
  } else {
    showFormFeedback(`扫码授权成功：已更新既有账号「${context.displayName}」的凭据${qrUIDText(data.uid)}；该账号既有配置保留不变，如需修改请进入编辑。${disabledHint}`, 'success');
  }
  loadAccounts();
}

async function pollQr(id) {
  if (qrPollInFlight.has(id)) return;
  qrPollInFlight.add(id);
  try {
    const data = await api(`/api/auth/mihoyo/qr/${id}/status`);
    $('qrStatus').textContent = `状态：${data.status}${data.uid ? '，UID：' + data.uid : ''}`;
    if (data.status === 'confirmed') {
      clearInterval(qrTimer); qrTimer = null;
      const context = qrContext || {};
      qrContext = null;
      if (data.created === true) await handleQRCreatedAccount(id, data, context);
      else handleQRExistingAccount(data, context);
    } else if (['expired','error'].includes(data.status)) {
      clearInterval(qrTimer); qrTimer = null;
    }
  } catch (error) { clearInterval(qrTimer); qrTimer = null; toast(error.message, 'error'); }
  finally { qrPollInFlight.delete(id); }
}


let pluginInventory = null;

function selectedPluginKind() { return $('pluginKindSelect') ? $('pluginKindSelect').value : 'bbs'; }

function pluginPackageOptions(includeBuiltin) {
  const kind = selectedPluginKind();
  const packages = pluginInventory && Array.isArray(pluginInventory.packages) ? pluginInventory.packages.filter((pkg) => pkg.kind === kind) : [];
  const options = packages.map((pkg) => `<option value="${escapeHtml(pkg.id)}@${escapeHtml(pkg.version)}">${escapeHtml(pkg.name || pkg.id)} ${escapeHtml(pkg.version)}</option>`);
  if (includeBuiltin) options.unshift('<option value="builtin">builtin（内置回退实现）</option>');
  return options.join('');
}

function renderPluginInventory() {
  if (!hasAdminUi() || !pluginInventory) return;
  const packages = pluginInventory.packages || [];
  $('pluginPackageRows').innerHTML = packages.length ? packages.map((pkg) => `<tr><td>${escapeHtml(pkg.kind)}</td><td>${escapeHtml(pkg.id)}</td><td>${escapeHtml(pkg.version)}</td><td>${escapeHtml(pkg.name || '')}</td><td>${pkg.warning ? '<span class="badge err">hash 告警</span>' : '<span class="badge ok">可用</span>'}</td></tr>`).join('') : '<tr><td colspan="5">未发现可用插件包；builtin 始终可用。</td></tr>';
  const degraded = pluginInventory.degraded || [];
  $('pluginProblems').textContent = [(pluginInventory.problems || []).join('；'), degraded.map((item) => `degraded：${item.scope === 'global' ? '全局' : '账号 ' + item.account_id} ${item.plugin_id}@${item.version} ${item.reason}`).join('；')].filter(Boolean).join('；');
  $('pluginGlobalSelect').innerHTML = pluginPackageOptions(true);
  $('pluginAccountVersionSelect').innerHTML = pluginPackageOptions(false) || '<option value="">无可用插件包</option>';
  const accountsInInventory = pluginInventory.accounts || [];
  $('pluginAccountSelect').innerHTML = accountsInInventory.map((account) => `<option value="${account.id}">${escapeHtml(account.display_name)}${account.reauth_required ? '（需重授权）' : ''}</option>`).join('');
  const accountNames = Object.fromEntries(accountsInInventory.map((account) => [account.id, account.display_name]));
  const selections = pluginInventory.selections || [];
  $('pluginSelectionRows').innerHTML = selections.length ? selections.map((sel) => {
    const scope = sel.scope === 'global' ? '全局' : `账号：${escapeHtml(accountNames[sel.account_id] || sel.account_id)}`;
    const action = sel.scope === 'global'
      ? `<button class="small secondary" onclick="deletePluginSelection('global',0,'${sel.kind}')">回退 builtin</button>`
      : `<button class="small secondary" onclick="deletePluginSelection('account',${sel.account_id},'${sel.kind}')">撤销覆盖</button>`;
    return `<tr><td>${scope}</td><td>${escapeHtml(sel.kind)}</td><td>${sel.scope === 'account' ? escapeHtml(sel.account_id) : '-'}</td><td>${escapeHtml(sel.plugin_id)}@${escapeHtml(sel.version)}</td><td>${escapeHtml(sel.operator)}</td><td>${action}</td></tr>`;
  }).join('') : '<tr><td colspan="6">当前使用 builtin；没有全局插件选择或账号覆盖。</td></tr>';
  const global = selections.find((sel) => sel.scope === 'global' && sel.kind === selectedPluginKind());
  if (global) $('pluginGlobalSelect').value = `${global.plugin_id}@${global.version}`;
}

async function loadPlugins() {
  if (!hasAdminUi() || currentRole !== 'admin') return;
  pluginInventory = await api('/api/admin/plugins');
  renderPluginInventory();
}

function selectedPluginPayload(scope) {
  const accountID = Number($('pluginAccountSelect').value || 0);
  const raw = scope === 'global' ? $('pluginGlobalSelect').value : $('pluginAccountVersionSelect').value;
  const payload = {scope, kind: selectedPluginKind(), account_id: accountID};
  if (raw !== 'builtin') {
    const [pluginID, version] = raw.split('@');
    payload.plugin_id = pluginID;
    payload.version = version;
  }
  payload.builtin = raw === 'builtin';
  return payload;
}

function renderPluginPreview(data) {
  const box = $('pluginPreviewBox');
  if (!box) return;
  const counts = data.counts || {};
  const rows = data.accounts || [];
  box.classList.remove('hidden');
  box.innerHTML = `<strong>预检影响：</strong>无感 ${counts.seamless || 0} · 自动迁移 ${counts.auto_migrate || 0} · 需要重新授权 ${counts.reauth_required || 0}` +
    (rows.length ? `<ul>${rows.map((row) => `<li>${escapeHtml(row.display_name)}：${escapeHtml(row.tier)}${row.missing && row.missing.length ? '（缺少 ' + escapeHtml(row.missing.join(',')) + '）' : ''} · ${escapeHtml(row.effective_plugin)}</li>`).join('')}</ul>` : '<p class="muted">没有受影响账号。</p>');
}

async function previewPluginSelection(scope) {
  const payload = selectedPluginPayload(scope);
  if (payload.builtin) { toast('builtin 表示撤销选择/覆盖，直接点击对应撤销按钮即可', 'error'); return; }
  delete payload.builtin;
  try {
    const data = await api('/api/admin/plugins/preview', {method: 'POST', body: JSON.stringify(payload)});
    renderPluginPreview(data);
  } catch (error) { toast(error.message, 'error'); }
}

async function applyPluginSelection(scope) {
  const payload = selectedPluginPayload(scope);
  if (payload.builtin) {
    await deletePluginSelection(scope, payload.account_id);
    return;
  }
  delete payload.builtin;
  try {
    const data = await api('/api/admin/plugins/selections', {method: 'POST', body: JSON.stringify(payload)});
    renderPluginPreview(data);
    toast(scope === 'global' ? '全局插件选择已保存' : '账号覆盖已保存', 'success');
    await loadPlugins();
  } catch (error) { toast(error.message, 'error'); }
}

window.deletePluginSelection = async function deletePluginSelection(scope, accountID, kind) {
  try {
    await api('/api/admin/plugins/selections/delete', {method: 'POST', body: JSON.stringify({scope, kind: kind || selectedPluginKind(), account_id: accountID || 0})});
    toast(scope === 'global' ? '已回退到 builtin' : '账号覆盖已撤销', 'success');
    await loadPlugins();
  } catch (error) { toast(error.message, 'error'); }
};

document.addEventListener('DOMContentLoaded', async () => {
  $('loginForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    try {
      const data = await api('/api/auth/login', {
        method: 'POST',
        body: JSON.stringify({username: $('loginUsername').value, password: $('loginPassword').value}),
      });
      csrfToken = data.csrf_token;
      currentUsername = data.username || '';
      showApp();
      applyRole(data.role);
      await loadCurrentView();
    } catch (error) { toast(error.message, 'error'); }
  });

  $('logoutBtn').addEventListener('click', async () => {
    try { await api('/api/auth/logout', {method: 'POST', body: '{}'}); } catch { /* ignore */ }
    csrfToken = '';
    showLogin();
  });

  if ($('createQrBtn')) $('createQrBtn').addEventListener('click', async () => {
    try {
      const editingId = Number($('accountId').value || 0);
      let body;
      if (editingId) {
        body = {flow: $('qrFlow').value, account_id: editingId};
        qrContext = {mode: 'edit', accountId: editingId, displayName: $('displayName').value.trim() || '当前账号'};
      } else {
        const displayName = $('displayName').value.trim();
        if (!displayName) { toast('请先填写展示名，再生成扫码授权二维码。', 'error'); return; }
        body = {flow: $('qrFlow').value, display_name: displayName};
        qrContext = {mode: 'add', displayName};
      }
      if (!editingId && checked('taskBbs') && selectedBbsForums().length === 0) {
        toast('米游社社区签到已启用，请至少勾选一个社区板块；如不需要社区签到，请取消勾选该模块后再生成二维码。', 'error');
        return;
      }
      const proxyProblem = proxyAssignmentProblem();
      if (proxyProblem) {
        toast(proxyProblem, 'error');
        return;
      }
      const data = await api('/api/auth/mihoyo/qr', {method: 'POST', body: JSON.stringify(body)});
      $('qrImage').src = `/api/auth/mihoyo/qr/${data.session_id}/image`;
      $('qrPanel').classList.remove('hidden');
      $('qrStatus').textContent = '状态：created，请使用米游社 App 扫码';
      clearInterval(qrTimer); qrTimer = setInterval(() => pollQr(data.session_id), 2500);
    } catch (error) { toast(error.message, 'error'); }
  });

  if ($('refreshBtn')) $('refreshBtn').addEventListener('click', loadAccounts);
  if ($('chooseLegacyYamlFiles')) $('chooseLegacyYamlFiles').addEventListener('click', () => $('legacyYamlFiles').click());
  if ($('legacyYamlFiles')) $('legacyYamlFiles').addEventListener('change', async (event) => {
    await readLegacyYamlFiles(Array.from(event.target.files || []));
    event.target.value = '';
  });
  if ($('startLegacyImport')) $('startLegacyImport').addEventListener('click', submitLegacyYamlImport);
  if ($('clearLegacyImport')) $('clearLegacyImport').addEventListener('click', clearLegacyImport);
  if ($('legacyImportRows')) $('legacyImportRows').addEventListener('input', (event) => {
    if (!event.target.matches('.legacy-name-input')) return;
    const item = legacyImportItems[Number(event.target.dataset.index)];
    if (item) item.displayName = event.target.value;
  });
  if ($('legacyImportRows')) renderLegacyImportRows();
  if ($('resetAccountForm')) $('resetAccountForm').addEventListener('click', resetAccountForm);
  if ($('exitEditBtn')) $('exitEditBtn').addEventListener('click', () => {
    requestExitEdit(resetAccountForm);
  });
  if ($('confirmExitEdit')) $('confirmExitEdit').addEventListener('click', () => {
    const action = pendingExitAction;
    closeExitEditModal();
    if (action) action();
  });
  if ($('stayEditBtn')) $('stayEditBtn').addEventListener('click', closeExitEditModal);
  if ($('exitEditModal')) $('exitEditModal').addEventListener('click', (event) => {
    if (event.target === $('exitEditModal')) closeExitEditModal();
  });
  if ($('qrEnableFailedReturn')) $('qrEnableFailedReturn').addEventListener('click', () => {
    closeQREnableFailedModal();
    $('accountFormTitle').scrollIntoView({block: 'start'});
    if ($('saveAccountBtn')) $('saveAccountBtn').focus();
  });
  if ($('qrEnableFailedAck')) $('qrEnableFailedAck').addEventListener('click', () => {
    clearQRPendingEnable(Number(($('qrEnableFailedAck').dataset.accountId || $('accountId').value || 0)));
    closeQREnableFailedModal();
  });
  if ($('accountForm')) $('accountForm').addEventListener('input', hideFormFeedback);
  if ($('confirmCredentialChange')) $('confirmCredentialChange').addEventListener('change', () => {
    setCredentialInputsEnabled(checked('confirmCredentialChange'));
  });
  Object.keys(TASK_GROUPS).forEach((id) => { if ($(id)) $(id).addEventListener('change', syncTaskGroupState); });
  ['bbsProxyMode', 'gameProxyMode'].forEach((id) => { if ($(id)) $(id).addEventListener('change', syncProxyAssignmentControls); });

  if ($('accountForm')) $('accountForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const id = $('accountId').value;
    if (checked('taskBbs') && selectedBbsForums().length === 0) {
      toast('米游社社区签到已启用，请至少勾选一个社区板块；如不需要社区签到，请取消勾选该模块。', 'error');
      return;
    }
    const proxyProblem = proxyAssignmentProblem();
    if (proxyProblem) {
      toast(proxyProblem, 'error');
      return;
    }
    const payload = {
      display_name: $('displayName').value.trim(),
      enabled: checked('accountEnabled'),
      credentials: buildCredentials(),
      task_config: buildTaskConfig(),
      proxy_assignments: buildProxyAssignments(),
      notify_email_enabled: checked('notifyEnabled'),
      notify_email: valueOrUndefined('notifyEmail'),
      notify_on_failure: checked('notifyFailure'),
      notify_on_captcha: checked('notifyCaptcha'),
      notify_on_credential_expired: checked('notifyCredential'),
      notify_on_success: checked('notifySuccess'),
    };
    if (!payload.credentials) delete payload.credentials;
    else if (id) payload.credentials_confirmed = true;
    if (!payload.notify_email) delete payload.notify_email;
    try {
      if (id) {
        const updated = await api(`/api/accounts/${id}`, {method: 'PATCH', body: JSON.stringify(payload)});
        if (updated.enabled === true) clearQRPendingEnable(id);
        toast(`对「${updated.display_name}」的修改已保存成功。`, 'success');
        fillAccountForm(updated);
        showFormFeedback(`对「${updated.display_name}」的修改已保存成功。下方展示的是保存后的当前配置；未勾选“确认更改凭据”时凭据保持原设置，留空字段不会被修改。如需验证修改后能否跑通，请点击左侧列表中的“立即签到”。`, 'success');
      } else {
        const created = await api('/api/accounts/manual', {method: 'POST', body: JSON.stringify(payload)});
        toast(`账号「${created.display_name}」已创建成功。`, 'success');
        resetAccountForm();
        showFormFeedback(`账号「${created.display_name}」已创建成功，敏感凭据已加密保存。凭据 badge 只表示字段已保存，不代表凭据有效；如需确认能否跑通，请在左侧列表点击“立即签到”。`, 'success');
      }
      await loadAccounts();
    } catch (error) { toast(error.message, 'error'); }
  });

  if ($('userForm')) $('userForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    try {
      await api('/api/admin/users', {
        method: 'POST',
        body: JSON.stringify({
          username: $('newUsername').value.trim(),
          password: $('newUserPassword').value,
          role: $('newUserRole').value,
        }),
      });
      $('userForm').reset();
      toast('登录用户已创建', 'success');
      await loadUsers();
    } catch (error) { toast(error.message, 'error'); }
  });

  if ($('proxyForm')) $('proxyForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const id = Number($('proxyId').value || 0);
    const password = $('proxyPassword').value;
    if (password && !$('proxyUsername').value.trim()) {
      toast('设置代理密码时必须同时填写用户名', 'error');
      return;
    }
    const payload = {
      name: $('proxyName').value.trim(),
      scheme: $('proxyScheme').value,
      host: $('proxyHost').value.trim(),
      port: Number($('proxyPort').value || 0),
      username: $('proxyUsername').value.trim(),
      egress_group_label: $('proxyEgressGroupLabel').value.trim(),
      enabled: checked('proxyEnabled'),
    };
    if (!id || password) payload.password = password;
    else if (checked('proxyClearPassword')) payload.password = '';
    try {
      if (id) {
        await api(`/api/admin/proxies/${id}`, {method: 'PATCH', body: JSON.stringify(payload)});
        toast('代理修改已保存', 'success');
      } else {
        await api('/api/admin/proxies', {method: 'POST', body: JSON.stringify(payload)});
        toast('代理已添加；普通用户现在可以在账号代理配置中选择它', 'success');
      }
      resetProxyForm();
      if ($('proxyTestResult')) $('proxyTestResult').classList.add('hidden');
      await loadAdminProxies();
    } catch (error) { toast(error.message, 'error'); }
  });
  if ($('refreshProxies')) $('refreshProxies').addEventListener('click', loadAdminProxies);
  if ($('cancelProxyEdit')) $('cancelProxyEdit').addEventListener('click', resetProxyForm);
  if ($('refreshBulkProxyAssignments')) $('refreshBulkProxyAssignments').addEventListener('click', loadBulkProxyAssignments);
  if ($('selectVisibleBulkAccounts')) $('selectVisibleBulkAccounts').addEventListener('click', () => setBulkSelectionForVisible(true));
  if ($('clearVisibleBulkAccounts')) $('clearVisibleBulkAccounts').addEventListener('click', () => setBulkSelectionForVisible(false));
  if ($('bulkOnlyEnabled')) $('bulkOnlyEnabled').addEventListener('change', renderBulkProxyAssignments);
  if ($('bulkAccountSearch')) $('bulkAccountSearch').addEventListener('input', renderBulkProxyAssignments);
  for (const prefix of ['bulkBbs', 'bulkGame']) {
    if ($(`${prefix}Apply`)) $(`${prefix}Apply`).addEventListener('change', () => syncBulkModuleControls(prefix));
    if ($(`${prefix}Mode`)) $(`${prefix}Mode`).addEventListener('change', () => syncBulkModuleControls(prefix));
    syncBulkModuleControls(prefix);
  }
  if ($('bulkProxyAssignmentForm')) $('bulkProxyAssignmentForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const collected = collectBulkAssignmentPayload();
    if (collected.error) {
      toast(collected.error, 'error');
      return;
    }
    const moduleText = collected.modules.map((module) => module.label).join('、');
    let downgradeCount = 0;
    for (const row of bulkProxyAssignmentRows) {
      if (!bulkSelectedAccountIds.has(row.account_id)) continue;
      const downgraded = collected.modules.some((module) => module.item.failure_policy === 'fallback_direct' && (row[module.kind] || {}).failure_policy === 'fail_closed');
      if (downgraded) downgradeCount += 1;
    }
    let message = `将把 ${collected.accountIDs.length} 个账号的 ${moduleText} 出口配置批量更新为所选值。\n当天已开始的调度日期保持冻结，通常次日生效。`;
    if (downgradeCount) {
      message += `\n\n显著警示：将把 ${downgradeCount} 个账号从 fail_closed 降级为 fallback_direct，代理失败时可能暴露服务器真实出口。`;
    }
    message += '\n\n确定继续吗？';
    if (!confirm(message)) return;
    try {
      const result = await api('/api/admin/accounts/proxy-assignments/bulk', {method: 'POST', body: JSON.stringify({account_ids: collected.accountIDs, assignments: collected.assignments})});
      bulkSelectedAccountIds.clear();
      await Promise.all([loadBulkProxyAssignments(), loadAdminProxies(), loadSchedulerStatus(), loadSchedulerExperimentSettings()]);
      toast(`批量出口配置已应用：${result.updated_accounts || collected.accountIDs.length} 个账号，更新调度 job ${result.updated_jobs || 0} 个`, 'success');
    } catch (error) {
      toast(error.message, 'error');
    }
  });

  if ($('notificationForm')) $('notificationForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const payload = {
      smtp_host: valueOrUndefined('smtpHost'),
      smtp_port: Number($('smtpPort').value || 465),
      smtp_username: valueOrUndefined('smtpUsername'),
      smtp_password: valueOrUndefined('smtpPassword'),
      smtp_use_tls: checked('smtpUseTls'),
      smtp_from: valueOrUndefined('smtpFrom'),
      admin_notify_enabled: checked('adminNotifyEnabled'),
      admin_notify_email: valueOrUndefined('adminNotifyEmail'),
      admin_notify_on_failure: checked('adminNotifyFailure'),
      admin_notify_on_captcha: checked('adminNotifyCaptcha'),
      admin_notify_on_credential_expired: checked('adminNotifyCredential'),
      admin_notify_digest: checked('adminNotifyDigest'),
      rate_limit_minutes: Number($('rateLimitMinutes').value || 360),
      public_base_url: $('publicBaseUrl').value.trim(),
    };
    Object.keys(payload).forEach((key) => payload[key] === undefined && delete payload[key]);
    try {
      await api('/api/settings/notifications', {method: 'PATCH', body: JSON.stringify(payload)});
      $('smtpPassword').value = '';
      await loadNotificationSettings();
      toast('通知设置已保存。SMTP 密码已加密存储。', 'success');
    } catch (error) { toast(error.message, 'error'); }
  });

  if ($('refreshNotificationEvents')) $('refreshNotificationEvents').addEventListener('click', loadNotificationEventsSafely);
  if ($('refreshSchedulerStatus')) $('refreshSchedulerStatus').addEventListener('click', loadSchedulerStatus);
  if ($('refreshSchedulerExperiment')) $('refreshSchedulerExperiment').addEventListener('click', loadSchedulerExperimentSettings);
  if ($('schedulerExperimentForm')) $('schedulerExperimentForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const enabled = $('egressExperimentEnabled').checked;
    try {
      const data = await api('/api/settings/scheduler', {method: 'PATCH', body: JSON.stringify({egress_gap_experiment_enabled: enabled})});
      renderSchedulerExperiment(data);
      await loadSchedulerStatus();
      toast(enabled ? '实验已开启，未开始日期已重排' : '实验已关闭，未开始日期已恢复 legacy 分钟格', 'success');
    } catch (error) {
      try { await loadSchedulerExperimentSettings(); } catch {}
      toast(error.message, 'error');
    }
  });
  if ($('refreshAuditLogs')) $('refreshAuditLogs').addEventListener('click', loadAuditLogsSafely);
  if ($('auditFilterForm')) $('auditFilterForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    await applyAuditLogFilters();
  });
  if ($('resetAuditFilters')) $('resetAuditFilters').addEventListener('click', resetAuditLogFilters);
  if ($('toggleAuditHistory')) $('toggleAuditHistory').addEventListener('click', toggleAuditLogHistory);
  if ($('auditPrevPage')) $('auditPrevPage').addEventListener('click', () => changeAuditLogPage(-1));
  if ($('auditNextPage')) $('auditNextPage').addEventListener('click', () => changeAuditLogPage(1));
  if ($('showReadAudit')) $('showReadAudit').addEventListener('change', applyAuditLogFilters);
  if ($('notificationFilterForm')) $('notificationFilterForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    await applyNotificationLogFilters();
  });
  if ($('resetNotificationFilters')) $('resetNotificationFilters').addEventListener('click', resetNotificationLogFilters);
  if ($('toggleNotificationHistory')) $('toggleNotificationHistory').addEventListener('click', toggleNotificationLogHistory);
  if ($('notificationPrevPage')) $('notificationPrevPage').addEventListener('click', () => changeNotificationLogPage(-1));
  if ($('notificationNextPage')) $('notificationNextPage').addEventListener('click', () => changeNotificationLogPage(1));

  if ($('logTokenExpirePreset')) $('logTokenExpirePreset').addEventListener('change', updateLogTokenControls);
  if ($('logTokenDateMode')) $('logTokenDateMode').addEventListener('change', updateLogTokenControls);
  if ($('logTypeAll')) $('logTypeAll').addEventListener('change', () => {
    regularLogTypeInputs().forEach((input) => { input.checked = $('logTypeAll').checked; });
  });
  document.querySelectorAll('.logTypeItem').forEach((input) => input.addEventListener('change', syncLogTypeAllState));
  if ($('copyLogToken')) $('copyLogToken').addEventListener('click', copyCreatedLogToken);
  if ($('copyLogBriefing')) $('copyLogBriefing').addEventListener('click', copyCreatedLogBriefing);
  if ($('refreshAnnouncements')) $('refreshAnnouncements').addEventListener('click', loadAgentAnnouncements);
  if ($('announcementCancelEdit')) $('announcementCancelEdit').addEventListener('click', resetAnnouncementForm);
  if ($('announcementForm')) $('announcementForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const payload = {title: $('announcementTitle').value.trim(), body: $('announcementBody').value.trim()};
    if (!payload.title || !payload.body) { toast('标题和正文都不能为空', 'error'); return; }
    try {
      if (editingAnnouncementId) {
        await api(`/api/admin/agent-announcements/${editingAnnouncementId}`, {method: 'PATCH', body: JSON.stringify(payload)});
        toast('公告已更新，公开发现页即时生效', 'success');
      } else {
        await api('/api/admin/agent-announcements', {method: 'POST', body: JSON.stringify(payload)});
        toast('公告已发布，公开发现页即时生效', 'success');
      }
      resetAnnouncementForm();
      await loadAgentAnnouncements();
    } catch (error) { toast(error.message, 'error'); }
  });
  if ($('refreshLogTokens')) $('refreshLogTokens').addEventListener('click', loadLogTokens);
  if ($('logTokenForm')) $('logTokenForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const types = selectedLogTypes();
    if (!types.length) { toast('请至少选择一种日志类型', 'error'); return; }
    const preset = $('logTokenExpirePreset').value;
    const hours = preset === 'custom' ? Number($('logTokenExpireCustom').value) : Number(preset);
    if (!Number.isInteger(hours) || hours < 1) { toast('有效期最短为 1 小时，自定义小时数必须为正整数', 'error'); return; }
    const payload = {
      name: $('logTokenName').value.trim(),
      expires_in_hours: hours,
      usage_limit: Number($('logTokenUsage').value),
      log_types: types,
    };
    if ($('logTokenDateMode').value === 'custom') {
      const from = $('logTokenDateFrom').value;
      const to = $('logTokenDateTo').value;
      if (!from || !to) { toast('请选择开始和结束日期，或改选全部日期', 'error'); return; }
      if (from > to) { toast('开始日期不能晚于结束日期', 'error'); return; }
      payload.date_from = from;
      payload.date_to = to;
    }
    try {
      const created = await api('/api/admin/log-access-tokens', {method: 'POST', body: JSON.stringify(payload)});
      $('createdLogToken').value = created.token || '';
      $('createdLogBriefing').value = buildLogTokenBriefing(created);
      $('createdLogTokenBox').classList.remove('hidden');
      toast('日志访问令牌已生成。完整令牌只会显示这一次，请立即复制。', 'success');
      await loadLogTokens();
    } catch (error) { toast(error.message, 'error'); }
  });

  if ($('refreshPlugins')) $('refreshPlugins').addEventListener('click', async () => {
    try { pluginInventory = await api('/api/admin/plugins/rescan', {method: 'POST', body: '{}'}); renderPluginInventory(); toast('插件目录已重新扫描', 'success'); } catch (error) { toast(error.message, 'error'); }
  });
  if ($('pluginKindSelect')) $('pluginKindSelect').addEventListener('change', renderPluginInventory);
  if ($('previewGlobalPlugin')) $('previewGlobalPlugin').addEventListener('click', () => previewPluginSelection('global'));
  if ($('applyGlobalPlugin')) $('applyGlobalPlugin').addEventListener('click', () => applyPluginSelection('global'));
  if ($('previewAccountPlugin')) $('previewAccountPlugin').addEventListener('click', () => previewPluginSelection('account'));
  if ($('applyAccountPlugin')) $('applyAccountPlugin').addEventListener('click', () => applyPluginSelection('account'));
  if ($('deleteAccountPlugin')) $('deleteAccountPlugin').addEventListener('click', () => deletePluginSelection('account', Number($('pluginAccountSelect').value || 0)));

  resetLogTokenFormState();

  if ($('sendDigestEmail')) $('sendDigestEmail').addEventListener('click', async () => {
    const recipient = $('testRecipient').value.trim();
    if (!recipient) { toast('请先填写测试/摘要收件人', 'error'); return; }
    try {
      await api('/api/settings/notifications/digest', {method: 'POST', body: JSON.stringify({recipient})});
      toast('每日摘要邮件已发送', 'success');
    } catch (error) { toast(error.message, 'error'); }
    await loadNotificationEventsSafely();
  });

  if ($('sendTestEmail')) $('sendTestEmail').addEventListener('click', async () => {
    const recipient = $('testRecipient').value.trim();
    if (!recipient) { toast('请先填写测试/摘要收件人', 'error'); return; }
    try {
      await api('/api/settings/notifications/test', {method: 'POST', body: JSON.stringify({recipient})});
      toast('测试邮件已发送', 'success');
    } catch (error) { toast(error.message, 'error'); }
    await loadNotificationEventsSafely();
  });

  if ($('accountForm')) resetAccountForm();
  await checkSession();
});
