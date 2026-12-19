// MinimalDerma — Package, Bundle & Product Sale Event Handlers.
function initSalesAndPackageEvents() {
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
          product_items: items.map((it) => ({
            name: it.name,
            qty: it.qty,
            unit_price: it.unitPrice,
          })),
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
    const prodCount = document.querySelectorAll('#sale-products-list [data-prod-row]').length;
    if (rows.length <= 1 && prodCount === 0) return;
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

  $('#sale-form').addEventListener('submit', async (e) => {
    e.preventDefault();
    if (!state.selectedCustomerId) return;
    const itemRows = Array.from(document.querySelectorAll('#sale-items-list [data-sale-item]'));
    const saleProdRowsInitial = Array.from(document.querySelectorAll('#sale-products-list [data-prod-row]'));
    if (!itemRows.length && !saleProdRowsInitial.length) {
      showToast('En az bir hizmet veya ürün eklemelisiniz.', 'error');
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
        throw new Error('Peşinat toplam tutardan fazla olamaz.');
      }

      // If no services remain OR user left service price at 0 TL and only priced products,
      // save cleanly as a standalone Product Sale (no phantom 0 TL service package on receipts!).
      let saveAsProductOnly = resolvedItems.length === 0 && resolvedProducts.length > 0;
      if (!saveAsProductOnly && resolvedItems.length > 0 && resolvedProducts.length > 0 && servicesTotal <= 0.001) {
        saveAsProductOnly = window.confirm(
          'Hizmet ücreti 0 ₺ bırakılmış. Bu satışı hizmet paketi açmadan yalnızca "Ürün Satışı" olarak kaydetmek ister misiniz?\n\n'
          + '• Tamam = Sadece Ürün Satışı (makbuzda yalnızca ürünler görünür)\n'
          + '• İptal = Ücretsiz hizmet paketi + ürün birlikte kaydet'
        );
      }

      if (saveAsProductOnly) {
        if (productsTotal <= 0) {
          throw new Error('Ürün satışı için geçerli bir fiyat girin.');
        }
        let splits = [];
        if (down > 0) {
          splits = rawSaleSplits.length > 0
            ? rawSaleSplits
            : [{ method: $('#sale-splits-list [data-sale-split-field="method"]')?.value || 'cash', amount: down }];
        }
        let receipt = { name: '', data: '' };
        const saleFile = $('#sale-receipt-file')?.files?.[0];
        if (down > 0 && saleFile) {
          receipt = await prepareReceiptAttachment(saleFile);
        }
        const descItems = resolvedProducts.map((it) => (it.qty > 1 ? `${it.name} × ${it.qty}` : it.name));
        const description = `Ürün: ${descItems.join(' + ')}`;
        const effInstCount = down >= productsTotal - 0.001 ? 0 : Math.max(1, instCount || 1);
        await api('/api/v1/finance/receivables', {
          method: 'POST',
          body: JSON.stringify({
            customer_id: state.selectedCustomerId,
            description,
            total_amount: productsTotal,
            product_items: resolvedProducts.map((it) => ({
              name: it.name,
              qty: it.qty,
              unit_price: it.unit_price,
            })),
            down_payment: down,
            installment_count: effInstCount,
            first_due_date: firstDue,
            interval_days: 30,
            initial_splits: splits,
            note: description,
            receipt_name: receipt.name,
            receipt_data: receipt.data,
          }),
        });
        $('#sale-modal').classList.add('hidden');
        await loadAllData();
        if (state.selectedCustomerId) {
          await renderCustomerDetail(state.selectedCustomerId);
        }
        showToast('Ürün satışı kaydedildi.');
        return;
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

}
