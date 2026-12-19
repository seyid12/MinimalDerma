// MinimalDerma — Service/sub-type resolution, Package/Bundle creation & edit modals, Session & Payment modals.
function inferServiceMetaFromName(name) {
  const low = String(name || '').toLocaleLowerCase('tr-TR');
  if (low.includes('lazer') || low.includes('epilasyon') || low.includes('alex') || low.includes('diode') || low.includes('buz') || low.includes('iğneli') || low.includes('igneli')) {
    return { category: 'laser_epilation', supports_zones: true };
  }
  if (low.includes('cilt') || low.includes('bakım') || low.includes('bakim') || low.includes('hydra') || low.includes('peeling') || low.includes('dermapen') || low.includes('akne') || low.includes('leke')) {
    return { category: 'skin_care', supports_zones: false };
  }
  if (low.includes('g5') || low.includes('incelme') || low.includes('kavitasyon') || low.includes('radyofrekans') || low.includes('ems') || low.includes('lipoliz') || low.includes('lenf') || low.includes('selülit')) {
    return { category: 'body_contouring', supports_zones: false };
  }
  if (low.includes('kaş') || low.includes('kas') || low.includes('kirpik') || low.includes('makyaj') || low.includes('microblading') || low.includes('lifting') || low.includes('laminasyon') || low.includes('dudak') || low.includes('dipliner') || low.includes('eyeliner')) {
    return { category: 'brow_lash_pmu', supports_zones: false };
  }
  if (low.includes('tırnak') || low.includes('tirnak') || low.includes('oje') || low.includes('manikür') || low.includes('manikur') || low.includes('pedikür') || low.includes('pedikur') || low.includes('protez') || low.includes('parafin')) {
    return { category: 'nail_care', supports_zones: false };
  }
  return { category: 'classic_beauty', supports_zones: false };
}

async function resolveServiceAndSubType({ serviceVal, manualServiceName, manualSubType, subTypeSelectVal, subTypeCustomVal, hasZones }) {
  if (serviceVal === MANUAL_OPTION) {
    const name = String(manualServiceName || '').trim();
    if (!name) {
      throw new Error('Lütfen manuel hizmet adını yazınız.');
    }
    const sub = String(manualSubType || '').trim();
    const existing = state.services.find((s) => String(s.name || '').toLocaleLowerCase('tr-TR') === name.toLocaleLowerCase('tr-TR'));
    if (existing) {
      if (sub) {
        const curSubs = Array.isArray(existing.sub_types) ? existing.sub_types : [];
        if (!curSubs.some((x) => x.toLocaleLowerCase('tr-TR') === sub.toLocaleLowerCase('tr-TR'))) {
          try {
            const updated = await api(`/api/v1/services/${existing.id}`, {
              method: 'PATCH',
              body: JSON.stringify({ sub_types: [...curSubs, sub], has_sub_types: true }),
            });
            existing.sub_types = updated.sub_types || [...curSubs, sub];
          } catch (_) {}
        }
      }
      return { serviceId: existing.id, subType: sub };
    }

    const meta = inferServiceMetaFromName(name);
    const created = await api('/api/v1/services', {
      method: 'POST',
      body: JSON.stringify({
        name,
        category: meta.category,
        supports_zones: meta.supports_zones || Boolean(hasZones),
        sub_types: sub ? [sub] : [],
        pricing_mode: 'fixed',
        duration_min: 30,
        buffer_min: 0,
        price: 0,
      }),
    });
    if (created && created.id) {
      state.services.push(created);
    }
    return { serviceId: created.id, subType: sub };
  }

  let sub = String(subTypeSelectVal || '').trim();
  if (sub === MANUAL_OPTION) {
    sub = String(subTypeCustomVal || '').trim();
    if (sub) {
      const svc = state.services.find((s) => s.id === serviceVal);
      const curSubs = svc && Array.isArray(svc.sub_types) ? svc.sub_types : [];
      if (svc && !curSubs.some((x) => x.toLocaleLowerCase('tr-TR') === sub.toLocaleLowerCase('tr-TR'))) {
        try {
          const updated = await api(`/api/v1/services/${svc.id}`, {
            method: 'PATCH',
            body: JSON.stringify({ sub_types: [...curSubs, sub], has_sub_types: true }),
          });
          svc.sub_types = updated.sub_types || [...curSubs, sub];
        } catch (_) {}
      }
    }
  }
  return { serviceId: serviceVal, subType: sub };
}

function renderSubTypeSelect(wrapEl, selectEl, customEl, serviceId, selectedVal) {
  if (serviceId === MANUAL_OPTION) {
    wrapEl.classList.add('hidden');
    selectEl.innerHTML = '<option value=""></option>';
    selectEl.value = '';
    if (customEl) {
      customEl.classList.add('hidden');
      customEl.value = '';
    }
    return;
  }
  const svc = state.services.find((s) => s.id === serviceId);
  const list = svc && Array.isArray(svc.sub_types) ? svc.sub_types.slice() : [];
  const sel = String(selectedVal || '').trim();
  if (sel && !list.some((x) => x.toLowerCase() === sel.toLowerCase())) {
    list.unshift(sel);
  }
  if (!list.length) {
    wrapEl.classList.add('hidden');
    selectEl.innerHTML = '<option value=""></option>';
    selectEl.value = '';
    if (customEl) {
      customEl.classList.add('hidden');
      customEl.value = '';
    }
    return;
  }
  selectEl.innerHTML = `<option value="">— Seçiniz (Opsiyonel) —</option>`
    + list.map((st) => `
        <option value="${escapeHTML(st)}" ${st.toLowerCase() === sel.toLowerCase() ? 'selected' : ''}>${escapeHTML(st)}</option>
      `).join('')
    + `<option value="${MANUAL_OPTION}">+ Manuel alt başlık yaz...</option>`;
  if (customEl) {
    customEl.classList.add('hidden');
    customEl.value = '';
  }
  wrapEl.classList.remove('hidden');
}

function toggleManualServiceFields(prefix, serviceId) {
  const isManual = serviceId === MANUAL_OPTION;
  const wrap = $(`#${prefix}-manual-service-wrap`);
  const nameInput = $(`#${prefix}-manual-service`);
  const subInput = $(`#${prefix}-manual-subtype`);
  if (wrap) wrap.classList.toggle('hidden', !isManual);
  if (nameInput) {
    nameInput.required = isManual;
    if (!isManual) nameInput.value = '';
  }
  if (subInput && !isManual) subInput.value = '';
}

async function resolveServiceWithSubTypes({ serviceVal, manualServiceName, subTypesToSave, hasZones }) {
  const cleanSubs = Array.from(new Set((subTypesToSave || []).map((x) => String(x || '').trim()).filter(Boolean)));
  if (serviceVal === MANUAL_OPTION) {
    const name = String(manualServiceName || '').trim();
    if (!name) {
      throw new Error('Lütfen manuel hizmet adını yazınız.');
    }
    const existing = state.services.find((s) => String(s.name || '').toLocaleLowerCase('tr-TR') === name.toLocaleLowerCase('tr-TR'));
    if (existing) {
      const curSubs = Array.isArray(existing.sub_types) ? existing.sub_types.slice() : [];
      let changed = false;
      for (const sub of cleanSubs) {
        if (!curSubs.some((x) => x.toLocaleLowerCase('tr-TR') === sub.toLocaleLowerCase('tr-TR'))) {
          curSubs.push(sub);
          changed = true;
        }
      }
      if (changed) {
        try {
          const updated = await api(`/api/v1/services/${existing.id}`, {
            method: 'PATCH',
            body: JSON.stringify({ sub_types: curSubs, has_sub_types: true }),
          });
          existing.sub_types = updated.sub_types || curSubs;
        } catch (_) {}
      }
      return existing.id;
    }

    const meta = inferServiceMetaFromName(name);
    const created = await api('/api/v1/services', {
      method: 'POST',
      body: JSON.stringify({
        name,
        category: meta.category,
        supports_zones: meta.supports_zones || Boolean(hasZones),
        sub_types: cleanSubs,
        pricing_mode: 'fixed',
        duration_min: 30,
        buffer_min: 0,
        price: 0,
      }),
    });
    if (created && created.id) {
      state.services.push(created);
    }
    return created.id;
  }

  if (cleanSubs.length) {
    const svc = state.services.find((s) => s.id === serviceVal);
    if (svc) {
      const curSubs = Array.isArray(svc.sub_types) ? svc.sub_types.slice() : [];
      let changed = false;
      for (const sub of cleanSubs) {
        if (!curSubs.some((x) => x.toLocaleLowerCase('tr-TR') === sub.toLocaleLowerCase('tr-TR'))) {
          curSubs.push(sub);
          changed = true;
        }
      }
      if (changed) {
        try {
          const updated = await api(`/api/v1/services/${svc.id}`, {
            method: 'PATCH',
            body: JSON.stringify({ sub_types: curSubs, has_sub_types: true }),
          });
          svc.sub_types = updated.sub_types || curSubs;
        } catch (_) {}
      }
    }
  }
  return serviceVal;
}

function buildSaleItemCardHTML(idx, defaultSessions, defaultPrice) {
  const hasServices = state.services.length > 0;
  const svcOptions = state.services
    .map((s) => `<option value="${escapeHTML(s.id)}">${escapeHTML(s.name)}</option>`)
    .join('')
    + `<option value="${MANUAL_OPTION}" ${!hasServices ? 'selected' : ''}>+ Listede yok — Manuel hizmet yaz...</option>`;

  return `
    <div class="sale-item-card" data-sale-item>
      <div class="sale-item-header">
        <strong class="small" data-sale-item-title>Hizmet #${idx + 1}</strong>
        <button type="button" class="btn xs danger-outline" data-sale-remove-item>Kaldır</button>
      </div>
      <label>Hizmet
        <select data-sale-field="service" required>${svcOptions}</select>
      </label>
      <div data-sale-manual-wrap class="hidden">
        <label>Hizmet Adı (Manuel)
          <input data-sale-field="manual-service" placeholder="Örn: Cilt Bakımı, İpek Kirpik, G5" />
        </label>
      </div>
      <div data-sale-subtypes-wrap class="split-box" style="padding:8px 10px;">
        <div class="small muted" style="margin-bottom:5px;">Alt Başlıklar / Çeşitler (Birden fazla seçebilir veya ekleyebilirsiniz)</div>
        <div data-sale-subtypes-list class="zone-chip-grid"></div>
        <div class="subtype-inline-add">
          <input type="text" data-sale-add-subtype-input placeholder="Yeni alt başlık ekle (virgülle birden fazla yazılabilir)..." />
          <button type="button" class="btn xs ghost" data-sale-add-subtype-btn>+ Ekle</button>
        </div>
        <div data-sale-split-wrap class="hidden" style="margin-top:8px;">
          <label class="inline-check small">
            <input type="checkbox" data-sale-field="split-subtypes" checked />
            Her alt başlık için ayrı seans sayısı ve ücret belirle
          </label>
        </div>
        <div data-sale-subtype-rows class="subtype-breakdown hidden"></div>
      </div>
      <div data-sale-zones-wrap class="split-box hidden" style="padding:8px 10px;">
        <div class="small muted" style="margin-bottom:5px;">Bölgeler (opsiyonel)</div>
        <div data-sale-zones-list class="zone-chip-grid"></div>
      </div>
      <div data-sale-base-pricing class="grid-2">
        <label>Seans Sayısı
          <input data-sale-field="sessions" type="number" min="1" value="${defaultSessions}" required />
        </label>
        <label>Hizmet Ücreti (₺)
          <input data-sale-field="price" type="number" min="0" step="0.01" value="${defaultPrice}" required />
        </label>
      </div>
    </div>`;
}

function getCheckedSubTypes(rowEl) {
  return Array.from(rowEl.querySelectorAll('[data-sale-subtype-cb]:checked')).map((cb) => cb.value);
}

function isRowSplitSubTypesActive(rowEl) {
  const checked = getCheckedSubTypes(rowEl);
  const splitCb = rowEl.querySelector('[data-sale-field="split-subtypes"]');
  return checked.length >= 2 && Boolean(splitCb && splitCb.checked);
}

function syncSaleItemSubTypeRows(rowEl) {
  if (!rowEl) return;
  const checked = getCheckedSubTypes(rowEl);
  const splitWrap = rowEl.querySelector('[data-sale-split-wrap]');
  const rowsBox = rowEl.querySelector('[data-sale-subtype-rows]');
  const basePricing = rowEl.querySelector('[data-sale-base-pricing]');
  const baseSessionsEl = rowEl.querySelector('[data-sale-field="sessions"]');
  const basePriceEl = rowEl.querySelector('[data-sale-field="price"]');

  splitWrap.classList.toggle('hidden', checked.length < 2);
  const splitActive = isRowSplitSubTypesActive(rowEl);

  if (!splitActive) {
    rowsBox.classList.add('hidden');
    rowsBox.innerHTML = '';
    basePricing.classList.remove('hidden');
    if (baseSessionsEl) baseSessionsEl.required = true;
    if (basePriceEl) basePriceEl.required = true;
    updateSalePreview();
    return;
  }

  // Preserve any already-entered session/price values for each sub-type.
  const existingVals = {};
  rowsBox.querySelectorAll('[data-subtype-row]').forEach((r) => {
    const k = r.dataset.subtypeRow;
    existingVals[k] = {
      sessions: r.querySelector('[data-sub-sessions]')?.value || '6',
      price: r.querySelector('[data-sub-price]')?.value || '0',
    };
  });

  const fallbackSess = Number(baseSessionsEl?.value || 6) || 6;
  rowsBox.innerHTML = `
    <div class="subtype-breakdown-head muted small">
      <span>Alt Başlık</span>
      <span>Seans</span>
      <span>Ücret (₺)</span>
    </div>`
    + checked.map((st) => {
        const prev = existingVals[st] || { sessions: String(fallbackSess), price: '0' };
        return `
          <div class="subtype-breakdown-row" data-subtype-row="${escapeHTML(st)}">
            <strong class="small">${escapeHTML(st)}</strong>
            <input type="number" min="1" value="${escapeHTML(prev.sessions)}" data-sub-sessions required />
            <input type="number" min="0" step="0.01" value="${escapeHTML(prev.price)}" data-sub-price required />
          </div>`;
      }).join('');
  rowsBox.classList.remove('hidden');
  basePricing.classList.add('hidden');
  if (baseSessionsEl) baseSessionsEl.required = false;
  if (basePriceEl) basePriceEl.required = false;
  updateSalePreview();
}

function addCustomSubTypesToRow(rowEl, rawText) {
  const names = String(rawText || '').split(',').map((x) => x.trim()).filter(Boolean);
  if (!names.length) return;
  const listEl = rowEl.querySelector('[data-sale-subtypes-list]');
  const existing = new Set(Array.from(listEl.querySelectorAll('[data-sale-subtype-cb]')).map((cb) => cb.value.toLocaleLowerCase('tr-TR')));
  for (const nm of names) {
    const low = nm.toLocaleLowerCase('tr-TR');
    if (existing.has(low)) {
      const match = Array.from(listEl.querySelectorAll('[data-sale-subtype-cb]')).find((cb) => cb.value.toLocaleLowerCase('tr-TR') === low);
      if (match) match.checked = true;
      continue;
    }
    existing.add(low);
    const lbl = document.createElement('label');
    lbl.className = 'zone-chip';
    lbl.innerHTML = `<input type="checkbox" data-sale-subtype-cb value="${escapeHTML(nm)}" checked /><span>${escapeHTML(nm)}</span>`;
    listEl.appendChild(lbl);
  }
  syncSaleItemSubTypeRows(rowEl);
}

function syncSaleItemRowUI(rowEl) {
  if (!rowEl) return;
  const svcVal = rowEl.querySelector('[data-sale-field="service"]').value;
  const isManual = svcVal === MANUAL_OPTION;

  const manualWrap = rowEl.querySelector('[data-sale-manual-wrap]');
  const manualInput = rowEl.querySelector('[data-sale-field="manual-service"]');
  manualWrap.classList.toggle('hidden', !isManual);
  manualInput.required = isManual;
  if (!isManual) {
    manualInput.value = '';
  }

  const svc = state.services.find((s) => s.id === svcVal);
  const subListEl = rowEl.querySelector('[data-sale-subtypes-list]');
  const subTypes = svc && Array.isArray(svc.sub_types) ? svc.sub_types : [];
  subListEl.innerHTML = subTypes.map((st) => `
    <label class="zone-chip">
      <input type="checkbox" data-sale-subtype-cb value="${escapeHTML(st)}" />
      <span>${escapeHTML(st)}</span>
    </label>`).join('');
  const addSubInput = rowEl.querySelector('[data-sale-add-subtype-input]');
  if (addSubInput) addSubInput.value = '';
  syncSaleItemSubTypeRows(rowEl);

  const zonesWrap = rowEl.querySelector('[data-sale-zones-wrap]');
  const zonesList = rowEl.querySelector('[data-sale-zones-list]');
  if ((!isManual && (!svc || !svc.supports_zones)) || !state.zones.length) {
    zonesWrap.classList.add('hidden');
    zonesList.innerHTML = '';
  } else {
    zonesList.innerHTML = state.zones.map((z) => `
      <label class="zone-chip">
        <input type="checkbox" value="${escapeHTML(z.name)}" />
        <span>${escapeHTML(z.name)}</span>
      </label>`).join('');
    zonesWrap.classList.remove('hidden');
  }
}

function refreshSaleItemsChrome() {
  const rows = Array.from(document.querySelectorAll('#sale-items-list [data-sale-item]'));
  const prodCount = document.querySelectorAll('#sale-products-list [data-prod-row]').length;
  rows.forEach((row, idx) => {
    const titleEl = row.querySelector('[data-sale-item-title]');
    if (titleEl) titleEl.textContent = `Hizmet #${idx + 1}`;
    const rmBtn = row.querySelector('[data-sale-remove-item]');
    if (rmBtn) rmBtn.classList.toggle('hidden', rows.length <= 1 && prodCount === 0);
  });
  updateSalePreview();
}

function addSaleItemRow(defaultSessions, defaultPrice) {
  const container = $('#sale-items-list');
  const idx = container.querySelectorAll('[data-sale-item]').length;
  const temp = document.createElement('div');
  temp.innerHTML = buildSaleItemCardHTML(idx, defaultSessions ?? 6, defaultPrice ?? 0).trim();
  const rowEl = temp.firstElementChild;
  container.appendChild(rowEl);
  syncSaleItemRowUI(rowEl);
  refreshSaleItemsChrome();
  return rowEl;
}

function refreshSaleProductsChrome() {
  const rows = Array.from(document.querySelectorAll('#sale-products-list [data-prod-row]'));
  rows.forEach((row, i) => {
    const lbl = row.querySelector('[data-prod-idx]');
    if (lbl) lbl.textContent = `${i + 1}.`;
    const rm = row.querySelector('[data-prod-remove]');
    if (rm) rm.classList.remove('hidden');
  });
  refreshSaleItemsChrome();
}

function addSaleProductRow() {
  const list = $('#sale-products-list');
  if (!list) return null;
  const idx = list.querySelectorAll('[data-prod-row]').length + 1;
  const wrap = document.createElement('div');
  wrap.innerHTML = buildProductSaleRowHTML(idx);
  const rowEl = wrap.firstElementChild;
  list.appendChild(rowEl);
  syncProductSaleRowUI(rowEl);
  refreshSaleProductsChrome();
  return rowEl;
}

function getSaleItemsSummary() {
  const rows = Array.from(document.querySelectorAll('#sale-items-list [data-sale-item]'));
  let serviceTotal = 0;
  let itemCount = 0;
  for (const row of rows) {
    if (isRowSplitSubTypesActive(row)) {
      const subRows = Array.from(row.querySelectorAll('[data-subtype-row]'));
      for (const sr of subRows) {
        serviceTotal += Math.max(0, Number(sr.querySelector('[data-sub-price]')?.value || 0));
        itemCount++;
      }
    } else {
      serviceTotal += Math.max(0, Number(row.querySelector('[data-sale-field="price"]')?.value || 0));
      itemCount++;
    }
  }
  const prodRows = Array.from(document.querySelectorAll('#sale-products-list [data-prod-row]'));
  let productTotal = 0;
  let productCount = 0;
  for (const pr of prodRows) {
    const qty = Math.max(1, Number(pr.querySelector('[data-prod-field="qty"]')?.value || 1));
    const unit = Math.max(0, Number(pr.querySelector('[data-prod-field="price"]')?.value || 0));
    productTotal += qty * unit;
    productCount += qty;
  }
  const total = Math.round((serviceTotal + productTotal) * 100) / 100;
  return {
    total,
    serviceTotal: Math.round(serviceTotal * 100) / 100,
    productTotal: Math.round(productTotal * 100) / 100,
    itemCount,
    productCount,
  };
}

function buildSaleSplitRowHTML(method = 'cash', amount = '') {
  const val = amount !== '' && amount !== null && amount !== undefined && Number(amount) > 0
    ? Number(amount).toFixed(2)
    : '';
  return `
    <div class="pay-split-row" data-sale-split-row>
      <select data-sale-split-field="method" aria-label="Peşinat Ödeme Yöntemi">
        <option value="cash" ${method === 'cash' ? 'selected' : ''}>Nakit</option>
        <option value="credit_card" ${method === 'credit_card' ? 'selected' : ''}>Kredi Kartı</option>
        <option value="bank_transfer" ${method === 'bank_transfer' ? 'selected' : ''}>Havale / EFT</option>
      </select>
      <input data-sale-split-field="amount" type="number" min="0" step="0.01" placeholder="Tutar (₺)" value="${escapeHTML(val)}" aria-label="Peşinat Tutarı (₺)" />
      <button type="button" class="btn xs danger-outline" data-sale-remove-split title="Bu satırı kaldır">×</button>
    </div>`;
}

function readSaleSplits() {
  const rows = Array.from(document.querySelectorAll('#sale-splits-list [data-sale-split-row]'));
  const merged = new Map();
  const rawList = [];
  for (const row of rows) {
    const method = row.querySelector('[data-sale-split-field="method"]')?.value || 'cash';
    const amt = Math.round(Number(row.querySelector('[data-sale-split-field="amount"]')?.value || 0) * 100) / 100;
    if (amt > 0) {
      rawList.push({ method, amount: amt });
      merged.set(method, Math.round(((merged.get(method) || 0) + amt) * 100) / 100);
    }
  }
  const splits = Array.from(merged.entries()).map(([method, amount]) => ({ method, amount }));
  const total = Math.round(splits.reduce((acc, s) => acc + s.amount, 0) * 100) / 100;
  return { splits, rawList, total };
}

function syncSaleSplitRowsUI() {
  const rows = Array.from(document.querySelectorAll('#sale-splits-list [data-sale-split-row]'));
  rows.forEach((row) => {
    const rmBtn = row.querySelector('[data-sale-remove-split]');
    if (rmBtn) rmBtn.classList.toggle('hidden', rows.length <= 1);
  });
  const addBtn = $('#sale-add-split-btn');
  if (addBtn) {
    addBtn.disabled = rows.length >= 6;
  }
  const { splits, total } = readSaleSplits();
  const target = Math.max(0, Number(state.saleDownTarget || 0));
  const gap = Math.round((target - total) * 100) / 100;
  const fillBtn = $('#sale-split-fill-rem-btn');
  if (fillBtn) {
    if (gap > 0.005) {
      fillBtn.textContent = `Kalanı Tamamla (+${formatMoney(gap)})`;
      fillBtn.classList.remove('hidden');
    } else {
      fillBtn.classList.add('hidden');
    }
  }
  const sumEl = $('#sale-splits-summary');
  if (sumEl) {
    if (splits.length > 1) {
      const parts = splits.map((sp) => `${METHOD_LABELS[sp.method] || sp.method}: ${formatMoney(sp.amount)}`);
      sumEl.innerHTML = `<strong>Toplam Peşinat: ${escapeHTML(formatMoney(total))}</strong><span class="muted small">${escapeHTML(parts.join(' + '))}</span>`;
      sumEl.classList.remove('hidden');
    } else {
      sumEl.classList.add('hidden');
      sumEl.innerHTML = '';
    }
  }
  updateSalePreview();
}

function syncSaleSplitsFromDownInput() {
  const list = $('#sale-splits-list');
  const wrap = $('#sale-down-method-wrap');
  const down = Math.max(0, Math.round(Number($('#sale-down').value || 0) * 100) / 100);
  state.saleDownTarget = down;
  if (!list) {
    updateSalePreview();
    return;
  }
  if (down <= 0) {
    list.innerHTML = buildSaleSplitRowHTML('cash', '');
    if (wrap) wrap.classList.add('hidden');
    syncSaleSplitRowsUI();
    return;
  }
  if (wrap) wrap.classList.remove('hidden');
  let rows = Array.from(list.querySelectorAll('[data-sale-split-row]'));
  if (!rows.length) {
    list.innerHTML = buildSaleSplitRowHTML('cash', down);
    syncSaleSplitRowsUI();
    return;
  }
  if (rows.length === 1) {
    const inp = rows[0].querySelector('[data-sale-split-field="amount"]');
    if (inp) inp.value = down.toFixed(2);
    syncSaleSplitRowsUI();
    return;
  }
  const prevSum = rows.slice(0, -1).reduce(
    (acc, r) => acc + Math.max(0, Number(r.querySelector('[data-sale-split-field="amount"]')?.value || 0)),
    0,
  );
  const gap = Math.round((down - prevSum) * 100) / 100;
  if (gap >= 0) {
    const lastInp = rows[rows.length - 1].querySelector('[data-sale-split-field="amount"]');
    if (lastInp) lastInp.value = gap > 0.005 ? gap.toFixed(2) : '';
  } else {
    let left = down;
    rows.forEach((r) => {
      const inp = r.querySelector('[data-sale-split-field="amount"]');
      if (!inp) return;
      const cur = Math.max(0, Math.round(Number(inp.value || 0) * 100) / 100);
      const take = Math.min(cur, left);
      inp.value = take > 0.005 ? take.toFixed(2) : '';
      left = Math.round((left - take) * 100) / 100;
    });
  }
  syncSaleSplitRowsUI();
}

function syncDownInputFromSaleSplits() {
  const { total } = readSaleSplits();
  const downEl = $('#sale-down');
  if (downEl) {
    downEl.value = total > 0 ? String(total) : '0';
  }
  if (total >= Number(state.saleDownTarget || 0)) {
    state.saleDownTarget = total;
  }
  syncSaleSplitRowsUI();
}

function addSaleSplitRow(method, amount) {
  const list = $('#sale-splits-list');
  if (!list) return null;
  const existingRows = Array.from(list.querySelectorAll('[data-sale-split-row]'));
  let nextMethod = method;
  if (!nextMethod) {
    const used = new Set(existingRows.map((r) => r.querySelector('[data-sale-split-field="method"]')?.value));
    nextMethod = PAY_SPLIT_METHODS.find((m) => !used.has(m)) || 'cash';
  }
  let nextAmount = amount;
  if (nextAmount === undefined) {
    const target = Math.max(0, Number(state.saleDownTarget || 0));
    const currentSum = readSaleSplits().total;
    const gap = Math.round((target - currentSum) * 100) / 100;
    nextAmount = gap > 0.005 ? gap : '';
  }
  const wrap = document.createElement('div');
  wrap.innerHTML = buildSaleSplitRowHTML(nextMethod, nextAmount);
  const rowEl = wrap.firstElementChild;
  list.appendChild(rowEl);
  if (Number(nextAmount || 0) > 0) {
    const downEl = $('#sale-down');
    const newTotal = readSaleSplits().total;
    if (downEl) downEl.value = newTotal > 0 ? String(newTotal) : '0';
  }
  syncSaleSplitRowsUI();
  return rowEl;
}

function fillSaleSplitRemaining() {
  const target = Math.max(0, Number(state.saleDownTarget || 0));
  const currentSum = readSaleSplits().total;
  const gap = Math.round((target - currentSum) * 100) / 100;
  if (gap <= 0.005) return;
  const rows = Array.from(document.querySelectorAll('#sale-splits-list [data-sale-split-row]'));
  const emptyRow = rows.find((r) => Number(r.querySelector('[data-sale-split-field="amount"]')?.value || 0) <= 0);
  if (emptyRow) {
    const inp = emptyRow.querySelector('[data-sale-split-field="amount"]');
    if (inp) inp.value = gap.toFixed(2);
    syncDownInputFromSaleSplits();
    return;
  }
  addSaleSplitRow(undefined, gap);
}

function updateSalePreview() {
  const { total, itemCount, productCount } = getSaleItemsSummary();
  const { splits, total: splitsTotal } = readSaleSplits();
  const down = splitsTotal > 0 ? splitsTotal : Math.max(0, Math.round(Number($('#sale-down').value || 0) * 100) / 100);
  const count = Number($('#sale-inst-count').value || 0);
  const rem = Math.max(0, total - down);
  $('#sale-total-display').textContent = formatMoney(total);
  const splitRowsCount = document.querySelectorAll('#sale-splits-list [data-sale-split-row]').length;
  const editingSplit = Boolean(document.activeElement && document.activeElement.closest('#sale-splits-list'));
  const hideDownWrap = down <= 0 && splitRowsCount <= 1 && !editingSplit;
  $('#sale-down-method-wrap').classList.toggle('hidden', hideDownWrap);
  const parts = [];
  if (itemCount > 1 || productCount > 0) parts.push(`${itemCount} hizmet`);
  if (productCount > 0) parts.push(`${productCount} ürün`);
  const prefix = parts.length ? `${parts.join(' + ')} • Toplam ${formatMoney(total)} • ` : '';
  const splitText = splits.length > 1
    ? ` (${splits.map((sp) => `${METHOD_LABELS[sp.method] || sp.method}: ${formatMoney(sp.amount)}`).join(' + ')})`
    : '';
  const previewBox = $('#sale-preview');
  if (total <= 0) {
    previewBox.className = 'settle-banner even small';
    previewBox.textContent = `${prefix}Ücretsiz / fiyatsız paket olarak kaydedilir.`;
    return;
  }
  if (down > total + 0.001) {
    previewBox.className = 'settle-banner balance_due small';
    previewBox.textContent = `Peşinat (${formatMoney(down)}) toplam paket ücretinden (${formatMoney(total)}) fazla olamaz.`;
    return;
  }
  previewBox.className = 'settle-banner even small';
  if (rem <= 0) {
    previewBox.textContent = `${prefix}Peşin ödeme: ${formatMoney(total)}${splitText} (taksit kalmaz).`;
    return;
  }
  if (count > 0) {
    const per = rem / count;
    previewBox.textContent = `${prefix}${formatMoney(down)} peşinat${splitText} + ${count} taksit × ~${formatMoney(per)} (Kalan: ${formatMoney(rem)})`;
  } else {
    previewBox.textContent = `${prefix}${formatMoney(down)} peşinat${splitText} + ${formatMoney(rem)} tek vadeli kalan borç.`;
  }
}

function populateStaffPicker(selectSel, manualSel, currentVal, emptyLabel = '— Belirtilmedi (Fark Etmez) —') {
  const sel = $(selectSel);
  const manual = $(manualSel);
  if (!sel) return;
  const cur = String(currentVal || '').trim();
  const names = (state.staff || []).map((s) => String(s.name || '').trim()).filter(Boolean);
  const matched = cur
    ? names.find((n) => n.toLocaleLowerCase('tr-TR') === cur.toLocaleLowerCase('tr-TR'))
    : null;
  const isCustom = Boolean(cur && !matched);

  sel.innerHTML = `<option value="">${escapeHTML(emptyLabel)}</option>`
    + names.map((n) => `<option value="${escapeHTML(n)}" ${matched === n ? 'selected' : ''}>${escapeHTML(n)}</option>`).join('')
    + `<option value="${MANUAL_OPTION}" ${isCustom ? 'selected' : ''}>+ Listede yok — Manuel personel yaz...</option>`;

  if (manual) {
    manual.classList.toggle('hidden', !isCustom);
    manual.value = isCustom ? cur : '';
  }
}

async function resolveStaffPickerValue(selectSel, manualSel) {
  const sel = $(selectSel);
  const manual = $(manualSel);
  if (!sel) return '';
  if (sel.value !== MANUAL_OPTION) {
    return String(sel.value || '').trim();
  }
  const custom = String((manual && manual.value) || '').trim();
  if (!custom) return '';
  const exists = (state.staff || []).some((s) => String(s.name || '').trim().toLocaleLowerCase('tr-TR') === custom.toLocaleLowerCase('tr-TR'));
  const canCreateResource = !state.user || state.user.role !== 'specialist';
  if (!exists && canCreateResource) {
    try {
      const created = await api('/api/v1/resources', {
        method: 'POST',
        body: JSON.stringify({ name: custom, role: 'specialist' }),
      });
      if (created && created.id) {
        state.staff.push(created);
      }
    } catch (_) {}
  }
  return custom;
}

function openSaleModal() {
  const container = $('#sale-items-list');
  container.innerHTML = '';
  const prodList = $('#sale-products-list');
  if (prodList) prodList.innerHTML = '';
  const firstRow = addSaleItemRow(8, 0);
  const cust = state.customers.find((x) => x.id === state.selectedCustomerId);
  populateStaffPicker('#sale-staff-select', '#sale-staff-manual', (cust && cust.preferred_staff_name) || '', '— Müşteri tercihi / Fark Etmez —');
  state.saleDownTarget = 0;
  $('#sale-down').value = '0';
  const saleSplitsList = $('#sale-splits-list');
  if (saleSplitsList) {
    saleSplitsList.innerHTML = buildSaleSplitRowHTML('cash', '');
  }
  $('#sale-down-method-wrap')?.classList.add('hidden');
  $('#sale-inst-count').value = '3';
  $('#sale-first-due').value = todayISO(30);
  const saleRecFile = $('#sale-receipt-file');
  if (saleRecFile) saleRecFile.value = '';
  syncSaleSplitRowsUI();
  $('#sale-modal').classList.remove('hidden');
  const firstSel = firstRow.querySelector('[data-sale-field="service"]');
  if (firstSel && firstSel.value === MANUAL_OPTION) {
    firstRow.querySelector('[data-sale-field="manual-service"]')?.focus();
  }
}

function findSessionTargetPackage(pkgId) {
  const fromDetail = (state.packages || []).find((p) => p.id === pkgId);
  if (fromDetail) {
    const cust = state.customers.find((x) => x.id === fromDetail.customer_id) || state.selectedCustomer;
    const svcMap = Object.fromEntries(state.services.map((s) => [s.id, s.name]));
    return {
      id: fromDetail.id,
      customer_id: fromDetail.customer_id,
      serviceLabel: formatPackageServiceName(fromDetail, svcMap),
      total_sessions: Number(fromDetail.total_sessions || 0),
      remaining_sessions: Number(fromDetail.remaining_sessions || 0),
      assigned_staff_name: fromDetail.assigned_staff_name || '',
      next_session_staff_name: fromDetail.next_session_staff_name || '',
      next_session_date: fromDetail.next_session_date || '',
      next_session_time: fromDetail.next_session_time || '',
      next_session_note: fromDetail.next_session_note || '',
      preferred_staff_name: (cust && cust.preferred_staff_name) || '',
      medical_flags: (cust && cust.medical_flags) || [],
      medical_alert: (cust && cust.medical_alert) || '',
      last_session_at: fromDetail.last_session_at || null,
      last_device_name: fromDetail.last_device_name || '',
      last_energy_joule: fromDetail.last_energy_joule || '',
      last_pulse_ms: fromDetail.last_pulse_ms || '',
      last_spot_mm: fromDetail.last_spot_mm || '',
    };
  }
  const fromUpcoming = ((state.upcomingSessionsPage && state.upcomingSessionsPage.items) || []).find((u) => u.package_id === pkgId)
    || (state.calendarDayItems || []).find((u) => u.package_id === pkgId);
  if (fromUpcoming) {
    const base = fromUpcoming.service_name || 'Hizmet';
    const sub = String(fromUpcoming.sub_type || '').trim();
    return {
      id: fromUpcoming.package_id,
      customer_id: fromUpcoming.customer_id,
      serviceLabel: `${fromUpcoming.customer_name} • ${sub ? `${base} — ${sub}` : base}`,
      total_sessions: Number(fromUpcoming.total_sessions || 0),
      remaining_sessions: Number(fromUpcoming.remaining_sessions || 0),
      assigned_staff_name: fromUpcoming.assigned_staff_name || '',
      next_session_staff_name: fromUpcoming.next_session_staff_name || '',
      next_session_date: fromUpcoming.next_session_date || '',
      next_session_time: fromUpcoming.next_session_time || '',
      next_session_note: fromUpcoming.next_session_note || '',
      preferred_staff_name: fromUpcoming.preferred_staff_name || '',
      medical_flags: fromUpcoming.medical_flags || [],
      medical_alert: fromUpcoming.medical_alert || '',
      last_session_at: fromUpcoming.last_session_at || null,
      last_device_name: fromUpcoming.last_device_name || '',
      last_energy_joule: fromUpcoming.last_energy_joule || '',
      last_pulse_ms: fromUpcoming.last_pulse_ms || '',
      last_spot_mm: fromUpcoming.last_spot_mm || '',
    };
  }
  return null;
}

function openUseSessionModal(pkgId) {
  const pkg = findSessionTargetPackage(pkgId);
  if (!pkg) return;
  const nextNo = pkg.total_sessions - pkg.remaining_sessions + 1;
  $('#use-session-pkg-id').value = pkg.id;
  $('#use-session-note').value = '';
  $('#use-session-info').textContent = `${pkg.serviceLabel} — ${nextNo}. seans işlenecek (Kalan: ${pkg.remaining_sessions} → ${pkg.remaining_sessions - 1})`;

  const defaultStaff = String(pkg.next_session_staff_name || pkg.assigned_staff_name || pkg.preferred_staff_name || '').trim();
  populateStaffPicker('#use-session-staff-select', '#use-session-staff-manual', defaultStaff, '— Personel seçilmedi —');
  const hint = $('#use-session-staff-hint');
  if (hint) {
    if (pkg.next_session_staff_name) {
      hint.textContent = `Müşteri bu seans için özel olarak "${pkg.next_session_staff_name}" istemişti — otomatik seçildi.`;
      hint.classList.remove('hidden');
    } else if (pkg.assigned_staff_name) {
      hint.textContent = `Bu pakete atanan uzman (${pkg.assigned_staff_name}) otomatik seçildi; isterseniz değiştirebilirsiniz.`;
      hint.classList.remove('hidden');
    } else if (pkg.preferred_staff_name) {
      hint.textContent = `Müşterinin özel uzman tercihi (${pkg.preferred_staff_name}) otomatik seçildi; isterseniz değiştirebilirsiniz.`;
      hint.classList.remove('hidden');
    } else {
      hint.textContent = '';
      hint.classList.add('hidden');
    }
  }

  const nextWrap = $('#use-session-next-staff-wrap');
  const hasMoreAfterThis = pkg.remaining_sessions > 1;
  if (nextWrap) {
    nextWrap.classList.toggle('hidden', !hasMoreAfterThis);
    if (hasMoreAfterThis) {
      const nd = $('#use-session-next-date');
      const nt = $('#use-session-next-time');
      if (nd) nd.value = '';
      if (nt) nt.value = '';
      populateStaffPicker('#use-session-next-staff-select', '#use-session-next-staff-manual', '', '— Değişiklik yok (Genel tercih geçerli) —');
    }
  }
  state.useSessionConflict = null;
  $('#use-session-conflict-banner')?.classList.add('hidden');
  if (typeof renderUseSessionClinicalWarnings === 'function') {
    renderUseSessionClinicalWarnings(pkg);
  }
  $('#use-session-modal').classList.remove('hidden');
}

function openNextStaffModal(pkgId) {
  const pkg = findSessionTargetPackage(pkgId);
  if (!pkg) return;
  const nextNo = pkg.total_sessions - pkg.remaining_sessions + 1;
  $('#next-staff-pkg-id').value = pkg.id;
  $('#next-staff-info').textContent = `${pkg.serviceLabel} — Yaklaşan ${nextNo}. seans planlaması`;
  const nd = $('#next-staff-date');
  const nt = $('#next-staff-time');
  const nn = $('#next-staff-note');
  if (nd) nd.value = pkg.next_session_date || '';
  if (nt) nt.value = pkg.next_session_time || '';
  if (nn) nn.value = pkg.next_session_note || '';
  state.nextStaffConflict = null;
  $('#next-staff-conflict-banner')?.classList.add('hidden');
  populateStaffPicker('#next-staff-select', '#next-staff-manual', pkg.next_session_staff_name || '', '— Özel istek yok (Genel tercih geçerli) —');
  $('#next-staff-modal').classList.remove('hidden');
  if (pkg.next_session_date && typeof scheduleModalConflictCheck === 'function') {
    scheduleModalConflictCheck('next-staff');
  }
}

const PAY_SPLIT_METHODS = ['cash', 'credit_card', 'bank_transfer'];

function buildPaySplitRowHTML(method = 'cash', amount = '') {
  const val = amount !== '' && amount !== null && amount !== undefined && Number(amount) > 0
    ? Number(amount).toFixed(2)
    : '';
  return `
    <div class="pay-split-row" data-pay-split-row>
      <select data-pay-field="method" aria-label="Ödeme Yöntemi">
        <option value="cash" ${method === 'cash' ? 'selected' : ''}>Nakit</option>
        <option value="credit_card" ${method === 'credit_card' ? 'selected' : ''}>Kredi Kartı</option>
        <option value="bank_transfer" ${method === 'bank_transfer' ? 'selected' : ''}>Havale / EFT</option>
      </select>
      <input data-pay-field="amount" type="number" min="0" step="0.01" placeholder="Tutar (₺)" value="${escapeHTML(val)}" aria-label="Tutar (₺)" />
      <button type="button" class="btn xs danger-outline" data-pay-remove-split title="Bu satırı kaldır">×</button>
    </div>`;
}

function readPaySplits() {
  const rows = Array.from(document.querySelectorAll('#pay-splits-list [data-pay-split-row]'));
  const merged = new Map();
  const rawList = [];
  for (const row of rows) {
    const method = row.querySelector('[data-pay-field="method"]')?.value || 'cash';
    const amt = Math.round(Number(row.querySelector('[data-pay-field="amount"]')?.value || 0) * 100) / 100;
    if (amt > 0) {
      rawList.push({ method, amount: amt });
      merged.set(method, Math.round(((merged.get(method) || 0) + amt) * 100) / 100);
    }
  }
  const splits = Array.from(merged.entries()).map(([method, amount]) => ({ method, amount }));
  const total = Math.round(splits.reduce((acc, s) => acc + s.amount, 0) * 100) / 100;
  return { splits, rawList, total };
}

function syncPaySplitRowsUI() {
  const rows = Array.from(document.querySelectorAll('#pay-splits-list [data-pay-split-row]'));
  rows.forEach((row) => {
    const rmBtn = row.querySelector('[data-pay-remove-split]');
    if (rmBtn) rmBtn.classList.toggle('hidden', rows.length <= 1);
  });
  const addBtn = $('#pay-add-split-btn');
  if (addBtn) {
    addBtn.disabled = rows.length >= 6;
  }
  updatePayPreview();
}

function addPaySplitRow(method, amount) {
  const list = $('#pay-splits-list');
  if (!list) return null;
  const existingRows = Array.from(list.querySelectorAll('[data-pay-split-row]'));
  let nextMethod = method;
  if (!nextMethod) {
    const used = new Set(existingRows.map((r) => r.querySelector('[data-pay-field="method"]')?.value));
    nextMethod = PAY_SPLIT_METHODS.find((m) => !used.has(m)) || 'cash';
  }
  let nextAmount = amount;
  if (nextAmount === undefined) {
    const ctx = state.payCtx || { instRemaining: 0, recRemaining: 0 };
    const currentSum = readPaySplits().total;
    const remForInst = Math.round((ctx.instRemaining - currentSum) * 100) / 100;
    nextAmount = remForInst > 0.005 ? remForInst : '';
  }
  const wrap = document.createElement('div');
  wrap.innerHTML = buildPaySplitRowHTML(nextMethod, nextAmount);
  const rowEl = wrap.firstElementChild;
  list.appendChild(rowEl);
  syncPaySplitRowsUI();
  return rowEl;
}

function fillPaySplitsTarget(targetAmount) {
  const list = $('#pay-splits-list');
  if (!list) return;
  const target = Math.max(0, Math.round(Number(targetAmount || 0) * 100) / 100);
  const rows = Array.from(list.querySelectorAll('[data-pay-split-row]'));
  if (rows.length <= 1) {
    const curMethod = rows[0]?.querySelector('[data-pay-field="method"]')?.value || 'cash';
    list.innerHTML = buildPaySplitRowHTML(curMethod, target);
    syncPaySplitRowsUI();
    return;
  }
  const prevSum = rows.slice(0, -1).reduce((acc, r) => acc + Math.max(0, Number(r.querySelector('[data-pay-field="amount"]')?.value || 0)), 0);
  const gap = Math.round((target - prevSum) * 100) / 100;
  if (gap > 0.005) {
    const lastInput = rows[rows.length - 1].querySelector('[data-pay-field="amount"]');
    if (lastInput) lastInput.value = gap.toFixed(2);
    syncPaySplitRowsUI();
  } else {
    list.innerHTML = buildPaySplitRowHTML('cash', target);
    syncPaySplitRowsUI();
  }
}

function updatePayPreview() {
  const ctx = state.payCtx || { instRemaining: 0, recRemaining: 0 };
  const { splits, total: amt } = readPaySplits();
  const sumEl = $('#pay-splits-summary');
  if (sumEl) {
    if (splits.length > 1) {
      const parts = splits.map((sp) => `${METHOD_LABELS[sp.method] || sp.method}: ${formatMoney(sp.amount)}`);
      sumEl.innerHTML = `<strong>Toplam Tahsilat: ${escapeHTML(formatMoney(amt))}</strong><span class="muted small">${escapeHTML(parts.join(' + '))}</span>`;
      sumEl.classList.remove('hidden');
    } else {
      sumEl.classList.add('hidden');
      sumEl.innerHTML = '';
    }
  }

  const box = $('#pay-preview');
  if (amt <= 0) {
    box.className = 'settle-banner balance_due small';
    box.textContent = 'Tahsil edilecek tutarı giriniz.';
    return;
  }
  if (ctx.recRemaining > 0 && amt > ctx.recRemaining + 0.01) {
    box.className = 'settle-banner balance_due small';
    box.textContent = `Girilen toplam tutar (${formatMoney(amt)}) kalan borçtan (${formatMoney(ctx.recRemaining)}) fazla olamaz.`;
    return;
  }
  box.className = 'settle-banner even small';
  if (ctx.recRemaining > 0 && Math.abs(amt - ctx.recRemaining) <= 0.01) {
    box.textContent = 'Tüm kalan borç tamamen kapanır.';
  } else if (amt > ctx.instRemaining + 0.01) {
    const extra = amt - ctx.instRemaining;
    box.textContent = `Bu taksit kapanır ve fazla ödenen ${formatMoney(extra)} otomatik olarak sonraki taksitlerden düşülür.`;
  } else if (amt < ctx.instRemaining - 0.01) {
    const left = ctx.instRemaining - amt;
    box.textContent = `Kısmi ödeme: Bu taksitten ${formatMoney(left)} kalır.`;
  } else {
    box.textContent = 'Bu taksit tamamen kapanır.';
  }
}

function openPayModal(receivableId, suggestedAmount, label, receivableRemaining) {
  const instRem = Number(suggestedAmount || 0);
  const recRem = Math.max(instRem, Number(receivableRemaining || instRem));
  state.payCtx = { instRemaining: instRem, recRemaining: recRem };
  $('#pay-receivable-id').value = receivableId;
  $('#pay-note').value = '';
  const payRecFile = $('#pay-receipt-file');
  if (payRecFile) payRecFile.value = '';
  const list = $('#pay-splits-list');
  if (list) {
    list.innerHTML = buildPaySplitRowHTML('cash', instRem);
  }
  $('#pay-fill-inst-btn').textContent = `Bu Taksit (${formatMoney(instRem)})`;
  $('#pay-fill-all-btn').textContent = `Tüm Kalan Borç (${formatMoney(recRem)})`;
  $('#pay-fill-all-btn').classList.toggle('hidden', recRem <= instRem + 0.01);
  $('#pay-modal-info').textContent = `${label || 'Taksit tahsilatı'} • Toplam kalan borç: ${formatMoney(recRem)}`;
  syncPaySplitRowsUI();
  $('#pay-modal').classList.remove('hidden');
}

function renderEditPkgZones(serviceId, selectedZones) {
  const isManual = serviceId === MANUAL_OPTION;
  const svc = state.services.find((s) => s.id === serviceId);
  const wrap = $('#edit-pkg-zones-wrap');
  const list = $('#edit-pkg-zones-list');
  if ((!isManual && (!svc || !svc.supports_zones)) || !state.zones.length) {
    wrap.classList.add('hidden');
    list.innerHTML = '';
    return;
  }
  const sel = new Set(selectedZones || []);
  list.innerHTML = state.zones.map((z) => `
    <label class="zone-chip">
      <input type="checkbox" value="${escapeHTML(z.name)}" ${sel.has(z.name) ? 'checked' : ''} />
      <span>${escapeHTML(z.name)}</span>
    </label>`).join('');
  wrap.classList.remove('hidden');
}

function renderEditPkgSubTypes(serviceId, selectedVal) {
  toggleManualServiceFields('edit-pkg', serviceId);
  renderSubTypeSelect($('#edit-pkg-subtype-wrap'), $('#edit-pkg-subtype'), $('#edit-pkg-subtype-custom'), serviceId, selectedVal);
}

function addPrefilledProductRowInto(containerSelector, prefill) {
  const list = $(containerSelector);
  if (!list) return null;
  const idx = list.querySelectorAll('[data-prod-row]').length + 1;
  const wrap = document.createElement('div');
  wrap.innerHTML = buildProductSaleRowHTML(idx);
  const rowEl = wrap.firstElementChild;
  list.appendChild(rowEl);

  const sel = rowEl.querySelector('[data-prod-field="select"]');
  const manualInput = rowEl.querySelector('[data-prod-field="manual"]');
  const qtyInput = rowEl.querySelector('[data-prod-field="qty"]');
  const priceInput = rowEl.querySelector('[data-prod-field="price"]');

  if (prefill && prefill.name) {
    const targetName = String(prefill.name).trim().toLocaleLowerCase('tr-TR');
    const matched = state.products.find((p) => String(p.name || '').trim().toLocaleLowerCase('tr-TR') === targetName);
    if (matched && sel) {
      sel.value = matched.id;
    } else if (sel) {
      sel.value = MANUAL_OPTION;
    }
    syncProductSaleRowUI(rowEl);
    if (!matched && manualInput) {
      manualInput.value = prefill.name;
    }
    if (qtyInput) qtyInput.value = String(Math.max(1, Number(prefill.qty || 1)));
    if (priceInput) priceInput.value = Number(prefill.unit_price || 0).toFixed(2);
  } else {
    syncProductSaleRowUI(rowEl);
  }

  const rm = rowEl.querySelector('[data-prod-remove]');
  if (rm) rm.classList.remove('hidden');
  return rowEl;
}

function refreshEditPkgProductsChrome() {
  const rows = Array.from(document.querySelectorAll('#edit-pkg-products-list [data-prod-row]'));
  let prodSum = 0;
  rows.forEach((row, i) => {
    const lbl = row.querySelector('[data-prod-idx]');
    if (lbl) lbl.textContent = `${i + 1}. Ürün`;
    const rm = row.querySelector('[data-prod-remove]');
    if (rm) rm.classList.remove('hidden');
    const qty = Math.max(1, Number(row.querySelector('[data-prod-field="qty"]')?.value || 1));
    const unit = Math.max(0, Number(row.querySelector('[data-prod-field="price"]')?.value || 0));
    prodSum += qty * unit;
  });
  const noteEl = $('#edit-pkg-total-note');
  if (noteEl) {
    const svcPrice = Math.max(0, Number($('#edit-pkg-price')?.value || 0));
    if (rows.length > 0) {
      const grand = Math.round((svcPrice + prodSum) * 100) / 100;
      noteEl.textContent = `Hizmet: ${formatMoney(svcPrice)} + Ürünler: ${formatMoney(prodSum)} = Toplam: ${formatMoney(grand)} (taksitler otomatik güncellenir).`;
    } else {
      noteEl.textContent = 'Paket fiyatı veya ürünler değiştiğinde kalan ödenmemiş taksit tutarları otomatik güncellenir.';
    }
  }
}

function openEditPackageModal(pkgId) {
  const pkg = state.packages.find((p) => p.id === pkgId);
  if (!pkg) return;
  $('#edit-pkg-id').value = pkg.id;
  $('#edit-pkg-service').innerHTML = state.services
    .map((s) => `<option value="${escapeHTML(s.id)}" ${s.id === pkg.service_id ? 'selected' : ''}>${escapeHTML(s.name)}</option>`)
    .join('')
    + `<option value="${MANUAL_OPTION}">+ Listede yok — Manuel hizmet yaz...</option>`;
  $('#edit-pkg-manual-service').value = '';
  $('#edit-pkg-manual-subtype').value = '';
  $('#edit-pkg-total').value = Number(pkg.total_sessions || 1);
  $('#edit-pkg-remaining').value = Number(pkg.remaining_sessions || 0);
  $('#edit-pkg-price').value = Number(pkg.package_price || 0);
  populateStaffPicker('#edit-pkg-staff-select', '#edit-pkg-staff-manual', pkg.assigned_staff_name || '', '— Belirtilmedi (Müşteri tercihi) —');
  renderEditPkgSubTypes(pkg.service_id, pkg.sub_type || '');
  renderEditPkgZones(pkg.service_id, pkg.zone_names || []);

  const prodList = $('#edit-pkg-products-list');
  if (prodList) {
    prodList.innerHTML = '';
    const linkedRec = state.receivables.find(
      (r) => r.status !== 'cancelled' && (r.package_id === pkg.id || (pkg.bundle_id && r.bundle_id === pkg.bundle_id))
    );
    const existingProds = linkedRec && Array.isArray(linkedRec.product_items) ? linkedRec.product_items : [];
    existingProds.forEach((pr) => addPrefilledProductRowInto('#edit-pkg-products-list', pr));
    refreshEditPkgProductsChrome();
  }
  $('#edit-package-modal').classList.remove('hidden');
}

function buildEditBundleItemHTML(idx, pkg) {
  const isNew = !pkg;
  const hasServices = state.services.length > 0;
  const selectedSvcId = pkg ? pkg.service_id : (hasServices ? state.services[0].id : MANUAL_OPTION);
  const svcOptions = state.services
    .map((s) => `<option value="${escapeHTML(s.id)}" ${s.id === selectedSvcId ? 'selected' : ''}>${escapeHTML(s.name)}</option>`)
    .join('')
    + `<option value="${MANUAL_OPTION}" ${selectedSvcId === MANUAL_OPTION ? 'selected' : ''}>+ Listede yok — Manuel hizmet yaz...</option>`;

  const totalVal = pkg ? Number(pkg.total_sessions || 1) : 6;
  const remVal = pkg ? Number(pkg.remaining_sessions || 0) : totalVal;
  const priceVal = pkg ? Number(pkg.package_price || 0) : 0;

  return `
    <div class="sale-item-card" data-eb-item data-pkg-id="${escapeHTML(pkg ? pkg.id : '')}">
      <div class="sale-item-header">
        <strong class="small" data-eb-item-title>Hizmet #${idx + 1}${isNew ? ' (Yeni)' : ''}</strong>
        <button type="button" class="btn xs danger-outline" data-eb-remove-item>Kaldır</button>
      </div>
      <label>Hizmet
        <select data-eb-field="service" required>${svcOptions}</select>
      </label>
      <div data-eb-manual-wrap class="hidden">
        <label>Hizmet Adı (Manuel)
          <input data-eb-field="manual-service" placeholder="Örn: Cilt Bakımı, İpek Kirpik, G5" />
        </label>
      </div>
      <div data-eb-subtypes-wrap class="split-box" style="padding:8px 10px;">
        <div class="small muted" style="margin-bottom:5px;">Alt Başlıklar / Çeşitler (Opsiyonel)</div>
        <div data-eb-subtypes-list class="zone-chip-grid"></div>
        <div class="subtype-inline-add">
          <input type="text" data-eb-add-subtype-input placeholder="Yeni alt başlık ekle..." />
          <button type="button" class="btn xs ghost" data-eb-add-subtype-btn>+ Ekle</button>
        </div>
      </div>
      <div data-eb-zones-wrap class="split-box hidden" style="padding:8px 10px;">
        <div class="small muted" style="margin-bottom:5px;">Bölgeler (opsiyonel)</div>
        <div data-eb-zones-list class="zone-chip-grid"></div>
      </div>
      <div class="grid-3">
        <label>Toplam Seans
          <input data-eb-field="total" type="number" min="1" value="${totalVal}" required />
        </label>
        <label>Kalan Seans
          <input data-eb-field="remaining" type="number" min="0" value="${remVal}" required />
        </label>
        <label>Ücret (₺)
          <input data-eb-field="price" type="number" min="0" step="0.01" value="${priceVal}" required />
        </label>
      </div>
    </div>`;
}

function syncEditBundleRowUI(rowEl, preselectedSubType, preselectedZones) {
  if (!rowEl) return;
  const svcVal = rowEl.querySelector('[data-eb-field="service"]').value;
  const isManual = svcVal === MANUAL_OPTION;
  const manualWrap = rowEl.querySelector('[data-eb-manual-wrap]');
  const manualInput = rowEl.querySelector('[data-eb-field="manual-service"]');
  manualWrap.classList.toggle('hidden', !isManual);
  manualInput.required = isManual;
  if (!isManual) manualInput.value = '';

  const svc = state.services.find((s) => s.id === svcVal);
  const subListEl = rowEl.querySelector('[data-eb-subtypes-list]');
  const knownSubs = svc && Array.isArray(svc.sub_types) ? svc.sub_types.slice() : [];
  const preSubs = String(preselectedSubType || '').split(',').map((x) => x.trim()).filter(Boolean);
  for (const ps of preSubs) {
    if (!knownSubs.some((k) => k.toLocaleLowerCase('tr-TR') === ps.toLocaleLowerCase('tr-TR'))) {
      knownSubs.push(ps);
    }
  }
  const preSet = new Set(preSubs.map((x) => x.toLocaleLowerCase('tr-TR')));
  subListEl.innerHTML = knownSubs.map((st) => `
    <label class="zone-chip">
      <input type="checkbox" data-eb-subtype-cb value="${escapeHTML(st)}" ${preSet.has(st.toLocaleLowerCase('tr-TR')) ? 'checked' : ''} />
      <span>${escapeHTML(st)}</span>
    </label>`).join('');

  const zonesWrap = rowEl.querySelector('[data-eb-zones-wrap]');
  const zonesList = rowEl.querySelector('[data-eb-zones-list]');
  if ((!isManual && (!svc || !svc.supports_zones)) || !state.zones.length) {
    zonesWrap.classList.add('hidden');
    zonesList.innerHTML = '';
  } else {
    const zSet = new Set(preselectedZones || []);
    zonesList.innerHTML = state.zones.map((z) => `
      <label class="zone-chip">
        <input type="checkbox" value="${escapeHTML(z.name)}" ${zSet.has(z.name) ? 'checked' : ''} />
        <span>${escapeHTML(z.name)}</span>
      </label>`).join('');
    zonesWrap.classList.remove('hidden');
  }
}

function refreshEditBundleChrome() {
  const rows = Array.from(document.querySelectorAll('#edit-bundle-items-list [data-eb-item]'));
  let total = 0;
  rows.forEach((row, idx) => {
    const isNew = !row.dataset.pkgId;
    const titleEl = row.querySelector('[data-eb-item-title]');
    if (titleEl) titleEl.textContent = `Hizmet #${idx + 1}${isNew ? ' (Yeni)' : ''}`;
    const rmBtn = row.querySelector('[data-eb-remove-item]');
    if (rmBtn) rmBtn.classList.toggle('hidden', rows.length <= 1);
    total += Math.max(0, Number(row.querySelector('[data-eb-field="price"]')?.value || 0));
  });
  const prodRows = Array.from(document.querySelectorAll('#edit-bundle-products-list [data-prod-row]'));
  prodRows.forEach((pr, idx) => {
    const lbl = pr.querySelector('[data-prod-idx]');
    if (lbl) lbl.textContent = `${idx + 1}. Ürün`;
    const rm = pr.querySelector('[data-prod-remove]');
    if (rm) rm.classList.remove('hidden');
    const qty = Math.max(1, Number(pr.querySelector('[data-prod-field="qty"]')?.value || 1));
    const unit = Math.max(0, Number(pr.querySelector('[data-prod-field="price"]')?.value || 0));
    total += qty * unit;
  });
  $('#edit-bundle-total-display').textContent = formatMoney(Math.round(total * 100) / 100);
}

function addEditBundleRow(pkg) {
  const container = $('#edit-bundle-items-list');
  const idx = container.querySelectorAll('[data-eb-item]').length;
  const temp = document.createElement('div');
  temp.innerHTML = buildEditBundleItemHTML(idx, pkg).trim();
  const rowEl = temp.firstElementChild;
  container.appendChild(rowEl);
  syncEditBundleRowUI(rowEl, pkg ? pkg.sub_type : '', pkg ? pkg.zone_names : []);
  refreshEditBundleChrome();
  return rowEl;
}

function openEditBundleModal(bundleId) {
  const pkgs = state.packages.filter(
    (p) => p.bundle_id === bundleId && p.status !== 'cancelled_settled' && p.status !== 'transferred'
  );
  if (!pkgs.length) return;
  $('#edit-bundle-id').value = bundleId;
  $('#edit-bundle-items-list').innerHTML = '';
  pkgs.forEach((p) => addEditBundleRow(p));
  const bundleStaff = (pkgs.find((p) => p.assigned_staff_name) || {}).assigned_staff_name || '';
  populateStaffPicker('#edit-bundle-staff-select', '#edit-bundle-staff-manual', bundleStaff, '— Belirtilmedi (Müşteri tercihi) —');
  const prodList = $('#edit-bundle-products-list');
  if (prodList) {
    prodList.innerHTML = '';
    const linkedRec = state.receivables.find((r) => r.status !== 'cancelled' && r.bundle_id === bundleId);
    const existingProds = linkedRec && Array.isArray(linkedRec.product_items) ? linkedRec.product_items : [];
    existingProds.forEach((pr) => addPrefilledProductRowInto('#edit-bundle-products-list', pr));
  }
  refreshEditBundleChrome();
  $('#edit-bundle-modal').classList.remove('hidden');
}

function openEditSessionModal(eventId, customerIdOverride) {
  const s = (state.customerSessions || []).find((x) => x.id === eventId)
    || ((state.completedSessionsPage && state.completedSessionsPage.items) || []).find((x) => x.id === eventId);
  if (!s) return;
  const d = new Date(s.performed_at);
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  $('#edit-sess-id').value = s.id;
  const custEl = $('#edit-sess-cust-id');
  if (custEl) custEl.value = customerIdOverride || s.customer_id || state.selectedCustomerId || '';
  const svcTitle = s.sub_type ? `${s.service_name} — ${s.sub_type}` : s.service_name;
  $('#edit-sess-info').textContent = `${s.customer_name ? s.customer_name + ' • ' : ''}${svcTitle} — ${s.session_no}. Seans / ${s.total_sessions}`;
  $('#edit-sess-date').value = `${y}-${m}-${day}`;
  populateStaffPicker('#edit-sess-staff-select', '#edit-sess-staff-manual', s.staff_name || '', '— Personel seçilmedi —');
  if ($('#edit-sess-device')) $('#edit-sess-device').value = s.device_name || '';
  if ($('#edit-sess-joule')) $('#edit-sess-joule').value = s.energy_joule || '';
  if ($('#edit-sess-pulse')) $('#edit-sess-pulse').value = s.pulse_ms || '';
  if ($('#edit-sess-spot')) $('#edit-sess-spot').value = s.spot_mm || '';
  if ($('#edit-sess-reaction')) $('#edit-sess-reaction').value = s.skin_reaction || '';
  $('#edit-sess-note').value = s.note || '';
  $('#edit-session-modal').classList.remove('hidden');
}

function openEditInstallmentModal(instId, dueDate, amount, label) {
  $('#edit-inst-id').value = instId;
  $('#edit-inst-info').textContent = label || 'Taksit düzenle';
  $('#edit-inst-due').value = dueDate || todayISO();
  $('#edit-inst-amount').value = Number(amount || 0).toFixed(2);
  $('#edit-installment-modal').classList.remove('hidden');
}

function openRefundPaymentModal(txId) {
  const tx = state.customerTransactions.find((t) => t.id === txId);
  if (!tx) return;
  const rec = state.receivables.find((r) => r.id === tx.receivable_id);
  const recNetPaid = rec
    ? Math.max(0, Math.round((Number(rec.paid_amount || 0) - Number(rec.refunded_amount || 0)) * 100) / 100)
    : Number(tx.total_amount || 0);
  const maxRefund = Math.min(Number(tx.total_amount || 0), recNetPaid);
  const dt = new Date(tx.created_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' });
  const firstMethod = (Array.isArray(tx.splits) && tx.splits[0] && tx.splits[0].method) || 'cash';
  const methods = (tx.splits || []).map((sp) => METHOD_LABELS[sp.method] || sp.method).join(' + ') || 'Ödeme';

  $('#refund-pay-tx-id').value = tx.id;
  $('#refund-pay-info').textContent = `+${formatMoney(tx.total_amount)} • ${methods} • ${dt}${tx.note ? ' • ' + tx.note : ''}`;
  const amtEl = $('#refund-pay-amount');
  amtEl.value = (maxRefund > 0 ? maxRefund : Number(tx.total_amount || 0)).toFixed(2);
  amtEl.max = String(maxRefund > 0 ? maxRefund : Number(tx.total_amount || 0));
  const methodEl = $('#refund-pay-method');
  methodEl.value = ['cash', 'credit_card', 'bank_transfer'].includes(firstMethod) ? firstMethod : 'cash';
  $('#refund-pay-note').value = '';
  $('#refund-payment-modal').classList.remove('hidden');
}

function openEditCustomerModal() {
  const c = state.customers.find((x) => x.id === state.selectedCustomerId);
  if (!c) return;
  $('#edit-cust-name').value = c.full_name || '';
  $('#edit-cust-phone').value = c.phone || '';
  if ($('#edit-cust-tc')) $('#edit-cust-tc').value = c.tc_kimlik_no || '';
  $('#edit-cust-address').value = c.address || '';
  if ($('#edit-cust-birth')) $('#edit-cust-birth').value = c.birth_date || '';
  $('#edit-cust-skin').value = c.skin_type_notes || '';
  $('#edit-cust-hair').value = c.hair_type || '';
  $('#edit-cust-concern').value = c.skin_concern || '';
  if (typeof renderMedicalFlagCheckboxes === 'function') {
    renderMedicalFlagCheckboxes('#edit-cust-med-flags', c.medical_flags || []);
  }
  if ($('#edit-cust-med-alert')) $('#edit-cust-med-alert').value = c.medical_alert || '';
  populateStaffPicker('#edit-cust-staff-select', '#edit-cust-staff-manual', c.preferred_staff_name || '', '— Belirtilmedi (Fark Etmez) —');
  $('#edit-customer-modal').classList.remove('hidden');
}

function buildProductSaleRowHTML(idx) {
  const options = state.products.length
    ? state.products.map((p) => {
        const stockLabel = p.track_stock ? ` • Stok: ${Number(p.stock_qty || 0)}` : '';
        return `<option value="${escapeHTML(p.id)}" data-price="${Number(p.default_price || 0)}">${escapeHTML(p.name)}${Number(p.default_price || 0) > 0 ? ` (${escapeHTML(formatMoney(p.default_price))})` : ''}${stockLabel}</option>`;
      }).join('')
    : '';
  const defaultIsManual = state.products.length === 0;
  return `
    <div class="prod-compact-row" data-prod-row>
      <div class="prod-compact-grid">
        <span class="prod-compact-idx muted small" data-prod-idx>${idx}.</span>
        <select data-prod-field="select" aria-label="Ürün seçin">
          ${options}
          <option value="${MANUAL_OPTION}" ${defaultIsManual ? 'selected' : ''}>+ Manuel ürün yaz...</option>
        </select>
        <input data-prod-field="qty" type="number" min="1" max="99" value="1" title="Adet" aria-label="Adet" required />
        <input data-prod-field="price" type="number" min="0.01" step="0.01" value="" placeholder="Fiyat (₺)" title="Birim Fiyat (₺)" aria-label="Birim Fiyat" required />
        <button type="button" class="btn xs danger-outline hidden" data-prod-remove title="Bu ürünü kaldır">×</button>
      </div>
      <div class="${defaultIsManual ? '' : 'hidden'}" data-prod-manual-wrap style="margin-top:6px;">
        <input data-prod-field="manual" placeholder="Ürün adını yazın (Örn: Güneş Kremi SPF 50, Başlık...)" ${defaultIsManual ? 'required' : ''} />
      </div>
    </div>`;
}

function syncProductSaleRowUI(rowEl) {
  const sel = rowEl.querySelector('[data-prod-field="select"]');
  const manualWrap = rowEl.querySelector('[data-prod-manual-wrap]');
  const manualInput = rowEl.querySelector('[data-prod-field="manual"]');
  const priceInput = rowEl.querySelector('[data-prod-field="price"]');
  const isManual = !sel || sel.value === MANUAL_OPTION;
  if (manualWrap) manualWrap.classList.toggle('hidden', !isManual);
  if (manualInput) manualInput.required = isManual;
  if (!isManual && sel) {
    const prod = state.products.find((p) => p.id === sel.value);
    if (prod && Number(prod.default_price || 0) > 0) {
      priceInput.value = Number(prod.default_price).toFixed(2);
    }
  }
}

function refreshProductSaleChrome() {
  const rows = Array.from(document.querySelectorAll('#product-sale-items [data-prod-row]'));
  rows.forEach((row, i) => {
    const lbl = row.querySelector('[data-prod-idx]');
    if (lbl) lbl.textContent = `${i + 1}.`;
    const rm = row.querySelector('[data-prod-remove]');
    if (rm) rm.classList.toggle('hidden', rows.length <= 1);
  });
  syncProdSplitsFromModeOrPrice();
}

function addProductSaleRow() {
  const list = $('#product-sale-items');
  const idx = list.querySelectorAll('[data-prod-row]').length + 1;
  const wrap = document.createElement('div');
  wrap.innerHTML = buildProductSaleRowHTML(idx);
  const rowEl = wrap.firstElementChild;
  list.appendChild(rowEl);
  syncProductSaleRowUI(rowEl);
  refreshProductSaleChrome();
  return rowEl;
}

function updateProductSalePreview() {
  const { total, itemCount } = getProductSaleTotalAmount();
  const mode = $('#prod-pay-mode')?.value || 'cash_full';
  const instFields = $('#prod-installment-fields');
  if (instFields) instFields.classList.toggle('hidden', mode !== 'installment');

  const { splits, total: splitsTotal } = readProdSplits();
  const splitText = splits.length > 1
    ? ` (${splits.map((sp) => `${METHOD_LABELS[sp.method] || sp.method}: ${formatMoney(sp.amount)}`).join(' + ')})`
    : (splits[0] ? ` (${METHOD_LABELS[splits[0].method] || splits[0].method})` : '');

  const prev = $('#prod-sale-preview');
  if (!prev) return;
  if (total <= 0) {
    prev.className = 'settle-banner even small';
    prev.textContent = 'Ürün fiyatı girdiğinizde toplam tutar ve ödeme planı burada görünür.';
    return;
  }
  if (mode === 'cash_full') {
    if (splitsTotal > 0 && Math.abs(splitsTotal - total) > 0.01) {
      prev.className = 'settle-banner balance_due small';
      prev.textContent = `Parçalı ödeme toplamı (${formatMoney(splitsTotal)}) ürün toplamına (${formatMoney(total)}) eşit olmalıdır.`;
      return;
    }
    prev.className = 'settle-banner even small';
    prev.textContent = `Toplam (${itemCount} adet): ${formatMoney(total)} • Peşin${splitText} olarak anında tahsil edilecek.`;
    return;
  }
  const down = splitsTotal > 0 ? splitsTotal : Math.max(0, Math.round(Number($('#prod-down')?.value || 0) * 100) / 100);
  const instCount = Math.max(1, Number($('#prod-inst-count')?.value || 1));
  const rem = Math.max(0, Math.round((total - down) * 100) / 100);
  if (down > total + 0.001) {
    prev.className = 'settle-banner balance_due small';
    prev.textContent = 'Peşinat toplam tutardan fazla olamaz.';
    return;
  }
  prev.className = 'settle-banner even small';
  if (rem <= 0.001) {
    prev.textContent = `Toplam: ${formatMoney(total)} • Tamamı peşinat${splitText} olarak kapanır.`;
  } else {
    const each = Math.round((rem / instCount) * 100) / 100;
    prev.textContent = `Toplam: ${formatMoney(total)} • Peşinat: ${formatMoney(down)}${down > 0 ? splitText : ''} • Kalan ${formatMoney(rem)} (${instCount} × ~${formatMoney(each)})`;
  }
}

function openProductSaleModal() {
  if (!state.selectedCustomerId) return;
  $('#product-sale-form').reset();
  $('#product-sale-items').innerHTML = '';
  $('#prod-pay-mode').value = 'cash_full';
  state.prodDownTarget = 0;
  $('#prod-down').value = '0';
  $('#prod-inst-count').value = '1';
  $('#prod-first-due').value = todayISO(30);
  const fEl = $('#prod-receipt-file');
  if (fEl) fEl.value = '';
  const pSplits = $('#prod-splits-list');
  if (pSplits) {
    pSplits.innerHTML = buildProdSplitRowHTML('cash', '');
  }
  addProductSaleRow();
  syncProdSplitsFromModeOrPrice();
  $('#product-sale-modal').classList.remove('hidden');
}
