// MinimalDerma — Application event wiring & bootstrap (depends on /forms.js and /js/*.js).
// Global delegated change handler for bulk-select checkboxes
document.addEventListener('change', (e) => {
  const allCb = e.target.closest('[data-bulk-all]');
  if (allCb) {
    const group = allCb.dataset.bulkAll;
    document.querySelectorAll(`[data-bulk-item="${group}"]`).forEach((cb) => {
      cb.checked = allCb.checked;
    });
    syncBulkGroupUI(group);
    return;
  }
  const itemCb = e.target.closest('[data-bulk-item]');
  if (itemCb) {
    syncBulkGroupUI(itemCb.dataset.bulkItem);
  }
});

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
    btn.addEventListener('click', () => {
      const sec = btn.dataset.section;
      activateSection(sec);
      if (sec === 'customers') {
        loadDashboardSummary();
        loadCustomersPage();
      } else if (sec === 'upcoming-sessions') {
        if (state.sessionsViewMode === 'calendar') {
          loadSessionsCalendarDay();
        } else {
          loadUpcomingSessionsPage();
        }
      } else if (sec === 'installments') {
        loadInstallmentsPage();
      } else if (sec === 'cash-register') {
        setCashSubTab(state.cashSubTab || 'report');
      } else if (sec === 'archive') {
        loadArchivePage();
      } else if (sec === 'services') {
        if (typeof setServicesSubTab === 'function') setServicesSubTab(state.servicesSubTab || 'catalog');
      }
    });
  });

  document.querySelectorAll('[data-services-subtab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      if (typeof setServicesSubTab === 'function') setServicesSubTab(btn.dataset.servicesSubtab || 'catalog');
    });
  });

  document.querySelectorAll('[data-detail-tab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      if (typeof setCustomerDetailTab === 'function') setCustomerDetailTab(btn.dataset.detailTab || 'packages');
    });
  });

  $('#detail-header-sale-btn')?.addEventListener('click', () => {
    if (typeof openSaleModal === 'function') openSaleModal();
  });

  $('#detail-header-product-btn')?.addEventListener('click', () => {
    if (typeof openProductSaleModal === 'function') openProductSaleModal();
  });

  let custSearchTimer = null;
  $('#cust-search').addEventListener('input', (e) => {
    state.searchQuery = e.target.value;
    state.customersPage.offset = 0;
    clearTimeout(custSearchTimer);
    custSearchTimer = setTimeout(() => { loadCustomersPage(); }, 220);
  });

  $('#filter-overdue-btn').addEventListener('click', () => {
    state.onlyOverdueCustomers = !state.onlyOverdueCustomers;
    state.customersPage.offset = 0;
    loadCustomersPage();
  });

  $('#cust-sort')?.addEventListener('change', (e) => {
    state.customerSort = e.target.value || 'priority';
    state.customersPage.offset = 0;
    loadCustomersPage();
  });

  $('#cust-page-size')?.addEventListener('change', (e) => {
    const nextSize = Number(e.target.value || 50);
    if (nextSize >= 20 && nextSize <= 200) {
      state.pageSize = nextSize;
      state.customersPage.offset = 0;
      state.installmentsPage.offset = 0;
      state.archivePackagesPage.offset = 0;
      state.archiveCustomersPage.offset = 0;
      loadCustomersPage();
    }
  });

  $('#kpi-overdue-card').addEventListener('click', () => {
    if (isSpecialistRole()) return;
    state.installmentFilter = 'overdue';
    state.installmentsPage.offset = 0;
    activateSection('installments');
    loadInstallmentsPage();
  });

  $('#open-new-cust-btn').addEventListener('click', () => {
    $('#customer-form').reset();
    populateStaffPicker('#new-cust-staff-select', '#new-cust-staff-manual', '', '— Belirtilmedi (Fark Etmez) —');
    if (typeof renderMedicalFlagCheckboxes === 'function') {
      renderMedicalFlagCheckboxes('#new-cust-med-flags', []);
    }
    $('#new-customer-modal').classList.remove('hidden');
  });

  document.addEventListener('change', (e) => {
    const sel = e.target.closest('[data-staff-select]');
    if (!sel) return;
    const manualId = sel.dataset.staffSelect;
    const manualEl = manualId ? document.getElementById(manualId) : null;
    if (!manualEl) return;
    const isManual = sel.value === MANUAL_OPTION;
    manualEl.classList.toggle('hidden', !isManual);
    if (isManual) manualEl.focus();
    else manualEl.value = '';
  });

  $('#back-to-customers-btn').addEventListener('click', () => {
    state.selectedCustomerId = null;
    state.selectedCustomer = null;
    activateSection('customers');
    loadDashboardSummary();
    loadCustomersPage();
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

  $('#detail-wa-btn')?.addEventListener('click', () => {
    if (state.selectedCustomer) {
      sendWhatsAppCustomerGreeting(state.selectedCustomer);
    }
  });

  $('#customer-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      const preferredStaff = await resolveStaffPickerValue('#new-cust-staff-select', '#new-cust-staff-manual');
      const medFlags = typeof readMedicalFlagCheckboxes === 'function' ? readMedicalFlagCheckboxes('#new-cust-med-flags') : [];
      const birthDate = String(fd.get('birth_date') || '').trim();
      const tcKimlikNo = String(fd.get('tc_kimlik_no') || '').replace(/[\s-]/g, '');
      if (tcKimlikNo && !/^[1-9]\d{10}$/.test(tcKimlikNo)) {
        throw new Error('T.C. Kimlik No 11 haneli rakam olmalıdır (0 ile başlayamaz).');
      }
      const payload = {
        full_name: String(fd.get('full_name') || '').trim(),
        phone: normalizePhoneE164(fd.get('phone')),
        tc_kimlik_no: tcKimlikNo,
        address: String(fd.get('address') || '').trim(),
        birth_date: birthDate || null,
        skin_type_notes: String(fd.get('skin_type_notes') || '').trim(),
        preferred_staff_name: preferredStaff,
        medical_flags: medFlags,
        medical_alert: String(fd.get('medical_alert') || '').trim(),
        whatsapp_opt_in: true,
        email_opt_in: false,
      };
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

  $('#service-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const subTypes = String(fd.get('sub_types') || '')
      .split(',')
      .map((x) => x.trim())
      .filter(Boolean);
    try {
      await api('/api/v1/services', {
        method: 'POST',
        body: JSON.stringify({
          name: String(fd.get('name') || '').trim(),
          category: fd.get('category') || 'laser_epilation',
          supports_zones: fd.has('supports_zones'),
          sub_types: subTypes,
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

  $('#staff-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const name = String(fd.get('name') || '').trim();
    if (!name) return;
    try {
      await api('/api/v1/resources', {
        method: 'POST',
        body: JSON.stringify({ name, role: 'specialist' }),
      });
      e.target.reset();
      showToast('Personel eklendi.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#product-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    const rawQty = String(fd.get('stock_qty') || '').trim();
    const qtyVal = rawQty !== '' ? Math.max(0, parseInt(rawQty, 10) || 0) : 0;
    const thresholdVal = Math.max(0, parseInt(String(fd.get('low_stock_threshold') || '3'), 10) || 0);
    const trackStock = fd.has('track_stock') || rawQty !== '';
    try {
      await api('/api/v1/products', {
        method: 'POST',
        body: JSON.stringify({
          name: String(fd.get('name') || '').trim(),
          default_price: 0,
          stock_qty: qtyVal,
          low_stock_threshold: thresholdVal,
          track_stock: trackStock,
        }),
      });
      e.target.reset();
      showToast('Ürün eklendi.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#detail-edit-btn').addEventListener('click', openEditCustomerModal);
  $('#open-form-picker-btn').addEventListener('click', openFormPickerModal);
  $('#form-save-btn').addEventListener('click', () => saveActiveForm(false));
  $('#form-save-print-btn').addEventListener('click', () => saveActiveForm(true));


  $('#edit-customer-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    const fd = new FormData(e.target);
    try {
      const preferredStaff = await resolveStaffPickerValue('#edit-cust-staff-select', '#edit-cust-staff-manual');
      const medFlags = typeof readMedicalFlagCheckboxes === 'function' ? readMedicalFlagCheckboxes('#edit-cust-med-flags') : [];
      const tcKimlikNo = String(fd.get('tc_kimlik_no') || '').replace(/[\s-]/g, '');
      if (tcKimlikNo && !/^[1-9]\d{10}$/.test(tcKimlikNo)) {
        throw new Error('T.C. Kimlik No 11 haneli rakam olmalıdır (0 ile başlayamaz).');
      }
      await api(`/api/v1/customers/${state.selectedCustomerId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          full_name: String(fd.get('full_name') || '').trim(),
          phone: normalizePhoneE164(fd.get('phone')),
          tc_kimlik_no: tcKimlikNo,
          address: String(fd.get('address') || '').trim(),
          birth_date: String(fd.get('birth_date') || '').trim(),
          skin_type_notes: String(fd.get('skin_type_notes') || '').trim(),
          hair_type: String(fd.get('hair_type') || '').trim(),
          skin_concern: String(fd.get('skin_concern') || '').trim(),
          preferred_staff_name: preferredStaff,
          medical_flags: medFlags,
          has_medical_flags: true,
          medical_alert: String(fd.get('medical_alert') || '').trim(),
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


  initSalesAndPackageEvents();
  initFinanceAndLifecycleEvents();
  initSessionsAndArchiveEvents();
  initSettingsAndComplianceEvents();
  if (typeof initClinicalAndRetentionEvents === 'function') {
    initClinicalAndRetentionEvents();
  }

  function closeAllActionMenus(exceptMenu = null) {
    document.querySelectorAll('.action-menu.open').forEach((m) => {
      if (m !== exceptMenu) {
        m.classList.remove('open');
        const tr = m.querySelector('[data-menu-toggle]');
        if (tr) tr.setAttribute('aria-expanded', 'false');
      }
    });
  }

  // Auto-clear standalone "0" on focus for all numeric inputs so typing immediately replaces 0
  // instead of producing "0500" or "5000", and restore 0 if left empty on blur / Enter.
  const isZeroNumericStr = (v) => /^0+(?:[.,]0+)?$/.test(String(v ?? '').trim());
  document.addEventListener('focusin', (e) => {
    const inp = e.target;
    if (!inp || inp.tagName !== 'INPUT' || inp.type !== 'number' || inp.readOnly || inp.disabled) return;
    if (isZeroNumericStr(inp.value)) {
      inp.dataset.zeroDefault = inp.value;
      if (!inp.placeholder) inp.placeholder = '0';
      inp.value = '';
    }
  });
  document.addEventListener('focusout', (e) => {
    const inp = e.target;
    if (!inp || inp.tagName !== 'INPUT' || inp.type !== 'number') return;
    if (inp.dataset.zeroDefault !== undefined) {
      if (String(inp.value || '').trim() === '') {
        inp.value = inp.dataset.zeroDefault;
      }
      delete inp.dataset.zeroDefault;
    }
  });
  document.addEventListener('input', (e) => {
    const inp = e.target;
    if (!inp || inp.tagName !== 'INPUT' || inp.type !== 'number') return;
    const raw = String(inp.value || '');
    if (/^0+\d/.test(raw)) {
      inp.value = raw.replace(/^0+(?=\d)/, '');
    }
  });

  // Global Escape key: close open dropdown menus only (modals close strictly via their Kapat button).
  // Also restore zeroDefault on Enter so required numeric fields never fail HTML5 validation.
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      const inp = e.target;
      if (inp && inp.tagName === 'INPUT' && inp.type === 'number' && inp.dataset.zeroDefault !== undefined && String(inp.value || '').trim() === '') {
        inp.value = inp.dataset.zeroDefault;
        delete inp.dataset.zeroDefault;
      }
      return;
    }
    if (e.key !== 'Escape') return;
    if (document.querySelectorAll('.action-menu.open').length > 0) {
      closeAllActionMenus();
    }
  });

  // Global delegated click handler (CSP-strict: zero inline onclicks)
  document.addEventListener('click', async (e) => {
    const menuToggle = e.target.closest('[data-menu-toggle]');
    if (menuToggle) {
      e.preventDefault();
      e.stopPropagation();
      const menu = menuToggle.closest('.action-menu');
      if (menu) {
        const willOpen = !menu.classList.contains('open');
        closeAllActionMenus(menu);
        menu.classList.toggle('open', willOpen);
        menuToggle.setAttribute('aria-expanded', willOpen ? 'true' : 'false');
      }
      return;
    }
    if (!e.target.closest('.action-menu-panel')) {
      closeAllActionMenus();
    } else if (e.target.closest('.action-menu-item')) {
      closeAllActionMenus();
    }

    if (e.target.closest('.bulk-cb-cell, .bulk-cb, [data-bulk-item], [data-bulk-all]')) {
      return;
    }

    const pageBtn = e.target.closest('[data-page-group]');
    if (pageBtn && !pageBtn.disabled) {
      const grp = pageBtn.dataset.pageGroup;
      const off = Math.max(0, Number(pageBtn.dataset.pageOffset || 0));
      if (grp === 'customers') {
        state.customersPage.offset = off;
        await loadCustomersPage();
      } else if (grp === 'upcoming-sessions') {
        state.upcomingSessionsPage.offset = off;
        await loadUpcomingSessionsPage();
      } else if (grp === 'completed-sessions') {
        state.completedSessionsPage.offset = off;
        await loadUpcomingSessionsPage();
      } else if (grp === 'installments') {
        state.installmentsPage.offset = off;
        await loadInstallmentsPage();
      } else if (grp === 'archive-packages') {
        state.archivePackagesPage.offset = off;
        await loadArchivePage();
      } else if (grp === 'archive-customers') {
        state.archiveCustomersPage.offset = off;
        await loadArchivePage();
      } else if (grp === 'audit-logs') {
        state.auditPage.offset = off;
        await loadAuditLogsPage();
      }
      return;
    }

    const bulkDelBtn = e.target.closest('[data-bulk-delete]');
    if (bulkDelBtn) {
      await runBulkDelete(bulkDelBtn.dataset.bulkDelete);
      return;
    }

    const themeBtn = e.target.closest('[data-toggle-theme]');
    if (themeBtn) {
      const cur = document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
      applyTheme(cur === 'dark' ? 'light' : 'dark');
      return;
    }

    const makbuzModeBtn = e.target.closest('[data-makbuz-mode]');
    if (makbuzModeBtn && typeof setMakbuzFormat === 'function') {
      setMakbuzFormat(makbuzModeBtn.dataset.makbuzMode || 'thermal80');
      return;
    }

    const closeBtn = e.target.closest('[data-close-modal]');
    if (closeBtn) {
      $(`#${closeBtn.dataset.closeModal}`)?.classList.add('hidden');
      return;
    }

    const sigClearBtn = e.target.closest('[data-sig-clear]');
    if (sigClearBtn && state.activeFormCtx && state.activeFormCtx.pads) {
      const key = sigClearBtn.dataset.sigClear;
      state.activeFormCtx.pads[key]?.clear();
      return;
    }

    const custSubBtn = e.target.closest('[data-customers-subtab]');
    if (custSubBtn && typeof setCustomersSubTab === 'function') {
      setCustomersSubTab(custSubBtn.dataset.customersSubtab || 'list');
      return;
    }

    const el = e.target.closest('[data-action]');
    if (!el) return;
    if (el.closest('summary')) e.preventDefault();
    const action = el.dataset.action;

    if (action === 'open-customer') {
      e.preventDefault();
      await openCustomerDetail(el.dataset.id);
    } else if (action === 'open-edit-customer') {
      openEditCustomerModal();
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
    } else if (action === 'open-next-staff') {
      openNextStaffModal(el.dataset.id);
    } else if (action === 'wa-session') {
      sendWhatsAppSessionReminder(el.dataset.id);
    } else if (action === 'wa-dormant') {
      if (typeof sendWhatsAppDormantReminder === 'function') sendWhatsAppDormantReminder(el.dataset.id);
    } else if (action === 'wa-birthday') {
      if (typeof sendWhatsAppBirthdayGreeting === 'function') sendWhatsAppBirthdayGreeting(el.dataset.id);
    } else if (action === 'adjust-product-stock') {
      const delta = parseInt(el.dataset.delta || '0', 10);
      if (!delta) return;
      try {
        await api(`/api/v1/products/${el.dataset.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ stock_delta: delta }),
        });
        showToast(delta > 0 ? `Stok +${delta} artırıldı.` : `Stok ${delta} düşüldü.`);
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'set-product-stock') {
      const prod = (state.products || []).find((p) => p.id === el.dataset.id);
      if (!prod) return;
      const qtyRaw = window.prompt(`"${prod.name}" için güncel stok adedini girin:`, String(prod.stock_qty ?? 0));
      if (qtyRaw === null) return;
      const qty = parseInt(qtyRaw.trim(), 10);
      if (Number.isNaN(qty) || qty < 0) {
        showToast('Geçerli bir stok adedi girin (0 veya büyük).', 'error');
        return;
      }
      const thrRaw = window.prompt(`"${prod.name}" için kritik stok uyarı eşiğini girin (ör. 3):`, String(prod.low_stock_threshold ?? 3));
      const thr = thrRaw === null ? (prod.low_stock_threshold ?? 3) : Math.max(0, parseInt(thrRaw.trim(), 10) || 0);
      try {
        await api(`/api/v1/products/${prod.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ stock_qty: qty, low_stock_threshold: thr, track_stock: true }),
        });
        showToast(`"${prod.name}" stoğu ${qty} adet olarak güncellendi.`);
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'wa-installment') {
      sendWhatsAppInstallmentReminder({
        phone: el.dataset.phone,
        customerName: el.dataset.name,
        dueDate: el.dataset.due,
        amount: Number(el.dataset.amount || 0),
        isOverdue: el.dataset.overdue === '1',
      });
    } else if (action === 'open-freeze-package') {
      openFreezePackageModal(el.dataset.id);
    } else if (action === 'unfreeze-package') {
      await unfreezePackageNow(el.dataset.id);
    } else if (action === 'open-transfer-package') {
      await openTransferPackageModal(el.dataset.id);
    } else if (action === 'open-settle-cancel') {
      await openSettleCancelModal(el.dataset.id);
    } else if (action === 'open-settle-bundle') {
      await openSettleBundleModal(el.dataset.bundleId);
    } else if (action === 'edit-package') {
      openEditPackageModal(el.dataset.id);
    } else if (action === 'edit-bundle') {
      openEditBundleModal(el.dataset.bundleId);
    } else if (action === 'delete-bundle') {
      if (!window.confirm('Bu paketi, içindeki tüm hizmetleri ve bağlı taksit/ödeme kayıtlarını kalıcı olarak silmek istediğinize emin misiniz?')) return;
      try {
        await api(`/api/v1/packages/bundles/${el.dataset.bundleId}`, { method: 'DELETE' });
        await loadAllData();
        if (state.selectedCustomerId) {
          await syncCustomerContractsAndConsents(state.selectedCustomerId);
          await renderCustomerDetail(state.selectedCustomerId);
        }
        showToast('Paket silindi.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'edit-session') {
      openEditSessionModal(el.dataset.id, el.dataset.custId);
    } else if (action === 'edit-installment') {
      openEditInstallmentModal(el.dataset.instId, el.dataset.due, el.dataset.amount, el.dataset.label);
    } else if (action === 'delete-package') {
      if (!window.confirm('Bu seans paketini ve bağlı tüm taksit/ödeme kayıtlarını kalıcı olarak silmek istediğinize emin misiniz?')) return;
      try {
        const deletedPkg = state.packages.find((p) => p.id === el.dataset.id);
        const targetCustId = (deletedPkg && deletedPkg.customer_id) || state.selectedCustomerId;
        await api(`/api/v1/packages/${el.dataset.id}`, { method: 'DELETE' });
        await loadAllData();
        if (targetCustId) {
          await syncCustomerContractsAndConsents(targetCustId);
          if (state.selectedCustomerId === targetCustId) {
            await renderCustomerDetail(targetCustId);
          }
        }
        showToast('Seans paketi silindi ve sözleşmeler güncellendi.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'delete-product-sale') {
      if (!window.confirm('Bu ürün satışını ve bağlı ödeme/taksit kayıtlarını silmek istediğinize emin misiniz?')) return;
      try {
        await api(`/api/v1/finance/receivables/${el.dataset.recId}`, { method: 'DELETE' });
        await loadAllData();
        if (state.selectedCustomerId) {
          await renderCustomerDetail(state.selectedCustomerId);
        }
        showToast('Ürün satışı silindi.');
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
        await loadAllData();
        if (state.selectedCustomerId) {
          await syncCustomerContractsAndConsents(state.selectedCustomerId);
          await renderCustomerDetail(state.selectedCustomerId);
        }
        showToast('Taksit silindi.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'delete-session') {
      const targetCustId = el.dataset.custId || state.selectedCustomerId;
      if (!targetCustId) return;
      if (!window.confirm('Bu seans kaydını silip pakete +1 seans hakkını geri yüklemek istediğinize emin misiniz?')) return;
      try {
        await api(`/api/v1/customers/${targetCustId}/sessions/${el.dataset.id}`, { method: 'DELETE' });
        showToast('Seans kaydı silindi (+1 seans geri eklendi).');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'open-pay') {
      openPayModal(el.dataset.recId, el.dataset.amount, el.dataset.label, el.dataset.recRem);
    } else if (action === 'open-refund-payment') {
      openRefundPaymentModal(el.dataset.id);
    } else if (action === 'undo-payment') {
      if (!window.confirm('Bu iade kaydını silip geri almak istediğinize emin misiniz?')) return;
      try {
        await api(`/api/v1/finance/payments/${el.dataset.id}`, { method: 'DELETE' });
        await loadAllData();
        if (state.selectedCustomerId) {
          await syncCustomerContractsAndConsents(state.selectedCustomerId);
          await renderCustomerDetail(state.selectedCustomerId);
        }
        showToast('İade kaydı geri alındı.');
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'print-makbuz') {
      openPaymentMakbuz(el.dataset.id);
    } else if (action === 'print-product-makbuz') {
      if (typeof openProductOnlyMakbuz === 'function') openProductOnlyMakbuz(el.dataset.recId);
    } else if (action === 'print-rec-combined-makbuz') {
      openCombinedCustomerMakbuz(el.dataset.recId);
    } else if (action === 'view-receipt') {
      await openReceiptPreview(el.dataset.id);
    } else if (action === 'attach-receipt') {
      state.attachReceiptTxId = el.dataset.id;
      $('#attach-receipt-input').click();
    } else if (action === 'add-subtype') {
      const svc = state.services.find((s) => s.id === el.dataset.id);
      if (!svc) return;
      const input = window.prompt(`"${svc.name}" için alt başlık / çeşit ekleyin (birden fazla için virgülle ayırın):`, '');
      if (input === null) return;
      const added = input.split(',').map((x) => x.trim()).filter(Boolean);
      if (!added.length) return;
      const nextSubs = [...(Array.isArray(svc.sub_types) ? svc.sub_types : []), ...added];
      try {
        await api(`/api/v1/services/${svc.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ sub_types: nextSubs, has_sub_types: true }),
        });
        showToast('Alt başlık eklendi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'remove-subtype') {
      const svc = state.services.find((s) => s.id === el.dataset.id);
      if (!svc) return;
      const target = el.dataset.subtype || '';
      const nextSubs = (Array.isArray(svc.sub_types) ? svc.sub_types : []).filter((st) => st !== target);
      try {
        await api(`/api/v1/services/${svc.id}`, {
          method: 'PATCH',
          body: JSON.stringify({ sub_types: nextSubs, has_sub_types: true }),
        });
        showToast('Alt başlık kaldırıldı.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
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
    } else if (action === 'delete-product') {
      try {
        await api(`/api/v1/products/${el.dataset.id}`, { method: 'DELETE' });
        showToast('Ürün silindi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'delete-staff') {
      try {
        await api(`/api/v1/resources/${el.dataset.id}`, { method: 'DELETE' });
        showToast('Personel silindi.');
        await loadAllData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'revoke-salon-user') {
      const deactivate = el.dataset.deactivate === '1';
      const msg = deactivate
        ? 'Bu kullanıcının oturumlarını kapatıp hesabını pasife almak istediğinize emin misiniz?'
        : 'Bu kullanıcının tüm cihazlardaki aktif oturumlarını anında sonlandırmak istediğinize emin misiniz?';
      if (!window.confirm(msg)) return;
      try {
        await api(`/api/v1/users/${el.dataset.id}/revoke`, {
          method: 'POST',
          body: JSON.stringify({ deactivate }),
        });
        showToast(deactivate ? 'Kullanıcı pasife alındı ve oturumları kapatıldı.' : 'Kullanıcının tüm aktif oturumları kapatıldı.');
        await loadOwnerSettingsData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    } else if (action === 'activate-salon-user') {
      try {
        await api(`/api/v1/users/${el.dataset.id}/activate`, { method: 'POST', body: '{}' });
        showToast('Kullanıcı tekrar aktifleştirildi.');
        await loadOwnerSettingsData();
      } catch (err) {
        showToast(err.message, 'error');
      }
    }
  });

  initTheme();
  restoreSession();
});
