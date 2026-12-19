// MinimalDerma — Phase 1 Operations: Cash Register & Z-Report, One-Click WhatsApp Reminders,
// Package Lifecycle (Freeze / Unfreeze / Transfer / Settle-Cancel) & Split Payment for Product Sales.

/* ==================== 1. ONE-CLICK WHATSAPP REMINDERS (wa.me) ==================== */

function toWhatsAppDigits(rawPhone) {
  let digits = String(rawPhone || '').replace(/\D+/g, '');
  if (!digits) return '';
  if (digits.startsWith('00')) digits = digits.slice(2);
  if (digits.startsWith('0') && digits.length === 11) digits = '90' + digits.slice(1);
  else if (digits.startsWith('5') && digits.length === 10) digits = '90' + digits;
  return digits;
}

function getSalonDisplayName() {
  return (state.salonProfile && (state.salonProfile.display_name || state.salonProfile.salon_name)) || 'MinimalDerma';
}

function openWhatsAppChat(rawPhone, message) {
  const digits = toWhatsAppDigits(rawPhone);
  if (!digits || digits.length < 10) {
    showToast('Müşterinin geçerli bir telefon numarası kayıtlı değil.', 'error');
    return;
  }
  const url = `https://wa.me/${digits}?text=${encodeURIComponent(message || '')}`;
  window.open(url, '_blank', 'noopener');
}

function sendWhatsAppSessionReminder(pkgId) {
  const list = (state.upcomingSessionsPage && state.upcomingSessionsPage.items) || [];
  const it = list.find((x) => x.package_id === pkgId);
  if (!it) {
    showToast('Seans kaydı bulunamadı.', 'error');
    return;
  }
  const salon = getSalonDisplayName();
  const svcTitle = it.sub_type ? `${it.service_name} (${it.sub_type})` : (it.service_name || 'bakım');
  let msg = '';
  if (it.next_session_date) {
    const dtStr = formatDateTR(it.next_session_date);
    const timePart = it.next_session_time ? ` saat ${it.next_session_time}` : '';
    const staffPart = it.effective_staff_name ? ` Uzmanınız: ${it.effective_staff_name}.` : '';
    msg = `Merhaba Sayın ${it.customer_name}, ${salon} olarak ${dtStr}${timePart} tarihinde ${svcTitle} (${it.next_session_no}. Seans) randevunuzu hatırlatmak isteriz.${staffPart} Görüşmek üzere!`;
  } else {
    msg = `Merhaba Sayın ${it.customer_name}, ${salon} olarak ${svcTitle} paketinizde ${it.remaining_sessions} seans hakkınız bulunmaktadır. Bir sonraki seans randevunuzu planlamak için bize dönüş yapabilirsiniz.`;
  }
  openWhatsAppChat(it.customer_phone, msg);
}

function sendWhatsAppInstallmentReminder({ phone, customerName, dueDate, amount, isOverdue }) {
  const salon = getSalonDisplayName();
  const amtText = formatMoney(amount || 0);
  const dueText = dueDate ? formatDateTR(dueDate) : 'güncel';
  const msg = isOverdue
    ? `Merhaba Sayın ${customerName}, ${salon} olarak ${dueText} vadeli ${amtText} tutarındaki taksit ödemenizi nazikçe hatırlatmak isteriz. Ödeme yaptıysanız bu mesajı dikkate almayınız. İyi günler dileriz.`
    : `Merhaba Sayın ${customerName}, ${salon} olarak ${dueText} tarihli ${amtText} tutarındaki taksit ödemenizi hatırlatmak isteriz. İyi günler dileriz.`;
  openWhatsAppChat(phone, msg);
}

function sendWhatsAppCustomerGreeting(customer) {
  if (!customer) return;
  const salon = getSalonDisplayName();
  const msg = `Merhaba Sayın ${customer.full_name}, ${salon} ekibinden ulaşıyoruz. Size nasıl yardımcı olabiliriz?`;
  openWhatsAppChat(customer.phone, msg);
}

/* ==================== 2. CASH REGISTER & SUMMARY REPORTS ==================== */

function initCashRegisterDefaults() {
  if (!state.cashFrom || !state.cashTo) {
    const today = todayISO();
    state.cashFrom = today;
    state.cashTo = today;
    state.cashPreset = 'today';
  }
  if (!state.cashTxFilter) state.cashTxFilter = 'all';
  if (state.cashTxSearch === undefined) state.cashTxSearch = '';
}

async function loadCashRegisterData() {
  if (!state.user) return;
  initCashRegisterDefaults();
  const params = new URLSearchParams({
    from: state.cashFrom,
    to: state.cashTo,
  });
  const [cashRes, summaryRes] = await Promise.all([
    api(`/api/v1/finance/cash-register?${params.toString()}`).catch((err) => {
      showToast(err.message || 'Kasa raporu yüklenemedi.', 'error');
      return null;
    }),
    api(`/api/v1/reports/summary?${params.toString()}`).catch(() => null),
  ]);
  if (cashRes) state.cashReport = cashRes;
  if (summaryRes) state.analyticsSummary = summaryRes;
  renderCashRegisterTab();
}

function getFilteredCashTransactions() {
  const rep = state.cashReport;
  const allTxs = rep && Array.isArray(rep.recent_transactions) ? rep.recent_transactions : [];
  const f = state.cashTxFilter || 'all';
  const q = String(state.cashTxSearch || '').trim().toLocaleLowerCase('tr-TR');
  return allTxs.filter((tx) => {
    if (f === 'refund' && tx.tx_type !== 'refund') return false;
    if (['cash', 'credit_card', 'bank_transfer', 'gift_card'].includes(f)) {
      if (tx.tx_type === 'refund') return false;
      const hasM = (tx.splits || []).some((sp) => sp.method === f);
      if (!hasM) return false;
    }
    if (q) {
      const hay = `${tx.customer_name || ''} ${tx.note || ''}`.toLocaleLowerCase('tr-TR');
      if (!hay.includes(q)) return false;
    }
    return true;
  });
}

function renderCashRegisterTab() {
  initCashRegisterDefaults();
  const fromEl = $('#cash-date-from');
  const toEl = $('#cash-date-to');
  if (fromEl && fromEl.value !== state.cashFrom) fromEl.value = state.cashFrom;
  if (toEl && toEl.value !== state.cashTo) toEl.value = state.cashTo;

  document.querySelectorAll('[data-cash-preset]').forEach((btn) => {
    btn.classList.toggle('active-filter', btn.dataset.cashPreset === state.cashPreset);
  });

  const rep = state.cashReport;
  const tbody = $('#cash-tx-body');
  if (!rep) {
    if (tbody) tbody.innerHTML = '<tr><td colspan="6" class="muted" style="text-align:center;padding:28px;">Kasa verisi yükleniyor...</td></tr>';
    return;
  }

  const allTxs = Array.isArray(rep.recent_transactions) ? rep.recent_transactions : [];
  const colCount = allTxs.filter((t) => t.tx_type !== 'refund').length;
  const refCount = allTxs.filter((t) => t.tx_type === 'refund').length;

  $('#cash-kpi-net').textContent = formatMoney(rep.net_cash_in || 0);
  $('#cash-kpi-net-sub').textContent = `${colCount} tahsilat • ${refCount} iade`;
  $('#cash-kpi-in').textContent = formatMoney(rep.total_collections || 0);
  $('#cash-kpi-out').textContent = formatMoney(rep.total_refunds || 0);
  $('#cash-kpi-open').textContent = formatMoney(rep.total_open_receivables || 0);
  $('#cash-kpi-overdue-sub').textContent = Number(rep.total_overdue_amount || 0) > 0
    ? `Geciken: ${formatMoney(rep.total_overdue_amount)}`
    : 'Geciken alacak yok';

  const methodsGrid = $('#cash-methods-grid');
  if (methodsGrid) {
    const byMethod = Array.isArray(rep.by_method) ? rep.by_method : [];
    const totalCol = Math.max(0.01, Number(rep.total_collections || 0));
    const visibleMethods = byMethod.filter((m) => m.method !== 'gift_card' || m.collections > 0 || m.refunds > 0);
    methodsGrid.innerHTML = visibleMethods.map((m) => {
      const label = METHOD_LABELS[m.method] || m.method;
      const pct = Number(rep.total_collections || 0) > 0 ? Math.min(100, Math.round((Number(m.collections || 0) / totalCol) * 100)) : 0;
      return `
        <div class="cash-method-card">
          <div class="cash-method-head">
            <strong>${escapeHTML(label)}</strong>
            <span class="badge neutral">%${pct}</span>
          </div>
          <div class="cash-method-net">${formatMoney(m.net || 0)}</div>
          <div class="cash-bar-track"><div class="cash-bar-fill" style="width:${pct}%;"></div></div>
          <div class="muted small" style="display:flex;justify-content:space-between;gap:8px;margin-top:6px;">
            <span>Tahsilat: ${formatMoney(m.collections || 0)}</span>
            <span>İade: ${formatMoney(m.refunds || 0)}</span>
          </div>
        </div>`;
    }).join('');
  }

  // Period Summary & Top Salon Services (from GET /api/v1/reports/summary)
  const sm = state.analyticsSummary;
  const periodBadge = $('#cash-period-badge');
  const periodLabelTop = rep.from_date === rep.to_date
    ? formatDateTR(rep.from_date)
    : `${formatDateTR(rep.from_date)} – ${formatDateTR(rep.to_date)}`;
  if (periodBadge) periodBadge.textContent = periodLabelTop;

  const setText = (sel, val) => { const el = $(sel); if (el) el.textContent = val; };
  setText('#sum-kpi-sessions', String(Number((sm && sm.sessions_performed_count) || 0)));
  setText('#sum-kpi-packages', String(Number((sm && sm.packages_sold_count) || 0)));
  setText('#sum-kpi-packages-amt', formatMoney((sm && sm.packages_sold_amount) || 0));
  setText('#sum-kpi-new-cust', String(Number((sm && sm.new_customers_count) || 0)));
  setText('#sum-kpi-total-cust', `Toplam: ${Number((sm && sm.total_customers) || 0)}`);
  setText('#sum-kpi-active-pkgs', String(Number((sm && sm.active_packages) || 0)));

  const topSvcEl = $('#sum-top-services-list');
  if (topSvcEl) {
    const list = (sm && Array.isArray(sm.top_salon_services) && sm.top_salon_services.length)
      ? sm.top_salon_services
      : [];
    const maxScore = Math.max(1, ...list.map((s) => Number(s.sessions_done || 0) || Number(s.packages_sold || 0)));
    topSvcEl.innerHTML = list.length
      ? list.map((s, idx) => {
          const score = Number(s.sessions_done || 0) || Number(s.packages_sold || 0);
          const pct = Math.max(6, Math.min(100, Math.round((score / maxScore) * 100)));
          const metaParts = [];
          if (Number(s.sessions_done || 0) > 0) metaParts.push(`${s.sessions_done} seans işlendi`);
          if (Number(s.packages_sold || 0) > 0) metaParts.push(`${s.packages_sold} paket satıldı`);
          if (Number(s.package_revenue || 0) > 0) metaParts.push(formatMoney(s.package_revenue));
          return `
            <div class="rank-row">
              <div class="rank-row-head">
                <div>
                  <span class="muted small" style="margin-right:6px;">#${idx + 1}</span>
                  <strong>${escapeHTML(s.service_name || 'Hizmet')}</strong>
                </div>
                <span class="small muted">${escapeHTML(metaParts.join(' • '))}</span>
              </div>
              <div class="cash-bar-track"><div class="cash-bar-fill" style="width:${pct}%;"></div></div>
            </div>`;
        }).join('')
      : '<div class="muted small">Seçilen tarih aralığında işlenmiş seans veya paket satışı bulunmuyor.</div>';
  }

  const staffSessEl = $('#sum-staff-sessions-list');
  if (staffSessEl) {
    const sList = (sm && Array.isArray(sm.staff_sessions) && sm.staff_sessions.length)
      ? sm.staff_sessions
      : [];
    const maxSess = Math.max(1, ...sList.map((x) => Number(x.sessions_done || 0)));
    staffSessEl.innerHTML = sList.length
      ? sList.map((st, idx) => {
          const pct = Math.max(6, Math.min(100, Math.round((Number(st.sessions_done || 0) / maxSess) * 100)));
          return `
            <div class="rank-row">
              <div class="rank-row-head">
                <div>
                  <span class="muted small" style="margin-right:6px;">#${idx + 1}</span>
                  <strong>${escapeHTML(st.staff_name || 'Belirtilmedi')}</strong>
                </div>
                <span class="badge confirmed">${Number(st.sessions_done || 0)} seans</span>
              </div>
              <div class="cash-bar-track"><div class="cash-bar-fill" style="width:${pct}%;"></div></div>
            </div>`;
        }).join('')
      : '<div class="muted small">Seçilen tarih aralığında uzman bazlı işlenmiş seans kaydı yok.</div>';
  }

  // Filter transactions client-side by method/type + search
  const filtered = getFilteredCashTransactions();

  const sumEl = $('#cash-tx-summary');
  if (sumEl) {
    const periodLabel = rep.from_date === rep.to_date
      ? formatDateTR(rep.from_date)
      : `${formatDateTR(rep.from_date)} – ${formatDateTR(rep.to_date)}`;
    const filteredNet = filtered.reduce((acc, tx) => acc + (tx.tx_type === 'refund' ? -Number(tx.total_amount || 0) : Number(tx.total_amount || 0)), 0);
    sumEl.textContent = `${periodLabel} • ${filtered.length} işlem listeleniyor (Net: ${formatMoney(filteredNet)})`;
  }

  if (!tbody) return;
  tbody.innerHTML = filtered.length
    ? filtered.map((tx) => {
        const isRefund = tx.tx_type === 'refund';
        const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' });
        const rawSplits = Array.isArray(tx.splits) ? tx.splits : [];
        const methodBadges = rawSplits.length > 1
          ? rawSplits.map((sp) => `<span class="badge neutral">${escapeHTML(METHOD_LABELS[sp.method] || sp.method)} ${escapeHTML(formatMoney(sp.amount || 0))}</span>`).join(' ')
          : `<span class="badge neutral">${escapeHTML(rawSplits[0] ? (METHOD_LABELS[rawSplits[0].method] || rawSplits[0].method) : 'Ödeme')}</span>`;
        return `
          <tr>
            <td class="small muted" style="white-space:nowrap;">${escapeHTML(dt)}</td>
            <td>
              <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(tx.customer_id)}">${escapeHTML(tx.customer_name || 'Müşteri')}</a>
            </td>
            <td class="small">${escapeHTML(tx.note || (isRefund ? 'İade' : 'Tahsilat'))}</td>
            <td><div class="pill-row">${isRefund ? '<span class="badge cancelled">İade</span>' : ''}${methodBadges}</div></td>
            <td style="text-align:right;white-space:nowrap;">
              <strong style="color:${isRefund ? 'var(--danger)' : 'var(--success-fg)'};">${isRefund ? '-' : '+'}${formatMoney(tx.total_amount || 0)}</strong>
            </td>
            <td style="text-align:right;white-space:nowrap;">
              <div class="pill-row" style="justify-content:flex-end;">
                ${!isRefund ? `<button type="button" class="btn xs ghost" data-action="print-makbuz" data-id="${escapeHTML(tx.id)}">Makbuz</button>` : ''}
                ${tx.has_receipt ? `<button type="button" class="btn xs primary" data-action="view-receipt" data-id="${escapeHTML(tx.id)}">Dekont</button>` : ''}
                <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(tx.customer_id)}">Müşteri</button>
              </div>
            </td>
          </tr>`;
      }).join('')
    : '<tr><td colspan="6" class="muted" style="text-align:center;padding:32px;">Seçilen tarih aralığında kasa hareketi bulunmuyor.</td></tr>';
}

function printCashRegisterReport() {
  const rep = state.cashReport;
  if (!rep) {
    showToast('Yazdırılacak kasa raporu bulunamadı.', 'error');
    return;
  }
  const salon = getSalonDisplayName();
  const periodLabel = rep.from_date === rep.to_date
    ? formatDateTR(rep.from_date)
    : `${formatDateTR(rep.from_date)} – ${formatDateTR(rep.to_date)}`;
  const nowStr = new Date().toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
  const byMethod = (rep.by_method || []).filter((m) => m.method !== 'gift_card' || m.collections > 0 || m.refunds > 0);
  const txs = rep.recent_transactions || [];

  const methodsRows = byMethod.map((m) => `
    <tr>
      <td><strong>${escapeHTML(METHOD_LABELS[m.method] || m.method)}</strong></td>
      <td style="text-align:right;">${escapeHTML(formatMoney(m.collections || 0))}</td>
      <td style="text-align:right;">${escapeHTML(formatMoney(m.refunds || 0))}</td>
      <td style="text-align:right;"><strong>${escapeHTML(formatMoney(m.net || 0))}</strong></td>
    </tr>`).join('');

  const txRows = txs.length
    ? txs.map((tx) => {
        const isRefund = tx.tx_type === 'refund';
        const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' });
        const splitsTxt = (tx.splits || []).map((sp) => (tx.splits.length > 1 ? `${METHOD_LABELS[sp.method] || sp.method} (${formatMoney(sp.amount)})` : (METHOD_LABELS[sp.method] || sp.method))).join(' + ');
        return `
          <tr>
            <td>${escapeHTML(dt)}</td>
            <td>${escapeHTML(tx.customer_name || '')}</td>
            <td>${escapeHTML(tx.note || (isRefund ? 'İade' : 'Tahsilat'))}</td>
            <td>${escapeHTML(splitsTxt)}</td>
            <td style="text-align:right;"><strong>${isRefund ? '-' : '+'}${escapeHTML(formatMoney(tx.total_amount || 0))}</strong></td>
          </tr>`;
      }).join('')
    : '<tr><td colspan="5" style="text-align:center;color:#64748b;">Bu dönemde işlem yok.</td></tr>';

  const sm = state.analyticsSummary;
  const topSvcs = (sm && Array.isArray(sm.top_salon_services)) ? sm.top_salon_services : [];
  const topSvcSection = topSvcs.length
    ? `
    <h4 style="margin:0 0 8px;">Dönem Özeti & En Çok İşlem Yapılan Hizmetler</h4>
    <div class="muted small" style="margin-bottom:8px;">
      İşlenen Seans: <strong>${Number(sm.sessions_performed_count || 0)}</strong> •
      Satılan Paket: <strong>${Number(sm.packages_sold_count || 0)}</strong> (${escapeHTML(formatMoney(sm.packages_sold_amount || 0))}) •
      Yeni Müşteri: <strong>${Number(sm.new_customers_count || 0)}</strong>
    </div>
    <table class="data-table" style="margin-bottom:18px;">
      <thead>
        <tr>
          <th>Hizmet</th>
          <th style="text-align:right;">İşlenen Seans</th>
          <th style="text-align:right;">Satılan Paket</th>
          <th style="text-align:right;">Paket Tutarı</th>
        </tr>
      </thead>
      <tbody>
        ${topSvcs.map((s) => `
          <tr>
            <td><strong>${escapeHTML(s.service_name || '')}</strong></td>
            <td style="text-align:right;">${Number(s.sessions_done || 0)}</td>
            <td style="text-align:right;">${Number(s.packages_sold || 0)}</td>
            <td style="text-align:right;"><strong>${escapeHTML(formatMoney(s.package_revenue || 0))}</strong></td>
          </tr>`).join('')}
      </tbody>
    </table>`
    : '';

  $('#print-modal-title').textContent = `Kasa Z-Raporu — ${periodLabel}`;
  $('#print-modal-dialog').classList.remove('makbuz-mode');
  $('#print-modal-dialog').classList.remove('xl');
  setPrintOrientation(false);
  $('#print-sheet').innerHTML = `
    <div style="display:flex;justify-content:space-between;align-items:flex-start;border-bottom:2px solid #0f172a;padding-bottom:12px;margin-bottom:16px;">
      <div>
        <h2 style="margin:0;font-size:1.25rem;">${escapeHTML(salon)}</h2>
        <div class="muted small">Kasa & Tahsilat Z-Raporu • Dönem: <strong>${escapeHTML(periodLabel)}</strong></div>
      </div>
      <div class="muted small" style="text-align:right;">
        <div>Yazdırma: ${escapeHTML(nowStr)}</div>
        <div>İşlem Sayısı: ${txs.length}</div>
      </div>
    </div>

    <div class="report-kpi-row" style="margin-bottom:16px;">
      <div class="report-kpi"><span class="muted small">Net Kasa Girişi</span><strong>${escapeHTML(formatMoney(rep.net_cash_in || 0))}</strong></div>
      <div class="report-kpi"><span class="muted small">Toplam Tahsilat</span><strong>${escapeHTML(formatMoney(rep.total_collections || 0))}</strong></div>
      <div class="report-kpi"><span class="muted small">Toplam İade</span><strong>${escapeHTML(formatMoney(rep.total_refunds || 0))}</strong></div>
      <div class="report-kpi"><span class="muted small">Açık Alacak</span><strong>${escapeHTML(formatMoney(rep.total_open_receivables || 0))}</strong></div>
    </div>

    <h4 style="margin:0 0 8px;">Ödeme Yöntemi Dağılımı</h4>
    <table class="data-table" style="margin-bottom:18px;">
      <thead>
        <tr>
          <th>Yöntem</th>
          <th style="text-align:right;">Tahsilat</th>
          <th style="text-align:right;">İade</th>
          <th style="text-align:right;">Net</th>
        </tr>
      </thead>
      <tbody>${methodsRows}</tbody>
    </table>

    ${topSvcSection}

    <h4 style="margin:0 0 8px;">İşlem Dökümü (${txs.length})</h4>
    <table class="data-table">
      <thead>
        <tr>
          <th>Tarih</th>
          <th>Müşteri</th>
          <th>Açıklama</th>
          <th>Yöntem</th>
          <th style="text-align:right;">Tutar</th>
        </tr>
      </thead>
      <tbody>${txRows}</tbody>
    </table>`;
  $('#print-modal').classList.remove('hidden');
}

/* ==================== 3. PACKAGE LIFECYCLE: FREEZE / UNFREEZE / TRANSFER / SETTLE-CANCEL ==================== */

function openFreezePackageModal(pkgId) {
  const pkg = (state.packages || []).find((p) => p.id === pkgId);
  if (!pkg) return;
  const svcMap = Object.fromEntries(state.services.map((s) => [s.id, s.name]));
  $('#freeze-pkg-id').value = pkg.id;
  $('#freeze-pkg-info').textContent = `${formatPackageServiceName(pkg, svcMap)} — ${pkg.remaining_sessions} / ${pkg.total_sessions} seans kalan`;
  $('#freeze-reason-select').value = 'Hamilelik';
  $('#freeze-reason-custom').value = '';
  $('#freeze-reason-custom').classList.add('hidden');
  $('#freeze-until').value = '';
  $('#freeze-note').value = '';
  $('#freeze-package-modal').classList.remove('hidden');
}

async function unfreezePackageNow(pkgId) {
  if (!window.confirm('Dondurulmuş bu paketi tekrar aktif hâle getirmek istediğinize emin misiniz?')) return;
  try {
    await api(`/api/v1/packages/${pkgId}/unfreeze`, { method: 'POST', body: '{}' });
    showToast('Paket tekrar aktifleştirildi.');
    await loadAllData();
    if (state.selectedCustomerId) {
      await renderCustomerDetail(state.selectedCustomerId);
    }
  } catch (err) {
    showToast(err.message, 'error');
  }
}

let transferCustomersCache = [];

function renderTransferCustomerOptions(searchQuery = '', excludeCustId = '') {
  const sel = $('#transfer-target-customer');
  if (!sel) return;
  const prevVal = sel.value;
  const q = String(searchQuery || '').trim().toLocaleLowerCase('tr-TR');
  const filtered = transferCustomersCache.filter((c) => {
    if (c.id === excludeCustId) return false;
    if (!q) return true;
    return `${c.full_name || ''} ${c.phone || ''}`.toLocaleLowerCase('tr-TR').includes(q);
  });
  sel.innerHTML = `<option value="">— Aynı Müşteri (Sadece Hizmet Değiştir) —</option>`
    + filtered.map((c) => `<option value="${escapeHTML(c.id)}" ${prevVal === c.id ? 'selected' : ''}>${escapeHTML(c.full_name)} (${escapeHTML(c.phone || '')})</option>`).join('');
}

async function openTransferPackageModal(pkgId) {
  const pkg = (state.packages || []).find((p) => p.id === pkgId);
  if (!pkg) return;
  const svcMap = Object.fromEntries(state.services.map((s) => [s.id, s.name]));
  $('#transfer-pkg-id').value = pkg.id;
  $('#transfer-pkg-info').textContent = `${formatPackageServiceName(pkg, svcMap)} — Kalan ${pkg.remaining_sessions} / ${pkg.total_sessions} seans`;
  const sessEl = $('#transfer-sessions-count');
  sessEl.value = String(pkg.remaining_sessions);
  sessEl.max = String(pkg.remaining_sessions);
  $('#transfer-price-diff').value = '0';
  $('#transfer-note').value = '';
  const searchEl = $('#transfer-cust-search');
  if (searchEl) searchEl.value = '';

  const svcSel = $('#transfer-target-service');
  if (svcSel) {
    svcSel.innerHTML = `<option value="">— Aynı Hizmet (${escapeHTML(svcMap[pkg.service_id] || 'Mevcut')}) —</option>`
      + state.services
          .filter((s) => s.id !== pkg.service_id)
          .map((s) => `<option value="${escapeHTML(s.id)}">${escapeHTML(s.name)}</option>`)
          .join('');
  }

  $('#transfer-package-modal').classList.remove('hidden');

  try {
    const res = await api('/api/v1/customers?filter=all&limit=200&offset=0&sort=name_asc');
    transferCustomersCache = res.items || [];
  } catch (_) {
    transferCustomersCache = state.customers || [];
  }
  renderTransferCustomerOptions('', pkg.customer_id);
}

let settlePreviewTimer = null;

function renderSettlePreviewUI(preview) {
  const grid = $('#settle-metrics-grid');
  const banner = $('#settle-outcome-banner');
  const refWrap = $('#settle-refund-wrap');
  const balWrap = $('#settle-balance-wrap');
  if (!preview) return;

  const bundleNote = preview.is_bundle_item
    ? ` • Çoklu Paket Kalemi (${preview.bundle_active_siblings > 0 ? `${preview.bundle_active_siblings} diğer hizmet aktif kalır` : 'paketteki son aktif hizmet'})`
    : '';
  $('#settle-pkg-info').textContent = `${preview.customer_name} • ${preview.service_name} (${preview.used_sessions} / ${preview.total_sessions} seans kullanıldı)${bundleNote}`;

  if (grid) {
    if (preview.is_bundle_item) {
      grid.innerHTML = `
        <div class="settle-stat"><span class="muted small">Kullanılan / Kalan</span><strong>${preview.used_sessions} / ${preview.remaining_sessions} seans</strong></div>
        <div class="settle-stat"><span class="muted small">Bu Kalemin Kullanılan Bedeli</span><strong>${escapeHTML(formatMoney(preview.chargeable_amount || 0))}</strong></div>
        <div class="settle-stat"><span class="muted small">Kalan Diğer Hizmet/Ürün</span><strong>${escapeHTML(formatMoney(preview.bundle_other_items_total || 0))}</strong></div>
        <div class="settle-stat"><span class="muted small">Yeni Paket Toplamı</span><strong>${escapeHTML(formatMoney(preview.bundle_new_total || 0))}</strong><span class="muted small">Eski: ${escapeHTML(formatMoney(preview.bundle_old_total || 0))}</span></div>
        <div class="settle-stat"><span class="muted small">Toplam Ödenen Net</span><strong>${escapeHTML(formatMoney(preview.net_paid_amount || 0))}</strong></div>
        <div class="settle-stat"><span class="muted small">Bu Kalem İndirimi</span><strong>-${escapeHTML(formatMoney(Math.max(0, (preview.package_price || 0) - (preview.chargeable_amount || 0))))}</strong></div>`;
    } else {
      grid.innerHTML = `
        <div class="settle-stat"><span class="muted small">Kullanılan / Kalan</span><strong>${preview.used_sessions} / ${preview.remaining_sessions} seans</strong></div>
        <div class="settle-stat"><span class="muted small">Paket Ücreti</span><strong>${escapeHTML(formatMoney(preview.package_price || 0))}</strong></div>
        <div class="settle-stat"><span class="muted small">Ödenen Net Tutar</span><strong>${escapeHTML(formatMoney(preview.net_paid_amount || 0))}</strong></div>
        <div class="settle-stat"><span class="muted small">Kullanılan Bedel</span><strong>${escapeHTML(formatMoney(preview.chargeable_amount || 0))}</strong></div>`;
    }
  }

  refWrap?.classList.add('hidden');
  balWrap?.classList.add('hidden');

  if (preview.settlement_type === 'rebalance') {
    banner.className = 'settle-banner even';
    banner.innerHTML = `<strong>Açık Taksitler Güncellenecek (Kalan Borç: ${escapeHTML(formatMoney(preview.balance_due_from_customer || 0))})</strong><div class="small" style="margin-top:2px;">Bu hizmet iptal edilir, paketteki diğer ${preview.bundle_active_siblings} hizmet aktif kalır. Yeni paket toplamı (${escapeHTML(formatMoney(preview.bundle_new_total || 0))}) üzerinden kalan borç açık taksitlere otomatik dağıtılır.</div>`;
  } else if (preview.settlement_type === 'refund') {
    banner.className = 'settle-banner refund';
    banner.innerHTML = `<strong>Müşteriye İade Gerekli: ${escapeHTML(formatMoney(preview.refund_due_to_customer || 0))}</strong><div class="small" style="margin-top:2px;">Ödenen tutar ${preview.is_bundle_item ? 'yeni paket toplamından' : 'kullanılan seansların bedelinden'} fazla. Kalan açık taksitler iptal edilecek.</div>`;
    refWrap?.classList.remove('hidden');
  } else if (preview.settlement_type === 'balance_due') {
    banner.className = 'settle-banner balance_due';
    banner.innerHTML = `<strong>Müşteriden Fark Tahsili Gerekli: ${escapeHTML(formatMoney(preview.balance_due_from_customer || 0))}</strong><div class="small" style="margin-top:2px;">Kullanılan bedel ödenen tutardan fazla. Kalan taksitler iptal edilip bu fark tek kalem olarak işlenir.</div>`;
    balWrap?.classList.remove('hidden');
  } else {
    banner.className = 'settle-banner even';
    banner.innerHTML = `<strong>Mahsup Eşit (0 ₺)</strong><div class="small" style="margin-top:2px;">Ek iade veya bakiye oluşmuyor; kalan ödenmemiş taksitler kapatılır.</div>`;
  }
}

async function refreshSettleCancelPreview(pkgId, overrideUnitPrice) {
  let url = `/api/v1/packages/${pkgId}/settlement-preview`;
  if (overrideUnitPrice !== undefined && overrideUnitPrice !== '' && !Number.isNaN(Number(overrideUnitPrice)) && Number(overrideUnitPrice) >= 0) {
    url += `?unit_list_price=${encodeURIComponent(String(Number(overrideUnitPrice)))}`;
  }
  const preview = await api(url);
  state.settlePreview = preview;
  renderSettlePreviewUI(preview);
  return preview;
}

async function openSettleCancelModal(pkgId) {
  try {
    $('#settle-pkg-id').value = pkgId;
    $('#settle-note').value = '';
    const refCb = $('#settle-issue-refund-now');
    if (refCb) refCb.checked = true;
    const balCb = $('#settle-collect-balance-now');
    if (balCb) balCb.checked = false;
    $('#settle-refund-method').value = 'cash';
    $('#settle-balance-method').value = 'cash';
    const preview = await refreshSettleCancelPreview(pkgId);
    const upEl = $('#settle-unit-price');
    if (upEl) upEl.value = Number(preview.unit_list_price || 0).toFixed(2);
    $('#settle-cancel-modal').classList.remove('hidden');
  } catch (err) {
    showToast(err.message, 'error');
  }
}

let settleBundlePreviewTimer = null;

function collectSettleBundleOverrides() {
  const inputs = Array.from(document.querySelectorAll('#settle-bundle-items [data-sb-unit-price]'));
  return inputs
    .map((inp) => ({
      package_id: inp.dataset.sbUnitPrice,
      unit_list_price: Math.max(0, Number(inp.value || 0)),
    }))
    .filter((x) => x.package_id && !Number.isNaN(x.unit_list_price));
}

function renderSettleBundlePreviewUI(preview, preserveInputs = false) {
  if (!preview) return;
  $('#settle-bundle-info').textContent = `${preview.customer_name} • ${preview.items.length} aktif hizmet kalemi iptal edilecek`;

  const itemsBox = $('#settle-bundle-items');
  if (itemsBox && !preserveInputs) {
    itemsBox.innerHTML = (preview.items || []).map((it) => {
      const title = it.sub_type ? `${it.service_name} — ${it.sub_type}` : it.service_name;
      return `
        <div class="inst-row" data-sb-row="${escapeHTML(it.package_id)}">
          <div>
            <strong>${escapeHTML(title)}</strong>
            <div class="muted small">${it.used_sessions} / ${it.total_sessions} seans kullanıldı • Paket: ${escapeHTML(formatMoney(it.package_price || 0))} • <span data-sb-charge="${escapeHTML(it.package_id)}">Bedel: <strong>${escapeHTML(formatMoney(it.chargeable_amount || 0))}</strong></span></div>
          </div>
          <label style="width:140px;margin:0;">
            <span class="muted small">Liste Fiyatı (₺)</span>
            <input type="number" min="0" step="0.01" data-sb-unit-price="${escapeHTML(it.package_id)}" value="${Number(it.unit_list_price || 0).toFixed(2)}" />
          </label>
        </div>`;
    }).join('');
  } else if (itemsBox) {
    for (const it of preview.items || []) {
      const ch = itemsBox.querySelector(`[data-sb-charge="${it.package_id}"]`);
      if (ch) ch.innerHTML = `Bedel: <strong>${escapeHTML(formatMoney(it.chargeable_amount || 0))}</strong>`;
    }
  }

  const prodWrap = $('#settle-bundle-prods-wrap');
  const prodLbl = $('#settle-bundle-prods-label');
  const hasProds = Number(preview.products_total || 0) > 0.005;
  if (prodWrap) prodWrap.classList.toggle('hidden', !hasProds);
  if (prodLbl && hasProds) {
    prodLbl.textContent = `Paket içi ürün bedelini (${formatMoney(preview.products_total)}) kullanılan tutara dahil et`;
  }

  const grid = $('#settle-bundle-metrics-grid');
  if (grid) {
    grid.innerHTML = `
      <div class="settle-stat"><span class="muted small">Eski Paket Toplamı</span><strong>${escapeHTML(formatMoney(preview.bundle_old_total || 0))}</strong></div>
      <div class="settle-stat"><span class="muted small">Toplam Ödenen Net</span><strong>${escapeHTML(formatMoney(preview.net_paid_amount || 0))}</strong></div>
      <div class="settle-stat"><span class="muted small">Toplam Kullanılan Bedel</span><strong>${escapeHTML(formatMoney(preview.total_chargeable_amount || 0))}</strong></div>
      <div class="settle-stat"><span class="muted small">İptal Edilen Kalan Bedel</span><strong>-${escapeHTML(formatMoney(Math.max(0, (preview.bundle_old_total || 0) - (preview.total_chargeable_amount || 0))))}</strong></div>`;
  }

  const banner = $('#settle-bundle-outcome-banner');
  const refWrap = $('#settle-bundle-refund-wrap');
  const balWrap = $('#settle-bundle-balance-wrap');
  refWrap?.classList.add('hidden');
  balWrap?.classList.add('hidden');

  if (preview.settlement_type === 'refund') {
    banner.className = 'settle-banner refund';
    banner.innerHTML = `<strong>Müşteriye İade Gerekli: ${escapeHTML(formatMoney(preview.refund_due_to_customer || 0))}</strong><div class="small" style="margin-top:2px;">Ödenen tutar kullanılan hizmet/ürün bedelinden fazla. Kalan tüm açık taksitler iptal edilecek.</div>`;
    refWrap?.classList.remove('hidden');
  } else if (preview.settlement_type === 'balance_due') {
    banner.className = 'settle-banner balance_due';
    banner.innerHTML = `<strong>Müşteriden Fark Tahsili Gerekli: ${escapeHTML(formatMoney(preview.balance_due_from_customer || 0))}</strong><div class="small" style="margin-top:2px;">Kullanılan bedel ödenen tutardan fazla. Kalan taksitler iptal edilip bu fark tek kalem olarak işlenir.</div>`;
    balWrap?.classList.remove('hidden');
  } else {
    banner.className = 'settle-banner even';
    banner.innerHTML = `<strong>Mahsup Eşit (0 ₺)</strong><div class="small" style="margin-top:2px;">Ek iade veya bakiye oluşmuyor; tüm hizmetler ve ödenmemiş taksitler kapatılır.</div>`;
  }
}

async function refreshSettleBundlePreview(bundleId, preserveInputs = true) {
  const params = new URLSearchParams();
  const incCb = $('#settle-bundle-include-prods');
  if (incCb && !incCb.checked) params.set('include_products', 'false');
  if (preserveInputs) {
    const ovs = collectSettleBundleOverrides();
    if (ovs.length) {
      params.set('overrides', ovs.map((o) => `${o.package_id}:${o.unit_list_price}`).join(','));
    }
  }
  const qs = params.toString();
  const preview = await api(`/api/v1/packages/bundles/${bundleId}/settlement-preview${qs ? `?${qs}` : ''}`);
  state.settleBundlePreview = preview;
  renderSettleBundlePreviewUI(preview, preserveInputs);
  return preview;
}

async function openSettleBundleModal(bundleId) {
  try {
    $('#settle-bundle-id').value = bundleId;
    $('#settle-bundle-note').value = '';
    const incCb = $('#settle-bundle-include-prods');
    if (incCb) incCb.checked = true;
    const refCb = $('#settle-bundle-issue-refund-now');
    if (refCb) refCb.checked = true;
    const balCb = $('#settle-bundle-collect-balance-now');
    if (balCb) balCb.checked = false;
    $('#settle-bundle-refund-method').value = 'cash';
    $('#settle-bundle-balance-method').value = 'cash';
    await refreshSettleBundlePreview(bundleId, false);
    $('#settle-bundle-modal').classList.remove('hidden');
  } catch (err) {
    showToast(err.message, 'error');
  }
}

/* ==================== 4. SPLIT PAYMENT FOR PRODUCT SALE MODAL ==================== */

function buildProdSplitRowHTML(method = 'cash', amount = '') {
  const val = amount !== '' && amount !== null && amount !== undefined && Number(amount) > 0
    ? Number(amount).toFixed(2)
    : '';
  return `
    <div class="pay-split-row" data-prod-split-row>
      <select data-prod-split-field="method" aria-label="Ürün Ödeme Yöntemi">
        <option value="cash" ${method === 'cash' ? 'selected' : ''}>Nakit</option>
        <option value="credit_card" ${method === 'credit_card' ? 'selected' : ''}>Kredi Kartı</option>
        <option value="bank_transfer" ${method === 'bank_transfer' ? 'selected' : ''}>Havale / EFT</option>
      </select>
      <input data-prod-split-field="amount" type="number" min="0" step="0.01" placeholder="Tutar (₺)" value="${escapeHTML(val)}" aria-label="Ödeme Tutarı (₺)" />
      <button type="button" class="btn xs danger-outline" data-prod-remove-split title="Bu satırı kaldır">×</button>
    </div>`;
}

function getProductSaleTotalAmount() {
  const rows = Array.from(document.querySelectorAll('#product-sale-items [data-prod-row]'));
  let total = 0;
  let itemCount = 0;
  for (const row of rows) {
    const qty = Math.max(1, Number(row.querySelector('[data-prod-field="qty"]')?.value || 1));
    const unit = Math.max(0, Number(row.querySelector('[data-prod-field="price"]')?.value || 0));
    total += qty * unit;
    itemCount += qty;
  }
  return { total: Math.round(total * 100) / 100, itemCount };
}

function readProdSplits() {
  const rows = Array.from(document.querySelectorAll('#prod-splits-list [data-prod-split-row]'));
  const merged = new Map();
  for (const row of rows) {
    const method = row.querySelector('[data-prod-split-field="method"]')?.value || 'cash';
    const amt = Math.round(Number(row.querySelector('[data-prod-split-field="amount"]')?.value || 0) * 100) / 100;
    if (amt > 0) {
      merged.set(method, Math.round(((merged.get(method) || 0) + amt) * 100) / 100);
    }
  }
  const splits = Array.from(merged.entries()).map(([method, amount]) => ({ method, amount }));
  const total = Math.round(splits.reduce((acc, s) => acc + s.amount, 0) * 100) / 100;
  return { splits, total };
}

function getProdSplitTargetAmount() {
  const mode = $('#prod-pay-mode')?.value || 'cash_full';
  if (mode === 'cash_full') {
    return getProductSaleTotalAmount().total;
  }
  return Math.max(0, Number(state.prodDownTarget || 0));
}

function syncProdSplitRowsUI() {
  const mode = $('#prod-pay-mode')?.value || 'cash_full';
  const wrap = $('#prod-splits-wrap');
  const titleEl = $('#prod-splits-title');
  if (titleEl) {
    titleEl.textContent = mode === 'installment' ? 'Peşinat Ödeme Yöntemi' : 'Ödeme Yöntemi';
  }

  const rows = Array.from(document.querySelectorAll('#prod-splits-list [data-prod-split-row]'));
  rows.forEach((row) => {
    const rmBtn = row.querySelector('[data-prod-remove-split]');
    if (rmBtn) rmBtn.classList.toggle('hidden', rows.length <= 1);
  });
  const addBtn = $('#prod-add-split-btn');
  if (addBtn) addBtn.disabled = rows.length >= 6;

  const { splits, total: splitsTotal } = readProdSplits();
  const target = getProdSplitTargetAmount();
  const gap = Math.round((target - splitsTotal) * 100) / 100;
  const fillBtn = $('#prod-split-fill-rem-btn');
  if (fillBtn) {
    if (gap > 0.005) {
      fillBtn.textContent = `Kalanı Tamamla (+${formatMoney(gap)})`;
      fillBtn.classList.remove('hidden');
    } else {
      fillBtn.classList.add('hidden');
    }
  }

  const editingSplit = Boolean(document.activeElement && document.activeElement.closest('#prod-splits-list'));
  if (wrap) {
    const hideWrap = mode === 'installment' && splitsTotal <= 0 && target <= 0 && rows.length <= 1 && !editingSplit;
    wrap.classList.toggle('hidden', hideWrap);
  }

  const sumEl = $('#prod-splits-summary');
  if (sumEl) {
    if (splits.length > 1) {
      const parts = splits.map((sp) => `${METHOD_LABELS[sp.method] || sp.method}: ${formatMoney(sp.amount)}`);
      const label = mode === 'installment' ? 'Toplam Peşinat' : 'Toplam Ödeme';
      sumEl.innerHTML = `<strong>${label}: ${escapeHTML(formatMoney(splitsTotal))}</strong><span class="muted small">${escapeHTML(parts.join(' + '))}</span>`;
      sumEl.classList.remove('hidden');
    } else {
      sumEl.classList.add('hidden');
      sumEl.innerHTML = '';
    }
  }

  updateProductSalePreview();
}

function syncProdSplitsToAmount(targetAmt) {
  const list = $('#prod-splits-list');
  if (!list) return;
  const target = Math.max(0, Math.round(Number(targetAmt || 0) * 100) / 100);
  const rows = Array.from(list.querySelectorAll('[data-prod-split-row]'));
  const keepMethod = rows[0]?.querySelector('[data-prod-split-field="method"]')?.value || 'cash';
  if (target <= 0) {
    if (rows.length === 1) {
      const inp = rows[0].querySelector('[data-prod-split-field="amount"]');
      if (inp) inp.value = '';
    } else {
      list.innerHTML = buildProdSplitRowHTML(keepMethod, '');
    }
    syncProdSplitRowsUI();
    return;
  }
  if (!rows.length) {
    list.innerHTML = buildProdSplitRowHTML(keepMethod, target);
    syncProdSplitRowsUI();
    return;
  }
  if (rows.length === 1) {
    const inp = rows[0].querySelector('[data-prod-split-field="amount"]');
    if (inp) inp.value = target.toFixed(2);
    syncProdSplitRowsUI();
    return;
  }
  const prevSum = rows.slice(0, -1).reduce(
    (acc, r) => acc + Math.max(0, Number(r.querySelector('[data-prod-split-field="amount"]')?.value || 0)),
    0,
  );
  const gap = Math.round((target - prevSum) * 100) / 100;
  if (gap >= 0) {
    const lastInp = rows[rows.length - 1].querySelector('[data-prod-split-field="amount"]');
    if (lastInp) lastInp.value = gap > 0.005 ? gap.toFixed(2) : '';
  } else {
    let left = target;
    rows.forEach((r) => {
      const inp = r.querySelector('[data-prod-split-field="amount"]');
      if (!inp) return;
      const cur = Math.max(0, Math.round(Number(inp.value || 0) * 100) / 100);
      const take = Math.min(cur, left);
      inp.value = take > 0.005 ? take.toFixed(2) : '';
      left = Math.round((left - take) * 100) / 100;
    });
  }
  syncProdSplitRowsUI();
}

function syncProdSplitsFromModeOrPrice() {
  const mode = $('#prod-pay-mode')?.value || 'cash_full';
  if (mode === 'cash_full') {
    const { total } = getProductSaleTotalAmount();
    syncProdSplitsToAmount(total);
  } else {
    const down = Math.max(0, Math.round(Number($('#prod-down')?.value || 0) * 100) / 100);
    state.prodDownTarget = down;
    syncProdSplitsToAmount(down);
  }
}

function syncProdDownFromSplits() {
  const mode = $('#prod-pay-mode')?.value || 'cash_full';
  const { total } = readProdSplits();
  if (mode === 'installment') {
    const downEl = $('#prod-down');
    if (downEl) downEl.value = total > 0 ? String(total) : '0';
    if (total >= Number(state.prodDownTarget || 0)) {
      state.prodDownTarget = total;
    }
  }
  syncProdSplitRowsUI();
}

function addProdSplitRow(method, amount) {
  const list = $('#prod-splits-list');
  if (!list) return null;
  const existingRows = Array.from(list.querySelectorAll('[data-prod-split-row]'));
  let nextMethod = method;
  if (!nextMethod) {
    const used = new Set(existingRows.map((r) => r.querySelector('[data-prod-split-field="method"]')?.value));
    nextMethod = PAY_SPLIT_METHODS.find((m) => !used.has(m)) || 'cash';
  }
  let nextAmount = amount;
  if (nextAmount === undefined) {
    const target = getProdSplitTargetAmount();
    const gap = Math.round((target - readProdSplits().total) * 100) / 100;
    nextAmount = gap > 0.005 ? gap : '';
  }
  const wrap = document.createElement('div');
  wrap.innerHTML = buildProdSplitRowHTML(nextMethod, nextAmount);
  const rowEl = wrap.firstElementChild;
  list.appendChild(rowEl);
  if (Number(nextAmount || 0) > 0 && ($('#prod-pay-mode')?.value || 'cash_full') === 'installment') {
    const downEl = $('#prod-down');
    const newTotal = readProdSplits().total;
    if (downEl) downEl.value = newTotal > 0 ? String(newTotal) : '0';
  }
  syncProdSplitRowsUI();
  return rowEl;
}

function fillProdSplitRemaining() {
  const target = getProdSplitTargetAmount();
  const gap = Math.round((target - readProdSplits().total) * 100) / 100;
  if (gap <= 0.005) return;
  const rows = Array.from(document.querySelectorAll('#prod-splits-list [data-prod-split-row]'));
  const emptyRow = rows.find((r) => Number(r.querySelector('[data-prod-split-field="amount"]')?.value || 0) <= 0);
  if (emptyRow) {
    const inp = emptyRow.querySelector('[data-prod-split-field="amount"]');
    if (inp) inp.value = gap.toFixed(2);
    syncProdDownFromSplits();
    return;
  }
  addProdSplitRow(undefined, gap);
}

/* ==================== 5. SALON AUDIT LOG (İŞLEM GEÇMİŞİ / DENETİM GÜNLÜĞÜ) ==================== */

const AUDIT_ROLE_LABELS = {
  salon_owner: 'Salon Sahibi',
  reception: 'Resepsiyon',
  specialist: 'Uzman',
};

const AUDIT_ENTITY_LABELS = {
  payment: 'Ödeme & İade',
  installment: 'Taksit',
  receivable: 'Alacak / Ürün',
  package: 'Paket & Mahsup',
  session: 'Seans',
  customer: 'Müşteri',
  form: 'Form',
  catalog: 'Katalog',
  settings: 'Ayarlar',
};

function setCashSubTab(tab) {
  const isOwner = state.user && state.user.role === 'salon_owner';
  const next = tab === 'audit' && isOwner ? 'audit' : 'report';
  state.cashSubTab = next;

  $('#cash-tab-audit')?.classList.toggle('hidden', !isOwner);
  $('#cash-tab-report')?.classList.toggle('active-filter', next === 'report');
  $('#cash-tab-audit')?.classList.toggle('active-filter', next === 'audit');
  $('#cash-report-wrap')?.classList.toggle('hidden', next !== 'report');
  $('#cash-audit-wrap')?.classList.toggle('hidden', next !== 'audit');
  $('#audit-summary-label')?.classList.toggle('hidden', next !== 'audit');

  if (next === 'audit') {
    loadAuditLogsPage();
  } else {
    loadCashRegisterData();
  }
}

async function loadAuditLogsPage() {
  if (!state.user || state.user.role !== 'salon_owner') return;
  const params = new URLSearchParams({
    limit: String(state.pageSize || 50),
    offset: String((state.auditPage && state.auditPage.offset) || 0),
  });
  if (state.auditEntityType && state.auditEntityType !== 'all') params.set('entity_type', state.auditEntityType);
  if (state.auditOnlyCritical) params.set('only_critical', 'true');
  if (state.auditDateFrom) params.set('date_from', state.auditDateFrom);
  if (state.auditDateTo) params.set('date_to', state.auditDateTo);
  if (state.auditSearch && state.auditSearch.trim()) params.set('q', state.auditSearch.trim());

  const res = await api(`/api/v1/audit-logs?${params.toString()}`).catch((err) => {
    showToast(err.message || 'Denetim günlüğü alınamadı.', 'error');
    return null;
  });
  if (!res) return;
  state.auditPage = {
    items: res.items || [],
    total: Number(res.total || 0),
    critical_count: Number(res.critical_count || 0),
    offset: Number(res.offset || 0),
  };
  renderAuditLogsTab();
}

function renderAuditLogsTab() {
  const page = state.auditPage || { items: [], total: 0, critical_count: 0, offset: 0 };
  $('#audit-critical-btn')?.classList.toggle('active-filter', Boolean(state.auditOnlyCritical));
  const sumEl = $('#audit-summary-label');
  if (sumEl) {
    sumEl.textContent = `${page.total} işlem kaydı • ${page.critical_count} kritik işlem`;
  }

  const tbody = $('#audit-logs-body');
  if (!tbody) return;
  const list = page.items || [];
  tbody.innerHTML = list.length
    ? list.map((it) => {
        const dt = new Date(it.created_at).toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' });
        const roleLbl = AUDIT_ROLE_LABELS[it.actor_role] || it.actor_role || '';
        const entLbl = AUDIT_ENTITY_LABELS[it.entity_type] || it.entity_type || '';
        const isCrit = it.severity === 'critical';
        return `
          <tr class="${isCrit ? 'row-overdue' : ''}">
            <td class="small muted" style="white-space:nowrap;">${escapeHTML(dt)}</td>
            <td>
              <strong>${escapeHTML(it.actor_name || 'Sistem')}</strong>
              ${roleLbl ? `<div class="muted small">${escapeHTML(roleLbl)}</div>` : ''}
            </td>
            <td>
              <div class="pill-row">
                ${isCrit ? '<span class="badge overdue">Kritik</span>' : '<span class="badge neutral">Normal</span>'}
                <span class="badge neutral">${escapeHTML(entLbl)}</span>
              </div>
            </td>
            <td class="small">${escapeHTML(it.summary || it.action)}</td>
          </tr>`;
      }).join('')
    : '<tr><td colspan="4" class="muted" style="text-align:center;padding:32px;">Seçilen filtrede denetim kaydı bulunmuyor.</td></tr>';
  renderPager('#audit-logs-pager', 'audit-logs', page.total, page.offset, state.pageSize);
}

