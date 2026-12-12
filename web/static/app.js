(function () {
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
    searchQuery: '',
    onlyOverdueCustomers: false,
    installmentFilter: 'overdue', // overdue | open | paid
    archiveTab: 'packages', // packages | customers
    archiveSearch: '',
    customers: [],
    services: [],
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
    activeFormCtx: null, // { formId, formType, pads }
    desktopMode: false,
    desktopNeedsSetup: false,
    desktopSalonName: '',
  };

  try {
    localStorage.removeItem('salon_jwt');
    localStorage.removeItem('salon_user');
  } catch (_) {}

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
    return `${Number(v || 0).toLocaleString('tr-TR', { maximumFractionDigits: 2 })} ₺`;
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
      state.desktopMode = Boolean(cfg && cfg.desktop_mode);
      state.desktopNeedsSetup = Boolean(cfg && cfg.needs_setup);
      state.desktopSalonName = (cfg && cfg.salon_name) || '';

      if (state.desktopMode) {
        $('#auth-tabs')?.classList.add('hidden');
        $('#login-form')?.classList.add('hidden');
        $('#register-form')?.classList.add('hidden');
        $('#desktop-setup-form')?.classList.toggle('hidden', !state.desktopNeedsSetup);
        $('#desktop-login-form')?.classList.toggle('hidden', state.desktopNeedsSetup);
        if (state.desktopSalonName) {
          $('#desktop-salon-label').textContent = state.desktopSalonName;
        }
        return;
      }

      $('#desktop-setup-form')?.classList.add('hidden');
      $('#desktop-login-form')?.classList.add('hidden');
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
    $('#desktop-shutdown-btn')?.classList.toggle('hidden', !state.desktopMode);
    $('#desktop-tools-card')?.classList.toggle('hidden', !state.desktopMode);
    if (loggedIn) {
      $('#nav-user-name').textContent = state.user.full_name || 'MinimalDerma';
      activateSection(state.section || 'customers');
    } else if (state.desktopMode) {
      loadPublicAuthConfig();
    }
  }

  function activateSection(sec) {
    const allowed = ['customers', 'customer-detail', 'installments', 'archive', 'services'];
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
    const linked = state.receivables.filter((r) => r.package_id === pkg.id && r.status !== 'cancelled');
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
      const recArchived = Boolean(r.package_id && archPkgIds.has(r.package_id) && Number(r.remaining_balance || 0) <= 0.001);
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

  async function loadAllData() {
    if (!state.user) return;
    try {
      const [cust, svc, zonesRes, pkg, recs, prof] = await Promise.all([
        api('/api/v1/customers'),
        api('/api/v1/services'),
        api('/api/v1/zones').catch(() => ({ items: [] })),
        api('/api/v1/packages'),
        api('/api/v1/finance/receivables?only_open=false').catch(() => ({ items: [] })),
        api('/api/v1/settings/profile').catch(() => null),
      ]);
      state.customers = cust.items || [];
      state.services = svc.items || [];
      state.zones = zonesRes.items || [];
      state.packages = pkg.items || [];
      state.receivables = recs.items || [];
      state.salonProfile = prof;

      if (state.desktopMode) {
        api('/api/v1/desktop/info').then((info) => {
          if (info && info.data_dir) {
            $('#desktop-data-dir-label').textContent = `Veri klasörü: ${info.data_dir} (günlük otomatik yedeklenir)`;
          }
        }).catch(() => {});
      }

      renderCustomersList();
      renderInstallmentsTab();
      renderArchiveTab();
      renderServicesTab();
      if (state.section === 'customer-detail' && state.selectedCustomerId) {
        await renderCustomerDetail(state.selectedCustomerId);
      }
    } catch (err) {
      showToast(err.message, 'error');
    }
  }

  function renderCustomersList() {
    const overdueMap = overdueByCustomerMap();
    const allDueOrOverdue = allInstallmentsFlat().filter((i) => i.is_due_or_overdue);
    const overdueCount = allDueOrOverdue.filter((i) => i.is_overdue).length;
    const dueTodayCount = allDueOrOverdue.filter((i) => i.is_due_today).length;
    const totalUrgentAmt = allDueOrOverdue.reduce((acc, i) => acc + i.remaining, 0);
    const totalRemSessions = state.customers.reduce((acc, c) => acc + Number(c.remaining_sessions || 0), 0);

    // Topbar urgent badge (overdue + due today)
    const navBadge = $('#nav-overdue-count');
    if (allDueOrOverdue.length > 0) {
      navBadge.textContent = String(allDueOrOverdue.length);
      navBadge.classList.remove('hidden');
    } else {
      navBadge.classList.add('hidden');
    }

    const activeCustomers = state.customers.filter((c) => !isCustomerArchived(c));
    const archivedCustomersCount = state.customers.length - activeCustomers.length;
    const archivedPkgsCount = archivedPackageIdSet().size;

    // Topbar archive badge
    const archBadge = $('#nav-archive-count');
    if (archivedPkgsCount > 0) {
      archBadge.textContent = String(archivedPkgsCount);
      archBadge.classList.remove('hidden');
    } else {
      archBadge.classList.add('hidden');
    }

    // Home KPIs
    $('#kpi-cust-count').textContent = String(activeCustomers.length);
    $('#kpi-archive-sub').textContent = archivedCustomersCount > 0 ? `${archivedCustomersCount} tamamlanan müşteri arşivde` : '';
    $('#kpi-rem-sessions').textContent = String(totalRemSessions);
    $('#kpi-overdue-total').textContent = formatMoney(totalUrgentAmt);
    const overdueCard = $('#kpi-overdue-card');
    if (allDueOrOverdue.length > 0) {
      overdueCard.classList.add('alert-card');
      const parts = [];
      if (overdueCount > 0) parts.push(`${overdueCount} geciken`);
      if (dueTodayCount > 0) parts.push(`${dueTodayCount} bugün vadeli`);
      $('#kpi-overdue-sub').textContent = `${parts.join(' • ')} (${Object.keys(overdueMap).length} müşteri)`;
    } else {
      overdueCard.classList.remove('alert-card');
      $('#kpi-overdue-sub').textContent = 'Geciken veya bugün vadeli yok';
    }

    $('#filter-overdue-btn').classList.toggle('active-filter', state.onlyOverdueCustomers);

    const q = state.searchQuery.trim().toLowerCase();
    const filtered = activeCustomers.filter((c) => {
      if (state.onlyOverdueCustomers && !overdueMap[c.id]) return false;
      if (!q) return true;
      return (
        String(c.full_name || '').toLowerCase().includes(q) ||
        String(c.phone || '').toLowerCase().includes(q)
      );
    });

    // Sort overdue customers first, then due-today customers, then everyone else.
    filtered.sort((a, b) => {
      const ea = overdueMap[a.id];
      const eb = overdueMap[b.id];
      const scoreA = ea ? (ea.overdueCount > 0 ? ea.maxDays + 1 : 0.5) : -1;
      const scoreB = eb ? (eb.overdueCount > 0 ? eb.maxDays + 1 : 0.5) : -1;
      return scoreB - scoreA;
    });

    const tbody = $('#customers-body');
    tbody.innerHTML = filtered.length
      ? filtered.map((c) => {
          const total = Number(c.total_sessions || 0);
          const rem = Number(c.remaining_sessions || 0);
          const done = Number(c.completed_sessions || 0);
          const sessHTML = total > 0
            ? `<span class="badge ${rem > 0 ? 'confirmed' : 'neutral'}">${rem} / ${total} kalan</span> <span class="muted small">(${done} yapıldı)</span>`
            : '<span class="muted small">Paket yok</span>';

          const ov = overdueMap[c.id];
          const bal = Number(c.remaining_balance || 0);
          let payHTML = '<span class="badge confirmed">Borç Yok</span>';
          let rowCls = '';
          if (ov && ov.overdueCount > 0) {
            rowCls = 'row-overdue';
            const extra = ov.dueTodayCount > 0 ? ` + ${ov.dueTodayCount} bugün` : '';
            payHTML = `<span class="badge overdue">GECİKMİŞ • ${formatMoney(ov.amount)}</span><div class="muted small">${ov.overdueCount} geciken (${ov.maxDays} gün)${extra}</div>`;
          } else if (ov && ov.dueTodayCount > 0) {
            rowCls = 'row-due-today';
            payHTML = `<span class="badge pending">BUGÜN ÖDEME GÜNÜ • ${formatMoney(ov.amount)}</span><div class="muted small">${ov.dueTodayCount} taksit bugün vadeli</div>`;
          } else if (bal > 0) {
            payHTML = `<span class="badge neutral">Kalan: ${formatMoney(bal)}</span>`;
          }

          return `
            <tr class="row-clickable ${rowCls}" data-action="open-customer" data-id="${escapeHTML(c.id)}">
              <td>
                <strong>${escapeHTML(c.full_name)}</strong>
                <div class="muted small">${escapeHTML(c.phone)}</div>
              </td>
              <td>${sessHTML}</td>
              <td>${payHTML}</td>
              <td style="text-align:right;">
                <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(c.id)}">Detay →</button>
              </td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="4" class="muted" style="text-align:center;padding:32px;">${state.onlyOverdueCustomers ? 'Geciken veya bugün vadeli taksiti olan müşteri bulunmuyor.' : 'Henüz müşteri eklenmemiş. Sağ üstten "+ Yeni Müşteri" ekleyebilirsiniz.'}</td></tr>`;
  }

  async function openCustomerDetail(customerId) {
    state.selectedCustomerId = customerId;
    activateSection('customer-detail');
    await renderCustomerDetail(customerId);
  }

  async function renderCustomerDetail(customerId) {
    const c = state.customers.find((x) => x.id === customerId);
    if (!c) {
      activateSection('customers');
      return;
    }

    // Load quick session history, digital forms & payment ledger for this customer
    const [sRes, fRes, lRes] = await Promise.all([
      api(`/api/v1/customers/${customerId}/sessions`).catch(() => ({ items: [] })),
      api(`/api/v1/customers/${customerId}/forms`).catch(() => ({ items: [] })),
      api(`/api/v1/finance/customers/${customerId}/ledger`).catch(() => ({ transactions: [] })),
    ]);
    state.customerSessions = sRes.items || [];
    state.customerForms = fRes.items || [];
    state.customerTransactions = lRes.transactions || [];

    const svcMap = Object.fromEntries(state.services.map((s) => [s.id, s.name]));
    const allCustPkgs = state.packages.filter((p) => p.customer_id === customerId && p.status !== 'cancelled_settled' && p.status !== 'transferred');
    const activePkgs = allCustPkgs.filter((p) => !isPackageArchived(p));
    const archivedPkgs = allCustPkgs.filter((p) => isPackageArchived(p));
    const custInsts = allInstallmentsFlat()
      .filter((i) => i.customer_id === customerId && i.status !== 'cancelled' && !i.is_archived)
      .sort((a, b) => (a.due_date || '9999').localeCompare(b.due_date || '9999'));
    const overdueInsts = custInsts.filter((i) => i.is_overdue);
    const dueTodayInsts = custInsts.filter((i) => i.is_due_today);
    const urgentInsts = custInsts.filter((i) => i.is_due_or_overdue);
    const urgentSum = urgentInsts.reduce((acc, i) => acc + i.remaining, 0);

    $('#detail-cust-name').textContent = c.full_name;
    const metaParts = [c.phone];
    if (c.tc_kimlik_no) metaParts.push(`T.C: ${c.tc_kimlik_no}`);
    if (c.birth_date) metaParts.push(`Doğum: ${formatDateTR(c.birth_date)}`);
    if (c.skin_type_notes) metaParts.push(c.skin_type_notes);
    $('#detail-cust-meta').textContent = metaParts.join(' • ');

    const detailBadge = $('#detail-cust-overdue-badge');
    if (overdueInsts.length > 0) {
      detailBadge.textContent = 'Geciken Taksit Var';
      detailBadge.className = 'badge cancelled';
    } else if (dueTodayInsts.length > 0) {
      detailBadge.textContent = 'Bugün Taksit Günü';
      detailBadge.className = 'badge pending';
    } else {
      detailBadge.className = 'badge cancelled hidden';
    }

    $('#detail-kpi-sessions').textContent = `${Number(c.remaining_sessions || 0)} / ${Number(c.total_sessions || 0)}`;
    $('#detail-kpi-debt').textContent = formatMoney(c.remaining_balance || 0);
    $('#detail-kpi-overdue').textContent = formatMoney(urgentSum);
    $('#detail-kpi-overdue-card').classList.toggle('alert-card', urgentSum > 0);

    // Packages list (active only; finished & fully paid packages move to Archive card below)
    const pkgBox = $('#detail-packages-list');
    pkgBox.innerHTML = activePkgs.length
      ? activePkgs.map((p) => {
          const used = Math.max(0, Number(p.total_sessions || 0) - Number(p.remaining_sessions || 0));
          const pct = p.total_sessions > 0 ? Math.min(100, Math.round((used / p.total_sessions) * 100)) : 0;
          const zonesTxt = p.zone_names && p.zone_names.length ? p.zone_names.join(', ') : '';
          const canUse = p.status === 'active' && Number(p.remaining_sessions || 0) > 0;
          return `
            <div class="pkg-card">
              <div class="pkg-card-top">
                <div>
                  <strong>${escapeHTML(svcMap[p.service_id] || 'Hizmet')}</strong>
                  ${zonesTxt ? `<div class="muted small">${escapeHTML(zonesTxt)}</div>` : ''}
                  <div class="muted small" style="margin-top:2px;">${used} / ${p.total_sessions} seans yapıldı • <strong>${p.remaining_sessions} kalan</strong></div>
                </div>
                <div class="pill-row">
                  ${canUse
                    ? `<button type="button" class="btn xs accent" data-action="open-use-session" data-id="${escapeHTML(p.id)}">+ Seans İşle</button>`
                    : `<span class="badge pending">${p.remaining_sessions === 0 ? 'Ödeme Bekliyor' : escapeHTML(p.status)}</span>`}
                  <button type="button" class="btn xs ghost" data-action="edit-package" data-id="${escapeHTML(p.id)}">Düzenle</button>
                  <button type="button" class="btn xs danger-outline" data-action="delete-package" data-id="${escapeHTML(p.id)}">Sil</button>
                </div>
              </div>
              <div class="progress-track"><div class="progress-fill" style="width:${pct}%;"></div></div>
            </div>`;
        }).join('')
      : `<div class="muted small">${archivedPkgs.length > 0 ? 'Aktif paket yok. Tamamlanan paketler aşağıdaki Arşiv bölümünde yer alır.' : 'Bu müşteriye henüz paket tanımlanmamış. "+ Paket & Taksit Ekle" ile başlayın.'}</div>`;

    // Installments list
    const instBox = $('#detail-installments-list');
    instBox.innerHTML = custInsts.length
      ? custInsts.map((inst) => {
          let badge = '<span class="badge neutral">Bekliyor</span>';
          let rowCls = '';
          if (inst.status === 'paid') {
            badge = '<span class="badge paid">Ödendi</span>';
            rowCls = 'paid';
          } else if (inst.is_overdue) {
            badge = `<span class="badge overdue">GECİKMİŞ (${inst.overdue_days} gün)</span>`;
            rowCls = 'overdue';
          } else if (inst.is_due_today) {
            badge = '<span class="badge pending">BUGÜN ÖDEME GÜNÜ</span>';
            rowCls = 'due-today';
          }

          const canPay = inst.status !== 'paid' && inst.remaining > 0;
          const partialInfo = inst.paid_amount > 0 && inst.status !== 'paid'
            ? ` • ${formatMoney(inst.paid_amount)} ödendi / ${formatMoney(inst.amount)}`
            : '';
          return `
            <div class="inst-row ${rowCls}">
              <div>
                <strong>#${inst.installment_no} • ${inst.due_date ? escapeHTML(formatDateTR(inst.due_date)) : 'Vadesiz'}</strong>
                <div class="muted small">${escapeHTML(inst.description)}${escapeHTML(partialInfo)}</div>
              </div>
              <div class="pill-row">
                <strong>${formatMoney(inst.status === 'paid' ? inst.amount : inst.remaining)}</strong>
                ${badge}
                ${canPay ? `<button type="button" class="btn xs primary" data-action="open-pay" data-rec-id="${escapeHTML(inst.receivable_id)}" data-amount="${inst.remaining}" data-rec-rem="${inst.receivable_remaining}" data-label="${escapeHTML(inst.description)} (#${inst.installment_no})">Ödeme Al</button>` : ''}
                ${canPay && inst.installment_id ? `<button type="button" class="btn xs ghost" data-action="edit-installment" data-inst-id="${escapeHTML(inst.installment_id)}" data-due="${escapeHTML(inst.due_date || '')}" data-amount="${inst.amount}" data-label="${escapeHTML(inst.description)} (#${inst.installment_no})">Düzenle</button>` : ''}
                <button type="button" class="btn xs danger-outline" data-action="delete-installment" data-inst-id="${escapeHTML(inst.installment_id || '')}" data-rec-id="${escapeHTML(inst.receivable_id)}">Sil</button>
              </div>
            </div>`;
        }).join('')
      : '<div class="muted small">Kayıtlı taksit veya borç bulunmuyor.</div>';

    // Recorded payments list (Makbuz print + Bank Dekont view/attach)
    const payBox = $('#detail-payments-list');
    payBox.innerHTML = state.customerTransactions.length
      ? state.customerTransactions.map((tx) => {
          const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
          const methods = (tx.splits || []).map((sp) => METHOD_LABELS[sp.method] || sp.method).join(' + ') || 'Ödeme';
          const isRefund = tx.tx_type === 'refund';
          return `
            <div class="inst-row">
              <div>
                <strong>${isRefund ? '-' : '+'}${formatMoney(tx.total_amount)}</strong>
                <span class="badge neutral" style="margin-left:6px;">${escapeHTML(methods)}</span>
                <div class="muted small">${escapeHTML(dt)}${tx.note ? ' • ' + escapeHTML(tx.note) : ''}</div>
              </div>
              <div class="pill-row">
                <button type="button" class="btn xs ghost" data-action="print-makbuz" data-id="${escapeHTML(tx.id)}">Makbuz</button>
                ${tx.has_receipt
                  ? `<button type="button" class="btn xs primary" data-action="view-receipt" data-id="${escapeHTML(tx.id)}">Dekont</button>`
                  : `<button type="button" class="btn xs ghost" data-action="attach-receipt" data-id="${escapeHTML(tx.id)}">+ Dekont</button>`}
              </div>
            </div>`;
        }).join('')
      : '<div class="muted small">Henüz tahsilat kaydı yok. Ödeme aldığınızda makbuz yazdırabilir ve banka dekontu ekleyebilirsiniz.</div>';

    // Forms & Contracts list
    const formsBox = $('#detail-forms-list');
    formsBox.innerHTML = state.customerForms.length
      ? state.customerForms.map((f) => {
          const def = window.SalonForms.getFormDef(f.form_type);
          const dt = new Date(f.updated_at || f.created_at).toLocaleDateString('tr-TR');
          const badge = f.status === 'signed'
            ? '<span class="badge confirmed">İmzalandı</span>'
            : '<span class="badge neutral">Taslak</span>';
          return `
            <div class="inst-row">
              <div>
                <strong>${escapeHTML(f.title || def.short)}</strong>
                <div class="muted small">${escapeHTML(dt)} ${badge}</div>
              </div>
              <div class="pill-row">
                <button type="button" class="btn xs ghost" data-action="edit-form" data-id="${escapeHTML(f.id)}">Aç</button>
                <button type="button" class="btn xs primary" data-action="print-form" data-id="${escapeHTML(f.id)}">Yazdır</button>
                <button type="button" class="btn xs danger-outline" data-action="delete-form" data-id="${escapeHTML(f.id)}">Sil</button>
              </div>
            </div>`;
        }).join('')
      : '<div class="muted small">Henüz kayıtlı form yok. "+ Form Oluştur" ile sözleşme, onam veya seans takip formu doldurup A4 yazdırabilirsiniz.</div>';

    // Session history list
    const sessBox = $('#detail-sessions-list');
    sessBox.innerHTML = state.customerSessions.length
      ? state.customerSessions.map((s) => {
          const dt = new Date(s.performed_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
          const zTxt = s.zone_names && s.zone_names.length ? ` • ${s.zone_names.join(', ')}` : '';
          return `
            <div class="inst-row">
              <div>
                <strong>${escapeHTML(s.service_name)}</strong>
                <span class="badge neutral" style="margin-left:6px;">${s.session_no}. Seans / ${s.total_sessions}</span>
                <div class="muted small">${escapeHTML(dt)}${escapeHTML(zTxt)}</div>
              </div>
              <div class="pill-row">
                <span class="muted small">${escapeHTML(s.note || '—')}</span>
                <button type="button" class="btn xs ghost" data-action="edit-session" data-id="${escapeHTML(s.id)}">Düzenle</button>
                <button type="button" class="btn xs danger-outline" data-action="delete-session" data-id="${escapeHTML(s.id)}">Sil</button>
              </div>
            </div>`;
        }).join('')
      : '<div class="muted small">Henüz işlenmiş seans kaydı yok. Paketten "+ Seans İşle" dediğinizde burada tarih ve notuyla görünür.</div>';

    // Archived packages card inside Customer Detail
    const archCard = $('#detail-archive-card');
    if (archivedPkgs.length > 0) {
      archCard.classList.remove('hidden');
      $('#detail-archive-count').textContent = `${archivedPkgs.length} paket`;
      $('#detail-archive-list').innerHTML = archivedPkgs.map((p) => {
        const zonesTxt = p.zone_names && p.zone_names.length ? ` • ${p.zone_names.join(', ')}` : '';
        const dt = p.created_at ? new Date(p.created_at).toLocaleDateString('tr-TR') : '';
        return `
          <div class="inst-row paid">
            <div>
              <strong>${escapeHTML(svcMap[p.service_id] || 'Hizmet')}</strong>
              <span class="badge confirmed" style="margin-left:6px;">Tamamlandı & Ödendi</span>
              <div class="muted small">${p.total_sessions} / ${p.total_sessions} seans${escapeHTML(zonesTxt)}${dt ? ` • ${escapeHTML(dt)}` : ''}</div>
            </div>
            <div class="pill-row">
              <strong>${formatMoney(p.package_price || 0)}</strong>
              <button type="button" class="btn xs ghost" data-action="edit-package" data-id="${escapeHTML(p.id)}">Düzenle</button>
              <button type="button" class="btn xs danger-outline" data-action="delete-package" data-id="${escapeHTML(p.id)}">Sil</button>
            </div>
          </div>`;
      }).join('');
    } else {
      archCard.classList.add('hidden');
      $('#detail-archive-list').innerHTML = '';
    }
  }

  function renderInstallmentsTab() {
    const all = allInstallmentsFlat().filter((i) => i.status !== 'cancelled' && !i.is_archived);
    const overdueOrToday = all.filter((i) => i.is_due_or_overdue).sort((a, b) => (a.due_date || '').localeCompare(b.due_date || ''));
    const open = all.filter((i) => i.status !== 'paid').sort((a, b) => (a.due_date || '9999').localeCompare(b.due_date || '9999'));
    const paid = all.filter((i) => i.status === 'paid').sort((a, b) => (b.due_date || '').localeCompare(a.due_date || ''));

    $('#inst-tab-overdue').textContent = `Geciken & Bugün (${overdueOrToday.length})`;
    $('#inst-tab-open').textContent = `Tüm Açık Taksitler (${open.length})`;
    $('#inst-tab-paid').textContent = `Ödenenler (${paid.length})`;

    document.querySelectorAll('[data-inst-filter]').forEach((btn) => {
      btn.classList.toggle('active-filter', btn.dataset.instFilter === state.installmentFilter);
    });

    const list = state.installmentFilter === 'overdue' ? overdueOrToday : state.installmentFilter === 'open' ? open : paid;
    const sum = list.reduce((acc, i) => acc + (i.status === 'paid' ? i.amount : i.remaining), 0);
    $('#inst-summary-label').textContent = `${list.length} kayıt • Toplam ${formatMoney(sum)}`;

    const custPhoneMap = Object.fromEntries(state.customers.map((c) => [c.id, c.phone]));
    const tbody = $('#installments-body');
    tbody.innerHTML = list.length
      ? list.map((inst) => {
          let badge = '<span class="badge neutral">Bekliyor</span>';
          let rowCls = '';
          if (inst.status === 'paid') badge = '<span class="badge paid">Ödendi</span>';
          else if (inst.is_overdue) {
            badge = `<span class="badge overdue">${inst.overdue_days} gün gecikti</span>`;
            rowCls = 'row-overdue';
          } else if (inst.is_due_today) {
            badge = '<span class="badge pending">Bugün (Ödeme Günü)</span>';
            rowCls = 'row-due-today';
          }

          const canPay = inst.status !== 'paid' && inst.remaining > 0;
          const partialInfo = inst.paid_amount > 0 && inst.status !== 'paid'
            ? `<div class="muted small">${formatMoney(inst.paid_amount)} ödendi / ${formatMoney(inst.amount)}</div>`
            : '';
          return `
            <tr class="${rowCls}">
              <td>
                <a href="#" class="muted" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(inst.customer_id)}">${escapeHTML(inst.customer_name)}</a>
                <div class="muted small">${escapeHTML(custPhoneMap[inst.customer_id] || '')}</div>
              </td>
              <td>${escapeHTML(inst.description)} <span class="muted small">(#${inst.installment_no})</span>${partialInfo}</td>
              <td>${inst.due_date ? escapeHTML(formatDateTR(inst.due_date)) : '—'}</td>
              <td><strong>${formatMoney(inst.status === 'paid' ? inst.amount : inst.remaining)}</strong></td>
              <td>${badge}</td>
              <td style="text-align:right;">
                <div class="pill-row" style="justify-content:flex-end;">
                  ${canPay ? `<button type="button" class="btn xs primary" data-action="open-pay" data-rec-id="${escapeHTML(inst.receivable_id)}" data-amount="${inst.remaining}" data-rec-rem="${inst.receivable_remaining}" data-label="${escapeHTML(inst.customer_name)} — ${escapeHTML(inst.description)} (#${inst.installment_no})">Ödeme Al</button>` : ''}
                  ${canPay && inst.installment_id ? `<button type="button" class="btn xs ghost" data-action="edit-installment" data-inst-id="${escapeHTML(inst.installment_id)}" data-due="${escapeHTML(inst.due_date || '')}" data-amount="${inst.amount}" data-label="${escapeHTML(inst.customer_name)} — ${escapeHTML(inst.description)} (#${inst.installment_no})">Düzenle</button>` : ''}
                  <button type="button" class="btn xs danger-outline" data-action="delete-installment" data-inst-id="${escapeHTML(inst.installment_id || '')}" data-rec-id="${escapeHTML(inst.receivable_id)}">Sil</button>
                </div>
              </td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="6" class="muted" style="text-align:center;padding:32px;">${state.installmentFilter === 'overdue' ? 'Harika! Geciken veya bugün vadeli taksit bulunmuyor.' : 'Bu filtrede taksit kaydı yok.'}</td></tr>`;
  }

  function renderArchiveTab() {
    const svcMap = Object.fromEntries(state.services.map((s) => [s.id, s.name]));
    const custMap = Object.fromEntries(state.customers.map((c) => [c.id, c]));
    const q = state.archiveSearch.trim().toLowerCase();

    const archivedPkgs = state.packages
      .filter((p) => isPackageArchived(p))
      .sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')));

    const archivedCusts = state.customers.filter((c) => isCustomerArchived(c));

    $('#arch-tab-packages').textContent = `Tamamlanan Paketler (${archivedPkgs.length})`;
    $('#arch-tab-customers').textContent = `Arşivlenen Müşteriler (${archivedCusts.length})`;

    document.querySelectorAll('[data-archive-tab]').forEach((btn) => {
      btn.classList.toggle('active-filter', btn.dataset.archiveTab === state.archiveTab);
    });
    $('#archive-packages-wrap').classList.toggle('hidden', state.archiveTab !== 'packages');
    $('#archive-customers-wrap').classList.toggle('hidden', state.archiveTab !== 'customers');

    const filteredPkgs = archivedPkgs.filter((p) => {
      if (!q) return true;
      const c = custMap[p.customer_id] || {};
      const svc = svcMap[p.service_id] || '';
      const zones = (p.zone_names || []).join(' ');
      return (
        String(c.full_name || '').toLowerCase().includes(q) ||
        String(c.phone || '').toLowerCase().includes(q) ||
        svc.toLowerCase().includes(q) ||
        zones.toLowerCase().includes(q)
      );
    });

    $('#archive-packages-body').innerHTML = filteredPkgs.length
      ? filteredPkgs.map((p) => {
          const c = custMap[p.customer_id] || { full_name: 'Müşteri', phone: '' };
          const zonesTxt = p.zone_names && p.zone_names.length ? p.zone_names.join(', ') : '';
          const dt = p.created_at ? new Date(p.created_at).toLocaleDateString('tr-TR') : '—';
          return `
            <tr>
              <td>
                <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(p.customer_id)}">${escapeHTML(c.full_name)}</a>
                <div class="muted small">${escapeHTML(c.phone || '')}</div>
              </td>
              <td>
                <strong>${escapeHTML(svcMap[p.service_id] || 'Hizmet')}</strong>
                ${zonesTxt ? `<div class="muted small">${escapeHTML(zonesTxt)}</div>` : ''}
              </td>
              <td><span class="badge confirmed">${p.total_sessions} / ${p.total_sessions}</span></td>
              <td><strong>${formatMoney(p.package_price || 0)}</strong></td>
              <td>${escapeHTML(dt)}</td>
              <td style="text-align:right;">
                <div class="pill-row" style="justify-content:flex-end;">
                  <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(p.customer_id)}">Detay</button>
                  <button type="button" class="btn xs danger-outline" data-action="delete-package" data-id="${escapeHTML(p.id)}">Sil</button>
                </div>
              </td>
            </tr>`;
        }).join('')
      : '<tr><td colspan="6" class="muted" style="text-align:center;padding:32px;">Henüz arşivlenmiş paket yok. Seansı biten ve tüm taksitleri ödenen paketler otomatik olarak burada listelenir.</td></tr>';

    const filteredCusts = archivedCusts.filter((c) => {
      if (!q) return true;
      return (
        String(c.full_name || '').toLowerCase().includes(q) ||
        String(c.phone || '').toLowerCase().includes(q)
      );
    });

    $('#archive-customers-body').innerHTML = filteredCusts.length
      ? filteredCusts.map((c) => {
          const cnt = archivedPkgs.filter((p) => p.customer_id === c.id).length;
          return `
            <tr class="row-clickable" data-action="open-customer" data-id="${escapeHTML(c.id)}">
              <td>
                <strong>${escapeHTML(c.full_name)}</strong>
                <div class="muted small">${escapeHTML(c.phone)}</div>
              </td>
              <td>${cnt} tamamlanan paket (${Number(c.total_sessions || 0)} seans)</td>
              <td><span class="badge confirmed">Tamamlandı & Ödendi</span></td>
              <td style="text-align:right;">
                <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(c.id)}">Detay →</button>
              </td>
            </tr>`;
        }).join('')
      : '<tr><td colspan="4" class="muted" style="text-align:center;padding:32px;">Arşivlenmiş müşteri bulunmuyor.</td></tr>';
  }

  function renderServicesTab() {
    $('#services-body').innerHTML = state.services.length
      ? state.services.map((s) => `
          <tr>
            <td>
              <strong>${escapeHTML(s.name)}</strong>
              <div class="muted small">${escapeHTML(CATEGORY_LABELS[s.category] || 'Hizmet')}${s.supports_zones ? ' • Bölgeli' : ''}</div>
            </td>
            <td style="text-align:right;">
              <button type="button" class="btn xs danger-outline" data-action="delete-service" data-id="${escapeHTML(s.id)}">Sil</button>
            </td>
          </tr>`).join('')
      : '<tr><td colspan="2" class="muted">Henüz hizmet eklenmemiş.</td></tr>';

    $('#zones-list').innerHTML = state.zones.length
      ? state.zones.map((z) => `
          <span class="zone-chip">
            ${escapeHTML(z.name)}
            <button type="button" class="btn xs ghost" style="padding:1px 6px;border:0;" data-action="delete-zone" data-id="${escapeHTML(z.id)}" title="Sil">×</button>
          </span>`).join('')
      : '<span class="muted small">Henüz bölge eklenmemiş. "Hazır 14 Bölgeyi Yükle" butonuna basabilirsiniz.</span>';

    if (state.salonProfile) {
      $('#prof-display-name').value = state.salonProfile.display_name || state.salonProfile.salon_name || '';
      $('#prof-tagline').value = state.salonProfile.tagline || '';
      $('#prof-phone').value = state.salonProfile.phone || '';
      $('#prof-address').value = state.salonProfile.address || '';
      $('#prof-iban').value = state.salonProfile.iban || '';
      $('#prof-court-city').value = state.salonProfile.court_city || '';
    }
  }

  function renderSaleModalZones(serviceId) {
    const svc = state.services.find((s) => s.id === serviceId);
    const wrap = $('#sale-zones-wrap');
    const list = $('#sale-zones-list');
    if (!svc || !svc.supports_zones || !state.zones.length) {
      wrap.classList.add('hidden');
      list.innerHTML = '';
      return;
    }
    list.innerHTML = state.zones.map((z) => `
      <label class="zone-chip">
        <input type="checkbox" value="${escapeHTML(z.name)}" />
        <span>${escapeHTML(z.name)}</span>
      </label>`).join('');
    wrap.classList.remove('hidden');
  }

  function updateSalePreview() {
    const total = Number($('#sale-price').value || 0);
    const down = Number($('#sale-down').value || 0);
    const count = Number($('#sale-inst-count').value || 0);
    const rem = Math.max(0, total - down);
    $('#sale-down-method-wrap').classList.toggle('hidden', down <= 0);
    if (total <= 0) {
      $('#sale-preview').textContent = 'Ücretsiz / fiyatsız paket olarak kaydedilir.';
      return;
    }
    if (rem <= 0) {
      $('#sale-preview').textContent = `Peşin ödeme: ${formatMoney(total)} (taksit kalmaz).`;
      return;
    }
    if (count > 0) {
      const per = rem / count;
      $('#sale-preview').textContent = `${formatMoney(down)} peşinat + ${count} taksit × ~${formatMoney(per)} (Kalan: ${formatMoney(rem)})`;
    } else {
      $('#sale-preview').textContent = `${formatMoney(down)} peşinat + ${formatMoney(rem)} tek vadeli kalan borç.`;
    }
  }

  function openSaleModal() {
    if (!state.services.length) {
      showToast('Önce "Hizmetler" sekmesinden en az 1 hizmet ekleyin.', 'error');
      activateSection('services');
      return;
    }
    $('#sale-service').innerHTML = state.services
      .map((s) => `<option value="${escapeHTML(s.id)}">${escapeHTML(s.name)}</option>`)
      .join('');
    $('#sale-first-due').value = todayISO(30);
    const saleRecFile = $('#sale-receipt-file');
    if (saleRecFile) saleRecFile.value = '';
    renderSaleModalZones($('#sale-service').value);
    updateSalePreview();
    $('#sale-modal').classList.remove('hidden');
  }

  function openUseSessionModal(pkgId) {
    const pkg = state.packages.find((p) => p.id === pkgId);
    if (!pkg) return;
    const svc = state.services.find((s) => s.id === pkg.service_id);
    const nextNo = Number(pkg.total_sessions || 0) - Number(pkg.remaining_sessions || 0) + 1;
    $('#use-session-pkg-id').value = pkg.id;
    $('#use-session-note').value = '';
    $('#use-session-info').textContent = `${svc ? svc.name : 'Paket'} — ${nextNo}. seans işlenecek (Kalan: ${pkg.remaining_sessions} → ${pkg.remaining_sessions - 1})`;
    $('#use-session-modal').classList.remove('hidden');
  }

  function updatePayPreview() {
    const ctx = state.payCtx || { instRemaining: 0, recRemaining: 0 };
    const amt = Number($('#pay-amount').value || 0);
    const box = $('#pay-preview');
    if (amt <= 0) {
      box.className = 'settle-banner balance_due small';
      box.textContent = 'Tahsil edilecek tutarı giriniz.';
      return;
    }
    if (ctx.recRemaining > 0 && amt > ctx.recRemaining + 0.01) {
      box.className = 'settle-banner balance_due small';
      box.textContent = `Girilen tutar toplam kalan borçtan (${formatMoney(ctx.recRemaining)}) fazla olamaz.`;
      return;
    }
    box.className = 'settle-banner even small';
    if (ctx.recRemaining > 0 && Math.abs(amt - ctx.recRemaining) <= 0.01) {
      box.textContent = 'Tüm kalan borç tamamen kapanır.';
    } else if (amt > ctx.instRemaining + 0.01) {
      const extra = amt - ctx.instRemaining;
      box.textContent = `Bu taksit kapanır ve fazla ödenen ${formatMoney(extra)} otomatik olarak sonraki taksitlerden düşülür.`;
    } else if (amt < ctx.instRemaining - 0.01) {
      const left = ctx.instRemaining - amt;
      box.textContent = `Kısmi ödeme: Bu taksitten ${formatMoney(left)} kalır.`;
    } else {
      box.textContent = 'Bu taksit tamamen kapanır.';
    }
  }

  function openPayModal(receivableId, suggestedAmount, label, receivableRemaining) {
    const instRem = Number(suggestedAmount || 0);
    const recRem = Math.max(instRem, Number(receivableRemaining || instRem));
    state.payCtx = { instRemaining: instRem, recRemaining: recRem };
    $('#pay-receivable-id').value = receivableId;
    $('#pay-amount').value = instRem.toFixed(2);
    $('#pay-amount').max = recRem.toFixed(2);
    $('#pay-note').value = '';
    const payRecFile = $('#pay-receipt-file');
    if (payRecFile) payRecFile.value = '';
    $('#pay-fill-inst-btn').textContent = `Bu Taksit (${formatMoney(instRem)})`;
    $('#pay-fill-all-btn').textContent = `Tüm Kalan Borç (${formatMoney(recRem)})`;
    $('#pay-fill-all-btn').classList.toggle('hidden', recRem <= instRem + 0.01);
    $('#pay-modal-info').textContent = `${label || 'Taksit tahsilatı'} • Toplam kalan borç: ${formatMoney(recRem)}`;
    updatePayPreview();
    $('#pay-modal').classList.remove('hidden');
  }

  async function openCustomerReport(customerId) {
    try {
      const rep = await api(`/api/v1/customers/${customerId}/report`);
      const c = rep.customer;
      const sm = rep.summary;

      const pkgRows = (rep.packages || []).length
        ? rep.packages.map((p) => `
            <tr>
              <td>${escapeHTML(p.service_name)}${p.zone_names && p.zone_names.length ? `<div class="muted small">${escapeHTML(p.zone_names.join(', '))}</div>` : ''}</td>
              <td>${p.used_sessions} / ${p.total_sessions}</td>
              <td><strong>${p.remaining_sessions}</strong></td>
              <td>${formatMoney(p.package_price)}</td>
              <td>${escapeHTML(p.created_at)}</td>
            </tr>`).join('')
        : '<tr><td colspan="5" class="muted">Paket kaydı yok.</td></tr>';

      const sessRows = (rep.appointments || []).length
        ? rep.appointments.map((a) => `
            <tr>
              <td>${escapeHTML(a.local_date)} ${escapeHTML(a.local_time_range)}</td>
              <td>${escapeHTML(a.service_name)}${a.zone_names && a.zone_names.length ? ` (${escapeHTML(a.zone_names.join(', '))})` : ''}</td>
              <td>${escapeHTML(a.session_notes || '—')}</td>
            </tr>`).join('')
        : '<tr><td colspan="3" class="muted">Seans kaydı yok.</td></tr>';

      const txRows = (rep.transactions || []).length
        ? rep.transactions.map((t) => `
            <tr>
              <td>${escapeHTML(t.local_time)}</td>
              <td>${t.tx_type === 'refund' ? 'İade' : 'Ödeme'}</td>
              <td>${escapeHTML((t.methods || []).join(' + '))}</td>
              <td><strong>${t.tx_type === 'refund' ? '-' : '+'}${formatMoney(t.total_amount)}</strong></td>
              <td>${escapeHTML(t.note || '—')}</td>
            </tr>`).join('')
        : '<tr><td colspan="5" class="muted">Ödeme hareketi yok.</td></tr>';

      $('#print-sheet').innerHTML = `
        <div class="slip-header">
          <h2>${escapeHTML(rep.salon_name)}</h2>
          <div class="slip-subtitle">Müşteri Seans ve Ödeme Dökümü</div>
          <div class="slip-ref">Tarih: ${escapeHTML(rep.generated_at)}</div>
        </div>
        <table class="slip-table">
          <tr><td>Müşteri</td><td><strong>${escapeHTML(c.full_name)}</strong></td></tr>
          <tr><td>Telefon</td><td>${escapeHTML(c.phone)}</td></tr>
          <tr><td>Not</td><td>${escapeHTML(c.skin_type_notes || '—')}</td></tr>
        </table>
        <div class="report-kpi-row">
          <div class="report-kpi"><span>Yapılan Seans</span><strong>${sm.completed_sessions}</strong></div>
          <div class="report-kpi"><span>Kalan Paket Seansı</span><strong>${sm.package_remaining_sessions} / ${sm.package_total_sessions}</strong></div>
          <div class="report-kpi"><span>Toplam Ödenen</span><strong>${formatMoney(sm.total_paid)}</strong></div>
          <div class="report-kpi"><span>Kalan Borç</span><strong>${formatMoney(sm.remaining_balance)}</strong></div>
        </div>
        <h4 class="report-sec-title">1. Seans Paketleri</h4>
        <table class="report-table">
          <thead><tr><th>Hizmet / Bölgeler</th><th>Kullanılan</th><th>Kalan</th><th>Tutar</th><th>Tarih</th></tr></thead>
          <tbody>${pkgRows}</tbody>
        </table>
        <h4 class="report-sec-title">2. Yapılan Seanslar</h4>
        <table class="report-table">
          <thead><tr><th>Tarih</th><th>Hizmet / Bölge</th><th>Not</th></tr></thead>
          <tbody>${sessRows}</tbody>
        </table>
        <h4 class="report-sec-title">3. Ödeme Hareketleri</h4>
        <table class="report-table">
          <thead><tr><th>Tarih</th><th>İşlem</th><th>Yöntem</th><th>Tutar</th><th>Açıklama</th></tr></thead>
          <tbody>${txRows}</tbody>
        </table>
        <div class="slip-footer">${escapeHTML(rep.salon_name)} • ${escapeHTML(rep.generated_at)}</div>
      `;
      $('#print-modal-title').textContent = 'Müşteri Döküm Raporu';
      $('#print-modal-dialog').classList.remove('xl');
      setPrintOrientation(false);
      $('#print-modal').classList.remove('hidden');
    } catch (err) {
      showToast('Rapor hazırlanamadı: ' + err.message, 'error');
    }
  }

  function readFileAsDataURL(file) {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.addEventListener('load', () => resolve(String(reader.result || '')));
      reader.addEventListener('error', () => reject(new Error('Dosya okunamadı.')));
      reader.readAsDataURL(file);
    });
  }

  async function prepareReceiptAttachment(file) {
    if (!file) return { name: '', data: '' };
    const type = String(file.type || '').toLowerCase();
    if (type === 'application/pdf') {
      if (file.size > 4 * 1024 * 1024) {
        throw new Error('PDF dekont dosyası en fazla 4 MB olabilir.');
      }
      const data = await readFileAsDataURL(file);
      return { name: file.name || 'dekont.pdf', data };
    }
    if (!['image/png', 'image/jpeg', 'image/jpg', 'image/webp'].includes(type)) {
      throw new Error('Yalnızca PNG, JPG, WebP veya PDF dekont yüklenebilir.');
    }

    const rawURL = await readFileAsDataURL(file);
    if (file.size <= 500 * 1024) {
      return { name: file.name || 'dekont.jpg', data: rawURL };
    }

    // Auto-resize large smartphone photos cleanly to keep storage fast & lean.
    return new Promise((resolve, reject) => {
      const img = new Image();
      img.addEventListener('load', () => {
        const maxDim = 1600;
        let w = img.width;
        let h = img.height;
        if (w > maxDim || h > maxDim) {
          const scale = maxDim / Math.max(w, h);
          w = Math.round(w * scale);
          h = Math.round(h * scale);
        }
        const canvas = document.createElement('canvas');
        canvas.width = w;
        canvas.height = h;
        const ctx = canvas.getContext('2d');
        ctx.fillStyle = '#ffffff';
        ctx.fillRect(0, 0, w, h);
        ctx.drawImage(img, 0, 0, w, h);
        const compressed = canvas.toDataURL('image/jpeg', 0.82);
        const cleanName = (file.name || 'dekont').replace(/\.[^.]+$/, '') + '.jpg';
        resolve({ name: cleanName, data: compressed });
      });
      img.addEventListener('error', () => reject(new Error('Görsel okunamadı.')));
      img.src = rawURL;
    });
  }

  function openPaymentMakbuz(txId) {
    const tx = state.customerTransactions.find((t) => t.id === txId);
    const c = state.customers.find((x) => x.id === state.selectedCustomerId);
    if (!tx || !c) return;

    const prof = state.salonProfile || {};
    const salonName = prof.display_name || prof.salon_name || (state.user && state.user.full_name) || 'Güzellik Salonu';
    const salonAddr = prof.address || '';
    const salonPhone = prof.phone || '';
    const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
    const methods = (tx.splits || []).map((sp) => METHOD_LABELS[sp.method] || sp.method).join(' + ') || 'Ödeme';
    const rec = state.receivables.find((r) => r.id === tx.receivable_id);
    const recDesc = rec ? rec.description : (tx.note || 'Hizmet / Taksit Ödemesi');
    const makbuzNo = String(tx.id || '').slice(0, 8).toUpperCase();

    $('#print-modal-title').textContent = 'Tahsilat Makbuzu';
    $('#print-modal-dialog').classList.remove('xl');
    setPrintOrientation(false);
    $('#print-sheet').innerHTML = `
      <div class="doc-sheet">
        <div class="doc-head-row">
          <div>
            <div class="doc-brand">${escapeHTML(salonName)}</div>
            ${salonAddr ? `<div class="doc-tagline" style="font-style:normal;">${escapeHTML(salonAddr)}</div>` : ''}
            ${salonPhone ? `<div class="doc-tagline" style="font-style:normal;">Tel: ${escapeHTML(salonPhone)}</div>` : ''}
          </div>
          <div class="doc-title-center">TAHSİLAT MAKBUZU<br/><span style="font-size:10px;font-weight:500;">(ÖDEME DEKONTU)</span></div>
          <div class="doc-date-box">
            <div>No: #${escapeHTML(makbuzNo)}</div>
            <div>Tarih: ${escapeHTML(dt)}</div>
          </div>
        </div>

        <table class="doc-kv-table" style="margin-top:14px;font-size:12px;">
          <tr>
            <td style="width:50%;"><strong>Müşteri Adı Soyadı:</strong> ${escapeHTML(c.full_name)}</td>
            <td style="width:50%;"><strong>Telefon:</strong> ${escapeHTML(c.phone)}</td>
          </tr>
          <tr>
            <td><strong>Hizmet / Paket:</strong> ${escapeHTML(recDesc)}</td>
            <td><strong>Ödeme Yöntemi:</strong> ${escapeHTML(methods)}</td>
          </tr>
          <tr>
            <td><strong>Açıklama:</strong> ${escapeHTML(tx.note || '—')}</td>
            <td><strong>Güncel Kalan Borç:</strong> ${formatMoney(c.remaining_balance || 0)}</td>
          </tr>
        </table>

        <div style="border:1.5px solid #111827;border-radius:6px;padding:14px 16px;margin:16px 0;display:flex;justify-content:space-between;align-items:center;">
          <span style="font-size:13px;font-weight:600;">TAHSİL EDİLEN TUTAR</span>
          <strong style="font-size:20px;">${formatMoney(tx.total_amount)}</strong>
        </div>

        <div class="doc-contract-footer" style="margin-top:28px;border-top:1px solid #cbd5e1;padding-top:14px;">
          <div class="doc-sig-box" style="flex:1;">
            <strong>TESLİM ALAN (${escapeHTML(salonName)})</strong>
            <div style="height:48px;"></div>
            <div style="font-size:10px;color:#64748b;">Kaşe / İmza</div>
          </div>
          <div class="doc-sig-box" style="flex:1;">
            <strong>ÖDEMEYİ YAPAN (${escapeHTML(c.full_name)})</strong>
            <div style="height:48px;"></div>
            <div style="font-size:10px;color:#64748b;">İmza</div>
          </div>
        </div>
      </div>
    `;
    $('#print-modal').classList.remove('hidden');
  }

  async function openReceiptPreview(txId) {
    try {
      const rec = await api(`/api/v1/finance/payments/${txId}/receipt`);
      state.viewingReceipt = rec;
      $('#receipt-modal-title').textContent = rec.file_name || 'Banka Dekontu';
      $('#receipt-modal-sub').textContent = rec.mime_type === 'application/pdf' ? 'PDF Dekont Dosyası' : 'Dekont Görseli';
      const body = $('#receipt-preview-body');
      if (rec.mime_type === 'application/pdf') {
        body.innerHTML = `
          <div class="info-preview-box" style="padding:28px;">
            <strong>${escapeHTML(rec.file_name || 'dekont.pdf')}</strong>
            <p class="muted small" style="margin:8px 0 0;">PDF dekontu görüntülemek veya kaydetmek için yukarıdaki <strong>İndir / Aç</strong> butonuna tıklayın.</p>
          </div>`;
      } else {
        body.innerHTML = `<img src="${rec.data_url}" alt="Banka Dekontu" style="max-width:100%;max-height:66vh;border-radius:8px;border:1px solid var(--border);" />`;
      }
      $('#receipt-modal').classList.remove('hidden');
    } catch (err) {
      showToast('Dekont açılamadı: ' + err.message, 'error');
    }
  }

  function downloadViewingReceipt() {
    const rec = state.viewingReceipt;
    if (!rec || !rec.data_url) return;
    const parts = rec.data_url.split(',');
    if (parts.length < 2) return;
    const bin = atob(parts[1]);
    const arr = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
    const blob = new Blob([arr], { type: rec.mime_type || 'application/octet-stream' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = rec.file_name || 'dekont';
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 5000);
  }

  function renderEditPkgZones(serviceId, selectedZones) {
    const svc = state.services.find((s) => s.id === serviceId);
    const wrap = $('#edit-pkg-zones-wrap');
    const list = $('#edit-pkg-zones-list');
    if (!svc || !svc.supports_zones || !state.zones.length) {
      wrap.classList.add('hidden');
      list.innerHTML = '';
      return;
    }
    const sel = new Set(selectedZones || []);
    list.innerHTML = state.zones.map((z) => `
      <label class="zone-chip">
        <input type="checkbox" value="${escapeHTML(z.name)}" ${sel.has(z.name) ? 'checked' : ''} />
        <span>${escapeHTML(z.name)}</span>
      </label>`).join('');
    wrap.classList.remove('hidden');
  }

  function openEditPackageModal(pkgId) {
    const pkg = state.packages.find((p) => p.id === pkgId);
    if (!pkg) return;
    $('#edit-pkg-id').value = pkg.id;
    $('#edit-pkg-service').innerHTML = state.services
      .map((s) => `<option value="${escapeHTML(s.id)}" ${s.id === pkg.service_id ? 'selected' : ''}>${escapeHTML(s.name)}</option>`)
      .join('');
    $('#edit-pkg-total').value = Number(pkg.total_sessions || 1);
    $('#edit-pkg-remaining').value = Number(pkg.remaining_sessions || 0);
    $('#edit-pkg-price').value = Number(pkg.package_price || 0);
    renderEditPkgZones(pkg.service_id, pkg.zone_names || []);
    $('#edit-package-modal').classList.remove('hidden');
  }

  function openEditSessionModal(eventId) {
    const s = state.customerSessions.find((x) => x.id === eventId);
    if (!s) return;
    const d = new Date(s.performed_at);
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    $('#edit-sess-id').value = s.id;
    $('#edit-sess-info').textContent = `${s.service_name} — ${s.session_no}. Seans / ${s.total_sessions}`;
    $('#edit-sess-date').value = `${y}-${m}-${day}`;
    $('#edit-sess-note').value = s.note || '';
    $('#edit-session-modal').classList.remove('hidden');
  }

  function openEditInstallmentModal(instId, dueDate, amount, label) {
    $('#edit-inst-id').value = instId;
    $('#edit-inst-info').textContent = label || 'Taksit düzenle';
    $('#edit-inst-due').value = dueDate || todayISO();
    $('#edit-inst-amount').value = Number(amount || 0).toFixed(2);
    $('#edit-installment-modal').classList.remove('hidden');
  }

  function openEditCustomerModal() {
    const c = state.customers.find((x) => x.id === state.selectedCustomerId);
    if (!c) return;
    $('#edit-cust-name').value = c.full_name || '';
    $('#edit-cust-phone').value = c.phone || '';
    $('#edit-cust-address').value = c.address || '';
    $('#edit-cust-skin').value = c.skin_type_notes || '';
    $('#edit-cust-hair').value = c.hair_type || '';
    $('#edit-cust-concern').value = c.skin_concern || '';
    $('#edit-customer-modal').classList.remove('hidden');
  }

  function determinePackageFormTypes(svc, hasPrice, existingForms) {
    const existingTypes = new Set((existingForms || []).map((f) => f.form_type));
    const toCreate = [];

    if (hasPrice) {
      toCreate.push('installment_contract');
    }
    if (!existingTypes.has('general_consent')) {
      toCreate.push('general_consent');
    }

    const cat = String((svc && svc.category) || '').toLowerCase();
    const name = String((svc && svc.name) || '').toLocaleLowerCase('tr-TR');

    const isLaser = cat === 'laser_epilation' || name.includes('lazer') || name.includes('epilasyon') || name.includes('alex') || name.includes('diode') || name.includes('buz');
    const isSkin = cat === 'skin_care' || name.includes('cilt') || name.includes('bakım') || name.includes('hydra') || name.includes('peeling') || name.includes('dermapen');
    const isPmu = cat === 'brow_lash_pmu' || name.includes('kalıcı') || name.includes('makyaj') || name.includes('microblading') || name.includes('kaş') || name.includes('dudak') || name.includes('dipliner') || name.includes('eyeliner');

    if (isLaser) {
      if (!existingTypes.has('epilation_risk_consent')) toCreate.push('epilation_risk_consent');
      toCreate.push('laser_tracking');
    } else if (isSkin) {
      if (!existingTypes.has('skincare_risk_consent')) toCreate.push('skincare_risk_consent');
      toCreate.push('skincare_tracking');
    } else if (isPmu) {
      if (!existingTypes.has('pmu_consent')) toCreate.push('pmu_consent');
    }

    return toCreate;
  }

  async function autoCreateFormsForPackage(customerId, serviceId, newPkg, newRec, hasPrice) {
    const c = state.customers.find((x) => x.id === customerId);
    const svc = state.services.find((s) => s.id === serviceId);
    if (!c) return 0;

    const existingForms = state.customerForms || [];
    const formTypes = determinePackageFormTypes(svc, hasPrice, existingForms);
    if (!formTypes.length) return 0;

    const targetPkgs = newPkg ? [newPkg] : state.packages.filter((p) => p.customer_id === customerId);
    const targetRecs = newRec ? [newRec] : state.receivables.filter((r) => r.customer_id === customerId);

    let createdCount = 0;
    for (const ft of formTypes) {
      const def = window.SalonForms.getFormDef(ft);
      const payload = window.SalonForms.buildDefaultPayload(
        ft, c, targetPkgs, targetRecs, state.services, state.salonProfile, []
      );
      let title = def.title;
      if ((ft === 'laser_tracking' || ft === 'skincare_tracking' || ft === 'installment_contract') && svc && svc.name) {
        title = `${def.short} — ${svc.name}`;
      }
      try {
        await api(`/api/v1/customers/${customerId}/forms`, {
          method: 'POST',
          body: JSON.stringify({
            form_type: ft,
            title,
            status: 'draft',
            payload,
            handwritten_ack: '',
            customer_signature: '',
            staff_signature: '',
          }),
        });
        createdCount++;
      } catch (_) {}
    }
    return createdCount;
  }

  function openFormPickerModal() {
    const grid = $('#form-picker-grid');
    grid.innerHTML = window.SalonForms.FORM_DEFS.map((d) => `
      <button type="button" class="form-pick-card" data-action="pick-form-type" data-form-type="${escapeHTML(d.type)}">
        <strong>${escapeHTML(d.title)}</strong>
        <span>${escapeHTML(d.desc)}</span>
      </button>
    `).join('');
    $('#form-picker-modal').classList.remove('hidden');
  }

  function openFormEditorModal(formType, existingRecord) {
    const c = state.customers.find((x) => x.id === state.selectedCustomerId);
    if (!c) return;
    const def = window.SalonForms.getFormDef(formType);
    const record = existingRecord || {
      id: null,
      form_type: formType,
      title: def.title,
      payload: window.SalonForms.buildDefaultPayload(
        formType, c, state.packages, state.receivables, state.services, state.salonProfile, state.customerSessions
      ),
      handwritten_ack: '',
      customer_signature: '',
      staff_signature: '',
    };

    $('#form-editor-title').textContent = def.title;
    $('#form-editor-subtitle').textContent = `${c.full_name} • ${c.phone}`;
    $('#form-editor-dialog').classList.toggle('xl', Boolean(def.landscape));

    const bodyEl = $('#form-editor-body');
    bodyEl.innerHTML = window.SalonForms.renderEditorHTML(
      formType, record.payload, record, c, state.salonProfile
    );
    $('#form-picker-modal').classList.add('hidden');
    $('#form-editor-modal').classList.remove('hidden');

    // Initialize digital signature canvases after modal is visible so dimensions are non-zero.
    const pads = {};
    const custCanvas = bodyEl.querySelector('[data-sig-pad="customer"]');
    if (custCanvas) {
      pads.customer = window.SalonForms.initSignaturePad(custCanvas, record.customer_signature);
    }
    const staffCanvas = bodyEl.querySelector('[data-sig-pad="staff"]');
    if (staffCanvas) {
      pads.staff = window.SalonForms.initSignaturePad(staffCanvas, record.staff_signature);
    }

    state.activeFormCtx = {
      formId: record.id || null,
      formType,
      pads,
    };
  }

  async function saveActiveForm(andPrint) {
    const ctx = state.activeFormCtx;
    if (!ctx || !state.selectedCustomerId) return;
    const c = state.customers.find((x) => x.id === state.selectedCustomerId);
    if (!c) return;

    const def = window.SalonForms.getFormDef(ctx.formType);
    const data = window.SalonForms.collectEditorData($('#form-editor-body'), ctx.formType, ctx.pads);
    const reqBody = {
      form_type: ctx.formType,
      title: def.title,
      status: data.status,
      payload: data.payload,
      handwritten_ack: data.handwritten_ack,
      customer_signature: data.customer_signature,
      staff_signature: data.staff_signature,
    };

    try {
      let saved;
      if (ctx.formId) {
        saved = await api(`/api/v1/customers/${state.selectedCustomerId}/forms/${ctx.formId}`, {
          method: 'PUT',
          body: JSON.stringify(reqBody),
        });
      } else {
        saved = await api(`/api/v1/customers/${state.selectedCustomerId}/forms`, {
          method: 'POST',
          body: JSON.stringify(reqBody),
        });
      }
      $('#form-editor-modal').classList.add('hidden');
      showToast('Form kaydedildi.');
      await renderCustomerDetail(state.selectedCustomerId);
      if (andPrint && saved) {
        openPrintForm(saved);
      }
    } catch (err) {
      showToast('Form kaydedilemedi: ' + err.message, 'error');
    }
  }

  function setPrintOrientation(landscape) {
    let tag = document.getElementById('print-orientation-style');
    if (!tag) {
      tag = document.createElement('style');
      tag.id = 'print-orientation-style';
      document.head.appendChild(tag);
    }
    tag.textContent = landscape
      ? '@media print { @page { size: A4 landscape; margin: 8mm; } }'
      : '@media print { @page { size: A4 portrait; margin: 10mm; } }';
  }

  function openPrintForm(record) {
    const c = state.customers.find((x) => x.id === state.selectedCustomerId);
    if (!c || !record) return;
    const def = window.SalonForms.getFormDef(record.form_type);
    $('#print-modal-title').textContent = record.title || def.title;
    $('#print-modal-dialog').classList.toggle('xl', Boolean(def.landscape));
    setPrintOrientation(Boolean(def.landscape));
    $('#print-sheet').innerHTML = window.SalonForms.renderPrintableHTML(record, c, state.salonProfile);
    $('#print-modal').classList.remove('hidden');
  }

  // Event Wiring (Zero inline JS handlers)
  document.addEventListener('DOMContentLoaded', () => {
    $('#tab-login').addEventListener('click', () => {
      $('#tab-login').classList.add('active');
      $('#tab-register').classList.remove('active');
      $('#login-form').classList.remove('hidden');
      $('#register-form').classList.add('hidden');
    });
    $('#tab-register').addEventListener('click', () => {
      $('#tab-register').classList.add('active');
      $('#tab-login').classList.remove('active');
      $('#register-form').classList.remove('hidden');
      $('#login-form').classList.add('hidden');
    });

    let slugTouched = false;
    $('#reg-salon-slug').addEventListener('input', () => { slugTouched = true; });
    $('#reg-salon-name').addEventListener('input', (e) => {
      if (!slugTouched) $('#reg-salon-slug').value = toSlug(e.target.value);
    });

    $('#desktop-setup-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      $('#auth-error').classList.add('hidden');
      const fd = new FormData(e.target);
      const pw = String(fd.get('password') || '');
      const pw2 = String(fd.get('password_confirm') || '');
      if (pw !== pw2) {
        $('#auth-error').textContent = 'Şifreler uyuşmuyor.';
        $('#auth-error').classList.remove('hidden');
        return;
      }
      try {
        const res = await api('/api/v1/auth/desktop-setup', {
          method: 'POST',
          body: JSON.stringify({
            salon_name: String(fd.get('salon_name') || '').trim(),
            password: pw,
          }),
        });
        state.desktopNeedsSetup = false;
        setAuth(res.user);
        showToast('Yerel kurulum tamamlandı!');
      } catch (err) {
        $('#auth-error').textContent = err.message;
        $('#auth-error').classList.remove('hidden');
      }
    });

    $('#desktop-login-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      $('#auth-error').classList.add('hidden');
      const fd = new FormData(e.target);
      try {
        const res = await api('/api/v1/auth/desktop-login', {
          method: 'POST',
          body: JSON.stringify({ password: String(fd.get('password') || '') }),
        });
        e.target.reset();
        setAuth(res.user);
        showToast('Hoş geldiniz!');
      } catch (err) {
        $('#auth-error').textContent = err.message;
        $('#auth-error').classList.remove('hidden');
      }
    });

    $('#desktop-shutdown-btn').addEventListener('click', async () => {
      if (!window.confirm('MinimalDerma uygulamasını kapatmak istediğinize emin misiniz?')) return;
      try {
        await api('/api/v1/desktop/shutdown', { method: 'POST', body: '{}' });
      } catch (_) {}
      document.body.innerHTML = '<div style="display:grid;place-items:center;min-height:100vh;font-family:sans-serif;color:#334155;"><div style="text-align:center;"><h2>Uygulama Kapatıldı</h2><p>Bu pencereyi güvenle kapatabilirsiniz.</p></div></div>';
      window.close();
    });

    $('#desktop-backup-btn').addEventListener('click', () => {
      window.location.href = '/api/v1/desktop/backup';
    });

    $('#desktop-restore-btn').addEventListener('click', () => {
      $('#desktop-restore-input').click();
    });

    $('#desktop-restore-input').addEventListener('change', async (e) => {
      const file = e.target.files && e.target.files[0];
      e.target.value = '';
      if (!file) return;
      if (!window.confirm('Seçilen yedek dosyası mevcut yerel verilerin üzerine yazılacak. Devam edilsin mi?')) return;
      try {
        const text = await file.text();
        await api('/api/v1/desktop/restore', { method: 'POST', body: text });
        showToast('Yedek başarıyla geri yüklendi!');
        await loadAllData();
      } catch (err) {
        showToast('Yedek geri yüklenemedi: ' + err.message, 'error');
      }
    });

    $('#desktop-password-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await api('/api/v1/auth/desktop-password', {
          method: 'POST',
          body: JSON.stringify({
            current_password: String(fd.get('current_password') || ''),
            new_password: String(fd.get('new_password') || ''),
          }),
        });
        e.target.reset();
        showToast('Yerel şifre güncellendi.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#desktop-reset-btn').addEventListener('click', async () => {
      if (!window.confirm('DİKKAT: Bu işlem mevcut salonu, yerel şifreyi, oturumu, tüm müşterileri, paketleri, taksitleri, formları ve günlük yedekleri kalıcı olarak silecektir. Devam etmek istiyor musunuz?')) return;
      if (!window.confirm('Son onay: Salon tamamen silinip ilk kurulum ekranına dönülsün mü?')) return;
      try {
        await api('/api/v1/desktop/reset', { method: 'POST', body: '{}' });
        state.user = null;
        state.selectedCustomerId = null;
        state.customers = [];
        state.services = [];
        state.zones = [];
        state.packages = [];
        state.receivables = [];
        state.customerForms = [];
        state.customerSessions = [];
        state.salonProfile = null;
        state.desktopNeedsSetup = true;
        state.desktopSalonName = '';
        await loadPublicAuthConfig();
        renderShell();
        showToast('Salon ve oturum bilgileri silindi.');
      } catch (err) {
        showToast('Salon silinemedi: ' + err.message, 'error');
      }
    });

    $('#login-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      $('#auth-error').classList.add('hidden');
      const body = Object.fromEntries(new FormData(e.target));
      body.tenant_slug = toSlug(body.tenant_slug);
      try {
        const res = await api('/api/v1/auth/login', { method: 'POST', body: JSON.stringify(body) });
        setAuth(res.user);
        showToast('Hoş geldiniz!');
      } catch (err) {
        $('#auth-error').textContent = 'Giriş başarısız: ' + err.message;
        $('#auth-error').classList.remove('hidden');
      }
    });

    $('#register-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      $('#auth-error').classList.add('hidden');
      const body = Object.fromEntries(new FormData(e.target));
      body.slug = toSlug(body.slug || body.salon_name);
      body.timezone = 'Europe/Istanbul';
      try {
        const res = await api('/api/v1/auth/register-tenant', { method: 'POST', body: JSON.stringify(body) });
        setAuth(res.user);
        showToast('Salon oluşturuldu!');
      } catch (err) {
        $('#auth-error').textContent = 'Kayıt başarısız: ' + err.message;
        $('#auth-error').classList.remove('hidden');
      }
    });

    $('#logout-btn').addEventListener('click', () => logout(true));

    document.querySelectorAll('.nav-pill').forEach((btn) => {
      btn.addEventListener('click', () => activateSection(btn.dataset.section));
    });

    $('#cust-search').addEventListener('input', (e) => {
      state.searchQuery = e.target.value;
      renderCustomersList();
    });

    $('#filter-overdue-btn').addEventListener('click', () => {
      state.onlyOverdueCustomers = !state.onlyOverdueCustomers;
      renderCustomersList();
    });

    $('#kpi-overdue-card').addEventListener('click', () => {
      state.installmentFilter = 'overdue';
      activateSection('installments');
      renderInstallmentsTab();
    });

    $('#open-new-cust-btn').addEventListener('click', () => {
      $('#customer-form').reset();
      $('#new-customer-modal').classList.remove('hidden');
    });

    $('#back-to-customers-btn').addEventListener('click', () => {
      state.selectedCustomerId = null;
      activateSection('customers');
    });

    $('#detail-print-btn').addEventListener('click', () => {
      if (state.selectedCustomerId) openCustomerReport(state.selectedCustomerId);
    });

    $('#detail-delete-btn').addEventListener('click', async () => {
      if (!state.selectedCustomerId) return;
      if (!window.confirm('Bu müşteriyi kalıcı olarak silmek istediğinize emin misiniz?')) return;
      try {
        await api(`/api/v1/customers/${state.selectedCustomerId}`, { method: 'DELETE' });
        showToast('Müşteri silindi.');
        state.selectedCustomerId = null;
        activateSection('customers');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#open-sale-modal-btn').addEventListener('click', openSaleModal);
    $('#sale-service').addEventListener('change', (e) => {
      renderSaleModalZones(e.target.value);
      const svc = state.services.find((s) => s.id === e.target.value);
      if (svc && svc.price > 0) {
        const sess = Number($('#sale-sessions').value || 1);
        $('#sale-price').value = Number(svc.price) * sess;
      }
      updateSalePreview();
    });
    ['#sale-sessions', '#sale-price', '#sale-down', '#sale-inst-count'].forEach((sel) => {
      $(sel).addEventListener('input', updateSalePreview);
    });

    $('#customer-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      const payload = {
        full_name: String(fd.get('full_name') || '').trim(),
        phone: normalizePhoneE164(fd.get('phone')),
        skin_type_notes: String(fd.get('skin_type_notes') || '').trim(),
        whatsapp_opt_in: true,
        email_opt_in: false,
      };
      try {
        const created = await api('/api/v1/customers', { method: 'POST', body: JSON.stringify(payload) });
        $('#new-customer-modal').classList.add('hidden');
        showToast('Müşteri eklendi.');
        await loadAllData();
        if (created && created.id) {
          await openCustomerDetail(created.id);
        }
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#sale-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!state.selectedCustomerId) return;
      const serviceId = $('#sale-service').value;
      const totalSessions = Number($('#sale-sessions').value || 0);
      const price = Number($('#sale-price').value || 0);
      const down = Number($('#sale-down').value || 0);
      const instCount = Number($('#sale-inst-count').value || 0);
      const firstDue = $('#sale-first-due').value || todayISO(30);
      const zones = Array.from(document.querySelectorAll('#sale-zones-list input[type="checkbox"]:checked')).map((b) => b.value);

      try {
        let createdRec = null;
        let createdPkg = null;
        if (price > 0) {
          const splits = down > 0 ? [{ method: $('#sale-down-method').value, amount: down }] : [];
          let receipt = { name: '', data: '' };
          const saleFile = $('#sale-receipt-file')?.files?.[0];
          if (down > 0 && saleFile) {
            receipt = await prepareReceiptAttachment(saleFile);
          }
          createdRec = await api('/api/v1/finance/package-sales', {
            method: 'POST',
            body: JSON.stringify({
              customer_id: state.selectedCustomerId,
              service_id: serviceId,
              total_sessions: totalSessions,
              package_price: price,
              zone_names: zones,
              down_payment: down,
              installment_count: instCount,
              first_due_date: firstDue,
              interval_days: 30,
              initial_splits: splits,
              receipt_name: receipt.name,
              receipt_data: receipt.data,
            }),
          });
        } else {
          createdPkg = await api('/api/v1/packages', {
            method: 'POST',
            body: JSON.stringify({
              customer_id: state.selectedCustomerId,
              service_id: serviceId,
              total_sessions: totalSessions,
              package_price: 0,
              zone_names: zones,
            }),
          });
        }
        $('#sale-modal').classList.add('hidden');
        await loadAllData();

        const targetPkg = createdPkg || (createdRec && createdRec.package_id
          ? state.packages.find((p) => p.id === createdRec.package_id)
          : state.packages.find((p) => p.customer_id === state.selectedCustomerId && p.service_id === serviceId));
        const targetRec = createdRec
          ? (state.receivables.find((r) => r.id === createdRec.id) || createdRec)
          : null;

        const formCount = await autoCreateFormsForPackage(
          state.selectedCustomerId, serviceId, targetPkg, targetRec, price > 0
        );
        if (formCount > 0 && state.selectedCustomerId) {
          await renderCustomerDetail(state.selectedCustomerId);
          showToast(`Paket, taksit planı ve ${formCount} ilgili form otomatik oluşturuldu.`);
        } else {
          showToast('Paket ve taksit planı kaydedildi.');
        }
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#use-session-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const pkgId = $('#use-session-pkg-id').value;
      const note = $('#use-session-note').value.trim();
      try {
        const res = await api(`/api/v1/packages/${pkgId}/use-session`, {
          method: 'POST',
          body: JSON.stringify({ note }),
        });
        $('#use-session-modal').classList.add('hidden');
        showToast(`${res.session_no}. seans işlendi.`);
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#pay-amount').addEventListener('input', updatePayPreview);
    $('#pay-fill-inst-btn').addEventListener('click', () => {
      if (!state.payCtx) return;
      $('#pay-amount').value = state.payCtx.instRemaining.toFixed(2);
      updatePayPreview();
    });
    $('#pay-fill-all-btn').addEventListener('click', () => {
      if (!state.payCtx) return;
      $('#pay-amount').value = state.payCtx.recRemaining.toFixed(2);
      updatePayPreview();
    });

    $('#pay-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const recId = $('#pay-receivable-id').value;
      const amount = Number($('#pay-amount').value || 0);
      const method = $('#pay-method').value;
      const note = $('#pay-note').value.trim();
      try {
        let receipt = { name: '', data: '' };
        const payFile = $('#pay-receipt-file')?.files?.[0];
        if (payFile) {
          receipt = await prepareReceiptAttachment(payFile);
        }
        await api('/api/v1/finance/payments', {
          method: 'POST',
          body: JSON.stringify({
            receivable_id: recId,
            note,
            splits: [{ method, amount }],
            receipt_name: receipt.name,
            receipt_data: receipt.data,
          }),
        });
        $('#pay-modal').classList.add('hidden');
        showToast(`${formatMoney(amount)} ödeme kaydedildi.`);
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#service-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await api('/api/v1/services', {
          method: 'POST',
          body: JSON.stringify({
            name: String(fd.get('name') || '').trim(),
            category: fd.get('category') || 'laser_epilation',
            supports_zones: fd.has('supports_zones'),
            pricing_mode: 'fixed',
            duration_min: 30,
            buffer_min: 0,
            price: 0,
          }),
        });
        e.target.reset();
        showToast('Hizmet eklendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#seed-zones-btn').addEventListener('click', async () => {
      try {
        const res = await api('/api/v1/zones/seed-defaults', { method: 'POST', body: '{}' });
        showToast(`${res.inserted} hazır lazer bölgesi yüklendi.`);
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#zone-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        await api('/api/v1/zones', {
          method: 'POST',
          body: JSON.stringify({
            name: String(fd.get('name') || '').trim(),
            body_group: 'body',
            duration_min: 15,
            price: 0,
            recommended_interval_days: 42,
          }),
        });
        e.target.reset();
        showToast('Bölge eklendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#do-print-btn').addEventListener('click', () => window.print());

    $('#receipt-download-btn').addEventListener('click', downloadViewingReceipt);
    $('#receipt-delete-btn').addEventListener('click', async () => {
      const rec = state.viewingReceipt;
      if (!rec) return;
      if (!window.confirm('Bu ödemeye ekli banka dekontunu silmek istediğinize emin misiniz?')) return;
      try {
        await api(`/api/v1/finance/payments/${rec.transaction_id}/receipt`, { method: 'DELETE' });
        $('#receipt-modal').classList.add('hidden');
        state.viewingReceipt = null;
        showToast('Dekont silindi.');
        if (state.selectedCustomerId) await renderCustomerDetail(state.selectedCustomerId);
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#attach-receipt-input').addEventListener('change', async (e) => {
      const file = e.target.files && e.target.files[0];
      e.target.value = '';
      const txId = state.attachReceiptTxId;
      state.attachReceiptTxId = null;
      if (!file || !txId) return;
      try {
        const att = await prepareReceiptAttachment(file);
        await api(`/api/v1/finance/payments/${txId}/receipt`, {
          method: 'PUT',
          body: JSON.stringify({ file_name: att.name, data_url: att.data }),
        });
        showToast('Banka dekontu ödemeye eklendi.');
        if (state.selectedCustomerId) await renderCustomerDetail(state.selectedCustomerId);
      } catch (err) {
        showToast('Dekont eklenemedi: ' + err.message, 'error');
      }
    });

    $('#detail-edit-btn').addEventListener('click', openEditCustomerModal);
    $('#open-form-picker-btn').addEventListener('click', openFormPickerModal);
    $('#form-save-btn').addEventListener('click', () => saveActiveForm(false));
    $('#form-save-print-btn').addEventListener('click', () => saveActiveForm(true));

    $('#edit-pkg-service').addEventListener('change', (e) => {
      renderEditPkgZones(e.target.value, []);
    });

    $('#edit-package-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const pkgId = $('#edit-pkg-id').value;
      const total = Number($('#edit-pkg-total').value || 0);
      const rem = Number($('#edit-pkg-remaining').value || 0);
      if (rem > total) {
        showToast('Kalan seans toplam seanstan büyük olamaz.', 'error');
        return;
      }
      const zones = Array.from(document.querySelectorAll('#edit-pkg-zones-list input[type="checkbox"]:checked')).map((b) => b.value);
      try {
        await api(`/api/v1/packages/${pkgId}`, {
          method: 'PATCH',
          body: JSON.stringify({
            service_id: $('#edit-pkg-service').value,
            zone_names: zones,
            has_zone_names: true,
            total_sessions: total,
            remaining_sessions: rem,
            package_price: Number($('#edit-pkg-price').value || 0),
          }),
        });
        $('#edit-package-modal').classList.add('hidden');
        showToast('Paket bilgileri güncellendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#edit-session-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!state.selectedCustomerId) return;
      const eventId = $('#edit-sess-id').value;
      try {
        await api(`/api/v1/customers/${state.selectedCustomerId}/sessions/${eventId}`, {
          method: 'PATCH',
          body: JSON.stringify({
            session_date: $('#edit-sess-date').value,
            note: $('#edit-sess-note').value.trim(),
          }),
        });
        $('#edit-session-modal').classList.add('hidden');
        showToast('Seans kaydı güncellendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#edit-installment-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const instId = $('#edit-inst-id').value;
      try {
        await api(`/api/v1/finance/installments/${instId}`, {
          method: 'PATCH',
          body: JSON.stringify({
            due_date: $('#edit-inst-due').value,
            amount: Number($('#edit-inst-amount').value || 0),
          }),
        });
        $('#edit-installment-modal').classList.add('hidden');
        showToast('Taksit güncellendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#edit-customer-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!state.selectedCustomerId) return;
      const fd = new FormData(e.target);
      try {
        await api(`/api/v1/customers/${state.selectedCustomerId}`, {
          method: 'PATCH',
          body: JSON.stringify({
            full_name: String(fd.get('full_name') || '').trim(),
            phone: normalizePhoneE164(fd.get('phone')),
            address: String(fd.get('address') || '').trim(),
            skin_type_notes: String(fd.get('skin_type_notes') || '').trim(),
            hair_type: String(fd.get('hair_type') || '').trim(),
            skin_concern: String(fd.get('skin_concern') || '').trim(),
          }),
        });
        $('#edit-customer-modal').classList.add('hidden');
        showToast('Müşteri bilgileri güncellendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#salon-profile-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      try {
        state.salonProfile = await api('/api/v1/settings/profile', {
          method: 'PUT',
          body: JSON.stringify({
            display_name: String(fd.get('display_name') || '').trim(),
            tagline: String(fd.get('tagline') || '').trim(),
            phone: String(fd.get('phone') || '').trim(),
            address: String(fd.get('address') || '').trim(),
            iban: String(fd.get('iban') || '').trim(),
            court_city: String(fd.get('court_city') || '').trim(),
          }),
        });
        showToast('Salon form başlığı kaydedildi.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    document.querySelectorAll('[data-inst-filter]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.installmentFilter = btn.dataset.instFilter;
        renderInstallmentsTab();
      });
    });

    document.querySelectorAll('[data-archive-tab]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.archiveTab = btn.dataset.archiveTab;
        renderArchiveTab();
      });
    });

    $('#archive-search').addEventListener('input', (e) => {
      state.archiveSearch = e.target.value;
      renderArchiveTab();
    });

    // Global delegated click handler (CSP-strict: zero inline onclicks)
    document.addEventListener('click', async (e) => {
      const themeBtn = e.target.closest('[data-toggle-theme]');
      if (themeBtn) {
        const cur = document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
        applyTheme(cur === 'dark' ? 'light' : 'dark');
        return;
      }

      const closeBtn = e.target.closest('[data-close-modal]');
      if (closeBtn) {
        $(`#${closeBtn.dataset.closeModal}`)?.classList.add('hidden');
        return;
      }

      if (e.target.classList.contains('modal-backdrop')) {
        e.target.classList.add('hidden');
        return;
      }

      const sigClearBtn = e.target.closest('[data-sig-clear]');
      if (sigClearBtn && state.activeFormCtx && state.activeFormCtx.pads) {
        const key = sigClearBtn.dataset.sigClear;
        state.activeFormCtx.pads[key]?.clear();
        return;
      }

      const el = e.target.closest('[data-action]');
      if (!el) return;
      const action = el.dataset.action;

      if (action === 'open-customer') {
        e.preventDefault();
        await openCustomerDetail(el.dataset.id);
      } else if (action === 'pick-form-type') {
        openFormEditorModal(el.dataset.formType, null);
      } else if (action === 'edit-form') {
        const rec = state.customerForms.find((f) => f.id === el.dataset.id);
        if (rec) openFormEditorModal(rec.form_type, rec);
      } else if (action === 'print-form') {
        const rec = state.customerForms.find((f) => f.id === el.dataset.id);
        if (rec) openPrintForm(rec);
      } else if (action === 'delete-form') {
        if (!window.confirm('Bu formu silmek istediğinize emin misiniz?')) return;
        try {
          await api(`/api/v1/customers/${state.selectedCustomerId}/forms/${el.dataset.id}`, { method: 'DELETE' });
          showToast('Form silindi.');
          await renderCustomerDetail(state.selectedCustomerId);
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'open-use-session') {
        openUseSessionModal(el.dataset.id);
      } else if (action === 'edit-package') {
        openEditPackageModal(el.dataset.id);
      } else if (action === 'edit-session') {
        openEditSessionModal(el.dataset.id);
      } else if (action === 'edit-installment') {
        openEditInstallmentModal(el.dataset.instId, el.dataset.due, el.dataset.amount, el.dataset.label);
      } else if (action === 'delete-package') {
        if (!window.confirm('Bu seans paketini ve bağlı tüm taksit/ödeme kayıtlarını kalıcı olarak silmek istediğinize emin misiniz?')) return;
        try {
          await api(`/api/v1/packages/${el.dataset.id}`, { method: 'DELETE' });
          showToast('Seans paketi silindi.');
          await loadAllData();
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'delete-installment') {
        if (!window.confirm('Bu taksit kaydını kalıcı olarak silmek istediğinize emin misiniz?')) return;
        try {
          const instId = el.dataset.instId;
          const url = instId
            ? `/api/v1/finance/installments/${instId}`
            : `/api/v1/finance/receivables/${el.dataset.recId}`;
          await api(url, { method: 'DELETE' });
          showToast('Taksit silindi.');
          await loadAllData();
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'delete-session') {
        if (!state.selectedCustomerId) return;
        if (!window.confirm('Bu seans kaydını silip pakete +1 seans hakkını geri yüklemek istediğinize emin misiniz?')) return;
        try {
          await api(`/api/v1/customers/${state.selectedCustomerId}/sessions/${el.dataset.id}`, { method: 'DELETE' });
          showToast('Seans kaydı silindi (+1 seans geri eklendi).');
          await loadAllData();
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'open-pay') {
        openPayModal(el.dataset.recId, el.dataset.amount, el.dataset.label, el.dataset.recRem);
      } else if (action === 'print-makbuz') {
        openPaymentMakbuz(el.dataset.id);
      } else if (action === 'view-receipt') {
        await openReceiptPreview(el.dataset.id);
      } else if (action === 'attach-receipt') {
        state.attachReceiptTxId = el.dataset.id;
        $('#attach-receipt-input').click();
      } else if (action === 'delete-service') {
        if (!window.confirm('Bu hizmeti silmek istediğinize emin misiniz?')) return;
        try {
          await api(`/api/v1/services/${el.dataset.id}`, { method: 'DELETE' });
          showToast('Hizmet silindi.');
          await loadAllData();
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'delete-zone') {
        try {
          await api(`/api/v1/zones/${el.dataset.id}`, { method: 'DELETE' });
          showToast('Bölge silindi.');
          await loadAllData();
        } catch (err) {
          showToast(err.message, 'error');
        }
      }
    });

    initTheme();
    restoreSession();
  });
})();
