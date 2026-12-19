// MinimalDerma — Contracts, Consents & Session Tracking Form auto-creation, service sync & printing.
function classifyServiceDomain(svc) {
  const cat = String((svc && svc.category) || '').toLowerCase();
  const name = String((svc && svc.name) || '').toLocaleLowerCase('tr-TR');
  const isLaser = cat === 'laser_epilation' || name.includes('lazer') || name.includes('epilasyon') || name.includes('alex') || name.includes('diode') || name.includes('buz') || name.includes('iğneli') || name.includes('igneli');
  const isSkin = cat === 'skin_care' || name.includes('cilt') || name.includes('bakım') || name.includes('bakim') || name.includes('hydra') || name.includes('peeling') || name.includes('dermapen') || name.includes('akne') || name.includes('leke');
  const isPmu = cat === 'brow_lash_pmu' || name.includes('kalıcı') || name.includes('kalici') || name.includes('makyaj') || name.includes('microblading') || name.includes('kaş') || name.includes('kas') || name.includes('dudak') || name.includes('dipliner') || name.includes('eyeliner') || name.includes('kirpik');
  return { isLaser, isSkin, isPmu };
}

function filterPackagesByFormCategory(formType, custPkgs, services) {
  const svcById = new Map((services || []).map((s) => [s.id, s]));
  if (formType === 'epilation_risk_consent') {
    return (custPkgs || []).filter((p) => classifyServiceDomain(svcById.get(p.service_id)).isLaser);
  }
  if (formType === 'skincare_risk_consent') {
    return (custPkgs || []).filter((p) => classifyServiceDomain(svcById.get(p.service_id)).isSkin);
  }
  if (formType === 'pmu_consent') {
    return (custPkgs || []).filter((p) => classifyServiceDomain(svcById.get(p.service_id)).isPmu);
  }
  return custPkgs || [];
}

function getPackageDisplayLabel(pkg, services) {
  const svc = pkg && (services || []).find((s) => s.id === pkg.service_id);
  if (!svc) return '';
  return pkg.sub_type ? `${svc.name} (${pkg.sub_type})` : svc.name;
}

// Resolves which packages & receivables belong to a specific form record:
// - installment_contract: strictly scoped to its own package or multi-service bundle (never mixes other sales!)
// - epilation_risk_consent / skincare_risk_consent / pmu_consent: strictly scoped to that category's packages
// - general_consent: all active customer packages
function resolveFormScope(formType, record, customerId, allCustPkgs, allCustRecs, services) {
  const p = (record && record.payload && typeof record.payload === 'object') ? record.payload : {};

  if (formType === 'installment_contract' || formType === 'laser_tracking' || formType === 'skincare_tracking') {
    const isTracking = formType === 'laser_tracking' || formType === 'skincare_tracking';
    // 1. Explicit package IDs scope (preferred for single-package contracts and tracking forms)
    if (Array.isArray(p.scope_package_ids) && p.scope_package_ids.length > 0 && (isTracking || !p.scope_bundle_id)) {
      const idSet = new Set(p.scope_package_ids);
      const pkgs = allCustPkgs.filter((x) => idSet.has(x.id));
      const recs = allCustRecs.filter((r) => (p.scope_receivable_id && r.id === p.scope_receivable_id) || (r.package_id && idSet.has(r.package_id)) || (r.bundle_id && pkgs.some((x) => x.bundle_id === r.bundle_id)));
      return { pkgs, recs, inferredScope: null, explicit: true };
    }
    // 2. Explicit bundle scope (covers edits that add/remove items inside the same bundle)
    if (p.scope_bundle_id) {
      const pkgs = allCustPkgs.filter((x) => x.bundle_id === p.scope_bundle_id);
      const recs = allCustRecs.filter((r) => r.bundle_id === p.scope_bundle_id || (p.scope_receivable_id && r.id === p.scope_receivable_id));
      return { pkgs, recs, inferredScope: null, explicit: true };
    }
    // 3. Explicit receivable scope
    if (p.scope_receivable_id) {
      const rec = allCustRecs.find((r) => r.id === p.scope_receivable_id);
      if (rec && rec.bundle_id) {
        const pkgs = allCustPkgs.filter((x) => x.bundle_id === rec.bundle_id);
        return { pkgs, recs: [rec], inferredScope: { scope_bundle_id: rec.bundle_id, scope_receivable_id: rec.id }, explicit: true };
      }
      if (rec && rec.package_id) {
        const pkgs = allCustPkgs.filter((x) => x.id === rec.package_id);
        return { pkgs, recs: [rec], inferredScope: { scope_package_ids: [rec.package_id], scope_receivable_id: rec.id }, explicit: true };
      }
      return { pkgs: [], recs: rec ? [rec] : [], inferredScope: null, explicit: true };
    }

    // 4. Legacy contract/tracking fallback (created before scope_* fields existed):
    // Infer unambiguously from title suffix ("... — <Paket Adı>")
    const title = String((record && record.title) || '');
    const sepIdx = title.indexOf(' — ');
    if (sepIdx > 0) {
      const suffix = title.slice(sepIdx + 3).trim();
      if (suffix) {
        if (!isTracking && (suffix.startsWith('Hizmet Paketi') || suffix.startsWith('Karma Paket'))) {
          const bundleIds = Array.from(new Set(allCustPkgs.map((x) => x.bundle_id).filter(Boolean)));
          if (bundleIds.length === 1) {
            const bid = bundleIds[0];
            const pkgs = allCustPkgs.filter((x) => x.bundle_id === bid);
            const recs = allCustRecs.filter((r) => r.bundle_id === bid);
            return {
              pkgs,
              recs,
              explicit: true,
              inferredScope: {
                scope_bundle_id: bid,
                scope_package_ids: pkgs.map((x) => x.id),
                scope_receivable_id: recs[0] ? recs[0].id : '',
              },
            };
          }
        } else {
          const singleMatches = allCustPkgs.filter((x) => !x.bundle_id && getPackageDisplayLabel(x, services) === suffix);
          const allMatches = singleMatches.length ? singleMatches : allCustPkgs.filter((x) => getPackageDisplayLabel(x, services) === suffix);
          if (allMatches.length === 1) {
            const target = allMatches[0];
            const recs = allCustRecs.filter((r) => (target.bundle_id && r.bundle_id === target.bundle_id) || r.package_id === target.id);
            return {
              pkgs: [target],
              recs,
              explicit: true,
              inferredScope: {
                scope_bundle_id: target.bundle_id || '',
                scope_package_ids: [target.id],
                scope_receivable_id: recs[0] ? recs[0].id : '',
              },
            };
          }
          // If multiple packages share the same service name (e.g. old archived + new active), match by closest created_at
          if (allMatches.length > 1 && record && record.created_at) {
            const fTime = new Date(record.created_at).getTime();
            if (Number.isFinite(fTime)) {
              const sorted = [...allMatches].sort((a, b) => Math.abs(new Date(a.created_at || 0).getTime() - fTime) - Math.abs(new Date(b.created_at || 0).getTime() - fTime));
              const closest = sorted[0];
              const diffMs = Math.abs(new Date(closest.created_at || 0).getTime() - fTime);
              if (diffMs <= 10 * 60 * 1000) { // within 10 minutes of package creation
                const recs = allCustRecs.filter((r) => (closest.bundle_id && r.bundle_id === closest.bundle_id) || r.package_id === closest.id);
                return {
                  pkgs: [closest],
                  recs,
                  explicit: true,
                  inferredScope: {
                    scope_bundle_id: closest.bundle_id || '',
                    scope_package_ids: [closest.id],
                    scope_receivable_id: recs[0] ? recs[0].id : '',
                  },
                };
              }
            }
          }
        }
      }
    }

    const archPkgIds = typeof archivedPackageIdSet === 'function' ? archivedPackageIdSet() : new Set();
    const activeCustPkgs = allCustPkgs.filter((x) => !archPkgIds.has(x.id));
    const activeCustRecs = typeof isReceivableArchived === 'function'
      ? allCustRecs.filter((r) => !isReceivableArchived(r, archPkgIds, false))
      : allCustRecs;

    if (isTracking) {
      const catFilter = formType === 'laser_tracking' ? 'epilation_risk_consent' : 'skincare_risk_consent';
      const activeCat = filterPackagesByFormCategory(catFilter, activeCustPkgs, services);
      const fallbackCat = activeCat.length ? activeCat : filterPackagesByFormCategory(catFilter, allCustPkgs, services);
      return { pkgs: fallbackCat, recs: activeCat.length ? activeCustRecs : allCustRecs, inferredScope: null, explicit: false };
    }
    // Manually added general contract without a bound package/bundle
    const hasActive = activeCustPkgs.length > 0 || activeCustRecs.length > 0;
    return { pkgs: hasActive ? activeCustPkgs : allCustPkgs, recs: hasActive ? activeCustRecs : allCustRecs, inferredScope: null, explicit: false };
  }

  const archPkgIds = typeof archivedPackageIdSet === 'function' ? archivedPackageIdSet() : new Set();
  const activeCustPkgs = allCustPkgs.filter((x) => !archPkgIds.has(x.id));
  const activeCustRecs = typeof isReceivableArchived === 'function'
    ? allCustRecs.filter((r) => !isReceivableArchived(r, archPkgIds, false))
    : allCustRecs;

  if (formType === 'epilation_risk_consent' || formType === 'skincare_risk_consent' || formType === 'pmu_consent') {
    const activeCat = filterPackagesByFormCategory(formType, activeCustPkgs, services);
    const hasActiveCat = activeCat.length > 0;
    return {
      pkgs: hasActiveCat ? activeCat : filterPackagesByFormCategory(formType, allCustPkgs, services),
      recs: hasActiveCat ? activeCustRecs : allCustRecs,
      inferredScope: null,
    };
  }

  // general_consent covers ONLY active customer services (falls back to archived only when viewing an archived customer's form)
  const hasActive = activeCustPkgs.length > 0 || activeCustRecs.length > 0;
  return {
    pkgs: hasActive ? activeCustPkgs : allCustPkgs,
    recs: hasActive ? activeCustRecs : allCustRecs,
    inferredScope: null,
  };
}

function determinePackageFormTypes(svc, hasPrice, existingForms) {
  const existingTypes = new Set((existingForms || []).map((f) => f.form_type));
  const toCreate = [];

  if (hasPrice) {
    toCreate.push('installment_contract');
  }
  if (!existingTypes.has('general_consent')) {
    toCreate.push('general_consent');
  }

  const { isLaser, isSkin, isPmu } = classifyServiceDomain(svc);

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
  const allCustRecs = state.receivables.filter((r) => r.customer_id === customerId && r.status !== 'cancelled');

  let updatedCount = 0;
  for (const f of forms) {
    if (!SERVICE_SYNC_FORM_TYPES.has(f.form_type)) continue;
    const scope = resolveFormScope(f.form_type, f, customerId, allCustPkgs, allCustRecs, state.services);
    const { payload, changed } = window.SalonForms.syncServicesIntoPayload(
      f.form_type, f.payload, c, scope.pkgs, state.services, scope.recs
    );
    let dirty = changed;
    if (scope.inferredScope) {
      if (scope.inferredScope.scope_bundle_id && payload.scope_bundle_id !== scope.inferredScope.scope_bundle_id) {
        payload.scope_bundle_id = scope.inferredScope.scope_bundle_id;
        dirty = true;
      }
      if (Array.isArray(scope.inferredScope.scope_package_ids) && scope.inferredScope.scope_package_ids.length) {
        payload.scope_package_ids = scope.inferredScope.scope_package_ids;
        dirty = true;
      }
      if (scope.inferredScope.scope_receivable_id && payload.scope_receivable_id !== scope.inferredScope.scope_receivable_id) {
        payload.scope_receivable_id = scope.inferredScope.scope_receivable_id;
        dirty = true;
      }
    }
    if (!dirty) continue;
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
  const targetRecs = newRec ? [newRec] : [];
  const pkgsList = (createdPkgs && createdPkgs.length) ? createdPkgs : allCustPkgs.slice(0, 1);
  const saleBundleId = (newRec && newRec.bundle_id)
    || (pkgsList.length > 1 && pkgsList[0] && pkgsList[0].bundle_id)
    || '';

  const archPkgIds = typeof archivedPackageIdSet === 'function' ? archivedPackageIdSet() : new Set();
  const activeCustPkgs = allCustPkgs.filter((x) => !archPkgIds.has(x.id));
  const activeCustRecs = typeof isReceivableArchived === 'function'
    ? allCustRecs.filter((r) => !isReceivableArchived(r, archPkgIds, false))
    : allCustRecs;
  const consentPkgs = activeCustPkgs.length ? activeCustPkgs : pkgsList;
  const consentRecs = activeCustRecs.length ? activeCustRecs : targetRecs;

  const formPlans = [];
  if (hasPrice) {
    const label = pkgsList.length > 1
      ? `Hizmet Paketi (${pkgsList.length} Hizmet)`
      : getPackageDisplayLabel(pkgsList[0], state.services);
    formPlans.push({
      formType: 'installment_contract',
      pkgs: pkgsList,
      recs: targetRecs,
      scope: {
        scope_bundle_id: saleBundleId || '',
        scope_package_ids: pkgsList.map((p) => p.id).filter(Boolean),
        scope_receivable_id: (newRec && newRec.id) ? newRec.id : '',
      },
      titleSuffix: label,
    });
  }
  if (!existingTypes.has('general_consent')) {
    formPlans.push({ formType: 'general_consent', pkgs: consentPkgs, recs: consentRecs, scope: null, titleSuffix: '' });
    existingTypes.add('general_consent');
  }

  for (const p of pkgsList) {
    const svc = state.services.find((s) => s.id === p.service_id);
    const { isLaser, isSkin, isPmu } = classifyServiceDomain(svc);
    const suffix = getPackageDisplayLabel(p, state.services);

    if (isLaser) {
      if (!existingTypes.has('epilation_risk_consent')) {
        formPlans.push({
          formType: 'epilation_risk_consent',
          pkgs: filterPackagesByFormCategory('epilation_risk_consent', consentPkgs, state.services),
          recs: consentRecs,
          scope: null,
          titleSuffix: '',
        });
        existingTypes.add('epilation_risk_consent');
      }
      formPlans.push({
        formType: 'laser_tracking',
        pkgs: [p],
        recs: targetRecs,
        scope: {
          scope_bundle_id: p.bundle_id || saleBundleId || '',
          scope_package_ids: [p.id],
          scope_receivable_id: (newRec && newRec.id) ? newRec.id : '',
        },
        titleSuffix: suffix,
      });
    } else if (isSkin) {
      if (!existingTypes.has('skincare_risk_consent')) {
        formPlans.push({
          formType: 'skincare_risk_consent',
          pkgs: filterPackagesByFormCategory('skincare_risk_consent', consentPkgs, state.services),
          recs: consentRecs,
          scope: null,
          titleSuffix: '',
        });
        existingTypes.add('skincare_risk_consent');
      }
      formPlans.push({
        formType: 'skincare_tracking',
        pkgs: [p],
        recs: targetRecs,
        scope: {
          scope_bundle_id: p.bundle_id || saleBundleId || '',
          scope_package_ids: [p.id],
          scope_receivable_id: (newRec && newRec.id) ? newRec.id : '',
        },
        titleSuffix: suffix,
      });
    } else if (isPmu) {
      if (!existingTypes.has('pmu_consent')) {
        formPlans.push({
          formType: 'pmu_consent',
          pkgs: filterPackagesByFormCategory('pmu_consent', consentPkgs, state.services),
          recs: consentRecs,
          scope: null,
          titleSuffix: '',
        });
        existingTypes.add('pmu_consent');
      }
    }
  }

  let createdCount = 0;
  for (const plan of formPlans) {
    const def = window.SalonForms.getFormDef(plan.formType);
    const payload = window.SalonForms.buildDefaultPayload(
      plan.formType, c, plan.pkgs, plan.recs, state.services, state.salonProfile, []
    );
    if (plan.scope) {
      if (plan.scope.scope_bundle_id) payload.scope_bundle_id = plan.scope.scope_bundle_id;
      if (Array.isArray(plan.scope.scope_package_ids) && plan.scope.scope_package_ids.length) {
        payload.scope_package_ids = plan.scope.scope_package_ids;
      }
      if (plan.scope.scope_receivable_id) payload.scope_receivable_id = plan.scope.scope_receivable_id;
    }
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

  // Sync existing customer contracts & consent forms within their respective scopes.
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
  const allCustRecs = state.receivables.filter((r) => r.customer_id === customer.id && r.status !== 'cancelled');
  const scope = resolveFormScope(record.form_type, record, customer.id, allCustPkgs, allCustRecs, state.services);
  const { payload, changed } = window.SalonForms.syncServicesIntoPayload(
    record.form_type, record.payload, customer, scope.pkgs, state.services, scope.recs
  );
  if (!changed) return record;
  return { ...record, payload };
}

function openFormEditorModal(formType, existingRecord) {
  const c = state.customers.find((x) => x.id === state.selectedCustomerId);
  if (!c) return;
  const def = window.SalonForms.getFormDef(formType);
  const archPkgIds = typeof archivedPackageIdSet === 'function' ? archivedPackageIdSet() : new Set();
  const activeCustPkgs = state.packages.filter(
    (p) => p.customer_id === c.id && p.status !== 'cancelled_settled' && p.status !== 'transferred' && !archPkgIds.has(p.id)
  );
  const activeCustRecs = typeof isReceivableArchived === 'function'
    ? state.receivables.filter((r) => r.customer_id === c.id && r.status !== 'cancelled' && !isReceivableArchived(r, archPkgIds, false))
    : state.receivables.filter((r) => r.customer_id === c.id && r.status !== 'cancelled');
  const activeSessions = (state.customerSessions || []).filter((s) => !archPkgIds.has(s.package_id));
  const defaultPkgs = filterPackagesByFormCategory(formType, activeCustPkgs, state.services);
  const rawRecord = existingRecord || {
    id: null,
    form_type: formType,
    title: def.title,
    payload: window.SalonForms.buildDefaultPayload(
      formType, c, defaultPkgs, activeCustRecs, state.services, state.salonProfile, activeSessions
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
    if (ctx.basePayload.scope_bundle_id) {
      data.payload.scope_bundle_id = ctx.basePayload.scope_bundle_id;
    }
    if (Array.isArray(ctx.basePayload.scope_package_ids) && ctx.basePayload.scope_package_ids.length) {
      data.payload.scope_package_ids = ctx.basePayload.scope_package_ids;
    }
    if (ctx.basePayload.scope_receivable_id) {
      data.payload.scope_receivable_id = ctx.basePayload.scope_receivable_id;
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

function syncThermalPrintPageSize() {
  const sheet = $('#print-sheet');
  if (!sheet || !sheet.classList.contains('thermal-80-mode')) return;
  const receipt = sheet.querySelector('.thermal-receipt-80');
  const px = receipt ? receipt.getBoundingClientRect().height : 520;
  // Convert rendered CSS px (96dpi) to exact mm (+8mm safety buffer for thermal cutter)
  // Chrome/Edge ignore `@page { size: 80mm auto; }` and fall back to A4; explicit mm height works reliably.
  const heightMm = Math.max(90, Math.ceil(px / 3.7795275591) + 8);
  let tag = document.getElementById('print-orientation-style');
  if (!tag) {
    tag = document.createElement('style');
    tag.id = 'print-orientation-style';
    document.head.appendChild(tag);
  }
  tag.textContent = `@media print { @page { size: 80mm ${heightMm}mm; margin: 0; } }`;
}

function setPrintOrientation(landscape, customMargin, pageSize) {
  let tag = document.getElementById('print-orientation-style');
  if (!tag) {
    tag = document.createElement('style');
    tag.id = 'print-orientation-style';
    document.head.appendChild(tag);
  }
  const sheet = $('#print-sheet');
  const modeToggle = $('#print-makbuz-mode-toggle');
  if (pageSize === '80mm') {
    sheet?.classList.add('thermal-80-mode');
    tag.textContent = `@media print { @page { size: 80mm 160mm; margin: 0; } }`;
    return;
  }
  sheet?.classList.remove('thermal-80-mode');
  if (pageSize !== 'makbuz-a4') {
    modeToggle?.classList.add('hidden');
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
