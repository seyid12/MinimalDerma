// MinimalDerma — Core state, utilities, API client, auth, pagination & data loaders.
const $ = (sel) => document.querySelector(sel);

const METHOD_LABELS = {
  cash: 'Nakit',
  credit_card: 'Kredi Kartı',
  bank_transfer: 'Havale / EFT',
  gift_card: 'Hediye Çeki',
};

const CATEGORY_LABELS = {
  laser_epilation: 'Lazer Epilasyon',
  skin_care: 'Cilt Bakımı',
  body_contouring: 'Bölgesel İncelme',
  brow_lash_pmu: 'Kaş, Kirpik & PMU',
  nail_care: 'El, Ayak & Tırnak',
  classic_beauty: 'Diğer Bakımlar',
};

const state = {
  user: null,
  section: 'customers', // customers | customer-detail | installments | archive | services
  selectedCustomerId: null,
  selectedCustomer: null,
  pageSize: 50,
  summary: null,
  searchQuery: '',
  customerSort: 'priority',
  onlyOverdueCustomers: false,
  customersPage: { items: [], total: 0, offset: 0 },
  upcomingSessionsFilter: 'all', // all | today | scheduled | unscheduled | completed
  upcomingSessionsStaff: '',
  upcomingSessionsServiceId: '',
  upcomingSessionsDateFrom: '',
  upcomingSessionsDateTo: '',
  upcomingSessionsQuickDate: '',
  upcomingSessionsOnlySpecial: false,
  upcomingSessionsSort: 'schedule',
  upcomingSessionsSearch: '',
  upcomingSessionsPage: { items: [], total: 0, counts: { all: 0, today: 0, scheduled: 0, unscheduled: 0, completed: 0 }, offset: 0 },
  completedSessionsPage: { items: [], total: 0, offset: 0 },
  sessionsViewMode: 'list', // list | calendar
  calendarDate: '',
  calendarDayItems: [],
  nextStaffConflict: null,
  useSessionConflict: null,
  installmentFilter: 'overdue', // overdue | open | paid
  installmentsPage: { items: [], total: 0, total_amount: 0, counts: { overdue: 0, open: 0, paid: 0 }, offset: 0 },
  cashFrom: '',
  cashTo: '',
  cashPreset: 'today',
  cashTxFilter: 'all',
  cashTxSearch: '',
  cashReport: null,
  analyticsSummary: null,
  cashSubTab: 'report', // report | audit
  auditOnlyCritical: false,
  auditEntityType: 'all',
  auditDateFrom: '',
  auditDateTo: '',
  auditSearch: '',
  auditPage: { items: [], total: 0, critical_count: 0, offset: 0 },
  settlePreview: null,
  prodDownTarget: 0,
  saleDownTarget: 0,
  archiveTab: 'packages', // packages | customers
  archiveSearch: '',
  archivePackagesPage: { items: [], total: 0, offset: 0 },
  archiveCustomersPage: { items: [], total: 0, offset: 0 },
  customers: [],
  services: [],
  products: [],
  staff: [],
  zones: [],
  packages: [],
  receivables: [],
  customerSessions: [],
  customerForms: [],
  customerTransactions: [],
  attachReceiptTxId: null,
  viewingReceipt: null,
  payCtx: null, // { instRemaining, recRemaining }
  salonProfile: null,
  salonUsers: [],
  whatsappConfig: null,
  servicesSubTab: 'catalog', // catalog | staff | profile | owner
  detailTab: 'packages', // packages | finance | forms | archive | all
  detailHasArchive: false,
  customersSubTab: 'list', // list | retention
  retentionDays: 45,
  retentionBirthdayDays: 14,
  retentionData: null,
  activeFormCtx: null, // { formId, formType, pads }
};

function isSpecialistRole() {
  return Boolean(state.user && state.user.role === 'specialist');
}

try {
  localStorage.removeItem('salon_jwt');
  localStorage.removeItem('salon_user');
} catch (_) {}

const MANUAL_OPTION = '__manual__';

const SERVICE_SYNC_FORM_TYPES = new Set([
  'installment_contract',
  'general_consent',
  'skincare_risk_consent',
  'epilation_risk_consent',
  'pmu_consent',
]);

function applyTheme(theme) {
  const resolved = theme === 'dark' ? 'dark' : 'light';
  document.documentElement.setAttribute('data-theme', resolved);
  document.querySelectorAll('[data-toggle-theme]').forEach((btn) => {
    btn.textContent = resolved === 'dark' ? '☀️ Açık' : '🌙 Koyu';
  });
  try {
    localStorage.setItem('salon_theme', resolved);
  } catch (_) {}
}

function initTheme() {
  let saved = '';
  try {
    saved = localStorage.getItem('salon_theme') || '';
  } catch (_) {}
  if (!saved && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
    saved = 'dark';
  }
  applyTheme(saved || 'light');
}

function escapeHTML(str) {
  return String(str ?? '').replace(/[&<>"']/g, (m) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;',
  }[m]));
}

function toSlug(raw) {
  const trMap = {
    'Ç': 'c', 'ç': 'c', 'Ğ': 'g', 'ğ': 'g',
    'İ': 'i', 'I': 'i', 'ı': 'i', 'Ö': 'o', 'ö': 'o',
    'Ş': 's', 'ş': 's', 'Ü': 'u', 'ü': 'u',
  };
  return String(raw || '')
    .trim()
    .replace(/[ÇçĞğİIıÖöŞşÜü]/g, (ch) => trMap[ch] || ch)
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

function normalizePhoneE164(raw) {
  const stripped = String(raw || '').replace(/[\s\-()]/g, '');
  if (stripped.startsWith('+')) return stripped;
  if (stripped.startsWith('00')) return '+' + stripped.slice(2);
  if (stripped.startsWith('0') && stripped.length === 11) return '+90' + stripped.slice(1);
  if (stripped.startsWith('90') && stripped.length === 12) return '+' + stripped;
  if (stripped.startsWith('5') && stripped.length === 10) return '+90' + stripped;
  return stripped;
}

function formatMoney(v) {
  return `${Number(v || 0).toLocaleString('tr-TR', { minimumFractionDigits: 2, maximumFractionDigits: 2 })} ₺`;
}

function todayISO(offsetDays = 0) {
  const d = new Date();
  d.setDate(d.getDate() + offsetDays);
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function formatDateTR(ymd) {
  if (!ymd || ymd.length < 10) return ymd || '—';
  const [y, m, d] = ymd.slice(0, 10).split('-');
  return `${d}.${m}.${y}`;
}

function daysOverdue(dueDateStr) {
  if (!dueDateStr) return 0;
  const due = new Date(`${dueDateStr.slice(0, 10)}T00:00:00`);
  const now = new Date();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const diff = Math.floor((today - due) / (1000 * 60 * 60 * 24));
  return diff > 0 ? diff : 0;
}

function showToast(msg, type = 'success') {
  const el = $('#toast');
  el.textContent = msg;
  el.className = `toast ${type}`;
  clearTimeout(showToast._timer);
  showToast._timer = setTimeout(() => el.classList.add('hidden'), 3200);
}

async function api(path, opts = {}) {
  const headers = {
    'Content-Type': 'application/json',
    'X-Requested-With': 'fetch',
    ...(opts.headers || {}),
  };
  const res = await fetch(path, {
    credentials: 'same-origin',
    cache: 'no-store',
    ...opts,
    headers,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    if (res.status === 401 && state.user) {
      logout(false);
    }
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  return data;
}

function setAuth(user) {
  state.user = user;
  renderShell();
  loadAllData();
}

async function logout(revokeServer = false) {
  if (revokeServer && state.user) {
    try {
      await fetch('/api/v1/auth/logout-all', {
        method: 'POST',
        credentials: 'same-origin',
        headers: {
          'Content-Type': 'application/json',
          'X-Requested-With': 'fetch',
        },
        body: '{}',
        keepalive: true,
      });
    } catch (_) {}
  }
  state.user = null;
  state.selectedCustomerId = null;
  renderShell();
}

async function loadPublicAuthConfig() {
  try {
    const res = await fetch('/api/v1/auth/config', { cache: 'no-store' });
    if (!res.ok) return;
    const cfg = await res.json();
    const allowPublic = Boolean(cfg && cfg.allow_public_registration);
    $('#auth-tabs')?.classList.toggle('hidden', !allowPublic);
    if (!allowPublic) {
      $('#register-form')?.classList.add('hidden');
      $('#login-form')?.classList.remove('hidden');
    }
  } catch (_) {}
}

async function restoreSession() {
  await loadPublicAuthConfig();
  try {
    const res = await fetch('/api/v1/auth/me', {
      credentials: 'same-origin',
      cache: 'no-store',
      headers: { 'X-Requested-With': 'fetch' },
    });
    if (res.ok) {
      const data = await res.json();
      if (data && data.user) {
        setAuth(data.user);
        return;
      }
    }
  } catch (_) {}
  renderShell();
}

function renderShell() {
  const loggedIn = Boolean(state.user);
  $('#auth-view').classList.toggle('hidden', loggedIn);
  $('#app-view').classList.toggle('hidden', !loggedIn);
  if (loggedIn) {
    $('#nav-user-name').textContent = state.user.full_name || 'MinimalDerma';
    if (typeof applyRoleBasedUI === 'function') applyRoleBasedUI();
    activateSection(state.section || 'customers');
  }
}

function activateSection(sec) {
  const allowed = ['customers', 'customer-detail', 'upcoming-sessions', 'installments', 'cash-register', 'archive', 'services'];
  const target = allowed.includes(sec) ? sec : 'customers';
  state.section = target;

  document.querySelectorAll('.panel').forEach((p) => {
    p.classList.toggle('hidden', p.id !== `sec-${target}`);
  });
  const navKey = target === 'customer-detail' ? 'customers' : target;
  document.querySelectorAll('.nav-pill').forEach((b) => {
    b.classList.toggle('active', b.dataset.section === navKey);
  });
}

function isPackageArchived(pkg) {
  if (!pkg || pkg.status === 'cancelled_settled' || pkg.status === 'transferred') return false;
  if (Number(pkg.remaining_sessions || 0) > 0) return false;
  if (pkg.bundle_id) {
    const siblings = state.packages.filter(
      (s) => s.bundle_id === pkg.bundle_id && s.status !== 'cancelled_settled' && s.status !== 'transferred'
    );
    if (siblings.some((s) => Number(s.remaining_sessions || 0) > 0)) return false;
  }
  const linked = state.receivables.filter(
    (r) => r.status !== 'cancelled' && (r.package_id === pkg.id || (pkg.bundle_id && r.bundle_id === pkg.bundle_id))
  );
  for (const r of linked) {
    if (Number(r.remaining_balance || 0) > 0.001) return false;
    const insts = r.installments || [];
    if (insts.some((inst) => inst.status !== 'paid' && inst.status !== 'cancelled' && Number(inst.remaining ?? (Number(inst.amount || 0) - Number(inst.paid_amount || 0))) > 0.001)) {
      return false;
    }
  }
  return true;
}

function archivedPackageIdSet() {
  const set = new Set();
  for (const p of state.packages) {
    if (isPackageArchived(p)) set.add(p.id);
  }
  return set;
}

function isReceivableArchived(r, archPkgIds, includeStandalonePaid = false) {
  if (!r || r.status === 'cancelled') return false;
  if (Number(r.remaining_balance || 0) > 0.001) return false;
  const insts = r.installments || [];
  if (insts.some((inst) => inst.status !== 'paid' && inst.status !== 'cancelled' && Number(inst.remaining ?? (Number(inst.amount || 0) - Number(inst.paid_amount || 0))) > 0.001)) {
    return false;
  }
  const pkgSet = archPkgIds || archivedPackageIdSet();
  if (r.bundle_id) {
    const bundlePkgs = state.packages.filter((p) => p.bundle_id === r.bundle_id && p.status !== 'cancelled_settled' && p.status !== 'transferred');
    return bundlePkgs.length > 0 && bundlePkgs.every((p) => pkgSet.has(p.id));
  }
  if (r.package_id) {
    return pkgSet.has(r.package_id);
  }
  return Boolean(includeStandalonePaid && r.status === 'paid');
}

function isCustomerArchived(c) {
  if (!c) return false;
  const validPkgs = state.packages.filter(
    (p) => p.customer_id === c.id && p.status !== 'cancelled_settled' && p.status !== 'transferred'
  );
  if (validPkgs.length === 0) return false;
  if (Number(c.remaining_balance || 0) > 0.001) return false;
  const hasOpenRec = state.receivables.some(
    (r) => r.customer_id === c.id && r.status !== 'cancelled' && Number(r.remaining_balance || 0) > 0.001
  );
  if (hasOpenRec) return false;
  return validPkgs.every((p) => isPackageArchived(p));
}

// Flatten all installments across all receivables for easy overdue computation.
function allInstallmentsFlat() {
  const today = todayISO();
  const archPkgIds = archivedPackageIdSet();
  const out = [];
  for (const r of state.receivables) {
    const recArchived = isReceivableArchived(r, archPkgIds, true);
    const insts = r.installments || [];
    if (insts.length > 0) {
      for (const inst of insts) {
        const rem = Number(inst.remaining ?? Math.max(Number(inst.amount || 0) - Number(inst.paid_amount || 0), 0));
        const isPaid = inst.status === 'paid' || rem <= 0.001;
        const isCancelled = inst.status === 'cancelled';
        const isDueToday = !isPaid && !isCancelled && Boolean(inst.due_date && inst.due_date === today);
        const isOverdue = !isPaid && !isCancelled && !isDueToday && (Boolean(inst.is_overdue) || Boolean(inst.due_date && inst.due_date < today));
        const isDueOrOverdue = isOverdue || isDueToday;
        out.push({
          installment_id: inst.id,
          receivable_id: r.id,
          package_id: r.package_id || '',
          is_archived: recArchived && isPaid,
          customer_id: r.customer_id,
          customer_name: r.customer_name || 'Müşteri',
          description: r.description || 'Paket',
          installment_no: inst.installment_no,
          due_date: inst.due_date,
          amount: Number(inst.amount || 0),
          paid_amount: Number(inst.paid_amount || 0),
          remaining: rem,
          status: isPaid ? 'paid' : isCancelled ? 'cancelled' : isOverdue ? 'overdue' : isDueToday ? 'due_today' : 'pending',
          is_overdue: isOverdue,
          is_due_today: isDueToday,
          is_due_or_overdue: isDueOrOverdue,
          overdue_days: isOverdue ? daysOverdue(inst.due_date) : 0,
          receivable_remaining: Number(r.remaining_balance || 0),
        });
      }
    } else if (Number(r.remaining_balance || 0) > 0 && r.status !== 'cancelled' && r.status !== 'settled') {
      out.push({
        installment_id: '',
        receivable_id: r.id,
        customer_id: r.customer_id,
        customer_name: r.customer_name || 'Müşteri',
        description: r.description || 'Cari Alacak',
        installment_no: 1,
        due_date: '',
        amount: Number(r.total_amount || 0),
        paid_amount: Number(r.paid_amount || 0),
        remaining: Number(r.remaining_balance || 0),
        status: 'pending',
        is_overdue: false,
        is_due_today: false,
        is_due_or_overdue: false,
        overdue_days: 0,
        receivable_remaining: Number(r.remaining_balance || 0),
      });
    }
  }
  return out;
}

function overdueByCustomerMap() {
  const map = {};
  for (const inst of allInstallmentsFlat()) {
    if (!inst.is_due_or_overdue) continue;
    if (!map[inst.customer_id]) {
      map[inst.customer_id] = {
        count: 0,
        overdueCount: 0,
        dueTodayCount: 0,
        amount: 0,
        earliestDue: inst.due_date,
        maxDays: 0,
      };
    }
    const entry = map[inst.customer_id];
    entry.count += 1;
    if (inst.is_overdue) entry.overdueCount += 1;
    if (inst.is_due_today) entry.dueTodayCount += 1;
    entry.amount += inst.remaining;
    if (!entry.earliestDue || inst.due_date < entry.earliestDue) entry.earliestDue = inst.due_date;
    if (inst.overdue_days > entry.maxDays) entry.maxDays = inst.overdue_days;
  }
  return map;
}

function renderPager(elId, group, total, offset, limit) {
  const el = $(elId);
  if (!el) return;
  if (!total || total <= limit) {
    el.classList.add('hidden');
    el.innerHTML = '';
    return;
  }
  const page = Math.floor(offset / limit) + 1;
  const totalPages = Math.max(1, Math.ceil(total / limit));
  const from = offset + 1;
  const to = Math.min(total, offset + limit);
  const prevOffset = Math.max(0, offset - limit);
  const nextOffset = offset + limit;

  const pageNums = [];
  if (totalPages <= 7) {
    for (let p = 1; p <= totalPages; p++) pageNums.push(p);
  } else {
    const set = new Set([1, totalPages]);
    for (let p = Math.max(1, page - 2); p <= Math.min(totalPages, page + 2); p++) set.add(p);
    const sorted = Array.from(set).sort((a, b) => a - b);
    for (let i = 0; i < sorted.length; i++) {
      if (i > 0 && sorted[i] - sorted[i - 1] > 1) pageNums.push('…');
      pageNums.push(sorted[i]);
    }
  }

  const numsHTML = pageNums.map((item) => {
    if (item === '…') return '<span class="pager-ellipsis">…</span>';
    const isCur = item === page;
    const itemOffset = (item - 1) * limit;
    return `<button type="button" class="btn xs ${isCur ? 'primary active-page' : 'ghost'}" data-page-group="${escapeHTML(group)}" data-page-offset="${itemOffset}" ${isCur ? 'disabled' : ''}>${item}</button>`;
  }).join('');

  el.innerHTML = `
    <span>${from}–${to} / <strong>${total}</strong> kayıt (Sayfa ${page} / ${totalPages})</span>
    <div class="pill-row pager-controls">
      <button type="button" class="btn xs ghost" data-page-group="${escapeHTML(group)}" data-page-offset="${prevOffset}" ${offset <= 0 ? 'disabled' : ''}>← Önceki</button>
      ${numsHTML}
      <button type="button" class="btn xs ghost" data-page-group="${escapeHTML(group)}" data-page-offset="${nextOffset}" ${nextOffset >= total ? 'disabled' : ''}>Sonraki →</button>
    </div>`;
  el.classList.remove('hidden');
}

async function loadDashboardSummary() {
  if (!state.user) return;
  const sm = await api('/api/v1/dashboard/summary').catch(() => null);
  if (sm) {
    state.summary = sm;
    renderDashboardSummary();
  }
}

async function loadCustomersPage() {
  if (!state.user) return;
  const filter = state.onlyOverdueCustomers ? 'overdue' : 'active';
  const params = new URLSearchParams({
    filter,
    sort: state.customerSort || 'priority',
    limit: String(state.pageSize),
    offset: String(state.customersPage.offset || 0),
  });
  if (state.searchQuery.trim()) params.set('q', state.searchQuery.trim());
  const res = await api(`/api/v1/customers?${params.toString()}`);
  const items = res.items || [];
  const total = Number(res.total ?? items.length);
  if (total > 0 && state.customersPage.offset >= total) {
    state.customersPage.offset = Math.max(0, Math.floor((total - 1) / state.pageSize) * state.pageSize);
    return loadCustomersPage();
  }
  state.customersPage = { items, total, offset: state.customersPage.offset };
  state.customers = items;
  if (state.selectedCustomer && !state.customers.some((x) => x.id === state.selectedCustomer.id)) {
    state.customers.push(state.selectedCustomer);
  }
  renderCustomersList();
}

async function loadUpcomingSessionsPage() {
  if (!state.user) return;
  const isCompleted = state.upcomingSessionsFilter === 'completed';
  if (isCompleted) {
    const cParams = new URLSearchParams({
      limit: String(state.pageSize),
      offset: String(state.completedSessionsPage.offset || 0),
    });
    if (state.upcomingSessionsStaff) cParams.set('staff', state.upcomingSessionsStaff);
    if (state.upcomingSessionsServiceId) cParams.set('service_id', state.upcomingSessionsServiceId);
    if (state.upcomingSessionsDateFrom) cParams.set('date_from', state.upcomingSessionsDateFrom);
    if (state.upcomingSessionsDateTo) cParams.set('date_to', state.upcomingSessionsDateTo);
    if (state.upcomingSessionsSort && state.upcomingSessionsSort !== 'schedule') cParams.set('sort', state.upcomingSessionsSort);
    if (state.upcomingSessionsSearch.trim()) cParams.set('q', state.upcomingSessionsSearch.trim());

    const [cRes, uCountsRes] = await Promise.all([
      api(`/api/v1/sessions/completed?${cParams.toString()}`).catch(() => null),
      api('/api/v1/sessions/upcoming?filter=all&limit=1&offset=0').catch(() => null),
    ]);
    if (uCountsRes && uCountsRes.counts) {
      state.upcomingSessionsPage.counts = uCountsRes.counts;
    }
    if (!cRes) return;
    const total = Number(cRes.total ?? (cRes.items || []).length);
    if (total > 0 && state.completedSessionsPage.offset >= total) {
      state.completedSessionsPage.offset = Math.max(0, Math.floor((total - 1) / state.pageSize) * state.pageSize);
      return loadUpcomingSessionsPage();
    }
    state.completedSessionsPage = {
      items: cRes.items || [],
      total,
      offset: state.completedSessionsPage.offset,
    };
    renderUpcomingSessionsTab();
    return;
  }

  const params = new URLSearchParams({
    filter: state.upcomingSessionsFilter || 'all',
    limit: String(state.pageSize),
    offset: String(state.upcomingSessionsPage.offset || 0),
  });
  if (state.upcomingSessionsStaff) params.set('staff', state.upcomingSessionsStaff);
  if (state.upcomingSessionsServiceId) params.set('service_id', state.upcomingSessionsServiceId);
  if (state.upcomingSessionsDateFrom) params.set('date_from', state.upcomingSessionsDateFrom);
  if (state.upcomingSessionsDateTo) params.set('date_to', state.upcomingSessionsDateTo);
  if (state.upcomingSessionsOnlySpecial) params.set('only_special', 'true');
  if (state.upcomingSessionsSort) params.set('sort', state.upcomingSessionsSort);
  if (state.upcomingSessionsSearch.trim()) params.set('q', state.upcomingSessionsSearch.trim());
  const res = await api(`/api/v1/sessions/upcoming?${params.toString()}`).catch(() => null);
  if (!res) return;
  const total = Number(res.total ?? (res.items || []).length);
  if (total > 0 && state.upcomingSessionsPage.offset >= total) {
    state.upcomingSessionsPage.offset = Math.max(0, Math.floor((total - 1) / state.pageSize) * state.pageSize);
    return loadUpcomingSessionsPage();
  }
  state.upcomingSessionsPage = {
    items: res.items || [],
    total,
    counts: res.counts || { all: 0, today: 0, scheduled: 0, unscheduled: 0, completed: 0 },
    offset: state.upcomingSessionsPage.offset,
  };
  renderUpcomingSessionsTab();
}

async function loadInstallmentsPage() {
  if (!state.user) return;
  const params = new URLSearchParams({
    filter: state.installmentFilter || 'overdue',
    limit: String(state.pageSize),
    offset: String(state.installmentsPage.offset || 0),
  });
  const res = await api(`/api/v1/finance/installments?${params.toString()}`).catch(() => null);
  if (!res) return;
  const total = Number(res.total ?? (res.items || []).length);
  if (total > 0 && state.installmentsPage.offset >= total) {
    state.installmentsPage.offset = Math.max(0, Math.floor((total - 1) / state.pageSize) * state.pageSize);
    return loadInstallmentsPage();
  }
  state.installmentsPage = {
    items: res.items || [],
    total,
    total_amount: Number(res.total_amount || 0),
    counts: res.counts || { overdue: 0, open: 0, paid: 0 },
    offset: state.installmentsPage.offset,
  };
  renderInstallmentsTab();
}

async function loadArchivePage() {
  if (!state.user) return;
  const q = state.archiveSearch.trim();
  const pkgParams = new URLSearchParams({
    limit: String(state.pageSize),
    offset: String(state.archivePackagesPage.offset || 0),
  });
  const custParams = new URLSearchParams({
    filter: 'archived',
    limit: String(state.pageSize),
    offset: String(state.archiveCustomersPage.offset || 0),
  });
  if (q) {
    pkgParams.set('q', q);
    custParams.set('q', q);
  }
  const [pkgRes, custRes] = await Promise.all([
    api(`/api/v1/packages/archived?${pkgParams.toString()}`).catch(() => ({ items: [], total: 0 })),
    api(`/api/v1/customers?${custParams.toString()}`).catch(() => ({ items: [], total: 0 })),
  ]);
  state.archivePackagesPage = {
    items: pkgRes.items || [],
    total: Number(pkgRes.total ?? (pkgRes.items || []).length),
    offset: state.archivePackagesPage.offset,
  };
  state.archiveCustomersPage = {
    items: custRes.items || [],
    total: Number(custRes.total ?? (custRes.items || []).length),
    offset: state.archiveCustomersPage.offset,
  };
  renderArchiveTab();
}

async function loadAllData() {
  if (!state.user) return;
  try {
    const [sm, svc, prodRes, staffRes, zonesRes, prof] = await Promise.all([
      api('/api/v1/dashboard/summary').catch(() => null),
      api('/api/v1/services'),
      api('/api/v1/products').catch(() => ({ items: [] })),
      api('/api/v1/resources').catch(() => ({ items: [] })),
      api('/api/v1/zones').catch(() => ({ items: [] })),
      api('/api/v1/settings/profile').catch(() => null),
    ]);
    if (sm) state.summary = sm;
    state.services = svc.items || [];
    state.products = prodRes.items || [];
    state.staff = (staffRes.items || []).filter((r) => r.role === 'specialist');
    state.zones = zonesRes.items || [];
    state.salonProfile = prof;

    renderDashboardSummary();
    renderServicesTab();

    const tasks = [loadCustomersPage()];
    if (!isSpecialistRole() && typeof loadRetentionData === 'function') {
      tasks.push(loadRetentionData());
    }
    if (state.user.role === 'salon_owner' && typeof loadOwnerSettingsData === 'function') {
      tasks.push(loadOwnerSettingsData());
    }
    if (state.section === 'upcoming-sessions') {
      if (state.sessionsViewMode === 'calendar' && typeof loadSessionsCalendarDay === 'function') {
        tasks.push(loadSessionsCalendarDay());
      } else {
        tasks.push(loadUpcomingSessionsPage());
      }
    }
    if (state.section === 'installments') tasks.push(loadInstallmentsPage());
    if (state.section === 'cash-register') {
      if (state.cashSubTab === 'audit' && typeof loadAuditLogsPage === 'function') {
        tasks.push(loadAuditLogsPage());
      } else if (typeof loadCashRegisterData === 'function') {
        tasks.push(loadCashRegisterData());
      }
    }
    if (state.section === 'archive') tasks.push(loadArchivePage());
    await Promise.all(tasks);

    if (state.section === 'customer-detail' && state.selectedCustomerId) {
      await renderCustomerDetail(state.selectedCustomerId);
    }
  } catch (err) {
    showToast(err.message, 'error');
  }
}
