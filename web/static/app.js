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
        loadCashRegisterData();
      } else if (sec === 'archive') {
        loadArchivePage();
      }
    });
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
    state.installmentFilter = 'overdue';
    state.installmentsPage.offset = 0;
    activateSection('installments');
    loadInstallmentsPage();
  });

  $('#open-new-cust-btn').addEventListener('click', () => {
    $('#customer-form').reset();
    populateStaffPicker('#new-cust-staff-select', '#new-cust-staff-manual', '', '— Belirtilmedi (Fark Etmez) —');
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
  $('#open-sale-modal-btn').addEventListener('click', openSaleModal);
  $('#open-product-sale-btn')?.addEventListener('click', openProductSaleModal);
  $('#add-product-row-btn')?.addEventListener('click', () => {
    const row = addProductSaleRow();
    row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
  $('#product-sale-items')?.addEventListener('change', (e) => {
    const row = e.target.closest('[data-prod-row]');
    if (row && e.target.matches('[data-prod-field="select"]')) {
      syncProductSaleRowUI(row);
      if (e.target.value === MANUAL_OPTION) {
        row.querySelector('[data-prod-field="manual"]')?.focus();
      }
      syncProdSplitsFromModeOrPrice();
    }
  });
  $('#product-sale-items')?.addEventListener('input', (e) => {
    if (e.target.matches('[data-prod-field="qty"], [data-prod-field="price"]')) {
      syncProdSplitsFromModeOrPrice();
    }
  });
  $('#product-sale-items')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-prod-remove]');
    if (!rmBtn) return;
    const rows = document.querySelectorAll('#product-sale-items [data-prod-row]');
    if (rows.length <= 1) return;
    rmBtn.closest('[data-prod-row]')?.remove();
    refreshProductSaleChrome();
  });
  $('#prod-pay-mode')?.addEventListener('change', syncProdSplitsFromModeOrPrice);
  $('#prod-down')?.addEventListener('input', syncProdSplitsFromModeOrPrice);
  $('#prod-inst-count')?.addEventListener('input', updateProductSalePreview);
  $('#prod-splits-list')?.addEventListener('input', syncProdDownFromSplits);
  $('#prod-splits-list')?.addEventListener('change', syncProdSplitRowsUI);
  $('#prod-splits-list')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-prod-remove-split]');
    if (!rmBtn) return;
    const rows = document.querySelectorAll('#prod-splits-list [data-prod-split-row]');
    if (rows.length <= 1) return;
    rmBtn.closest('[data-prod-split-row]')?.remove();
    syncProdDownFromSplits();
  });
  $('#prod-add-split-btn')?.addEventListener('click', () => {
    const rowEl = addProdSplitRow();
    const amtIn = rowEl?.querySelector('[data-prod-split-field="amount"]');
    if (amtIn) {
      amtIn.focus();
      amtIn.select();
    }
  });
  $('#prod-split-fill-rem-btn')?.addEventListener('click', fillProdSplitRemaining);

  $('#product-sale-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    const rows = Array.from(document.querySelectorAll('#product-sale-items [data-prod-row]'));
    if (!rows.length) return;

    try {
      const items = [];
      for (const row of rows) {
        const selVal = row.querySelector('[data-prod-field="select"]')?.value;
        let prodName = '';
        const qty = Math.max(1, Math.round(Number(row.querySelector('[data-prod-field="qty"]')?.value || 1)));
        const unitPrice = Math.round(Number(row.querySelector('[data-prod-field="price"]')?.value || 0) * 100) / 100;
        if (unitPrice <= 0) throw new Error('Her ürün için geçerli bir fiyat girin.');

        if (selVal === MANUAL_OPTION) {
          prodName = String(row.querySelector('[data-prod-field="manual"]')?.value || '').trim();
          if (!prodName) throw new Error('Lütfen ürün adını yazın.');
          // Auto-save new manual product to catalog for future quick selection
          try {
            const savedProd = await api('/api/v1/products', {
              method: 'POST',
              body: JSON.stringify({ name: prodName, default_price: unitPrice }),
            });
            if (savedProd && savedProd.id && !state.products.some((p) => p.id === savedProd.id)) {
              state.products.push(savedProd);
            }
          } catch (_) {}
        } else {
          const found = state.products.find((p) => p.id === selVal);
          prodName = found ? found.name : '';
          if (!prodName) throw new Error('Lütfen geçerli bir ürün seçin.');
        }
        items.push({ name: prodName, qty, unitPrice, lineTotal: Math.round(qty * unitPrice * 100) / 100 });
      }

      const totalAmount = Math.round(items.reduce((acc, it) => acc + it.lineTotal, 0) * 100) / 100;
      const descItems = items.map((it) => (it.qty > 1 ? `${it.name} × ${it.qty}` : it.name));
      const description = `Ürün: ${descItems.join(' + ')}`;

      const mode = $('#prod-pay-mode').value || 'cash_full';
      const { splits: rawProdSplits, total: prodSplitsTotal } = readProdSplits();
      const fallbackMethod = $('#prod-splits-list [data-prod-split-field="method"]')?.value || 'cash';
      const userNote = ($('#prod-note')?.value || '').trim();
      let downPayment = totalAmount;
      let installmentCount = 0;
      let firstDue = todayISO();
      let splits = [];

      if (mode === 'cash_full') {
        if (rawProdSplits.length > 0 && Math.abs(prodSplitsTotal - totalAmount) > 0.01) {
          throw new Error(`Parçalı ödeme toplamı (${formatMoney(prodSplitsTotal)}) ürün toplamına (${formatMoney(totalAmount)}) eşit olmalıdır.`);
        }
        splits = rawProdSplits.length > 0 ? rawProdSplits : [{ method: fallbackMethod, amount: totalAmount }];
      } else {
        const downInput = Math.max(0, Math.round(Number($('#prod-down')?.value || 0) * 100) / 100);
        downPayment = prodSplitsTotal > 0 ? prodSplitsTotal : downInput;
        if (downPayment > totalAmount + 0.001) {
          throw new Error('Peşinat toplam tutardan fazla olamaz.');
        }
        installmentCount = downPayment >= totalAmount - 0.001 ? 0 : Math.max(1, Number($('#prod-inst-count')?.value || 1));
        firstDue = $('#prod-first-due')?.value || todayISO(30);
        if (downPayment > 0) {
          splits = rawProdSplits.length > 0 ? rawProdSplits : [{ method: fallbackMethod, amount: downPayment }];
        }
      }

      let receipt = { name: '', data: '' };
      const recFile = $('#prod-receipt-file')?.files?.[0];
      if (splits.length > 0 && recFile) {
        receipt = await prepareReceiptAttachment(recFile);
      }

      const note = userNote ? `${description} — ${userNote}` : description;
      await api('/api/v1/finance/receivables', {
        method: 'POST',
        body: JSON.stringify({
          customer_id: state.selectedCustomerId,
          description,
          total_amount: totalAmount,
          down_payment: downPayment,
          installment_count: installmentCount,
          first_due_date: firstDue,
          interval_days: 30,
          initial_splits: splits,
          note,
          receipt_name: receipt.name,
          receipt_data: receipt.data,
        }),
      });

      $('#product-sale-modal').classList.add('hidden');
      await loadAllData();
      if (state.selectedCustomerId) {
        await renderCustomerDetail(state.selectedCustomerId);
      }
      const splitMsg = splits.length > 1 ? ` (${splits.length} yöntemle parçalı)` : '';
      showToast(mode === 'cash_full' ? `Ürün satışı (${formatMoney(totalAmount)})${splitMsg} peşin kaydedildi.` : `Ürün satışı (${formatMoney(totalAmount)})${splitMsg} kaydedildi.`);
    } catch (err) {
      showToast(err.message, 'error');
    }
  });
  $('#add-sale-item-btn').addEventListener('click', () => {
    const row = addSaleItemRow(6, 0);
    row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
  $('#add-sale-product-btn')?.addEventListener('click', () => {
    const row = addSaleProductRow();
    if (row) row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
  $('#sale-products-list')?.addEventListener('change', (e) => {
    const row = e.target.closest('[data-prod-row]');
    if (row && e.target.matches('[data-prod-field="select"]')) {
      syncProductSaleRowUI(row);
      if (e.target.value === MANUAL_OPTION) {
        row.querySelector('[data-prod-field="manual"]')?.focus();
      }
      updateSalePreview();
    }
  });
  $('#sale-products-list')?.addEventListener('input', (e) => {
    if (e.target.matches('[data-prod-field="qty"], [data-prod-field="price"]')) {
      updateSalePreview();
    }
  });
  $('#sale-products-list')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-prod-remove]');
    if (!rmBtn) return;
    rmBtn.closest('[data-prod-row]')?.remove();
    refreshSaleProductsChrome();
  });

  $('#sale-items-list').addEventListener('change', (e) => {
    const row = e.target.closest('[data-sale-item]');
    if (!row) return;
    if (e.target.matches('[data-sale-field="service"]')) {
      syncSaleItemRowUI(row);
      if (e.target.value === MANUAL_OPTION) {
        row.querySelector('[data-sale-field="manual-service"]')?.focus();
      }
      updateSalePreview();
    } else if (e.target.matches('[data-sale-subtype-cb], [data-sale-field="split-subtypes"]')) {
      syncSaleItemSubTypeRows(row);
    }
  });

  $('#sale-items-list').addEventListener('input', (e) => {
    if (e.target.matches('[data-sale-field="price"], [data-sale-field="sessions"], [data-sub-price], [data-sub-sessions]')) {
      updateSalePreview();
    }
  });

  $('#sale-items-list').addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && e.target.matches('[data-sale-add-subtype-input]')) {
      e.preventDefault();
      const row = e.target.closest('[data-sale-item]');
      if (row && e.target.value.trim()) {
        addCustomSubTypesToRow(row, e.target.value);
        e.target.value = '';
      }
    }
  });

  $('#sale-items-list').addEventListener('click', (e) => {
    const addSubBtn = e.target.closest('[data-sale-add-subtype-btn]');
    if (addSubBtn) {
      const row = addSubBtn.closest('[data-sale-item]');
      const inp = row && row.querySelector('[data-sale-add-subtype-input]');
      if (row && inp && inp.value.trim()) {
        addCustomSubTypesToRow(row, inp.value);
        inp.value = '';
        inp.focus();
      }
      return;
    }
    const rmBtn = e.target.closest('[data-sale-remove-item]');
    if (!rmBtn) return;
    const rows = document.querySelectorAll('#sale-items-list [data-sale-item]');
    if (rows.length <= 1) return;
    rmBtn.closest('[data-sale-item]')?.remove();
    refreshSaleItemsChrome();
  });

  $('#sale-down').addEventListener('input', syncSaleSplitsFromDownInput);
  $('#sale-inst-count').addEventListener('input', updateSalePreview);
  $('#sale-splits-list')?.addEventListener('input', syncDownInputFromSaleSplits);
  $('#sale-splits-list')?.addEventListener('change', syncSaleSplitRowsUI);
  $('#sale-splits-list')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-sale-remove-split]');
    if (!rmBtn) return;
    const rows = document.querySelectorAll('#sale-splits-list [data-sale-split-row]');
    if (rows.length <= 1) return;
    rmBtn.closest('[data-sale-split-row]')?.remove();
    syncDownInputFromSaleSplits();
  });
  $('#sale-add-split-btn')?.addEventListener('click', () => {
    const rowEl = addSaleSplitRow();
    const amtIn = rowEl?.querySelector('[data-sale-split-field="amount"]');
    if (amtIn) {
      amtIn.focus();
      amtIn.select();
    }
  });
  $('#sale-split-fill-rem-btn')?.addEventListener('click', fillSaleSplitRemaining);

  $('#customer-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      const preferredStaff = await resolveStaffPickerValue('#new-cust-staff-select', '#new-cust-staff-manual');
      const payload = {
        full_name: String(fd.get('full_name') || '').trim(),
        phone: normalizePhoneE164(fd.get('phone')),
        skin_type_notes: String(fd.get('skin_type_notes') || '').trim(),
        preferred_staff_name: preferredStaff,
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

  $('#sale-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    const itemRows = Array.from(document.querySelectorAll('#sale-items-list [data-sale-item]'));
    if (!itemRows.length) {
      showToast('En az bir hizmet eklemelisiniz.', 'error');
      return;
    }

    const { splits: rawSaleSplits, total: saleSplitsTotal } = readSaleSplits();
    const downInputVal = Math.max(0, Math.round(Number($('#sale-down').value || 0) * 100) / 100);
    const down = saleSplitsTotal > 0 ? saleSplitsTotal : downInputVal;
    const instCount = Number($('#sale-inst-count').value || 0);
    const firstDue = $('#sale-first-due').value || todayISO(30);

    try {
      const resolvedItems = [];
      for (const row of itemRows) {
        // If user typed a sub-type in the inline input and forgot to click "+ Ekle", auto-add it cleanly!
        const pendingSubInput = row.querySelector('[data-sale-add-subtype-input]');
        if (pendingSubInput && pendingSubInput.value.trim()) {
          addCustomSubTypesToRow(row, pendingSubInput.value);
          pendingSubInput.value = '';
        }

        const zones = Array.from(row.querySelectorAll('[data-sale-zones-list] input[type="checkbox"]:checked')).map((b) => b.value);
        const checkedSubTypes = getCheckedSubTypes(row);
        const serviceId = await resolveServiceWithSubTypes({
          serviceVal: row.querySelector('[data-sale-field="service"]').value,
          manualServiceName: row.querySelector('[data-sale-field="manual-service"]')?.value,
          subTypesToSave: checkedSubTypes,
          hasZones: zones.length > 0,
        });

        if (isRowSplitSubTypesActive(row)) {
          const subRows = Array.from(row.querySelectorAll('[data-subtype-row]'));
          for (const sr of subRows) {
            const stName = sr.dataset.subtypeRow || '';
            const stSess = Number(sr.querySelector('[data-sub-sessions]')?.value || 0);
            const stPrice = Math.max(0, Number(sr.querySelector('[data-sub-price]')?.value || 0));
            if (stSess <= 0) {
              throw new Error(`"${stName}" için seans sayısı en az 1 olmalıdır.`);
            }
            resolvedItems.push({
              service_id: serviceId,
              sub_type: stName,
              total_sessions: stSess,
              package_price: stPrice,
              zone_names: zones,
            });
          }
        } else {
          const totalSessions = Number(row.querySelector('[data-sale-field="sessions"]')?.value || 0);
          const itemPrice = Math.max(0, Number(row.querySelector('[data-sale-field="price"]')?.value || 0));
          if (totalSessions <= 0) {
            throw new Error('Her hizmet için seans sayısı en az 1 olmalıdır.');
          }
          resolvedItems.push({
            service_id: serviceId,
            sub_type: checkedSubTypes.join(', '),
            total_sessions: totalSessions,
            package_price: itemPrice,
            zone_names: zones,
          });
        }
      }

      const resolvedProducts = [];
      const saleProdRows = Array.from(document.querySelectorAll('#sale-products-list [data-prod-row]'));
      for (const pr of saleProdRows) {
        const selVal = pr.querySelector('[data-prod-field="select"]')?.value;
        const qty = Math.max(1, Math.round(Number(pr.querySelector('[data-prod-field="qty"]')?.value || 1)));
        const unitPrice = Math.max(0, Math.round(Number(pr.querySelector('[data-prod-field="price"]')?.value || 0) * 100) / 100);
        let prodName = '';
        if (selVal === MANUAL_OPTION) {
          prodName = String(pr.querySelector('[data-prod-field="manual"]')?.value || '').trim();
          if (!prodName) throw new Error('Pakete eklenen ürün için ürün adı yazmalısınız.');
          try {
            const savedProd = await api('/api/v1/products', {
              method: 'POST',
              body: JSON.stringify({ name: prodName, default_price: unitPrice }),
            });
            if (savedProd && savedProd.id && !state.products.some((p) => p.id === savedProd.id)) {
              state.products.push(savedProd);
            }
          } catch (_) {}
        } else {
          const found = state.products.find((p) => p.id === selVal);
          prodName = found ? found.name : '';
          if (!prodName) throw new Error('Lütfen geçerli bir ürün seçin.');
        }
        resolvedProducts.push({
          name: prodName,
          qty,
          unit_price: unitPrice,
          total_price: Math.round(qty * unitPrice * 100) / 100,
        });
      }

      const servicesTotal = resolvedItems.reduce((acc, it) => acc + it.package_price, 0);
      const productsTotal = resolvedProducts.reduce((acc, it) => acc + it.total_price, 0);
      const totalPrice = Math.round((servicesTotal + productsTotal) * 100) / 100;
      if (totalPrice > 0 && down > totalPrice + 0.001) {
        throw new Error('Peşinat toplam paket ücretinden fazla olamaz.');
      }

      const assignedStaff = await resolveStaffPickerValue('#sale-staff-select', '#sale-staff-manual');

      let createdRec = null;
      let createdPkgsDirect = [];
      let usedSplitCount = 0;
      if (totalPrice > 0) {
        let splits = [];
        if (down > 0) {
          splits = rawSaleSplits.length > 0
            ? rawSaleSplits
            : [{ method: $('#sale-splits-list [data-sale-split-field="method"]')?.value || 'cash', amount: down }];
        }
        usedSplitCount = splits.length;
        let receipt = { name: '', data: '' };
        const saleFile = $('#sale-receipt-file')?.files?.[0];
        if (down > 0 && saleFile) {
          receipt = await prepareReceiptAttachment(saleFile);
        }
        createdRec = await api('/api/v1/finance/package-sales', {
          method: 'POST',
          body: JSON.stringify({
            customer_id: state.selectedCustomerId,
            assigned_staff_name: assignedStaff,
            items: resolvedItems,
            product_items: resolvedProducts,
            package_price: totalPrice,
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
        const freeBundleId = resolvedItems.length > 1 && window.crypto && window.crypto.randomUUID
          ? window.crypto.randomUUID()
          : null;
        for (const it of resolvedItems) {
          const p = await api('/api/v1/packages', {
            method: 'POST',
            body: JSON.stringify({
              customer_id: state.selectedCustomerId,
              service_id: it.service_id,
              sub_type: it.sub_type,
              bundle_id: freeBundleId || undefined,
              total_sessions: it.total_sessions,
              package_price: 0,
              zone_names: it.zone_names,
              assigned_staff_name: assignedStaff,
            }),
          });
          if (p) createdPkgsDirect.push(p);
        }
      }
      $('#sale-modal').classList.add('hidden');
      await loadAllData();

      let targetPkgs = createdPkgsDirect;
      if (!targetPkgs.length && createdRec) {
        if (Array.isArray(createdRec.package_ids) && createdRec.package_ids.length) {
          const idSet = new Set(createdRec.package_ids);
          targetPkgs = state.packages.filter((p) => idSet.has(p.id));
        } else if (createdRec.bundle_id) {
          targetPkgs = state.packages.filter((p) => p.bundle_id === createdRec.bundle_id);
        } else if (createdRec.package_id) {
          targetPkgs = state.packages.filter((p) => p.id === createdRec.package_id);
        }
      }
      const targetRec = createdRec
        ? (state.receivables.find((r) => r.id === createdRec.id) || createdRec)
        : null;

      const formCount = await autoCreateFormsForBundle(
        state.selectedCustomerId, targetPkgs, targetRec, totalPrice > 0
      );
      if (state.selectedCustomerId) {
        await renderCustomerDetail(state.selectedCustomerId);
      }
      const splitSuffix = usedSplitCount > 1 ? ` (${usedSplitCount} yöntemli parçalı peşinat ile)` : '';
      if (formCount > 0) {
        showToast(`${resolvedItems.length > 1 ? resolvedItems.length + ' hizmetli paket' : 'Paket'}, taksit planı${splitSuffix} ve ${formCount} ilgili form oluşturuldu.`);
      } else {
        showToast(`Paket ve taksit planı${splitSuffix} kaydedildi.`);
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
      const staffName = await resolveStaffPickerValue('#use-session-staff-select', '#use-session-staff-manual');
      const nextWrap = $('#use-session-next-staff-wrap');
      const showNext = Boolean(nextWrap && !nextWrap.classList.contains('hidden'));
      const nextSessionStaff = showNext
        ? await resolveStaffPickerValue('#use-session-next-staff-select', '#use-session-next-staff-manual')
        : '';
      const nextSessionDate = showNext ? String($('#use-session-next-date')?.value || '').trim() : '';
      const nextSessionTime = showNext ? String($('#use-session-next-time')?.value || '').trim() : '';
      if (showNext && nextSessionDate && nextSessionTime && typeof runModalConflictCheck === 'function') {
        const conflict = await runModalConflictCheck('use-session');
        if (!confirmSessionConflictIfAny(conflict)) return;
      }
      const res = await api(`/api/v1/packages/${pkgId}/use-session`, {
        method: 'POST',
        body: JSON.stringify({
          note,
          staff_name: staffName,
          next_session_staff_name: nextSessionStaff,
          next_session_date: nextSessionDate,
          next_session_time: nextSessionTime,
        }),
      });
      $('#use-session-modal').classList.add('hidden');
      const msg = staffName ? `${res.session_no}. seans (${staffName}) işlendi.` : `${res.session_no}. seans işlendi.`;
      showToast(nextSessionStaff || nextSessionDate ? `${msg} Sonraki seans planlandı.` : msg);
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#next-staff-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const pkgId = $('#next-staff-pkg-id').value;
    if (!pkgId) return;
    try {
      const nextStaff = await resolveStaffPickerValue('#next-staff-select', '#next-staff-manual');
      const nextDate = String($('#next-staff-date')?.value || '').trim();
      const nextTime = String($('#next-staff-time')?.value || '').trim();
      const nextNote = String($('#next-staff-note')?.value || '').trim();
      if (nextDate && nextTime && typeof runModalConflictCheck === 'function') {
        const conflict = await runModalConflictCheck('next-staff');
        if (!confirmSessionConflictIfAny(conflict)) return;
      }
      await api(`/api/v1/packages/${pkgId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          next_session_staff_name: nextStaff,
          next_session_date: nextDate,
          next_session_time: nextTime,
          next_session_note: nextNote,
        }),
      });
      $('#next-staff-modal').classList.add('hidden');
      showToast('Sonraki seans planlaması kaydedildi.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#pay-splits-list')?.addEventListener('input', updatePayPreview);
  $('#pay-splits-list')?.addEventListener('change', updatePayPreview);
  $('#pay-splits-list')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-pay-remove-split]');
    if (!rmBtn) return;
    const rows = document.querySelectorAll('#pay-splits-list [data-pay-split-row]');
    if (rows.length <= 1) return;
    rmBtn.closest('[data-pay-split-row]')?.remove();
    syncPaySplitRowsUI();
  });
  $('#pay-add-split-btn')?.addEventListener('click', () => {
    const rowEl = addPaySplitRow();
    const amtIn = rowEl?.querySelector('[data-pay-field="amount"]');
    if (amtIn) {
      amtIn.focus();
      amtIn.select();
    }
  });
  $('#pay-fill-inst-btn').addEventListener('click', () => {
    if (!state.payCtx) return;
    fillPaySplitsTarget(state.payCtx.instRemaining);
  });
  $('#pay-fill-all-btn').addEventListener('click', () => {
    if (!state.payCtx) return;
    fillPaySplitsTarget(state.payCtx.recRemaining);
  });

  $('#pay-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const recId = $('#pay-receivable-id').value;
    const { splits, total } = readPaySplits();
    if (!splits.length || total <= 0) {
      showToast('Lütfen en az bir geçerli ödeme tutarı girin.', 'error');
      return;
    }
    const recRem = Number((state.payCtx && state.payCtx.recRemaining) || 0);
    if (recRem > 0 && total > recRem + 0.01) {
      showToast(`Girilen toplam tutar (${formatMoney(total)}) kalan borçtan (${formatMoney(recRem)}) fazla olamaz.`, 'error');
      return;
    }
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
          splits,
          receipt_name: receipt.name,
          receipt_data: receipt.data,
        }),
      });
      $('#pay-modal').classList.add('hidden');
      showToast(splits.length > 1
        ? `${formatMoney(total)} parçalı ödeme (${splits.length} yöntem) kaydedildi.`
        : `${formatMoney(total)} ödeme kaydedildi.`);
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#undo-payment-btn').addEventListener('click', async () => {
    const txId = $('#refund-pay-tx-id').value;
    if (!txId) return;
    if (!window.confirm('Bu ödemeyi tamamen geri alıp (silip) ilgili taksiti tekrar açık hale getirmek istediğinize emin misiniz?')) return;
    try {
      await api(`/api/v1/finance/payments/${txId}`, { method: 'DELETE' });
      $('#refund-payment-modal').classList.add('hidden');
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
      showToast('Ödeme geri alındı ve taksit tekrar açıldı.');
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#refund-payment-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const txId = $('#refund-pay-tx-id').value;
    const amount = Number($('#refund-pay-amount').value || 0);
    const method = $('#refund-pay-method').value || 'cash';
    const note = $('#refund-pay-note').value.trim();
    if (!txId || amount <= 0) return;
    try {
      await api(`/api/v1/finance/payments/${txId}/refund`, {
        method: 'POST',
        body: JSON.stringify({ amount, method, note }),
      });
      $('#refund-payment-modal').classList.add('hidden');
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
      showToast(`${formatMoney(amount)} iade kaydedildi ve taksitler güncellendi.`);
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
    try {
      await api('/api/v1/products', {
        method: 'POST',
        body: JSON.stringify({
          name: String(fd.get('name') || '').trim(),
          default_price: Number(fd.get('default_price') || 0),
        }),
      });
      e.target.reset();
      showToast('Ürün eklendi.');
      await loadAllData();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#do-print-btn').addEventListener('click', () => window.print());
  $('#print-combined-makbuz-btn')?.addEventListener('click', () => openCombinedCustomerMakbuz(null));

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

  $('#add-edit-bundle-item-btn').addEventListener('click', () => {
    const row = addEditBundleRow(null);
    row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });

  $('#edit-bundle-items-list').addEventListener('change', (e) => {
    const row = e.target.closest('[data-eb-item]');
    if (!row) return;
    if (e.target.matches('[data-eb-field="service"]')) {
      syncEditBundleRowUI(row, '', []);
      if (e.target.value === MANUAL_OPTION) {
        row.querySelector('[data-eb-field="manual-service"]')?.focus();
      }
    }
  });

  $('#edit-bundle-items-list').addEventListener('input', (e) => {
    if (e.target.matches('[data-eb-field="price"]')) {
      refreshEditBundleChrome();
    }
  });

  $('#edit-bundle-items-list').addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && e.target.matches('[data-eb-add-subtype-input]')) {
      e.preventDefault();
      const row = e.target.closest('[data-eb-item]');
      if (row && e.target.value.trim()) {
        const listEl = row.querySelector('[data-eb-subtypes-list]');
        e.target.value.split(',').map((x) => x.trim()).filter(Boolean).forEach((nm) => {
          const lbl = document.createElement('label');
          lbl.className = 'zone-chip';
          lbl.innerHTML = `<input type="checkbox" data-eb-subtype-cb value="${escapeHTML(nm)}" checked /><span>${escapeHTML(nm)}</span>`;
          listEl.appendChild(lbl);
        });
        e.target.value = '';
      }
    }
  });

  $('#edit-bundle-items-list').addEventListener('click', (e) => {
    const addBtn = e.target.closest('[data-eb-add-subtype-btn]');
    if (addBtn) {
      const row = addBtn.closest('[data-eb-item]');
      const inp = row && row.querySelector('[data-eb-add-subtype-input]');
      if (row && inp && inp.value.trim()) {
        const listEl = row.querySelector('[data-eb-subtypes-list]');
        inp.value.split(',').map((x) => x.trim()).filter(Boolean).forEach((nm) => {
          const lbl = document.createElement('label');
          lbl.className = 'zone-chip';
          lbl.innerHTML = `<input type="checkbox" data-eb-subtype-cb value="${escapeHTML(nm)}" checked /><span>${escapeHTML(nm)}</span>`;
          listEl.appendChild(lbl);
        });
        inp.value = '';
        inp.focus();
      }
      return;
    }
    const rmBtn = e.target.closest('[data-eb-remove-item]');
    if (!rmBtn) return;
    const rows = document.querySelectorAll('#edit-bundle-items-list [data-eb-item]');
    if (rows.length <= 1) return;
    rmBtn.closest('[data-eb-item]')?.remove();
    refreshEditBundleChrome();
  });

  const collectProductRows = async (containerSelector) => {
    const resolved = [];
    const prodRows = Array.from(document.querySelectorAll(`${containerSelector} [data-prod-row]`));
    for (const pr of prodRows) {
      const selVal = pr.querySelector('[data-prod-field="select"]')?.value;
      const qty = Math.max(1, Math.round(Number(pr.querySelector('[data-prod-field="qty"]')?.value || 1)));
      const unitPrice = Math.max(0, Math.round(Number(pr.querySelector('[data-prod-field="price"]')?.value || 0) * 100) / 100);
      let prodName = '';
      if (selVal === MANUAL_OPTION) {
        prodName = String(pr.querySelector('[data-prod-field="manual"]')?.value || '').trim();
        if (!prodName) throw new Error('Pakete eklenen ürün için ürün adı yazmalısınız.');
        try {
          const savedProd = await api('/api/v1/products', {
            method: 'POST',
            body: JSON.stringify({ name: prodName, default_price: unitPrice }),
          });
          if (savedProd && savedProd.id && !state.products.some((p) => p.id === savedProd.id)) {
            state.products.push(savedProd);
          }
        } catch (_) {}
      } else {
        const found = state.products.find((p) => p.id === selVal);
        prodName = found ? found.name : '';
        if (!prodName) throw new Error('Lütfen geçerli bir ürün seçin.');
      }
      resolved.push({
        name: prodName,
        qty,
        unit_price: unitPrice,
        total_price: Math.round(qty * unitPrice * 100) / 100,
      });
    }
    return resolved;
  };

  $('#add-edit-bundle-product-btn')?.addEventListener('click', () => {
    const row = addPrefilledProductRowInto('#edit-bundle-products-list', null);
    refreshEditBundleChrome();
    if (row) row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
  $('#edit-bundle-products-list')?.addEventListener('change', (e) => {
    const row = e.target.closest('[data-prod-row]');
    if (row && e.target.matches('[data-prod-field="select"]')) {
      syncProductSaleRowUI(row);
      if (e.target.value === MANUAL_OPTION) row.querySelector('[data-prod-field="manual"]')?.focus();
      refreshEditBundleChrome();
    }
  });
  $('#edit-bundle-products-list')?.addEventListener('input', (e) => {
    if (e.target.matches('[data-prod-field="qty"], [data-prod-field="price"]')) {
      refreshEditBundleChrome();
    }
  });
  $('#edit-bundle-products-list')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-prod-remove]');
    if (!rmBtn) return;
    rmBtn.closest('[data-prod-row]')?.remove();
    refreshEditBundleChrome();
  });

  $('#add-edit-pkg-product-btn')?.addEventListener('click', () => {
    const row = addPrefilledProductRowInto('#edit-pkg-products-list', null);
    refreshEditPkgProductsChrome();
    if (row) row.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
  });
  $('#edit-pkg-products-list')?.addEventListener('change', (e) => {
    const row = e.target.closest('[data-prod-row]');
    if (row && e.target.matches('[data-prod-field="select"]')) {
      syncProductSaleRowUI(row);
      if (e.target.value === MANUAL_OPTION) row.querySelector('[data-prod-field="manual"]')?.focus();
      refreshEditPkgProductsChrome();
    }
  });
  $('#edit-pkg-products-list')?.addEventListener('input', (e) => {
    if (e.target.matches('[data-prod-field="qty"], [data-prod-field="price"]')) {
      refreshEditPkgProductsChrome();
    }
  });
  $('#edit-pkg-products-list')?.addEventListener('click', (e) => {
    const rmBtn = e.target.closest('[data-prod-remove]');
    if (!rmBtn) return;
    rmBtn.closest('[data-prod-row]')?.remove();
    refreshEditPkgProductsChrome();
  });
  $('#edit-pkg-price')?.addEventListener('input', refreshEditPkgProductsChrome);

  $('#edit-bundle-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const bundleId = $('#edit-bundle-id').value;
    const rows = Array.from(document.querySelectorAll('#edit-bundle-items-list [data-eb-item]'));
    if (!bundleId || !rows.length) return;

    try {
      const items = [];
      for (let i = 0; i < rows.length; i++) {
        const row = rows[i];
        const pendingSub = row.querySelector('[data-eb-add-subtype-input]');
        if (pendingSub && pendingSub.value.trim()) {
          const listEl = row.querySelector('[data-eb-subtypes-list]');
          pendingSub.value.split(',').map((x) => x.trim()).filter(Boolean).forEach((nm) => {
            const lbl = document.createElement('label');
            lbl.className = 'zone-chip';
            lbl.innerHTML = `<input type="checkbox" data-eb-subtype-cb value="${escapeHTML(nm)}" checked /><span>${escapeHTML(nm)}</span>`;
            listEl.appendChild(lbl);
          });
          pendingSub.value = '';
        }

        const total = Number(row.querySelector('[data-eb-field="total"]')?.value || 0);
        const rem = Number(row.querySelector('[data-eb-field="remaining"]')?.value || 0);
        const price = Math.max(0, Number(row.querySelector('[data-eb-field="price"]')?.value || 0));
        if (total <= 0) throw new Error(`${i + 1}. hizmette toplam seans en az 1 olmalıdır.`);
        if (rem < 0 || rem > total) throw new Error(`${i + 1}. hizmette kalan seans toplam seanstan büyük olamaz.`);

        const zones = Array.from(row.querySelectorAll('[data-eb-zones-list] input[type="checkbox"]:checked')).map((b) => b.value);
        const checkedSubs = Array.from(row.querySelectorAll('[data-eb-subtype-cb]:checked')).map((b) => b.value);
        const serviceId = await resolveServiceWithSubTypes({
          serviceVal: row.querySelector('[data-eb-field="service"]').value,
          manualServiceName: row.querySelector('[data-eb-field="manual-service"]')?.value,
          subTypesToSave: checkedSubs,
          hasZones: zones.length > 0,
        });

        const itemPayload = {
          service_id: serviceId,
          sub_type: checkedSubs.join(', '),
          zone_names: zones,
          total_sessions: total,
          remaining_sessions: rem,
          package_price: price,
        };
        if (row.dataset.pkgId) {
          itemPayload.id = row.dataset.pkgId;
        }
        items.push(itemPayload);
      }

      const resolvedProducts = await collectProductRows('#edit-bundle-products-list');
      const assignedStaff = await resolveStaffPickerValue('#edit-bundle-staff-select', '#edit-bundle-staff-manual');
      await api(`/api/v1/packages/bundles/${bundleId}`, {
        method: 'PUT',
        body: JSON.stringify({
          items,
          assigned_staff_name: assignedStaff,
          has_product_items: true,
          product_items: resolvedProducts,
        }),
      });
      $('#edit-bundle-modal').classList.add('hidden');
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
      showToast('Paket, taksitler ve sözleşmeler güncellendi.');
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#edit-pkg-service').addEventListener('change', (e) => {
    renderEditPkgSubTypes(e.target.value, '');
    renderEditPkgZones(e.target.value, []);
    if (e.target.value === MANUAL_OPTION) {
      $('#edit-pkg-manual-service').focus();
    }
  });
  $('#edit-pkg-subtype').addEventListener('change', (e) => {
    const customEl = $('#edit-pkg-subtype-custom');
    const show = e.target.value === MANUAL_OPTION;
    customEl.classList.toggle('hidden', !show);
    if (show) customEl.focus();
    else customEl.value = '';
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
      const { serviceId, subType } = await resolveServiceAndSubType({
        serviceVal: $('#edit-pkg-service').value,
        manualServiceName: $('#edit-pkg-manual-service').value,
        manualSubType: $('#edit-pkg-manual-subtype').value,
        subTypeSelectVal: $('#edit-pkg-subtype')?.value,
        subTypeCustomVal: $('#edit-pkg-subtype-custom')?.value,
        hasZones: zones.length > 0,
      });
      const resolvedProducts = await collectProductRows('#edit-pkg-products-list');
      const assignedStaff = await resolveStaffPickerValue('#edit-pkg-staff-select', '#edit-pkg-staff-manual');
      await api(`/api/v1/packages/${pkgId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          service_id: serviceId,
          sub_type: subType,
          zone_names: zones,
          has_zone_names: true,
          total_sessions: total,
          remaining_sessions: rem,
          package_price: Number($('#edit-pkg-price').value || 0),
          assigned_staff_name: assignedStaff,
          has_product_items: true,
          product_items: resolvedProducts,
        }),
      });
      $('#edit-package-modal').classList.add('hidden');
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
      showToast('Paket ve ilgili sözleşme/form bilgileri güncellendi.');
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#edit-session-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    const custId = $('#edit-sess-cust-id')?.value || state.selectedCustomerId;
    if (!custId) return;
    const eventId = $('#edit-sess-id').value;
    try {
      const staffName = await resolveStaffPickerValue('#edit-sess-staff-select', '#edit-sess-staff-manual');
      await api(`/api/v1/customers/${custId}/sessions/${eventId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          session_date: $('#edit-sess-date').value,
          staff_name: staffName,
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
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
      showToast('Taksit güncellendi.');
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#edit-customer-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    const fd = new FormData(e.target);
    try {
      const preferredStaff = await resolveStaffPickerValue('#edit-cust-staff-select', '#edit-cust-staff-manual');
      await api(`/api/v1/customers/${state.selectedCustomerId}`, {
        method: 'PATCH',
        body: JSON.stringify({
          full_name: String(fd.get('full_name') || '').trim(),
          phone: normalizePhoneE164(fd.get('phone')),
          address: String(fd.get('address') || '').trim(),
          skin_type_notes: String(fd.get('skin_type_notes') || '').trim(),
          hair_type: String(fd.get('hair_type') || '').trim(),
          skin_concern: String(fd.get('skin_concern') || '').trim(),
          preferred_staff_name: preferredStaff,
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

  function computeQuickDateRange(preset) {
    const fmt = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    const now = new Date();
    const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
    if (preset === 'today') {
      const s = fmt(today);
      return [s, s];
    }
    if (preset === 'tomorrow') {
      const d = new Date(today);
      d.setDate(d.getDate() + 1);
      const s = fmt(d);
      return [s, s];
    }
    if (preset === 'yesterday') {
      const d = new Date(today);
      d.setDate(d.getDate() - 1);
      const s = fmt(d);
      return [s, s];
    }
    if (preset === 'week') {
      const dow = (today.getDay() + 6) % 7; // Monday = 0
      const start = new Date(today);
      start.setDate(start.getDate() - dow);
      const end = new Date(start);
      end.setDate(end.getDate() + 6);
      return [fmt(start), fmt(end)];
    }
    if (preset === 'month') {
      const start = new Date(today.getFullYear(), today.getMonth(), 1);
      const end = new Date(today.getFullYear(), today.getMonth() + 1, 0);
      return [fmt(start), fmt(end)];
    }
    return ['', ''];
  }

  // Cash Register Controls
  document.querySelectorAll('[data-cash-preset]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const preset = btn.dataset.cashPreset || 'today';
      const [from, to] = computeQuickDateRange(preset);
      state.cashPreset = preset;
      state.cashFrom = from;
      state.cashTo = to;
      loadCashRegisterData();
    });
  });
  $('#cash-date-from')?.addEventListener('change', (e) => {
    state.cashFrom = e.target.value || todayISO();
    if (state.cashTo && state.cashTo < state.cashFrom) state.cashTo = state.cashFrom;
    state.cashPreset = '';
    loadCashRegisterData();
  });
  $('#cash-date-to')?.addEventListener('change', (e) => {
    state.cashTo = e.target.value || todayISO();
    if (state.cashFrom && state.cashFrom > state.cashTo) state.cashFrom = state.cashTo;
    state.cashPreset = '';
    loadCashRegisterData();
  });
  $('#cash-tx-search')?.addEventListener('input', (e) => {
    state.cashTxSearch = e.target.value || '';
    renderCashRegisterTab();
  });
  $('#cash-tx-filter')?.addEventListener('change', (e) => {
    state.cashTxFilter = e.target.value || 'all';
    renderCashRegisterTab();
  });
  $('#cash-print-btn')?.addEventListener('click', printCashRegisterReport);

  // Package Lifecycle Forms: Freeze, Transfer, Settle-Cancel
  $('#freeze-reason-select')?.addEventListener('change', (e) => {
    const isOther = e.target.value === '__other__';
    const customEl = $('#freeze-reason-custom');
    if (customEl) {
      customEl.classList.toggle('hidden', !isOther);
      customEl.required = isOther;
      if (isOther) customEl.focus();
    }
  });
  $('#freeze-package-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const pkgId = $('#freeze-pkg-id').value;
    const selVal = $('#freeze-reason-select').value;
    const reason = selVal === '__other__' ? ($('#freeze-reason-custom').value || '').trim() : selVal;
    if (!reason) {
      showToast('Lütfen dondurma sebebini yazın.', 'error');
      return;
    }
    try {
      await api(`/api/v1/packages/${pkgId}/freeze`, {
        method: 'POST',
        body: JSON.stringify({
          reason,
          frozen_until: $('#freeze-until').value || '',
          note: ($('#freeze-note').value || '').trim(),
        }),
      });
      $('#freeze-package-modal').classList.add('hidden');
      showToast('Paket donduruldu.');
      await loadAllData();
      if (state.selectedCustomerId) {
        await renderCustomerDetail(state.selectedCustomerId);
      }
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#transfer-cust-search')?.addEventListener('input', (e) => {
    const pkgId = $('#transfer-pkg-id').value;
    const pkg = (state.packages || []).find((p) => p.id === pkgId);
    renderTransferCustomerOptions(e.target.value, pkg ? pkg.customer_id : '');
  });
  $('#transfer-package-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const pkgId = $('#transfer-pkg-id').value;
    const targetCustId = $('#transfer-target-customer').value || null;
    const targetSvcId = $('#transfer-target-service').value || null;
    if (!targetCustId && !targetSvcId) {
      showToast('Hedef müşteri veya hedef hizmetten en az birini seçmelisiniz.', 'error');
      return;
    }
    const sessionsCount = Number($('#transfer-sessions-count').value || 0);
    const priceDiff = Math.max(0, Number($('#transfer-price-diff').value || 0));
    const note = ($('#transfer-note').value || '').trim();
    try {
      await api(`/api/v1/packages/${pkgId}/transfer`, {
        method: 'POST',
        body: JSON.stringify({
          target_customer_id: targetCustId || undefined,
          target_service_id: targetSvcId || undefined,
          sessions_to_transfer: sessionsCount,
          price_difference: priceDiff,
          note,
        }),
      });
      $('#transfer-package-modal').classList.add('hidden');
      showToast('Paket devri başarıyla tamamlandı.');
      await loadAllData();
      if (state.selectedCustomerId) {
        await renderCustomerDetail(state.selectedCustomerId);
      }
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#settle-unit-price')?.addEventListener('input', (e) => {
    const pkgId = $('#settle-pkg-id').value;
    if (!pkgId) return;
    clearTimeout(settlePreviewTimer);
    settlePreviewTimer = setTimeout(() => {
      refreshSettleCancelPreview(pkgId, e.target.value).catch(() => {});
    }, 200);
  });
  $('#settle-cancel-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const pkgId = $('#settle-pkg-id').value;
    if (!pkgId) return;
    if (!window.confirm('Bu paketi iptal edip kalan seansları ve ödenmemiş taksitleri kapatmak istediğinize emin misiniz?')) return;
    const unitPrice = Number($('#settle-unit-price').value || 0);
    const preview = state.settlePreview;
    const payload = {
      override_unit_list_price: unitPrice,
      note: ($('#settle-note').value || '').trim(),
    };
    if (preview && preview.settlement_type === 'refund') {
      payload.issue_refund_now = Boolean($('#settle-issue-refund-now')?.checked);
      payload.refund_method = $('#settle-refund-method')?.value || 'cash';
    } else if (preview && preview.settlement_type === 'balance_due' && $('#settle-collect-balance-now')?.checked && Number(preview.balance_due_from_customer || 0) > 0) {
      payload.balance_splits = [{
        method: $('#settle-balance-method')?.value || 'cash',
        amount: Number(preview.balance_due_from_customer),
      }];
    }
    try {
      await api(`/api/v1/packages/${pkgId}/settle-cancel`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      $('#settle-cancel-modal').classList.add('hidden');
      showToast('Paket iptal edildi ve mahsuplaşma kaydedildi.');
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  $('#settle-bundle-items')?.addEventListener('input', (e) => {
    if (!e.target.matches('[data-sb-unit-price]')) return;
    const bundleId = $('#settle-bundle-id').value;
    if (!bundleId) return;
    clearTimeout(settleBundlePreviewTimer);
    settleBundlePreviewTimer = setTimeout(() => {
      refreshSettleBundlePreview(bundleId, true).catch(() => {});
    }, 200);
  });
  $('#settle-bundle-include-prods')?.addEventListener('change', () => {
    const bundleId = $('#settle-bundle-id').value;
    if (bundleId) refreshSettleBundlePreview(bundleId, true).catch(() => {});
  });
  $('#settle-bundle-form')?.addEventListener('submit', async (e) => {
    e.preventDefault();
    const bundleId = $('#settle-bundle-id').value;
    if (!bundleId) return;
    if (!window.confirm('Bu çoklu hizmet paketindeki tüm aktif hizmetleri iptal edip mahsubu kesinleştirmek istediğinize emin misiniz?')) return;
    const preview = state.settleBundlePreview;
    const incCb = $('#settle-bundle-include-prods');
    const payload = {
      item_overrides: collectSettleBundleOverrides(),
      include_products_charge: incCb ? Boolean(incCb.checked) : true,
      note: ($('#settle-bundle-note').value || '').trim(),
    };
    if (preview && preview.settlement_type === 'refund') {
      payload.issue_refund_now = Boolean($('#settle-bundle-issue-refund-now')?.checked);
      payload.refund_method = $('#settle-bundle-refund-method')?.value || 'cash';
    } else if (preview && preview.settlement_type === 'balance_due' && $('#settle-bundle-collect-balance-now')?.checked && Number(preview.balance_due_from_customer || 0) > 0) {
      payload.balance_splits = [{
        method: $('#settle-bundle-balance-method')?.value || 'cash',
        amount: Number(preview.balance_due_from_customer),
      }];
    }
    try {
      await api(`/api/v1/packages/bundles/${bundleId}/settle-cancel`, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      $('#settle-bundle-modal').classList.add('hidden');
      showToast('Çoklu hizmet paketi iptal edildi ve mahsuplaşma kaydedildi.');
      await loadAllData();
      if (state.selectedCustomerId) {
        await syncCustomerContractsAndConsents(state.selectedCustomerId);
        await renderCustomerDetail(state.selectedCustomerId);
      }
    } catch (err) {
      showToast(err.message, 'error');
    }
  });

  // Live conflict check listeners in Next Staff & Use Session modals
  ['#next-staff-date', '#next-staff-time', '#next-staff-select', '#next-staff-manual'].forEach((sel) => {
    $(sel)?.addEventListener('change', () => scheduleModalConflictCheck('next-staff'));
    $(sel)?.addEventListener('input', () => scheduleModalConflictCheck('next-staff'));
  });
  ['#use-session-next-date', '#use-session-next-time', '#use-session-next-staff-select', '#use-session-next-staff-manual'].forEach((sel) => {
    $(sel)?.addEventListener('change', () => scheduleModalConflictCheck('use-session'));
    $(sel)?.addEventListener('input', () => scheduleModalConflictCheck('use-session'));
  });

  // List <-> Daily Hourly Calendar toggle & Day navigation
  const reloadActiveSessionsView = () => {
    if (state.sessionsViewMode === 'calendar') {
      loadSessionsCalendarDay();
    } else {
      loadUpcomingSessionsPage();
    }
  };
  document.querySelectorAll('[data-sessions-view]').forEach((btn) => {
    btn.addEventListener('click', () => {
      setSessionsViewMode(btn.dataset.sessionsView || 'list');
    });
  });
  $('#cal-prev-day-btn')?.addEventListener('click', () => {
    state.calendarDate = shiftISODate(state.calendarDate || todayISO(), -1);
    loadSessionsCalendarDay();
  });
  $('#cal-next-day-btn')?.addEventListener('click', () => {
    state.calendarDate = shiftISODate(state.calendarDate || todayISO(), 1);
    loadSessionsCalendarDay();
  });
  $('#cal-today-btn')?.addEventListener('click', () => {
    state.calendarDate = todayISO();
    loadSessionsCalendarDay();
  });
  $('#cal-day-date')?.addEventListener('change', (e) => {
    state.calendarDate = e.target.value || todayISO();
    loadSessionsCalendarDay();
  });

  document.querySelectorAll('[data-upcoming-filter]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const prevCompleted = state.upcomingSessionsFilter === 'completed';
      const nextFilter = btn.dataset.upcomingFilter || 'all';
      const nextCompleted = nextFilter === 'completed';
      state.upcomingSessionsFilter = nextFilter;
      if (prevCompleted !== nextCompleted) {
        state.upcomingSessionsSort = nextCompleted ? 'newest' : 'schedule';
        if (nextCompleted && state.upcomingSessionsQuickDate === 'tomorrow') {
          state.upcomingSessionsQuickDate = '';
          state.upcomingSessionsDateFrom = '';
          state.upcomingSessionsDateTo = '';
        }
        if (!nextCompleted && state.upcomingSessionsQuickDate === 'yesterday') {
          state.upcomingSessionsQuickDate = '';
          state.upcomingSessionsDateFrom = '';
          state.upcomingSessionsDateTo = '';
        }
      }
      state.upcomingSessionsPage.offset = 0;
      state.completedSessionsPage.offset = 0;
      loadUpcomingSessionsPage();
    });
  });

  $('#upcoming-service-filter')?.addEventListener('change', (e) => {
    state.upcomingSessionsServiceId = e.target.value || '';
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    reloadActiveSessionsView();
  });

  $('#upcoming-staff-filter')?.addEventListener('change', (e) => {
    state.upcomingSessionsStaff = e.target.value || '';
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    reloadActiveSessionsView();
  });

  $('#upcoming-sort')?.addEventListener('change', (e) => {
    state.upcomingSessionsSort = e.target.value || 'schedule';
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    loadUpcomingSessionsPage();
  });

  $('#upcoming-special-btn')?.addEventListener('click', () => {
    state.upcomingSessionsOnlySpecial = !state.upcomingSessionsOnlySpecial;
    state.upcomingSessionsPage.offset = 0;
    reloadActiveSessionsView();
  });

  $('#upcoming-date-from')?.addEventListener('change', (e) => {
    state.upcomingSessionsDateFrom = e.target.value || '';
    state.upcomingSessionsQuickDate = '';
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    loadUpcomingSessionsPage();
  });

  $('#upcoming-date-to')?.addEventListener('change', (e) => {
    state.upcomingSessionsDateTo = e.target.value || '';
    state.upcomingSessionsQuickDate = '';
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    loadUpcomingSessionsPage();
  });

  document.querySelectorAll('[data-sessions-quick-date]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const preset = btn.dataset.sessionsQuickDate || '';
      if (state.upcomingSessionsQuickDate === preset) {
        state.upcomingSessionsQuickDate = '';
        state.upcomingSessionsDateFrom = '';
        state.upcomingSessionsDateTo = '';
      } else {
        const [from, to] = computeQuickDateRange(preset);
        state.upcomingSessionsQuickDate = preset;
        state.upcomingSessionsDateFrom = from;
        state.upcomingSessionsDateTo = to;
      }
      state.upcomingSessionsPage.offset = 0;
      state.completedSessionsPage.offset = 0;
      loadUpcomingSessionsPage();
    });
  });

  $('#sessions-clear-filters-btn')?.addEventListener('click', () => {
    state.upcomingSessionsStaff = '';
    state.upcomingSessionsServiceId = '';
    state.upcomingSessionsDateFrom = '';
    state.upcomingSessionsDateTo = '';
    state.upcomingSessionsQuickDate = '';
    state.upcomingSessionsOnlySpecial = false;
    state.upcomingSessionsSearch = '';
    state.upcomingSessionsSort = state.upcomingSessionsFilter === 'completed' ? 'newest' : 'schedule';
    const searchEl = $('#upcoming-search');
    if (searchEl) searchEl.value = '';
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    reloadActiveSessionsView();
  });

  let upcomingSearchTimer = null;
  $('#upcoming-search')?.addEventListener('input', (e) => {
    state.upcomingSessionsSearch = e.target.value;
    state.upcomingSessionsPage.offset = 0;
    state.completedSessionsPage.offset = 0;
    clearTimeout(upcomingSearchTimer);
    upcomingSearchTimer = setTimeout(() => { reloadActiveSessionsView(); }, 220);
  });

  document.querySelectorAll('[data-inst-filter]').forEach((btn) => {
    btn.addEventListener('click', () => {
      state.installmentFilter = btn.dataset.instFilter;
      state.installmentsPage.offset = 0;
      loadInstallmentsPage();
    });
  });

  document.querySelectorAll('[data-archive-tab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      state.archiveTab = btn.dataset.archiveTab;
      renderArchiveTab();
    });
  });

  let archiveSearchTimer = null;
  $('#archive-search').addEventListener('input', (e) => {
    state.archiveSearch = e.target.value;
    state.archivePackagesPage.offset = 0;
    state.archiveCustomersPage.offset = 0;
    clearTimeout(archiveSearchTimer);
    archiveSearchTimer = setTimeout(() => { loadArchivePage(); }, 220);
  });

  // Global delegated click handler (CSP-strict: zero inline onclicks)
  document.addEventListener('click', async (e) => {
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
    if (el.closest('summary')) e.preventDefault();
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
    } else if (action === 'open-next-staff') {
      openNextStaffModal(el.dataset.id);
    } else if (action === 'wa-session') {
      sendWhatsAppSessionReminder(el.dataset.id);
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
    }
  });

  initTheme();
  restoreSession();
});
