(function () {
  function esc(str) {
    return String(str ?? '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function todayISO() {
    const d = new Date();
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }

  function fmtDateTR(iso) {
    if (!iso) return '.... / .... / 20....';
    const parts = String(iso).slice(0, 10).split('-');
    if (parts.length !== 3) return iso;
    return `${parts[2]}.${parts[1]}.${parts[0]}`;
  }

  function fmtMoney(v) {
    const n = Number(v || 0);
    if (!n) return '';
    return n.toLocaleString('tr-TR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  }

  const CONTRACT_SERVICES = [
    'Cilt Bakımı', 'Lazer Epilasyon', 'Bölgesel İncelme', 'Kavitasyon', 'Favori', 'Alın', 'Koltuk Altı',
    'Genital', 'Göğüs Ucu', 'Bikini', 'Sırt', 'Omuz', 'Karın',
    'Ense', 'Göbek', 'Bel', 'Kuyruk Sokumu', 'Yarım Kol', 'Tüm Kol',
    'Yarım Bacak', 'Tüm Bacak', 'Göğüs Arası', 'Kalça', 'Elmacık Kemiği', 'Göğüs',
    'Kulak', 'Kaş Arası', 'Kavitasyon-Lenf Drenaj', 'Epilasyon', 'Kaş Kontürü',
  ];

  const GENERAL_HEALTH_QUESTIONS = [
    { key: 'skin_infection', label: 'Ciltte aktif enfeksiyon, uçuk, egzama, sedef gibi bir rahatsızlığınız var mı?' },
    { key: 'pregnant', label: 'Hamile misiniz veya emziriyor musunuz?' },
    { key: 'chronic_disease', label: 'Kalp, tansiyon, diyabet gibi kronik bir hastalığınız var mı?' },
    { key: 'blood_thinner', label: 'Kan sulandırıcı ilaç kullanıyor musunuz?' },
    { key: 'skin_meds', label: 'Ciltle ilgili düzenli kullandığınız ilaç veya krem var mı?' },
    { key: 'allergy', label: 'Kullanılan ürünlere karşı alerjiniz var mı?' },
    { key: 'past_reaction', label: 'Daha önce benzer uygulamalarda olumsuz bir reaksiyon yaşadınız mı?' },
    { key: 'other_health', label: 'Herhangi bir sağlık sorununuz veya özel durumunuz var mı?' },
  ];

  const PMU_HEALTH_QUESTIONS = [
    { key: 'dermatography', code: 'A. DERMATOGRAFİ', label: 'Cilt travmasına reaksiyon gösteren bir kişi misiniz?' },
    { key: 'roaccutane', code: 'B. ROACCUTANE / RETİN', label: 'Roaccutane/Retin gibi ilaçlar kullanıyor musunuz?', note: 'Sivilce tedavisinde kullanılan bu tarz ilaçların pigmentsel değişikliklere yol açtığı bilinir. İşlemin yapılabilmesi için bu tarz ilaçların kullanılmasına ara verilmesi gerekir.' },
    { key: 'pregnancy', code: 'C. GEBELİK', label: 'Hamile misiniz? Olduğunuzdan şüpheleniyor musunuz?', note: 'Gebelik sona erene kadar ve emzirme döneminin ilk 6 ayında uygulama yaptırılması önerilmez.' },
    { key: 'alcohol', code: 'D. ALKOL', label: 'Son 24 saat içinde alkol kullandınız mı?' },
    { key: 'diabetes', code: 'E. DİYABET', label: 'Diyabet hastalığınız var mı?' },
    { key: 'epilepsy', code: 'F. EPİLEPSİ', label: 'Epilepsi (sara) hastası mısınız?' },
    { key: 'hemophilia', code: 'HEMOFİLİ', label: 'Hemofili hastası mısınız?' },
  ];

  const LASER_ZONES = [
    'YÜZ', 'BIYIK', 'KOL ALTI', 'GENİTAL', 'ALT KOL', 'ÜST KOL',
    'ALT BACAK', 'ÜST BACAK', 'GÖBEK', 'BEL', 'KALÇA', 'ENSE',
    'GÖĞÜS UCU', 'SIRT', 'OMUZ',
  ];

  const FORM_DEFS = [
    {
      type: 'installment_contract',
      title: 'Taksitli Hizmet Satış Sözleşmesi',
      short: 'Taksitli Sözleşme',
      desc: 'Hizmet/bölge seçimi, peşinat, 1–10 taksit tablosu ve 13 yasal madde.',
      landscape: false,
      needsStaffSig: false,
    },
    {
      type: 'general_consent',
      title: 'Genel Uygulama Bilgilendirme ve Onam Formu',
      short: 'Genel Onam Formu',
      desc: 'Lazer, cilt ve saç bakımı bilgilendirmesi, 8 sağlık sorusu, fotoğraf izni ve KVKK.',
      landscape: false,
      needsStaffSig: true,
    },
    {
      type: 'skincare_risk_consent',
      title: 'Cilt Bakımı Riskleri ve İşlem Onayı',
      short: 'Cilt Bakımı Risk Onayı',
      desc: 'Cilt bakımı risk/yan etkileri + el yazısı beyan ve danışan imzası.',
      landscape: false,
      needsStaffSig: false,
    },
    {
      type: 'epilation_risk_consent',
      title: 'Epilasyon Riskleri ve İşlem Onayı',
      short: 'Epilasyon Risk Onayı',
      desc: 'Epilasyon risk/yan etkileri + el yazısı beyan ve danışan imzası.',
      landscape: false,
      needsStaffSig: false,
    },
    {
      type: 'pmu_consent',
      title: 'Kalıcı Makyaj Konsültasyon Muvafakat Formu',
      short: 'Kalıcı Makyaj Onamı',
      desc: '11 kalıcı makyaj maddesi + 7 sağlık sorusu (A–Hemofili) ve imza.',
      landscape: false,
      needsStaffSig: false,
    },
    {
      type: 'skincare_tracking',
      title: 'Cilt Bakımı Seans Takip Formu',
      short: 'Cilt Bakımı Seans Tablosu',
      desc: '1–11 seans protokol, ürün, cilt analizi, tepki, ev bakımı ve estetisyen çizelgesi.',
      landscape: true,
      needsStaffSig: false,
    },
    {
      type: 'laser_tracking',
      title: 'Lazer Epilasyon Seans Takip ve Memnuniyet Formu',
      short: 'Lazer Seans Matrisi',
      desc: '15 bölge × 12 seans tarih ve işlem takip tablosu.',
      landscape: true,
      needsStaffSig: false,
    },
  ];

  function getFormDef(type) {
    return FORM_DEFS.find((d) => d.type === type) || FORM_DEFS[0];
  }

  function toLocalISO(ts) {
    if (!ts) return '';
    const d = new Date(ts);
    if (Number.isNaN(d.getTime())) return String(ts).slice(0, 10);
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }

  function mapZonesToLaserRows(zoneNames) {
    const out = [];
    const add = (z) => { if (!out.includes(z)) out.push(z); };
    for (const raw of zoneNames || []) {
      const low = String(raw || '').toLocaleLowerCase('tr-TR').trim();
      if (!low) continue;
      if (low.includes('tüm vücut') || low.includes('tum vucut')) {
        ['KOL ALTI', 'GENİTAL', 'ALT KOL', 'ÜST KOL', 'ALT BACAK', 'ÜST BACAK'].forEach(add);
      } else if (low.includes('tam bacak') || low.includes('tüm bacak')) {
        add('ALT BACAK'); add('ÜST BACAK');
      } else if (low.includes('yarım bacak') || low.includes('alt bacak')) {
        add('ALT BACAK');
      } else if (low.includes('üst bacak') || low.includes('ust bacak')) {
        add('ÜST BACAK');
      } else if (low.includes('tüm kol') || low.includes('tam kol')) {
        add('ALT KOL'); add('ÜST KOL');
      } else if (low.includes('yarım kol') || low.includes('alt kol')) {
        add('ALT KOL');
      } else if (low.includes('üst kol') || low.includes('ust kol')) {
        add('ÜST KOL');
      } else if (low.includes('koltuk') || low.includes('kol altı') || low.includes('kol alti')) {
        add('KOL ALTI');
      } else if (low.includes('genital') || low.includes('bikini')) {
        add('GENİTAL');
      } else if (low.includes('bıyık') || low.includes('biyik')) {
        add('BIYIK');
      } else if (low.includes('yüz') || low.includes('yuz') || low.includes('çene') || low.includes('cene') || low.includes('favori')) {
        add('YÜZ');
      } else if (low.includes('göbek') || low.includes('gobek') || low.includes('karın') || low.includes('karin')) {
        add('GÖBEK');
        if (low.includes('bel')) add('BEL');
      } else if (low.includes('bel')) {
        add('BEL');
      } else if (low.includes('kalça') || low.includes('kalca')) {
        add('KALÇA');
      } else if (low.includes('ense')) {
        add('ENSE');
      } else if (low.includes('göğüs') || low.includes('gogus')) {
        add('GÖĞÜS UCU');
      } else if (low.includes('sırt') || low.includes('sirt')) {
        add('SIRT');
      } else if (low.includes('omuz')) {
        add('OMUZ');
      }
    }
    return out;
  }

  function formatPkgService(pkg, svcMap) {
    if (!pkg) return '';
    const base = (svcMap && svcMap[pkg.service_id]) || '';
    const sub = String(pkg.sub_type || '').trim();
    if (!sub) return base;
    return base ? `${base} — ${sub}` : sub;
  }

  function buildCustomerServiceSummary(custPkgs, svcMap, scopedRecs) {
    const activePkgs = (custPkgs || []).filter((p) => p && p.status !== 'cancelled_settled' && p.status !== 'transferred');
    const selected = [];
    const addSelected = (val) => {
      const v = String(val || '').trim();
      if (!v) return;
      if (!selected.some((x) => x.toLocaleLowerCase('tr-TR') === v.toLocaleLowerCase('tr-TR'))) {
        selected.push(v);
      }
    };

    const items = [];
    for (const p of activePkgs) {
      const fullName = formatPkgService(p, svcMap) || 'Hizmet';
      const baseName = (svcMap && svcMap[p.service_id]) || fullName;
      const lowerFull = fullName.toLocaleLowerCase('tr-TR');
      let matchedStandard = false;
      for (const item of CONTRACT_SERVICES) {
        if (lowerFull.includes(item.toLocaleLowerCase('tr-TR'))) {
          addSelected(item);
          matchedStandard = true;
        }
      }
      // Always add custom / manual service names or specific sub-types so they appear as selected too.
      if (!matchedStandard || (p.sub_type && String(p.sub_type).trim())) {
        addSelected(fullName);
      } else if (!CONTRACT_SERVICES.some((item) => item.toLocaleLowerCase('tr-TR') === baseName.toLocaleLowerCase('tr-TR'))) {
        addSelected(fullName);
      }

      const zones = Array.isArray(p.zone_names) ? p.zone_names.filter(Boolean) : [];
      for (const zn of zones) {
        const match = CONTRACT_SERVICES.find((item) => item.toLocaleLowerCase('tr-TR') === String(zn).toLocaleLowerCase('tr-TR'));
        addSelected(match || zn);
      }

      const parts = [];
      if (Number(p.total_sessions || 0) > 0) parts.push(`${Number(p.total_sessions)} Seans`);
      if (Number(p.package_price || 0) > 0) parts.push(`${fmtMoney(p.package_price)} TL`);
      const zonesPart = zones.length ? ` [${zones.join(', ')}]` : '';
      const metaPart = parts.length ? ` (${parts.join(' • ')})` : '';
      const line = `${fullName}${zonesPart}${metaPart}`;
      items.push({
        package_id: p.id || '',
        service_name: fullName,
        zones,
        total_sessions: Number(p.total_sessions || 0),
        package_price: Number(p.package_price || 0),
        line,
      });
    }

    const seenProdLines = new Set();
    for (const r of (scopedRecs || [])) {
      if (!r || r.status === 'cancelled' || !Array.isArray(r.product_items)) continue;
      for (const pr of r.product_items) {
        const nm = String((pr && pr.name) || '').trim();
        if (!nm) continue;
        const qty = Number(pr.qty || 1);
        const prPrice = Number(pr.total_price || 0);
        const label = qty > 1 ? `Ürün: ${nm} × ${qty}` : `Ürün: ${nm}`;
        const line = prPrice > 0 ? `${label} (${fmtMoney(prPrice)} TL)` : label;
        const key = `${r.id || ''}:${line}`;
        if (seenProdLines.has(key)) continue;
        seenProdLines.add(key);
        items.push({
          package_id: '',
          service_name: label,
          zones: [],
          total_sessions: 0,
          package_price: prPrice,
          line,
        });
      }
    }

    const detailsText = items.map((it) => it.line).join('\n');
    return { items, selected, detailsText };
  }

  function buildContractFinancials(custPkgs, custRecs) {
    const activePkgs = (custPkgs || []).filter((p) => p && p.status !== 'cancelled_settled' && p.status !== 'transferred');
    const activeRecs = (custRecs || []).filter((r) => r && r.status !== 'cancelled');
    const pkgPrice = activePkgs.reduce((acc, p) => acc + Number(p.package_price || 0), 0);
    const totalAmount = activeRecs.length
      ? activeRecs.reduce((acc, r) => acc + Number(r.total_amount || 0), 0)
      : pkgPrice;
    const downPayment = activeRecs.length
      ? activeRecs.reduce((acc, r) => acc + Math.max(0, Number(r.paid_amount || 0) - Number(r.refunded_amount || 0)), 0)
      : 0;

    const allRecInsts = [];
    for (const r of activeRecs) {
      if (Array.isArray(r.installments)) {
        for (const it of r.installments) {
          if (it.status !== 'cancelled') allRecInsts.push(it);
        }
      }
    }
    allRecInsts.sort((a, b) => String(a.due_date || '9999').localeCompare(String(b.due_date || '9999')));

    const installments = [];
    for (let i = 0; i < 10; i++) {
      const src = allRecInsts[i];
      installments.push({
        no: i + 1,
        amount: src ? String(Number(src.amount || 0)) : '',
        due_date: src && src.due_date ? String(src.due_date).slice(0, 10) : '',
      });
    }
    return {
      total_price: totalAmount > 0 ? String(Math.round(totalAmount * 100) / 100) : '',
      down_payment: downPayment > 0 ? String(Math.round(downPayment * 100) / 100) : '',
      installments,
    };
  }

  function syncServicesIntoPayload(formType, existingPayload, customer, packages, services, receivables) {
    const p = existingPayload && typeof existingPayload === 'object' ? JSON.parse(JSON.stringify(existingPayload)) : {};
    const svcMap = Object.fromEntries((services || []).map((s) => [s.id, s.name]));
    const custPkgs = (packages || []).filter((pkg) => pkg.customer_id === customer.id);
    const custRecsForSummary = Array.isArray(receivables)
      ? receivables.filter((r) => r.customer_id === customer.id && r.status !== 'cancelled')
      : [];
    const summary = buildCustomerServiceSummary(custPkgs, svcMap, custRecsForSummary);

    let changed = false;
    const prevDetails = String(p.service_details || '').trim();
    const prevAutoLines = new Set(
      Array.isArray(p.purchased_services) ? p.purchased_services.map((x) => String(x.line || '').trim()).filter(Boolean) : []
    );
    const extraUserLines = prevDetails
      ? prevDetails
          .split('\n')
          .map((l) => l.trim())
          .filter((l) => l && !prevAutoLines.has(l) && !summary.items.some((it) => it.line === l))
      : [];
    const mergedDetails = [...summary.items.map((it) => it.line), ...extraUserLines].join('\n');
    if (mergedDetails !== prevDetails) {
      p.service_details = mergedDetails;
      changed = true;
    }

    if (JSON.stringify(p.purchased_services || []) !== JSON.stringify(summary.items)) {
      p.purchased_services = summary.items;
      changed = true;
    }

    if (formType === 'installment_contract') {
      const curSel = Array.isArray(p.selected_services) ? p.selected_services.slice() : [];
      let nextSel;
      if (Array.isArray(p.auto_selected_services)) {
        const prevAutoSet = new Set(p.auto_selected_services.map((x) => String(x).toLocaleLowerCase('tr-TR')));
        const userManualChecks = curSel.filter((x) => !prevAutoSet.has(String(x).toLocaleLowerCase('tr-TR')));
        nextSel = summary.selected.slice();
        for (const extra of userManualChecks) {
          if (!nextSel.some((x) => x.toLocaleLowerCase('tr-TR') === String(extra).toLocaleLowerCase('tr-TR'))) {
            nextSel.push(extra);
          }
        }
      } else {
        // Legacy contract without auto_selected_services: replace cleanly with active package selections so deleted services uncheck.
        nextSel = summary.selected.slice();
      }

      if (JSON.stringify(curSel) !== JSON.stringify(nextSel)) {
        p.selected_services = nextSel;
        changed = true;
      }
      if (JSON.stringify(p.auto_selected_services || []) !== JSON.stringify(summary.selected)) {
        p.auto_selected_services = summary.selected.slice();
        changed = true;
      }

      if (Array.isArray(receivables)) {
        const custRecs = receivables.filter((r) => r.customer_id === customer.id && r.status !== 'cancelled');
        const fin = buildContractFinancials(custPkgs, custRecs);
        if (String(p.total_price || '') !== fin.total_price) {
          p.total_price = fin.total_price;
          changed = true;
        }
        if (String(p.down_payment || '') !== fin.down_payment) {
          p.down_payment = fin.down_payment;
          changed = true;
        }
        if (JSON.stringify(p.installments || []) !== JSON.stringify(fin.installments)) {
          p.installments = fin.installments;
          changed = true;
        }
      }
    }

    return { payload: p, changed };
  }

  function buildDefaultPayload(formType, customer, packages, receivables, services, profile, sessions) {
    const today = todayISO();
    const svcMap = Object.fromEntries((services || []).map((s) => [s.id, s.name]));
    const svcCatByName = Object.fromEntries((services || []).map((s) => [String(s.name || '').toLocaleLowerCase('tr-TR'), s.category || '']));
    const custPkgs = (packages || []).filter((p) => p.customer_id === customer.id);
    const custRecs = (receivables || []).filter((r) => r.customer_id === customer.id && r.status !== 'cancelled');
    const sortedSessions = (sessions || []).slice().sort((a, b) => String(a.performed_at || '').localeCompare(String(b.performed_at || '')));
    const svcSummary = buildCustomerServiceSummary(custPkgs, svcMap, custRecs);

    if (formType === 'installment_contract') {
      const fin = buildContractFinancials(custPkgs, custRecs);

      return {
        date: today,
        home_phone: '',
        work_address: '',
        work_phone: '',
        tax_no: '',
        doc_type: '',
        doc_no: '',
        selected_services: svcSummary.selected,
        auto_selected_services: svcSummary.selected.slice(),
        purchased_services: svcSummary.items,
        service_details: svcSummary.detailsText,
        validity_months: '12',
        total_price: fin.total_price,
        total_price_words: '',
        down_payment: fin.down_payment,
        interest_note: 'TAKSİTLİ SATIŞLARA %30 FAİZ UYGULANMIŞTIR.',
        iban: (profile && profile.iban) || '',
        court_city: (profile && profile.court_city) || 'ANKARA',
        installments: fin.installments,
      };
    }

    if (formType === 'general_consent') {
      const answers = {};
      GENERAL_HEALTH_QUESTIONS.forEach((q) => { answers[q.key] = 'hayir'; });
      return {
        date: today,
        answers,
        health_detail: '',
        photo_consent: 'hayir',
        practitioner_name: '',
        purchased_services: svcSummary.items,
        service_details: svcSummary.detailsText,
      };
    }

    if (formType === 'skincare_risk_consent' || formType === 'epilation_risk_consent') {
      return {
        date: today,
        purchased_services: svcSummary.items,
        service_details: svcSummary.detailsText,
      };
    }

    if (formType === 'pmu_consent') {
      const answers = {};
      PMU_HEALTH_QUESTIONS.forEach((q) => { answers[q.key] = 'hayir'; });
      return {
        date: today,
        answers,
        purchased_services: svcSummary.items,
        service_details: svcSummary.detailsText,
      };
    }

    if (formType === 'skincare_tracking') {
      const skinPkg = custPkgs.find((p) => (svcMap[p.service_id] || '').toLocaleLowerCase('tr-TR').includes('cilt')) || custPkgs[0];
      const skinSessions = sortedSessions.filter((s) => {
        const nm = String(s.service_name || '').toLocaleLowerCase('tr-TR');
        const baseNm = nm.split(' — ')[0].trim();
        const cat = svcCatByName[nm] || svcCatByName[baseNm] || '';
        return cat === 'skin_care' || nm.includes('cilt') || nm.includes('bakım') || nm.includes('hydra') || nm.includes('peeling') || nm.includes('dermapen');
      });
      const rows = [];
      for (let i = 1; i <= 11; i++) {
        const s = skinSessions[i - 1];
        rows.push({
          session_no: i,
          date: s ? toLocalISO(s.performed_at) : '',
          protocol: s ? (s.service_name || '') : '',
          products: '',
          analysis: s ? (s.note || '') : '',
          reaction: '',
          home_care: '',
          next_plan: '',
          esthetician: '',
          sign_note: '',
        });
      }
      return {
        date: today,
        skin_type: customer.skin_type_notes || '',
        skin_concern: customer.skin_concern || '',
        package_type: formatPkgService(skinPkg, svcMap),
        total_sessions: skinPkg ? String(skinPkg.total_sessions || '') : '',
        first_session_date: skinSessions.length ? toLocalISO(skinSessions[0].performed_at) : '',
        last_session_date: skinSessions.length ? toLocalISO(skinSessions[skinSessions.length - 1].performed_at) : '',
        aftercare_notes: '',
        general_notes: '',
        satisfaction: '',
        rows,
      };
    }

    if (formType === 'laser_tracking') {
      const laserPkg = custPkgs.find((p) => (svcMap[p.service_id] || '').toLocaleLowerCase('tr-TR').includes('lazer') || (svcMap[p.service_id] || '').toLocaleLowerCase('tr-TR').includes('epilasyon')) || custPkgs[0];
      const laserSessions = sortedSessions.filter((s) => {
        const nm = String(s.service_name || '').toLocaleLowerCase('tr-TR');
        const baseNm = nm.split(' — ')[0].trim();
        const cat = svcCatByName[nm] || svcCatByName[baseNm] || '';
        return cat === 'laser_epilation' || nm.includes('lazer') || nm.includes('epilasyon') || nm.includes('alex') || nm.includes('diode') || nm.includes('buz');
      });
      const sessionDates = Array.from({ length: 12 }, (_, idx) => (laserSessions[idx] ? toLocalISO(laserSessions[idx].performed_at) : ''));
      const cells = {};
      const zoneSatisfaction = {};
      LASER_ZONES.forEach((z) => {
        cells[z] = Array.from({ length: 12 }, () => '');
        zoneSatisfaction[z] = '';
      });
      laserSessions.slice(0, 12).forEach((s, idx) => {
        const mark = (s.note && s.note.trim().length <= 12) ? s.note.trim() : '✓';
        mapZonesToLaserRows(s.zone_names).forEach((z) => {
          if (cells[z]) cells[z][idx] = mark;
        });
      });
      return {
        date: today,
        skin_type: customer.skin_type_notes || '',
        hair_type: customer.hair_type || '',
        package_type: formatPkgService(laserPkg, svcMap),
        total_sessions: laserPkg ? String(laserPkg.total_sessions || '') : '',
        first_session_date: laserSessions.length ? toLocalISO(laserSessions[0].performed_at) : '',
        last_session_date: laserSessions.length ? toLocalISO(laserSessions[laserSessions.length - 1].performed_at) : '',
        session_dates: sessionDates,
        cells,
        zone_satisfaction: zoneSatisfaction,
      };
    }

    return { date: today };
  }

  // ============================================================================
  // Interactive Signature Pad (Mouse + Touch + Stylus, PNG Data URL)
  // ============================================================================
  function initSignaturePad(canvas, existingDataURL) {
    if (!canvas) return null;
    const ctx = canvas.getContext('2d');
    const ratio = Math.min(window.devicePixelRatio || 1, 2);
    const w = canvas.clientWidth || 380;
    const h = canvas.clientHeight || 120;
    canvas.width = Math.round(w * ratio);
    canvas.height = Math.round(h * ratio);
    ctx.scale(ratio, ratio);
    ctx.lineCap = 'round';
    ctx.lineJoin = 'round';
    ctx.strokeStyle = '#0f172a';
    ctx.lineWidth = 2;

    let drawing = false;
    let dirty = false;
    let hasImage = false;

    if (existingDataURL && existingDataURL.startsWith('data:image/png;base64,')) {
      const img = new Image();
      img.addEventListener('load', () => {
        ctx.drawImage(img, 0, 0, w, h);
        hasImage = true;
      });
      img.src = existingDataURL;
    }

    function getPos(e) {
      const rect = canvas.getBoundingClientRect();
      return { x: e.clientX - rect.left, y: e.clientY - rect.top };
    }

    canvas.addEventListener('pointerdown', (e) => {
      drawing = true;
      dirty = true;
      hasImage = true;
      canvas.setPointerCapture(e.pointerId);
      const p = getPos(e);
      ctx.beginPath();
      ctx.moveTo(p.x, p.y);
      ctx.lineTo(p.x + 0.1, p.y + 0.1);
      ctx.stroke();
    });

    canvas.addEventListener('pointermove', (e) => {
      if (!drawing) return;
      const p = getPos(e);
      ctx.lineTo(p.x, p.y);
      ctx.stroke();
    });

    const stop = () => { drawing = false; };
    canvas.addEventListener('pointerup', stop);
    canvas.addEventListener('pointercancel', stop);

    return {
      clear() {
        ctx.clearRect(0, 0, w, h);
        dirty = false;
        hasImage = false;
      },
      toDataURL() {
        if (!hasImage && !dirty) return '';
        return canvas.toDataURL('image/png');
      },
    };
  }

  // ============================================================================
  // Interactive Form Editor Renderers
  // ============================================================================
  function renderSignatureSection(formType, record, customer, practitionerName) {
    const def = getFormDef(formType);
    const needsAck = formType === 'skincare_risk_consent' || formType === 'epilation_risk_consent';
    return `
      <div class="form-editor-section">
        <h4>İmza & Onay</h4>
        ${needsAck ? `
          <label style="margin-bottom:12px;">
            El Yazısı Beyan ("Okudum, anladım, onaylıyorum")
            <input type="text" data-field="handwritten_ack" value="${esc(record.handwritten_ack || '')}" placeholder="Okudum, anladım, onaylıyorum" />
          </label>
        ` : ''}
        <div class="${def.needsStaffSig ? 'grid-2' : ''}">
          <div>
            <div class="sig-label-row">
              <span class="small muted">Danışan İmzası (${esc(customer.full_name)})</span>
              <button type="button" class="btn xs ghost" data-sig-clear="customer">Temizle</button>
            </div>
            <canvas class="sig-pad" data-sig-pad="customer"></canvas>
            <div class="muted small" style="margin-top:4px;">Ekrana parmakla/fareyle imza atabilir veya boş bırakıp A4 yazdırarak ıslak imza alabilirsiniz.</div>
          </div>
          ${def.needsStaffSig ? `
            <div>
              <label style="margin-bottom:8px;">Uygulayıcı Adı Soyadı
                <input type="text" data-p="practitioner_name" value="${esc(practitionerName || '')}" placeholder="Estetisyen / Uzman Adı" />
              </label>
              <div class="sig-label-row">
                <span class="small muted">Uygulayıcı İmzası</span>
                <button type="button" class="btn xs ghost" data-sig-clear="staff">Temizle</button>
              </div>
              <canvas class="sig-pad" data-sig-pad="staff"></canvas>
            </div>
          ` : ''}
        </div>
      </div>
    `;
  }

  function renderEditorHTML(formType, payload, record, customer, profile) {
    const p = payload || {};
    let body = '';

    if (formType === 'installment_contract') {
      const selSet = new Set(p.selected_services || []);
      const insts = Array.isArray(p.installments) ? p.installments : [];
      body = `
        <div class="form-editor-section">
          <h4>Sözleşme & Alıcı Detayları</h4>
          <div class="grid-3">
            <label>Sözleşme Tarihi
              <input type="date" data-p="date" value="${esc(p.date || todayISO())}" />
            </label>
            <label>Kullanım Süresi (Ay)
              <input type="number" min="1" data-p="validity_months" value="${esc(p.validity_months || '12')}" />
            </label>
            <label>Yetkili Mahkeme Şehri
              <input type="text" data-p="court_city" value="${esc(p.court_city || (profile && profile.court_city) || 'ANKARA')}" />
            </label>
          </div>
          <div class="grid-3" style="margin-top:10px;">
            <label>Ev Telefonu
              <input type="text" data-p="home_phone" value="${esc(p.home_phone || '')}" />
            </label>
            <label>İş Telefonu
              <input type="text" data-p="work_phone" value="${esc(p.work_phone || '')}" />
            </label>
            <label>Vergi No (Opsiyonel)
              <input type="text" data-p="tax_no" value="${esc(p.tax_no || '')}" />
            </label>
          </div>
          <div class="grid-3" style="margin-top:10px;">
            <label>İş Adresi
              <input type="text" data-p="work_address" value="${esc(p.work_address || '')}" />
            </label>
            <label>Belge Türü
              <input type="text" data-p="doc_type" value="${esc(p.doc_type || '')}" placeholder="Örn: Kimlik / Sözleşme" />
            </label>
            <label>Belge No
              <input type="text" data-p="doc_no" value="${esc(p.doc_no || '')}" />
            </label>
          </div>
        </div>

        <div class="form-editor-section">
          <h4>Seçilen Hizmetler & Bölgeler</h4>
          <div class="zone-chip-grid">
            ${[...CONTRACT_SERVICES, ...(p.selected_services || []).filter((n) => !CONTRACT_SERVICES.some((c) => c.toLocaleLowerCase('tr-TR') === String(n).toLocaleLowerCase('tr-TR')))].map((name) => `
              <label class="zone-chip">
                <input type="checkbox" data-contract-svc="${esc(name)}" ${selSet.has(name) ? 'checked' : ''} />
                <span>${esc(name)}</span>
              </label>
            `).join('')}
          </div>
          <label style="margin-top:12px;">Alınan Tüm Hizmetler & Paket Detayları (Manuel Yazılanlar Dahil)
            <textarea rows="3" data-p="service_details" placeholder="Müşterinin aldığı tüm hizmetler, alt başlıklar, bölgeler, seans ve fiyat detayları...">${esc(p.service_details || '')}</textarea>
          </label>
        </div>

        <div class="form-editor-section">
          <h4>Satış Bedeli & Taksit Planı (1–10 Taksit)</h4>
          <div class="grid-3">
            <label>Toplam Taksitli Fiyat (TL)
              <input type="number" step="0.01" data-p="total_price" value="${esc(p.total_price || '')}" />
            </label>
            <label>Yazı İle (Opsiyonel)
              <input type="text" data-p="total_price_words" value="${esc(p.total_price_words || '')}" placeholder="Örn: Sekiz Bin TL" />
            </label>
            <label>Peşinat (TL)
              <input type="number" step="0.01" data-p="down_payment" value="${esc(p.down_payment || '')}" />
            </label>
          </div>
          <div class="grid-2" style="margin-top:10px;">
            <label>Faiz / Ödeme Notu
              <input type="text" data-p="interest_note" value="${esc(p.interest_note || '')}" />
            </label>
            <label>Ödeme Banka / IBAN (Madde 11)
              <input type="text" data-p="iban" value="${esc(p.iban || (profile && profile.iban) || '')}" />
            </label>
          </div>

          <div class="grid-2" style="margin-top:12px;">
            ${Array.from({ length: 10 }, (_, idx) => {
              const row = insts[idx] || { no: idx + 1, amount: '', due_date: '' };
              return `
                <div class="inst-edit-row">
                  <span class="small muted" style="width:66px;font-weight:600;">${idx + 1}. Taksit</span>
                  <input type="number" step="0.01" placeholder="Tutar (TL)" data-inst-amt="${idx}" value="${esc(row.amount || '')}" />
                  <input type="date" data-inst-due="${idx}" value="${esc(row.due_date || '')}" />
                </div>`;
            }).join('')}
          </div>
        </div>
      `;
    } else if (formType === 'general_consent') {
      const ans = p.answers || {};
      body = `
        <div class="form-editor-section">
          <div class="grid-2">
            <label>Form Tarihi
              <input type="date" data-p="date" value="${esc(p.date || todayISO())}" />
            </label>
            <div>
              <div class="small muted" style="margin-bottom:6px;font-weight:500;">Fotoğraf / Video Kullanım İzni</div>
              <div class="pill-row">
                <label class="zone-chip"><input type="radio" name="photo_consent" value="evet" ${p.photo_consent === 'evet' ? 'checked' : ''} /> Evet, kabul ediyorum</label>
                <label class="zone-chip"><input type="radio" name="photo_consent" value="hayir" ${p.photo_consent !== 'evet' ? 'checked' : ''} /> Hayır, kabul etmiyorum</label>
              </div>
            </div>
          </div>
          <label style="margin-top:12px;">Alınan Tüm Hizmetler & Detaylar
            <textarea rows="2" data-p="service_details" placeholder="Müşterinin aldığı tüm hizmetler ve detayları...">${esc(p.service_details || '')}</textarea>
          </label>
        </div>

        <div class="form-editor-section">
          <h4>Sağlık Bilgileri ve Özel Durumlar</h4>
          <div class="stack-list">
            ${GENERAL_HEALTH_QUESTIONS.map((q) => {
              const val = ans[q.key] === 'evet' ? 'evet' : 'hayir';
              return `
                <div class="yn-row">
                  <span>${esc(q.label)}</span>
                  <div class="pill-row">
                    <label class="zone-chip"><input type="radio" name="q_${esc(q.key)}" value="evet" ${val === 'evet' ? 'checked' : ''} /> Evet</label>
                    <label class="zone-chip"><input type="radio" name="q_${esc(q.key)}" value="hayir" ${val !== 'evet' ? 'checked' : ''} /> Hayır</label>
                  </div>
                </div>`;
            }).join('')}
          </div>
          <label style="margin-top:12px;">Varsa Detaylı Bilgi
            <textarea rows="2" data-p="health_detail" placeholder="İlaç, alerji veya özel sağlık durumu detayı...">${esc(p.health_detail || '')}</textarea>
          </label>
        </div>
      `;
    } else if (formType === 'skincare_risk_consent' || formType === 'epilation_risk_consent') {
      const isSkin = formType === 'skincare_risk_consent';
      body = `
        <div class="form-editor-section">
          <label style="max-width:220px;">Tarih
            <input type="date" data-p="date" value="${esc(p.date || todayISO())}" />
          </label>
          <label style="margin-top:10px;">Alınan Tüm Hizmetler & Detaylar
            <textarea rows="2" data-p="service_details" placeholder="Müşterinin aldığı tüm hizmetler ve detayları...">${esc(p.service_details || '')}</textarea>
          </label>
          <div class="info-preview-box" style="margin-top:12px;">
            <strong>${isSkin ? 'CİLT BAKIMI' : 'EPİLASYON'} HİZMETİNİN RİSKLERİ VE YAN ETKİLERİ</strong>
            <p class="small muted" style="margin:6px 0 0;">
              ${isSkin
                ? 'Morarma, şişlik, kızarıklık (eritem), hassasiyet, perifolliküler ödem, pullanma, soyulma, kabuklanma, akne artışı, leke oluşumu, nadiren skar/keloid, yanık/enfeksiyon ve alerjik reaksiyonlar dahil tüm bilgilendirme metni ve onay maddeleri A4 formda yer alır.'
                : 'Kızarıklık (eritem), şişlik, perifolliküler ödem, ağrı, kaşıntı, pullanma, kabarcık, kabuklanma, cilt renginde koyulaşma/açılma, nadiren skar/keloid, yanık ve enfeksiyon dahil tüm bilgilendirme metni ve onay maddeleri A4 formda yer alır.'}
            </p>
          </div>
        </div>
      `;
    } else if (formType === 'pmu_consent') {
      const ans = p.answers || {};
      body = `
        <div class="form-editor-section">
          <label style="max-width:220px;">Tarih
            <input type="date" data-p="date" value="${esc(p.date || todayISO())}" />
          </label>
          <label style="margin-top:10px;">Alınan Tüm Hizmetler & Detaylar
            <textarea rows="2" data-p="service_details" placeholder="Müşterinin aldığı tüm hizmetler ve detayları...">${esc(p.service_details || '')}</textarea>
          </label>
          <p class="small muted" style="margin:8px 0 0;">Kalıcı makyaj 11 bilgilendirme ve muvafakat maddesi (kontrol/rötuş koşulları, eyeliner sonrası 8 saat araç kullanmama, fotoğraf izni vb.) A4 formda tam metin olarak yer alır.</p>
        </div>

        <div class="form-editor-section">
          <h4>Sağlık Değerlendirme Soruları (Evet / Hayır)</h4>
          <div class="stack-list">
            ${PMU_HEALTH_QUESTIONS.map((q) => {
              const val = ans[q.key] === 'evet' ? 'evet' : 'hayir';
              return `
                <div class="yn-row">
                  <div>
                    <strong>${esc(q.code)}:</strong> ${esc(q.label)}
                    ${q.note ? `<div class="muted small">${esc(q.note)}</div>` : ''}
                  </div>
                  <div class="pill-row">
                    <label class="zone-chip"><input type="radio" name="q_${esc(q.key)}" value="evet" ${val === 'evet' ? 'checked' : ''} /> Evet</label>
                    <label class="zone-chip"><input type="radio" name="q_${esc(q.key)}" value="hayir" ${val !== 'evet' ? 'checked' : ''} /> Hayır</label>
                  </div>
                </div>`;
            }).join('')}
          </div>
        </div>
      `;
    } else if (formType === 'skincare_tracking') {
      const rows = Array.isArray(p.rows) && p.rows.length ? p.rows : Array.from({ length: 11 }, (_, i) => ({ session_no: i + 1 }));
      body = `
        <div class="form-editor-section">
          <h4>Danışan & Paket Özeti</h4>
          <div class="grid-3">
            <label>Cilt Tipi <input type="text" data-p="skin_type" value="${esc(p.skin_type || '')}" /></label>
            <label>Cilt Sorunu / Endişe <input type="text" data-p="skin_concern" value="${esc(p.skin_concern || '')}" /></label>
            <label>Paket Türü <input type="text" data-p="package_type" value="${esc(p.package_type || '')}" /></label>
            <label>Toplam Seans Sayısı <input type="text" data-p="total_sessions" value="${esc(p.total_sessions || '')}" /></label>
            <label>İlk Seans Tarihi <input type="date" data-p="first_session_date" value="${esc(p.first_session_date || '')}" /></label>
            <label>Son Seans Tarihi <input type="date" data-p="last_session_date" value="${esc(p.last_session_date || '')}" /></label>
          </div>
          <label style="margin-top:10px;">Sonrası Bakım Önerileri
            <input type="text" data-p="aftercare_notes" value="${esc(p.aftercare_notes || '')}" />
          </label>
        </div>

        <div class="form-editor-section">
          <h4>Cilt Bakımı Seans Çizelgesi (1–11. Seans)</h4>
          <div class="table-wrap">
            <table class="matrix-edit-table">
              <thead>
                <tr>
                  <th>Seans</th>
                  <th>Tarih</th>
                  <th>Uygulanan Cilt Bakımı (Protokol)</th>
                  <th>Uygulanan Ürünler</th>
                  <th>Cilt Analizi (Sebum/Nem)</th>
                  <th>Cilt Tepkisi</th>
                  <th>Ev Bakımı Önerileri</th>
                  <th>Sonraki Seansa Not</th>
                  <th>Estetisyen</th>
                  <th>İmza / Onay</th>
                </tr>
              </thead>
              <tbody>
                ${rows.map((r, i) => `
                  <tr data-skin-row="${i}">
                    <td><strong>${i + 1}. Seans</strong></td>
                    <td><input type="date" data-col="date" value="${esc(r.date || '')}" /></td>
                    <td><input type="text" data-col="protocol" value="${esc(r.protocol || '')}" /></td>
                    <td><input type="text" data-col="products" value="${esc(r.products || '')}" /></td>
                    <td><input type="text" data-col="analysis" value="${esc(r.analysis || '')}" /></td>
                    <td><input type="text" data-col="reaction" value="${esc(r.reaction || '')}" /></td>
                    <td><input type="text" data-col="home_care" value="${esc(r.home_care || '')}" /></td>
                    <td><input type="text" data-col="next_plan" value="${esc(r.next_plan || '')}" /></td>
                    <td><input type="text" data-col="esthetician" value="${esc(r.esthetician || '')}" /></td>
                    <td><input type="text" data-col="sign_note" value="${esc(r.sign_note || '')}" /></td>
                  </tr>
                `).join('')}
                <tr>
                  <td colspan="2"><strong>MEMNUNİYET</strong></td>
                  <td colspan="8" style="padding:8px 10px;">
                    <div class="pill-row">
                      <label class="zone-chip"><input type="radio" name="skin_satisfaction" value="memnun" ${p.satisfaction === 'memnun' ? 'checked' : ''} /> Memnun Kaldım</label>
                      <label class="zone-chip"><input type="radio" name="skin_satisfaction" value="memnun_degil" ${p.satisfaction === 'memnun_degil' ? 'checked' : ''} /> Memnun Kalmadım</label>
                      <label class="zone-chip"><input type="radio" name="skin_satisfaction" value="" ${p.satisfaction !== 'memnun' && p.satisfaction !== 'memnun_degil' ? 'checked' : ''} /> Henüz İşaretlenmedi</label>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <label style="margin-top:10px;">Genel Değerlendirme / Notlar
            <textarea rows="2" data-p="general_notes">${esc(p.general_notes || '')}</textarea>
          </label>
        </div>
      `;
    } else if (formType === 'laser_tracking') {
      const sDates = Array.isArray(p.session_dates) ? p.session_dates : Array.from({ length: 12 }, () => '');
      const cells = p.cells || {};
      const zoneSat = p.zone_satisfaction || {};
      body = `
        <div class="form-editor-section">
          <h4>Danışan & Paket Özeti</h4>
          <div class="grid-3">
            <label>Cilt Tipi <input type="text" data-p="skin_type" value="${esc(p.skin_type || '')}" /></label>
            <label>Kıl Tipi <input type="text" data-p="hair_type" value="${esc(p.hair_type || '')}" placeholder="İnce / Orta / Kalın" /></label>
            <label>Paket Türü <input type="text" data-p="package_type" value="${esc(p.package_type || '')}" /></label>
            <label>Toplam Seans Sayısı <input type="text" data-p="total_sessions" value="${esc(p.total_sessions || '')}" /></label>
            <label>İlk Seans Tarihi <input type="date" data-p="first_session_date" value="${esc(p.first_session_date || '')}" /></label>
            <label>Son Seans Tarihi <input type="date" data-p="last_session_date" value="${esc(p.last_session_date || '')}" /></label>
          </div>
        </div>

        <div class="form-editor-section">
          <div class="sig-label-row" style="margin-bottom:8px;">
            <h4 style="margin:0;">Bölge × Seans Matrisi (1–12. Seans & Memnuniyet)</h4>
            <span class="muted small">Hücrelere ✓, dozaj (örn: 14J) veya not yazabilirsiniz.</span>
          </div>
          <div class="table-wrap">
            <table class="matrix-edit-table laser-matrix">
              <thead>
                <tr>
                  <th style="min-width:105px;">BÖLGE</th>
                  ${Array.from({ length: 12 }, (_, idx) => `
                    <th>
                      <div>${idx + 1}. SEANS</div>
                      <input type="date" class="matrix-date-in" data-laser-date="${idx}" value="${esc(sDates[idx] || '')}" />
                    </th>
                  `).join('')}
                  <th style="min-width:145px;">MEMNUNİYET<div class="muted small" style="font-weight:400;">Seans Sonu</div></th>
                </tr>
              </thead>
              <tbody>
                ${LASER_ZONES.map((z) => {
                  const row = Array.isArray(cells[z]) ? cells[z] : [];
                  const sat = zoneSat[z] || '';
                  return `
                    <tr>
                      <td><strong>${esc(z)}</strong></td>
                      ${Array.from({ length: 12 }, (_, idx) => `
                        <td><input type="text" data-laser-zone="${esc(z)}" data-laser-col="${idx}" value="${esc(row[idx] || '')}" placeholder="—" /></td>
                      `).join('')}
                      <td>
                        <select data-laser-sat="${esc(z)}" style="min-width:136px;padding:5px 6px;font-size:0.78rem;">
                          <option value="" ${sat === '' ? 'selected' : ''}>— Seçiniz —</option>
                          <option value="memnun" ${sat === 'memnun' ? 'selected' : ''}>Memnun Kaldım</option>
                          <option value="memnun_degil" ${sat === 'memnun_degil' ? 'selected' : ''}>Memnun Kalmadım</option>
                        </select>
                      </td>
                    </tr>`;
                }).join('')}
              </tbody>
            </table>
          </div>
        </div>
      `;
    }

    return body + renderSignatureSection(formType, record, customer, p.practitioner_name);
  }

  function collectEditorData(container, formType, pads) {
    const payload = {};
    container.querySelectorAll('[data-p]').forEach((el) => {
      payload[el.dataset.p] = el.value.trim();
    });

    if (formType === 'installment_contract') {
      payload.selected_services = Array.from(container.querySelectorAll('[data-contract-svc]:checked'))
        .map((cb) => cb.dataset.contractSvc);
      payload.installments = Array.from({ length: 10 }, (_, idx) => ({
        no: idx + 1,
        amount: (container.querySelector(`[data-inst-amt="${idx}"]`)?.value || '').trim(),
        due_date: (container.querySelector(`[data-inst-due="${idx}"]`)?.value || '').trim(),
      }));
    } else if (formType === 'general_consent') {
      payload.answers = {};
      GENERAL_HEALTH_QUESTIONS.forEach((q) => {
        const checked = container.querySelector(`input[name="q_${q.key}"]:checked`);
        payload.answers[q.key] = checked ? checked.value : 'hayir';
      });
      const photoChecked = container.querySelector('input[name="photo_consent"]:checked');
      payload.photo_consent = photoChecked ? photoChecked.value : 'hayir';
    } else if (formType === 'pmu_consent') {
      payload.answers = {};
      PMU_HEALTH_QUESTIONS.forEach((q) => {
        const checked = container.querySelector(`input[name="q_${q.key}"]:checked`);
        payload.answers[q.key] = checked ? checked.value : 'hayir';
      });
    } else if (formType === 'skincare_tracking') {
      payload.rows = Array.from(container.querySelectorAll('tr[data-skin-row]')).map((tr, i) => {
        const row = { session_no: i + 1 };
        tr.querySelectorAll('[data-col]').forEach((inp) => {
          row[inp.dataset.col] = inp.value.trim();
        });
        return row;
      });
      const skinSat = container.querySelector('input[name="skin_satisfaction"]:checked');
      payload.satisfaction = skinSat ? skinSat.value : '';
    } else if (formType === 'laser_tracking') {
      payload.session_dates = Array.from({ length: 12 }, (_, idx) =>
        (container.querySelector(`[data-laser-date="${idx}"]`)?.value || '').trim()
      );
      payload.cells = {};
      payload.zone_satisfaction = {};
      LASER_ZONES.forEach((z) => {
        payload.cells[z] = Array.from({ length: 12 }, (_, idx) =>
          (container.querySelector(`[data-laser-zone="${CSS.escape(z)}"][data-laser-col="${idx}"]`)?.value || '').trim()
        );
        payload.zone_satisfaction[z] = (container.querySelector(`[data-laser-sat="${CSS.escape(z)}"]`)?.value || '').trim();
      });
    }

    const ackEl = container.querySelector('[data-field="handwritten_ack"]');
    const customerSig = pads && pads.customer ? pads.customer.toDataURL() : '';
    const staffSig = pads && pads.staff ? pads.staff.toDataURL() : '';

    return {
      payload,
      handwritten_ack: ackEl ? ackEl.value.trim() : '',
      customer_signature: customerSig,
      staff_signature: staffSig,
      status: customerSig ? 'signed' : 'draft',
    };
  }

  // ============================================================================
  // A4 Printable Form Renderers (All 7 Real-World Salon Forms)
  // ============================================================================
  function sigImgOrBlank(dataURL, heightPx) {
    const h = heightPx || 44;
    if (dataURL && dataURL.startsWith('data:image/png;base64,')) {
      return `<img src="${dataURL}" alt="İmza" style="max-height:${h}px;max-width:100%;object-fit:contain;display:block;" />`;
    }
    return `<div style="height:${h}px;"></div>`;
  }

  function renderPurchasedServicesBox(p, customSelectedExtras) {
    const lines = String((p && p.service_details) || '')
      .split('\n')
      .map((x) => x.trim())
      .filter(Boolean);
    const extras = Array.isArray(customSelectedExtras) ? customSelectedExtras.filter(Boolean) : [];
    if (!lines.length && !extras.length) return '';
    return `
      <div class="doc-purchased-box">
        <div class="doc-purchased-box-title">ALINAN HİZMETLER VE DETAYLARI</div>
        ${extras.length ? `<div style="margin-bottom:3px;">${extras.map((e) => `<span style="display:inline-block;margin-right:10px;">● <strong>${esc(e)}</strong></span>`).join('')}</div>` : ''}
        ${lines.length ? `<ul class="doc-purchased-list">${lines.map((l) => `<li>${esc(l)}</li>`).join('')}</ul>` : ''}
      </div>
    `;
  }

  function renderPrintableHTML(record, customer, profile) {
    const p = (record && record.payload) || {};
    const salonName = (profile && (profile.display_name || profile.salon_name)) || 'GÜZELLİK MERKEZİ';
    const tagline = (profile && profile.tagline) || 'Güzelliğinize Değer Katar';
    const salonAddr = (profile && profile.address) || '';
    const salonPhone = (profile && profile.phone) || '';
    const formDate = fmtDateTR(p.date || (record.signed_at ? String(record.signed_at).slice(0, 10) : todayISO()));
    const custBirth = customer.birth_date ? fmtDateTR(customer.birth_date) : '';

    // 1. TAKSİTLİ HİZMET SATIŞ SÖZLEŞMESİ
    if (record.form_type === 'installment_contract') {
      const selSet = new Set(p.selected_services || []);
      const insts = Array.isArray(p.installments) ? p.installments : [];
      const colSize = 6;
      const cols = [
        CONTRACT_SERVICES.slice(0, 7),
        CONTRACT_SERVICES.slice(7, 13),
        CONTRACT_SERVICES.slice(13, 19),
        CONTRACT_SERVICES.slice(19, 25),
        CONTRACT_SERVICES.slice(25, 30),
      ];
      void colSize;

      return `
        <div class="doc-sheet doc-contract">
          <div class="doc-head-row">
            <div>
              <div class="doc-brand">${esc(salonName)}</div>
              <div class="doc-tagline">${esc(tagline)}</div>
            </div>
            <div class="doc-title-center">TAKSİTLİ HİZMET<br/>SATIŞ SÖZLEŞMESİ</div>
            <div class="doc-date-box">TARİH: ${esc(formDate)}</div>
          </div>

          <table class="doc-kv-table">
            <tr>
              <td><strong>Adı Soyadı:</strong> ${esc(customer.full_name)}</td>
              <td><strong>Doğum Tarihi:</strong> ${esc(custBirth)}</td>
            </tr>
            <tr>
              <td><strong>Ev Adresi:</strong> ${esc(customer.address || '')}</td>
              <td><strong>Ev Telefonu:</strong> ${esc(p.home_phone || '')}</td>
            </tr>
            <tr>
              <td><strong>İş Adresi:</strong> ${esc(p.work_address || '')}</td>
              <td><strong>İş Telefonu:</strong> ${esc(p.work_phone || '')}</td>
            </tr>
            <tr>
              <td><strong>Meslek:</strong> ${esc(customer.occupation || '')}</td>
              <td><strong>GSM:</strong> ${esc(customer.phone)}</td>
            </tr>
            <tr>
              <td><strong>T.C. Kimlik No:</strong> ${esc(customer.tc_kimlik_no || '')} &nbsp; <strong>Vergi No:</strong> ${esc(p.tax_no || '')}</td>
              <td><strong>Belge Türü:</strong> ${esc(p.doc_type || '')} &nbsp; <strong>Belge No:</strong> ${esc(p.doc_no || '')}</td>
            </tr>
          </table>

          <div class="doc-box-title">${esc(salonName)} — Aylık Olup Sunduğu Hizmetler Kişiye Özeldir. Hizmetten Yalnızca Üyeleri Faydalanır.</div>
          <div class="doc-svc-grid">
            ${cols.map((col) => `
              <div>
                ${col.map((name) => `
                  <div class="doc-svc-item">
                    <span>${esc(name)}</span>
                    <span class="doc-circle ${selSet.has(name) ? 'checked' : ''}">${selSet.has(name) ? '●' : ''}</span>
                  </div>
                `).join('')}
              </div>
            `).join('')}
          </div>
          ${renderPurchasedServicesBox(
            p,
            (p.selected_services || []).filter((n) => !CONTRACT_SERVICES.some((c) => c.toLocaleLowerCase('tr-TR') === String(n).toLocaleLowerCase('tr-TR')))
          )}

          <div class="doc-clauses">
            <p><strong>1-</strong> Alıcı, satıcıdan almış olduğu hizmetleri ve (cilt bakımı, incelmede kullanılacak vb.) satıcının iş yerinde görerek ve beğenerek imzalamıştır. Alıcı aldığı hizmetler ve kullanılan malzemeler konusunda ayrıntılı bilgi sahibi olmuştur. Bölgesel incelme ve göğüs bakımı ile ilgili kalp, varis vs. rahatsızlığı ve hamile olmadığı teyit edilmiştir.</p>
            <p><strong>2-</strong> Alıcı satın almış olduğu hizmetleri <strong>${esc(p.validity_months || '12')}</strong> ay içinde kullanmak zorundadır. Hizmetlerden ancak alıcı yararlanabilir. Hizmetler değiştirilmez, üçüncü kişilere devredilemez. Ancak alıcının hamile olması veya hizmetlerde engel bir sağlık probleminin çıkması durumunda, bu durumun tam teşekküllü hastane raporu ile belgelenmesi halinde, hizmet alımı doğum veya tedavi sonrasına ertelenir. Tedavi ile (dâhil) hizmetlerin uygulanması imkânsız olan hallerde tam teşekküllü hastaneden getirilip belgelenmesi halinde, sözleşme iptal edilir.</p>
            <p><strong>3-</strong> Satıcı, hizmetleri randevu sistemiyle verir. Alıcı randevu taleplerini en geç 7 gün önceden bildirir ve şirket 7 gün içinde uygun olan gün ve saatte mutabakat ile randevuyu verir.</p>
            <p><strong>4-</strong> Alıcı haklı bir gerekçe göstermeksizin randevu saatinde gelemeyeceğini 6 (altı) saat önceden bildirmek zorundadır. Ancak sözleşme tarihi itibariyle yapılan her türlü masraflar ve sözleşme sebebiyle satıcının uğramış olduğu zarar alıcı ödemeye kayıtsız ve şartsız olarak kabul eder.</p>
            <p><strong>5-</strong> Alıcı mal K.D.V. hariç taksitli satış fiyatı olan <strong>${esc(fmtMoney(p.total_price) || '....................')} TL</strong>'yi (${esc(p.total_price_words || '....................................')}) aşağıdaki vade ve miktarı belirtilen taksitler üzerinden ödemeyi satıcıya taahhüt etmektedir.</p>
            <p class="doc-down-line">Alıcı peşin olarak <strong>${esc(fmtMoney(p.down_payment) || '....................')} TL</strong> ödemiştir. <strong>${esc(p.interest_note || '')}</strong></p>
          </div>

          <div class="doc-inst-grid">
            ${[0, 1, 2, 3, 4].map((i) => {
              const left = insts[i] || {};
              const right = insts[i + 5] || {};
              return `
                <div class="doc-inst-row">
                  <span><strong>${i + 1}- Taksit:</strong> ${esc(fmtMoney(left.amount) || '............')} TL &nbsp; Vade: ${esc(left.due_date ? fmtDateTR(left.due_date) : '..../..../20..')}</span>
                  <span><strong>${i + 6}- Taksit:</strong> ${esc(fmtMoney(right.amount) || '............')} TL &nbsp; Vade: ${esc(right.due_date ? fmtDateTR(right.due_date) : '..../..../20..')}</span>
                </div>`;
            }).join('')}
          </div>

          <div class="doc-clauses">
            <p><strong>7-</strong> Alıcı borcun birden fazla taksitini veya tamamını vadesinden önce ödeyebilir. Borcun toplamının veya vadesinden önce taksitlendirilen bir veya birkaçını ödeyen alıcıya %2,5 oranında indirim yapılır.</p>
            <p><strong>8-</strong> Borçlar Kanununa göre sözleşmenin alıcının haksız bir gerekçesi veya 4. Maddede belirtilen süre 7 (yedi) gün geçirilmesi halinde alıcıdan dolayı feshedilmesi durumunda verilen kapora iade edilmez olup malın peşin fiyatı üzerinden %20 kadar ceza alıcı tarafından satıcıya ödeneceği şartsız olarak kabul ve taahhüt edilir. Borçlar Kanununa göre sözleşmenin satıcıdan dolayı feshedilmesi durumunda, alıcının yapmış olduğu ödemeler iade edilecektir.</p>
            <p><strong>9-</strong> Mücbir sebep (Tabii afet, savaş, terör, yangın, deprem, lokavt, grev, doğal afet, salgın hastalık vb.) durumlarda taraflar karşılıklı olarak sözleşmeyi feshedebilir. Mücbir sebep halleri 15 (on beş) gün süre ile devam ederse taraflardan her birinin fesih hakkı doğacaktır.</p>
            <p><strong>10-</strong> Alıcı sözleşme imzalama tarihinden itibaren sözleşmede belirtilen şartlarda yaptıkları taksitlerde birbirini izleyen en az iki taksiti ödemede temerrüde düşmesi ve ödenmeyen taksit toplamının satış bedelinin en az onda biri olması halinde hiçbir hükme hacet kalmaksızın alacağın tamamının muacceliyet kesbedeceğini taraflar kayıtsız ve şartsız taahhüt eder.</p>
            <p><strong>11-</strong> Taksitler şirket muhasebesine makbuz karşılığında veya <strong>${esc(p.iban || '..............................................')}</strong> hesabına yatırılacaktır.</p>
            <p><strong>SON HÜKÜMLER — 12-</strong> Alıcı salahiyeti açısından sınırlamasının olmadığını, vesayet, vasilik, himaye altında olmadığını, sağlık açısından tek başına haklarını kullanabilir ve koruyabildiğini, işbu sözleşmenin imzalanmasını engelleyebilecek hastalığının olmadığını beyan etmektedir.</p>
            <p><strong>13-</strong> İşbu satış sözleşmesi satıcının <strong>${esc(salonAddr || '..............................................')}</strong> adresindeki işyerinde iki nüsha olarak imzalanmıştır. Bir ihtilaf vukuunda <strong>${esc(p.court_city || 'ANKARA')}</strong> mahkemeleri ve icra daireleri yetkilidir.</p>
          </div>

          <div class="doc-contract-footer">
            <div>
              <strong>${esc(salonName)}</strong>
              ${salonAddr ? `<div>${esc(salonAddr)}</div>` : ''}
              ${salonPhone ? `<div>Tel: ${esc(salonPhone)}</div>` : ''}
            </div>
            <div class="doc-sig-box">
              <div><strong>ALICI ADI SOYADI:</strong> ${esc(customer.full_name)}</div>
              <div><strong>TARİH / İMZA:</strong> ${esc(formDate)}</div>
              ${sigImgOrBlank(record.customer_signature, 46)}
            </div>
          </div>
        </div>
      `;
    }

    // 2. GENEL UYGULAMA BİLGİLENDİRME VE ONAM FORMU
    if (record.form_type === 'general_consent') {
      const ans = p.answers || {};
      return `
        <div class="doc-sheet doc-brochure">
          <div class="doc-brochure-col">
            <div class="doc-center-head">
              <div class="doc-brand">${esc(salonName)}</div>
              <div class="doc-tagline">${esc(tagline)}</div>
              <h3>GENEL UYGULAMA BİLGİLENDİRME VE ONAM FORMU</h3>
              <p class="doc-intro">Bu form, güzellik merkezimizde sunulan lazer epilasyon, cilt bakımı ve saç bakım uygulamaları hakkında sizi bilgilendirmek ve uygulamalara dair onayınızı almak amacıyla hazırlanmıştır.</p>
            </div>

            <div class="doc-sec-bar">DANIŞAN BİLGİLERİ</div>
            <table class="doc-kv-table">
              <tr><td><strong>Adı Soyadı:</strong> ${esc(customer.full_name)}</td></tr>
              <tr><td><strong>T.C. Kimlik No:</strong> ${esc(customer.tc_kimlik_no || '')}</td></tr>
              <tr><td><strong>Doğum Tarihi:</strong> ${esc(custBirth)}</td></tr>
              <tr><td><strong>Telefon:</strong> ${esc(customer.phone)}</td></tr>
              <tr><td><strong>Adres:</strong> ${esc(customer.address || '')}</td></tr>
            </table>
            ${renderPurchasedServicesBox(p)}

            <div class="doc-sec-bar">LAZER EPİLASYON UYGULAMALARI</div>
            <p class="doc-p">Lazer epilasyon, kıl köklerini hedef alan ışık enerjisi ile yapılan, güvenli ve etkili bir uygulamadır. Cilt tipinize ve kıl yapınıza uygun cihaz ve parametreler kullanılarak işlem planlanır.</p>
            <ul class="doc-ul">
              <li>İşlemden 24 saat önce ve işlem süresince bronzlaşma, solaryum ve self-tan ürünleri kullanılmamalıdır.</li>
              <li>İşlemden 2–3 hafta önce ağda, epilatör, cımbız gibi kıl köklerini alan yöntemlerden kaçınılmalıdır.</li>
              <li>İşlem öncesi cilt temiz olmalı; krem, parfüm, deodorant kullanılmamalıdır.</li>
              <li>İşlem sonrası 24–48 saat güneşten korunmalı; sıcak su, sauna, hamam gibi uygulamalardan kaçınılmalıdır.</li>
            </ul>
            <p class="doc-p"><strong>Olası geçici reaksiyonlar:</strong> Kızarıklık, hafif şişlik, hassasiyet, kabuklanma (genellikle 1–3 gün içinde kendiliğinden geçer).</p>

            <div class="doc-sec-bar">CİLT BAKIMI UYGULAMALARI</div>
            <p class="doc-p">Cilt bakımı uygulamaları; cildin temizlenmesi, nemlendirilmesi, yenilenmesi ve cilt problemlerinin giderilmesine yardımcı olur. İşlem öncesi ciltte aktif akne, enfeksiyon, açık yara olmamalıdır; ürün alerjisi varsa mutlaka bildiriniz.</p>

            <div class="doc-sec-bar">SAÇ VE SAÇ DERİSİ BAKIM UYGULAMALARI</div>
            <p class="doc-p">Saç ve saç derisi bakımları; saç köklerini beslemeyi, dökülmeyi azaltmayı, saç ve saç derisi sağlığını desteklemeyi hedefler. Saç derisinde aktif enfeksiyon, yara veya dermatolojik hastalık varsa uygulama yapılmaz.</p>

            <div class="doc-sec-bar">GENEL BİLGİLENDİRME VE RİSKLER</div>
            <p class="doc-p">Tüm uygulamalarda kişisel cilt yapınıza, sağlık durumunuza ve kullanılan cihaz/ürünlere bağlı olarak nadir de olsa beklenmeyen yan etkiler görülebilir. Herhangi bir sağlık sorununuz, kronik rahatsızlığınız, alerjiniz veya düzenli kullandığınız ilaçlar varsa mutlaka bilgilerinizi paylaşınız.</p>
          </div>

          <div class="doc-brochure-col">
            <div class="doc-center-head">
              <div class="doc-brand">${esc(salonName)}</div>
              <div class="doc-tagline">${esc(tagline)}</div>
            </div>

            <div class="doc-sec-bar">SAĞLIK BİLGİLERİ VE ÖZEL DURUMLAR</div>
            <table class="doc-yn-table">
              ${GENERAL_HEALTH_QUESTIONS.map((q) => {
                const yes = ans[q.key] === 'evet';
                return `
                  <tr>
                    <td>${esc(q.label)}</td>
                    <td style="white-space:nowrap;">${yes ? '☑' : '☐'} Evet &nbsp; ${!yes ? '☑' : '☐'} Hayır</td>
                  </tr>`;
              }).join('')}
            </table>
            <div class="doc-detail-box">
              <strong>Varsa detaylı bilgi:</strong> ${esc(p.health_detail || '')}
            </div>

            <div class="doc-sec-bar">UYGULAMA ÖNCESİ VE SONRASI DİKKAT EDİLMESİ GEREKENLER</div>
            <ul class="doc-ul">
              <li>İşlem öncesi ve sonrası bakım talimatlarına uymanız, uygulamanın etkinliği ve güvenliği açısından önemlidir.</li>
              <li>Güneşten korunma, cilt ve saç bakım ürünlerini düzenli kullanma, bol su tüketme gibi önerilere dikkat etmeniz gerekmektedir.</li>
              <li>Herhangi bir olumsuz durumda merkezimizle iletişime geçmeniz önemlidir.</li>
            </ul>

            <div class="doc-sec-bar">FOTOĞRAF / VİDEO KULLANIM İZNİ</div>
            <p class="doc-p">Uygulama öncesi ve sonrası çekilen fotoğraf ve videolarınız, merkezimizin tanıtım ve sosyal medya hesaplarında kullanılabilir.</p>
            <div class="doc-p">
              ${p.photo_consent === 'evet' ? '☑' : '☐'} Evet, kullanılmasını kabul ediyorum.<br/>
              ${p.photo_consent !== 'evet' ? '☑' : '☐'} Hayır, kullanılmasını kabul etmiyorum.
            </div>

            <div class="doc-sec-bar">DANIŞAN BEYANI</div>
            <p class="doc-p">Yukarıda yer alan bilgilerin doğru olduğunu, uygulamalar ve olası riskler hakkında tarafıma gerekli bilgilendirmenin yapıldığını, tüm sorularımın açıklandığını ve anladığımı kabul ve beyan ederim. Bu formda yer alan tüm bilgileri okudum, anladım ve onaylıyorum.</p>

            <div class="doc-sign-card">
              <div class="doc-sign-head"><span><strong>Danışan Adı Soyadı:</strong> ${esc(customer.full_name)}</span><span><strong>Tarih:</strong> ${esc(formDate)}</span></div>
              <div class="small muted">Danışan İmzası:</div>
              ${sigImgOrBlank(record.customer_signature, 44)}
            </div>
            <div class="doc-sign-card">
              <div class="doc-sign-head"><span><strong>Uygulayıcı Adı Soyadı:</strong> ${esc(p.practitioner_name || '')}</span><span><strong>Tarih:</strong> ${esc(formDate)}</span></div>
              <div class="small muted">Uygulayıcı İmzası:</div>
              ${sigImgOrBlank(record.staff_signature, 44)}
            </div>

            <div class="doc-kvkk-note"><strong>Not:</strong> Bu form, 6698 sayılı Kişisel Verilerin Korunması Kanunu kapsamında kullanılmakta olup, sadece merkezimiz bünyesinde saklanacaktır.</div>
          </div>
        </div>
      `;
    }

    // 3 & 4. CİLT BAKIMI / EPİLASYON RİSKLERİ VE İŞLEM ONAYI
    if (record.form_type === 'skincare_risk_consent' || record.form_type === 'epilation_risk_consent') {
      const isSkin = record.form_type === 'skincare_risk_consent';
      const title = isSkin ? 'CİLT BAKIMI HİZMETİNİN RİSKLERİ VE YAN ETKİLERİ NELERDİR?' : 'EPİLASYON HİZMETİNİN RİSKLERİ VE YAN ETKİLERİ NELERDİR?';
      const lead = isSkin
        ? 'Cilt bakımı işleminden sonra bazı her türlü özene rağmen oluşabilen, herhangi bir tıbbi kusura ve ihmale izafe edilemeyen komplikasyonların gelişebileceği tıbben bilinmektedir. İlgili komplikasyonlar aşağıda açıklanmıştır. Buna göre her türlü özen gösterilse dahi hiçbir kusur izafe edilmesi söz konusu olmadan da cilt bakımının doğal sonucu olarak işlem görende bir takım komplikasyonların gelişmesi doğaldır.'
        : 'Vücuttaki istenmeyen kıllara yönelik epilasyon işleminden sonra bazı her türlü özene rağmen oluşabilen, herhangi bir tıbbi kusura ve ihmale izafe edilemeyen komplikasyonların gelişebileceği tıbben bilinmektedir. İlgili komplikasyonlar aşağıda açıklanmıştır. Buna göre her türlü özen gösterilse dahi hiçbir kusur izafe edilmesi söz konusu olmadan da epilasyonun doğal sonucu olarak işlem görende bir takım komplikasyonların gelişmesi doğaldır.';
      const risks = isSkin
        ? [
            'Uygulama yerlerinde morarma, şişlik, kızarıklık, ağrı, hassasiyet, kıl folliküllerinin kabarması (perifolliküler ödem), kaşıntı, deride pullanma, soyulma, kabarcık, yara, kabuklanma, kanama, temas egzaması, yanma, akneli ciltlerde aknelerde artış olabilir.',
            'Uygulama yapılan bölgede; tedavinin birkaç hafta sonra leke oluşumu ve nadiren iz kalması gibi yan etkiler görülebilir.',
            'Bireysel özelliklere bağlı olarak skar veya keloid dokusu şeklinde yara izi görünümü oluşabilir.',
            'Yanık ve uygulama yerinde bölgesel enfeksiyon gibi daha ciddi yan etkiler veya bunun yayılması ile genel enfeksiyon hali olabilir.',
            'Uygulamalar sonrası sıklıkla kızarıklık (eritem) ortaya çıkmakta ancak bunların 3 hafta içerisinde geçmesi beklenmektedir. Bazen 3 aya kadar sürebilmektedir. Sivilce benzeri döküntüler görülebilir.',
            'Alerjik reaksiyonlar (anafilaksi, ürtiker, nefes darlığı) nadiren görülmektedir.',
          ]
        : [
            'Uygulama yapılan bölgede; kızarıklık (eritem), şişlik, kıl folliküllerinin kabarması (perifolliküler ödem), ağrı, kaşıntı, deride pullanma, kabarcık, yara, kabuklanma, kanama veya leke oluşumu, nadiren iz kalması, yanık ve enfeksiyon gibi yan etkiler görülebilmektedir.',
            'Uygulama bölgesinde cilt renginde koyulaşma veya açılma oluşabilir.',
            'Bireysel özelliklere bağlı olarak skar veya keloid dokusu şeklinde yara izi görünümü oluşabilir.',
          ];
      const serviceWord = isSkin ? 'cilt bakımı' : 'epilasyon';

      return `
        <div class="doc-sheet doc-risk">
          <div class="doc-center-head" style="margin-bottom:10px;">
            <div class="doc-brand">${esc(salonName)}</div>
          </div>
          <div class="doc-gray-banner">${esc(title)}</div>
          ${renderPurchasedServicesBox(p)}
          <div class="doc-framed-p">${esc(lead)}</div>
          <ul class="doc-risk-ul">
            ${risks.map((r) => `<li>${esc(r)}</li>`).join('')}
          </ul>

          <div class="doc-risk-sub">İŞLEM YAPILACAK KİŞİNİN ONAYI</div>
          <div class="doc-framed-p">
            Bu işlem diğer kozmetik uygulamalar gibi, yaşamsal öneme sahip değildir. Kozmetik hizmetler cildinizde yer alan kırışıklık, çizgilenmeler, lekeler, izler, çatlaklar, istenmeyen kıllar, nemsizlik veya hoşa gitmeyen yüz ve vücut görünümleri gibi olumsuzlukları azaltmak için yapılmaktadır. Tam olarak anlaşılamayan nedenlerden ötürü, işlemin başarısı ve kalıcılığı beklenen sürelerden daha kısa olabilir. Ayrıca uygulamanın sonuçlarıyla ilgili herhangi bir garanti verilemez.
          </div>
          <ul class="doc-risk-ul">
            <li>İznim olmaksızın tarafım üzerinde herhangi bir hizmet uygulanamayacağı bana anlatıldı ve anladım.</li>
            <li>Yukarıda ${esc(serviceWord)} hizmeti yapılmadan önce verilmesi gereken bilgileri içeren metni okudum. Uygulanacak yöntemin beklenen etkisini ve risklerini anladım. Olası komplikasyonlar neticesinde hizmet sağlayıcının sorumlu olmadığını anladım ve kabul ediyorum. İlgili hususlar doğrultusunda sözel olarak da bilgilendirildim.</li>
            <li>Uygulanacak olan hizmet seçenekleri ile ilgili ve bunların riskleriyle ilgili soru sorma fırsatım oldu. Sorularım ve endişelerim beni tatmin edecek ölçüde tartışıldı ve cevaplandırıldı.</li>
            <li>Bana yapılacak işlem sonucunda sonuca yönelik hiçbir garanti verilmediğini anladım.</li>
            <li>Bu hizmeti almam konusunda herhangi zorlayıcı bir davranışla karşılaşmadım.</li>
            <li>Bu koşullarda ${esc(serviceWord)} hizmeti almayı ve bu hizmet için gerekli maliyeti ödemeyi kendi rızamla kabul ediyorum.</li>
          </ul>

          <table class="doc-risk-sign-table">
            <tr>
              <td style="width:50%;">
                <strong>İŞLEM YAPILAN KİŞİNİN</strong><br/>
                <div style="margin-top:6px;">Adı ve Soyadı: <strong>${esc(customer.full_name)}</strong></div>
                <div style="margin-top:8px;">İmzası:</div>
                ${sigImgOrBlank(record.customer_signature, 54)}
                <div>Tarih: <strong>${esc(formDate)}</strong></div>
              </td>
              <td style="width:50%;vertical-align:top;">
                <em>Lütfen el yazısı ile okudum, anladım, onaylıyorum yazınız.</em>
                <div class="doc-handwritten">${esc(record.handwritten_ack || '')}</div>
              </td>
            </tr>
          </table>
        </div>
      `;
    }

    // 5. DANIŞAN KONSÜLTASYON MUVAFAKAT FORMU (KALICI MAKYAJ)
    if (record.form_type === 'pmu_consent') {
      const ans = p.answers || {};
      return `
        <div class="doc-sheet doc-pmu">
          <div class="doc-center-head">
            <div class="doc-brand">${esc(salonName)}</div>
            <h3>DANIŞAN KONSÜLTASYON MUVAFAKAT FORMU</h3>
          </div>
          <table class="doc-kv-table" style="margin-bottom:10px;">
            <tr>
              <td><strong>ADI SOYADI:</strong> ${esc(customer.full_name)}</td>
              <td><strong>TARİH:</strong> ${esc(formDate)}</td>
            </tr>
            <tr>
              <td colspan="2"><strong>TELEFON:</strong> ${esc(customer.phone)}</td>
            </tr>
          </table>
          ${renderPurchasedServicesBox(p)}

          <ol class="doc-pmu-ol">
            <li>Uygulanacak yöntem tarafıma <strong>${esc(salonName)}</strong> tarafından izah edildi. İşlem sırasında ve sonrasında ortaya çıkabilecek riskler ve komplikasyonlar konusunda bilgilendirildim.</li>
            <li>Uygulama sırasında biraz acı duyulabileceğini öğrendim. Her bireyin farklı bir tolerans düzeyi vardır. Hissedilen acı kişinin ağrı eşiğine göre olacaktır.</li>
            <li>Ender de olsa şişme, az miktarda kanama, kızarıklık, hassasiyet ve (çok ender) morarma gibi diğer ters yan etkiler konusunda bilgilendirildim.</li>
            <li>Renkte bir miktar solma olabileceğini öğrendim. Cilt ne kadar yağlı ise, solma o denli fazla olur. Yukarıda adı geçen uygulayıcı bana ne miktar rengin kalıcı olacağına dair garanti vermemiştir.</li>
            <li>Kalıcı makyaj bir süreçtir. Rötuş uygulaması gerektirebilir. İhtiyaç duyabileceğim renk rötuş uygulamalarının sayısı konusunda da tarafıma bir garanti verilmemiştir. Her rötuş bedeli karşılığında yapılacaktır.</li>
            <li>Kaşlarımın şekli, rengi ve konumu konusunda her türlü sorumluluğu üstleniyorum.</li>
            <li>Eyeliner işleminden sonra 8 saat araç kullanmamam gerektiği yukarıda adı geçen uygulayıcı tarafından tarafıma bildirildi.</li>
            <li>Tamamlandıktan sonra gördüğüm işlem ile ilgili olarak evde yapacağım bakım konusunda tarafıma gerekli bilgiler verilmiştir. Anladım ve uygulamayı kabul ediyorum.</li>
            <li>Nadir olmakla birlikte ikincil enfeksiyon görülebileceğini öğrendim. Bunu önlemek için tüm ev bakım direktiflerine uymayı kabul ediyorum.</li>
            <li>İlk işlem uygulandığı tarihten itibaren 21 ile 30 güne kadar 1 adet kontrolü, 90 gün ile 180 gün arasında 1 adet rötuşu ücretli karşılığında yaptırma hakkım olduğu tarafıma tebliğ edildi. İhtiyaç duymam durumunda bu tarihler arasında gelip ücretli karşılığında kontrol ya da rötuş yaptıracağımı kabul ediyorum.</li>
            <li>Yüz, kaş, dudak, göz fotoğraflarımın işlem öncesi ve sonrasında çekilmesine, sosyal medyada reklam amaçlı olarak kullanılmasına kendi isteğimle kabul edip işlem yapan uzmanı yetkili kılıyorum.</li>
          </ol>

          <div style="font-weight:700;margin:10px 0 6px;font-size:11px;">AŞAĞIDAKİ SORULARIN TÜMÜ İÇİN EVET VEYA HAYIR'I İŞARETLEYECEĞİM</div>
          <table class="doc-yn-table">
            ${PMU_HEALTH_QUESTIONS.map((q) => {
              const yes = ans[q.key] === 'evet';
              return `
                <tr>
                  <td>
                    <strong>${esc(q.code)}:</strong> ${esc(q.label)}
                    ${q.note ? `<div style="font-size:9.5px;color:#475569;">${esc(q.note)}</div>` : ''}
                  </td>
                  <td style="white-space:nowrap;">${yes ? '☑' : '☐'} EVET &nbsp; ${!yes ? '☑' : '☐'} HAYIR</td>
                </tr>`;
            }).join('')}
          </table>

          <div class="doc-pmu-footer">
            YUKARIDA VERDİĞİM BÜTÜN BİLGİLER DOĞRUDUR. YUKARIDAKİ KOŞULLARDAN HERHANGİ BİRİNE SAHİP OLMAM DURUMUNDA YAPTIRMAMAM GEREKTİĞİ TARAFIMA TAVSİYE EDİLMİŞTİR. BÜTÜN SORUMLULUK BANA AİTTİR. YUKARIDAKİLERİN TÜMÜNÜ OKUDUM, ANLADIM VE TÜM KALICI MAKYAJ YÖNTEMLERİNİ YAPTIRMAYI KABUL EDİYORUM.
          </div>
          <div style="text-align:center;margin-top:8px;">
            <strong>İMZA</strong>
            <div style="display:flex;justify-content:center;margin-top:4px;">${sigImgOrBlank(record.customer_signature, 48)}</div>
          </div>
        </div>
      `;
    }

    // 6. CİLT BAKIMI SEANS TAKİP FORMU (LANDSCAPE)
    if (record.form_type === 'skincare_tracking') {
      const rows = Array.isArray(p.rows) && p.rows.length ? p.rows : Array.from({ length: 11 }, (_, i) => ({ session_no: i + 1 }));
      return `
        <div class="doc-sheet doc-landscape">
          <div class="doc-track-head">
            <div class="doc-brand">${esc(salonName)}</div>
            <div class="doc-track-title">CİLT BAKIMI<br/><span>— SEANS TAKİP FORMU —</span></div>
          </div>
          <table class="doc-track-meta">
            <tr>
              <td><strong>DANIŞAN ADI SOYADI:</strong> ${esc(customer.full_name)}</td>
              <td><strong>CİLT SORUNU / ENDİŞE:</strong> ${esc(p.skin_concern || '')}</td>
              <td><strong>İLK SEANS TARİHİ:</strong> ${esc(p.first_session_date ? fmtDateTR(p.first_session_date) : '')}</td>
              <td rowspan="4" style="width:170px;vertical-align:top;">
                <div style="text-align:center;font-weight:700;font-size:10px;">DANIŞAN İMZASI</div>
                ${sigImgOrBlank(record.customer_signature, 46)}
                <div style="font-size:10px;border-top:1px solid #cbd5e1;padding-top:3px;"><strong>TARİH:</strong> ${esc(formDate)}</div>
              </td>
            </tr>
            <tr>
              <td><strong>DOĞUM TARİHİ:</strong> ${esc(custBirth)}</td>
              <td><strong>PAKET TÜRÜ:</strong> ${esc(p.package_type || '')}</td>
              <td><strong>SON SEANS TARİHİ:</strong> ${esc(p.last_session_date ? fmtDateTR(p.last_session_date) : '')}</td>
            </tr>
            <tr>
              <td><strong>CİLT TİPİ:</strong> ${esc(p.skin_type || '')}</td>
              <td><strong>TOPLAM SEANS SAYISI:</strong> ${esc(p.total_sessions || '')}</td>
              <td rowspan="2"><strong>SONRASI BAKIM ÖNERİLERİ:</strong> ${esc(p.aftercare_notes || '')}</td>
            </tr>
            <tr>
              <td colspan="2"><strong>TELEFON:</strong> ${esc(customer.phone)}</td>
            </tr>
          </table>
          ${renderPurchasedServicesBox(p)}

          <table class="doc-grid-table">
            <thead>
              <tr>
                <th style="width:62px;">SEANS NO</th>
                <th style="width:74px;">TARİH</th>
                <th>UYGULANAN CİLT BAKIMI (PROTOKOL / İŞLEM ADI)</th>
                <th>UYGULANAN ÜRÜNLER</th>
                <th>CİLT ANALİZİ / DEĞERLENDİRME</th>
                <th>CİLT TEPKİSİ</th>
                <th>EV BAKIMI ÖNERİLERİ</th>
                <th>BİR SONRAKİ SEANSA NOT / PLAN</th>
                <th style="width:75px;">ESTETİSYEN</th>
                <th style="width:65px;">İMZA</th>
              </tr>
            </thead>
            <tbody>
              ${rows.map((r, i) => `
                <tr>
                  <td><strong>${i + 1}. SEANS</strong></td>
                  <td>${esc(r.date ? fmtDateTR(r.date) : '')}</td>
                  <td>${esc(r.protocol || '')}</td>
                  <td>${esc(r.products || '')}</td>
                  <td>${esc(r.analysis || '')}</td>
                  <td>${esc(r.reaction || '')}</td>
                  <td>${esc(r.home_care || '')}</td>
                  <td>${esc(r.next_plan || '')}</td>
                  <td>${esc(r.esthetician || '')}</td>
                  <td>${esc(r.sign_note || '')}</td>
                </tr>
              `).join('')}
              <tr style="background:#f8fafc;">
                <td colspan="2"><strong>MEMNUNİYET</strong></td>
                <td colspan="8" style="text-align:left;padding:6px 10px;font-size:10px;">
                  ${p.satisfaction === 'memnun' ? '☑' : '☐'} <strong>Memnun Kaldım</strong>
                  &nbsp;&nbsp;&nbsp;&nbsp;&nbsp;&nbsp;
                  ${p.satisfaction === 'memnun_degil' ? '☑' : '☐'} <strong>Memnun Kalmadım</strong>
                </td>
              </tr>
            </tbody>
          </table>

          <div class="doc-detail-box" style="min-height:48px;margin-top:8px;">
            <strong>GENEL DEĞERLENDİRME / NOTLAR:</strong> ${esc(p.general_notes || '')}
          </div>
          <div class="doc-track-foot">✦ DÜZENLİ BAKIM, SAĞLIKLI VE IŞILTILI BİR CİLDİN ANAHTARIDIR. ✦</div>
        </div>
      `;
    }

    // 7. LAZER EPİLASYON SEANS TAKİP VE MEMNUNİYET FORMU (LANDSCAPE)
    if (record.form_type === 'laser_tracking') {
      const sDates = Array.isArray(p.session_dates) ? p.session_dates : [];
      const cells = p.cells || {};
      const zoneSat = p.zone_satisfaction || {};
      return `
        <div class="doc-sheet doc-landscape">
          <div class="doc-track-head">
            <div class="doc-brand">${esc(salonName)}</div>
            <div class="doc-track-title">LAZER EPİLASYON<br/><span>— SEANS TAKİP VE MEMNUNİYET FORMU —</span></div>
          </div>
          <table class="doc-track-meta">
            <tr>
              <td><strong>DANIŞAN ADI SOYADI:</strong> ${esc(customer.full_name)}</td>
              <td><strong>KIL TİPİ:</strong> ${esc(p.hair_type || '')}</td>
              <td><strong>İLK SEANS TARİHİ:</strong> ${esc(p.first_session_date ? fmtDateTR(p.first_session_date) : '')}</td>
              <td rowspan="3" style="width:170px;vertical-align:top;">
                <div style="text-align:center;font-weight:700;font-size:10px;">DANIŞAN İMZASI</div>
                ${sigImgOrBlank(record.customer_signature, 42)}
                <div style="font-size:10px;border-top:1px solid #cbd5e1;padding-top:3px;"><strong>TARİH:</strong> ${esc(formDate)}</div>
              </td>
            </tr>
            <tr>
              <td><strong>DOĞUM TARİHİ:</strong> ${esc(custBirth)}</td>
              <td><strong>PAKET TÜRÜ:</strong> ${esc(p.package_type || '')}</td>
              <td><strong>SON SEANS TARİHİ:</strong> ${esc(p.last_session_date ? fmtDateTR(p.last_session_date) : '')}</td>
            </tr>
            <tr>
              <td><strong>CİLT TİPİ:</strong> ${esc(p.skin_type || '')}</td>
              <td><strong>TOPLAM SEANS SAYISI:</strong> ${esc(p.total_sessions || '')}</td>
              <td><strong>TELEFON:</strong> ${esc(customer.phone)}</td>
            </tr>
          </table>

          <table class="doc-grid-table doc-laser-table">
            <thead>
              <tr>
                <th style="width:86px;">BÖLGE</th>
                ${Array.from({ length: 12 }, (_, idx) => `
                  <th>
                    ${idx + 1}. SEANS
                    <div class="doc-th-date">${esc(sDates[idx] ? fmtDateTR(sDates[idx]) : '___/___/___')}</div>
                  </th>
                `).join('')}
                <th style="width:138px;">MEMNUNİYET</th>
              </tr>
            </thead>
            <tbody>
              ${LASER_ZONES.map((z) => {
                const row = Array.isArray(cells[z]) ? cells[z] : [];
                const sat = zoneSat[z] || '';
                return `
                  <tr>
                    <td><strong>${esc(z)}</strong></td>
                    ${Array.from({ length: 12 }, (_, idx) => `<td>${esc(row[idx] || '')}</td>`).join('')}
                    <td style="text-align:left;white-space:nowrap;font-size:8px;padding:2px 4px;">
                      ${sat === 'memnun' ? '☑' : '☐'} Memnun Kaldım<br/>
                      ${sat === 'memnun_degil' ? '☑' : '☐'} Memnun Kalmadım
                    </td>
                  </tr>`;
              }).join('')}
            </tbody>
          </table>
        </div>
      `;
    }

    return '<div class="muted">Desteklenmeyen form türü.</div>';
  }

  window.SalonForms = {
    FORM_DEFS,
    getFormDef,
    buildDefaultPayload,
    syncServicesIntoPayload,
    renderEditorHTML,
    initSignaturePad,
    collectEditorData,
    renderPrintableHTML,
  };
})();
