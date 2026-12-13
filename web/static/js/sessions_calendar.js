// MinimalDerma — Live Session Conflict Detection & Daily Hourly Specialist Calendar View.

function parseHHMMToMinutes(raw) {
  const s = String(raw || '').trim();
  if (!/^\d{2}:\d{2}$/.test(s)) return -1;
  const [h, m] = s.split(':').map(Number);
  if (h < 0 || h > 23 || m < 0 || m > 59) return -1;
  return h * 60 + m;
}

// Returns a Set of package_ids that have a same-day, same-specialist conflict within <= 30 minutes.
function detectConflictPackageIds(items) {
  const conflicts = new Set();
  const list = Array.isArray(items) ? items : [];
  for (let i = 0; i < list.length; i++) {
    const a = list[i];
    if (!a || !a.next_session_date || !a.next_session_time || !a.effective_staff_name) continue;
    const minA = parseHHMMToMinutes(a.next_session_time);
    if (minA < 0) continue;
    const staffA = String(a.effective_staff_name).trim().toLocaleLowerCase('tr-TR');
    for (let j = i + 1; j < list.length; j++) {
      const b = list[j];
      if (!b || b.next_session_date !== a.next_session_date || !b.next_session_time || !b.effective_staff_name) continue;
      if (String(b.effective_staff_name).trim().toLocaleLowerCase('tr-TR') !== staffA) continue;
      const minB = parseHHMMToMinutes(b.next_session_time);
      if (minB >= 0 && Math.abs(minA - minB) <= 30) {
        conflicts.add(a.package_id);
        conflicts.add(b.package_id);
      }
    }
  }
  return conflicts;
}

/* ==================== 1. LIVE CONFLICT CHECK IN MODALS ==================== */

function resolveEffectiveStaffForConflict(pkgId, selectSel, manualSel) {
  const sel = $(selectSel);
  const manual = $(manualSel);
  if (sel) {
    if (sel.value === MANUAL_OPTION) {
      const m = String((manual && manual.value) || '').trim();
      if (m) return m;
    } else if (sel.value) {
      return String(sel.value).trim();
    }
  }
  const pkg = findSessionTargetPackage(pkgId);
  if (!pkg) return '';
  return String(pkg.assigned_staff_name || pkg.preferred_staff_name || '').trim();
}

function renderSessionConflictBanner(bannerEl, data, dateVal, timeVal, staffName) {
  if (!bannerEl) return;
  if (!data || !dateVal) {
    bannerEl.classList.add('hidden');
    bannerEl.innerHTML = '';
    return;
  }
  const staffConflicts = Array.isArray(data.staff_conflicts) ? data.staff_conflicts : [];
  const sameTimeOthers = Array.isArray(data.same_time_others) ? data.same_time_others : [];

  if (staffConflicts.length > 0) {
    const hasExact = staffConflicts.some((c) => c.exact_time);
    bannerEl.className = `settle-banner ${hasExact ? 'balance_due' : 'refund'} small`;
    const rows = staffConflicts.map((c) => {
      const svc = c.sub_type ? `${c.service_name} — ${c.sub_type}` : c.service_name;
      const prox = c.exact_time ? 'Aynı saat' : `${c.diff_minutes} dk fark`;
      return `<li><strong>${escapeHTML(c.next_session_time || '')}</strong> (${escapeHTML(prox)}) — ${escapeHTML(c.customer_name)} • ${escapeHTML(svc)} (${c.next_session_no}. Seans)</li>`;
    }).join('');
    bannerEl.innerHTML = `
      <div><strong>⚠️ Uzman Çakışması:</strong> ${escapeHTML(staffName || 'Seçili uzman')} için ${escapeHTML(formatDateTR(dateVal))} ${escapeHTML(timeVal || '')} civarında başka seans planlı!</div>
      <ul style="margin:6px 0 0 18px;padding:0;">${rows}</ul>`;
    bannerEl.classList.remove('hidden');
    return;
  }

  if (timeVal) {
    bannerEl.className = 'settle-banner even small';
    const staffLabel = staffName ? `${staffName} ` : '';
    const extra = sameTimeOthers.length > 0
      ? ` (Bilgi: Aynı saatte farklı uzmanlarda ${sameTimeOthers.length} seans planlı.)`
      : (data.staff_day_count > 0 && staffName ? ` (${staffName} için o gün toplam ${data.staff_day_count} başka seans var.)` : '');
    bannerEl.textContent = `✓ ${staffLabel}${formatDateTR(dateVal)} ${timeVal} saatinde müsait.${extra}`;
    bannerEl.classList.remove('hidden');
    return;
  }

  if (staffName && data.staff_day_count > 0) {
    bannerEl.className = 'settle-banner even small';
    bannerEl.textContent = `Bilgi: ${staffName} için ${formatDateTR(dateVal)} tarihinde ${data.staff_day_count} planlı seans bulunuyor. Çakışma kontrolü için saat de girebilirsiniz.`;
    bannerEl.classList.remove('hidden');
    return;
  }

  bannerEl.classList.add('hidden');
  bannerEl.innerHTML = '';
}

const conflictCheckTimers = {};

function scheduleModalConflictCheck(mode) {
  clearTimeout(conflictCheckTimers[mode]);
  conflictCheckTimers[mode] = setTimeout(() => {
    runModalConflictCheck(mode).catch(() => {});
  }, 160);
}

async function runModalConflictCheck(mode) {
  const isUse = mode === 'use-session';
  const pkgId = $(isUse ? '#use-session-pkg-id' : '#next-staff-pkg-id')?.value || '';
  const dateVal = String($(isUse ? '#use-session-next-date' : '#next-staff-date')?.value || '').trim();
  const timeVal = String($(isUse ? '#use-session-next-time' : '#next-staff-time')?.value || '').trim();
  const bannerEl = $(isUse ? '#use-session-conflict-banner' : '#next-staff-conflict-banner');
  const stateKey = isUse ? 'useSessionConflict' : 'nextStaffConflict';

  if (!dateVal) {
    state[stateKey] = null;
    renderSessionConflictBanner(bannerEl, null, '', '', '');
    return null;
  }

  const staffName = resolveEffectiveStaffForConflict(
    pkgId,
    isUse ? '#use-session-next-staff-select' : '#next-staff-select',
    isUse ? '#use-session-next-staff-manual' : '#next-staff-manual',
  );

  const params = new URLSearchParams({ date: dateVal });
  if (timeVal) params.set('time', timeVal);
  if (staffName) params.set('staff', staffName);
  if (pkgId) params.set('exclude_package_id', pkgId);

  const data = await api(`/api/v1/sessions/conflicts?${params.toString()}`).catch(() => null);
  state[stateKey] = data;
  renderSessionConflictBanner(bannerEl, data, dateVal, timeVal, staffName);
  return data;
}

function confirmSessionConflictIfAny(conflictData) {
  if (!conflictData || !Array.isArray(conflictData.staff_conflicts) || !conflictData.staff_conflicts.length) {
    return true;
  }
  const lines = conflictData.staff_conflicts.map((c) => {
    const svc = c.sub_type ? `${c.service_name} — ${c.sub_type}` : c.service_name;
    return `• ${c.next_session_time} — ${c.customer_name} (${svc})`;
  }).join('\n');
  return window.confirm(
    `⚠️ UZMAN ÇAKIŞMASI UYARISI\n\n${conflictData.staff || 'Seçili uzman'} için ${formatDateTR(conflictData.date)} ${conflictData.time || ''} civarında zaten planlı seans var:\n${lines}\n\nYine de bu saatte kaydetmek istiyor musunuz?`
  );
}

/* ==================== 2. DAILY HOURLY SPECIALIST CALENDAR ==================== */

function formatTurkishLongDate(iso) {
  if (!iso) return '—';
  const [y, m, d] = iso.split('-').map(Number);
  if (!y || !m || !d) return iso;
  const dt = new Date(y, m - 1, d);
  return dt.toLocaleDateString('tr-TR', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
}

function shiftISODate(iso, deltaDays) {
  const base = iso || todayISO();
  const [y, m, d] = base.split('-').map(Number);
  const dt = new Date(y, m - 1, d + deltaDays);
  return `${dt.getFullYear()}-${String(dt.getMonth() + 1).padStart(2, '0')}-${String(dt.getDate()).padStart(2, '0')}`;
}

function setSessionsViewMode(mode) {
  const next = mode === 'calendar' ? 'calendar' : 'list';
  state.sessionsViewMode = next;
  if (!state.calendarDate) state.calendarDate = todayISO();

  $('#sessions-view-list-btn')?.classList.toggle('active-filter', next === 'list');
  $('#sessions-view-cal-btn')?.classList.toggle('active-filter', next === 'calendar');
  $('#sessions-list-card')?.classList.toggle('hidden', next === 'calendar');
  $('#sessions-calendar-wrap')?.classList.toggle('hidden', next !== 'calendar');
  $('#sessions-subtabs-row')?.classList.toggle('hidden', next === 'calendar');
  $('#sessions-date-filter-row')?.classList.toggle('hidden', next === 'calendar');
  $('#upcoming-sort')?.classList.toggle('hidden', next === 'calendar');

  if (next === 'calendar') {
    loadSessionsCalendarDay();
  } else {
    loadUpcomingSessionsPage();
  }
}

function syncCalendarFilterDropdowns() {
  const svcSel = $('#upcoming-service-filter');
  if (svcSel) {
    const curSvc = state.upcomingSessionsServiceId || '';
    svcSel.innerHTML = `<option value="">Tüm Hizmetler</option>`
      + (state.services || [])
          .slice()
          .sort((a, b) => String(a.name || '').localeCompare(String(b.name || ''), 'tr'))
          .map((s) => `<option value="${escapeHTML(s.id)}" ${curSvc === s.id ? 'selected' : ''}>${escapeHTML(s.name)}</option>`)
          .join('');
  }
  const staffSel = $('#upcoming-staff-filter');
  if (staffSel) {
    const names = new Set((state.staff || []).map((s) => String(s.name || '').trim()).filter(Boolean));
    for (const it of state.calendarDayItems || []) {
      if (it.effective_staff_name) names.add(String(it.effective_staff_name).trim());
    }
    const sortedNames = Array.from(names).sort((a, b) => a.localeCompare(b, 'tr'));
    const curVal = state.upcomingSessionsStaff || '';
    staffSel.innerHTML = `<option value="">Tüm Uzmanlar</option>`
      + sortedNames.map((n) => `<option value="${escapeHTML(n)}" ${curVal === n ? 'selected' : ''}>${escapeHTML(n)}</option>`).join('')
      + `<option value="__unassigned__" ${curVal === '__unassigned__' ? 'selected' : ''}>Uzman Atanmamış</option>`;
  }
  $('#upcoming-special-btn')?.classList.toggle('active-filter', Boolean(state.upcomingSessionsOnlySpecial));
  const hasFilters = Boolean(
    state.upcomingSessionsStaff ||
    state.upcomingSessionsServiceId ||
    state.upcomingSessionsOnlySpecial ||
    state.upcomingSessionsSearch.trim()
  );
  $('#sessions-clear-filters-btn')?.classList.toggle('hidden', !hasFilters);
}

async function loadSessionsCalendarDay() {
  if (!state.user) return;
  if (!state.calendarDate) state.calendarDate = todayISO();
  syncCalendarFilterDropdowns();

  const params = new URLSearchParams({
    filter: 'scheduled',
    date_from: state.calendarDate,
    date_to: state.calendarDate,
    sort: 'schedule',
    limit: '200',
    offset: '0',
  });
  if (state.upcomingSessionsStaff) params.set('staff', state.upcomingSessionsStaff);
  if (state.upcomingSessionsServiceId) params.set('service_id', state.upcomingSessionsServiceId);
  if (state.upcomingSessionsOnlySpecial) params.set('only_special', 'true');
  if (state.upcomingSessionsSearch.trim()) params.set('q', state.upcomingSessionsSearch.trim());

  const res = await api(`/api/v1/sessions/upcoming?${params.toString()}`).catch(() => null);
  if (!res) return;
  state.calendarDayItems = res.items || [];
  // Keep upcomingSessionsPage.items synced so WhatsApp / UseSession / NextStaff lookups work directly from calendar cards!
  state.upcomingSessionsPage.items = state.calendarDayItems;
  if (res.counts) state.upcomingSessionsPage.counts = res.counts;
  syncCalendarFilterDropdowns();
  renderSessionsCalendarView();
}

function renderSessionsCalendarView() {
  const day = state.calendarDate || todayISO();
  const dateInput = $('#cal-day-date');
  if (dateInput && dateInput.value !== day) dateInput.value = day;
  const titleEl = $('#cal-day-title');
  if (titleEl) {
    const isToday = day === todayISO();
    titleEl.textContent = formatTurkishLongDate(day) + (isToday ? ' (Bugün)' : '');
  }

  const items = Array.isArray(state.calendarDayItems) ? state.calendarDayItems : [];
  const conflictIds = detectConflictPackageIds(items);

  // Build specialist columns
  const UNASSIGNED_KEY = '__unassigned__';
  const colNames = [];
  const seenLow = new Set();
  const addCol = (name) => {
    const clean = String(name || '').trim();
    if (!clean) return;
    const low = clean.toLocaleLowerCase('tr-TR');
    if (seenLow.has(low)) return;
    seenLow.add(low);
    colNames.push(clean);
  };

  if (state.upcomingSessionsStaff === '__unassigned__') {
    // Only unassigned column
  } else if (state.upcomingSessionsStaff) {
    addCol(state.upcomingSessionsStaff);
  } else {
    (state.staff || []).forEach((st) => addCol(st.name));
    items.forEach((it) => { if (it.effective_staff_name) addCol(it.effective_staff_name); });
  }

  const hasUnassigned = items.some((it) => !String(it.effective_staff_name || '').trim());
  const columns = colNames.map((name) => ({ key: name.toLocaleLowerCase('tr-TR'), label: name }));
  if (hasUnassigned || columns.length === 0) {
    columns.push({ key: UNASSIGNED_KEY, label: 'Uzman Atanmadı' });
  }

  // Determine hour range (default 09..20, auto-expanding for earlier/later bookings)
  let minHour = 9;
  let maxHour = 20;
  let hasUntimed = false;
  for (const it of items) {
    const mins = parseHHMMToMinutes(it.next_session_time);
    if (mins < 0) {
      hasUntimed = true;
    } else {
      const h = Math.floor(mins / 60);
      if (h < minHour) minHour = h;
      if (h > maxHour) maxHour = h;
    }
  }

  // Group items by (rowKey, colKey)
  const cellMap = new Map();
  const pushCell = (rowKey, colKey, item) => {
    const k = `${rowKey}::${colKey}`;
    if (!cellMap.has(k)) cellMap.set(k, []);
    cellMap.get(k).push(item);
  };
  for (const it of items) {
    const staffClean = String(it.effective_staff_name || '').trim();
    const colKey = staffClean ? staffClean.toLocaleLowerCase('tr-TR') : UNASSIGNED_KEY;
    const mins = parseHHMMToMinutes(it.next_session_time);
    const rowKey = mins < 0 ? 'untimed' : String(Math.floor(mins / 60));
    pushCell(rowKey, colKey, it);
  }

  // Update summary pill
  const sumEl = $('#cal-day-summary');
  if (sumEl) {
    const conflictNote = conflictIds.size > 0
      ? ` • <span class="badge overdue">${conflictIds.size} çakışan seans</span>`
      : '';
    sumEl.innerHTML = `<strong>${items.length}</strong> planlı seans • ${columns.length} sütun${conflictNote}`;
  }

  const renderCard = (it) => {
    const isConflict = conflictIds.has(it.package_id);
    const svcTitle = it.sub_type ? `${it.service_name} — ${it.sub_type}` : (it.service_name || 'Hizmet');
    const isSpecial = it.staff_source === 'next_session';
    return `
      <div class="cal-event-card ${isConflict ? 'is-conflict' : ''}">
        <div class="cal-event-top">
          <span class="cal-event-time">${escapeHTML(it.next_session_time || 'Saatsiz')}</span>
          <div class="pill-row" style="gap:4px;">
            ${isConflict ? '<span class="badge overdue">Çakışma!</span>' : ''}
            ${isSpecial ? '<span class="badge pending">Özel</span>' : ''}
          </div>
        </div>
        <a href="#" class="cal-event-cust" data-action="open-customer" data-id="${escapeHTML(it.customer_id)}">${escapeHTML(it.customer_name)}</a>
        <div class="cal-event-svc">${escapeHTML(svcTitle)} <span class="muted">(${it.next_session_no}/${it.total_sessions})</span></div>
        ${it.next_session_note ? `<div class="muted" style="font-size:0.74rem;margin-top:2px;">Not: ${escapeHTML(it.next_session_note)}</div>` : ''}
        <div class="cal-event-actions">
          <button type="button" class="btn xs accent" data-action="open-use-session" data-id="${escapeHTML(it.package_id)}">+ İşle</button>
          <button type="button" class="btn xs ghost" data-action="open-next-staff" data-id="${escapeHTML(it.package_id)}">Planla</button>
          ${it.customer_phone ? `<button type="button" class="btn xs wa-btn" data-action="wa-session" data-id="${escapeHTML(it.package_id)}" title="WhatsApp hatırlatma">WA</button>` : ''}
        </div>
      </div>`;
  };

  const hours = [];
  for (let h = minHour; h <= maxHour; h++) hours.push(h);

  const headCols = columns.map((c) => {
    const colCount = items.filter((it) => {
      const k = String(it.effective_staff_name || '').trim().toLocaleLowerCase('tr-TR') || UNASSIGNED_KEY;
      return k === c.key;
    }).length;
    return `<th>${escapeHTML(c.label)} <span class="badge neutral" style="margin-left:4px;">${colCount}</span></th>`;
  }).join('');

  const rowsHTML = [];
  if (hasUntimed) {
    const cells = columns.map((c) => {
      const list = cellMap.get(`untimed::${c.key}`) || [];
      return `<td class="cal-slot-cell">${list.map(renderCard).join('')}</td>`;
    }).join('');
    rowsHTML.push(`<tr><td class="cal-time-col"><strong>Saatsiz</strong></td>${cells}</tr>`);
  }

  for (const h of hours) {
    const label = `${String(h).padStart(2, '0')}:00`;
    const cells = columns.map((c) => {
      const list = cellMap.get(`${h}::${c.key}`) || [];
      return `<td class="cal-slot-cell ${list.length ? 'has-events' : ''}">${list.map(renderCard).join('')}</td>`;
    }).join('');
    rowsHTML.push(`<tr><td class="cal-time-col">${label}</td>${cells}</tr>`);
  }

  const gridEl = $('#sessions-calendar-grid');
  if (gridEl) {
    gridEl.innerHTML = `
      <table class="cal-matrix-table">
        <thead>
          <tr>
            <th class="cal-time-col">Saat</th>
            ${headCols}
          </tr>
        </thead>
        <tbody>${rowsHTML.join('')}</tbody>
      </table>`;
  }
}
