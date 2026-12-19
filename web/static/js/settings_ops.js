// MinimalDerma — Owner Settings & Compliance UI:
// 1) Salon Users & Roles (/api/v1/users, /revoke, /activate) + Role-Aware UI
// 2) Official Meta WhatsApp Cloud API Config (/api/v1/settings/whatsapp)
// 3) Customer Blacklist (/api/v1/customers/{id}/blacklist) & KVKK Anonymize (/anonymize)

const USER_ROLE_LABELS = {
  salon_owner: 'Salon Sahibi',
  reception: 'Resepsiyon',
  specialist: 'Uzman',
};

function applyRoleBasedUI() {
  const role = (state.user && state.user.role) || 'salon_owner';
  const isOwner = role === 'salon_owner';
  const isSpecialist = role === 'specialist';

  // Top nav tabs: specialist focuses on Customers & Sessions only (no finance/cash/catalog writes).
  document.querySelector('[data-section="installments"]')?.classList.toggle('hidden', isSpecialist);
  document.querySelector('[data-section="cash-register"]')?.classList.toggle('hidden', isSpecialist);
  document.querySelector('[data-section="archive"]')?.classList.toggle('hidden', isSpecialist);
  document.querySelector('[data-section="services"]')?.classList.toggle('hidden', isSpecialist);

  // Owner-only tabs inside Services & Cash Register
  $('#services-tab-owner')?.classList.toggle('hidden', !isOwner);
  $('#cash-tab-audit')?.classList.toggle('hidden', !isOwner);
  if (!isOwner && state.servicesSubTab === 'owner') {
    setServicesSubTab('catalog');
  }

  // Customers list: hide finance KPI, overdue filter, bulk select, retention, CSV & create button for specialist
  $('#open-new-cust-btn')?.classList.toggle('hidden', isSpecialist);
  $('#cust-export-csv-btn')?.classList.toggle('hidden', isSpecialist);
  $('#cust-tab-retention')?.classList.toggle('hidden', isSpecialist);
  $('#low-stock-nav-pill')?.classList.toggle('hidden', isSpecialist || !$('#low-stock-nav-pill')?.textContent?.trim());
  $('#kpi-overdue-card')?.classList.toggle('hidden', isSpecialist);
  $('#filter-overdue-btn')?.classList.toggle('hidden', isSpecialist);
  document.querySelector('#sec-customers th.bulk-cb-cell')?.classList.toggle('hidden', isSpecialist);
  if (isSpecialist && state.customersSubTab === 'retention' && typeof setCustomersSubTab === 'function') {
    setCustomersSubTab('list');
  }

  // Customer detail: hide finance cards, tabs, destructive menu & write buttons for specialist
  $('#detail-header-sale-btn')?.classList.toggle('hidden', isSpecialist);
  $('#detail-header-product-btn')?.classList.toggle('hidden', isSpecialist);
  $('#detail-more-menu')?.classList.toggle('hidden', isSpecialist);
  $('#detail-edit-btn')?.classList.toggle('hidden', isSpecialist);
  $('#detail-print-btn')?.classList.toggle('hidden', isSpecialist);
  $('#detail-delete-btn')?.classList.toggle('hidden', isSpecialist);
  $('#detail-blacklist-btn')?.classList.toggle('hidden', isSpecialist);
  $('#detail-blacklist-remove-inline')?.classList.toggle('hidden', isSpecialist);
  $('#detail-anonymize-btn')?.classList.toggle('hidden', !isOwner);
  $('#detail-kpi-debt-card')?.classList.toggle('hidden', isSpecialist);
  $('#detail-kpi-overdue-card')?.classList.toggle('hidden', isSpecialist);
  $('#detail-tab-finance')?.classList.toggle('hidden', isSpecialist);
  $('#detail-tab-archive')?.classList.toggle('hidden', isSpecialist || !state.detailHasArchive);
  $('#open-sale-modal-btn')?.classList.toggle('hidden', isSpecialist);
  $('#open-product-sale-btn')?.classList.toggle('hidden', isSpecialist);
  $('#open-form-picker-btn')?.classList.toggle('hidden', isSpecialist);
  document.querySelectorAll('#sec-customer-detail [data-bulk-all]').forEach((cb) => {
    cb.classList.toggle('hidden', isSpecialist);
  });
  if (isSpecialist && (state.detailTab === 'finance' || state.detailTab === 'archive')) {
    setCustomerDetailTab('packages');
  }
}

function setServicesSubTab(tab) {
  const isOwner = state.user && state.user.role === 'salon_owner';
  const valid = ['catalog', 'staff', 'profile', 'owner'];
  let next = valid.includes(tab) ? tab : 'catalog';
  if (next === 'owner' && !isOwner) next = 'catalog';
  state.servicesSubTab = next;

  document.querySelectorAll('[data-services-subtab]').forEach((b) => {
    b.classList.toggle('active-filter', b.dataset.servicesSubtab === next);
  });
  $('#services-pane-catalog')?.classList.toggle('hidden', next !== 'catalog');
  $('#services-pane-staff')?.classList.toggle('hidden', next !== 'staff');
  $('#services-pane-profile')?.classList.toggle('hidden', next !== 'profile');
  $('#services-pane-owner')?.classList.toggle('hidden', next !== 'owner');
}

function setCustomerDetailTab(tab) {
  const isSpecialist = isSpecialistRole();
  const valid = ['packages', 'finance', 'forms', 'archive', 'all'];
  let next = valid.includes(tab) ? tab : 'packages';
  if (isSpecialist && (next === 'finance' || next === 'archive')) next = 'packages';
  if (next === 'archive' && !state.detailHasArchive) next = 'packages';
  state.detailTab = next;

  document.querySelectorAll('[data-detail-tab]').forEach((b) => {
    b.classList.toggle('active-filter', b.dataset.detailTab === next);
  });

  const showAll = next === 'all';
  const panePkg = $('#detail-pane-packages');
  const paneFin = $('#detail-pane-finance');
  const paneFrm = $('#detail-pane-forms');
  const paneArc = $('#detail-archive-card');

  if (panePkg) panePkg.classList.toggle('hidden', !(showAll || next === 'packages'));
  if (paneFin) {
    const showFin = !isSpecialist && (showAll || next === 'finance');
    paneFin.classList.toggle('hidden', !showFin);
    paneFin.style.marginTop = showAll ? '18px' : '0';
  }
  if (paneFrm) {
    const showFrm = showAll || next === 'forms';
    paneFrm.classList.toggle('hidden', !showFrm);
    paneFrm.style.marginTop = showAll ? '18px' : '0';
  }
  if (paneArc) {
    const showArc = !isSpecialist && state.detailHasArchive && (showAll || next === 'archive');
    paneArc.classList.toggle('hidden', !showArc);
    paneArc.style.marginTop = showAll ? '18px' : '0';
  }
}

async function loadOwnerSettingsData() {
  if (!state.user || state.user.role !== 'salon_owner') return;
  const [usersRes, waRes] = await Promise.all([
    api('/api/v1/users').catch(() => ({ items: [] })),
    fetch('/api/v1/settings/whatsapp', {
      credentials: 'same-origin',
      headers: { 'X-Requested-With': 'fetch' },
    })
      .then((r) => (r.ok ? r.json() : null))
      .catch(() => null),
  ]);
  state.salonUsers = (usersRes && usersRes.items) || [];
  state.whatsappConfig = waRes;
  renderSalonUsersCard();
  renderWhatsAppConfigCard();
}

function renderSalonUsersCard() {
  const tbody = $('#salon-users-body');
  if (!tbody) return;
  const list = Array.isArray(state.salonUsers) ? state.salonUsers : [];
  const meId = state.user && state.user.id;
  tbody.innerHTML = list.length
    ? list.map((u) => {
        const isMe = u.id === meId;
        const roleLbl = USER_ROLE_LABELS[u.role] || u.role;
        const statusBadge = u.is_active
          ? '<span class="badge confirmed">Aktif</span>'
          : '<span class="badge cancelled">Pasif</span>';
        const actions = u.is_active
          ? `
            <button type="button" class="btn xs ghost" data-action="revoke-salon-user" data-id="${escapeHTML(u.id)}" data-deactivate="0" title="Tüm cihazlardaki aktif oturumlarını anında sonlandır">Oturumu Kapat</button>
            ${!isMe ? `<button type="button" class="btn xs danger-outline" data-action="revoke-salon-user" data-id="${escapeHTML(u.id)}" data-deactivate="1">Pasife Al</button>` : ''}`
          : `<button type="button" class="btn xs primary" data-action="activate-salon-user" data-id="${escapeHTML(u.id)}">Aktifleştir</button>`;
        return `
          <tr>
            <td>
              <strong>${escapeHTML(u.full_name)}</strong>${isMe ? ' <span class="badge neutral">Siz</span>' : ''}
              <div class="muted small">${escapeHTML(u.email)}</div>
            </td>
            <td><span class="badge neutral">${escapeHTML(roleLbl)}</span></td>
            <td>${statusBadge}</td>
            <td style="text-align:right;">
              <div class="pill-row" style="justify-content:flex-end;">${actions}</div>
            </td>
          </tr>`;
      }).join('')
    : '<tr><td colspan="4" class="muted small" style="text-align:center;padding:18px;">Kayıtlı kullanıcı bulunamadı.</td></tr>';
}

function renderWhatsAppConfigCard() {
  const badge = $('#wa-config-status-badge');
  const cfg = state.whatsappConfig;
  if (badge) {
    if (cfg && cfg.is_verified) {
      badge.className = 'badge confirmed';
      badge.textContent = 'Bağlı & Doğrulandı';
    } else if (cfg && cfg.phone_number_id) {
      badge.className = 'badge pending';
      badge.textContent = 'Kayıtlı (Doğrulanmadı)';
    } else {
      badge.className = 'badge neutral';
      badge.textContent = 'Bağlı Değil';
    }
  }
  const wabaEl = $('#wa-waba-id');
  const phoneEl = $('#wa-phone-id');
  const verEl = $('#wa-is-verified');
  const tokEl = $('#wa-access-token');
  if (wabaEl) wabaEl.value = (cfg && cfg.waba_id) || '';
  if (phoneEl) phoneEl.value = (cfg && cfg.phone_number_id) || '';
  if (verEl) verEl.checked = Boolean(cfg && cfg.is_verified);
  if (tokEl) tokEl.value = '';
  const updEl = $('#wa-config-updated');
  if (updEl) {
    updEl.textContent = cfg && cfg.updated_at
      ? `Son güncelleme: ${new Date(cfg.updated_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' })} • Mevcut token AES-256-GCM ile şifreli saklanıyor (değiştirmek için yeni token girip kaydedin).`
      : 'Meta WhatsApp Business Cloud API bilgilerinizi girdiğinizde erişim anahtarınız AES-256-GCM ile şifrelenerek saklanır.';
  }
}

function openBlacklistModal() {
  const c = state.selectedCustomer;
  if (!c) return;
  const isBl = Boolean(c.is_blacklisted);
  $('#bl-modal-title').textContent = isBl ? 'Kara Liste Durumunu Güncelle' : 'Müşteriyi Kara Listeye Al';
  $('#bl-cust-info').textContent = `${c.full_name} (${c.phone})${Number(c.no_show_count || 0) > 0 ? ` • Gelmeme (No-Show) Sayısı: ${c.no_show_count}` : ''}`;
  $('#bl-is-blacklisted').checked = !isBl ? true : true;
  $('#bl-reason').value = c.blacklist_reason || '';
  $('#bl-reset-noshow').checked = false;
  $('#bl-remove-btn')?.classList.toggle('hidden', !isBl);
  $('#blacklist-modal').classList.remove('hidden');
}

function openAnonymizeModal() {
  const c = state.selectedCustomer;
  if (!c) return;
  $('#anon-cust-info').textContent = `${c.full_name} (${c.phone})`;
  $('#anon-confirm-input').value = '';
  $('#anonymize-modal').classList.remove('hidden');
}

function initSettingsAndComplianceEvents() {
  // 1. Salon Users Form
  $('#salon-user-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const fullName = String(fd.get('full_name') || '').trim();
    const email = String(fd.get('email') || '').trim();
    const password = String(fd.get('password') || '');
    const role = String(fd.get('role') || 'reception');
    try {
      await api('/api/v1/users', {
        method: 'POST',
        body: JSON.stringify({ full_name: fullName, email, password, role }),
      });
      e.target.reset();
      const credsBox = $('#salon-user-created-banner');
      if (credsBox) {
        const credsText = `MinimalDerma Giriş Bilgileri\nRol: ${USER_ROLE_LABELS[role] || role}\nAd Soyad: ${fullName}\nE-posta: ${email}\nŞifre: ${password}\nAdres: ${window.location.origin}`;
        credsBox.dataset.copyText = credsText;
        credsBox.innerHTML = `
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;">
            <div><strong>Kullanıcı oluşturuldu:</strong> ${escapeHTML(fullName)} (${escapeHTML(email)}) — Şifre: <code>${escapeHTML(password)}</code></div>
            <button type="button" class="btn xs primary" id="copy-salon-user-creds-btn">Giriş Bilgilerini Kopyala</button>
          </div>`;
        credsBox.classList.remove('hidden');
      }
      showToast('Salon kullanıcısı oluşturuldu.');
      await loadOwnerSettingsData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#salon-user-created-banner')?.addEventListener('click', async (e) => {
    const btn = e.target.closest('#copy-salon-user-creds-btn');
    if (!btn) return;
    const text = $('#salon-user-created-banner')?.dataset.copyText || '';
    if (!text) return;
    try {
      await navigator.clipboard.writeText(text);
      showToast('Giriş bilgileri panoya kopyalandı.');
    } catch (_) {
      showToast('Kopyalama başarısız — bilgileri elle seçebilirsiniz.', 'error');
    }
  });

  // 2. Official WhatsApp Cloud API Config Form
  $('#whatsapp-config-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const wabaId = String($('#wa-waba-id')?.value || '').trim();
    const phoneId = String($('#wa-phone-id')?.value || '').trim();
    const token = String($('#wa-access-token')?.value || '').trim();
    const isVerified = Boolean($('#wa-is-verified')?.checked);
    if (!wabaId || !phoneId || !token) {
      showToast('WABA ID, Phone Number ID ve Access Token alanları zorunludur.', 'error');
      return;
    }
    try {
      state.whatsappConfig = await api('/api/v1/settings/whatsapp', {
        method: 'PUT',
        body: JSON.stringify({
          waba_id: wabaId,
          phone_number_id: phoneId,
          access_token: token,
          is_verified: isVerified,
        }),
      });
      renderWhatsAppConfigCard();
      showToast('WhatsApp Cloud API ayarları şifrelenerek kaydedildi.');
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  // 3. Customer Blacklist & KVKK Anonymize
  $('#detail-blacklist-btn')?.addEventListener('click', openBlacklistModal);
  $('#detail-blacklist-remove-inline')?.addEventListener('click', async () => {
    if (!state.selectedCustomerId) return;
    if (!window.confirm('Bu müşteriyi kara listeden çıkarmak istediğinize emin misiniz?')) return;
    try {
      await api(`/api/v1/customers/${state.selectedCustomerId}/blacklist`, {
        method: 'PATCH',
        body: JSON.stringify({ is_blacklisted: false, reason: '', reset_no_show: false }),
      });
      showToast('Müşteri kara listeden çıkarıldı.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#blacklist-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    try {
      await api(`/api/v1/customers/${state.selectedCustomerId}/blacklist`, {
        method: 'PATCH',
        body: JSON.stringify({
          is_blacklisted: Boolean($('#bl-is-blacklisted')?.checked),
          reason: String($('#bl-reason')?.value || '').trim(),
          reset_no_show: Boolean($('#bl-reset-noshow')?.checked),
        }),
      });
      $('#blacklist-modal').classList.add('hidden');
      showToast('Kara liste durumu güncellendi.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#bl-remove-btn')?.addEventListener('click', async () => {
    if (!state.selectedCustomerId) return;
    try {
      await api(`/api/v1/customers/${state.selectedCustomerId}/blacklist`, {
        method: 'PATCH',
        body: JSON.stringify({
          is_blacklisted: false,
          reason: '',
          reset_no_show: Boolean($('#bl-reset-noshow')?.checked),
        }),
      });
      $('#blacklist-modal').classList.add('hidden');
      showToast('Müşteri kara listeden çıkarıldı.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#detail-anonymize-btn')?.addEventListener('click', openAnonymizeModal);
  $('#anonymize-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    const confirmText = String($('#anon-confirm-input')?.value || '').trim().toUpperCase();
    if (confirmText !== 'ANONIM') {
      showToast('Onay için kutuya büyük harfle ANONIM yazmalısınız.', 'error');
      return;
    }
    try {
      const res = await api(`/api/v1/customers/${state.selectedCustomerId}/anonymize`, {
        method: 'POST',
        body: '{}',
      });
      $('#anonymize-modal').classList.add('hidden');
      showToast(`Müşteri KVKK kapsamında anonimleştirildi (${res.full_name || 'Anonim'}).`);
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });
}
