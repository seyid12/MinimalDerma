// MinimalDerma — Clinical Safety (Medical Alerts, Laser Dose, 21-Day Guard),
// Customer Retention (45+ Days Dormant & Birthdays), Product Stock UI & Excel (.csv) Exports.

const MEDICAL_FLAG_OPTIONS = [
  'Alerji',
  'Gebelik / Emzirme',
  'Roaccutane / İzotretinoin',
  'Kan Sulandırıcı',
  'Kalp Pili / Metal İmplant',
  'Güneş Yanığı / Bronzluk',
  'Diyabet / Cilt Hastalığı',
];

function renderMedicalFlagCheckboxes(containerSel, selectedFlags = []) {
  const box = $(containerSel);
  if (!box) return;
  const selSet = new Set((Array.isArray(selectedFlags) ? selectedFlags : []).map((x) => String(x).toLocaleLowerCase('tr-TR')));
  box.innerHTML = MEDICAL_FLAG_OPTIONS.map((flag) => {
    const checked = selSet.has(flag.toLocaleLowerCase('tr-TR')) ? 'checked' : '';
    return `
      <label class="zone-chip med-flag-chip">
        <input type="checkbox" data-med-flag value="${escapeHTML(flag)}" ${checked} />
        <span>${escapeHTML(flag)}</span>
      </label>`;
  }).join('');
}

function readMedicalFlagCheckboxes(containerSel) {
  const box = $(containerSel);
  if (!box) return [];
  return Array.from(box.querySelectorAll('[data-med-flag]:checked')).map((cb) => cb.value);
}

function hasMedicalWarning(obj) {
  if (!obj) return false;
  const flags = Array.isArray(obj.medical_flags) ? obj.medical_flags : [];
  return flags.length > 0 || Boolean(String(obj.medical_alert || '').trim());
}

function buildMedicalAlertBannerHTML(obj) {
  if (!hasMedicalWarning(obj)) return '';
  const flags = Array.isArray(obj.medical_flags) ? obj.medical_flags : [];
  const note = String(obj.medical_alert || '').trim();
  const pills = flags.map((f) => `<span class="med-flag-pill">${escapeHTML(f)}</span>`).join('');
  return `
    <div style="display:flex;flex-direction:column;gap:5px;">
      <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
        <strong>⚕️ MEDİKAL UYARI:</strong>
        ${pills}
      </div>
      ${note ? `<div class="small" style="font-weight:500;">${escapeHTML(note)}</div>` : ''}
    </div>`;
}

function formatLaserParamsBadgeHTML(sess) {
  if (!sess) return '';
  const parts = [];
  if (sess.device_name) parts.push(sess.device_name);
  if (sess.energy_joule) parts.push(String(sess.energy_joule).toLowerCase().includes('j') ? sess.energy_joule : `${sess.energy_joule} J`);
  if (sess.pulse_ms) parts.push(String(sess.pulse_ms).toLowerCase().includes('ms') ? sess.pulse_ms : `${sess.pulse_ms} ms`);
  if (sess.spot_mm) parts.push(String(sess.spot_mm).toLowerCase().includes('mm') ? sess.spot_mm : `${sess.spot_mm} mm`);
  const react = String(sess.skin_reaction || '').trim();
  if (!parts.length && !react) return '';
  return `<div class="laser-meta-row">
    ${parts.length ? `<span class="badge laser-dose-badge">⚡ ${escapeHTML(parts.join(' • '))}</span>` : ''}
    ${react ? `<span class="badge neutral">Reaksiyon: ${escapeHTML(react)}</span>` : ''}
  </div>`;
}

function daysElapsedSinceTimestamp(isoTs) {
  if (!isoTs) return null;
  const d = new Date(isoTs);
  if (Number.isNaN(d.getTime())) return null;
  const diffMs = Date.now() - d.getTime();
  return Math.max(0, Math.floor(diffMs / (1000 * 60 * 60 * 24)));
}

function renderUseSessionClinicalWarnings(pkg) {
  const medBanner = $('#use-session-medical-banner');
  const earlyBanner = $('#use-session-early-banner');
  const prevHint = $('#use-session-prev-dose-hint');

  // Resolve customer medical info from either the package/upcoming DTO or selectedCustomer/customers cache.
  const cust = (state.selectedCustomer && state.selectedCustomer.id === pkg.customer_id ? state.selectedCustomer : null)
    || (state.customers || []).find((c) => c.id === pkg.customer_id)
    || pkg;

  if (medBanner) {
    if (hasMedicalWarning(cust)) {
      medBanner.innerHTML = buildMedicalAlertBannerHTML(cust);
      medBanner.classList.remove('hidden');
    } else {
      medBanner.innerHTML = '';
      medBanner.classList.add('hidden');
    }
  }

  // 21-day minimum interval safety check
  if (earlyBanner) {
    const days = daysElapsedSinceTimestamp(pkg.last_session_at);
    if (days !== null && days < 21) {
      const lastDateLabel = new Date(pkg.last_session_at).toLocaleDateString('tr-TR');
      earlyBanner.innerHTML = `<strong>⚠️ Erken Seans Uyarısı:</strong> Bu paketin son seansı <strong>${days} gün önce</strong> (${escapeHTML(lastDateLabel)}) yapılmış. Lazer/klinik işlemlerde önerilen minimum aralık genellikle <strong>21 gündür</strong>; devam etmeden önce cilt durumunu kontrol edin.`;
      earlyBanner.classList.remove('hidden');
    } else {
      earlyBanner.innerHTML = '';
      earlyBanner.classList.add('hidden');
    }
  }

  // Previous dose reference
  if (prevHint) {
    const pParts = [];
    if (pkg.last_device_name) pParts.push(pkg.last_device_name);
    if (pkg.last_energy_joule) pParts.push(String(pkg.last_energy_joule).toLowerCase().includes('j') ? pkg.last_energy_joule : `${pkg.last_energy_joule} J`);
    if (pkg.last_pulse_ms) pParts.push(String(pkg.last_pulse_ms).toLowerCase().includes('ms') ? pkg.last_pulse_ms : `${pkg.last_pulse_ms} ms`);
    if (pkg.last_spot_mm) pParts.push(String(pkg.last_spot_mm).toLowerCase().includes('mm') ? pkg.last_spot_mm : `${pkg.last_spot_mm} mm`);
    if (pParts.length) {
      const lastDateLabel = pkg.last_session_at ? ` (${new Date(pkg.last_session_at).toLocaleDateString('tr-TR')})` : '';
      prevHint.textContent = `Önceki seans dozu${lastDateLabel}: ${pParts.join(' • ')}`;
      prevHint.classList.remove('hidden');
    } else {
      prevHint.textContent = '';
      prevHint.classList.add('hidden');
    }
  }

  // Reset fields & softly prefill device name from previous session for speed
  if ($('#use-session-device')) $('#use-session-device').value = pkg.last_device_name || '';
  if ($('#use-session-joule')) $('#use-session-joule').value = '';
  if ($('#use-session-pulse')) $('#use-session-pulse').value = '';
  if ($('#use-session-spot')) $('#use-session-spot').value = '';
  if ($('#use-session-reaction')) $('#use-session-reaction').value = '';
}

/* ==================== RETENTION (45+ DAYS DORMANT) & BIRTHDAYS ==================== */

function setCustomersSubTab(tab) {
  const isSpec = isSpecialistRole();
  let next = tab === 'retention' && !isSpec ? 'retention' : 'list';
  state.customersSubTab = next;
  document.querySelectorAll('[data-customers-subtab]').forEach((b) => {
    b.classList.toggle('active-filter', b.dataset.customersSubtab === next);
  });
  $('#customers-list-wrap')?.classList.toggle('hidden', next !== 'list');
  $('#customers-retention-wrap')?.classList.toggle('hidden', next !== 'retention');
  if (next === 'retention') {
    loadRetentionData();
  }
}

async function loadRetentionData() {
  if (!state.user || isSpecialistRole()) return;
  const days = Number(state.retentionDays || 45);
  const bDays = Number(state.retentionBirthdayDays || 14);
  try {
    const res = await api(`/api/v1/customers/retention?days=${days}&birthday_days=${bDays}`);
    state.retentionData = res || { dormant: [], birthdays: [], low_stock_products: [] };
    renderRetentionView();
  } catch (err) {
    showToast(err.message, 'error');
  }
}

function renderRetentionView() {
  const data = state.retentionData || { dormant: [], birthdays: [], low_stock_products: [] };
  const dormant = Array.isArray(data.dormant) ? data.dormant : [];
  const birthdays = Array.isArray(data.birthdays) ? data.birthdays : [];
  const lowStock = Array.isArray(data.low_stock_products) ? data.low_stock_products : [];

  const totalAlerts = dormant.length + birthdays.length;
  const tabBtn = $('#cust-tab-retention');
  if (tabBtn) {
    tabBtn.textContent = totalAlerts > 0
      ? `Geri Kazanım & Doğum Günü (${totalAlerts})`
      : 'Geri Kazanım & Doğum Günü';
  }

  const dormCountEl = $('#retention-dormant-count');
  if (dormCountEl) dormCountEl.textContent = `${dormant.length} müşteri`;
  const bdayCountEl = $('#retention-birthday-count');
  if (bdayCountEl) bdayCountEl.textContent = `${birthdays.length} müşteri`;

  const dormBody = $('#retention-dormant-body');
  if (dormBody) {
    dormBody.innerHTML = dormant.length
      ? dormant.map((d) => {
          const lastLabel = d.last_session_at
            ? `Son seans: ${new Date(d.last_session_at).toLocaleDateString('tr-TR')}`
            : `Paket alımı: ${new Date(d.last_activity_at).toLocaleDateString('tr-TR')} (henüz seans yok)`;
          return `
            <tr>
              <td>
                <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(d.customer_id)}">${escapeHTML(d.full_name)}</a>
                ${d.is_blacklisted ? '<span class="badge overdue" style="margin-left:6px;">Kara Liste</span>' : ''}
                <div class="muted small">${escapeHTML(d.phone)}${d.preferred_staff_name ? ` • Uzman: ${escapeHTML(d.preferred_staff_name)}` : ''}</div>
              </td>
              <td>
                <div class="small" style="font-weight:600;">${escapeHTML(d.services_summary)}</div>
                <div class="muted small">${d.remaining_sessions} kalan seans (${d.active_packages_count} paket)</div>
              </td>
              <td>
                <span class="badge overdue">${d.days_since_last} gündür gelmedi</span>
                <div class="muted small" style="margin-top:2px;">${escapeHTML(lastLabel)}</div>
              </td>
              <td style="text-align:right;">
                <div class="pill-row" style="justify-content:flex-end;">
                  ${d.phone ? `<button type="button" class="btn xs wa-btn" data-action="wa-dormant" data-id="${escapeHTML(d.customer_id)}">WhatsApp</button>` : ''}
                  <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(d.customer_id)}">Detay</button>
                </div>
              </td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="4" class="muted" style="text-align:center;padding:24px;">Son ${Number(state.retentionDays || 45)}+ gündür seansı aksayan aktif müşteri bulunmuyor.</td></tr>`;
  }

  const bdayBody = $('#retention-birthday-body');
  if (bdayBody) {
    bdayBody.innerHTML = birthdays.length
      ? birthdays.map((b) => {
          const whenBadge = b.days_until === 0
            ? '<span class="badge confirmed">🎂 BUGÜN!</span>'
            : (b.days_until === 1
              ? '<span class="badge pending">Yarın</span>'
              : `<span class="badge neutral">${b.days_until} gün sonra</span>`);
          const bDateTR = formatDateTR(b.birth_date);
          return `
            <tr>
              <td>
                <a href="#" style="color:var(--text);font-weight:600;text-decoration:none;" data-action="open-customer" data-id="${escapeHTML(b.customer_id)}">${escapeHTML(b.full_name)}</a>
                <div class="muted small">${escapeHTML(b.phone)}</div>
              </td>
              <td>
                ${whenBadge}
                <div class="muted small" style="margin-top:2px;">${escapeHTML(bDateTR)}${b.turning_age ? ` • ${b.turning_age} yaş` : ''}</div>
              </td>
              <td>
                ${b.remaining_sessions > 0 ? `<span class="badge confirmed">${b.remaining_sessions} kalan seans</span>` : '<span class="muted small">Aktif paket yok</span>'}
              </td>
              <td style="text-align:right;">
                <div class="pill-row" style="justify-content:flex-end;">
                  ${b.phone ? `<button type="button" class="btn xs wa-btn" data-action="wa-birthday" data-id="${escapeHTML(b.customer_id)}">WhatsApp Kutla</button>` : ''}
                  <button type="button" class="btn xs ghost" data-action="open-customer" data-id="${escapeHTML(b.customer_id)}">Detay</button>
                </div>
              </td>
            </tr>`;
        }).join('')
      : '<tr><td colspan="4" class="muted" style="text-align:center;padding:24px;">Önümüzdeki 14 gün içinde kayıtlı doğum günü bulunan müşteri yok.</td></tr>';
  }

  const lowStockCard = $('#retention-low-stock-card');
  const lowStockList = $('#retention-low-stock-list');
  if (lowStockCard && lowStockList) {
    lowStockCard.classList.toggle('hidden', lowStock.length === 0);
    lowStockList.innerHTML = lowStock.map((p) => {
      const badge = p.stock_qty <= 0
        ? '<span class="badge overdue">Tükendi (0)</span>'
        : `<span class="badge pending">Kritik: ${p.stock_qty} adet (Eşik: ${p.low_stock_threshold})</span>`;
      return `
        <div class="inst-row">
          <div>
            <strong>${escapeHTML(p.name)}</strong>
            ${Number(p.default_price || 0) > 0 ? `<span class="muted small" style="margin-left:6px;">${escapeHTML(formatMoney(p.default_price))}</span>` : ''}
          </div>
          <div class="pill-row">
            ${badge}
            <button type="button" class="btn xs primary" data-action="adjust-product-stock" data-id="${escapeHTML(p.id)}" data-delta="5">+5 Stok Ekle</button>
          </div>
        </div>`;
    }).join('');
  }
}

function sendWhatsAppDormantReminder(customerId) {
  const list = (state.retentionData && state.retentionData.dormant) || [];
  const d = list.find((x) => x.customer_id === customerId);
  if (!d || !d.phone) return;
  const salonName = (state.salonProfile && (state.salonProfile.display_name || state.salonProfile.salon_name)) || 'MinimalDerma';
  const msg = `Merhaba ${d.full_name} Hanım/Bey, ${salonName} olarak sizi özledik. ${d.services_summary} paketinizde ${d.remaining_sessions} seans hakkınız bulunmaktadır. Uygun olduğunuz bir gün için yeni seansınızı planlayalım mı?`;
  openWhatsAppURL(d.phone, msg);
}

function sendWhatsAppBirthdayGreeting(customerId) {
  const list = (state.retentionData && state.retentionData.birthdays) || [];
  const b = list.find((x) => x.customer_id === customerId);
  if (!b || !b.phone) return;
  const salonName = (state.salonProfile && (state.salonProfile.display_name || state.salonProfile.salon_name)) || 'MinimalDerma';
  const msg = `Merhaba ${b.full_name} Hanım/Bey, ${salonName} ailesi olarak yeni yaşınızı en içten dileklerimizle kutlarız! 🎂 Sağlıklı, mutlu ve ışıl ışıl bir yıl dileriz.`;
  openWhatsAppURL(b.phone, msg);
}

/* ==================== EXCEL (.CSV UTF-8 BOM) EXPORTS ==================== */

function csvEscapeCell(val) {
  const s = String(val ?? '').replace(/\r?\n/g, ' ').trim();
  if (/[;"\n]/.test(s)) {
    return `"${s.replace(/"/g, '""')}"`;
  }
  return s;
}

function downloadCSV(filename, headers, rows) {
  const lines = [
    headers.map(csvEscapeCell).join(';'),
    ...rows.map((r) => r.map(csvEscapeCell).join(';')),
  ];
  const bom = '\uFEFF';
  const blob = new Blob([bom + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function exportCashRegisterCSV() {
  const rows = typeof getFilteredCashTransactions === 'function' ? getFilteredCashTransactions() : [];
  if (!rows.length) {
    showToast('Seçilen tarih aralığında dışa aktarılacak kasa hareketi bulunmuyor.', 'error');
    return;
  }
  const from = state.cashFrom || todayISO();
  const to = state.cashTo || from;
  const headers = ['Tarih', 'Müşteri', 'Açıklama / Not', 'Tür', 'Ödeme Yöntemi', 'Tutar (TL)'];
  const body = rows.map((tx) => {
    const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'short', timeStyle: 'short' });
    const isRef = tx.tx_type === 'refund';
    const methods = (tx.splits || []).map((s) => `${METHOD_LABELS[s.method] || s.method} (${Number(s.amount || 0).toFixed(2)})`).join(' + ');
    const signedAmt = (isRef ? -1 : 1) * Number(tx.total_amount || 0);
    return [
      dt,
      tx.customer_name || '',
      tx.note || tx.receivable_description || '',
      isRef ? 'İade' : 'Tahsilat',
      methods,
      signedAmt.toFixed(2).replace('.', ','),
    ];
  });
  downloadCSV(`minimalderma-kasa-${from}_${to}.csv`, headers, body);
  showToast(`${rows.length} kasa hareketi Excel (.csv) olarak indirildi.`);
}

async function exportInstallmentsCSV() {
  try {
    const filter = state.installmentFilter || 'overdue';
    const res = await api(`/api/v1/finance/installments?filter=${encodeURIComponent(filter)}&limit=1000&offset=0`);
    const list = (res && res.items) || [];
    if (!list.length) {
      showToast('Bu filtrede dışa aktarılacak taksit bulunmuyor.', 'error');
      return;
    }
    const headers = ['Müşteri', 'Telefon', 'Paket / Açıklama', 'Taksit No', 'Vade Tarihi', 'Taksit Tutarı (TL)', 'Ödenen (TL)', 'Kalan (TL)', 'Durum'];
    const body = list.map((it) => {
      const statusLbl = it.status === 'paid'
        ? 'Ödendi'
        : (it.is_overdue ? `Gecikmiş (${it.overdue_days} gün)` : (it.is_due_today ? 'Bugün Vadeli' : 'Bekliyor'));
      return [
        it.customer_name || '',
        it.customer_phone || '',
        it.description || '',
        `#${it.installment_no || 1}`,
        it.due_date ? formatDateTR(it.due_date) : '',
        Number(it.amount || 0).toFixed(2).replace('.', ','),
        Number(it.paid_amount || 0).toFixed(2).replace('.', ','),
        Number(it.remaining || 0).toFixed(2).replace('.', ','),
        statusLbl,
      ];
    });
    downloadCSV(`minimalderma-taksitler-${filter}-${todayISO()}.csv`, headers, body);
    showToast(`${list.length} taksit kaydı Excel (.csv) olarak indirildi.`);
  } catch (err) {
    showToast(err.message, 'error');
  }
}

async function exportCustomersCSV() {
  try {
    const params = new URLSearchParams({
      filter: state.onlyOverdueCustomers ? 'overdue' : 'active',
      sort: state.customerSort || 'priority',
      limit: '2000',
      offset: '0',
    });
    if (state.searchQuery.trim()) params.set('q', state.searchQuery.trim());
    const res = await api(`/api/v1/customers?${params.toString()}`);
    const list = (res && res.items) || [];
    if (!list.length) {
      showToast('Dışa aktarılacak müşteri bulunmuyor.', 'error');
      return;
    }
    const headers = ['Ad Soyad', 'T.C. Kimlik No', 'Telefon', 'Özel Personel', 'Kalan Seans', 'Toplam Seans', 'Kalan Borç (TL)', 'Geciken Tutar (TL)', 'Kara Liste', 'Medikal Uyarı'];
    const body = list.map((c) => {
      const med = [...(Array.isArray(c.medical_flags) ? c.medical_flags : []), String(c.medical_alert || '').trim()].filter(Boolean).join(' • ');
      return [
        c.full_name || '',
        c.tc_kimlik_no || '',
        c.phone || '',
        c.preferred_staff_name || '',
        String(Number(c.remaining_sessions || 0)),
        String(Number(c.total_sessions || 0)),
        Number(c.remaining_balance || 0).toFixed(2).replace('.', ','),
        Number(c.overdue_amount || 0).toFixed(2).replace('.', ','),
        c.is_blacklisted ? (c.blacklist_reason || 'Evet') : '',
        med,
      ];
    });
    downloadCSV(`minimalderma-musteriler-${todayISO()}.csv`, headers, body);
    showToast(`${list.length} müşteri Excel (.csv) olarak indirildi.`);
  } catch (err) {
    showToast(err.message, 'error');
  }
}

function initClinicalAndRetentionEvents() {
  $('#retention-days-select')?.addEventListener('change', (e) => {
    state.retentionDays = Number(e.target.value || 45);
    loadRetentionData();
  });

  $('#retention-bday-select')?.addEventListener('change', (e) => {
    state.retentionBirthdayDays = Number(e.target.value || 14);
    loadRetentionData();
  });

  $('#cash-export-csv-btn')?.addEventListener('click', exportCashRegisterCSV);
  $('#inst-export-csv-btn')?.addEventListener('click', exportInstallmentsCSV);
  $('#cust-export-csv-btn')?.addEventListener('click', exportCustomersCSV);
}
