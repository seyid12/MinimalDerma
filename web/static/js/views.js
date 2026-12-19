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

  const upToday = Number(sm.upcoming_today_sessions_count || 0);
  const upBadge = $('#nav-upcoming-count');
  if (upBadge) {
    if (upToday > 0) {
      upBadge.textContent = String(upToday);
      upBadge.classList.remove('hidden');
    } else {
      upBadge.classList.add('hidden');
    }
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

function formatPhonePretty(raw) {
  const s = String(raw || '').trim();
  if (!s) return '—';
  if (/^\+90\d{10}$/.test(s)) {
    return `+90 ${s.slice(3, 6)} ${s.slice(6, 9)} ${s.slice(9, 11)} ${s.slice(11, 13)}`;
  }
  if (/^0\d{10}$/.test(s)) {
    return `${s.slice(0, 4)} ${s.slice(4, 7)} ${s.slice(7, 9)} ${s.slice(9, 11)}`;
  }
  return s;
}

function getCustomerInitials(fullName) {
  const parts = String(fullName || '').trim().split(/\s+/).filter(Boolean);
  if (!parts.length) return '?';
  if (parts.length === 1) return parts[0].slice(0, 2).toLocaleUpperCase('tr-TR');
  return (parts[0][0] + parts[parts.length - 1][0]).toLocaleUpperCase('tr-TR');
}

function computeAgeFromBirthDate(ymd) {
  if (!ymd || ymd.length < 10) return null;
  const [y, m, d] = ymd.slice(0, 10).split('-').map(Number);
  if (!y || !m || !d) return null;
  const now = new Date();
  let age = now.getFullYear() - y;
  const mDiff = (now.getMonth() + 1) - m;
  if (mDiff < 0 || (mDiff === 0 && now.getDate() < d)) age--;
  return age >= 0 && age < 130 ? age : null;
}

function renderCustomerIdentityCellHTML(c, isSpec) {
  const initials = getCustomerInitials(c.full_name);
  const avatarCls = c.is_blacklisted ? 'cust-avatar is-danger' : 'cust-avatar';
  const medTitle = [...(c.medical_flags || []), c.medical_alert || ''].filter(Boolean).join(' • ');
  const chips = [];
  if (c.phone) {
    chips.push(`<span class="cust-meta-chip cust-mono">📞 ${escapeHTML(formatPhonePretty(c.phone))}</span>`);
  }
  if (!isSpec && c.tc_kimlik_no) {
    chips.push(`<span class="cust-meta-chip cust-mono">🪪 T.C. ${escapeHTML(c.tc_kimlik_no)}</span>`);
  }
  if (c.preferred_staff_name) {
    chips.push(`<span class="cust-meta-chip">👤 ${escapeHTML(c.preferred_staff_name)}</span>`);
  }
  if (!isSpec && c.birth_date) {
    chips.push(`<span class="cust-meta-chip">🎂 ${escapeHTML(formatDateTR(c.birth_date))}</span>`);
  }
  return `
    <div class="cust-identity">
      <div class="${avatarCls}" aria-hidden="true">${escapeHTML(initials)}</div>
      <div class="cust-identity-body">
        <div class="cust-name-row">
          <strong class="cust-name">${escapeHTML(c.full_name)}</strong>
          ${typeof hasMedicalWarning === 'function' && hasMedicalWarning(c) ? `<span class="badge overdue" title="${escapeHTML(medTitle)}">⚕️ Medikal</span>` : ''}
          ${c.is_blacklisted ? `<span class="badge overdue" title="${escapeHTML(c.blacklist_reason || 'Kara Liste')}">Kara Liste</span>` : ''}
        </div>
        ${chips.length ? `<div class="cust-meta-chips">${chips.join('')}</div>` : ''}
      </div>
    </div>`;
}

function renderCustomersList() {
  renderDashboardSummary();
  $('#filter-overdue-btn').classList.toggle('active-filter', state.onlyOverdueCustomers);

  const isSpec = isSpecialistRole();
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
        if (isSpec) {
          payHTML = '<span class="muted small">—</span>';
        } else if (ovCount > 0) {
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
            ${isSpec ? '' : `<td class="bulk-cb-cell"><input type="checkbox" class="bulk-cb" data-bulk-item="customers" value="${escapeHTML(c.id)}" /></td>`}
            <td>${renderCustomerIdentityCellHTML(c, isSpec)}</td>
            <td>${sessHTML}</td>
            <td>${payHTML}</td>
            <td style="text-align:right;">
              <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(c.id)}">Detay →</button>
            </td>
          </tr>`;
      }).join('')
    : `<tr><td colspan="${isSpec ? 4 : 5}" class="muted" style="text-align:center;padding:32px;">${state.onlyOverdueCustomers ? 'Geciken veya bugün vadeli taksiti olan müşteri bulunmuyor.' : (state.searchQuery.trim() ? 'Aramanızla eşleşen müşteri bulunamadı.' : 'Henüz müşteri eklenmemiş. Sağ üstten "+ Yeni Müşteri" ekleyebilirsiniz.')}</td></tr>`;
  renderPager('#customers-pager', 'customers', state.customersPage.total, state.customersPage.offset, state.pageSize);
  syncBulkGroupUI('customers');
}

function formatPackageServiceName(pkg, svcMap) {
  const base = (svcMap && svcMap[pkg.service_id]) || 'Hizmet';
  const sub = String((pkg && pkg.sub_type) || '').trim();
  return sub ? `${base} — ${sub}` : base;
}

function compareServiceNameTR(aName, bName) {
  return String(aName || '').localeCompare(String(bName || ''), 'tr', { sensitivity: 'base' });
}

function buildCustomerPackageGroups(pkgs, receivables, svcMap) {
  const groups = [];
  const seenBundles = new Map();
  for (const p of pkgs || []) {
    if (p.bundle_id) {
      if (seenBundles.has(p.bundle_id)) {
        seenBundles.get(p.bundle_id).items.push(p);
      } else {
        const grp = { key: `bundle:${p.bundle_id}`, bundleId: p.bundle_id, items: [p] };
        seenBundles.set(p.bundle_id, grp);
        groups.push(grp);
      }
    } else {
      groups.push({ key: `pkg:${p.id}`, bundleId: null, items: [p] });
    }
  }

  for (const grp of groups) {
    grp.items.sort((a, b) => {
      const cmp = compareServiceNameTR(formatPackageServiceName(a, svcMap), formatPackageServiceName(b, svcMap));
      if (cmp !== 0) return cmp;
      return String(a.created_at || '').localeCompare(String(b.created_at || ''));
    });
    grp.pkgIds = new Set(grp.items.map((p) => p.id));
    grp.receivable = (receivables || []).find(
      (r) => r.status !== 'cancelled' && ((grp.bundleId && r.bundle_id === grp.bundleId) || grp.items.some((p) => r.package_id === p.id))
    ) || null;
    grp.createdAt = grp.items.reduce((min, p) => (!min || String(p.created_at || '') < min ? String(p.created_at || '') : min), '');
    grp.dateLabel = grp.createdAt ? new Date(grp.createdAt).toLocaleDateString('tr-TR') : '';
    grp.title = grp.items.length > 1
      ? `Hizmet Paketi (${grp.items.length} Hizmet)`
      : formatPackageServiceName(grp.items[0], svcMap);
    const prods = grp.receivable && Array.isArray(grp.receivable.product_items) ? grp.receivable.product_items : [];
    grp.products = prods;
    const prodSum = prods.reduce((acc, pr) => acc + Number(pr.total_price || 0), 0);
    grp.totalPrice = grp.items.reduce((acc, p) => acc + Number(p.package_price || 0), 0) + prodSum;
    grp.totalSessions = grp.items.reduce((acc, p) => acc + Number(p.total_sessions || 0), 0);
    grp.remainingSessions = grp.items.reduce((acc, p) => acc + Number(p.remaining_sessions || 0), 0);
  }

  groups.sort((a, b) => String(b.createdAt || '').localeCompare(String(a.createdAt || '')));
  return groups;
}

function buildReceivableDisplayMeta(rec, allCustPkgs, svcMap) {
  if (!rec) {
    return {
      title: 'Diğer İşlemler',
      dateLabel: '',
      isProductOnly: false,
      servicePills: [],
      productPills: [],
      createdAt: '',
    };
  }
  const linkedPkgs = (allCustPkgs || [])
    .filter((p) => (rec.bundle_id && p.bundle_id === rec.bundle_id) || (rec.package_id && p.id === rec.package_id))
    .sort((a, b) => compareServiceNameTR(formatPackageServiceName(a, svcMap), formatPackageServiceName(b, svcMap)));
  const isProductOnly = !rec.bundle_id && !rec.package_id;
  const prods = Array.isArray(rec.product_items) ? rec.product_items : [];
  const productPills = prods.map((pr) => (pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name));
  const servicePills = linkedPkgs.map((p) => {
    const nm = formatPackageServiceName(p, svcMap);
    return Number(p.total_sessions || 0) > 0 ? `${nm} (${p.total_sessions} Seans)` : nm;
  });

  let title = '';
  if (isProductOnly) {
    const clean = String(rec.description || 'Ürün Satışı').replace(/^Ürün:\s*/i, '');
    title = `Ürün Satışı • ${clean}`;
  } else if (linkedPkgs.length > 1) {
    title = `Hizmet Paketi (${linkedPkgs.length} Hizmet)`;
  } else if (linkedPkgs.length === 1) {
    title = formatPackageServiceName(linkedPkgs[0], svcMap);
  } else {
    title = String(rec.description || 'Hizmet Paketi');
  }

  return {
    title,
    dateLabel: rec.created_at ? new Date(rec.created_at).toLocaleDateString('tr-TR') : '',
    isProductOnly,
    servicePills,
    productPills,
    createdAt: rec.created_at || '',
  };
}

function classifyFormForArchive(form, customerId, allCustPkgs, allCustRecs, archivedPkgIds, archivedRecIds, services, hasActivePackages, hasArchivedPackages) {
  const pkgToGroupKey = (pkg) => (pkg.bundle_id ? `bundle:${pkg.bundle_id}` : `pkg:${pkg.id}`);

  if (form.form_type === 'installment_contract' || form.form_type === 'laser_tracking' || form.form_type === 'skincare_tracking') {
    const scope = typeof resolveFormScope === 'function'
      ? resolveFormScope(form.form_type, form, customerId, allCustPkgs, allCustRecs, services)
      : { pkgs: [], recs: [], explicit: false };
    if (scope.pkgs && scope.pkgs.length > 0) {
      const allArchived = scope.pkgs.every((p) => archivedPkgIds.has(p.id));
      const latestPkg = [...scope.pkgs].sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')))[0];
      return { isArchived: allArchived, groupKey: latestPkg ? pkgToGroupKey(latestPkg) : 'general' };
    }
    if (scope.recs && scope.recs.length > 0) {
      const allArchived = scope.recs.every((r) => archivedRecIds.has(r.id));
      const r0 = scope.recs[0];
      const gk = r0.bundle_id ? `bundle:${r0.bundle_id}` : r0.package_id ? `pkg:${r0.package_id}` : 'general';
      return { isArchived: allArchived, groupKey: gk };
    }
    if (!hasActivePackages && hasArchivedPackages) {
      return { isArchived: true, groupKey: 'general' };
    }
    return { isArchived: false, groupKey: null };
  }

  if (form.form_type === 'epilation_risk_consent' || form.form_type === 'skincare_risk_consent' || form.form_type === 'pmu_consent') {
    const catPkgs = typeof filterPackagesByFormCategory === 'function'
      ? filterPackagesByFormCategory(form.form_type, allCustPkgs, services)
      : allCustPkgs;
    const activeInCat = catPkgs.filter((p) => !archivedPkgIds.has(p.id));
    const archivedInCat = catPkgs.filter((p) => archivedPkgIds.has(p.id));
    if (activeInCat.length === 0 && (archivedInCat.length > 0 || (!hasActivePackages && hasArchivedPackages))) {
      if (archivedInCat.length > 0) {
        const latest = [...archivedInCat].sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')))[0];
        return { isArchived: true, groupKey: pkgToGroupKey(latest) };
      }
      return { isArchived: true, groupKey: 'general' };
    }
    return { isArchived: false, groupKey: null };
  }

  if (!hasActivePackages && hasArchivedPackages) {
    return { isArchived: true, groupKey: 'general' };
  }
  return { isArchived: false, groupKey: null };
}

function renderPaymentTxRowHTML(tx) {
  const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
  const rawSplits = Array.isArray(tx.splits) ? tx.splits : [];
  const methodsHTML = rawSplits.length > 1
    ? rawSplits.map((sp) => `<span class="badge neutral" style="margin-left:6px;">${escapeHTML(METHOD_LABELS[sp.method] || sp.method)} ${escapeHTML(formatMoney(sp.amount || 0))}</span>`).join('')
    : `<span class="badge neutral" style="margin-left:6px;">${escapeHTML(rawSplits[0] ? (METHOD_LABELS[rawSplits[0].method] || rawSplits[0].method) : 'Ödeme')}</span>`;
  const isRefund = tx.tx_type === 'refund';
  return `
    <div class="inst-row">
      <div>
        <strong>${isRefund ? '-' : '+'}${formatMoney(tx.total_amount)}</strong>
        ${isRefund ? '<span class="badge cancelled" style="margin-left:6px;">İade</span>' : ''}
        ${methodsHTML}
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
}

function renderSessionRowHTML(s, includeBulkCb = true) {
  const isSpec = isSpecialistRole();
  const dt = new Date(s.performed_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
  const zTxt = s.zone_names && s.zone_names.length ? ` • ${s.zone_names.join(', ')}` : '';
  const staffBadge = s.staff_name
    ? `<span class="badge confirmed" style="margin-left:6px;">Personel: ${escapeHTML(s.staff_name)}</span>`
    : '';
  return `
    <div class="inst-row">
      <div class="row-check-wrap">
        ${includeBulkCb && !isSpec ? `<input type="checkbox" class="bulk-cb" data-bulk-item="detail-sessions" value="${escapeHTML(s.id)}" />` : ''}
        <div>
          <span class="badge neutral">${s.session_no}. Seans / ${s.total_sessions}</span>
          ${staffBadge}
          <span class="muted small" style="margin-left:6px;">${escapeHTML(dt)}${escapeHTML(zTxt)}</span>
          ${typeof formatLaserParamsBadgeHTML === 'function' ? formatLaserParamsBadgeHTML(s) : ''}
          ${s.note ? `<div class="muted small" style="margin-top:2px;">Not: ${escapeHTML(s.note)}</div>` : ''}
        </div>
      </div>
      ${isSpec ? '' : `
      <div class="pill-row">
        <button type="button" class="btn xs ghost" data-action="edit-session" data-id="${escapeHTML(s.id)}">Düzenle</button>
        <button type="button" class="btn xs danger-outline" data-action="delete-session" data-id="${escapeHTML(s.id)}">Sil</button>
      </div>`}
    </div>`;
}

function renderFormRowHTML(f, includeBulkCb = true) {
  const isSpec = isSpecialistRole();
  const def = window.SalonForms.getFormDef(f.form_type);
  const dt = new Date(f.updated_at || f.created_at).toLocaleDateString('tr-TR');
  const badge = f.status === 'signed'
    ? '<span class="badge confirmed">İmzalandı</span>'
    : '<span class="badge neutral">Taslak</span>';
  return `
    <div class="inst-row">
      <div class="row-check-wrap">
        ${includeBulkCb && !isSpec ? `<input type="checkbox" class="bulk-cb" data-bulk-item="detail-forms" value="${escapeHTML(f.id)}" />` : ''}
        <div>
          <strong>${escapeHTML(f.title || def.short)}</strong>
          <div class="muted small">${escapeHTML(dt)} ${badge}</div>
        </div>
      </div>
      <div class="pill-row">
        ${isSpec
          ? `<button type="button" class="btn xs primary" data-action="print-form" data-id="${escapeHTML(f.id)}">Görüntüle / Yazdır</button>`
          : `<button type="button" class="btn xs ghost" data-action="edit-form" data-id="${escapeHTML(f.id)}">Aç</button>
             <button type="button" class="btn xs primary" data-action="print-form" data-id="${escapeHTML(f.id)}">Yazdır</button>
             <button type="button" class="btn xs danger-outline" data-action="delete-form" data-id="${escapeHTML(f.id)}">Sil</button>`}
      </div>
    </div>`;
}

function renderServicesMetaBarHTML(meta) {
  const pills = [];
  for (const s of meta.servicePills || []) {
    pills.push(`<span class="grouped-svc-pill">${escapeHTML(s)}</span>`);
  }
  for (const pr of meta.productPills || []) {
    pills.push(`<span class="grouped-svc-pill">Ürün: ${escapeHTML(pr)}</span>`);
  }
  if (!pills.length) return '';
  return `<div class="grouped-box-services">${pills.join('')}</div>`;
}

function renderGroupedInstallmentsHTML(instList, recById, allCustPkgs, svcMap) {
  if (!instList.length) {
    return '<div class="muted small">Aktif taksit veya borç bulunmuyor.</div>';
  }
  const byRec = new Map();
  for (const inst of instList) {
    const key = inst.receivable_id || 'other';
    if (!byRec.has(key)) byRec.set(key, []);
    byRec.get(key).push(inst);
  }

  const groups = Array.from(byRec.entries()).map(([recId, items]) => {
    items.sort((a, b) => {
      const noDiff = Number(a.installment_no || 0) - Number(b.installment_no || 0);
      if (noDiff !== 0) return noDiff;
      return (a.due_date || '9999').localeCompare(b.due_date || '9999');
    });
    const rec = recById.get(recId) || null;
    const meta = buildReceivableDisplayMeta(rec, allCustPkgs, svcMap);
    const hasUrgent = items.some((i) => i.is_due_or_overdue);
    const openRem = items.reduce((acc, i) => acc + (i.status === 'paid' ? 0 : Number(i.remaining || 0)), 0);
    const earliestOpenDue = items.filter((i) => i.status !== 'paid').map((i) => i.due_date || '9999').sort()[0] || '9999';
    return { recId, rec, meta, items, hasUrgent, openRem, earliestOpenDue };
  });

  groups.sort((a, b) => {
    if (a.hasUrgent !== b.hasUrgent) return a.hasUrgent ? -1 : 1;
    if ((a.openRem > 0.005) !== (b.openRem > 0.005)) return a.openRem > 0.005 ? -1 : 1;
    const dueCmp = a.earliestOpenDue.localeCompare(b.earliestOpenDue);
    if (dueCmp !== 0) return dueCmp;
    return String(b.meta.createdAt || '').localeCompare(String(a.meta.createdAt || ''));
  });

  return groups.map((g) => {
    const showServicesStrip = g.meta.servicePills.length > 1 || g.meta.productPills.length > 0;
    const statusBadge = g.openRem > 0.005
      ? `<span class="badge ${g.hasUrgent ? 'overdue' : 'pending'}">Kalan ${formatMoney(g.openRem)}</span>`
      : '<span class="badge paid">Ödendi</span>';
    const rowsHTML = g.items.map((inst) => {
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
        ? `${formatMoney(inst.paid_amount)} ödendi / ${formatMoney(inst.amount)}`
        : '';
      const instKey = inst.installment_id ? `inst:${inst.installment_id}` : `rec:${inst.receivable_id}`;
      return `
        <div class="inst-row ${rowCls}">
          <div class="row-check-wrap">
            <input type="checkbox" class="bulk-cb" data-bulk-item="detail-installments" value="${escapeHTML(instKey)}" />
            <div>
              <strong>#${inst.installment_no} • ${inst.due_date ? escapeHTML(formatDateTR(inst.due_date)) : 'Vadesiz'}</strong>
              ${partialInfo ? `<div class="muted small">${escapeHTML(partialInfo)}</div>` : ''}
            </div>
          </div>
          <div class="pill-row">
            <strong>${formatMoney(inst.status === 'paid' ? inst.amount : inst.remaining)}</strong>
            ${badge}
            ${canPay ? `<button type="button" class="btn xs primary" data-action="open-pay" data-rec-id="${escapeHTML(inst.receivable_id)}" data-amount="${inst.remaining}" data-rec-rem="${inst.receivable_remaining}" data-label="${escapeHTML(inst.description)} (#${inst.installment_no})">Ödeme Al</button>` : ''}
            ${canPay && state.selectedCustomer && state.selectedCustomer.phone ? `<button type="button" class="btn xs wa-btn" data-action="wa-installment" data-phone="${escapeHTML(state.selectedCustomer.phone)}" data-name="${escapeHTML(state.selectedCustomer.full_name || '')}" data-due="${escapeHTML(inst.due_date || '')}" data-amount="${inst.remaining}" data-overdue="${inst.is_overdue ? '1' : '0'}" title="WhatsApp ile taksit hatırlat">WhatsApp</button>` : ''}
            ${canPay && inst.installment_id ? `<button type="button" class="btn xs ghost" data-action="edit-installment" data-inst-id="${escapeHTML(inst.installment_id)}" data-due="${escapeHTML(inst.due_date || '')}" data-amount="${inst.amount}" data-label="${escapeHTML(inst.description)} (#${inst.installment_no})">Düzenle</button>` : ''}
            <button type="button" class="btn xs danger-outline" data-action="delete-installment" data-inst-id="${escapeHTML(inst.installment_id || '')}" data-rec-id="${escapeHTML(inst.receivable_id)}">Sil</button>
          </div>
        </div>`;
    }).join('');

    return `
      <div class="grouped-box">
        <div class="grouped-box-head">
          <div class="grouped-box-title">
            <span>${escapeHTML(g.meta.title)}</span>
            ${g.meta.dateLabel ? `<span class="muted small" style="font-weight:400;">• ${escapeHTML(g.meta.dateLabel)}</span>` : ''}
          </div>
          <div class="pill-row">
            ${statusBadge}
          </div>
        </div>
        ${showServicesStrip ? renderServicesMetaBarHTML(g.meta) : ''}
        <div class="grouped-box-body">${rowsHTML}</div>
      </div>`;
  }).join('');
}

function renderGroupedPaymentsHTML(txList, recById, allCustPkgs, svcMap) {
  if (!txList.length) {
    return '<div class="muted small">Aktif tahsilat kaydı yok. Ödeme aldığınızda pakete göre gruplanmış olarak burada görünür.</div>';
  }
  const byRec = new Map();
  for (const tx of txList) {
    const key = tx.receivable_id || 'other';
    if (!byRec.has(key)) byRec.set(key, []);
    byRec.get(key).push(tx);
  }

  const groups = Array.from(byRec.entries()).map(([recId, items]) => {
    items.sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')));
    const rec = recById.get(recId) || null;
    const meta = buildReceivableDisplayMeta(rec, allCustPkgs, svcMap);
    const netPaid = items.reduce((acc, t) => acc + (t.tx_type === 'refund' ? -Number(t.total_amount || 0) : Number(t.total_amount || 0)), 0);
    const collectionCount = items.filter((t) => t.tx_type !== 'refund').length;
    const latestAt = items[0] ? String(items[0].created_at || '') : '';
    return { recId, rec, meta, items, netPaid, collectionCount, latestAt };
  });

  groups.sort((a, b) => String(b.latestAt || '').localeCompare(String(a.latestAt || '')));

  return groups.map((g) => {
    const showServicesStrip = g.meta.servicePills.length > 1 || g.meta.productPills.length > 0;
    return `
      <div class="grouped-box">
        <div class="grouped-box-head">
          <div class="grouped-box-title">
            <span>${escapeHTML(g.meta.title)}</span>
            ${g.meta.dateLabel ? `<span class="muted small" style="font-weight:400;">• ${escapeHTML(g.meta.dateLabel)}</span>` : ''}
          </div>
          <div class="pill-row">
            <span class="badge confirmed">Ödenen ${formatMoney(Math.max(0, g.netPaid))}</span>
            ${g.rec && g.collectionCount > 1 ? `<button type="button" class="btn xs ghost" data-action="print-rec-combined-makbuz" data-rec-id="${escapeHTML(g.rec.id)}">Toplam Makbuz</button>` : ''}
          </div>
        </div>
        ${showServicesStrip ? renderServicesMetaBarHTML(g.meta) : ''}
        <div class="grouped-box-body">${g.items.map(renderPaymentTxRowHTML).join('')}</div>
      </div>`;
  }).join('');
}

function renderGroupedSessionsHTML(sessionsList, pkgGroups, pkgById, svcMap, includeBulkCb = true) {
  if (!sessionsList.length) {
    return '<div class="muted small">Henüz işlenmiş seans kaydı yok. Paketten "+ Seans İşle" dediğinizde pakete ve hizmete göre sıralanarak burada görünür.</div>';
  }
  const groupByPkgId = new Map();
  for (const grp of pkgGroups || []) {
    for (const p of grp.items) {
      groupByPkgId.set(p.id, grp);
    }
  }

  const byPkgGroup = new Map();
  for (const s of sessionsList) {
    const grp = groupByPkgId.get(s.package_id) || null;
    const key = grp ? grp.key : `pkg:${s.package_id || 'other'}`;
    if (!byPkgGroup.has(key)) {
      const fallbackPkg = pkgById.get(s.package_id) || null;
      byPkgGroup.set(key, {
        key,
        grp,
        title: grp ? grp.title : (fallbackPkg ? formatPackageServiceName(fallbackPkg, svcMap) : (s.service_name || 'Hizmet')),
        dateLabel: grp ? grp.dateLabel : (fallbackPkg && fallbackPkg.created_at ? new Date(fallbackPkg.created_at).toLocaleDateString('tr-TR') : ''),
        createdAt: grp ? grp.createdAt : (fallbackPkg ? (fallbackPkg.created_at || '') : (s.performed_at || '')),
        byServicePkg: new Map(),
      });
    }
    const bucket = byPkgGroup.get(key);
    const svcKey = s.package_id || s.service_name || 'svc';
    if (!bucket.byServicePkg.has(svcKey)) {
      const pObj = pkgById.get(s.package_id) || null;
      bucket.byServicePkg.set(svcKey, {
        serviceLabel: pObj ? formatPackageServiceName(pObj, svcMap) : (s.service_name || 'Hizmet'),
        totalSessions: pObj ? Number(pObj.total_sessions || s.total_sessions || 0) : Number(s.total_sessions || 0),
        items: [],
      });
    }
    bucket.byServicePkg.get(svcKey).items.push(s);
  }

  const orderedGroups = Array.from(byPkgGroup.values()).sort((a, b) => String(b.createdAt || '').localeCompare(String(a.createdAt || '')));

  return orderedGroups.map((bucket) => {
    const serviceList = Array.from(bucket.byServicePkg.values()).sort((a, b) => compareServiceNameTR(a.serviceLabel, b.serviceLabel));
    for (const svc of serviceList) {
      svc.items.sort((a, b) => {
        const noDiff = Number(a.session_no || 0) - Number(b.session_no || 0);
        if (noDiff !== 0) return noDiff;
        return String(a.performed_at || '').localeCompare(String(b.performed_at || ''));
      });
    }
    const isMultiService = (bucket.grp && bucket.grp.items.length > 1) || serviceList.length > 1;
    const totalDone = serviceList.reduce((acc, sv) => acc + sv.items.length, 0);

    if (!isMultiService && serviceList.length === 1) {
      const sv = serviceList[0];
      return `
        <div class="grouped-box">
          <div class="grouped-box-head">
            <div class="grouped-box-title">
              <span>${escapeHTML(sv.serviceLabel)}</span>
              ${bucket.dateLabel ? `<span class="muted small" style="font-weight:400;">• ${escapeHTML(bucket.dateLabel)}</span>` : ''}
            </div>
            <span class="badge neutral">${sv.items.length} / ${sv.totalSessions || sv.items.length} seans</span>
          </div>
          <div class="grouped-box-body">
            ${sv.items.map((s) => renderSessionRowHTML(s, includeBulkCb)).join('')}
          </div>
        </div>`;
    }

    const subGroupsHTML = serviceList.map((sv) => `
      <div class="service-subgroup">
        <div class="service-subgroup-head">
          <span>${escapeHTML(sv.serviceLabel)}</span>
          <span class="badge neutral">${sv.items.length} / ${sv.totalSessions || sv.items.length} seans</span>
        </div>
        <div class="service-subgroup-body">
          ${sv.items.map((s) => renderSessionRowHTML(s, includeBulkCb)).join('')}
        </div>
      </div>`).join('');

    return `
      <div class="grouped-box">
        <div class="grouped-box-head">
          <div class="grouped-box-title">
            <span>${escapeHTML(bucket.title)}</span>
            ${bucket.dateLabel ? `<span class="muted small" style="font-weight:400;">• ${escapeHTML(bucket.dateLabel)}</span>` : ''}
          </div>
          <span class="badge neutral">${totalDone} işlenen seans</span>
        </div>
        <div class="grouped-box-body">${subGroupsHTML}</div>
      </div>`;
  }).join('');
}

async function openCustomerDetail(customerId) {
  if (state.selectedCustomerId !== customerId) {
    state.detailTab = 'packages';
  }
  state.selectedCustomerId = customerId;
  activateSection('customer-detail');
  await renderCustomerDetail(customerId);
}

async function renderCustomerDetail(customerId) {
  const isSpec = isSpecialistRole();
  // Load customer profile + customer-scoped packages, sessions & forms.
  // Skip finance receivables & ledger calls for specialist role to prevent 403 Forbidden.
  const [freshCust, pkgRes, recRes, sRes, fRes, lRes] = await Promise.all([
    api(`/api/v1/customers/${customerId}`).catch(() => null),
    api(`/api/v1/packages?customer_id=${customerId}&limit=500`).catch(() => ({ items: [] })),
    isSpec
      ? Promise.resolve({ items: [] })
      : api(`/api/v1/finance/receivables?customer_id=${customerId}&only_open=false&limit=500`).catch(() => ({ items: [] })),
    api(`/api/v1/customers/${customerId}/sessions`).catch(() => ({ items: [] })),
    api(`/api/v1/customers/${customerId}/forms`).catch(() => ({ items: [] })),
    isSpec
      ? Promise.resolve({ transactions: [] })
      : api(`/api/v1/finance/customers/${customerId}/ledger`).catch(() => ({ transactions: [] })),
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
  const allCustRecs = state.receivables.filter((r) => r.customer_id === customerId && r.status !== 'cancelled');
  const pkgById = new Map(allCustPkgs.map((p) => [p.id, p]));
  const recById = new Map(allCustRecs.map((r) => [r.id, r]));

  const archPkgIds = archivedPackageIdSet();
  const activePkgs = allCustPkgs.filter((p) => !archPkgIds.has(p.id));
  const archivedPkgs = allCustPkgs.filter((p) => archPkgIds.has(p.id));
  const hasActivePackages = activePkgs.length > 0;
  const hasArchivedPackages = archivedPkgs.length > 0;
  const customerFullyArchived = !hasActivePackages && hasArchivedPackages && Number(c.remaining_balance || 0) <= 0.001;

  const archRecIds = new Set(
    allCustRecs.filter((r) => isReceivableArchived(r, archPkgIds, customerFullyArchived)).map((r) => r.id)
  );

  const activePkgGroups = buildCustomerPackageGroups(activePkgs, allCustRecs, svcMap);
  const archivedPkgGroups = buildCustomerPackageGroups(archivedPkgs, allCustRecs, svcMap);
  const allPkgGroups = [...activePkgGroups, ...archivedPkgGroups];

  const custInsts = allInstallmentsFlat()
    .filter((i) => i.customer_id === customerId && i.status !== 'cancelled' && !i.is_archived);
  const overdueInsts = custInsts.filter((i) => i.is_overdue);
  const dueTodayInsts = custInsts.filter((i) => i.is_due_today);
  const urgentInsts = custInsts.filter((i) => i.is_due_or_overdue);
  const urgentSum = urgentInsts.reduce((acc, i) => acc + i.remaining, 0);

  $('#detail-cust-name').textContent = c.full_name;
  const avEl = $('#detail-cust-avatar');
  if (avEl) {
    avEl.textContent = getCustomerInitials(c.full_name);
    avEl.className = c.is_blacklisted ? 'cust-avatar lg is-danger' : 'cust-avatar lg';
  }
  const sublineEl = $('#detail-cust-subline');
  if (sublineEl) {
    const createdLabel = c.created_at ? `Kayıt: ${new Date(c.created_at).toLocaleDateString('tr-TR')}` : '';
    sublineEl.textContent = createdLabel;
  }

  const infoItems = [];
  infoItems.push(`
    <div class="detail-info-item">
      <span class="detail-info-lbl">📞 Telefon</span>
      <strong class="detail-info-val cust-mono">${escapeHTML(formatPhonePretty(c.phone))}</strong>
    </div>`);
  if (!isSpec) {
    infoItems.push(`
      <div class="detail-info-item">
        <span class="detail-info-lbl">🪪 T.C. Kimlik No</span>
        ${c.tc_kimlik_no
          ? `<strong class="detail-info-val cust-mono">${escapeHTML(c.tc_kimlik_no)}</strong>`
          : `<button type="button" class="detail-info-add-link" data-action="open-edit-customer">+ T.C. Ekle</button>`}
      </div>`);
  }
  if (!isSpec && c.birth_date) {
    const age = computeAgeFromBirthDate(c.birth_date);
    infoItems.push(`
      <div class="detail-info-item">
        <span class="detail-info-lbl">🎂 Doğum Tarihi</span>
        <strong class="detail-info-val">${escapeHTML(formatDateTR(c.birth_date))}${age !== null ? ` <span class="muted small" style="font-weight:500;">(${age} yaş)</span>` : ''}</strong>
      </div>`);
  }
  if (c.preferred_staff_name) {
    infoItems.push(`
      <div class="detail-info-item">
        <span class="detail-info-lbl">👤 Özel Personel</span>
        <strong class="detail-info-val">${escapeHTML(c.preferred_staff_name)}</strong>
      </div>`);
  }
  if (!isSpec && c.address) {
    infoItems.push(`
      <div class="detail-info-item">
        <span class="detail-info-lbl">📍 Adres</span>
        <strong class="detail-info-val">${escapeHTML(c.address)}</strong>
      </div>`);
  }
  const clinicalNotes = [];
  if (c.skin_type_notes) clinicalNotes.push(c.skin_type_notes);
  if (c.hair_type) clinicalNotes.push(`Kıl: ${c.hair_type}`);
  if (c.skin_concern) clinicalNotes.push(`Sorun: ${c.skin_concern}`);
  if (clinicalNotes.length) {
    infoItems.push(`
      <div class="detail-info-item">
        <span class="detail-info-lbl">✨ Cilt & Kıl Notları</span>
        <strong class="detail-info-val">${escapeHTML(clinicalNotes.join(' • '))}</strong>
      </div>`);
  }
  $('#detail-cust-meta').innerHTML = infoItems.join('');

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

  const medBanner = $('#detail-medical-banner');
  if (medBanner) {
    if (typeof hasMedicalWarning === 'function' && hasMedicalWarning(c)) {
      medBanner.innerHTML = buildMedicalAlertBannerHTML(c);
      medBanner.classList.remove('hidden');
    } else {
      medBanner.innerHTML = '';
      medBanner.classList.add('hidden');
    }
  }

  const blBanner = $('#detail-blacklist-banner');
  const blText = $('#detail-blacklist-text');
  const blBtn = $('#detail-blacklist-btn');
  if (blBanner && blText) {
    if (c.is_blacklisted) {
      blText.innerHTML = `<strong>🚫 KARA LİSTE UYARISI:</strong> ${escapeHTML(c.blacklist_reason || 'Bu müşteri kara listededir.')}${Number(c.no_show_count || 0) > 0 ? ` <span class="small">(Gelmeme: ${c.no_show_count})</span>` : ''}`;
      blBanner.classList.remove('hidden');
    } else {
      blBanner.classList.add('hidden');
    }
  }
  if (blBtn) {
    blBtn.textContent = c.is_blacklisted ? 'Kara Liste (Aktif)' : 'Kara Liste';
    blBtn.classList.toggle('danger', Boolean(c.is_blacklisted));
  }

  const activeRemSess = activePkgs.reduce((acc, p) => acc + Number(p.remaining_sessions || 0), 0);
  const activeTotSess = activePkgs.reduce((acc, p) => acc + Number(p.total_sessions || 0), 0);
  $('#detail-kpi-sessions').textContent = `${activeRemSess} / ${activeTotSess}`;
  $('#detail-kpi-debt').textContent = formatMoney(c.remaining_balance || 0);
  $('#detail-kpi-overdue').textContent = formatMoney(urgentSum);
  $('#detail-kpi-overdue-card').classList.toggle('alert-card', urgentSum > 0);

  // Active packages list (finished & fully paid packages move cleanly to Archive below)
  const renderPkgRow = (p, linkedRec) => {
    const used = Math.max(0, Number(p.total_sessions || 0) - Number(p.remaining_sessions || 0));
    const pct = p.total_sessions > 0 ? Math.min(100, Math.round((used / p.total_sessions) * 100)) : 0;
    const zonesTxt = p.zone_names && p.zone_names.length ? p.zone_names.join(', ') : '';
    const canUse = p.status === 'active' && Number(p.remaining_sessions || 0) > 0;
    const isFrozen = p.status === 'frozen';
    const canTransfer = (p.status === 'active' || isFrozen) && Number(p.remaining_sessions || 0) > 0;
    const canSettle = p.status === 'active' || isFrozen;
    const priceTxt = Number(p.package_price || 0) > 0 ? ` • ${formatMoney(p.package_price)}` : '';
    const recHasDebt = linkedRec && Number(linkedRec.remaining_balance || 0) > 0.001;
    const frozenInfoParts = [];
    if (p.freeze_reason) frozenInfoParts.push(p.freeze_reason);
    if (p.frozen_until) frozenInfoParts.push(`Bitiş: ${formatDateTR(p.frozen_until)}`);
    const doneBadge = isFrozen
      ? `<span class="badge frozen">Donduruldu</span>`
      : (p.remaining_sessions === 0
        ? (recHasDebt ? '<span class="badge pending">Ödeme Bekliyor</span>' : '<span class="badge confirmed">Seans Tamamlandı</span>')
        : `<span class="badge pending">${escapeHTML(p.status)}</span>`);
    const nextPlanParts = [];
    if (p.next_session_date) nextPlanParts.push(formatDateTR(p.next_session_date) + (p.next_session_time ? ' ' + p.next_session_time : ''));
    if (p.next_session_staff_name) nextPlanParts.push(p.next_session_staff_name);
    const nextPlanBadge = !isFrozen && nextPlanParts.length && Number(p.remaining_sessions || 0) > 0
      ? `<span class="badge pending" style="margin-left:6px;">Sonraki Seans: ${escapeHTML(nextPlanParts.join(' • '))}</span>`
      : '';
    const pkgMenuItems = [];
    if (!isSpec) {
      pkgMenuItems.push(`<button type="button" class="action-menu-item" role="menuitem" data-action="edit-package" data-id="${escapeHTML(p.id)}">Düzenle</button>`);
      if (canUse) {
        pkgMenuItems.push(`<button type="button" class="action-menu-item" role="menuitem" data-action="open-freeze-package" data-id="${escapeHTML(p.id)}">Dondur</button>`);
      } else if (isFrozen) {
        pkgMenuItems.push(`<button type="button" class="action-menu-item" role="menuitem" data-action="unfreeze-package" data-id="${escapeHTML(p.id)}">Aktifleştir</button>`);
      }
      if (canTransfer) {
        pkgMenuItems.push(`<button type="button" class="action-menu-item" role="menuitem" data-action="open-transfer-package" data-id="${escapeHTML(p.id)}">Devret</button>`);
      }
      if (canSettle) {
        pkgMenuItems.push(`<button type="button" class="action-menu-item" role="menuitem" data-action="open-settle-cancel" data-id="${escapeHTML(p.id)}">İptal / Mahsup</button>`);
      }
      pkgMenuItems.push('<div class="action-menu-sep"></div>');
      pkgMenuItems.push(`<button type="button" class="action-menu-item danger" role="menuitem" data-action="delete-package" data-id="${escapeHTML(p.id)}">Sil</button>`);
    }
    const pkgMoreMenuHTML = pkgMenuItems.length
      ? `<div class="action-menu">
           <button type="button" class="btn xs ghost action-menu-trigger" data-menu-toggle aria-haspopup="menu" aria-expanded="false" title="Paket işlemleri">⋯</button>
           <div class="action-menu-panel" role="menu">${pkgMenuItems.join('')}</div>
         </div>`
      : '';
    return `
      <div class="pkg-card-top">
        <div class="row-check-wrap">
          ${isSpec ? '' : `<input type="checkbox" class="bulk-cb" data-bulk-item="detail-packages" value="${escapeHTML(p.id)}" />`}
          <div>
            <strong>${escapeHTML(formatPackageServiceName(p, svcMap))}</strong>
            ${isFrozen ? `<span class="badge frozen" style="margin-left:6px;">Donduruldu</span>` : ''}
            ${p.assigned_staff_name ? `<span class="badge neutral" style="margin-left:6px;">Personel: ${escapeHTML(p.assigned_staff_name)}</span>` : ''}
            ${nextPlanBadge}
            ${isFrozen && frozenInfoParts.length ? `<div class="muted small">Dondurma: ${escapeHTML(frozenInfoParts.join(' • '))}</div>` : ''}
            ${zonesTxt ? `<div class="muted small">${escapeHTML(zonesTxt)}</div>` : ''}
            ${!isFrozen && p.next_session_note && Number(p.remaining_sessions || 0) > 0 ? `<div class="muted small">Seans Notu: ${escapeHTML(p.next_session_note)}</div>` : ''}
            <div class="muted small" style="margin-top:2px;">${used} / ${p.total_sessions} seans yapıldı • <strong>${p.remaining_sessions} kalan</strong>${isSpec ? '' : escapeHTML(priceTxt)}</div>
          </div>
        </div>
        <div class="pill-row">
          ${canUse
            ? `<button type="button" class="btn xs accent" data-action="open-use-session" data-id="${escapeHTML(p.id)}">+ Seans İşle</button>
               <button type="button" class="btn xs ghost" data-action="open-next-staff" data-id="${escapeHTML(p.id)}" title="Bir sonraki seansın tarih, saat ve uzmanını planla">Planla</button>`
            : (isFrozen && !isSpec
              ? `<button type="button" class="btn xs primary" data-action="unfreeze-package" data-id="${escapeHTML(p.id)}">Aktifleştir</button>`
              : doneBadge)}
          ${pkgMoreMenuHTML}
        </div>
      </div>
      <div class="progress-track"><div class="progress-fill" style="width:${pct}%;"></div></div>`;
  };

  const renderBundledProductsFooter = (rec) => {
    const prods = rec && Array.isArray(rec.product_items) ? rec.product_items : [];
    if (!prods.length) return '';
    const labels = prods.map((pr) => `${pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name}${Number(pr.total_price || 0) > 0 ? ` (${formatMoney(pr.total_price)})` : ''}`);
    const recPaid = Math.max(0, Number(rec.paid_amount || 0) - Number(rec.refunded_amount || 0));
    const btnLabel = recPaid > 0.005 ? 'Ürün Makbuzu' : 'Ürün Fişi';
    const makbuzBtn = !isSpec && rec && rec.id
      ? `<button type="button" class="btn xs ghost" data-action="print-product-makbuz" data-rec-id="${escapeHTML(rec.id)}">${btnLabel}</button>`
      : '';
    return `<div class="muted small" style="margin-top:8px;padding-top:8px;border-top:1px dashed var(--border);display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;"><span><strong>Paket İçi Ürün:</strong> ${escapeHTML(labels.join(' • '))}</span>${makbuzBtn}</div>`;
  };

  const pkgBox = $('#detail-packages-list');
  pkgBox.innerHTML = activePkgGroups.length
    ? activePkgGroups.map((grp) => {
        const linkedRec = grp.receivable;
        const prodFooter = renderBundledProductsFooter(linkedRec);
        if (grp.items.length === 1) {
          return `<div class="pkg-card">${renderPkgRow(grp.items[0], linkedRec)}${prodFooter}</div>`;
        }
        const hasActiveBundleItem = grp.items.some((p) => p.status === 'active' || p.status === 'frozen');
        const bundleMenuHTML = isSpec
          ? ''
          : `<div class="action-menu">
               <button type="button" class="btn xs ghost action-menu-trigger" data-menu-toggle aria-haspopup="menu" aria-expanded="false">⋯ Paket İşlemleri</button>
               <div class="action-menu-panel" role="menu">
                 <button type="button" class="action-menu-item" role="menuitem" data-action="edit-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Paketi Düzenle</button>
                 ${hasActiveBundleItem ? `<button type="button" class="action-menu-item" role="menuitem" data-action="open-settle-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Paketi İptal / Mahsup</button>` : ''}
                 <div class="action-menu-sep"></div>
                 <button type="button" class="action-menu-item danger" role="menuitem" data-action="delete-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Paketi Sil</button>
               </div>
             </div>`;
        return `
          <div class="pkg-card bundle-card">
            <div class="bundle-head">
              <div>
                <strong>Hizmet Paketi</strong>
                <span class="badge neutral" style="margin-left:6px;">${grp.items.length} Hizmet</span>
                ${!isSpec && grp.totalPrice > 0 ? `<span class="muted small" style="margin-left:8px;">Toplam <strong>${formatMoney(grp.totalPrice)}</strong></span>` : ''}
              </div>
              <div class="pill-row">${bundleMenuHTML}</div>
            </div>
            ${grp.items.map((p) => `<div class="bundle-item-row">${renderPkgRow(p, linkedRec)}</div>`).join('')}
            ${prodFooter}
          </div>`;
      }).join('')
    : `<div class="muted small">${archivedPkgGroups.length > 0 ? 'Aktif paket yok. Tamamlanan paketler tüm ödeme, seans ve form geçmişiyle aşağıdaki Arşiv bölümünde yer alır.' : 'Bu müşteriye henüz paket tanımlanmamış. "+ Paket & Taksit Ekle" ile başlayın.'}</div>`;

  // Active Product sales list (excludes archived packages' bundled products; when customer is fully archived, moves standalone paid products to Archive too)
  const archivedStandaloneProdRecs = [];
  const prodSalesBox = $('#detail-products-list');
  if (prodSalesBox) {
    const activeProdEntries = [];
    for (const r of allCustRecs) {
      const isStandalone = !r.package_id && !r.bundle_id;
      const isBundled = (r.package_id || r.bundle_id) && Array.isArray(r.product_items) && r.product_items.length > 0;
      if (!isStandalone && !isBundled) continue;
      if (archRecIds.has(r.id)) {
        if (isStandalone) archivedStandaloneProdRecs.push(r);
        continue;
      }
      activeProdEntries.push({ kind: isStandalone ? 'standalone' : 'bundled', rec: r, createdAt: r.created_at || '' });
    }
    activeProdEntries.sort((a, b) => String(b.createdAt).localeCompare(String(a.createdAt)));

    prodSalesBox.innerHTML = activeProdEntries.length
      ? activeProdEntries.map(({ kind, rec: r }) => {
          const dt = r.created_at ? new Date(r.created_at).toLocaleDateString('tr-TR') : '';
          const rem = Math.max(0, Number(r.remaining_balance ?? (Number(r.total_amount || 0) - (Number(r.paid_amount || 0) - Number(r.refunded_amount || 0)))));
          const paid = Math.max(0, Number(r.paid_amount || 0) - Number(r.refunded_amount || 0));
          const isPaid = rem <= 0.005;
          const latestTx = state.customerTransactions.find((t) => t.receivable_id === r.id && t.tx_type !== 'refund');

          if (kind === 'bundled') {
            const items = r.product_items || [];
            const prodTitle = items.map((pr) => (pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name)).join(' + ');
            const prodTotal = items.reduce((acc, pr) => acc + Number(pr.total_price || 0), 0);
            const recMeta = buildReceivableDisplayMeta(r, allCustPkgs, svcMap);
            return `
              <div class="inst-row ${isPaid ? 'paid' : ''}">
                <div>
                  <strong>${escapeHTML(prodTitle)}</strong>
                  <span class="badge neutral" style="margin-left:6px;">Paket İçi</span>
                  <div class="muted small">${dt ? escapeHTML(dt) + ' • ' : ''}${escapeHTML(recMeta.title)}</div>
                </div>
                <div class="pill-row">
                  <strong>${formatMoney(prodTotal)}</strong>
                  ${isPaid ? '<span class="badge paid">Ödendi</span>' : `<span class="badge pending">Kalan ${formatMoney(rem)}</span>`}
                  <button type="button" class="btn xs ghost" data-action="print-product-makbuz" data-rec-id="${escapeHTML(r.id)}" title="${paid > 0.005 ? 'Yalnızca ürünlerin yer aldığı ayrı makbuz yazdır' : 'Ödenmemiş ürün için teslim ve borç bilgi fişi yazdır'}">${paid > 0.005 ? 'Ürün Makbuzu' : 'Ürün Fişi'}</button>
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
                ${paid > 0.005 && latestTx
                  ? `<button type="button" class="btn xs ghost" data-action="print-makbuz" data-id="${escapeHTML(latestTx.id)}">Ürün Makbuzu</button>`
                  : `<button type="button" class="btn xs ghost" data-action="print-product-makbuz" data-rec-id="${escapeHTML(r.id)}" title="Ödenmemiş ürün için teslim ve borç bilgi fişi yazdır">Ürün Fişi</button>`}
                <button type="button" class="btn xs danger-outline" data-action="delete-product-sale" data-rec-id="${escapeHTML(r.id)}">Sil</button>
              </div>
            </div>`;
        }).join('')
      : `<div class="muted small">${archivedStandaloneProdRecs.length > 0 ? 'Aktif ürün satışı yok. Tamamlanan ürün satışları aşağıdaki Arşiv bölümünde yer alır.' : 'Bu müşteriye kayıtlı ürün satışı yok. "+ Ürün Sat" ile peşin veya taksitli ürün satabilirsiniz.'}</div>`;
  }

  // Active Installments list — grouped by Package -> Services -> Installment No
  $('#detail-installments-list').innerHTML = renderGroupedInstallmentsHTML(custInsts, recById, allCustPkgs, svcMap);

  // Split payment transactions into Active vs Archived (by linked receivable)
  const activeTransactions = [];
  const archivedTxByRecId = new Map();
  for (const tx of state.customerTransactions) {
    if (tx.receivable_id && archRecIds.has(tx.receivable_id)) {
      if (!archivedTxByRecId.has(tx.receivable_id)) archivedTxByRecId.set(tx.receivable_id, []);
      archivedTxByRecId.get(tx.receivable_id).push(tx);
    } else {
      activeTransactions.push(tx);
    }
  }

  const combinedMakbuzBtn = $('#print-combined-makbuz-btn');
  if (combinedMakbuzBtn) {
    const hasActiveCollections = activeTransactions.some((t) => t.tx_type !== 'refund');
    combinedMakbuzBtn.classList.toggle('hidden', !hasActiveCollections);
  }
  $('#detail-payments-list').innerHTML = renderGroupedPaymentsHTML(activeTransactions, recById, allCustPkgs, svcMap);

  // Split forms into Active vs Archived (attached to their archived package group or 'general')
  const activeForms = [];
  const archivedFormsByGroup = new Map();
  for (const f of state.customerForms) {
    const cls = classifyFormForArchive(
      f, customerId, allCustPkgs, allCustRecs, archPkgIds, archRecIds, state.services, hasActivePackages, hasArchivedPackages
    );
    if (cls.isArchived) {
      const gk = cls.groupKey || 'general';
      if (!archivedFormsByGroup.has(gk)) archivedFormsByGroup.set(gk, []);
      archivedFormsByGroup.get(gk).push(f);
    } else {
      activeForms.push(f);
    }
  }
  const formsBox = $('#detail-forms-list');
  formsBox.innerHTML = activeForms.length
    ? activeForms.map((f) => renderFormRowHTML(f, true)).join('')
    : `<div class="muted small">${state.customerForms.length > 0 ? 'Aktif form yok. Tamamlanan paketlere ait eski formlar aşağıdaki Arşiv bölümünde saklanır.' : 'Henüz kayıtlı form yok. "+ Form Oluştur" ile sözleşme, onam veya seans takip formu doldurup A4 yazdırabilirsiniz.'}</div>`;

  // Split sessions into Active vs Archived (by package_id)
  const activeSessions = [];
  const archivedSessionsByPkgId = new Map();
  for (const s of state.customerSessions) {
    if (archPkgIds.has(s.package_id)) {
      if (!archivedSessionsByPkgId.has(s.package_id)) archivedSessionsByPkgId.set(s.package_id, []);
      archivedSessionsByPkgId.get(s.package_id).push(s);
    } else {
      activeSessions.push(s);
    }
  }
  $('#detail-sessions-list').innerHTML = activeSessions.length
    ? renderGroupedSessionsHTML(activeSessions, activePkgGroups, pkgById, svcMap, true)
    : `<div class="muted small">${state.customerSessions.length > 0 ? 'Aktif seans geçmişi yok. Tamamlanan paketlerin seans geçmişi aşağıdaki Arşiv bölümünde yer alır.' : 'Henüz işlenmiş seans kaydı yok. Paketten "+ Seans İşle" dediğinizde pakete ve hizmete göre burada görünür.'}</div>`;

  // Rich expandable Archive section inside Customer Detail
  const archCard = $('#detail-archive-card');
  const generalArchivedForms = archivedFormsByGroup.get('general') || [];
  const hasAnyArchive = !isSpec && (archivedPkgGroups.length > 0 || generalArchivedForms.length > 0 || archivedStandaloneProdRecs.length > 0);
  state.detailHasArchive = hasAnyArchive;

  // Update Customer Detail sub-tab labels with live counts
  const tabPkg = $('#detail-tab-packages');
  if (tabPkg) tabPkg.textContent = `Paketler & Seanslar (${activePkgs.length})`;
  const tabFin = $('#detail-tab-finance');
  if (tabFin) {
    const openInstCount = custInsts.filter((i) => i.status !== 'paid').length;
    tabFin.textContent = openInstCount > 0 ? `Cari & Ödemeler (${openInstCount} taksit)` : 'Cari & Ödemeler';
  }
  const tabFrm = $('#detail-tab-forms');
  if (tabFrm) tabFrm.textContent = `Formlar & Sözleşmeler (${activeForms.length})`;
  const tabArc = $('#detail-tab-archive');
  if (tabArc) {
    const archTotal = archivedPkgGroups.length + archivedStandaloneProdRecs.length + generalArchivedForms.length;
    tabArc.textContent = `Arşiv (${archTotal})`;
    tabArc.classList.toggle('hidden', !hasAnyArchive);
  }
  if (hasAnyArchive) {
    archCard.classList.remove('hidden');
    const countParts = [];
    if (archivedPkgGroups.length > 0) countParts.push(`${archivedPkgGroups.length} paket`);
    if (archivedStandaloneProdRecs.length > 0) countParts.push(`${archivedStandaloneProdRecs.length} ürün`);
    $('#detail-archive-count').textContent = countParts.join(' • ') || 'Arşiv';

    const usedFormGroupKeys = new Set(['general']);
    const archCardsHTML = archivedPkgGroups.map((grp) => {
      usedFormGroupKeys.add(grp.key);
      const grpTxs = grp.receivable ? (archivedTxByRecId.get(grp.receivable.id) || []) : [];
      grpTxs.sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')));
      const grpSessions = [];
      for (const p of grp.items) {
        const list = archivedSessionsByPkgId.get(p.id);
        if (list) grpSessions.push(...list);
      }
      const grpForms = [...(archivedFormsByGroup.get(grp.key) || [])];
      // Also collect any forms keyed by individual package ID inside a bundle
      if (grp.bundleId) {
        for (const p of grp.items) {
          const pkKey = `pkg:${p.id}`;
          if (!usedFormGroupKeys.has(pkKey) && archivedFormsByGroup.has(pkKey)) {
            usedFormGroupKeys.add(pkKey);
            grpForms.push(...archivedFormsByGroup.get(pkKey));
          }
        }
      }
      const collectionCount = grpTxs.filter((t) => t.tx_type !== 'refund').length;

      const servicesHTML = grp.items.map((p) => {
        const zonesTxt = p.zone_names && p.zone_names.length ? ` • ${p.zone_names.join(', ')}` : '';
        return `
          <div class="inst-row paid">
            <div>
              <strong>${escapeHTML(formatPackageServiceName(p, svcMap))}</strong>
              <div class="muted small">${p.total_sessions} / ${p.total_sessions} seans${escapeHTML(zonesTxt)}</div>
            </div>
            <div class="pill-row">
              <strong>${formatMoney(p.package_price || 0)}</strong>
              ${grp.items.length === 1 ? '' : `<button type="button" class="btn xs ghost" data-action="edit-package" data-id="${escapeHTML(p.id)}">Düzenle</button>`}
            </div>
          </div>`;
      }).join('');

      const prodsHTML = grp.products.length
        ? `<div class="muted small" style="margin-top:4px;"><strong>Paket İçi Ürünler:</strong> ${escapeHTML(grp.products.map((pr) => `${pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name}${Number(pr.total_price || 0) > 0 ? ` (${formatMoney(pr.total_price)})` : ''}`).join(' • '))}</div>`
        : '';

      const editActionBtn = grp.items.length > 1
        ? `<button type="button" class="btn xs ghost" data-action="edit-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Düzenle</button>
           <button type="button" class="btn xs danger-outline" data-action="delete-bundle" data-bundle-id="${escapeHTML(grp.bundleId)}">Sil</button>`
        : `<button type="button" class="btn xs ghost" data-action="edit-package" data-id="${escapeHTML(grp.items[0].id)}">Düzenle</button>
           <button type="button" class="btn xs danger-outline" data-action="delete-package" data-id="${escapeHTML(grp.items[0].id)}">Sil</button>`;

      const summaryMeta = [
        `${grp.totalSessions} / ${grp.totalSessions} seans`,
        grpTxs.length ? `${grpTxs.length} ödeme` : null,
        grpSessions.length ? `${grpSessions.length} seans kaydı` : null,
        grpForms.length ? `${grpForms.length} form` : null,
        grp.dateLabel || null,
      ].filter(Boolean).join(' • ');

      return `
        <details class="archive-pkg-card">
          <summary class="archive-pkg-summary">
            <div style="display:flex;align-items:center;gap:8px;min-width:0;">
              <span class="archive-pkg-caret">▸</span>
              <div>
                <strong>${escapeHTML(grp.title)}</strong>
                <span class="badge confirmed" style="margin-left:6px;">Tamamlandı & Ödendi</span>
                <div class="muted small" style="margin-top:2px;">${escapeHTML(summaryMeta)}</div>
              </div>
            </div>
            <div class="pill-row">
              <strong>${formatMoney(grp.totalPrice)}</strong>
              ${editActionBtn}
            </div>
          </summary>
          <div class="archive-pkg-body">
            <div class="archive-subsec">
              <div class="archive-subsec-title">Paket Hizmetleri${grp.products.length ? ' & Ürünler' : ''}</div>
              ${servicesHTML}
              ${prodsHTML}
            </div>

            <div class="archive-subsec">
              <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;">
                <div class="archive-subsec-title">Ödeme Geçmişi, Makbuzlar & Dekontlar (${grpTxs.length})</div>
                ${grp.receivable && collectionCount > 1 ? `<button type="button" class="btn xs ghost" data-action="print-rec-combined-makbuz" data-rec-id="${escapeHTML(grp.receivable.id)}">Paket Toplam Makbuzu</button>` : ''}
              </div>
              ${grpTxs.length ? grpTxs.map(renderPaymentTxRowHTML).join('') : '<div class="muted small">Bu pakete ait kayıtlı ödeme işlemi yok.</div>'}
            </div>

            <div class="archive-subsec">
              <div class="archive-subsec-title">Seans Geçmişi (${grpSessions.length})</div>
              ${grpSessions.length
                ? renderGroupedSessionsHTML(grpSessions, [grp], pkgById, svcMap, false)
                : '<div class="muted small">Bu pakete ait kayıtlı seans işlemi yok.</div>'}
            </div>

            ${grpForms.length ? `
              <div class="archive-subsec">
                <div class="archive-subsec-title">Formlar & Sözleşmeler (${grpForms.length})</div>
                ${grpForms.map((f) => renderFormRowHTML(f, false)).join('')}
              </div>` : ''}
          </div>
        </details>`;
    });

    // Catch any archived forms whose groupKey wasn't matched to an archivedPkgGroup
    const leftoverForms = [...generalArchivedForms];
    for (const [gk, list] of archivedFormsByGroup.entries()) {
      if (!usedFormGroupKeys.has(gk)) leftoverForms.push(...list);
    }

    if (leftoverForms.length > 0 || archivedStandaloneProdRecs.length > 0) {
      const standaloneHTML = archivedStandaloneProdRecs.map((r) => {
        const dt = r.created_at ? new Date(r.created_at).toLocaleDateString('tr-TR') : '';
        const cleanTitle = String(r.description || 'Ürün Satışı').replace(/^Ürün:\s*/i, '');
        const rTxs = (archivedTxByRecId.get(r.id) || []).sort((a, b) => String(b.created_at || '').localeCompare(String(a.created_at || '')));
        return `
          <div class="grouped-box">
            <div class="grouped-box-head">
              <div class="grouped-box-title">
                <span>${escapeHTML(cleanTitle)}</span>
                ${dt ? `<span class="muted small" style="font-weight:400;">• ${escapeHTML(dt)}</span>` : ''}
              </div>
              <div class="pill-row">
                <strong>${formatMoney(r.total_amount || 0)}</strong>
                <span class="badge paid">Ödendi</span>
                <button type="button" class="btn xs danger-outline" data-action="delete-product-sale" data-rec-id="${escapeHTML(r.id)}">Sil</button>
              </div>
            </div>
            ${rTxs.length ? `<div class="grouped-box-body">${rTxs.map(renderPaymentTxRowHTML).join('')}</div>` : ''}
          </div>`;
      }).join('');

      const extraSummary = [
        leftoverForms.length ? `${leftoverForms.length} genel form` : null,
        archivedStandaloneProdRecs.length ? `${archivedStandaloneProdRecs.length} ürün satışı` : null,
      ].filter(Boolean).join(' • ');

      archCardsHTML.push(`
        <details class="archive-pkg-card">
          <summary class="archive-pkg-summary">
            <div style="display:flex;align-items:center;gap:8px;">
              <span class="archive-pkg-caret">▸</span>
              <div>
                <strong>Genel Arşiv Kayıtları</strong>
                <div class="muted small" style="margin-top:2px;">${escapeHTML(extraSummary)}</div>
              </div>
            </div>
            <span class="badge neutral">Arşiv</span>
          </summary>
          <div class="archive-pkg-body">
            ${archivedStandaloneProdRecs.length ? `
              <div class="archive-subsec">
                <div class="archive-subsec-title">Tamamlanan Ürün Satışları (${archivedStandaloneProdRecs.length})</div>
                ${standaloneHTML}
              </div>` : ''}
            ${leftoverForms.length ? `
              <div class="archive-subsec">
                <div class="archive-subsec-title">Genel Formlar & Onamlar (${leftoverForms.length})</div>
                ${leftoverForms.map((f) => renderFormRowHTML(f, false)).join('')}
              </div>` : ''}
          </div>
        </details>`);
    }

    $('#detail-archive-list').innerHTML = archCardsHTML.join('');
  } else {
    archCard.classList.add('hidden');
    $('#detail-archive-list').innerHTML = '';
  }
  if (typeof setCustomerDetailTab === 'function') {
    setCustomerDetailTab(state.detailTab || 'packages');
  }
  if (typeof applyRoleBasedUI === 'function') {
    applyRoleBasedUI();
  }
  ['detail-packages', 'detail-products', 'detail-installments', 'detail-forms', 'detail-sessions'].forEach(syncBulkGroupUI);
}

function renderUpcomingSessionsTab() {
  const isCompleted = state.upcomingSessionsFilter === 'completed';
  const page = state.upcomingSessionsPage || { items: [], total: 0, counts: {}, offset: 0 };
  const cPage = state.completedSessionsPage || { items: [], total: 0, offset: 0 };
  const counts = page.counts || {};
  $('#up-tab-all').textContent = `Girilecekler (${Number(counts.all || 0)})`;
  $('#up-tab-today').textContent = `Bugün & Geçen (${Number(counts.today || 0)})`;
  $('#up-tab-scheduled').textContent = `Tarihli Planlananlar (${Number(counts.scheduled || 0)})`;
  $('#up-tab-unscheduled').textContent = `Tarih Bekleyenler (${Number(counts.unscheduled || 0)})`;
  const compTab = $('#up-tab-completed');
  if (compTab) compTab.textContent = `Girilmiş Seanslar (${Number(counts.completed ?? cPage.total ?? 0)})`;

  document.querySelectorAll('[data-upcoming-filter]').forEach((btn) => {
    btn.classList.toggle('active-filter', btn.dataset.upcomingFilter === state.upcomingSessionsFilter);
  });

  const thDate = $('#up-th-date');
  const thStaff = $('#up-th-staff');
  if (thDate) thDate.textContent = isCompleted ? 'İşlenme Tarihi / Saat' : 'Planlanan Tarih / Saat';
  if (thStaff) thStaff.textContent = isCompleted ? 'Giren Uzman & Not' : 'Girecek Uzman & Not';

  // Sync Service filter dropdown
  const svcSel = $('#upcoming-service-filter');
  if (svcSel) {
    const curSvc = state.upcomingSessionsServiceId || '';
    const sortedSvcs = [...(state.services || [])].sort((a, b) => String(a.name || '').localeCompare(String(b.name || ''), 'tr'));
    svcSel.innerHTML = '<option value="">Tüm Hizmetler</option>'
      + sortedSvcs.map((s) => `<option value="${escapeHTML(s.id)}" ${curSvc === s.id ? 'selected' : ''}>${escapeHTML(s.name)}</option>`).join('');
  }

  // Sync Sort options depending on Upcoming vs Completed mode
  const sortSel = $('#upcoming-sort');
  if (sortSel) {
    const sortOpts = isCompleted
      ? [
          ['newest', 'Sırala: En Yeni'],
          ['oldest', 'Sırala: En Eski'],
          ['name_asc', 'Sırala: Müşteri (A–Z)'],
          ['name_desc', 'Sırala: Müşteri (Z–A)'],
          ['staff_asc', 'Sırala: Uzmana Göre (A–Z)'],
        ]
      : [
          ['schedule', 'Sırala: Tarih & Öncelik'],
          ['name_asc', 'Sırala: Müşteri (A–Z)'],
          ['name_desc', 'Sırala: Müşteri (Z–A)'],
          ['remaining_asc', 'Sırala: En Az Kalan Seans'],
          ['remaining_desc', 'Sırala: En Çok Kalan Seans'],
          ['staff_asc', 'Sırala: Uzmana Göre (A–Z)'],
          ['newest', 'Sırala: En Yeni Paket'],
        ];
    const validKeys = new Set(sortOpts.map((o) => o[0]));
    const activeSort = validKeys.has(state.upcomingSessionsSort) ? state.upcomingSessionsSort : sortOpts[0][0];
    sortSel.innerHTML = sortOpts.map(([val, lbl]) => `<option value="${val}" ${activeSort === val ? 'selected' : ''}>${lbl}</option>`).join('');
  }

  // Sync Special Request button, Quick Date buttons & Date inputs
  const specialBtn = $('#upcoming-special-btn');
  if (specialBtn) {
    specialBtn.classList.toggle('hidden', isCompleted);
    specialBtn.classList.toggle('active-filter', Boolean(state.upcomingSessionsOnlySpecial));
  }
  $('#up-qdate-tomorrow')?.classList.toggle('hidden', isCompleted);
  $('#up-qdate-yesterday')?.classList.toggle('hidden', !isCompleted);
  document.querySelectorAll('[data-sessions-quick-date]').forEach((b) => {
    b.classList.toggle('active-filter', b.dataset.sessionsQuickDate === state.upcomingSessionsQuickDate);
  });
  const dfEl = $('#upcoming-date-from');
  const dtEl = $('#upcoming-date-to');
  if (dfEl && dfEl.value !== (state.upcomingSessionsDateFrom || '')) dfEl.value = state.upcomingSessionsDateFrom || '';
  if (dtEl && dtEl.value !== (state.upcomingSessionsDateTo || '')) dtEl.value = state.upcomingSessionsDateTo || '';

  // Live filter summary & Clear Filters button
  const activeTotal = isCompleted ? Number(cPage.total || 0) : Number(page.total || 0);
  const summaryParts = [];
  if (state.upcomingSessionsStaff === '__unassigned__') summaryParts.push('Uzman Atanmamış');
  else if (state.upcomingSessionsStaff) summaryParts.push(state.upcomingSessionsStaff);
  if (state.upcomingSessionsServiceId) {
    const sObj = (state.services || []).find((x) => x.id === state.upcomingSessionsServiceId);
    if (sObj) summaryParts.push(sObj.name);
  }
  if (state.upcomingSessionsOnlySpecial && !isCompleted) summaryParts.push('Özel İstek');
  if (state.upcomingSessionsDateFrom || state.upcomingSessionsDateTo) {
    const fLbl = state.upcomingSessionsDateFrom ? formatDateTR(state.upcomingSessionsDateFrom) : '...';
    const tLbl = state.upcomingSessionsDateTo ? formatDateTR(state.upcomingSessionsDateTo) : '...';
    summaryParts.push(fLbl === tLbl ? fLbl : `${fLbl} – ${tLbl}`);
  }
  const hasFilters = Boolean(
    state.upcomingSessionsStaff ||
    state.upcomingSessionsServiceId ||
    state.upcomingSessionsDateFrom ||
    state.upcomingSessionsDateTo ||
    (state.upcomingSessionsOnlySpecial && !isCompleted) ||
    state.upcomingSessionsSearch.trim()
  );
  const sumEl = $('#sessions-filter-summary');
  if (sumEl) {
    sumEl.textContent = summaryParts.length
      ? `${summaryParts.join(' • ')} • Toplam ${activeTotal} seans`
      : `Toplam ${activeTotal} seans`;
  }
  $('#sessions-clear-filters-btn')?.classList.toggle('hidden', !hasFilters);

  const staffSel = $('#upcoming-staff-filter');
  if (staffSel) {
    const names = new Set((state.staff || []).map((s) => String(s.name || '').trim()).filter(Boolean));
    for (const it of page.items || []) {
      if (it.effective_staff_name) names.add(String(it.effective_staff_name).trim());
    }
    for (const it of cPage.items || []) {
      if (it.staff_name) names.add(String(it.staff_name).trim());
    }
    const sortedNames = Array.from(names).sort((a, b) => a.localeCompare(b, 'tr'));
    const curVal = state.upcomingSessionsStaff || '';
    staffSel.innerHTML = `<option value="">Tüm Uzmanlar</option>`
      + sortedNames.map((n) => `<option value="${escapeHTML(n)}" ${curVal === n ? 'selected' : ''}>${escapeHTML(n)}</option>`).join('')
      + `<option value="__unassigned__" ${curVal === '__unassigned__' ? 'selected' : ''}>Uzman Atanmamış</option>`;
  }

  const tbody = $('#upcoming-sessions-body');
  if (isCompleted) {
    const list = cPage.items || [];
    tbody.innerHTML = list.length
      ? list.map((it) => {
          const dt = new Date(it.performed_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
          const svcTitle = it.sub_type ? `${it.service_name} — ${it.sub_type}` : (it.service_name || 'Hizmet');
          const zonesTxt = Array.isArray(it.zone_names) && it.zone_names.length ? it.zone_names.join(', ') : '';
          let staffHTML = it.staff_name
            ? `<span class="badge confirmed">${escapeHTML(it.staff_name)}</span>`
            : '<span class="muted small">Belirtilmedi</span>';
          if (it.note) {
            staffHTML += `<div class="muted small" style="margin-top:2px;">Not: ${escapeHTML(it.note)}</div>`;
          }
          if (typeof formatLaserParamsBadgeHTML === 'function') {
            staffHTML += formatLaserParamsBadgeHTML(it);
          }
          return `
            <tr>
              <td>
                <span class="badge confirmed">Tamamlandı</span>
                <div class="muted small" style="margin-top:2px;">${escapeHTML(dt)}</div>
              </td>
              <td>
                <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(it.customer_id)}">${escapeHTML(it.customer_name)}</a>
                <div class="muted small">${escapeHTML(it.customer_phone || '')}</div>
              </td>
              <td>
                <strong>${escapeHTML(svcTitle)}</strong>
                <span class="badge neutral" style="margin-left:6px;">${it.session_no}. Seans / ${it.total_sessions}</span>
                ${zonesTxt ? `<div class="muted small">${escapeHTML(zonesTxt)}</div>` : ''}
              </td>
              <td>${staffHTML}</td>
              <td style="text-align:right;">
                <div class="pill-row" style="justify-content:flex-end;">
                  ${isSpecialistRole() ? '' : `
                  <button type="button" class="btn xs ghost" data-action="edit-session" data-id="${escapeHTML(it.id)}" data-cust-id="${escapeHTML(it.customer_id)}">Düzenle</button>
                  <button type="button" class="btn xs danger-outline" data-action="delete-session" data-id="${escapeHTML(it.id)}" data-cust-id="${escapeHTML(it.customer_id)}">Sil</button>`}
                  <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(it.customer_id)}">Detay</button>
                </div>
              </td>
            </tr>`;
        }).join('')
      : '<tr><td colspan="5" class="muted" style="text-align:center;padding:32px;">Bu filtrede girilmiş seans kaydı bulunamadı.</td></tr>';
    renderPager('#upcoming-sessions-pager', 'completed-sessions', cPage.total, cPage.offset, state.pageSize);
    return;
  }

  const SOURCE_LABELS = {
    next_session: 'Özel İstek',
    package: 'Paket Uzmanı',
    customer: 'Müşteri Tercihi',
  };

  const list = page.items || [];
  const listConflictIds = typeof detectConflictPackageIds === 'function' ? detectConflictPackageIds(list) : new Set();
  tbody.innerHTML = list.length
    ? list.map((it) => {
        const isConflict = listConflictIds.has(it.package_id);
        let rowCls = '';
        let schedHTML = '<span class="muted small">Tarih belirlenmedi</span>';
        const timePart = it.next_session_time ? ` • <strong>${escapeHTML(it.next_session_time)}</strong>` : '';
        const conflictBadge = isConflict ? ' <span class="badge overdue" title="Aynı uzman için aynı gün/saat çakışması!">Çakışma!</span>' : '';
        if (it.schedule_status === 'today') {
          rowCls = 'row-due-today';
          schedHTML = `<span class="badge pending">BUGÜN</span>${timePart}${conflictBadge}<div class="muted small">${escapeHTML(formatDateTR(it.next_session_date))}</div>`;
        } else if (it.schedule_status === 'overdue') {
          rowCls = 'row-overdue';
          schedHTML = `<span class="badge overdue">TARİHİ GEÇTİ</span>${timePart}${conflictBadge}<div class="muted small">${escapeHTML(formatDateTR(it.next_session_date))}</div>`;
        } else if (it.schedule_status === 'upcoming' && it.next_session_date) {
          schedHTML = `<strong>${escapeHTML(formatDateTR(it.next_session_date))}</strong>${timePart}${conflictBadge}`;
        }
        if (isConflict) rowCls = 'row-overdue';

        const svcTitle = it.sub_type ? `${it.service_name} — ${it.sub_type}` : (it.service_name || 'Hizmet');
        const zonesTxt = Array.isArray(it.zone_names) && it.zone_names.length ? it.zone_names.join(', ') : '';

        let staffHTML = '<span class="muted small">Atanmadı</span>';
        if (it.effective_staff_name) {
          const srcLabel = SOURCE_LABELS[it.staff_source] || '';
          const badgeCls = it.staff_source === 'next_session' ? 'pending' : 'confirmed';
          staffHTML = `<span class="badge ${badgeCls}">${escapeHTML(it.effective_staff_name)}</span>`
            + (srcLabel ? `<div class="muted small" style="margin-top:2px;">${escapeHTML(srcLabel)}</div>` : '');
        }
        if (it.next_session_note) {
          staffHTML += `<div class="muted small" style="margin-top:2px;">Not: ${escapeHTML(it.next_session_note)}</div>`;
        }

        return `
          <tr class="${rowCls}">
            <td>${schedHTML}</td>
            <td>
              <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(it.customer_id)}">${escapeHTML(it.customer_name)}</a>
              ${typeof hasMedicalWarning === 'function' && hasMedicalWarning(it) ? '<span class="badge overdue" style="margin-left:6px;" title="' + escapeHTML([...(it.medical_flags || []), it.medical_alert || ''].filter(Boolean).join(' • ')) + '">⚕️ Medikal</span>' : ''}
              <div class="muted small">${escapeHTML(it.customer_phone || '')}</div>
            </td>
            <td>
              <strong>${escapeHTML(svcTitle)}</strong>
              <span class="badge neutral" style="margin-left:6px;">${it.next_session_no}. Seans / ${it.total_sessions}</span>
              ${zonesTxt ? `<div class="muted small">${escapeHTML(zonesTxt)}</div>` : ''}
              <div class="muted small">${it.remaining_sessions} seans kaldı</div>
            </td>
            <td>${staffHTML}</td>
            <td style="text-align:right;">
              <div class="pill-row" style="justify-content:flex-end;">
                <button type="button" class="btn xs accent" data-action="open-use-session" data-id="${escapeHTML(it.package_id)}">+ Seans İşle</button>
                <button type="button" class="btn xs ghost" data-action="open-next-staff" data-id="${escapeHTML(it.package_id)}">Planla / Uzman</button>
                ${it.customer_phone ? `<button type="button" class="btn xs wa-btn" data-action="wa-session" data-id="${escapeHTML(it.package_id)}" title="WhatsApp ile seans hatırlatması gönder">WhatsApp</button>` : ''}
                <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(it.customer_id)}">Detay</button>
              </div>
            </td>
          </tr>`;
      }).join('')
    : `<tr><td colspan="5" class="muted" style="text-align:center;padding:32px;">${state.upcomingSessionsFilter === 'today' ? 'Bugün veya geçmiş tarihli planlanmış seans bulunmuyor.' : 'Bu filtrede girilecek seans kaydı bulunamadı.'}</td></tr>`;
  renderPager('#upcoming-sessions-pager', 'upcoming-sessions', page.total, page.offset, state.pageSize);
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
                ${canPay && inst.customer_phone ? `<button type="button" class="btn xs wa-btn" data-action="wa-installment" data-phone="${escapeHTML(inst.customer_phone)}" data-name="${escapeHTML(inst.customer_name || '')}" data-due="${escapeHTML(inst.due_date || '')}" data-amount="${inst.remaining}" data-overdue="${inst.is_overdue ? '1' : '0'}" title="WhatsApp ile taksit hatırlatması gönder">WhatsApp</button>` : ''}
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
            <td>${renderCustomerIdentityCellHTML(c, isSpecialistRole())}</td>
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

  const staffListEl = $('#staff-list');
  if (staffListEl) {
    staffListEl.innerHTML = state.staff.length
      ? state.staff.map((st) => `
          <span class="zone-chip">
            ${escapeHTML(st.name)}
            <button type="button" class="btn xs ghost" style="padding:1px 6px;border:0;" data-action="delete-staff" data-id="${escapeHTML(st.id)}" title="Sil">×</button>
          </span>`).join('')
      : '<span class="muted small">Henüz personel eklenmemiş. Seanslara giren estetisyen/uzmanları buradan ekleyebilirsiniz.</span>';
  }

  const prodListEl = $('#products-list');
  if (prodListEl) {
    prodListEl.innerHTML = state.products.length
      ? state.products.map((p) => {
          let stockBadge = '<span class="badge neutral">Stok Takibi Kapalı</span>';
          if (p.track_stock) {
            if (Number(p.stock_qty || 0) <= 0) {
              stockBadge = '<span class="badge overdue">Tükendi (0)</span>';
            } else if (p.is_low_stock || Number(p.stock_qty || 0) <= Number(p.low_stock_threshold ?? 3)) {
              stockBadge = `<span class="badge pending">Kritik Stok: ${p.stock_qty} (Eşik: ${p.low_stock_threshold})</span>`;
            } else {
              stockBadge = `<span class="badge confirmed">Stok: ${p.stock_qty} adet</span>`;
            }
          }
          return `
            <div class="inst-row">
              <div class="row-check-wrap">
                <input type="checkbox" class="bulk-cb" data-bulk-item="products" value="${escapeHTML(p.id)}" />
                <div>
                  <strong>${escapeHTML(p.name)}</strong>
                  <span style="margin-left:6px;">${stockBadge}</span>
                </div>
              </div>
              <div class="pill-row">
                <button type="button" class="btn xs ghost" data-action="adjust-product-stock" data-id="${escapeHTML(p.id)}" data-delta="-1" title="Stoğu 1 azalt">−1</button>
                <button type="button" class="btn xs ghost" data-action="adjust-product-stock" data-id="${escapeHTML(p.id)}" data-delta="1" title="Stoğu 1 artır">+1</button>
                <button type="button" class="btn xs ghost" data-action="set-product-stock" data-id="${escapeHTML(p.id)}" title="Stok adedi ve kritik eşik belirle">Stok Ayarla</button>
                <button type="button" class="btn xs danger-outline" data-action="delete-product" data-id="${escapeHTML(p.id)}">Sil</button>
              </div>
            </div>`;
        }).join('')
      : '<div class="muted small">Henüz kayıtlı ürün yok. İsterseniz buradan ekleyebilir veya müşteri ekranından "+ Ürün Sat" ile doğrudan yazabilirsiniz.</div>';
    syncBulkGroupUI('products');
  }

  // Update subtle low-stock alert pill on Customers tab bar
  const lowPill = $('#low-stock-nav-pill');
  if (lowPill) {
    const lowCount = (state.products || []).filter((p) => p.track_stock && (p.is_low_stock || Number(p.stock_qty || 0) <= Number(p.low_stock_threshold ?? 3))).length;
    if (lowCount > 0 && !isSpecialistRole()) {
      lowPill.innerHTML = `<button type="button" class="btn xs danger-outline" data-customers-subtab="retention">⚠️ ${lowCount} Kritik Stok</button>`;
      lowPill.classList.remove('hidden');
    } else {
      lowPill.innerHTML = '';
      lowPill.classList.add('hidden');
    }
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
    products: 'ürünü',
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
      } else if (group === 'products') {
        await api(`/api/v1/products/${raw}`, { method: 'DELETE' });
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
