(function () {
  const $ = (sel) => document.querySelector(sel);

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

  async function loadTenants() {
    try {
      const data = await adminApi('/api/v1/admin/tenants');
      const items = data.items || [];

      const activeCnt = items.filter((t) => t.is_active).length;
      const suspendedCnt = items.length - activeCnt;
      const totalCustomers = items.reduce((acc, t) => acc + Number(t.customers_count || 0), 0);

      $('#kpi-total-tenants').textContent = String(items.length);
      $('#kpi-active-tenants').textContent = String(activeCnt);
      $('#kpi-suspended-tenants').textContent = String(suspendedCnt);
      $('#kpi-total-customers').textContent = String(totalCustomers);

      $('#admin-tenants-body').innerHTML = items.length
        ? items.map((t) => {
            const dt = new Date(t.created_at).toLocaleDateString('tr-TR');
            const badge = t.is_active
              ? '<span class="badge confirmed">Aktif</span>'
              : '<span class="badge cancelled">Askıda</span>';
            const btnCls = t.is_active ? 'btn xs danger-outline' : 'btn xs primary';
            const btnLabel = t.is_active ? 'Askıya Al' : 'Aktifleştir';
            return `
              <tr>
                <td>
                  <strong>${escapeHTML(t.name)}</strong>
                  <div class="muted small">Kod: <code>${escapeHTML(t.slug)}</code></div>
                </td>
                <td>${Number(t.users_count || 0)}</td>
                <td>${Number(t.customers_count || 0)}</td>
                <td>${Number(t.appointments_count || 0)}</td>
                <td>${escapeHTML(dt)}</td>
                <td>${badge}</td>
                <td>
                  <button type="button" class="${btnCls}" data-action="toggle-tenant" data-id="${escapeHTML(t.id)}" data-name="${escapeHTML(t.name)}" data-next="${!t.is_active}">
                    ${btnLabel}
                  </button>
                </td>
              </tr>`;
          }).join('')
        : '<tr><td colspan="7" class="muted">Henüz kayıtlı salon yok.</td></tr>';
    } catch (err) {
      showToast('Salon listesi alınamadı: ' + err.message, 'error');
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
        const box = $('#admin-created-box');
        box.innerHTML = `
          <strong>Yeni salon oluşturuldu! Müşteriye iletilecek giriş bilgileri:</strong><br/>
          Salon Kodu (slug): <code>${escapeHTML(res.slug)}</code> •
          E-posta: <code>${escapeHTML(res.owner_email)}</code> •
          Şifre: <code>${escapeHTML(plainPassword)}</code>
        `;
        box.classList.remove('hidden');
        showToast(`${res.salon_name} oluşturuldu.`);
        await loadTenants();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });

    document.addEventListener('click', async (e) => {
      const btn = e.target.closest('[data-action="toggle-tenant"]');
      if (!btn) return;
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
    });

    checkSession();
  });
})();
