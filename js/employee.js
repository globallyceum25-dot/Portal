/* ============================================================
   LYCEUM CONNECT — Per-employee dashboard (Phase 5+)
   Opened from the directory (employee.html?id=…).

   The person comes from real data only:
     1. Supabase `employees` (LCData.employee(id)) when the visitor
        has a real session — js/data.js is loaded on demand if the
        page didn't include it;
     2. else the Go backend (GET /api/directory/:id) when reachable;
     3. else — or when the id is missing / unknown — an "Employee
        not found" state. No sample person is ever fabricated.
   Photo: the record's own photo_url, else gradient + initials.

   NOTE: the dashboard widgets below the identity hero are still
   SYNTHETIC — derived from a hash of the id (see analytics(),
   empTimeline(), empTasks(), scheduleHTML(), detailsHTML() and
   companyFor()). They are placeholders, not HR data.
   ============================================================ */
(function () {
  'use strict';
  var reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  var qs = new URLSearchParams(location.search);
  var id = (qs.get('id') || '').trim();
  var useApi = false;

  async function init() {
    var emp = null;
    if (id) {
      // 1. Supabase — authoritative whenever there is a session.
      var viaSupabase = false;
      try {
        var lcd = await dataLayer();
        if (lcd && lcd.employee) {
          var r = await lcd.employee(id);
          if (r && r.source === 'supabase') {
            viaSupabase = true;
            emp = r.row ? normalizeEmp(r.row) : null;
          }
        }
      } catch (e) { /* no session / query error → try the backend */ }

      // 2. Go backend, only when Supabase isn't in play.
      if (!viaSupabase) {
        try { useApi = !!(window.LC && LC.token() && await LC.health()); } catch (e) { useApi = false; }
        if (useApi) {
          try {
            var got = await LC.get('/api/directory/' + encodeURIComponent(id));
            emp = got && got.id ? normalizeEmp(got) : null;
          } catch (e) { emp = null; }   // 404 → not found
        }
      }
    }
    if (!emp) { renderNotFound(); return; }
    render(emp);
  }

  // window.LCData lives in js/data.js; employee.html may not include it, so
  // load it on demand (it relies on LCSupabaseReady from js/auth.js).
  function dataLayer() {
    if (window.LCData) return Promise.resolve(window.LCData);
    return new Promise(function (resolve) {
      var s = document.createElement('script');
      s.src = 'js/data.js';
      s.onload = function () { resolve(window.LCData || null); };
      s.onerror = function () { resolve(null); };
      document.head.appendChild(s);
    });
  }

  // Shape an employees row (Supabase or backend) for render(): derive
  // initials from the name, default hue/tags, keep photo_url if any.
  function normalizeEmp(e) {
    var parts = String(e.name || '').trim().split(/\s+/);
    var derived = ((parts[0] || '')[0] || '') + ((parts[parts.length - 1] || '')[0] || '');
    return {
      id: String(e.id), name: e.name || 'Unnamed employee', designation: e.designation || '',
      department: e.department || '', function: e.function || '', category: e.category || '',
      tags: e.tags || [], emp_code: e.emp_code || '', joining_date: e.joining_date || '',
      email: e.email || '', phone: e.phone || '', location: e.location || '',
      reports_to: e.reports_to || '',
      initials: (e.initials || derived || '?').toUpperCase(),
      hue: e.hue != null ? e.hue : 220, online: !!e.online,
      photo_url: e.photo_url || ''
    };
  }

  /* ---------- not found ---------- */
  function renderNotFound() {
    document.getElementById('crumbName').textContent = 'Employee not found';
    document.title = 'Employee not found — Lyceum Connect';
    ['msgBtn', 'editBtn'].forEach(function (bid) {
      var b = document.getElementById(bid); if (b) b.style.display = 'none';
    });
    var grid = document.getElementById('dashGrid');
    grid.innerHTML =
      '<div class="w col-12" style="--i:0;text-align:center;padding:48px 24px">' +
        '<div style="font-size:40px;margin-bottom:12px">👤</div>' +
        '<div style="font-size:18px;font-weight:700;color:var(--text-primary);margin-bottom:6px">Employee not found</div>' +
        '<div style="color:var(--text-secondary);margin-bottom:20px">' +
          (id ? 'There is no employee record with the ID <b>' + esc(id) + '</b>, or you don’t have access to it. Make sure you are signed in.'
              : 'No employee was specified.') +
        '</div>' +
        '<a class="btn btn-primary" href="employee-directory.html">Back to Directory</a>' +
      '</div>';
    document.getElementById('dashLoading').style.display = 'none';
    grid.style.display = 'grid';
  }

  /* ---------- deterministic derived analytics ---------- */
  function analytics(emp) {
    var h = hash(strHash(emp.id));
    var rnd = function (shift, min, max) { return min + ((h >>> shift) % (max - min + 1)); };
    var senior = emp.category === 'Management';

    var week = []; var totalMin = 0; var peak = 0, peakVal = 0;
    for (var d = 0; d < 7; d++) {
      var weekend = (d === 0 || d === 6);
      var m = weekend ? rnd(d * 3, 0, 120) : rnd(d * 3, 180, 330);
      week.push(m); totalMin += m;
      if (m > peakVal) { peakVal = m; peak = d; }
    }
    var ringMin = rnd(2, 150, 320);
    var onboard = senior ? 100 : rnd(5, 18, 92);

    // 7-point trend series for the Performance Analysis tiles — a gentle
    // deterministic upward drift so every employee gets a plausible-looking
    // sparkline instead of flat/random noise.
    function trend(shift, base, span) {
      var out = [], v = base;
      for (var k = 0; k < 7; k++) { v += (rnd(shift + k, -span, span) / 3); out.push(Math.round(v * 10) / 10); }
      return out;
    }
    var qualityScore = rnd(23, 82, 99);
    var turnaroundH = rnd(26, 4, 28) / 10 + 0.8;

    var overall = 3.4 + (rnd(29, 0, 16) / 10);           // 3.4 – 5.0
    var prevRating = Math.max(3, overall - (rnd(31, 1, 6) / 10));
    var reviewCycles = ['H1 2025', 'H2 2025', 'H1 2026'];
    var cycle = reviewCycles[h % reviewCycles.length];

    var weekDeltaPct = rnd(67, -6, 14);                  // -6% .. +14% vs last week
    var slaBase = rnd(71, 91, 97);
    var slaTrend = [];
    (function () {
      var v = slaBase;
      for (var k = 0; k < 12; k++) { v += (rnd(73 + k, -4, 6) / 10); v = Math.min(99.5, Math.max(88, v)); slaTrend.push(Math.round(v * 10) / 10); }
    })();

    return {
      week: week, peak: peak, peakVal: peakVal,
      totalH: (totalMin / 60),
      ring: { min: ringMin, pct: ringMin / 480 },
      onboarding: onboard,
      projects: rnd(8, 3, 24),
      tasksDone: rnd(11, 18, 60), tasksTotal: 0,
      attendance: rnd(14, 88, 99),
      onTime: rnd(17, 80, 98),
      utilization: rnd(20, 62, 95),
      tenure: tenure(emp.joining_date),
      device: ['MacBook Air · M4', 'MacBook Pro · M3', 'Dell XPS 15', 'ThinkPad X1'][h % 4],
      salaryBand: ['B3', 'B4', 'M1', 'M2'][h % 4],
      leave: rnd(9, 4, 18),
      weekDeltaPct: weekDeltaPct,
      sla: { trend: slaTrend, last: slaTrend[slaTrend.length - 1] },
      perf: {
        quality: qualityScore, qualityTrend: trend(33, qualityScore - 4, 3),
        turnaround: turnaroundH, turnaroundTrend: trend(37, turnaroundH + 0.5, 0.6),
        tasksTrend: trend(41, rnd(11, 18, 60) - 6, 4),
        utilTrend: trend(45, rnd(20, 62, 95) - 5, 4)
      },
      appraisal: {
        overall: overall, prev: prevRating, cycle: cycle, last: 'Mar 2025', next: 'Sep 2025',
        competencies: (function () {
          var raw = [
            { label: 'Technical delivery', value: 3.4 + (rnd(51, 0, 16) / 10), max: 5, color: '#4F6EF7' },
            { label: 'Leadership', value: 3.4 + (rnd(55, 0, 16) / 10), max: 5, color: '#22C55E' },
            { label: 'Communication', value: 3.4 + (rnd(59, 0, 16) / 10), max: 5, color: '#EAB308' },
            { label: 'Innovation', value: 3.4 + (rnd(63, 0, 16) / 10), max: 5, color: '#F472B6' }
          ];
          raw.forEach(function (c) { c.note = c.value.toFixed(1); });
          return raw;
        })()
      }
    };
  }

  /* ---------- render ---------- */
  function render(emp) {
    document.getElementById('crumbName').textContent = emp.name;
    document.title = emp.name + ' — Lyceum Connect';
    var a = analytics(emp); a.tasksTotal = a.tasksDone + ((hash(strHash(emp.id)) >>> 4) % 20) + 6;
    emp._co = companyFor(emp);
    var av = avatarStyle(emp);
    var days = ['S', 'M', 'T', 'W', 'T', 'F', 'S'];

    var grid = document.getElementById('dashGrid');
    var i = 0;
    var html = '';

    /* Row 0: identity hero + details — front and centre */
    html += '' +
      '<div class="hero col-4" style="--i:' + (i++) + '">' +
        '<div class="hero-bg" style="' + av + '">' + heroPhoto(emp) + '</div>' +
        '<div class="hero-mark"><span>' + esc(emp.initials) + '</span></div>' +
        (emp.online ? '<div class="hero-chip"><span class="dot"></span> Online</div>' : emp.location ? '<div class="hero-chip" style="background:rgba(255,255,255,.14)">' + esc(emp.location) + '</div>' : '') +
        '<div class="hero-info"><div class="hero-name">' + esc(emp.name) + '</div><div class="hero-role">' + esc(emp.designation) + '</div>' +
          (emp._co ? '<div class="hero-company">' + coTile(emp._co) + '<span class="co-cname">' + esc(tcase(emp._co.name)) + '</span></div>' : '') +
        '</div>' +
      '</div>';
    html += widget('col-8', i++, detailsHTML(emp, a), 'Details', '');

    /* Row 1: stat tiles + KPI bars */
    html += widget('col-8', i++,
      '<div class="stat-tiles">' +
        tile('projects', a.projects, 'Projects', '<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/>') +
        tile('tasks', a.tasksDone, 'Tasks Done', '<polyline points="9 11 12 14 22 4"/><path d="M21 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11"/>') +
        tileText('attend', a.attendance + '%', 'Attendance', '<path d="M22 11.08V12a10 10 0 1 1-5.93-9.14"/><polyline points="22 4 12 14.01 9 11.01"/>') +
      '</div>', 'Overview', '');

    html += widget('col-4', i++,
      '<div class="kpi-row">' +
        kpi('Attendance', a.attendance, 'var(--gray-800)') +
        kpi('On-time', a.onTime, 'var(--primary)') +
        kpi('Utilization', a.utilization, 'var(--primary-light)') +
      '</div>', 'Performance', 'This month');

    /* Row 1b: performance analysis tiles + appraisal */
    html += widget('col-8', i++, perfAnalysisHTML(emp, a), 'Performance Analysis', 'Last 7 weeks');
    html += widget('col-4', i++, appraisalHTML(emp, a), 'Appraisal', a.appraisal.cycle);

    /* Row 1c: weekly progress, today's timeline, SLA health */
    html += widget('col-4', i++, weeklyProgressHTML(emp, a), 'Weekly Progress', '');
    html += widget('col-4', i++, timelineHTML(emp), 'Event / Task Timeline', "Today's schedule");
    html += widget('col-4', i++, slaHTML(emp, a), 'SLA Health', '');

    /* Row 2: work-time bars, ring, onboarding */
    var bars = '';
    for (var d = 0; d < 7; d++) {
      var pct = Math.round((a.week[d] / 360) * 100);
      var isPeak = d === a.peak;
      bars += '<div class="bar-col' + (isPeak ? ' has-tip' : '') + '">' +
        (isPeak ? '<div class="bar-tip">' + (a.peakVal / 60).toFixed(1) + ' hour</div>' : '') +
        '<div class="bar' + (isPeak ? ' peak' : '') + '" data-h="' + Math.max(4, pct) + '"></div>' +
        '<div class="bar-dot"></div><div class="bar-lbl">' + days[d] + '</div></div>';
    }
    html += widget('col-4', i++,
      '<div class="wt-total" data-count="' + a.totalH.toFixed(1) + '">0.0 <small>Total Work Time</small></div>' +
      '<div class="bars">' + bars + '</div>', 'Progress', '');

    var C = 2 * Math.PI * 70;
    html += widget('col-4', i++,
      '<div class="ring-wrap">' +
        '<div class="ring"><svg width="170" height="170">' +
          '<circle cx="85" cy="85" r="70" fill="none" stroke="var(--bg-tertiary)" stroke-width="12"/>' +
          '<circle id="ringArc" cx="85" cy="85" r="70" fill="none" stroke="var(--primary)" stroke-width="12" stroke-linecap="round" stroke-dasharray="' + C + '" stroke-dashoffset="' + C + '" data-off="' + (C * (1 - a.ring.pct)) + '"/>' +
        '</svg>' +
        '<div class="ring-center"><div class="ring-time">' + fmtMin(a.ring.min) + '</div><div class="ring-lbl">Work Time</div></div></div>' +
        '<div class="ring-ctrls"><button class="ring-btn primary" id="ringPlay"><svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><polygon points="6 4 20 12 6 20 6 4"/></svg></button>' +
        '<button class="ring-btn" id="ringPause"><svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/></svg></button>' +
        '<button class="ring-btn"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="9"/><polyline points="12 7 12 12 15 14"/></svg></button></div>' +
      '</div>', 'Progress', '');

    var todo = 100 - a.onboarding, prog = Math.min(a.onboarding, Math.round(a.onboarding * 0.6));
    html += widget('col-4', i++,
      '<div class="ob-head"><span></span><span class="ob-pct" data-count="' + a.onboarding + '" data-suffix="%">0%</span></div>' +
      '<div class="ob-seg">' +
        '<div class="ob-block" data-basis="' + Math.max(a.onboarding, 8) + '" style="background:var(--primary)">' + (a.onboarding > 12 ? 'Done' : '') + '</div>' +
        '<div class="ob-block" data-basis="' + Math.max(prog, 6) + '" style="background:var(--gray-800)"></div>' +
        '<div class="ob-block" data-basis="' + Math.max(todo, 6) + '" style="background:var(--bg-tertiary);color:var(--text-tertiary)"></div>' +
      '</div>' +
      '<div class="ob-legend"><span class="ob-leg"><i style="background:var(--primary)"></i>Completed</span><span class="ob-leg"><i style="background:var(--gray-800)"></i>In progress</span><span class="ob-leg"><i style="background:var(--bg-tertiary)"></i>To do</span></div>',
      'Onboarding', '');

    /* Row 3: schedule, tasks */
    html += widget('col-8', i++, scheduleHTML(emp), 'This Week', '02 – 06 March');
    html += widget('col-4', i++, tasksHTML(emp), 'Tasks', '');

    grid.innerHTML = html;
    document.getElementById('dashLoading').style.display = 'none';
    grid.style.display = 'grid';

    animate(a);
    wireInteractions();
  }

  function widget(cls, i, body, title, sub) {
    return '<div class="w ' + cls + '" style="--i:' + i + '">' +
      (title ? '<div class="w-title">' + esc(title) + (sub ? '<span class="w-sub">' + esc(sub) + '</span>' : '<button class="expand-btn"><svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="7" y1="17" x2="17" y2="7"/><polyline points="7 7 17 7 17 17"/></svg></button>') + '</div>' : '') +
      '<div style="margin-top:' + (title ? '14px' : '0') + '">' + body + '</div></div>';
  }
  function tile(key, val, label, ico) {
    return '<div class="stat-tile"><div class="stat-ic"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + ico + '</svg></div>' +
      '<div><div class="stat-val" data-count="' + val + '">0</div><div class="stat-lbl">' + label + '</div></div></div>';
  }
  function tileText(key, val, label, ico) {
    return '<div class="stat-tile"><div class="stat-ic"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + ico + '</svg></div>' +
      '<div><div class="stat-val">' + val + '</div><div class="stat-lbl">' + label + '</div></div></div>';
  }
  function kpi(name, pct, color) {
    return '<div class="kpi"><div class="kpi-top"><span class="kpi-name">' + name + '</span><span class="kpi-pct">' + pct + '%</span></div>' +
      '<div class="kpi-track"><div class="kpi-fill" data-w="' + pct + '" style="background:' + color + '"></div></div></div>';
  }

  function perfAnalysisHTML(emp, a) {
    var C = window.LCCharts || {};
    var p = a.perf;
    var cells = [
      { lab: 'Tasks completed', val: a.tasksDone, ico: '<polyline points="9 11 12 14 22 4"/><path d="M21 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11"/>', c: '#4F6EF7', spark: p.tasksTrend },
      { lab: 'Avg turnaround', val: p.turnaround, suf: 'h', dec: 1, ico: '<circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/>', c: '#22C55E', spark: p.turnaroundTrend },
      { lab: 'Quality score', val: p.quality, suf: '%', ico: '<path d="M12 2l2.9 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l7.1-1.01L12 2z"/>', c: '#EAB308', spark: p.qualityTrend },
      { lab: 'Utilization', val: a.utilization, suf: '%', ico: '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>', c: '#38BDF8', spark: p.utilTrend }
    ];
    return '<div class="perf-grid">' + cells.map(function (cell) {
      return '<div class="perf-cell">' +
        '<div class="perf-top"><span class="perf-ico" style="background:' + cell.c + '22;color:' + cell.c + '"><svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + cell.ico + '</svg></span></div>' +
        '<div class="perf-val">' + (cell.dec ? cell.val.toFixed(cell.dec) : Math.round(cell.val)) + (cell.suf || '') + '</div>' +
        '<div class="perf-lab">' + esc(cell.lab) + '</div>' +
        '<div class="perf-spark">' + (C.sparkline ? C.sparkline(cell.spark, { color: cell.c, h: 32 }) : '') + '</div></div>';
    }).join('') + '</div>';
  }

  function appraisalHTML(emp, a) {
    var C = window.LCCharts || {};
    var ap = a.appraisal, pct = Math.round(ap.overall / 5 * 100);
    var gauge = C.gauge ? C.gauge(pct, { size: 104, color: '#EAB308', label: ap.overall.toFixed(1), sub: 'of 5.0' }) : '';
    var rows = C.progressRows ? C.progressRows(ap.competencies, {}) : '';
    return '<div class="gauge-row" style="margin-bottom:14px">' + gauge +
      '<div class="mini-stats">' +
        '<div class="mini-stat"><span class="lbl">Cycle</span><b>' + esc(ap.cycle) + '</b></div>' +
        '<div class="mini-stat"><span class="lbl">Last review</span><b>' + esc(ap.last) + '</b></div>' +
        '<div class="mini-stat"><span class="lbl">Next review</span><b style="color:var(--primary)">' + esc(ap.next) + '</b></div>' +
        '<div class="mini-stat"><span class="lbl">Trend</span><b style="color:var(--success-dark)">▲ +' + (ap.overall - ap.prev).toFixed(1) + '</b></div>' +
      '</div></div>' + rows;
  }

  function weeklyProgressHTML(emp, a) {
    var C = window.LCCharts || {};
    var days = ['M', 'T', 'W', 'T', 'F', 'S', 'S'];
    var data = a.week.map(function (mins, d) { var hrs = mins / 60; return { label: days[d], value: hrs, top: hrs ? hrs.toFixed(1) : '', highlight: d === a.peak }; });
    var up = a.weekDeltaPct >= 0;
    var chart = C.vbars ? C.vbars(data, { w: 320, h: 150, accent: '#EAB308' }) : '';
    return '<div style="display:flex;align-items:baseline;gap:10px;margin-bottom:6px">' +
      '<div style="font-size:28px;font-weight:800;letter-spacing:-.02em;color:var(--text-primary)">' + a.totalH.toFixed(1) + 'h</div>' +
      '<div style="font-size:12px;font-weight:700;color:' + (up ? 'var(--success-dark)' : 'var(--error)') + '">' + (up ? '▲' : '▼') + ' ' + Math.abs(a.weekDeltaPct) + '% vs last week</div></div>' +
      '<div style="font-size:12px;color:var(--text-tertiary);margin-bottom:8px">Hours logged this week</div>' +
      '<div class="chart-slot">' + chart + '</div>';
  }

  // Deterministic per-employee "today" schedule — stable per person.
  function empTimeline(emp) {
    var pool = [
      ['Daily standup', 'Team sync · 15 min'], ['1:1 with manager', 'Career check-in'],
      ['Client review call', 'Quarterly progress'], ['Design walkthrough', 'New feature spec'],
      ['Budget planning', 'Next quarter allocation'], ['Training session', 'Compliance refresher'],
      ['Sprint planning', 'Backlog grooming'], ['Town hall', 'Company-wide update']
    ];
    var times = ['09:00', '10:30', '11:30', '13:00', '14:30', '16:00'];
    var base = hash(strHash(emp.id + 'timeline'));
    var out = [];
    for (var k = 0; k < 5; k++) {
      var v = hash(base + k * 0x9E3779B1);
      var item = pool[(v + k) % pool.length];
      out.push({ time: times[k], title: item[0], desc: item[1], done: (v % 100) < 45 });
    }
    return out;
  }

  function timelineHTML(emp) {
    var events = empTimeline(emp);
    return '<div class="tl">' + events.map(function (e) {
      return '<div class="tl-item' + (e.done ? ' done' : '') + '"><div class="tl-time">' + esc(e.time) + '</div>' +
        '<div class="tl-title">' + esc(e.title) + '</div><div class="tl-desc">' + esc(e.desc) + '</div></div>';
    }).join('') + '</div>';
  }

  function slaHTML(emp, a) {
    var C = window.LCCharts || {};
    var s = a.sla.trend.map(function (v, i) { return { date: '2025-' + String(i + 1).padStart(2, '0'), value: v }; });
    var chart = C.line ? C.line(s, { w: 320, h: 150 }) : '';
    return '<div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:4px">' +
      '<div style="font-size:24px;font-weight:800;color:var(--text-primary)">' + a.sla.last.toFixed(1) + '%</div>' +
      '<span class="kpi-delta up">Excellent ↗</span></div>' +
      '<div style="font-size:12px;color:var(--text-tertiary);margin-bottom:8px">Service-level compliance — 12 weeks</div>' +
      '<div class="chart-slot">' + chart + '</div>';
  }

  function scheduleHTML(emp) {
    var head = '<div class="sched-dayhead"></div>';
    var dows = [['Mon', '02'], ['Tue', '03'], ['Wed', '04'], ['Thu', '05'], ['Fri', '06']];
    dows.forEach(function (d) { head += '<div class="sched-dayhead"><div class="sched-dow">' + d[0] + '</div><div class="sched-date">' + d[1] + '</div></div>'; });
    var hours = ['09:00', '10:00', '11:00', '12:00', '13:00'];
    var rows = '';
    hours.forEach(function (hr, r) {
      rows += '<div class="sched-hour">' + hr + '</div>';
      for (var c = 0; c < 5; c++) {
        var ev = '';
        if (r === 1 && c === 0) ev = '<div class="ev soft" style="top:4px;height:66px"><div class="ev-title">Weekly Team Sync</div><div class="ev-sub">Discuss ongoing projects</div></div>';
        if (r === 3 && c === 1) ev = '<div class="ev dark" style="top:4px;height:60px"><div class="ev-title">Onboarding Session</div><div class="ev-sub">Intro for new hires · 10:44</div></div>';
        if (r === 1 && c === 4) ev = '<div class="ev blue" style="top:4px;height:150px"><div class="ev-title">Webinar</div><div class="ev-sub">Zoom · Mon–Thu</div></div>';
        rows += '<div class="sched-cell">' + ev + '</div>';
      }
    });
    return '<div class="sched-scroll"><div class="sched">' + head + rows + '</div></div>';
  }

  function detailsHTML(emp, a) {
    var co = emp._co || companyFor(emp);
    var items = [];
    if (co) {
      items.push(['Company',
        '<div class="co-detail">' + coTile(co, 'cd') + '<div><div class="co-name2">' + esc(tcase(co.name)) + '</div><div class="co-sector2">' + esc(co.sector) + '</div></div></div>' +
        '<div class="kv"><span>Sector</span><b>' + esc(co.sector) + '</b></div>' +
        (co.holding ? '<div class="kv"><span>Holding company</span><b>' + esc(tcase(co.holding)) + '</b></div>' : '') +
        '<div class="kv"><span>Employee code</span><b>' + esc(emp.emp_code || '—') + '</b></div>' +
        (co.website ? '<div class="kv"><span>Website</span><b><a href="' + esc(co.website) + '" target="_blank" rel="noopener" style="color:var(--primary);text-decoration:none">Visit ↗</a></b></div>' : '')
      ]);
    }
    items.push(
      ['Pension Contribution', '<div class="kv"><span>Employer</span><b>6.0%</b></div><div class="kv"><span>Employee</span><b>4.0%</b></div><div class="kv"><span>Vested</span><b>' + Math.min(100, a.tenure.years * 20) + '%</b></div>'],
      ['Devices', '<div class="device-row"><div class="device-ic">💻</div><div><div style="font-weight:600;font-size:13px;color:var(--text-primary)">' + esc(a.device) + '</div><div style="font-size:11px;color:var(--text-tertiary)">Assigned · ' + esc(emp.emp_code) + '</div></div></div>'],
      ['Compensation Summary', '<div class="kv"><span>Band</span><b>' + a.salaryBand + '</b></div><div class="kv"><span>Review cycle</span><b>Annual</b></div><div class="kv"><span>Last revised</span><b>Jan 2026</b></div>'],
      ['Employee Benefits', '<div class="kv"><span>Health cover</span><b>Family</b></div><div class="kv"><span>Annual leave</span><b>' + a.leave + ' days</b></div><div class="kv"><span>Learning budget</span><b>Active</b></div>']
    );
    return items.map(function (it, idx) {
      return '<div class="acc-item' + (idx === 0 ? ' open' : '') + '">' +
        '<div class="acc-head" data-acc>' + esc(it[0]) + '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="6 9 12 15 18 9"/></svg></div>' +
        '<div class="acc-body"><div class="acc-inner">' + it[1] + '</div></div></div>';
    }).join('');
  }

  // Deterministic per-employee task list — stable per person, like the rest of
  // the derived analytics.
  function empTasks(emp) {
    var pool = [
      'Finalize quarterly report', 'Review onboarding checklist', 'Update project roadmap',
      'Prepare sprint demo', 'Approve pending leave requests', 'Sync with design team',
      'Draft policy revision', 'Resolve support tickets', 'Plan team retrospective',
      'Audit access permissions', 'Submit expense report', 'Refine hiring pipeline'
    ];
    var ago = ['just now', '2h ago', '5h ago', 'Yesterday', '2d ago', '3d ago'];
    var base = hash(strHash(emp.id + 'tasks'));
    var out = [];
    for (var k = 0; k < 6; k++) {
      var v = hash(base + k * 0x9E3779B1);
      var s = v % 100;
      var status = s < 34 ? 'done' : s < 72 ? 'in_progress' : 'todo';
      out.push({
        id: 't' + k,
        title: pool[(v + k) % pool.length],
        status: status,
        updated: ago[(v >>> 7) % ago.length],
        priority: ['High', 'Normal', 'Low'][(v >>> 9) % 3]
      });
    }
    return out;
  }

  function taskPill(status) {
    if (status === 'done') return '<span class="task-pill done">Done</span>';
    if (status === 'in_progress') return '<span class="task-pill prog">In progress</span>';
    return '<span class="task-pill todo">To do</span>';
  }

  function tasksHTML(emp) {
    var ts = empTasks(emp);
    var done = ts.filter(function (t) { return t.status === 'done'; }).length;
    var pct = Math.round(done / ts.length * 100);
    var head = '<div class="task-sum">' +
      '<div class="task-sum-top"><span class="task-sum-k">' + done + ' of ' + ts.length + ' done</span>' +
      '<span class="task-sum-pct">' + pct + '%</span></div>' +
      '<div class="task-bar"><div class="task-bar-fill" data-w="' + pct + '"></div></div></div>';
    var list = '<div class="task-list">' + ts.map(function (t, j) {
      return '<div class="task-item' + (t.status === 'done' ? ' is-done' : '') + '" data-tid="' + t.id + '" style="--j:' + j + '">' +
        '<button class="task-check" data-check aria-label="Toggle task"><svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg></button>' +
        '<div class="task-main"><div class="task-title">' + esc(t.title) + '</div>' +
        '<div class="task-meta">' + taskPill(t.status) + '<span class="task-upd">Updated ' + t.updated + '</span></div></div>' +
        '</div>';
    }).join('') + '</div>';
    return head + list;
  }

  function updateTaskSummary() {
    var items = document.querySelectorAll('.task-item');
    var done = document.querySelectorAll('.task-item.is-done').length;
    var pct = items.length ? Math.round(done / items.length * 100) : 0;
    var fill = document.querySelector('.task-bar-fill'); if (fill) fill.style.width = pct + '%';
    var pctEl = document.querySelector('.task-sum-pct'); if (pctEl) pctEl.textContent = pct + '%';
    var kEl = document.querySelector('.task-sum-k'); if (kEl) kEl.textContent = done + ' of ' + items.length + ' done';
  }

  /* ---------- animation ---------- */
  function animate(a) {
    // bars
    setTimeout(function () {
      document.querySelectorAll('.bar').forEach(function (b) { b.style.height = b.getAttribute('data-h') + '%'; });
      document.querySelectorAll('.kpi-fill').forEach(function (f) { f.style.width = f.getAttribute('data-w') + '%'; });
      document.querySelectorAll('.ob-block').forEach(function (o) { o.style.flexBasis = o.getAttribute('data-basis') + '%'; });
      document.querySelectorAll('.task-bar-fill').forEach(function (f) { f.style.width = f.getAttribute('data-w') + '%'; });
      var arc = document.getElementById('ringArc');
      if (arc) arc.style.transition = 'stroke-dashoffset 1.2s cubic-bezier(.22,1,.36,1)', arc.style.strokeDashoffset = arc.getAttribute('data-off');
      // Appraisal gauge (LCCharts.gauge draws its final offset immediately —
      // reset to empty first so the CSS transition can draw it in).
      document.querySelectorAll('.lc-gauge-fill').forEach(function (el) {
        var final = el.getAttribute('stroke-dashoffset');
        var full = el.getAttribute('stroke-dasharray');
        el.setAttribute('stroke-dashoffset', full);
        void el.getBoundingClientRect();
        setTimeout(function () { el.setAttribute('stroke-dashoffset', final); }, 60);
      });
    }, reduce ? 0 : 80);
    // count-ups
    document.querySelectorAll('[data-count]').forEach(function (el) {
      countUp(el, parseFloat(el.getAttribute('data-count')), el.getAttribute('data-suffix') || '', String(el.getAttribute('data-count')).indexOf('.') >= 0);
    });
  }

  function wireInteractions() {
    document.querySelectorAll('[data-acc]').forEach(function (h) {
      h.addEventListener('click', function () { this.parentElement.classList.toggle('open'); });
    });
    var play = document.getElementById('ringPlay'), pause = document.getElementById('ringPause');
    if (play) play.addEventListener('click', function () { play.classList.add('primary'); pause.classList.remove('primary'); toast('Timer running', 'success'); });
    if (pause) pause.addEventListener('click', function () { pause.classList.add('primary'); play.classList.remove('primary'); toast('Timer paused', 'info'); });
    var msg = document.getElementById('msgBtn'), edit = document.getElementById('editBtn');
    if (msg) msg.addEventListener('click', function () { toast('Opening chat…', 'success'); });
    if (edit) edit.addEventListener('click', function () { toast('Edit profile — coming soon', 'info'); });

    // Task checkboxes: toggle done, update status pill + completion bar.
    document.querySelectorAll('.task-item [data-check]').forEach(function (btn) {
      btn.addEventListener('click', function (e) {
        e.stopPropagation();
        var item = btn.closest('.task-item');
        var isDone = item.classList.toggle('is-done');
        var pill = item.querySelector('.task-pill');
        if (pill) { pill.className = 'task-pill ' + (isDone ? 'done' : 'todo'); pill.textContent = isDone ? 'Done' : 'To do'; }
        var upd = item.querySelector('.task-upd'); if (upd) upd.textContent = 'Updated just now';
        updateTaskSummary();
        toast(isDone ? 'Task marked done' : 'Task reopened', isDone ? 'success' : 'info');
      });
    });
  }

  /* ---------- company (from the hierarchy data) ---------- */
  var _companies = null;
  function companies() {
    if (_companies) return _companies;
    _companies = [];
    try {
      if (typeof SECTORS_DATA !== 'undefined') {
        SECTORS_DATA.forEach(function (sec) {
          (sec.companies || []).forEach(function (c) {
            if (c && c.name) _companies.push({ name: c.name, logo: c.logo || '', sector: sec.name, holding: sec.holding || '', website: c.website || '' });
          });
        });
      }
    } catch (e) {}
    return _companies;
  }
  function companyFor(emp) {
    var list = companies(); if (!list.length) return null;
    var x = hash(strHash((emp.id || emp.name || '') + 'co'));
    return list[x % list.length];
  }
  function tcase(s) {
    return String(s || '').split(/\s+/).map(function (w) {
      if (/^[A-Z0-9&().\/\-]{1,4}$/.test(w)) return w;               // keep short acronyms as-is
      return w.replace(/^([^A-Za-z]*)([A-Za-z])(.*)$/, function (_, pre, c, rest) { return pre + c.toUpperCase() + rest.toLowerCase(); });
    }).join(' ');
  }
  function coInitials(name) {
    var w = String(name || '').replace(/\(.*?\)/g, '').trim().split(/\s+/).filter(Boolean);
    return (((w[0] || '?')[0] || '') + ((w[1] || '')[0] || '')).toUpperCase();
  }
  function coTile(co, cls) {
    return '<span class="co-tile ' + (cls || '') + '">' +
      '<span class="co-fb">' + esc(coInitials(co.name)) + '</span>' +
      (co.logo ? '<img src="' + esc(co.logo) + '" alt="" onload="this.previousElementSibling.style.display=\'none\'" onerror="this.remove()">' : '') +
      '</span>';
  }

  /* ---------- helpers ---------- */
  function avatarStyle(e) {
    var h = e.hue != null ? e.hue : 220;
    return 'background:linear-gradient(140deg, hsl(' + h + ',66%,55%), hsl(' + ((h + 45) % 360) + ',60%,42%))';
  }
  // Real photos only: the record's own photo_url, else no <img> so the
  // gradient + initials mark shows. A broken URL removes itself.
  function heroPhoto(e) {
    if (!e.photo_url) return '';
    return '<img class="hero-photo" src="' + esc(e.photo_url) + '" alt="" onload="this.closest(\'.hero\').classList.add(\'has-photo\')" onerror="this.remove()">';
  }
  function fmtMin(m) { var h = Math.floor(m / 60), mm = m % 60; return (h < 10 ? '0' : '') + h + ':' + (mm < 10 ? '0' : '') + mm; }
  // joining_date is free text: "DD-Mon-YYYY" (portal format) or anything
  // Date can parse (e.g. "2024-03-15"); blank/unparseable → 0 months.
  function tenure(joining) {
    var mo = { Jan: 0, Feb: 1, Mar: 2, Apr: 3, May: 4, Jun: 5, Jul: 6, Aug: 7, Sep: 8, Oct: 9, Nov: 10, Dec: 11 };
    var s = String(joining || ''), p = s.split('-'), jd;
    if (p.length === 3 && mo[p[1]] != null) jd = new Date(parseInt(p[2], 10), mo[p[1]], parseInt(p[0], 10) || 1);
    else jd = new Date(s);
    var now = new Date(); var months = (now.getFullYear() - jd.getFullYear()) * 12 + (now.getMonth() - jd.getMonth());
    if (!(months > 0)) months = 0;
    return { years: Math.floor(months / 12), months: months % 12, totalMonths: months };
  }
  function countUp(el, target, suffix, isFloat) {
    if (reduce) { el.textContent = (isFloat ? target.toFixed(1) : Math.round(target)) + suffix; return; }
    var t0 = performance.now(), dur = 750;
    function step(now) {
      var k = Math.min(1, (now - t0) / dur), e = 1 - Math.pow(1 - k, 3);
      el.textContent = (isFloat ? (target * e).toFixed(1) : Math.round(target * e)) + suffix;
      if (k < 1) requestAnimationFrame(step);
    }
    requestAnimationFrame(step);
  }
  function toast(msg, kind) {
    var c = document.getElementById('toastContainer'); if (!c) return;
    var t = document.createElement('div');
    t.textContent = msg;
    t.style.cssText = 'background:var(--surface-raised);border:1px solid var(--border);color:var(--text-primary);padding:12px 16px;border-radius:12px;box-shadow:var(--shadow-lg);margin-top:8px;font-size:13px;font-weight:500;animation:wIn .3s ease both';
    c.appendChild(t);
    setTimeout(function () { t.style.opacity = '0'; t.style.transition = 'opacity .3s'; setTimeout(function () { t.remove(); }, 300); }, 2400);
  }
  function esc(s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'); }
  function strHash(s) { var x = 0; for (var i = 0; i < s.length; i++) x = (x * 31 + s.charCodeAt(i)) >>> 0; return x; }
  function hash(x) { x = (x ^ (x >>> 16)) >>> 0; x = Math.imul(x, 2246822519) >>> 0; x = (x ^ (x >>> 13)) >>> 0; x = Math.imul(x, 3266489917) >>> 0; return (x ^ (x >>> 16)) >>> 0; }

  if (document.readyState !== 'loading') init();
  else document.addEventListener('DOMContentLoaded', init);
})();
