// MinimalDerma — Customer report, Bank receipt/dekont attachments & 3-up A4 Tahsilat Makbuzu.
async function openCustomerReport(customerId) {
  try {
    const rep = await api(`/api/v1/customers/${customerId}/report`);
    const c = rep.customer;
    const sm = rep.summary;

    const pkgRows = (rep.packages || []).length
      ? rep.packages.map((p) => `
          <tr>
            <td>${escapeHTML(p.service_name)}${p.zone_names && p.zone_names.length ? `<div class="muted small">${escapeHTML(p.zone_names.join(', '))}</div>` : ''}</td>
            <td>${p.used_sessions} / ${p.total_sessions}</td>
            <td><strong>${p.remaining_sessions}</strong></td>
            <td>${formatMoney(p.package_price)}</td>
            <td>${escapeHTML(p.created_at)}</td>
          </tr>`).join('')
      : '<tr><td colspan="5" class="muted">Paket kaydı yok.</td></tr>';

    const sessRows = (rep.appointments || []).length
      ? rep.appointments.map((a) => `
          <tr>
            <td>${escapeHTML(a.local_date)} ${escapeHTML(a.local_time_range)}</td>
            <td>${escapeHTML(a.service_name)}${a.zone_names && a.zone_names.length ? ` (${escapeHTML(a.zone_names.join(', '))})` : ''}</td>
            <td>${escapeHTML(a.session_notes || '—')}</td>
          </tr>`).join('')
      : '<tr><td colspan="3" class="muted">Seans kaydı yok.</td></tr>';

    const txRows = (rep.transactions || []).length
      ? rep.transactions.map((t) => `
          <tr>
            <td>${escapeHTML(t.local_time)}</td>
            <td>${t.tx_type === 'refund' ? 'İade' : 'Ödeme'}</td>
            <td>${escapeHTML((t.methods || []).join(' + '))}</td>
            <td><strong>${t.tx_type === 'refund' ? '-' : '+'}${formatMoney(t.total_amount)}</strong></td>
            <td>${escapeHTML(t.note || '—')}</td>
          </tr>`).join('')
      : '<tr><td colspan="5" class="muted">Ödeme hareketi yok.</td></tr>';

    $('#print-sheet').innerHTML = `
      <div class="slip-header">
        <h2>${escapeHTML(rep.salon_name)}</h2>
        <div class="slip-subtitle">Müşteri Seans ve Ödeme Dökümü</div>
        <div class="slip-ref">Tarih: ${escapeHTML(rep.generated_at)}</div>
      </div>
      <table class="slip-table">
        <tr><td>Müşteri</td><td><strong>${escapeHTML(c.full_name)}</strong></td></tr>
        <tr><td>Telefon</td><td>${escapeHTML(c.phone)}</td></tr>
        <tr><td>Not</td><td>${escapeHTML(c.skin_type_notes || '—')}</td></tr>
      </table>
      <div class="report-kpi-row">
        <div class="report-kpi"><span>Yapılan Seans</span><strong>${sm.completed_sessions}</strong></div>
        <div class="report-kpi"><span>Kalan Paket Seansı</span><strong>${sm.package_remaining_sessions} / ${sm.package_total_sessions}</strong></div>
        <div class="report-kpi"><span>Toplam Ödenen</span><strong>${formatMoney(sm.total_paid)}</strong></div>
        <div class="report-kpi"><span>Kalan Borç</span><strong>${formatMoney(sm.remaining_balance)}</strong></div>
      </div>
      <h4 class="report-sec-title">1. Seans Paketleri</h4>
      <table class="report-table">
        <thead><tr><th>Hizmet / Bölgeler</th><th>Kullanılan</th><th>Kalan</th><th>Tutar</th><th>Tarih</th></tr></thead>
        <tbody>${pkgRows}</tbody>
      </table>
      <h4 class="report-sec-title">2. Yapılan Seanslar</h4>
      <table class="report-table">
        <thead><tr><th>Tarih</th><th>Hizmet / Bölge</th><th>Not</th></tr></thead>
        <tbody>${sessRows}</tbody>
      </table>
      <h4 class="report-sec-title">3. Ödeme Hareketleri</h4>
      <table class="report-table">
        <thead><tr><th>Tarih</th><th>İşlem</th><th>Yöntem</th><th>Tutar</th><th>Açıklama</th></tr></thead>
        <tbody>${txRows}</tbody>
      </table>
      <div class="slip-footer">${escapeHTML(rep.salon_name)} • ${escapeHTML(rep.generated_at)}</div>
    `;
    $('#print-modal-title').textContent = 'Müşteri Döküm Raporu';
    $('#print-modal-dialog').classList.remove('xl');
    setPrintOrientation(false);
    $('#print-modal').classList.remove('hidden');
  } catch (err) {
    showToast('Rapor hazırlanamadı: ' + err.message, 'error');
  }
}

function readFileAsDataURL(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener('load', () => resolve(String(reader.result || '')));
    reader.addEventListener('error', () => reject(new Error('Dosya okunamadı.')));
    reader.readAsDataURL(file);
  });
}

async function prepareReceiptAttachment(file) {
  if (!file) return { name: '', data: '' };
  const type = String(file.type || '').toLowerCase();
  if (type === 'application/pdf') {
    if (file.size > 4 * 1024 * 1024) {
      throw new Error('PDF dekont dosyası en fazla 4 MB olabilir.');
    }
    const data = await readFileAsDataURL(file);
    return { name: file.name || 'dekont.pdf', data };
  }
  if (!['image/png', 'image/jpeg', 'image/jpg', 'image/webp'].includes(type)) {
    throw new Error('Yalnızca PNG, JPG, WebP veya PDF dekont yüklenebilir.');
  }

  const rawURL = await readFileAsDataURL(file);
  if (file.size <= 500 * 1024) {
    return { name: file.name || 'dekont.jpg', data: rawURL };
  }

  // Auto-resize large smartphone photos cleanly to keep storage fast & lean.
  return new Promise((resolve, reject) => {
    const img = new Image();
    img.addEventListener('load', () => {
      const maxDim = 1600;
      let w = img.width;
      let h = img.height;
      if (w > maxDim || h > maxDim) {
        const scale = maxDim / Math.max(w, h);
        w = Math.round(w * scale);
        h = Math.round(h * scale);
      }
      const canvas = document.createElement('canvas');
      canvas.width = w;
      canvas.height = h;
      const ctx = canvas.getContext('2d');
      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, w, h);
      ctx.drawImage(img, 0, 0, w, h);
      const compressed = canvas.toDataURL('image/jpeg', 0.82);
      const cleanName = (file.name || 'dekont').replace(/\.[^.]+$/, '') + '.jpg';
      resolve({ name: cleanName, data: compressed });
    });
    img.addEventListener('error', () => reject(new Error('Görsel okunamadı.')));
    img.src = rawURL;
  });
}

function intToTurkishWords(n) {
  const num = Math.floor(Math.max(0, Number(n) || 0));
  if (num === 0) return 'Sıfır';
  const ones = ['', 'Bir', 'İki', 'Üç', 'Dört', 'Beş', 'Altı', 'Yedi', 'Sekiz', 'Dokuz'];
  const tens = ['', 'On', 'Yirmi', 'Otuz', 'Kırk', 'Elli', 'Altmış', 'Yetmiş', 'Seksen', 'Doksan'];
  const scales = ['', 'Bin', 'Milyon', 'Milyar'];

  function chunkToWords(c) {
    const parts = [];
    const h = Math.floor(c / 100);
    const t = Math.floor((c % 100) / 10);
    const o = c % 10;
    if (h === 1) parts.push('Yüz');
    else if (h > 1) parts.push(ones[h], 'Yüz');
    if (t > 0) parts.push(tens[t]);
    if (o > 0) parts.push(ones[o]);
    return parts.join(' ');
  }

  const parts = [];
  let rem = num;
  let scaleIdx = 0;
  while (rem > 0 && scaleIdx < scales.length) {
    const chunk = rem % 1000;
    if (chunk > 0) {
      if (scaleIdx === 1 && chunk === 1) {
        parts.unshift('Bin');
      } else {
        const w = chunkToWords(chunk);
        parts.unshift(scales[scaleIdx] ? `${w} ${scales[scaleIdx]}` : w);
      }
    }
    rem = Math.floor(rem / 1000);
    scaleIdx++;
  }
  return parts.join(' ');
}

function amountToTurkishWords(amount) {
  const totalCents = Math.round(Math.max(0, Number(amount || 0)) * 100);
  const lira = Math.floor(totalCents / 100);
  const kurus = totalCents % 100;
  const liraText = intToTurkishWords(lira);
  if (kurus > 0) {
    return `Yalnız ${liraText} TL ${intToTurkishWords(kurus)} Kuruş`;
  }
  return `Yalnız ${liraText}`;
}

function formatMakbuzSiraNo(txId) {
  const hex = String(txId || '').replace(/[^0-9a-f]/gi, '').slice(0, 6);
  if (!hex) return '000001';
  const n = (parseInt(hex, 16) % 999999) + 1;
  return String(n).padStart(6, '0');
}

function buildMakbuzServicesLine(customer, rec, packagesOverride = null) {
  const svcMap = Object.fromEntries(state.services.map((s) => [s.id, s.name]));
  const srcPkgs = Array.isArray(packagesOverride) ? packagesOverride : state.packages;
  const allCustPkgs = srcPkgs.filter(
    (p) => p.customer_id === customer.id && p.status !== 'cancelled_settled' && p.status !== 'transferred'
  );
  let pkgs = allCustPkgs;
  if (rec) {
    if (rec.bundle_id) {
      pkgs = allCustPkgs.filter((p) => p.bundle_id === rec.bundle_id);
    } else if (rec.package_id) {
      pkgs = allCustPkgs.filter((p) => p.id === rec.package_id);
    } else {
      // Standalone retail product or custom receivable (never mix with unrelated service packages!)
      pkgs = [];
    }
  } else {
    const activeOnly = allCustPkgs.filter((p) => !isPackageArchived(p));
    if (activeOnly.length > 0) pkgs = activeOnly;
  }
  const items = [];
  const itemsList = [];
  for (const p of pkgs) {
    const name = formatPackageServiceName(p, svcMap);
    const zones = Array.isArray(p.zone_names) && p.zone_names.length ? p.zone_names.join(', ') : '';
    const meta = [];
    if (Number(p.total_sessions || 0) > 0) meta.push(`${p.total_sessions}s`);
    if (Number(p.package_price || 0) > 0) meta.push(formatMoney(p.package_price));
    items.push(`${name}${zones ? ` [${zones}]` : ''}${meta.length ? ` (${meta.join(' • ')})` : ''}`);
    itemsList.push({
      title: name,
      detail: [zones, Number(p.total_sessions || 0) > 0 ? `${p.total_sessions} seans` : ''].filter(Boolean).join(' • '),
      price: Number(p.package_price || 0),
    });
  }
  const bundledProds = rec && Array.isArray(rec.product_items) ? rec.product_items : [];
  let prodSum = 0;
  for (const pr of bundledProds) {
    const prTotal = Number(pr.total_price || 0);
    prodSum += prTotal;
    const nm = pr.qty > 1 ? `${pr.name} × ${pr.qty}` : pr.name;
    items.push(`Ürün: ${nm}${prTotal > 0 ? ` (${formatMoney(prTotal)})` : ''}`);
    itemsList.push({
      title: `Ürün: ${nm}`,
      detail: '',
      price: prTotal,
    });
  }
  if (!itemsList.length && rec && rec.description) {
    itemsList.push({
      title: rec.description,
      detail: '',
      price: Number(rec.total_amount || 0),
    });
  }
  const pkgSum = pkgs.length
    ? pkgs.reduce((acc, p) => acc + Number(p.package_price || 0), 0) + prodSum
    : Number((rec && rec.total_amount) || 0);
  const isProductOnly = pkgs.length === 0 && (bundledProds.length > 0 || Boolean(rec && !rec.package_id && !rec.bundle_id));
  return {
    text: items.length ? items.join(' + ') : ((rec && rec.description) || '—'),
    itemsList,
    count: pkgs.length + bundledProds.length || (rec ? 1 : 0),
    total: Math.round(pkgSum * 100) / 100,
    isProductOnly,
  };
}

function getSavedMakbuzFormat() {
  try {
    const saved = localStorage.getItem('salon_makbuz_format');
    if (saved === 'a4_3up' || saved === 'thermal80') return saved;
  } catch (_) {}
  return 'thermal80';
}

function setMakbuzFormat(mode) {
  const next = mode === 'a4_3up' ? 'a4_3up' : 'thermal80';
  try {
    localStorage.setItem('salon_makbuz_format', next);
  } catch (_) {}
  if (state.activeMakbuzCtx) {
    renderMakbuz3Up(state.activeMakbuzCtx);
  }
}

function buildThermal80MakbuzHTML(ctx) {
  const { customer, siraNo, dateStr, dateTimeStr, noteText, remainingDebt, servicesInfo, paymentLines, grandTotal } = ctx;
  const prof = state.salonProfile || {};
  const salonName = prof.display_name || prof.salon_name || (state.user && state.user.full_name) || 'MinimalDerma';
  const salonTagline = prof.tagline || 'Epilasyon & Güzellik Merkezi';
  const salonAddr = prof.address || '';
  const salonPhone = prof.phone || '';
  const wordsText = amountToTurkishWords(grandTotal);

  const svcRowsHTML = (servicesInfo && Array.isArray(servicesInfo.itemsList) && servicesInfo.itemsList.length)
    ? servicesInfo.itemsList.map((it) => `
        <div class="th-item">
          <div class="th-item-row">
            <span class="th-item-name">• ${escapeHTML(it.title)}</span>
            ${it.price > 0 ? `<span class="th-item-amt">${escapeHTML(formatMoney(it.price))}</span>` : ''}
          </div>
          ${it.detail ? `<div class="th-item-sub">${escapeHTML(it.detail)}</div>` : ''}
        </div>`).join('')
    : `<div class="th-item"><div class="th-item-name">${escapeHTML((servicesInfo && servicesInfo.text) || '—')}</div></div>`;

  const payLines = Array.isArray(paymentLines) && paymentLines.length
    ? paymentLines
    : [{ methodLabel: 'Tahsilat', amount: grandTotal, reference: '' }];
  const payRowsHTML = payLines.map((pl) => `
    <div class="th-kv">
      <span>${escapeHTML(pl.methodLabel)}${pl.reference ? ` (${escapeHTML(pl.reference)})` : ''}</span>
      <strong>${escapeHTML(formatMoney(pl.amount))}</strong>
    </div>`).join('');

  const remNum = Number(remainingDebt || 0);
  const debtBoxHTML = remNum > 0.005
    ? `<div class="th-debt-box"><span>KALAN BORÇ</span><strong>${escapeHTML(formatMoney(remNum))}</strong></div>`
    : `<div class="th-debt-box th-debt-paid"><span>DURUM</span><strong>BORÇ KAPANDI ✓</strong></div>`;

  const isProdOnly = Boolean(ctx.isProductOnly || (servicesInfo && servicesInfo.isProductOnly));
  const isUnpaidSlip = Boolean(ctx.isUnpaidSlip);
  const docHeading = isUnpaidSlip
    ? 'ÜRÜN TESLİM / BORÇ FİŞİ'
    : (isProdOnly ? 'ÜRÜN SATIŞ MAKBUZU' : 'TAHSİLAT MAKBUZU');
  const secHeading = isProdOnly ? 'SATILAN ÜRÜNLER' : 'ALINAN HİZMETLER VE DETAYLARI';
  const sumLabel = isProdOnly ? 'Ürün Toplamı' : 'Paket / İşlem Toplamı';
  const paymentSectionHTML = isUnpaidSlip
    ? `
        <div class="th-sec-title">ÖDEME DURUMU</div>
        <div class="th-kv">
          <span>Tahsilat</span>
          <strong>Ödeme Alınmadı</strong>
        </div>
        <div class="th-grand-total">
          <span>ÖDENEN</span>
          <strong>${escapeHTML(formatMoney(0))}</strong>
        </div>
        <div class="th-words">Henüz ödeme tahsil edilmemiştir.</div>`
    : `
        <div class="th-sec-title">ÖDEME DÖKÜMÜ</div>
        ${payRowsHTML}
        <div class="th-grand-total">
          <span>TOPLAM TAHSİLAT</span>
          <strong>${escapeHTML(formatMoney(grandTotal))}</strong>
        </div>
        <div class="th-words">${escapeHTML(wordsText)} TL tahsil edilmiştir.</div>`;
  const footNote = isUnpaidSlip
    ? 'Mali değeri yoktur • Bilgi amaçlı ürün teslim ve borç fişidir'
    : 'Mali değeri yoktur • Bilgi amaçlı tahsilat makbuzudur';

  return `
    <div class="thermal-preview-stage">
      <div class="thermal-receipt-80">
        <div class="th-head">
          <div class="th-brand">${escapeHTML(salonName)}</div>
          ${salonTagline ? `<div class="th-sub">${escapeHTML(salonTagline)}</div>` : ''}
          ${salonAddr ? `<div class="th-sub">${escapeHTML(salonAddr)}</div>` : ''}
          ${salonPhone ? `<div class="th-sub">Tel: ${escapeHTML(salonPhone)}</div>` : ''}
        </div>

        <div class="th-hr-double"></div>
        <div class="th-doc-title">${docHeading}</div>
        <div class="th-hr-dash"></div>

        <div class="th-kv"><span>Sıra No</span><strong class="th-mono">#${escapeHTML(siraNo)}</strong></div>
        <div class="th-kv"><span>Tarih</span><span>${escapeHTML(dateTimeStr || dateStr)}</span></div>
        <div class="th-kv"><span>Sayın</span><strong>${escapeHTML(customer.full_name || '')}</strong></div>
        ${customer.phone ? `<div class="th-kv"><span>Telefon</span><span>${escapeHTML(customer.phone)}</span></div>` : ''}
        ${customer.tc_kimlik_no ? `<div class="th-kv"><span>T.C. No</span><span>${escapeHTML(customer.tc_kimlik_no)}</span></div>` : ''}

        <div class="th-hr-dash"></div>
        <div class="th-sec-title">${secHeading}</div>
        ${svcRowsHTML}
        ${servicesInfo && servicesInfo.total > 0 ? `<div class="th-kv th-pkg-total"><span>${sumLabel}</span><strong>${escapeHTML(formatMoney(servicesInfo.total))}</strong></div>` : ''}

        <div class="th-hr-dash"></div>
        ${paymentSectionHTML}

        ${noteText ? `<div class="th-note"><strong>Açıklama:</strong> ${escapeHTML(noteText)}</div>` : ''}
        ${debtBoxHTML}

        <div class="th-hr-dash"></div>
        <div class="th-sign-row">
          <div>
            <div class="th-sign-lbl">Teslim Alan</div>
            <div class="th-sign-line"></div>
          </div>
          <div>
            <div class="th-sign-lbl">Teslim Eden</div>
            <div class="th-sign-line"></div>
          </div>
        </div>
        <div class="th-foot">
          <div>Teşekkür ederiz</div>
          <div>${footNote}</div>
        </div>
      </div>
    </div>`;
}

function renderMakbuz3Up(ctx) {
  state.activeMakbuzCtx = ctx;
  const mode = getSavedMakbuzFormat();

  const modeToggle = $('#print-makbuz-mode-toggle');
  if (modeToggle) {
    modeToggle.classList.remove('hidden');
    modeToggle.querySelectorAll('[data-makbuz-mode]').forEach((b) => {
      b.classList.toggle('active-filter', b.dataset.makbuzMode === mode);
    });
  }

  $('#print-modal-dialog').classList.remove('xl');
  if (mode === 'thermal80') {
    const baseTitle = String(ctx.modalTitle || 'Tahsilat Makbuzu').replace(/\s*\(A4[^)]*\)/i, '');
    $('#print-modal-title').textContent = `${baseTitle} (80 mm Termal)`;
    setPrintOrientation(false, '0', '80mm');
    $('#print-sheet').innerHTML = buildThermal80MakbuzHTML(ctx);
    $('#print-modal').classList.remove('hidden');
    if (typeof syncThermalPrintPageSize === 'function') {
      requestAnimationFrame(() => syncThermalPrintPageSize());
    }
    return;
  }

  const { customer, siraNo, dateStr, noteLine, servicesInfo, cashTotal, bankRows, grandTotal, modalTitle } = ctx;
  const prof = state.salonProfile || {};
  const salonName = prof.display_name || prof.salon_name || (state.user && state.user.full_name) || 'MinimalDerma';
  const salonTagline = prof.tagline || 'Epilasyon & Güzellik Merkezi';
  const salonAddr = prof.address || '';
  const salonPhone = prof.phone || '';

  const rows = bankRows.slice(0, 3);
  while (rows.length < 3) {
    rows.push({ banka: '', sube: '', hesapNo: '', cekNo: '', vade: '', tutar: '' });
  }
  const wordsText = amountToTurkishWords(grandTotal);

  const buildCol = (title, key, isAmt) => `
    <table class="makbuz-col-table">
      <thead><tr><th>${title}</th></tr></thead>
      <tbody>
        ${rows.map((r) => `<tr><td class="${isAmt ? 'amt' : ''}">${escapeHTML(r[key] || '')}</td></tr>`).join('')}
      </tbody>
    </table>`;

  const isUnpaidSlip = Boolean(ctx.isUnpaidSlip);
  const a4DocTitle = isUnpaidSlip
    ? 'ÜRÜN TESLİM / BORÇ FİŞİ'
    : ((ctx.isProductOnly || (servicesInfo && servicesInfo.isProductOnly)) ? 'ÜRÜN SATIŞ MAKBUZU' : 'TAHSİLAT MAKBUZU');
  const a4RemDebt = Number(ctx.remainingDebt || 0);
  const a4MethodLabels = Array.from(
    new Set(
      (Array.isArray(ctx.paymentLines) ? ctx.paymentLines : [])
        .filter((pl) => Number(pl.amount || 0) > 0.005 && pl.methodLabel)
        .map((pl) => pl.methodLabel),
    ),
  );
  const a4MethodPhrase = a4MethodLabels.length ? a4MethodLabels.join(' / ') : 'Nakit';
  const a4PrimaryTotLabel = cashTotal > 0
    ? 'NAKİT'
    : (a4MethodLabels.length === 1 ? a4MethodLabels[0].toLocaleUpperCase('tr-TR') : 'KART / BANKA');
  const a4PrimaryTotVal = cashTotal > 0 ? formatMoney(cashTotal) : (grandTotal > 0 ? formatMoney(grandTotal) : '');
  const a4BottomHTML = isUnpaidSlip
    ? `
      <div class="makbuz-bottom-row">
        <div class="makbuz-words-box">
          <div class="makbuz-dot-line">
            <span>Ödeme Durumu:</span>
            <strong>Henüz ödeme tahsil edilmemiştir.</strong>
          </div>
          <div class="makbuz-dot-line" style="justify-content:flex-end;">
            <span>Kalan Borç: <strong>${escapeHTML(formatMoney(a4RemDebt))}</strong></span>
          </div>
        </div>
        <div class="makbuz-totals-grid">
          <div class="makbuz-tot-label">ÖDENEN</div>
          <div class="makbuz-tot-val">${escapeHTML(formatMoney(0))}</div>
          <div class="makbuz-tot-label">KALAN BORÇ</div>
          <div class="makbuz-tot-val">${escapeHTML(formatMoney(a4RemDebt))}</div>
        </div>
      </div>`
    : `
      <div class="makbuz-bottom-row">
        <div class="makbuz-words-box">
          <div class="makbuz-dot-line">
            <span>Yukarıda yazılı</span>
            <strong>${escapeHTML(wordsText)}</strong>
          </div>
          <div class="makbuz-dot-line" style="justify-content:flex-end;">
            <span>TL. ${escapeHTML(a4MethodPhrase)} olarak tahsil edilmiştir.</span>
          </div>
        </div>
        <div class="makbuz-totals-grid">
          <div class="makbuz-tot-label">${escapeHTML(a4PrimaryTotLabel)}</div>
          <div class="makbuz-tot-val">${escapeHTML(a4PrimaryTotVal)}</div>
          <div class="makbuz-tot-label">TOPLAM</div>
          <div class="makbuz-tot-val">${escapeHTML(formatMoney(grandTotal))}</div>
        </div>
      </div>`;

  const singleMakbuzHTML = `
    <div class="makbuz-card">
      <div class="makbuz-top">
        <div>
          <div class="makbuz-brand-name">${escapeHTML(salonName)}</div>
          <div class="makbuz-brand-sub">${escapeHTML(salonTagline)}</div>
        </div>
        <div class="makbuz-right-head">
          <div class="makbuz-title">${a4DocTitle}</div>
          ${salonAddr ? `<div>${escapeHTML(salonAddr)}</div>` : ''}
          ${salonPhone ? `<div>Tel: ${escapeHTML(salonPhone)}</div>` : ''}
          <div class="makbuz-tax-line">VERGİ DAİRESİ:</div>
        </div>
      </div>

      <div class="makbuz-info-row">
        <div class="makbuz-sayin-box">
          <div class="makbuz-dot-line">
            <span style="font-weight:700;">SAYIN</span>
            <span><strong>${escapeHTML(customer.full_name)}</strong>${customer.phone ? ` (${escapeHTML(customer.phone)})` : ''}</span>
          </div>
          <div class="makbuz-dot-line">
            <span>${escapeHTML(noteLine)}</span>
          </div>
        </div>
        <div class="makbuz-meta-stack">
          <div class="makbuz-sira-box">
            <span>SIRA NO:</span>
            <span class="makbuz-sira-no">${escapeHTML(siraNo)}</span>
          </div>
          <div class="makbuz-date-box">TARİH: ${escapeHTML(dateStr)}</div>
        </div>
      </div>

      <div class="makbuz-services-box">
        <strong>${(ctx.isProductOnly || servicesInfo.isProductOnly) ? 'SATILAN ÜRÜNLER' : `ALINAN HİZMETLER VE DETAYLARI${servicesInfo.count > 1 ? ` (${servicesInfo.count} Hizmet)` : ''}`}:</strong>
        <span>${escapeHTML(servicesInfo.text)}</span>
        ${servicesInfo.total > 0 ? `<span class="makbuz-svc-total">• ${(ctx.isProductOnly || servicesInfo.isProductOnly) ? 'Ürün Toplamı' : 'Paket Toplamı'}: ${escapeHTML(formatMoney(servicesInfo.total))}</span>` : ''}
      </div>

      <div class="makbuz-cols-grid">
        ${buildCol('BANKA', 'banka', false)}
        ${buildCol('ŞUBE', 'sube', false)}
        ${buildCol('HESAP NO', 'hesapNo', false)}
        ${buildCol('ÇEK NO', 'cekNo', false)}
        ${buildCol('VADE', 'vade', false)}
        ${buildCol('TUTAR', 'tutar', true)}
      </div>

      ${a4BottomHTML}
    </div>`;

  const baseTitle = String(modalTitle || 'Tahsilat Makbuzu').replace(/\s*\(A4[^)]*\)/i, '');
  $('#print-modal-title').textContent = `${baseTitle} (A4 — 3 Adet)`;
  setPrintOrientation(false, '5mm 7mm', 'makbuz-a4');
  $('#print-sheet').innerHTML = `
    <div class="makbuz-a4-stack">
      ${singleMakbuzHTML}
      <div class="makbuz-cut-line">✂ Kesim Çizgisi</div>
      ${singleMakbuzHTML}
      <div class="makbuz-cut-line">✂ Kesim Çizgisi</div>
      ${singleMakbuzHTML}
    </div>
  `;
  $('#print-modal').classList.remove('hidden');
}

async function openPaymentMakbuz(txId) {
  let tx = state.customerTransactions.find((t) => t.id === txId);
  let fromCashRegister = false;
  if (!tx && state.cashReport && Array.isArray(state.cashReport.recent_transactions)) {
    tx = state.cashReport.recent_transactions.find((t) => t.id === txId);
    fromCashRegister = Boolean(tx);
  }
  if (!tx) return;

  const custId = tx.customer_id || state.selectedCustomerId;
  let c = state.customers.find((x) => x.id === custId) || (state.selectedCustomer && state.selectedCustomer.id === custId ? state.selectedCustomer : null);
  let rec = state.receivables.find((r) => r.id === tx.receivable_id) || null;
  let pkgsForMakbuz = null;

  if (fromCashRegister || !c || (tx.receivable_id && !rec)) {
    try {
      const [freshCust, pkgRes, recRes] = await Promise.all([
        c ? Promise.resolve(c) : api(`/api/v1/customers/${custId}`).catch(() => null),
        api(`/api/v1/packages?customer_id=${custId}&limit=500`).catch(() => ({ items: [] })),
        api(`/api/v1/finance/receivables?customer_id=${custId}&only_open=false&limit=500`).catch(() => ({ items: [] })),
      ]);
      c = freshCust || c || { id: custId, full_name: tx.customer_name || 'Müşteri', phone: '', remaining_balance: 0 };
      pkgsForMakbuz = pkgRes.items || [];
      const fetchedRecs = recRes.items || [];
      rec = fetchedRecs.find((r) => r.id === tx.receivable_id) || rec;
    } catch (_) {
      c = c || { id: custId, full_name: tx.customer_name || 'Müşteri', phone: '', remaining_balance: 0 };
    }
  }
  if (!c) return;

  const txDateObj = new Date(tx.created_at);
  const txDateStr = Number.isNaN(txDateObj.getTime())
    ? formatDateTR(todayISO())
    : `${String(txDateObj.getDate()).padStart(2, '0')} / ${String(txDateObj.getMonth() + 1).padStart(2, '0')} / ${txDateObj.getFullYear()}`;
  const txDateTimeStr = Number.isNaN(txDateObj.getTime())
    ? formatDateTR(todayISO())
    : `${String(txDateObj.getDate()).padStart(2, '0')}.${String(txDateObj.getMonth() + 1).padStart(2, '0')}.${txDateObj.getFullYear()} ${String(txDateObj.getHours()).padStart(2, '0')}:${String(txDateObj.getMinutes()).padStart(2, '0')}`;
  const servicesInfo = buildMakbuzServicesLine(c, rec, pkgsForMakbuz);
  const noteParts = [];
  if (tx.note) noteParts.push(tx.note);
  const recRemaining = rec
    ? Math.max(0, Math.round((Number(rec.total_amount || 0) - (Number(rec.paid_amount || 0) - Number(rec.refunded_amount || 0))) * 100) / 100)
    : Math.max(0, Number(c.remaining_balance || 0));
  if (recRemaining > 0.005) noteParts.push(`Kalan Borç: ${formatMoney(recRemaining)}`);
  else noteParts.push('Borç Kapandı');

  let cashTotal = 0;
  const bankRows = [];
  const paymentLines = [];
  for (const sp of Array.isArray(tx.splits) ? tx.splits : []) {
    const amt = Number(sp.amount || 0);
    paymentLines.push({
      methodLabel: METHOD_LABELS[sp.method] || sp.method || 'Ödeme',
      amount: amt,
      reference: sp.reference || '',
    });
    if (sp.method === 'cash') {
      cashTotal += amt;
    } else {
      bankRows.push({
        banka: METHOD_LABELS[sp.method] || sp.method || '',
        sube: '',
        hesapNo: sp.reference || '',
        cekNo: '',
        vade: txDateStr.replace(/\s+/g, ''),
        tutar: formatMoney(amt),
      });
    }
  }

  renderMakbuz3Up({
    customer: c,
    siraNo: formatMakbuzSiraNo(tx.id),
    dateStr: txDateStr,
    dateTimeStr: txDateTimeStr,
    noteText: tx.note || '',
    remainingDebt: recRemaining,
    noteLine: noteParts.join(' • '),
    servicesInfo,
    isProductOnly: Boolean(servicesInfo && servicesInfo.isProductOnly),
    cashTotal,
    bankRows,
    paymentLines,
    grandTotal: Number(tx.total_amount || 0),
    modalTitle: (servicesInfo && servicesInfo.isProductOnly) ? 'Ürün Satış Makbuzu' : 'Tahsilat Makbuzu',
  });
}

// Prints a dedicated Product-Only receipt (80 mm thermal or A4 3-up) for either a standalone
// product sale or the product items bundled inside a service package — never showing service names.
function openProductOnlyMakbuz(recId) {
  const c = state.selectedCustomer || state.customers.find((x) => x.id === state.selectedCustomerId);
  const rec = state.receivables.find((r) => r.id === recId);
  if (!c || !rec) return;

  const prods = Array.isArray(rec.product_items) ? rec.product_items : [];
  const itemsList = [];
  const textParts = [];
  let prodTotal = 0;
  for (const pr of prods) {
    const qty = Math.max(1, Number(pr.qty || 1));
    const unit = Number(pr.unit_price || 0);
    const lineTotal = Number(pr.total_price || Math.round(qty * unit * 100) / 100);
    prodTotal += lineTotal;
    const title = qty > 1 ? `${pr.name} × ${qty}` : pr.name;
    itemsList.push({
      title,
      detail: qty > 1 && unit > 0 ? `${qty} adet × ${formatMoney(unit)}` : '',
      price: lineTotal,
    });
    textParts.push(`${title}${lineTotal > 0 ? ` (${formatMoney(lineTotal)})` : ''}`);
  }
  if (!itemsList.length) {
    const cleanDesc = String(rec.description || 'Ürün Satışı').replace(/^Ürün:\s*/i, '');
    prodTotal = Number(rec.total_amount || 0);
    itemsList.push({ title: cleanDesc, detail: '', price: prodTotal });
    textParts.push(cleanDesc);
  }
  prodTotal = Math.round(prodTotal * 100) / 100;

  const linkedTxs = (state.customerTransactions || []).filter((t) => t.receivable_id === rec.id && t.tx_type !== 'refund');
  const latestTx = linkedTxs[0] || null;
  const dObj = new Date((latestTx && latestTx.created_at) || rec.created_at || Date.now());
  const dateStr = `${String(dObj.getDate()).padStart(2, '0')} / ${String(dObj.getMonth() + 1).padStart(2, '0')} / ${dObj.getFullYear()}`;
  const dateTimeStr = `${String(dObj.getDate()).padStart(2, '0')}.${String(dObj.getMonth() + 1).padStart(2, '0')}.${dObj.getFullYear()} ${String(dObj.getHours()).padStart(2, '0')}:${String(dObj.getMinutes()).padStart(2, '0')}`;

  const isStandalone = !rec.package_id && !rec.bundle_id;
  const recNetPaid = Math.max(0, Math.round((Number(rec.paid_amount || 0) - Number(rec.refunded_amount || 0)) * 100) / 100);
  const recRemaining = Math.max(0, Math.round((Number(rec.total_amount || 0) - recNetPaid) * 100) / 100);
  const isUnpaidSlip = recNetPaid <= 0.005;
  const grandTotal = isUnpaidSlip
    ? 0
    : (isStandalone
      ? (latestTx ? Math.min(recNetPaid, Number(latestTx.total_amount || recNetPaid)) : recNetPaid)
      : Math.min(prodTotal, recNetPaid));

  let cashTotal = 0;
  const bankRows = [];
  const paymentLines = [];
  if (!isUnpaidSlip) {
    if (isStandalone && latestTx && Array.isArray(latestTx.splits) && latestTx.splits.length) {
      for (const sp of latestTx.splits) {
        const amt = Number(sp.amount || 0);
        paymentLines.push({ methodLabel: METHOD_LABELS[sp.method] || sp.method || 'Ödeme', amount: amt, reference: sp.reference || '' });
        if (sp.method === 'cash') cashTotal += amt;
        else bankRows.push({ banka: METHOD_LABELS[sp.method] || sp.method || '', sube: '', hesapNo: sp.reference || '', cekNo: '', vade: dateStr.replace(/\s+/g, ''), tutar: formatMoney(amt) });
      }
    } else {
      // Aggregate all actual payment methods across linked transactions (preserves credit_card, bank_transfer, and split payments)
      const byMethod = new Map();
      let rawSum = 0;
      for (const tx of linkedTxs) {
        for (const sp of Array.isArray(tx.splits) ? tx.splits : []) {
          const amt = Number(sp.amount || 0);
          if (amt <= 0) continue;
          const m = sp.method || 'cash';
          byMethod.set(m, Math.round(((byMethod.get(m) || 0) + amt) * 100) / 100);
          rawSum = Math.round((rawSum + amt) * 100) / 100;
        }
      }
      const entries = Array.from(byMethod.entries());
      if (entries.length && rawSum > 0) {
        let allocated = 0;
        entries.forEach(([method, rawAmt], idx) => {
          const portion = idx === entries.length - 1
            ? Math.round((grandTotal - allocated) * 100) / 100
            : Math.round((grandTotal * (rawAmt / rawSum)) * 100) / 100;
          allocated = Math.round((allocated + portion) * 100) / 100;
          if (portion <= 0.005) return;
          const label = METHOD_LABELS[method] || method || 'Tahsilat';
          paymentLines.push({ methodLabel: label, amount: portion, reference: '' });
          if (method === 'cash') cashTotal += portion;
          else bankRows.push({ banka: label, sube: '', hesapNo: '', cekNo: '', vade: dateStr.replace(/\s+/g, ''), tutar: formatMoney(portion) });
        });
      } else {
        paymentLines.push({ methodLabel: 'Tahsilat', amount: grandTotal, reference: '' });
      }
    }
  }

  const remForReceipt = recRemaining <= 0.005 ? 0 : recRemaining;
  const noteText = isUnpaidSlip
    ? (isStandalone ? 'Ürün teslim edildi — ödeme henüz tahsil edilmedi' : 'Paket içi ürün teslimi — ödeme henüz tahsil edilmedi')
    : (isStandalone ? 'Ürün Satışı' : 'Ürün Satış Makbuzu');
  const noteParts = isUnpaidSlip
    ? ['Ürün Teslim / Borç Fişi', 'Ödenen: 0,00 ₺', `Kalan Borç: ${formatMoney(remForReceipt)}`]
    : [noteText, remForReceipt > 0.005 ? `Kalan Borç: ${formatMoney(remForReceipt)}` : 'Ödendi'];

  renderMakbuz3Up({
    customer: c,
    siraNo: formatMakbuzSiraNo((!isUnpaidSlip && latestTx && latestTx.id) || rec.id),
    dateStr,
    dateTimeStr,
    noteText,
    remainingDebt: remForReceipt,
    noteLine: noteParts.join(' • '),
    servicesInfo: {
      text: textParts.join(' + '),
      itemsList,
      count: itemsList.length,
      total: prodTotal,
      isProductOnly: true,
    },
    isProductOnly: true,
    isUnpaidSlip,
    cashTotal: Math.round(cashTotal * 100) / 100,
    bankRows,
    paymentLines,
    grandTotal: Math.round(grandTotal * 100) / 100,
    modalTitle: isUnpaidSlip ? 'Ürün Teslim / Borç Fişi' : 'Ürün Satış Makbuzu',
  });
}

function openCombinedCustomerMakbuz(receivableId = null) {
  const c = state.customers.find((x) => x.id === state.selectedCustomerId);
  if (!c) return;
  const targetRecId = typeof receivableId === 'string' && receivableId ? receivableId : null;
  const targetRec = targetRecId ? state.receivables.find((r) => r.id === targetRecId) : null;
  let collections;
  if (targetRecId) {
    collections = state.customerTransactions.filter((t) => t.tx_type !== 'refund' && t.receivable_id === targetRecId);
  } else {
    const archPkgIds = archivedPackageIdSet();
    const archRecIds = new Set(state.receivables.filter((r) => isReceivableArchived(r, archPkgIds, false)).map((r) => r.id));
    collections = state.customerTransactions.filter((t) => t.tx_type !== 'refund' && (!t.receivable_id || !archRecIds.has(t.receivable_id)));
  }
  if (!collections.length) return;

  const now = new Date();
  const dateStr = `${String(now.getDate()).padStart(2, '0')} / ${String(now.getMonth() + 1).padStart(2, '0')} / ${now.getFullYear()}`;
  const dateTimeStr = `${String(now.getDate()).padStart(2, '0')}.${String(now.getMonth() + 1).padStart(2, '0')}.${now.getFullYear()} ${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
  const servicesInfo = buildMakbuzServicesLine(c, targetRec || null);

  let cashTotal = 0;
  let grandTotal = 0;
  const bankByMethod = new Map();
  const allByMethod = new Map();
  for (const tx of collections) {
    grandTotal += Number(tx.total_amount || 0);
    for (const sp of Array.isArray(tx.splits) ? tx.splits : []) {
      const amt = Number(sp.amount || 0);
      const label = METHOD_LABELS[sp.method] || sp.method || 'Diğer';
      allByMethod.set(label, (allByMethod.get(label) || 0) + amt);
      if (sp.method === 'cash') {
        cashTotal += amt;
      } else {
        bankByMethod.set(label, (bankByMethod.get(label) || 0) + amt);
      }
    }
  }
  const paymentLines = Array.from(allByMethod.entries()).map(([methodLabel, amt]) => ({
    methodLabel,
    amount: Math.round(amt * 100) / 100,
    reference: '',
  }));
  const bankRows = Array.from(bankByMethod.entries()).map(([banka, amt]) => ({
    banka,
    sube: '',
    hesapNo: '',
    cekNo: '',
    vade: dateStr.replace(/\s+/g, ''),
    tutar: formatMoney(amt),
  }));

  const noteParts = [`Toplu Tahsilat (${collections.length} İşlem)`];
  const remainingAmt = targetRec
    ? Math.max(0, Number(targetRec.remaining_balance ?? (Number(targetRec.total_amount || 0) - (Number(targetRec.paid_amount || 0) - Number(targetRec.refunded_amount || 0)))))
    : Number(c.remaining_balance || 0);
  if (remainingAmt > 0.005) noteParts.push(`Kalan Borç: ${formatMoney(remainingAmt)}`);
  else noteParts.push('Tüm Borç Ödendi');

  renderMakbuz3Up({
    customer: c,
    siraNo: formatMakbuzSiraNo(collections[0].id),
    dateStr,
    dateTimeStr,
    noteText: `Toplu Tahsilat (${collections.length} İşlem)`,
    remainingDebt: remainingAmt,
    noteLine: noteParts.join(' • '),
    servicesInfo,
    cashTotal: Math.round(cashTotal * 100) / 100,
    bankRows,
    paymentLines,
    grandTotal: Math.round(grandTotal * 100) / 100,
    modalTitle: targetRec ? 'Paket Toplam Tahsilat Makbuzu' : 'Toplam Tahsilat Makbuzu',
  });
}

async function openReceiptPreview(txId) {
  try {
    const rec = await api(`/api/v1/finance/payments/${txId}/receipt`);
    state.viewingReceipt = rec;
    $('#receipt-modal-title').textContent = rec.file_name || 'Banka Dekontu';
    $('#receipt-modal-sub').textContent = rec.mime_type === 'application/pdf' ? 'PDF Dekont Dosyası' : 'Dekont Görseli';
    const body = $('#receipt-preview-body');
    if (rec.mime_type === 'application/pdf') {
      body.innerHTML = `
        <div class="info-preview-box" style="padding:28px;">
          <strong>${escapeHTML(rec.file_name || 'dekont.pdf')}</strong>
          <p class="muted small" style="margin:8px 0 0;">PDF dekontu görüntülemek veya kaydetmek için yukarıdaki <strong>İndir / Aç</strong> butonuna tıklayın.</p>
        </div>`;
    } else {
      body.innerHTML = `<img src="${rec.data_url}" alt="Banka Dekontu" style="max-width:100%;max-height:66vh;border-radius:8px;border:1px solid var(--border);" />`;
    }
    $('#receipt-modal').classList.remove('hidden');
  } catch (err) {
    showToast('Dekont açılamadı: ' + err.message, 'error');
  }
}

function downloadViewingReceipt() {
  const rec = state.viewingReceipt;
  if (!rec || !rec.data_url) return;
  const parts = rec.data_url.split(',');
  if (parts.length < 2) return;
  const bin = atob(parts[1]);
  const arr = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
  const blob = new Blob([arr], { type: rec.mime_type || 'application/octet-stream' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = rec.file_name || 'dekont';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 5000);
}
