// MinimalDerma — Session Execution, Scheduling, Conflict Checks, Calendar, Installments & Archive Events.
function initSessionsAndArchiveEvents() {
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
          device_name: String($('#use-session-device')?.value || '').trim(),
          energy_joule: String($('#use-session-joule')?.value || '').trim(),
          pulse_ms: String($('#use-session-pulse')?.value || '').trim(),
          spot_mm: String($('#use-session-spot')?.value || '').trim(),
          skin_reaction: String($('#use-session-reaction')?.value || '').trim(),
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
      await api(`/api/v1/packages/${pkgId}/next-session`, {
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
          device_name: String($('#edit-sess-device')?.value || '').trim(),
          energy_joule: String($('#edit-sess-joule')?.value || '').trim(),
          pulse_ms: String($('#edit-sess-pulse')?.value || '').trim(),
          spot_mm: String($('#edit-sess-spot')?.value || '').trim(),
          skin_reaction: String($('#edit-sess-reaction')?.value || '').trim(),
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

}
