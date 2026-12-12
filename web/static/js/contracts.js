// MinimalDerma — Contracts, Consents & Session Tracking Form auto-creation, service sync & printing.
function determinePackageFormTypes(svc, hasPrice, existingForms) {
  const existingTypes = new Set((existingForms || []).map((f) => f.form_type));
  const toCreate = [];

  if (hasPrice) {
    toCreate.push('installment_contract');
  }
  if (!existingTypes.has('general_consent')) {
    toCreate.push('general_consent');
  }

  const cat = String((svc && svc.category) || '').toLowerCase();
  const name = String((svc && svc.name) || '').toLocaleLowerCase('tr-TR');

  const isLaser = cat === 'laser_epilation' || name.includes('lazer') || name.includes('epilasyon') || name.includes('alex') || name.includes('diode') || name.includes('buz');
  const isSkin = cat === 'skin_care' || name.includes('cilt') || name.includes('bakım') || name.includes('hydra') || name.includes('peeling') || name.includes('dermapen');
  const isPmu = cat === 'brow_lash_pmu' || name.includes('kalıcı') || name.includes('makyaj') || name.includes('microblading') || name.includes('kaş') || name.includes('dudak') || name.includes('dipliner') || name.includes('eyeliner');

  if (isLaser) {
    if (!existingTypes.has('epilation_risk_consent')) toCreate.push('epilation_risk_consent');
    toCreate.push('laser_tracking');
  } else if (isSkin) {
    if (!existingTypes.has('skincare_risk_consent')) toCreate.push('skincare_risk_consent');
    toCreate.push('skincare_tracking');
  } else if (isPmu) {
    if (!existingTypes.has('pmu_consent')) toCreate.push('pmu_consent');
  }

  return toCreate;
}

async function syncCustomerContractsAndConsents(customerId) {
  const c = state.customers.find((x) => x.id === customerId);
  if (!c) return 0;
  const fRes = await api(`/api/v1/customers/${customerId}/forms`).catch(() => ({ items: [] }));
  const forms = fRes.items || [];
  const allCustPkgs = state.packages.filter((p) => p.customer_id === customerId && p.status !== 'cancelled_settled' && p.status !== 'transferred');

  let updatedCount = 0;
  for (const f of forms) {
    if (!SERVICE_SYNC_FORM_TYPES.has(f.form_type)) continue;
    const { payload, changed } = window.SalonForms.syncServicesIntoPayload(
      f.form_type, f.payload, c, allCustPkgs, state.services, state.receivables
    );
    if (!changed) continue;
    try {
      await api(`/api/v1/customers/${customerId}/forms/${f.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          title: f.title,
          status: f.status || 'draft',
          payload,
          handwritten_ack: f.handwritten_ack || '',
          customer_signature: f.customer_signature || '',
          staff_signature: f.staff_signature || '',
        }),
      });
      updatedCount++;
    } catch (_) {}
  }
  return updatedCount;
}

async function autoCreateFormsForBundle(customerId, createdPkgs, newRec, hasPrice) {
  const c = state.customers.find((x) => x.id === customerId);
  if (!c) return 0;

  const existingTypes = new Set((state.customerForms || []).map((f) => f.form_type));
  const allCustPkgs = state.packages.filter((p) => p.customer_id === customerId && p.status !== 'cancelled_settled' && p.status !== 'transferred');
  const allCustRecs = state.receivables.filter((r) => r.customer_id === customerId && r.status !== 'cancelled');
  const targetRecs = newRec ? [newRec] : allCustRecs;
  const pkgsList = (createdPkgs && createdPkgs.length) ? createdPkgs : allCustPkgs.slice(0, 1);

  const formPlans = [];
  if (hasPrice) {
    const label = pkgsList.length > 1
      ? `Hizmet Paketi (${pkgsList.length} Hizmet)`
      : (() => {
          const p0 = pkgsList[0];
          const s0 = p0 && state.services.find((s) => s.id === p0.service_id);
          if (!s0) return '';
          return p0.sub_type ? `${s0.name} (${p0.sub_type})` : s0.name;
        })();
    formPlans.push({ formType: 'installment_contract', pkg: null, titleSuffix: label });
  }
  if (!existingTypes.has('general_consent')) {
    formPlans.push({ formType: 'general_consent', pkg: null, titleSuffix: '' });
    existingTypes.add('general_consent');
  }

  for (const p of pkgsList) {
    const svc = state.services.find((s) => s.id === p.service_id);
    const cat = String((svc && svc.category) || '').toLowerCase();
    const name = String((svc && svc.name) || '').toLocaleLowerCase('tr-TR');
    const isLaser = cat === 'laser_epilation' || name.includes('lazer') || name.includes('epilasyon') || name.includes('alex') || name.includes('diode') || name.includes('buz');
    const isSkin = cat === 'skin_care' || name.includes('cilt') || name.includes('bakım') || name.includes('hydra') || name.includes('peeling') || name.includes('dermapen');
    const isPmu = cat === 'brow_lash_pmu' || name.includes('kalıcı') || name.includes('makyaj') || name.includes('microblading') || name.includes('kaş') || name.includes('dudak') || name.includes('dipliner') || name.includes('eyeliner');
    const suffix = svc ? (p.sub_type ? `${svc.name} (${p.sub_type})` : svc.name) : '';

    if (isLaser) {
      if (!existingTypes.has('epilation_risk_consent')) {
        formPlans.push({ formType: 'epilation_risk_consent', pkg: null, titleSuffix: '' });
        existingTypes.add('epilation_risk_consent');
      }
      formPlans.push({ formType: 'laser_tracking', pkg: p, titleSuffix: suffix });
    } else if (isSkin) {
      if (!existingTypes.has('skincare_risk_consent')) {
        formPlans.push({ formType: 'skincare_risk_consent', pkg: null, titleSuffix: '' });
        existingTypes.add('skincare_risk_consent');
      }
      formPlans.push({ formType: 'skincare_tracking', pkg: p, titleSuffix: suffix });
    } else if (isPmu) {
      if (!existingTypes.has('pmu_consent')) {
        formPlans.push({ formType: 'pmu_consent', pkg: null, titleSuffix: '' });
        existingTypes.add('pmu_consent');
      }
    }
  }

  let createdCount = 0;
  for (const plan of formPlans) {
    const def = window.SalonForms.getFormDef(plan.formType);
    const pkgsForForm = plan.pkg ? [plan.pkg] : allCustPkgs;
    const payload = window.SalonForms.buildDefaultPayload(
      plan.formType, c, pkgsForForm, targetRecs, state.services, state.salonProfile, []
    );
    let title = def.title;
    if (plan.titleSuffix && (plan.formType === 'laser_tracking' || plan.formType === 'skincare_tracking' || plan.formType === 'installment_contract')) {
      title = `${def.short} — ${plan.titleSuffix}`;
    }
    try {
      await api(`/api/v1/customers/${customerId}/forms`, {
        method: 'POST',
        body: JSON.stringify({
          form_type: plan.formType,
          title,
          status: 'draft',
          payload,
          handwritten_ack: '',
          customer_signature: '',
          staff_signature: '',
        }),
      });
      createdCount++;
    } catch (_) {}
  }

  // Sync all customer contracts & consent forms so every contract reflects ALL purchased & manual services.
  await syncCustomerContractsAndConsents(customerId);
  return createdCount;
}

function openFormPickerModal() {
  const grid = $('#form-picker-grid');
  grid.innerHTML = window.SalonForms.FORM_DEFS.map((d) => `
    <button type="button" class="form-pick-card" data-action="pick-form-type" data-form-type="${escapeHTML(d.type)}">
      <strong>${escapeHTML(d.title)}</strong>
      <span>${escapeHTML(d.desc)}</span>
    </button>
  `).join('');
  $('#form-picker-modal').classList.remove('hidden');
}

function enrichFormRecordWithServices(record, customer) {
  if (!record || !customer || !SERVICE_SYNC_FORM_TYPES.has(record.form_type)) return record;
  const allCustPkgs = state.packages.filter((p) => p.customer_id === customer.id && p.status !== 'cancelled_settled' && p.status !== 'transferred');
  const { payload, changed } = window.SalonForms.syncServicesIntoPayload(
    record.form_type, record.payload, customer, allCustPkgs, state.services, state.receivables
  );
  if (!changed) return record;
  return { ...record, payload };
}

function openFormEditorModal(formType, existingRecord) {
  const c = state.customers.find((x) => x.id === state.selectedCustomerId);
  if (!c) return;
  const def = window.SalonForms.getFormDef(formType);
  const rawRecord = existingRecord || {
    id: null,
    form_type: formType,
    title: def.title,
    payload: window.SalonForms.buildDefaultPayload(
      formType, c, state.packages, state.receivables, state.services, state.salonProfile, state.customerSessions
    ),
    handwritten_ack: '',
    customer_signature: '',
    staff_signature: '',
  };
  const record = existingRecord ? enrichFormRecordWithServices(rawRecord, c) : rawRecord;

  $('#form-editor-title').textContent = def.title;
  $('#form-editor-subtitle').textContent = `${c.full_name} • ${c.phone}`;
  $('#form-editor-dialog').classList.toggle('xl', Boolean(def.landscape));

  const bodyEl = $('#form-editor-body');
  bodyEl.innerHTML = window.SalonForms.renderEditorHTML(
    formType, record.payload, record, c, state.salonProfile
  );
  $('#form-picker-modal').classList.add('hidden');
  $('#form-editor-modal').classList.remove('hidden');

  // Initialize digital signature canvases after modal is visible so dimensions are non-zero.
  const pads = {};
  const custCanvas = bodyEl.querySelector('[data-sig-pad="customer"]');
  if (custCanvas) {
    pads.customer = window.SalonForms.initSignaturePad(custCanvas, record.customer_signature);
  }
  const staffCanvas = bodyEl.querySelector('[data-sig-pad="staff"]');
  if (staffCanvas) {
    pads.staff = window.SalonForms.initSignaturePad(staffCanvas, record.staff_signature);
  }

  state.activeFormCtx = {
    formId: record.id || null,
    formType,
    title: record.title || def.title,
    basePayload: record.payload || {},
    pads,
  };
}

async function saveActiveForm(andPrint) {
  const ctx = state.activeFormCtx;
  if (!ctx || !state.selectedCustomerId) return;
  const c = state.customers.find((x) => x.id === state.selectedCustomerId);
  if (!c) return;

  const def = window.SalonForms.getFormDef(ctx.formType);
  const data = window.SalonForms.collectEditorData($('#form-editor-body'), ctx.formType, ctx.pads);
  if (ctx.basePayload) {
    if (Array.isArray(ctx.basePayload.purchased_services)) {
      data.payload.purchased_services = ctx.basePayload.purchased_services;
    }
    if (Array.isArray(ctx.basePayload.auto_selected_services)) {
      data.payload.auto_selected_services = ctx.basePayload.auto_selected_services;
    }
  }
  const reqBody = {
    form_type: ctx.formType,
    title: ctx.title || def.title,
    status: data.status,
    payload: data.payload,
    handwritten_ack: data.handwritten_ack,
    customer_signature: data.customer_signature,
    staff_signature: data.staff_signature,
  };

  try {
    let saved;
    if (ctx.formId) {
      saved = await api(`/api/v1/customers/${state.selectedCustomerId}/forms/${ctx.formId}`, {
        method: 'PUT',
        body: JSON.stringify(reqBody),
      });
    } else {
      saved = await api(`/api/v1/customers/${state.selectedCustomerId}/forms`, {
        method: 'POST',
        body: JSON.stringify(reqBody),
      });
    }
    $('#form-editor-modal').classList.add('hidden');
    showToast('Form kaydedildi.');
    await renderCustomerDetail(state.selectedCustomerId);
    if (andPrint && saved) {
      openPrintForm(saved);
    }
  } catch (err) {
    showToast('Form kaydedilemedi: ' + err.message, 'error');
  }
}

function setPrintOrientation(landscape, customMargin) {
  let tag = document.getElementById('print-orientation-style');
  if (!tag) {
    tag = document.createElement('style');
    tag.id = 'print-orientation-style';
    document.head.appendChild(tag);
  }
  const margin = customMargin || (landscape ? '8mm' : '10mm');
  tag.textContent = landscape
    ? `@media print { @page { size: A4 landscape; margin: ${margin}; } }`
    : `@media print { @page { size: A4 portrait; margin: ${margin}; } }`;
}

function openPrintForm(record) {
  const c = state.customers.find((x) => x.id === state.selectedCustomerId);
  if (!c || !record) return;
  const printRec = enrichFormRecordWithServices(record, c);
  const def = window.SalonForms.getFormDef(printRec.form_type);
  $('#print-modal-title').textContent = printRec.title || def.title;
  $('#print-modal-dialog').classList.toggle('xl', Boolean(def.landscape));
  setPrintOrientation(Boolean(def.landscape));
  $('#print-sheet').innerHTML = window.SalonForms.renderPrintableHTML(printRec, c, state.salonProfile);
  $('#print-modal').classList.remove('hidden');
}
