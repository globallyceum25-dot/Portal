/* ============================================================
   LYCEUM CONNECT — Dashboards & Reports
   Live backend analytics for HOD / admin roles. Anyone else (or
   no backend) sees empty charts — never invented figures.
   ============================================================ */
(function () {
  'use strict';
  var C = window.LCCharts || {};
  var $ = function (id) { return document.getElementById(id); };
  function esc(s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); }
  var ADMIN_ROLES = ['hod_manager', 'company_admin', 'group_super_admin'];

  /* ---------------- empty model (no data) ---------------- */
  var EMPTY = {
    scope: '', open_requests: 0, total_requests: 0, resolved_total: 0, sla_compliance: 0, sla_breaches: 0,
    avg_csat: 0, csat_responses: 0, avg_resolve_days: 0, avg_review_hours: 0, task_completion: 0,
    request_volume: [], requests_by_category: [], requests_by_status: [], tasks_by_status: [],
    csat_by_category: [], top_documents: [], announcement_reach: []
  };

  var state = { range: 14, mode: 'empty', data: EMPTY };

  /* Fill any field the live payload omits with an empty value. */
  function normalize(live) {
    var m = {};
    Object.keys(EMPTY).forEach(function (k) { m[k] = EMPTY[k]; });
    Object.keys(live).forEach(function (k) { if (live[k] != null) m[k] = live[k]; });
    return m;
  }

  /* ---------------- boot ---------------- */
  function boot() {
    wireToolbar();
    positionSeg();
    load();
  }

  async function load(animate) {
    var scope = $('scopePill');
    var claims = window.LC && LC.claims && LC.claims();
    var role = claims && claims.role;
    var live = null;
    if (window.LC && LC.token && LC.token() && await safeHealth() && ADMIN_ROLES.indexOf(role) > -1) {
      try { live = await LC.get('/api/reports/overview'); } catch (e) { live = null; }
    }
    if (live) {
      state.mode = 'live'; state.data = normalize(live);
      scope.className = 'rp-scope';
      scope.innerHTML = '<span class="dot"></span> ' + (state.data.scope === 'group' ? 'Group-wide · all companies' : 'Scope: ' + esc(state.data.scope));
      note(state.data.total_requests ? '' : 'No activity has been logged yet — charts will fill in as requests, tasks and reads come in.');
    } else {
      state.mode = 'empty'; state.data = EMPTY;
      scope.className = 'rp-scope demo';
      scope.innerHTML = '<span class="dot"></span> No data';
      note('Reports are available to HOD / Admin roles. Sign in with one of those roles (backend running) to load live, group-wide analytics.');
    }
    render();
    loadInsights();
  }
  async function safeHealth() { try { return await LC.health(); } catch (e) { return false; } }
  function note(html) { var n = $('modeNote'); if (!html) { n.style.display = 'none'; return; } n.style.display = 'flex'; n.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/></svg><span>' + html + '</span>'; }

  /* ---------------- render ---------------- */
  function render() {
    renderKPIs(); renderVolume(); renderGauge(); renderCharts(); renderTable();
    // motion
    setTimeout(function () { countAll(); drawGauges(); }, 20);
  }

  function ic(name) {
    var p = {
      inbox: '<path d="M22 12h-6l-2 3h-4l-2-3H2"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/>',
      layers: '<polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/>',
      shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><polyline points="9 12 11 14 15 10"/>',
      star: '<polygon points="12 2 15 9 22 9.3 17 14 18.5 21 12 17 5.5 21 7 14 2 9.3 9 9"/>',
      clock: '<circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/>',
      check: '<path d="M9 11l3 3L22 4"/><path d="M21 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11"/>'
    };
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + (p[name] || p.layers) + '</svg>';
  }
  function num(v, o) { o = o || {}; return '<span class="num" data-to="' + v + '" data-dec="' + (o.dec || 0) + '" data-suf="' + (o.suf || '') + '">0' + (o.suf || '') + '</span>'; }

  function renderKPIs() {
    var r = state.data;
    // Sparkline from the real daily request volume (only meaningful with data).
    var vol = (r.request_volume || []).slice(-14).map(function (d) { return d.value; });
    var hasVol = vol.some(function (v) { return v > 0; });
    var cards = [
      { lab: 'Open requests', val: r.open_requests, ic: 'inbox', c: '#4F6EF7', foot: r.total_requests + ' total logged', spark: hasVol ? vol : null },
      { lab: 'Total requests', val: r.total_requests, ic: 'layers', c: '#7C3AED', foot: (r.resolved_total || 0) + ' resolved' },
      { lab: 'SLA compliance', val: r.sla_compliance, dec: r.sla_compliance % 1 ? 1 : 0, suf: '%', ic: 'shield', c: '#22C55E', foot: r.sla_breaches + ' breach(es)' },
      { lab: 'Avg CSAT', val: r.avg_csat, dec: 1, ic: 'star', c: '#EAB308', foot: r.csat_responses + ' responses' },
      { lab: 'Avg resolve', val: r.avg_resolve_days, dec: 1, suf: 'd', ic: 'clock', c: '#38BDF8', foot: 'LGH IT review ' + (r.avg_review_hours || 0).toFixed(1) + 'h' },
      { lab: 'Task completion', val: r.task_completion, dec: r.task_completion % 1 ? 1 : 0, suf: '%', ic: 'check', c: '#EC4899', foot: 'meeting-task pipeline' }
    ];
    $('kpiRow').innerHTML = cards.map(function (c, i) {
      return '<div class="rp-card rp-kpi" style="--i:' + i + '">' +
        '<div class="rp-kpi-top"><span class="rp-kpi-ic" style="background:' + c.c + '22;color:' + c.c + '">' + ic(c.ic) + '</span></div>' +
        '<div class="rp-kpi-val">' + num(c.val || 0, { dec: c.dec, suf: c.suf }) + '</div>' +
        '<div class="rp-kpi-lab">' + esc(c.lab) + '</div>' +
        (c.spark ? '<div class="rp-kpi-spark">' + C.sparkline(c.spark, { color: c.c, h: 36 }) + '</div>' : '') +
        '<div class="rp-kpi-foot">' + esc(c.foot) + '</div></div>';
    }).join('');
  }

  function renderVolume() {
    var vol = state.data.request_volume || [];
    var slice = vol.slice(Math.max(0, vol.length - state.range));
    var w = Math.max(320, ($('chartVolume').clientWidth || 640));
    $('chartVolume').innerHTML = C.line(slice, { w: w, h: Math.max(180, Math.min(240, Math.round(w * 0.30))), empty: 'No requests in range.' });
    $('volSub').textContent = 'Last ' + state.range + ' days · ' + slice.reduce(function (a, d) { return a + d.value; }, 0) + ' requests';
    var half = Math.floor(slice.length / 2) || 1;
    var a = slice.slice(0, half).reduce(function (s, d) { return s + d.value; }, 0);
    var b = slice.slice(half).reduce(function (s, d) { return s + d.value; }, 0);
    var pct = a ? Math.round((b - a) / a * 100) : 0;
    var badge = $('volDelta');
    if (!a && !b) { badge.style.display = 'none'; return; }
    badge.style.display = ''; badge.className = 'rp-badge ' + (pct >= 0 ? 'up' : 'down');
    badge.textContent = (pct >= 0 ? '▲ ' : '▼ ') + Math.abs(pct) + '%';
  }

  function renderGauge() {
    var r = state.data;
    $('slaGauge').innerHTML =
      C.gauge(r.sla_compliance, { size: 168, stroke: 15, color: '#22C55E', sub: 'compliant' }) +
      '<div class="rp-gstats">' +
        '<div class="rp-gstat"><b>' + num(Math.max(0, (r.total_requests || 0) - (r.sla_breaches || 0))) + '</b><span>On-time</span></div>' +
        '<div class="rp-gstat"><b>' + num(r.sla_breaches) + '</b><span>Breaches</span></div>' +
        '<div class="rp-gstat"><b>' + num(r.avg_review_hours || 0, { dec: 1, suf: 'h' }) + '</b><span>LGH IT review</span></div>' +
        '<div class="rp-gstat"><b>' + num(r.avg_resolve_days || 0, { dec: 1, suf: 'd' }) + '</b><span>Avg resolve</span></div>' +
      '</div>';
  }

  function renderCharts() {
    var r = state.data;
    $('chartCategory').innerHTML = C.bars(r.requests_by_category, { colorByIndex: true, empty: 'No requests yet.' });
    $('chartStatus').innerHTML = C.donut(r.requests_by_status, { centerLabel: 'requests', colorFn: C.statusColor, empty: 'No requests yet.' });
    $('chartTasks').innerHTML = C.donut(r.tasks_by_status, { centerLabel: 'tasks', colorFn: C.statusColor, empty: 'No tasks yet.' });
    $('taskPct').textContent = (r.task_completion || 0) + '% complete';
    var csat = (r.csat_by_category || []).map(function (c) { return { label: c.label, value: c.value }; });
    $('chartCsat').innerHTML = C.bars(csat, { color: '#EAB308', fmt: function (v) { return (v / 100).toFixed(1); }, empty: 'No CSAT yet.' });
    $('chartDocs').innerHTML = C.bars(r.top_documents, { color: '#0D9488', empty: 'No document reads yet.' });
    $('chartAnns').innerHTML = C.bars(r.announcement_reach, { color: '#A78BFA', empty: 'No announcement reads yet.' });
  }

  // Per-category breakdown built from the live overview (requests + CSAT).
  function categoryRows() {
    var r = state.data, csat = {};
    (r.csat_by_category || []).forEach(function (c) { csat[c.label] = c.value / 100; });
    return (r.requests_by_category || []).map(function (c) {
      return { label: c.label, requests: c.value, csat: csat[c.label] };
    });
  }
  function renderTable() {
    var COLORS = ['#4F6EF7', '#22C55E', '#EAB308', '#38BDF8', '#A78BFA', '#EC4899'];
    var list = categoryRows();
    var rows = list.map(function (d, i) {
      var code = d.label.split(/\s+/).map(function (w) { return w.charAt(0); }).join('').slice(0, 2).toUpperCase();
      return '<tr>' +
        '<td><div class="rp-dept"><span class="d-ic" style="background:' + COLORS[i % COLORS.length] + '">' + esc(code) + '</span>' + esc(d.label) + '</div></td>' +
        '<td class="r">' + d.requests + '</td>' +
        '<td class="r">' + (d.csat != null ? d.csat.toFixed(1) + ' / 5' : '—') + '</td>' +
        '</tr>';
    }).join('');
    if (!rows) rows = '<tr><td colspan="3" style="text-align:center;color:var(--text-tertiary);padding:22px">No requests yet.</td></tr>';
    $('deptTable').innerHTML =
      '<thead><tr><th>Service category</th><th class="r">Requests</th><th class="r">CSAT</th></tr></thead><tbody>' + rows + '</tbody>';
  }

  /* ---------------- insights + ask ---------------- */
  async function loadInsights() {
    var listEl = $('insightList');
    listEl.innerHTML = '<div class="rp-iitem"><span class="sk" style="width:100%;height:44px"></span></div><div class="rp-iitem"><span class="sk" style="width:100%;height:44px"></span></div>';
    var insights = [], engine = 'grounded';
    if (state.mode === 'live') {
      try { var d = await LC.get('/api/reports/insights'); if (d && d.insights) { insights = d.insights; engine = d.engine === 'nim' ? 'GLM · grounded' : 'grounded'; } } catch (e) {}
    }
    $('engineBadge').textContent = engine;
    if (!insights.length) {
      listEl.innerHTML = '<div class="rp-iitem"><span class="rp-sev sev-info"></span><div><div class="rp-iitem-t">No insights yet</div>' +
        '<div class="rp-iitem-d">' + (state.mode === 'live' ? 'Insights appear once there is request and task activity to analyse.' : 'Insights are generated from live data for HOD / Admin roles.') + '</div></div></div>';
    } else listEl.innerHTML = insights.map(function (i) {
      return '<div class="rp-iitem"><span class="rp-sev sev-' + (i.severity || 'info') + '"></span>' +
        '<div><div class="rp-iitem-t">' + esc(i.title) + '</div><div class="rp-iitem-d">' + esc(i.detail) + '</div></div></div>';
    }).join('');
    $('askChips').innerHTML = ['What is our busiest service category?', 'How is SLA compliance?', 'How many requests went to ZTE?', 'How complete are meeting tasks?']
      .map(function (q) { return '<span class="rp-chip">' + esc(q) + '</span>'; }).join('');
    Array.prototype.forEach.call($('askChips').children, function (ch) { ch.addEventListener('click', function () { ask(ch.textContent); }); });
  }

  async function ask(preset) {
    var input = $('askInput'), q = (preset || input.value || '').trim(); if (!q) return;
    input.value = q;
    var btn = $('askBtn'); btn.disabled = true; btn.textContent = '…';
    var box = $('askAnswer'); box.style.display = 'block'; box.textContent = 'Thinking…';
    var answer;
    if (state.mode === 'live') {
      try { var d = await LC.post('/api/reports/ask', { question: q }); answer = d.answer; } catch (e) { answer = 'Sorry, I could not answer that.'; }
    } else {
      answer = 'Ask the data is available to HOD / Admin roles signed in with the backend running.';
    }
    box.textContent = answer;
    btn.disabled = false; btn.textContent = 'Ask';
  }
  /* ---------------- motion ---------------- */
  function countAll() {
    Array.prototype.forEach.call(document.querySelectorAll('.num[data-to]'), function (el) {
      if (el.dataset.done) return; el.dataset.done = '1'; countUp(el);
    });
  }
  function countUp(el) {
    var to = parseFloat(el.dataset.to) || 0, dec = parseInt(el.dataset.dec || '0', 10), suf = el.dataset.suf || '';
    var start = (typeof performance !== 'undefined' ? performance.now() : Date.now()), dur = 850;
    function now() { return (typeof performance !== 'undefined' ? performance.now() : Date.now()); }
    function fmt(v) { return v.toFixed(dec) + suf; }
    var iv = setInterval(function () {
      var p = Math.min(1, (now() - start) / dur);
      el.textContent = fmt(to * (1 - Math.pow(1 - p, 3)));
      if (p >= 1) { clearInterval(iv); el.textContent = fmt(to); }
    }, 30);
  }
  function drawGauges() {
    Array.prototype.forEach.call(document.querySelectorAll('.lc-gauge-fill'), function (el) {
      if (el.dataset.drawn) return; el.dataset.drawn = '1';
      var final = el.getAttribute('stroke-dashoffset'), full = el.getAttribute('stroke-dasharray');
      el.setAttribute('stroke-dashoffset', full); void el.getBoundingClientRect();
      setTimeout(function () { el.setAttribute('stroke-dashoffset', final); }, 60);
    });
  }

  /* ---------------- toolbar ---------------- */
  function positionSeg() {
    var seg = $('rangeSeg'), active = seg.querySelector('button.active'), ind = $('segInd');
    if (!active) return;
    ind.style.left = active.offsetLeft + 'px';
    ind.style.width = active.offsetWidth + 'px';
    ind.style.height = active.offsetHeight + 'px';
  }
  function wireToolbar() {
    var seg = $('rangeSeg');
    Array.prototype.forEach.call(seg.querySelectorAll('button'), function (b) {
      b.addEventListener('click', function () {
        seg.querySelectorAll('button').forEach(function (x) { x.classList.remove('active'); });
        b.classList.add('active'); positionSeg();
        state.range = parseInt(b.getAttribute('data-range'), 10);
        renderVolume(); setTimeout(countAll, 20);
      });
    });
    window.addEventListener('resize', function () { positionSeg(); renderVolume(); });
    $('askBtn').addEventListener('click', function () { ask(); });
    $('askInput').addEventListener('keydown', function (e) { if (e.key === 'Enter') ask(); });
    $('refreshBtn').addEventListener('click', function () {
      var b = $('refreshBtn'); b.classList.add('spin');
      Promise.resolve(load()).then(function () {}, function () {}).then(function () { setTimeout(function () { b.classList.remove('spin'); }, 600); });
      if (window.showToast) showToast('Refreshed', 'Report data reloaded.', 'success');
    });
    $('csvBtn').addEventListener('click', exportCSV);
    $('csvBtn2').addEventListener('click', exportCSV);
    $('printBtn').addEventListener('click', function () { window.print(); });
  }

  function exportCSV() {
    var r = state.data, lines = [];
    lines.push(['Metric', 'Value']);
    lines.push(['Open requests', r.open_requests]);
    lines.push(['Total requests', r.total_requests]);
    lines.push(['SLA compliance %', r.sla_compliance]);
    lines.push(['SLA breaches', r.sla_breaches]);
    lines.push(['Avg CSAT', r.avg_csat]);
    lines.push(['Avg resolve (days)', r.avg_resolve_days]);
    lines.push(['Task completion %', r.task_completion]);
    lines.push([]);
    lines.push(['Service category', 'Requests', 'CSAT']);
    categoryRows().forEach(function (d) { lines.push([d.label, d.requests, d.csat != null ? d.csat.toFixed(1) : '']); });
    var csv = lines.map(function (row) { return row.map(function (c) { return '"' + String(c == null ? '' : c).replace(/"/g, '""') + '"'; }).join(','); }).join('\n');
    var blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    var url = URL.createObjectURL(blob), a = document.createElement('a');
    a.href = url; a.download = 'lyceum-report-' + new Date().toISOString().slice(0, 10) + '.csv';
    document.body.appendChild(a); a.click(); document.body.removeChild(a); URL.revokeObjectURL(url);
    if (window.showToast) showToast('Export ready', 'Report downloaded as CSV.', 'success');
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
