(function () {
  const $ = (sel) => document.querySelector(sel);

  const ROLE_LABELS = {
    salon_owner: 'Salon Sahibi',
    reception: 'Resepsiyon',
    specialist: 'Uzman',
  };

  let allTenants = [];
  let activeUsersTenant = null;
  let lastCopiedTexts = new Map();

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

  function generateStrongPassword(len = 14) {
    const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%';
    const bytes = new Uint8Array(len);
    window.crypto.getRandomValues(bytes);
    return Array.from(bytes, (b) => alphabet[b % alphabet.length]).join('');
  }

  function showToast(msg, type = 'success') {
    const el = $('#toast');
    el.textContent = msg;
    el.className = `toast ${type}`;
    clearTimeout(showToast._timer);
    showToast._timer = setTimeout(() => el.classList.add('hidden'), 3500);
  }

  function applyTheme(theme) {
    const resolved = theme === 'dark' ? 'dark' : 'light';
    document.documentElement.setAttribute('data-theme', resolved);
    const btn = $('#admin-theme-btn');
    if (btn) btn.textContent = resolved === 'dark' ? '☀️ Açık' : '🌙 Koyu';
  }

  function initTheme() {
    let saved = 'light';
    try { saved = localStorage.getItem('minimalderma_theme') || 'light'; } catch (_) {}
    applyTheme(saved);
  }

  async function copyText(text) {
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(text);
        showToast('Giriş bilgileri panoya kopyalandı.');
        return;
      }
    } catch (_) {}
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try {
      document.execCommand('copy');
      showToast('Giriş bilgileri panoya kopyalandı.');
    } catch (_) {
      showToast('Kopyalama başarısız oldu, metni elle seçip kopyalayabilirsiniz.', 'error');
    }
    ta.remove();
  }

  function buildCredentialsShareText({ salonName, slug, email, password, heading }) {
    const panelUrl = window.location.origin;
    const lines = [
      heading || 'MinimalDerma Giriş Bilgileri',
      `Panel Adresi: ${panelUrl}`,
    ];
    if (salonName) lines.push(`Salon: ${salonName}`);
    if (slug) lines.push(`Salon Kodu: ${slug}`);
    if (email) lines.push(`E-posta: ${email}`);
    if (password) lines.push(`Şifre: ${password}`);
    return lines.join('\n');
  }

  function renderCredentialsBanner(boxEl, copyKey, info) {
    const shareText = buildCredentialsShareText(info);
    lastCopiedTexts.set(copyKey, shareText);
    boxEl.innerHTML = `
      <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:10px;flex-wrap:wrap;">
        <div>
          <strong>${escapeHTML(info.bannerTitle || 'Giriş bilgileri hazır:')}</strong><br/>
          Panel: <code>${escapeHTML(window.location.origin)}</code> •
          ${info.slug ? `Salon Kodu: <code>${escapeHTML(info.slug)}</code> • ` : ''}
          E-posta: <code>${escapeHTML(info.email)}</code> •
          Şifre: <code>${escapeHTML(info.password)}</code>
        </div>
        <button type="button" class="btn xs primary" data-copy-creds="${escapeHTML(copyKey)}">Giriş Bilgilerini Kopyala</button>
      </div>`;
    boxEl.classList.remove('hidden');
  }

  async function adminApi(path, opts = {}) {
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
      if (res.status === 401) {
        setLoggedIn(false);
      }
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    return data;
  }

  function setLoggedIn(ok) {
    $('#admin-auth-view').classList.toggle('hidden', ok);
    $('#admin-app-view').classList.toggle('hidden', !ok);
  }

  function renderTenantsTable() {
    const q = String($('#admin-tenant-search')?.value || '').trim().toLocaleLowerCase('tr-TR');
    const st = $('#admin-tenant-status-filter')?.value || 'all';

    const filtered = allTenants.filter((t) => {
      if (st === 'active' && !t.is_active) return false;
      if (st === 'suspended' && t.is_active) return false;
      if (q) {
        const hay = `${t.name || ''} ${t.slug || ''} ${t.owner_full_name || ''} ${t.owner_email || ''} ${t.salon_phone || ''}`.toLocaleLowerCase('tr-TR');
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    $('#admin-tenants-body').innerHTML = filtered.length
      ? filtered.map((t) => {
          const dt = new Date(t.created_at).toLocaleDateString('tr-TR');
          const badge = t.is_active
            ? '<span class="badge confirmed">Aktif</span>'
            : '<span class="badge cancelled">Askıda</span>';
          const toggleCls = t.is_active ? 'btn xs danger-outline' : 'btn xs primary';
          const toggleLabel = t.is_active ? 'Askıya Al' : 'Aktifleştir';
          const ownerLine = t.owner_full_name || '—';
          const ownerSub = [t.owner_email, t.salon_phone].filter(Boolean).join(' • ');
          const usageTxt = `${Number(t.users_count || 0)} kullanıcı • ${Number(t.customers_count || 0)} müşteri • ${Number(t.packages_count || 0)} paket`;

          return `
            <tr>
              <td>
                <strong>${escapeHTML(t.name)}</strong>
                <div class="muted small">Kod: <code>${escapeHTML(t.slug)}</code></div>
              </td>
              <td>
                <strong>${escapeHTML(ownerLine)}</strong>
                ${ownerSub ? `<div class="muted small">${escapeHTML(ownerSub)}</div>` : ''}
              </td>
              <td><span class="muted small">${escapeHTML(usageTxt)}</span></td>
              <td>${escapeHTML(dt)}</td>
              <td>${badge}</td>
              <td style="text-align:right;">
                <div class="pill-row" style="justify-content:flex-end;flex-wrap:wrap;">
                  <button type="button" class="btn xs ghost" data-action="manage-users" data-id="${escapeHTML(t.id)}">Kullanıcılar</button>
                  <button type="button" class="btn xs ghost" data-action="edit-tenant" data-id="${escapeHTML(t.id)}">Düzenle</button>
                  ${t.owner_user_id ? `<button type="button" class="btn xs ghost" data-action="quick-reset-owner-pw" data-id="${escapeHTML(t.id)}">Şifre Sıfırla</button>` : ''}
                  <button type="button" class="${toggleCls}" data-action="toggle-tenant" data-id="${escapeHTML(t.id)}" data-name="${escapeHTML(t.name)}" data-next="${!t.is_active}">${toggleLabel}</button>
                  <button type="button" class="btn xs danger-outline" data-action="delete-tenant" data-id="${escapeHTML(t.id)}">Sil</button>
                </div>
              </td>
            </tr>`;
        }).join('')
      : `<tr><td colspan="6" class="muted" style="text-align:center;padding:28px;">${allTenants.length ? 'Arama veya filtreyle eşleşen salon bulunamadı.' : 'Henüz kayıtlı salon yok.'}</td></tr>`;
  }

  async function loadTenants() {
    try {
      const data = await adminApi('/api/v1/admin/tenants');
      allTenants = data.items || [];

      const activeCnt = allTenants.filter((t) => t.is_active).length;
      const suspendedCnt = allTenants.length - activeCnt;
      const totalCustomers = allTenants.reduce((acc, t) => acc + Number(t.customers_count || 0), 0);

      $('#kpi-total-tenants').textContent = String(allTenants.length);
      $('#kpi-active-tenants').textContent = String(activeCnt);
      $('#kpi-suspended-tenants').textContent = String(suspendedCnt);
      $('#kpi-total-customers').textContent = String(totalCustomers);

      renderTenantsTable();
    } catch (err) {
      showToast('Salon listesi alınamadı: ' + err.message, 'error');
    }
  }

  function openEditTenantModal(tenant) {
    $('#edit-tenant-id').value = tenant.id;
    $('#edit-tenant-name').value = tenant.name || '';
    $('#edit-tenant-slug').value = tenant.slug || '';
    $('#edit-tenant-owner-name').value = tenant.owner_full_name || '';
    $('#edit-tenant-owner-email').value = tenant.owner_email || '';
    $('#admin-edit-tenant-modal').classList.remove('hidden');
  }

  function openResetPasswordModal({ tenantId, tenantName, tenantSlug, userId, userName, userEmail }) {
    $('#reset-pw-tenant-id').value = tenantId;
    $('#reset-pw-user-id').value = userId;
    $('#reset-pw-tenant-name').value = tenantName || '';
    $('#reset-pw-tenant-slug').value = tenantSlug || '';
    $('#reset-pw-user-email').value = userEmail || '';
    $('#reset-pw-info').textContent = `${tenantName || 'Salon'} — ${userName || ''} (${userEmail || ''}) kullanıcısının şifresi sıfırlanacak ve tüm mevcut oturumları kapatılacaktır.`;
    $('#reset-pw-input').value = generateStrongPassword(14);
    $('#reset-pw-result-box').classList.add('hidden');
    $('#reset-pw-result-box').innerHTML = '';
    $('#admin-reset-pw-modal').classList.remove('hidden');
  }

  function openDeleteTenantModal(tenant) {
    $('#delete-tenant-id').value = tenant.id;
    $('#delete-tenant-expected-slug').value = tenant.slug;
    $('#delete-tenant-warning').innerHTML = `
      <strong>DİKKAT — Geri alınamaz işlem!</strong><br/>
      <strong>${escapeHTML(tenant.name)}</strong> (<code>${escapeHTML(tenant.slug)}</code>) salonuna ait
      <strong>${Number(tenant.users_count || 0)} kullanıcı</strong>,
      <strong>${Number(tenant.customers_count || 0)} müşteri</strong>,
      <strong>${Number(tenant.packages_count || 0)} paket</strong>, tüm ödemeler, makbuzlar ve formlar kalıcı olarak silinecektir.
    `;
    $('#delete-tenant-confirm-label').firstChild.textContent = `Onaylamak için salon kodunu (${tenant.slug}) yazın:`;
    const input = $('#delete-tenant-confirm-input');
    input.value = '';
    input.placeholder = tenant.slug;
    $('#delete-tenant-submit-btn').disabled = true;
    $('#admin-delete-tenant-modal').classList.remove('hidden');
  }

  async function loadTenantUsers(tenant) {
    activeUsersTenant = tenant;
    $('#admin-users-modal-title').textContent = `${tenant.name} — Kullanıcılar`;
    $('#admin-users-modal-sub').textContent = `Salon Kodu: ${tenant.slug}`;
    $('#admin-user-created-box').classList.add('hidden');
    $('#admin-users-list').innerHTML = '<div class="muted small">Yükleniyor...</div>';
    $('#admin-users-modal').classList.remove('hidden');

    try {
      const data = await adminApi(`/api/v1/admin/tenants/${tenant.id}/users`);
      const users = data.items || [];
      $('#admin-users-list').innerHTML = users.length
        ? users.map((u) => {
            const dt = new Date(u.created_at).toLocaleDateString('tr-TR');
            const roleLabel = ROLE_LABELS[u.role] || u.role;
            const stBadge = u.is_active
              ? '<span class="badge confirmed">Aktif</span>'
              : '<span class="badge cancelled">Pasif</span>';
            return `
              <div class="inst-row">
                <div>
                  <strong>${escapeHTML(u.full_name)}</strong>
                  <span class="badge neutral" style="margin-left:6px;">${escapeHTML(roleLabel)}</span>
                  ${stBadge}
                  <div class="muted small">${escapeHTML(u.email)} • Kayıt: ${escapeHTML(dt)}</div>
                </div>
                <div class="pill-row">
                  <button type="button" class="btn xs ghost" data-action="reset-user-pw" data-tenant-id="${escapeHTML(tenant.id)}" data-user-id="${escapeHTML(u.id)}" data-user-name="${escapeHTML(u.full_name)}" data-user-email="${escapeHTML(u.email)}">Şifre Sıfırla</button>
                  <button type="button" class="btn xs ${u.is_active ? 'danger-outline' : 'primary'}" data-action="toggle-user-status" data-tenant-id="${escapeHTML(tenant.id)}" data-user-id="${escapeHTML(u.id)}" data-next="${!u.is_active}">${u.is_active ? 'Pasifleştir' : 'Aktifleştir'}</button>
                  <button type="button" class="btn xs danger-outline" data-action="delete-user" data-tenant-id="${escapeHTML(tenant.id)}" data-user-id="${escapeHTML(u.id)}" data-user-name="${escapeHTML(u.full_name)}">Sil</button>
                </div>
              </div>`;
          }).join('')
        : '<div class="muted small">Bu salonda kayıtlı kullanıcı bulunamadı.</div>';
    } catch (err) {
      $('#admin-users-list').innerHTML = `<div class="muted small">Hata: ${escapeHTML(err.message)}</div>`;
    }
  }

  async function checkSession() {
    try {
      const res = await fetch('/api/v1/admin/me', {
        credentials: 'same-origin',
        cache: 'no-store',
        headers: { 'X-Requested-With': 'fetch' },
      });
      if (res.ok) {
        setLoggedIn(true);
        await loadTenants();
        return;
      }
    } catch (_) {}
    setLoggedIn(false);
  }

  document.addEventListener('DOMContentLoaded', () => {
    initTheme();

    $('#admin-theme-btn')?.addEventListener('click', () => {
      const cur = document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
      const next = cur === 'dark' ? 'light' : 'dark';
      try { localStorage.setItem('minimalderma_theme', next); } catch (_) {}
      applyTheme(next);
    });

    $('#admin-login-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      $('#admin-auth-error').classList.add('hidden');
      const fd = new FormData(e.target);
      try {
        await adminApi('/api/v1/admin/login', {
          method: 'POST',
          body: JSON.stringify({ admin_key: fd.get('admin_key') }),
        });
        e.target.reset();
        setLoggedIn(true);
        showToast('Süper Admin girişi başarılı.');
        await loadTenants();
      } catch (err) {
        $('#admin-auth-error').textContent = 'Giriş başarısız: ' + err.message;
        $('#admin-auth-error').classList.remove('hidden');
      }
    });

    $('#admin-logout-btn').addEventListener('click', async () => {
      try {
        await adminApi('/api/v1/admin/logout', { method: 'POST', body: '{}' });
      } catch (_) {}
      setLoggedIn(false);
      showToast('Oturum kapatıldı.');
    });

    $('#admin-refresh-btn').addEventListener('click', loadTenants);
    $('#admin-tenant-search')?.addEventListener('input', renderTenantsTable);
    $('#admin-tenant-status-filter')?.addEventListener('change', renderTenantsTable);

    let slugTouched = false;
    $('#adm-salon-slug').addEventListener('input', () => { slugTouched = true; });
    $('#adm-salon-name').addEventListener('input', (e) => {
      if (!slugTouched) {
        $('#adm-salon-slug').value = toSlug(e.target.value);
      }
    });

    $('#adm-gen-pw-btn').addEventListener('click', () => {
      $('#adm-owner-password').value = generateStrongPassword(14);
    });
    $('#adm-gen-user-pw-btn')?.addEventListener('click', () => {
      $('#adm-new-user-pw').value = generateStrongPassword(14);
    });
    $('#reset-pw-gen-btn')?.addEventListener('click', () => {
      $('#reset-pw-input').value = generateStrongPassword(14);
    });

    $('#admin-create-tenant-form').addEventListener('submit', async (e) => {
      e.preventDefault();
      const fd = new FormData(e.target);
      const plainPassword = String(fd.get('password') || '');
      const payload = {
        salon_name: String(fd.get('salon_name') || '').trim(),
        slug: toSlug(fd.get('slug') || fd.get('salon_name')),
        timezone: 'Europe/Istanbul',
        owner_full_name: String(fd.get('owner_full_name') || '').trim(),
        owner_email: String(fd.get('owner_email') || '').trim(),
        password: plainPassword,
      };
      try {
        const res = await adminApi('/api/v1/admin/tenants', {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        e.target.reset();
        slugTouched = false;
        renderCredentialsBanner($('#admin-created-box'), 'new-tenant', {
          bannerTitle: 'Yeni salon oluşturuldu! Müşteriye iletilecek giriş bilgileri:',
          heading: 'MinimalDerma Giriş Bilgileri',
          salonName: res.salon_name,
          slug: res.slug,
          email: res.owner_email,
          password: plainPassword,
        });
        showToast(`${res.salon_name} oluşturuldu.`);
        await loadTenants();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#admin-edit-tenant-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const id = $('#edit-tenant-id').value;
      const payload = {
        salon_name: $('#edit-tenant-name').value.trim(),
        slug: toSlug($('#edit-tenant-slug').value || $('#edit-tenant-name').value),
        timezone: 'Europe/Istanbul',
        owner_full_name: $('#edit-tenant-owner-name').value.trim(),
        owner_email: $('#edit-tenant-owner-email').value.trim(),
      };
      try {
        await adminApi(`/api/v1/admin/tenants/${id}`, {
          method: 'PATCH',
          body: JSON.stringify(payload),
        });
        $('#admin-edit-tenant-modal').classList.add('hidden');
        showToast('Salon ve yetkili bilgileri güncellendi.');
        await loadTenants();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#admin-create-user-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!activeUsersTenant) return;
      const plainPassword = $('#adm-new-user-pw').value;
      const payload = {
        full_name: $('#adm-new-user-name').value.trim(),
        email: $('#adm-new-user-email').value.trim(),
        role: $('#adm-new-user-role').value,
        password: plainPassword,
      };
      try {
        const res = await adminApi(`/api/v1/admin/tenants/${activeUsersTenant.id}/users`, {
          method: 'POST',
          body: JSON.stringify(payload),
        });
        e.target.reset();
        await loadTenantUsers(activeUsersTenant);
        await loadTenants();
        renderCredentialsBanner($('#admin-user-created-box'), 'new-user', {
          bannerTitle: 'Yeni kullanıcı eklendi! Giriş bilgileri:',
          heading: 'MinimalDerma Kullanıcı Giriş Bilgileri',
          salonName: activeUsersTenant.name,
          slug: activeUsersTenant.slug,
          email: res.email,
          password: plainPassword,
        });
        showToast(`${res.full_name} eklendi.`);
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#admin-reset-pw-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const tenantId = $('#reset-pw-tenant-id').value;
      const userId = $('#reset-pw-user-id').value;
      const newPw = $('#reset-pw-input').value;
      try {
        await adminApi(`/api/v1/admin/tenants/${tenantId}/users/${userId}/reset-password`, {
          method: 'POST',
          body: JSON.stringify({ password: newPw }),
        });
        renderCredentialsBanner($('#reset-pw-result-box'), 'reset-pw', {
          bannerTitle: 'Şifre sıfırlandı ve eski oturumlar kapatıldı! Yeni giriş bilgileri:',
          heading: 'MinimalDerma Yeni Giriş Bilgileri',
          salonName: $('#reset-pw-tenant-name').value,
          slug: $('#reset-pw-tenant-slug').value,
          email: $('#reset-pw-user-email').value,
          password: newPw,
        });
        showToast('Şifre sıfırlandı.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    $('#delete-tenant-confirm-input')?.addEventListener('input', (e) => {
      const expected = $('#delete-tenant-expected-slug').value;
      $('#delete-tenant-submit-btn').disabled = String(e.target.value || '').trim() !== expected;
    });

    $('#admin-delete-tenant-form')?.addEventListener('submit', async (e) => {
      e.preventDefault();
      const id = $('#delete-tenant-id').value;
      const expected = $('#delete-tenant-expected-slug').value;
      if ($('#delete-tenant-confirm-input').value.trim() !== expected) return;
      try {
        await adminApi(`/api/v1/admin/tenants/${id}`, { method: 'DELETE' });
        $('#admin-delete-tenant-modal').classList.add('hidden');
        showToast('Salon ve tüm verileri kalıcı olarak silindi.');
        await loadTenants();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        document.querySelectorAll('.modal-backdrop:not(.hidden)').forEach((m) => m.classList.add('hidden'));
      }
    });

    document.addEventListener('click', async (e) => {
      const closeBtn = e.target.closest('[data-close-admin-modal]');
      if (closeBtn) {
        const modal = document.getElementById(closeBtn.dataset.closeAdminModal);
        if (modal) modal.classList.add('hidden');
        return;
      }

      const copyBtn = e.target.closest('[data-copy-creds]');
      if (copyBtn) {
        const txt = lastCopiedTexts.get(copyBtn.dataset.copyCreds);
        if (txt) await copyText(txt);
        return;
      }

      const btn = e.target.closest('[data-action]');
      if (!btn) return;
      const action = btn.dataset.action;

      if (action === 'toggle-tenant') {
        const id = btn.dataset.id;
        const name = btn.dataset.name;
        const nextActive = btn.dataset.next === 'true';
        const confirmMsg = nextActive
          ? `"${name}" salonunu tekrar aktifleştirmek istiyor musunuz?`
          : `"${name}" salonunu askıya almak istiyor musunuz? (Tüm aktif oturumları anında kapatılır.)`;
        if (!window.confirm(confirmMsg)) return;
        try {
          await adminApi(`/api/v1/admin/tenants/${id}/status`, {
            method: 'PATCH',
            body: JSON.stringify({ is_active: nextActive }),
          });
          showToast(nextActive ? 'Salon aktifleştirildi.' : 'Salon askıya alındı ve oturumları sonlandırıldı.');
          await loadTenants();
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'edit-tenant') {
        const t = allTenants.find((x) => x.id === btn.dataset.id);
        if (t) openEditTenantModal(t);
      } else if (action === 'manage-users') {
        const t = allTenants.find((x) => x.id === btn.dataset.id);
        if (t) await loadTenantUsers(t);
      } else if (action === 'quick-reset-owner-pw') {
        const t = allTenants.find((x) => x.id === btn.dataset.id);
        if (t && t.owner_user_id) {
          openResetPasswordModal({
            tenantId: t.id,
            tenantName: t.name,
            tenantSlug: t.slug,
            userId: t.owner_user_id,
            userName: t.owner_full_name,
            userEmail: t.owner_email,
          });
        }
      } else if (action === 'delete-tenant') {
        const t = allTenants.find((x) => x.id === btn.dataset.id);
        if (t) openDeleteTenantModal(t);
      } else if (action === 'reset-user-pw') {
        const t = allTenants.find((x) => x.id === btn.dataset.tenantId) || activeUsersTenant;
        openResetPasswordModal({
          tenantId: btn.dataset.tenantId,
          tenantName: t ? t.name : '',
          tenantSlug: t ? t.slug : '',
          userId: btn.dataset.userId,
          userName: btn.dataset.userName,
          userEmail: btn.dataset.userEmail,
        });
      } else if (action === 'toggle-user-status') {
        const nextActive = btn.dataset.next === 'true';
        try {
          await adminApi(`/api/v1/admin/tenants/${btn.dataset.tenantId}/users/${btn.dataset.userId}/status`, {
            method: 'PATCH',
            body: JSON.stringify({ is_active: nextActive }),
          });
          showToast(nextActive ? 'Kullanıcı aktifleştirildi.' : 'Kullanıcı pasifleştirildi ve oturumları kapatıldı.');
          if (activeUsersTenant) await loadTenantUsers(activeUsersTenant);
        } catch (err) {
          showToast(err.message, 'error');
        }
      } else if (action === 'delete-user') {
        if (!window.confirm(`"${btn.dataset.userName}" kullanıcısını kalıcı olarak silmek istiyor musunuz?`)) return;
        try {
          await adminApi(`/api/v1/admin/tenants/${btn.dataset.tenantId}/users/${btn.dataset.userId}`, {
            method: 'DELETE',
          });
          showToast('Kullanıcı silindi.');
          if (activeUsersTenant) await loadTenantUsers(activeUsersTenant);
          await loadTenants();
        } catch (err) {
          showToast(err.message, 'error');
        }
      }
    });

    checkSession();
  });
})();
