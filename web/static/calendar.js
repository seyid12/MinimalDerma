// Visual Daily (Resource Columns) & Weekly (7-Day) Calendar Module
(function () {
  const START_HOUR = 8;
  const END_HOUR = 21;
  const PX_PER_MIN = 1.2; // 72px per hour

  const calState = {
    view: 'day', // 'day' | 'week'
    date: new Date().toISOString().slice(0, 10),
    roleFilter: '',
  };

  function parseYMD(str) {
    const [y, m, d] = str.split('-').map(Number);
    return new Date(y, m - 1, d);
  }

  function formatYMD(d) {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }

  function addDays(str, delta) {
    const d = parseYMD(str);
    d.setDate(d.getDate() + delta);
    return formatYMD(d);
  }

  function startOfWeekMonday(str) {
    const d = parseYMD(str);
    const wd = d.getDay(); // 0=Sun..6=Sat
    const diff = wd === 0 ? -6 : 1 - wd;
    d.setDate(d.getDate() + diff);
    return d;
  }

  function localYMDFromISO(iso) {
    return formatYMD(new Date(iso));
  }

  function minutesFromMidnight(iso) {
    const d = new Date(iso);
    return d.getHours() * 60 + d.getMinutes();
  }

  function renderDailyGrid(container, appointments, resources, custMap, svcMap) {
    const filteredRes = calState.roleFilter
      ? resources.filter((r) => r.role === calState.roleFilter)
      : resources;

    if (!filteredRes.length) {
      container.innerHTML = '<div class="muted small" style="padding:16px;">Bu filtrede görüntülenecek uzman, cihaz veya oda yok.</div>';
      return;
    }

    const dayApts = appointments.filter(
      (a) => localYMDFromISO(a.start_at) === calState.date && a.status !== 'cancelled'
    );

    const totalMins = (END_HOUR - START_HOUR) * 60;
    const gridHeight = Math.round(totalMins * PX_PER_MIN);

    // Time axis column
    let timeLabels = '';
    for (let h = START_HOUR; h < END_HOUR; h++) {
      const top = Math.round((h - START_HOUR) * 60 * PX_PER_MIN);
      timeLabels += `<div class="cal-time-label" style="top:${top}px;">${String(h).padStart(2, '0')}:00</div>`;
    }

    // Resource columns
    const roleLabel = { specialist: 'Uzman', device: 'Cihaz', room: 'Oda' };
    const colsHTML = filteredRes.map((res) => {
      // Half-hour clickable background cells
      let slotsBg = '';
      for (let m = 0; m < totalMins; m += 30) {
        const hh = String(START_HOUR + Math.floor(m / 60)).padStart(2, '0');
        const mm = String(m % 60).padStart(2, '0');
        const top = Math.round(m * PX_PER_MIN);
        const h = Math.round(30 * PX_PER_MIN);
        slotsBg += `<div class="cal-slot-bg" style="top:${top}px;height:${h}px;" title="${window.escapeHTML(res.name)} • ${hh}:${mm}" data-action="cal-quick-book" data-res-id="${window.escapeHTML(res.id)}" data-res-role="${window.escapeHTML(res.role)}" data-date="${window.escapeHTML(calState.date)}"></div>`;
      }

      // Appointment blocks assigned to this resource (supports triple-resource appointments)
      const resApts = dayApts.filter((a) => {
        const ids = (a.resource_ids && a.resource_ids.length) ? a.resource_ids : [a.resource_id];
        return ids.includes(res.id);
      });

      const blocksHTML = resApts.map((a) => {
        const startM = minutesFromMidnight(a.start_at);
        const endM = minutesFromMidnight(a.end_at);
        const blockedM = minutesFromMidnight(a.blocked_until || a.end_at);
        const top = Math.max(0, Math.round((startM - START_HOUR * 60) * PX_PER_MIN));
        const bodyH = Math.max(24, Math.round((endM - startM) * PX_PER_MIN));
        const bufH = Math.max(0, Math.round((blockedM - endM) * PX_PER_MIN));
        const timeStr = `${new Date(a.start_at).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })}–${new Date(a.end_at).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' })}`;
        const custName = custMap[a.customer_id] || 'Müşteri';
        const svcName = svcMap[a.service_id] || 'Hizmet';

        return `
          <div class="cal-event status-${window.escapeHTML(a.status)}" style="top:${top}px;height:${bodyH}px;" data-action="cal-open-event" data-id="${window.escapeHTML(a.id)}">
            <div class="cal-event-time">${timeStr}${a.is_control_session ? ' • Kontrol' : ''}</div>
            <div class="cal-event-title">${window.escapeHTML(custName)}</div>
            <div class="cal-event-sub">${window.escapeHTML(svcName)}</div>
          </div>
          ${bufH > 0 ? `<div class="cal-buffer" style="top:${top + bodyH}px;height:${bufH}px;" title="Tampon / Hazırlık süresi"></div>` : ''}
        `;
      }).join('');

      return `
        <div class="cal-col">
          <div class="cal-col-header">
            <strong>${window.escapeHTML(res.name)}</strong>
            <span class="badge confirmed">${window.escapeHTML(roleLabel[res.role] || res.role)}</span>
          </div>
          <div class="cal-col-body" style="height:${gridHeight}px;">
            ${slotsBg}
            ${blocksHTML}
          </div>
        </div>`;
    }).join('');

    container.innerHTML = `
      <div class="cal-grid-wrap">
        <div class="cal-time-col">
          <div class="cal-col-header"><strong>Saat</strong></div>
          <div class="cal-time-body" style="height:${gridHeight}px;">${timeLabels}</div>
        </div>
        <div class="cal-cols">${colsHTML}</div>
      </div>`;
  }

  function renderWeeklyBoard(container, appointments, custMap, svcMap, resMap) {
    const monday = startOfWeekMonday(calState.date);
    const dayLabels = ['Pzt', 'Sal', 'Çar', 'Per', 'Cum', 'Cmt', 'Paz'];
    const todayStr = formatYMD(new Date());

    const cols = [];
    for (let i = 0; i < 7; i++) {
      const d = new Date(monday);
      d.setDate(monday.getDate() + i);
      const ymd = formatYMD(d);
      const dayApts = appointments
        .filter((a) => localYMDFromISO(a.start_at) === ymd)
        .sort((a, b) => new Date(a.start_at) - new Date(b.start_at));

      const cards = dayApts.length
        ? dayApts.map((a) => {
            const t = new Date(a.start_at).toLocaleTimeString('tr-TR', { hour: '2-digit', minute: '2-digit' });
            const ids = (a.resource_ids && a.resource_ids.length) ? a.resource_ids : [a.resource_id];
            const resNames = ids.map((id) => resMap[id] || '').filter(Boolean).join(' + ');
            return `
              <div class="week-card status-${window.escapeHTML(a.status)}" data-action="cal-open-event" data-id="${window.escapeHTML(a.id)}">
                <div class="week-card-time">${t} • ${window.escapeHTML(svcMap[a.service_id] || 'Hizmet')}</div>
                <div><strong>${window.escapeHTML(custMap[a.customer_id] || 'Müşteri')}</strong></div>
                <div class="muted small">${window.escapeHTML(resNames)}</div>
              </div>`;
          }).join('')
        : '<div class="muted small" style="padding:8px 0;">Randevu yok</div>';

      cols.push(`
        <div class="week-col ${ymd === todayStr ? 'today' : ''}">
          <div class="week-col-header" data-action="cal-jump-day" data-date="${window.escapeHTML(ymd)}">
            <div><strong>${dayLabels[i]}</strong> <span class="muted small">${ymd.slice(5)}</span></div>
            <span class="badge ${dayApts.length ? 'confirmed' : 'pending'}">${dayApts.length}</span>
          </div>
          <div class="week-col-body">${cards}</div>
        </div>`);
    }

    container.innerHTML = `<div class="week-grid">${cols.join('')}</div>`;
  }

  window.renderVisualCalendar = function (state) {
    const container = document.querySelector('#calendar-canvas');
    if (!container) return;

    const dateInput = document.querySelector('#cal-date');
    if (dateInput && dateInput.value) {
      calState.date = dateInput.value;
    } else if (dateInput) {
      dateInput.value = calState.date;
    }

    const custMap = Object.fromEntries((state.customers || []).map((c) => [c.id, c.full_name]));
    const svcMap = Object.fromEntries((state.services || []).map((s) => [s.id, s.name]));
    const resMap = Object.fromEntries((state.resources || []).map((r) => [r.id, r.name]));

    const titleEl = document.querySelector('#cal-range-label');
    if (titleEl) {
      if (calState.view === 'day') {
        titleEl.textContent = parseYMD(calState.date).toLocaleDateString('tr-TR', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
      } else {
        const mon = startOfWeekMonday(calState.date);
        const sun = new Date(mon);
        sun.setDate(mon.getDate() + 6);
        titleEl.textContent = `${mon.toLocaleDateString('tr-TR', { day: 'numeric', month: 'short' })} – ${sun.toLocaleDateString('tr-TR', { day: 'numeric', month: 'short', year: 'numeric' })}`;
      }
    }

    if (calState.view === 'day') {
      renderDailyGrid(container, state.appointments || [], state.resources || [], custMap, svcMap);
    } else {
      renderWeeklyBoard(container, state.appointments || [], custMap, svcMap, resMap);
    }
  };

  window.calendarJumpDay = function (ymd) {
    calState.view = 'day';
    calState.date = ymd;
    document.querySelector('#cal-date').value = ymd;
    document.querySelector('#cal-view-day').className = 'btn xs primary';
    document.querySelector('#cal-view-week').className = 'btn xs ghost';
    if (window.refreshCalendarFromApp) window.refreshCalendarFromApp();
  };

  window.initVisualCalendarControls = function (onRefresh) {
    const dateInput = document.querySelector('#cal-date');
    if (!dateInput) return;
    dateInput.value = calState.date;

    dateInput.addEventListener('change', () => {
      calState.date = dateInput.value;
      onRefresh();
    });
    document.querySelector('#cal-prev').addEventListener('click', () => {
      calState.date = addDays(calState.date, calState.view === 'day' ? -1 : -7);
      dateInput.value = calState.date;
      onRefresh();
    });
    document.querySelector('#cal-today').addEventListener('click', () => {
      calState.date = formatYMD(new Date());
      dateInput.value = calState.date;
      onRefresh();
    });
    document.querySelector('#cal-next').addEventListener('click', () => {
      calState.date = addDays(calState.date, calState.view === 'day' ? 1 : 7);
      dateInput.value = calState.date;
      onRefresh();
    });
    document.querySelector('#cal-view-day').addEventListener('click', () => {
      calState.view = 'day';
      document.querySelector('#cal-view-day').className = 'btn xs primary';
      document.querySelector('#cal-view-week').className = 'btn xs ghost';
      onRefresh();
    });
    document.querySelector('#cal-view-week').addEventListener('click', () => {
      calState.view = 'week';
      document.querySelector('#cal-view-week').className = 'btn xs primary';
      document.querySelector('#cal-view-day').className = 'btn xs ghost';
      onRefresh();
    });
    document.querySelector('#cal-role-filter').addEventListener('change', (e) => {
      calState.roleFilter = e.target.value;
      onRefresh();
    });
  };
})();
