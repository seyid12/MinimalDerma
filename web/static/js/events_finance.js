// MinimalDerma — Payment, Refund, Receipt, Installment, Cash Register & Lifecycle Event Handlers.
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

function initFinanceAndLifecycleEvents() {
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

  $('#do-print-btn').addEventListener('click', () => {
    if (typeof syncThermalPrintPageSize === 'function') syncThermalPrintPageSize();
    window.print();
  });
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

  // Cash Register & Audit Log Sub-Tabs
  document.querySelectorAll('[data-cash-subtab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      setCashSubTab(btn.dataset.cashSubtab || 'report');
    });
  });

  $('#audit-critical-btn')?.addEventListener('click', () => {
    state.auditOnlyCritical = !state.auditOnlyCritical;
    state.auditPage.offset = 0;
    loadAuditLogsPage();
  });
  $('#audit-entity-filter')?.addEventListener('change', (e) => {
    state.auditEntityType = e.target.value || 'all';
    state.auditPage.offset = 0;
    loadAuditLogsPage();
  });
  $('#audit-date-from')?.addEventListener('change', (e) => {
    state.auditDateFrom = e.target.value || '';
    state.auditPage.offset = 0;
    loadAuditLogsPage();
  });
  $('#audit-date-to')?.addEventListener('change', (e) => {
    state.auditDateTo = e.target.value || '';
    state.auditPage.offset = 0;
    loadAuditLogsPage();
  });
  let auditSearchTimer = null;
  $('#audit-search')?.addEventListener('input', (e) => {
    state.auditSearch = e.target.value || '';
    state.auditPage.offset = 0;
    clearTimeout(auditSearchTimer);
    auditSearchTimer = setTimeout(() => { loadAuditLogsPage(); }, 220);
  });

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

}
