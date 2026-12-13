// MinimalDerma — Dashboard summary, Customers, Customer Detail, Installments, Archive, Services & Bulk Delete views.
function renderDashboardSummary() {
  const sm = state.summary;
  if (!sm) return;
  const urgentCount = Number(sm.urgent_installment_count || 0);
  const overdueCount = Number(sm.overdue_installment_count || 0);
  const dueTodayCount = Number(sm.due_today_installment_count || 0);
  const urgentAmt = Number(sm.urgent_amount || 0);

  const navBadge = $('#nav-overdue-count');
  if (urgentCount > 0) {
    navBadge.textContent = String(urgentCount);
    navBadge.classList.remove('hidden');
  } else {
    navBadge.classList.add('hidden');
  }

  const archPkgsCount = Number(sm.archived_packages_count || 0);
  const archBadge = $('#nav-archive-count');
  if (archPkgsCount > 0) {
    archBadge.textContent = String(archPkgsCount);
    archBadge.classList.remove('hidden');
  } else {
    archBadge.classList.add('hidden');
  }

  $('#kpi-cust-count').textContent = String(Number(sm.active_customers || 0));
  const archCusts = Number(sm.archived_customers || 0);
  $('#kpi-archive-sub').textContent = archCusts > 0 ? `${archCusts} tamamlanan müşteri arşivde` : '';
  $('#kpi-rem-sessions').textContent = String(Number(sm.total_remaining_sessions || 0));
  $('#kpi-overdue-total').textContent = formatMoney(urgentAmt);
  const overdueCard = $('#kpi-overdue-card');
  if (urgentCount > 0) {
    overdueCard.classList.add('alert-card');
    const parts = [];
    if (overdueCount > 0) parts.push(`${overdueCount} geciken`);
    if (dueTodayCount > 0) parts.push(`${dueTodayCount} bugün vadeli`);
    $('#kpi-overdue-sub').textContent = parts.join(' • ');
  } else {
    overdueCard.classList.remove('alert-card');
    $('#kpi-overdue-sub').textContent = 'Geciken veya bugün vadeli yok';
  }
}

function renderCustomersList() {
  renderDashboardSummary();
  $('#filter-overdue-btn').classList.toggle('active-filter', state.onlyOverdueCustomers);

  const list = state.customersPage.items || [];
  const tbody = $('#customers-body');
  tbody.innerHTML = list.length
    ? list.map((c) => {
        const total = Number(c.total_sessions || 0);
        const rem = Number(c.remaining_sessions || 0);
        const done = Number(c.completed_sessions || 0);
        const sessHTML = total > 0
          ? `<span class="badge ${rem > 0 ? 'confirmed' : 'neutral'}">${rem} / ${total} kalan</span> <span class="muted small">(${done} yapıldı)</span>`
          : '<span class="muted small">Paket yok</span>';

        const ovCount = Number(c.overdue_count || 0);
        const dtCount = Number(c.due_today_count || 0);
        const ovAmt = Number(c.overdue_amount || 0);
        const maxDays = Number(c.max_overdue_days || 0);
        const bal = Number(c.remaining_balance || 0);
        let payHTML = '<span class="badge confirmed">Borç Yok</span>';
        let rowCls = '';
        if (ovCount > 0) {
          rowCls = 'row-overdue';
          const extra = dtCount > 0 ? ` + ${dtCount} bugün` : '';
          payHTML = `<span class="badge overdue">GECİKMİŞ • ${formatMoney(ovAmt)}</span><div class="muted small">${ovCount} geciken (${maxDays} gün)${extra}</div>`;
        } else if (dtCount > 0) {
          rowCls = 'row-due-today';
          payHTML = `<span class="badge pending">BUGÜN ÖDEME GÜNÜ • ${formatMoney(ovAmt)}</span><div class="muted small">${dtCount} taksit bugün vadeli</div>`;
        } else if (bal > 0) {
          payHTML = `<span class="badge neutral">Kalan: ${formatMoney(bal)}</span>`;
        }

        return `
          <tr class="row-clickable ${rowCls}" data-action="open-customer" data-id="${escapeHTML(c.id)}">
            <td class="bulk-cb-cell"><input type="checkbox" class="bulk-cb" data-bulk-item="customers" value="${escapeHTML(c.id)}" /></td>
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
    : `<tr><td colspan="5" class="muted" style="text-align:center;padding:32px;">${state.onlyOverdueCustomers ? 'Geciken veya bugün vadeli taksiti olan müşteri bulunmuyor.' : (state.searchQuery.trim() ? 'Aramanızla eşleşen müşteri bulunamadı.' : 'Henüz müşteri eklenmemiş. Sağ üstten "+ Yeni Müşteri" ekleyebilirsiniz.')}</td></tr>`;
  renderPager('#customers-pager', 'customers', state.customersPage.total, state.customersPage.offset, state.pageSize);
  syncBulkGroupUI('customers');
}

function formatPackageServiceName(pkg, svcMap) {
  const base = (svcMap && svcMap[pkg.service_id]) || 'Hizmet';
  const sub = String((pkg && pkg.sub_type) || '').trim();
  return sub ? `${base} — ${sub}` : base;
}

async function openCustomerDetail(customerId) {
  state.selectedCustomerId = customerId;
  activateSection('customer-detail');
  await renderCustomerDetail(customerId);
}

async function renderCustomerDetail(customerId) {
  // Load customer profile + ALL customer-scoped packages, receivables, sessions, forms & ledger directly (zero 100-row cap!)
  const [freshCust, pkgRes, recRes, sRes, fRes, lRes] = await Promise.all([
    api(`/api/v1/customers/${customerId}`).catch(() => null),
    api(`/api/v1/packages?customer_id=${customerId}&limit=500`).catch(() => ({ items: [] })),
    api(`/api/v1/finance/receivables?customer_id=${customerId}&only_open=false&limit=500`).catch(() => ({ items: [] })),
    api(`/api/v1/customers/${customerId}/sessions`).catch(() => ({ items: [] })),
    api(`/api/v1/customers/${customerId}/forms`).catch(() => ({ items: [] })),
    api(`/api/v1/finance/customers/${customerId}/ledger`).catch(() => ({ transactions: [] })),
  ]);

  const c = freshCust || state.customers.find((x) => x.id === customerId);
  if (!c) {
    activateSection('customers');
    return;
  }
  state.selectedCustomer = c;
  const existingIdx = state.customers.findIndex((x) => x.id === c.id);
  if (existingIdx >= 0) state.customers[existingIdx] = c;
  else state.customers.push(c);

  state.packages = pkgRes.items || [];
  state.receivables = recRes.items || [];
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
  const renderPkgRow = (p) => {
    const used = Math.max(0, Number(p.total_sessions || 0) - Number(p.remaining_sessions || 0));
    const pct = p.total_sessions > 0 ? Math.min(100, Math.round((used / p.total_sessions) * 100)) : 0;
    const zonesTxt = p.zone_names && p.zone_names.length ? p.zone_names.join(', ') : '';
    const canUse = p.status === 'active' && Number(p.remaining_sessions || 0) > 0;
    const priceTxt = Number(p.package_price || 0) > 0 ? ` • ${formatMoney(p.package_price)}` : '';
    return `
      <div class="pkg-card-top">
        <div class="row-check-wrap">
          <input type="checkbox" class="bulk-cb" data-bulk-item="detail-packages" value="${escapeHTML(p.id)}" />
          <div>
            <strong>${escapeHTML(formatPackageServiceName(p, svcMap))}</strong>
            ${zonesTxt ? `<div class="muted small">${escapeHTML(zonesTxt)}</div>` : ''}
            <div class="muted small" style="margin-top:2px;">${used} / ${p.total_sessions} seans yapıldı • <strong>${p.remaining_sessions} kalan</strong>${escapeHTML(priceTxt)}</div>
          </div>
        </div>
        <div class="pill-row">
          ${canUse
            ? `<button type="button" class="btn xs accent" data-action="open-use-session" data-id="${escapeHTML(p.id)}">+ Seans İşle</button>`
            : `<span class="badge pending">${p.remaining_sessions === 0 ? 'Ödeme Bekliyor' : escapeHTML(p.status)}</span>`}
          <button type="button" class="btn xs ghost" data-action="edit-package" data-id="${escapeHTML(p.id)}">Düzenle</button>
          <button type="button" class="btn xs danger-outline" data-action="delete-package" data-id="${escapeHTML(p.id)}">Sil</button>
        </div>
      </div>
      <div class="progress-track"><div class="progress-fill" style="width:${pct}%;"></div></div>`;
  };

  const pkgGroups = [];
  const seenBundles = new Map();
  for (const p of activePkgs) {
    if (p.bundle_id) {
      if (seenBundles.has(p.bundle_id)) {
        seenBundles.get(p.bundle_id).items.push(p);
      } else {
        const grp = { bundleId: p.bundle_id, items: [p] };
        seenBundles.set(p.bundle_id, grp);
        pkgGroups.push(grp);
      }
    } else {
      pkgGroups.push({ bundleId: null, items: [p] });
    }
  }

  const findLinkedReceivableForGroup = (grp) => state.receivables.find(
    (r) => r.status !== 'cancelled' && ((grp.bundleId && r.bundle_id === grp.bundleId) || grp.items.some((p) => r.package_id === p.id))
  );
  const renderBundledProductsFooter = (rec) => {
    const prods = rec && Array.isArray(rec.product_items) ? rec.product_items : [];
    if (!prods.length) return '';
    const labels = prods.map((pr) => `${pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name}${Number(pr.total_price || 0) > 0 ? ` (${formatMoney(pr.total_price)})` : ''}`);
    return `<div class="muted small" style="margin-top:8px;padding-top:8px;border-top:1px dashed var(--border);"><strong>Paket İçi Ürün:</strong> ${escapeHTML(labels.join(' • '))}</div>`;
  };

  const pkgBox = $('#detail-packages-list');
  pkgBox.innerHTML = pkgGroups.length
    ? pkgGroups.map((grp) => {
        const linkedRec = findLinkedReceivableForGroup(grp);
        const prodFooter = renderBundledProductsFooter(linkedRec);
        if (grp.items.length === 1) {
          return `<div class="pkg-card">${renderPkgRow(grp.items[0])}${prodFooter}</div>`;
        }
        const prodsSum = (linkedRec && Array.isArray(linkedRec.product_items) ? linkedRec.product_items : [])
          .reduce((acc, pr) => acc + Number(pr.total_price || 0), 0);
        const bundleSum = grp.items.reduce((acc, x) => acc + Number(x.package_price || 0), 0) + prodsSum;
        return `
          <div class="pkg-card bundle-card">
            <div class="bundle-head">
              <div>
                <strong>Hizmet Paketi</strong>
                <span class="badge neutral" style="margin-left:6px;">${grp.items.length} Hizmet</span>
                ${bundleSum > 0 ? `<span class="muted small" style="margin-left:8px;">Toplam <strong>${formatMoney(bundleSum)}</strong></span>` : ''}
              </div>
              <div class="pill-row">
                <button type="button" class="btn xs ghost" data-action="edit-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Paketi Düzenle</button>
                <button type="button" class="btn xs danger-outline" data-action="delete-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Paketi Sil</button>
              </div>
            </div>
            ${grp.items.map((p) => `<div class="bundle-item-row">${renderPkgRow(p)}</div>`).join('')}
            ${prodFooter}
          </div>`;
      }).join('')
    : `<div class="muted small">${archivedPkgs.length > 0 ? 'Aktif paket yok. Tamamlanan paketler aşağıdaki Arşiv bölümünde yer alır.' : 'Bu müşteriye henüz paket tanımlanmamış. "+ Paket & Taksit Ekle" ile başlayın.'}</div>`;

  // Product sales list (separate card right above Installments & Payments)
  const prodSalesBox = $('#detail-products-list');
  if (prodSalesBox) {
    const standaloneSales = state.receivables
      .filter((r) => r.customer_id === customerId && !r.package_id && !r.bundle_id && r.status !== 'cancelled')
      .map((r) => ({ kind: 'standalone', rec: r, createdAt: r.created_at || '' }));
    const bundledSales = state.receivables
      .filter((r) => r.customer_id === customerId && (r.package_id || r.bundle_id) && r.status !== 'cancelled' && Array.isArray(r.product_items) && r.product_items.length > 0)
      .map((r) => ({ kind: 'bundled', rec: r, createdAt: r.created_at || '' }));
    const allProdEntries = [...standaloneSales, ...bundledSales]
      .sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)));

    prodSalesBox.innerHTML = allProdEntries.length
      ? allProdEntries.map(({ kind, rec: r }) => {
          const dt = r.created_at ? new Date(r.created_at).toLocaleDateString('tr-TR') : '';
          const rem = Math.max(0, Number(r.remaining_balance ?? (Number(r.total_amount || 0) - (Number(r.paid_amount || 0) - Number(r.refunded_amount || 0)))));
          const paid = Math.max(0, Number(r.paid_amount || 0) - Number(r.refunded_amount || 0));
          const isPaid = rem <= 0.005;
          const latestTx = state.customerTransactions.find((t) => t.receivable_id === r.id && t.tx_type !== 'refund');

          if (kind === 'bundled') {
            const items = r.product_items || [];
            const prodTitle = items.map((pr) => (pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name)).join(' + ');
            const prodTotal = items.reduce((acc, pr) => acc + Number(pr.total_price || 0), 0);
            return `
              <div class="inst-row ${isPaid ? 'paid' : ''}">
                <div>
                  <strong>${escapeHTML(prodTitle)}</strong>
                  <span class="badge neutral" style="margin-left:6px;">Paket İçi</span>
                  <div class="muted small">${dt ? escapeHTML(dt) + ' • ' : ''}Paket taksitlerine dahil</div>
                </div>
                <div class="pill-row">
                  <strong>${formatMoney(prodTotal)}</strong>
                  ${isPaid ? '<span class="badge paid">Ödendi</span>' : `<span class="badge pending">Kalan ${formatMoney(rem)}</span>`}
                  ${latestTx ? `<button type="button" class="btn xs ghost" data-action="print-makbuz" data-id="${escapeHTML(latestTx.id)}">Makbuz</button>` : ''}
                </div>
              </div>`;
          }

          const badge = isPaid
            ? '<span class="badge paid">Ödendi</span>'
            : `<span class="badge pending">Kalan ${formatMoney(rem)}</span>`;
          const cleanTitle = String(r.description || 'Ürün Satışı').replace(/^Ürün:\s*/i, '');
          return `
            <div class="inst-row ${isPaid ? 'paid' : ''}">
              <div class="row-check-wrap">
                <input type="checkbox" class="bulk-cb" data-bulk-item="detail-products" value="${escapeHTML(r.id)}" />
                <div>
                  <strong>${escapeHTML(cleanTitle)}</strong>
                  <div class="muted small">${dt ? escapeHTML(dt) + ' • ' : ''}Toplam ${formatMoney(r.total_amount || 0)}${!isPaid && paid > 0 ? ` • ${formatMoney(paid)} ödendi` : ''}</div>
                </div>
              </div>
              <div class="pill-row">
                <strong>${formatMoney(r.total_amount || 0)}</strong>
                ${badge}
                ${!isPaid ? `<button type="button" class="btn xs primary" data-action="open-pay" data-rec-id="${escapeHTML(r.id)}" data-amount="${rem}" data-rec-rem="${rem}" data-label="${escapeHTML(r.description || 'Ürün Satışı')}">Ödeme Al</button>` : ''}
                ${latestTx ? `<button type="button" class="btn xs ghost" data-action="print-makbuz" data-id="${escapeHTML(latestTx.id)}">Makbuz</button>` : ''}
                <button type="button" class="btn xs danger-outline" data-action="delete-product-sale" data-rec-id="${escapeHTML(r.id)}">Sil</button>
              </div>
            </div>`;
        }).join('')
      : '<div class="muted small">Bu müşteriye kayıtlı ürün satışı yok. "+ Ürün Sat" ile peşin veya taksitli ürün satabilirsiniz.</div>';
  }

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
        const instKey = inst.installment_id ? `inst:${inst.installment_id}` : `rec:${inst.receivable_id}`;
        return `
          <div class="inst-row ${rowCls}">
            <div class="row-check-wrap">
              <input type="checkbox" class="bulk-cb" data-bulk-item="detail-installments" value="${escapeHTML(instKey)}" />
              <div>
                <strong>#${inst.installment_no} • ${inst.due_date ? escapeHTML(formatDateTR(inst.due_date)) : 'Vadesiz'}</strong>
                <div class="muted small">${escapeHTML(inst.description)}${escapeHTML(partialInfo)}</div>
              </div>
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
  const combinedMakbuzBtn = $('#print-combined-makbuz-btn');
  if (combinedMakbuzBtn) {
    const hasCollections = state.customerTransactions.some((t) => t.tx_type !== 'refund');
    combinedMakbuzBtn.classList.toggle('hidden', !hasCollections);
  }
  payBox.innerHTML = state.customerTransactions.length
    ? state.customerTransactions.map((tx) => {
        const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
        const methods = (tx.splits || []).map((sp) => METHOD_LABELS[sp.method] || sp.method).join(' + ') || 'Ödeme';
        const isRefund = tx.tx_type === 'refund';
        return `
          <div class="inst-row">
            <div>
              <strong>${isRefund ? '-' : '+'}${formatMoney(tx.total_amount)}</strong>
              ${isRefund ? '<span class="badge cancelled" style="margin-left:6px;">İade</span>' : ''}
              <span class="badge neutral" style="margin-left:6px;">${escapeHTML(methods)}</span>
              <div class="muted small">${escapeHTML(dt)}${tx.note ? ' • ' + escapeHTML(tx.note) : ''}</div>
            </div>
            <div class="pill-row">
              ${!isRefund ? `<button type="button" class="btn xs ghost" data-action="print-makbuz" data-id="${escapeHTML(tx.id)}">Makbuz</button>` : ''}
              ${!isRefund
                ? (tx.has_receipt
                  ? `<button type="button" class="btn xs primary" data-action="view-receipt" data-id="${escapeHTML(tx.id)}">Dekont</button>`
                  : `<button type="button" class="btn xs ghost" data-action="attach-receipt" data-id="${escapeHTML(tx.id)}">+ Dekont</button>`)
                : ''}
              ${!isRefund
                ? `<button type="button" class="btn xs danger-outline" data-action="open-refund-payment" data-id="${escapeHTML(tx.id)}">İade / Geri Al</button>`
                : `<button type="button" class="btn xs danger-outline" data-action="undo-payment" data-id="${escapeHTML(tx.id)}">İadeyi Sil</button>`}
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
            <div class="row-check-wrap">
              <input type="checkbox" class="bulk-cb" data-bulk-item="detail-forms" value="${escapeHTML(f.id)}" />
              <div>
                <strong>${escapeHTML(f.title || def.short)}</strong>
                <div class="muted small">${escapeHTML(dt)} ${badge}</div>
              </div>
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
            <div class="row-check-wrap">
              <input type="checkbox" class="bulk-cb" data-bulk-item="detail-sessions" value="${escapeHTML(s.id)}" />
              <div>
                <strong>${escapeHTML(s.service_name)}</strong>
                <span class="badge neutral" style="margin-left:6px;">${s.session_no}. Seans / ${s.total_sessions}</span>
                <div class="muted small">${escapeHTML(dt)}${escapeHTML(zTxt)}</div>
              </div>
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
            <strong>${escapeHTML(formatPackageServiceName(p, svcMap))}</strong>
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
  ['detail-packages', 'detail-products', 'detail-installments', 'detail-forms', 'detail-sessions'].forEach(syncBulkGroupUI);
}

function renderInstallmentsTab() {
  const page = state.installmentsPage || { items: [], total: 0, total_amount: 0, counts: {}, offset: 0 };
  const counts = page.counts || {};
  $('#inst-tab-overdue').textContent = `Geciken & Bugün (${Number(counts.overdue || 0)})`;
  $('#inst-tab-open').textContent = `Tüm Açık Taksitler (${Number(counts.open || 0)})`;
  $('#inst-tab-paid').textContent = `Ödenenler (${Number(counts.paid || 0)})`;

  document.querySelectorAll('[data-inst-filter]').forEach((btn) => {
    btn.classList.toggle('active-filter', btn.dataset.instFilter === state.installmentFilter);
  });

  const list = page.items || [];
  $('#inst-summary-label').textContent = `${Number(page.total || 0)} kayıt • Toplam ${formatMoney(page.total_amount || 0)}`;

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
        const instKey = inst.installment_id ? `inst:${inst.installment_id}` : `rec:${inst.receivable_id}`;
        return `
          <tr class="${rowCls}">
            <td class="bulk-cb-cell"><input type="checkbox" class="bulk-cb" data-bulk-item="installments" value="${escapeHTML(instKey)}" /></td>
            <td>
              <a href="#" class="muted" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(inst.customer_id)}">${escapeHTML(inst.customer_name)}</a>
              <div class="muted small">${escapeHTML(inst.customer_phone || '')}</div>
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
    : `<tr><td colspan="7" class="muted" style="text-align:center;padding:32px;">${state.installmentFilter === 'overdue' ? 'Harika! Geciken veya bugün vadeli taksit bulunmuyor.' : 'Bu filtrede taksit kaydı yok.'}</td></tr>`;
  renderPager('#installments-pager', 'installments', page.total, page.offset, state.pageSize);
  syncBulkGroupUI('installments');
}

function renderArchiveTab() {
  const pkgPage = state.archivePackagesPage || { items: [], total: 0, offset: 0 };
  const custPage = state.archiveCustomersPage || { items: [], total: 0, offset: 0 };

  $('#arch-tab-packages').textContent = `Tamamlanan Paketler (${Number(pkgPage.total || 0)})`;
  $('#arch-tab-customers').textContent = `Arşivlenen Müşteriler (${Number(custPage.total || 0)})`;

  document.querySelectorAll('[data-archive-tab]').forEach((btn) => {
    btn.classList.toggle('active-filter', btn.dataset.archiveTab === state.archiveTab);
  });
  $('#archive-packages-wrap').classList.toggle('hidden', state.archiveTab !== 'packages');
  $('#archive-customers-wrap').classList.toggle('hidden', state.archiveTab !== 'customers');

  const pkgList = pkgPage.items || [];
  $('#archive-packages-body').innerHTML = pkgList.length
    ? pkgList.map((p) => {
        const zonesTxt = p.zone_names && p.zone_names.length ? p.zone_names.join(', ') : '';
        const dt = p.created_at ? new Date(p.created_at).toLocaleDateString('tr-TR') : '—';
        const svcTitle = p.sub_type ? `${p.service_name || 'Hizmet'} — ${p.sub_type}` : (p.service_name || 'Hizmet');
        return `
          <tr>
            <td class="bulk-cb-cell"><input type="checkbox" class="bulk-cb" data-bulk-item="archive-packages" value="${escapeHTML(p.id)}" /></td>
            <td>
              <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(p.customer_id)}">${escapeHTML(p.customer_name || 'Müşteri')}</a>
              <div class="muted small">${escapeHTML(p.customer_phone || '')}</div>
            </td>
            <td>
              <strong>${escapeHTML(svcTitle)}</strong>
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
    : '<tr><td colspan="7" class="muted" style="text-align:center;padding:32px;">Henüz arşivlenmiş paket yok. Seansı biten ve tüm taksitleri ödenen paketler otomatik olarak burada listelenir.</td></tr>';
  renderPager('#archive-packages-pager', 'archive-packages', pkgPage.total, pkgPage.offset, state.pageSize);

  const custList = custPage.items || [];
  $('#archive-customers-body').innerHTML = custList.length
    ? custList.map((c) => {
        const cnt = Number(c.archived_package_count || 0);
        return `
          <tr class="row-clickable" data-action="open-customer" data-id="${escapeHTML(c.id)}">
            <td class="bulk-cb-cell"><input type="checkbox" class="bulk-cb" data-bulk-item="archive-customers" value="${escapeHTML(c.id)}" /></td>
            <td>
              <strong>${escapeHTML(c.full_name)}</strong>
              <div class="muted small">${escapeHTML(c.phone)}</div>
            </td>
            <td>${cnt > 0 ? `${cnt} tamamlanan paket` : 'Tamamlanan paketler'} (${Number(c.total_sessions || 0)} seans)</td>
            <td><span class="badge confirmed">Tamamlandı & Ödendi</span></td>
            <td style="text-align:right;">
              <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(c.id)}">Detay →</button>
            </td>
          </tr>`;
      }).join('')
    : '<tr><td colspan="5" class="muted" style="text-align:center;padding:32px;">Arşivlenmiş müşteri bulunmuyor.</td></tr>';
  renderPager('#archive-customers-pager', 'archive-customers', custPage.total, custPage.offset, state.pageSize);
  syncBulkGroupUI('archive-packages');
  syncBulkGroupUI('archive-customers');
}

function renderServicesTab() {
  $('#services-body').innerHTML = state.services.length
    ? state.services.map((s) => {
        const subs = Array.isArray(s.sub_types) ? s.sub_types : [];
        const subsHTML = subs.length
          ? `<div class="pill-row" style="margin-top:6px;">${subs.map((st) => `
              <span class="zone-chip">
                ${escapeHTML(st)}
                <button type="button" class="btn xs ghost" style="padding:1px 5px;border:0;" data-action="remove-subtype" data-id="${escapeHTML(s.id)}" data-subtype="${escapeHTML(st)}" title="Alt başlığı kaldır">×</button>
              </span>`).join('')}</div>`
          : '';
        return `
          <tr>
            <td class="bulk-cb-cell" style="vertical-align:top;padding-top:12px;"><input type="checkbox" class="bulk-cb" data-bulk-item="services" value="${escapeHTML(s.id)}" /></td>
            <td>
              <strong>${escapeHTML(s.name)}</strong>
              <div class="muted small">${escapeHTML(CATEGORY_LABELS[s.category] || 'Hizmet')}${s.supports_zones ? ' • Bölgeli' : ''}</div>
              ${subsHTML}
            </td>
            <td style="text-align:right;vertical-align:top;">
              <div class="pill-row" style="justify-content:flex-end;">
                <button type="button" class="btn xs ghost" data-action="add-subtype" data-id="${escapeHTML(s.id)}">+ Alt Başlık</button>
                <button type="button" class="btn xs danger-outline" data-action="delete-service" data-id="${escapeHTML(s.id)}">Sil</button>
              </div>
            </td>
          </tr>`;
      }).join('')
    : '<tr><td colspan="3" class="muted">Henüz hizmet eklenmemiş.</td></tr>';
  syncBulkGroupUI('services');

  $('#zones-list').innerHTML = state.zones.length
    ? state.zones.map((z) => `
        <span class="zone-chip">
          ${escapeHTML(z.name)}
          <button type="button" class="btn xs ghost" style="padding:1px 6px;border:0;" data-action="delete-zone" data-id="${escapeHTML(z.id)}" title="Sil">×</button>
        </span>`).join('')
    : '<span class="muted small">Henüz bölge eklenmemiş. "Hazır 14 Bölgeyi Yükle" butonuna basabilirsiniz.</span>';

  const prodListEl = $('#products-list');
  if (prodListEl) {
    prodListEl.innerHTML = state.products.length
      ? state.products.map((p) => `
          <span class="zone-chip">
            ${escapeHTML(p.name)}${Number(p.default_price || 0) > 0 ? ` (${escapeHTML(formatMoney(p.default_price))})` : ''}
            <button type="button" class="btn xs ghost" style="padding:1px 6px;border:0;" data-action="delete-product" data-id="${escapeHTML(p.id)}" title="Sil">×</button>
          </span>`).join('')
      : '<span class="muted small">Henüz kayıtlı ürün yok. İsterseniz buradan ekleyebilir veya müşteri ekranından "+ Ürün Sat" ile doğrudan yazabilirsiniz.</span>';
  }

  if (state.salonProfile) {
    $('#prof-display-name').value = state.salonProfile.display_name || state.salonProfile.salon_name || '';
    $('#prof-tagline').value = state.salonProfile.tagline || '';
    $('#prof-phone').value = state.salonProfile.phone || '';
    $('#prof-address').value = state.salonProfile.address || '';
    $('#prof-iban').value = state.salonProfile.iban || '';
    $('#prof-court-city').value = state.salonProfile.court_city || '';
  }
}

function syncBulkGroupUI(group) {
  const items = Array.from(document.querySelectorAll(`[data-bulk-item="${group}"]`));
  const checked = items.filter((cb) => cb.checked);
  const allCb = document.querySelector(`[data-bulk-all="${group}"]`);
  if (allCb) {
    allCb.checked = items.length > 0 && checked.length === items.length;
    allCb.indeterminate = checked.length > 0 && checked.length < items.length;
  }
  const delBtn = document.querySelector(`[data-bulk-delete="${group}"]`);
  if (delBtn) {
    let visible = checked.length > 0;
    if (group === 'archive-packages' && state.archiveTab !== 'packages') visible = false;
    if (group === 'archive-customers' && state.archiveTab !== 'customers') visible = false;
    delBtn.classList.toggle('hidden', !visible);
    delBtn.textContent = `Seçilenleri Sil (${checked.length})`;
  }
}

async function runBulkDelete(group) {
  const selected = Array.from(document.querySelectorAll(`[data-bulk-item="${group}"]:checked`)).map((cb) => cb.value);
  if (!selected.length) return;

  const labels = {
    customers: 'müşteriyi (tüm paket, taksit ve formlarıyla birlikte)',
    'archive-customers': 'arşivlenmiş müşteriyi (tüm kayıtlarıyla birlikte)',
    'archive-packages': 'arşivlenmiş paketi',
    'detail-packages': 'seans paketini (ve bağlı taksitlerini)',
    'detail-products': 'ürün satışını (ve bağlı ödemelerini)',
    installments: 'taksit kaydını',
    'detail-installments': 'taksit kaydını',
    'detail-forms': 'form / sözleşmeyi',
    'detail-sessions': 'seans kaydını (kalan seans hakkı geri eklenerek)',
    services: 'hizmeti',
  };
  const msg = `Seçili ${selected.length} ${labels[group] || 'kaydı'} kalıcı olarak silmek istediğinize emin misiniz?`;
  if (!window.confirm(msg)) return;

  let okCount = 0;
  let failCount = 0;
  for (const raw of selected) {
    try {
      if (group === 'customers' || group === 'archive-customers') {
        await api(`/api/v1/customers/${raw}`, { method: 'DELETE' });
      } else if (group === 'archive-packages' || group === 'detail-packages') {
        await api(`/api/v1/packages/${raw}`, { method: 'DELETE' });
      } else if (group === 'detail-products') {
        await api(`/api/v1/finance/receivables/${raw}`, { method: 'DELETE' });
      } else if (group === 'installments' || group === 'detail-installments') {
        const url = raw.startsWith('inst:')
          ? `/api/v1/finance/installments/${raw.slice(5)}`
          : `/api/v1/finance/receivables/${raw.slice(4)}`;
        await api(url, { method: 'DELETE' });
      } else if (group === 'detail-forms') {
        if (!state.selectedCustomerId) continue;
        await api(`/api/v1/customers/${state.selectedCustomerId}/forms/${raw}`, { method: 'DELETE' });
      } else if (group === 'detail-sessions') {
        if (!state.selectedCustomerId) continue;
        await api(`/api/v1/customers/${state.selectedCustomerId}/sessions/${raw}`, { method: 'DELETE' });
      } else if (group === 'services') {
        await api(`/api/v1/services/${raw}`, { method: 'DELETE' });
      }
      okCount++;
    } catch (_) {
      failCount++;
    }
  }

  await loadAllData();
  if (state.selectedCustomerId && (group === 'detail-packages' || group === 'detail-installments')) {
    await syncCustomerContractsAndConsents(state.selectedCustomerId);
    await renderCustomerDetail(state.selectedCustomerId);
  }
  if (failCount > 0) {
    showToast(`${okCount} kayıt silindi, ${failCount} kayıt silinemedi.`, 'error');
  } else {
    showToast(`${okCount} kayıt başarıyla silindi.`);
  }
}
