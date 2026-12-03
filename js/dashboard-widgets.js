/* ============================================================
   LYCEUM CONNECT — Personalised widget dashboard engine
   Renders a customisable bento of widgets (add / remove /
   drag-reorder, persisted to localStorage). Uses LCCharts for
   the visualisations. Zero dependencies, theme-aware, offline.
   ============================================================ */
(function () {
  'use strict';
  var C = window.LCCharts || {};
  var $ = function (id) { return document.getElementById(id); };
  var esc = function (s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); };

  /* ---------------- Data ----------------
     Everything below comes from the signed-in account: the Go backend
     (js/api.js, lc-token session) or Supabase (js/data.js). null = still
     loading; [] = nothing on record → the widget shows an empty state.
     There is no sample data. */
  var DATA = {
    user: { name: '', first: '', role: '', dept: '', avatar: '', photo: '', company: 'Lyceum Global Holdings', companyLogo: 'assets/logo.png' },
    requests: null,       // [{ ref, title, cat, status, created }]
    tasks: null,          // [{ title, due: 'YYYY-MM-DD' | '', done }]
    announcements: null   // [{ title, body, cat, at }]
  };

  function backendOn() { return !!(window.LC && LC.token && LC.token()); }
  function isoDay(d) { return d.getFullYear() + '-' + ('0' + (d.getMonth() + 1)).slice(-2) + '-' + ('0' + d.getDate()).slice(-2); }
  function dayOf(v) { if (!v) return ''; var d = new Date(v); return isNaN(d) ? String(v).slice(0, 10) : isoDay(d); }
  function prettyStatus(s) { return String(s || '').replace(/_/g, ' ').replace(/\b\w/g, function (c) { return c.toUpperCase(); }); }
  // Request status → one of four buckets used by the donut + badges.
  function reqBucket(s) {
    s = String(s || '').toLowerCase();
    if (/complet|resolv/.test(s)) return 'Resolved';
    if (/reject|closed|cancel/.test(s)) return 'Closed';
    if (/progress|acknowledg/.test(s)) return 'In progress';
    return 'Open';
  }
  function localTasks() {
    try { var l = JSON.parse(localStorage.getItem('lc-tasks') || '[]'); return Array.isArray(l) ? l : []; } catch (e) { return []; }
  }

  async function loadRequests() {
    if (backendOn()) {
      try {
        var d = await LC.get('/api/requests');
        return (d.requests || []).map(function (r) {
          return { ref: r.ref, title: r.service_name || 'Request', cat: r.category || '', status: r.status, created: r.created_at };
        });
      } catch (e) { /* fall through */ }
    }
    if (window.LCData) {
      try {
        var s = await LCData.requests();
        if (s.source === 'supabase') return s.rows.map(function (r) { return { ref: r.id, title: r.service, cat: r.cat, status: r.status, created: r.created }; });
      } catch (e) { /* fall through */ }
    }
    return [];
  }
  async function loadTasks() {
    if (backendOn()) {
      try {
        var d = await LC.get('/api/tasks');
        return (d.tasks || []).map(function (t) { return { title: t.title, due: dayOf(t.due_date), done: t.status === 'done' }; });
      } catch (e) { /* fall through */ }
    }
    if (window.LCData) {
      try {
        var s = await LCData.tasks();
        if (s.source === 'supabase') return s.rows.map(function (t) { return { title: t.title, due: dayOf(t.dueDate), done: !!t.completed }; });
      } catch (e) { /* fall through */ }
    }
    return localTasks().map(function (t) { return { title: t.title, due: dayOf(t.dueDate), done: !!t.completed }; });
  }
  async function loadAnnouncements() {
    if (backendOn()) {
      try {
        var d = await LC.get('/api/announcements');
        return (d.announcements || []).map(function (a) { return { title: a.title, body: a.body, cat: a.category, at: a.created_at }; });
      } catch (e) { /* fall through */ }
    }
    if (window.LCData) {
      try {
        var s = await LCData.announcements();
        if (s.source === 'supabase') return s.rows.map(function (a) { return { title: a.title, body: a.body || a.summary || '', cat: a.category || '', at: a.created_at }; });
      } catch (e) { /* fall through */ }
    }
    return [];
  }
  function timeAgo(v) {
    var t = new Date(v).getTime(); if (isNaN(t)) return '';
    var m = Math.round((Date.now() - t) / 60000);
    if (m < 1) return 'just now'; if (m < 60) return m + 'm ago';
    var h = Math.round(m / 60); if (h < 24) return h + 'h ago';
    var d = Math.round(h / 24); return d < 30 ? d + 'd ago' : new Date(t).toLocaleDateString('en-US', { month: 'short', day: 'numeric' });
  }
  function emptyTile(msg, link) {
    return '<div class="lc-chart-empty" style="padding:26px 14px">' + esc(msg) + '</div>' +
      (link ? '<div class="tile-foot"><a class="tile-link-all" href="' + link[0] + '">' + esc(link[1]) + '</a></div>' : '');
  }
  function loadingTile() { return '<div class="lc-chart-empty" style="padding:26px 14px">Loading…</div>'; }

  /* ---------------- small icon set ---------------- */
  function ic(name) {
    var p = {
      target: '<circle cx="12" cy="12" r="10"/><circle cx="12" cy="12" r="6"/><circle cx="12" cy="12" r="2"/>',
      star: '<polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/>',
      laptop: '<rect x="2" y="4" width="20" height="13" rx="2"/><line x1="1" y1="21" x2="23" y2="21"/>',
      phone: '<rect x="5" y="2" width="14" height="20" rx="2"/><line x1="12" y1="18" x2="12" y2="18"/>',
      monitor: '<rect x="2" y="3" width="20" height="14" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/>',
      key: '<circle cx="7.5" cy="15.5" r="4.5"/><path d="M10.6 12.4 21 2l1 1-2 2 1 1-2 2-1-1-3.4 3.4"/>',
      help: '<circle cx="12" cy="12" r="10"/><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"/><line x1="12" y1="17" x2="12.01" y2="17"/>',
      cal: '<rect x="3" y="4" width="18" height="18" rx="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/>',
      leaf: '<path d="M11 20A7 7 0 0 1 9.8 6.1C15.5 5 17 4.48 19 2c1 2 2 4.18 2 8 0 5.5-4.78 10-10 10Z"/><path d="M2 21c0-3 1.85-5.36 5.08-6"/>',
      bolt: '<polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/>',
      mega: '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>',
      search: '<circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/>',
      grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
      ticket: '<path d="M3 7v4a1 1 0 0 0 0 2v4a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-4a1 1 0 0 0 0-2V7a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2z"/>',
      clock: '<circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/>',
      smile: '<circle cx="12" cy="12" r="10"/><path d="M8 14s1.5 2 4 2 4-2 4-2"/><line x1="9" y1="9" x2="9.01" y2="9"/><line x1="15" y1="9" x2="15.01" y2="9"/>',
      pulse: '<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>',
      award: '<circle cx="12" cy="8" r="6"/><path d="M15.477 12.89 17 22l-5-3-5 3 1.523-9.11"/>',
      cash: '<rect x="2" y="6" width="20" height="12" rx="2"/><circle cx="12" cy="12" r="2"/>',
      rocket: '<path d="M4.5 16.5c-1.5 1.26-2 5-2 5s3.74-.5 5-2c.71-.84.7-2.13-.09-2.91a2.18 2.18 0 0 0-2.91-.09z"/><path d="M12 15l-3-3a22 22 0 0 1 2-3.95A12.88 12.88 0 0 1 22 2c0 2.72-.78 7.5-6 11a22.35 22.35 0 0 1-4 2z"/>',
      id: '<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="9" cy="10" r="2"/><path d="M13 8h5M13 12h5M7 15.5c.7-1.2 3.3-1.2 4 0"/>',
      car: '<path d="M5 13l1.4-4.2A2 2 0 0 1 8.3 7.5h7.4a2 2 0 0 1 1.9 1.3L19 13"/><path d="M4 13h16v4H4z"/><circle cx="7.5" cy="17" r="1.4"/><circle cx="16.5" cy="17" r="1.4"/>',
      gate: '<path d="M4 21V10l8-5 8 5v11"/><path d="M9 21v-6h6v6"/><path d="M3 21h18"/>',
      park: '<rect x="3" y="3" width="18" height="18" rx="3"/><path d="M9.5 17V7h3.2a3 3 0 0 1 0 6H9.5"/>',
      doc: '<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/>',
      wrench: '<path d="M14.7 6.3a4 4 0 0 0-5.3 5.3L3 18l3 3 6.4-6.4a4 4 0 0 0 5.3-5.3l-2.9 2.9-2.1-2.1z"/>',
      truck: '<rect x="1" y="6" width="14" height="10" rx="1"/><path d="M15 9h4l3 3v4h-7z"/><circle cx="6" cy="18.5" r="1.5"/><circle cx="18" cy="18.5" r="1.5"/>'
    };
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' + (p[name] || p.grid) + '</svg>';
  }
  function tint(cardColor) { return cardColor; }

  /* ---------------- Widget renderers ---------------- */
  function num(v, o) { o = o || {}; return '<span class="num" data-to="' + v + '" data-dec="' + (o.dec || 0) + '" data-suf="' + (o.suf || '') + '" data-pre="' + (o.pre || '') + '">' + (o.pre || '') + '0' + (o.suf || '') + '</span>'; }

  // Greet the signed-in account, not the demo user. The backend session is
  // known synchronously; a Supabase identity arrives later via 'lc-identity'.
  function useIdentity(id) {
    if (!id) return false;
    DATA.user.name = id.name; DATA.user.first = id.first; DATA.user.avatar = id.initials;
    if (id.role) DATA.user.role = id.role;
    if (id.dept) DATA.user.dept = id.dept;
    DATA.user.photo = '';   // the stock demo portrait isn't this person — fall back to initials
    return true;
  }
  useIdentity(window.LCIdentity || (window.lcSessionIdentity && window.lcSessionIdentity()));

  function heroStats() {
    var today = isoDay(new Date());
    var tasks = DATA.tasks || [], reqs = DATA.requests || [];
    return {
      loaded: DATA.tasks !== null && DATA.requests !== null,
      due: tasks.filter(function (t) { return !t.done && t.due === today; }).length,
      open: reqs.filter(function (r) { var b = reqBucket(r.status); return b === 'Open' || b === 'In progress'; }).length,
      resolved: reqs.filter(function (r) { return reqBucket(r.status) === 'Resolved'; }).length
    };
  }
  function heroLine(st) {
    if (!st.loaded) return 'Loading your day…';
    var t = st.due ? st.due + ' task' + (st.due === 1 ? '' : 's') : 'no tasks';
    var r = st.open ? st.open + ' open request' + (st.open === 1 ? '' : 's') : 'no open requests';
    return 'You have <b style="color:#fff">' + t + ' due</b> today and <b style="color:#fff">' + r + '</b>.';
  }

  function rWelcome() {
    var u = DATA.user, d = new Date(), st = heroStats();
    var day = d.toLocaleDateString('en-US', { weekday: 'long', month: 'long', day: 'numeric' });
    return '<div class="hero-inner">' +
      '<div class="hero-orb a"></div><div class="hero-orb b"></div>' +
      '<div class="hero-left">' +
        (u.company ? '<div class="hero-company">' +
          '<span class="hc-logo">' + (u.companyLogo ? '<img src="' + u.companyLogo + '" alt="" onerror="this.remove()">' : '') + '</span>' +
          '<span><span class="hc-name">' + esc(u.company) + '</span><span class="hc-sub">' + esc(u.dept) + '</span></span>' +
        '</div>' : '') +
        '<div class="hero-hi">' + esc(day) + '</div>' +
        '<div class="hero-name">Welcome back' + (u.first ? ', ' + esc(u.first) : '') + '</div>' +
        '<div class="hero-sub">' + heroLine(st) + '</div>' +
        '<div class="hero-pills">' +
          '<div class="hero-pill"><span class="dot" style="background:#4F6EF7"></span><div><b>' + num(st.due) + '</b><small>Tasks due today</small></div></div>' +
          '<div class="hero-pill"><span class="dot" style="background:#EAB308"></span><div><b>' + num(st.open) + '</b><small>Open requests</small></div></div>' +
          '<div class="hero-pill"><span class="dot" style="background:#22C55E"></span><div><b>' + num(st.resolved) + '</b><small>Resolved</small></div></div>' +
        '</div>' +
      '</div>' +
      '<div class="hero-photo">' +
        '<span class="hero-photo-fallback">' + esc(u.avatar) + '</span>' +
        (u.photo ? '<img class="hero-photo-img" src="' + u.photo + '" alt="' + esc(u.first) + '" onerror="this.remove()">' : '') +
        '' +
        '<div class="hero-photo-cap"><div class="hp-name">' + esc(u.first) + '</div><div class="hp-role">' + esc(u.role) + '</div></div>' +
      '</div>' +
    '</div>';
  }


  function rDevices() {
    return emptyTile('No devices or assets are assigned to you yet.');
  }

  function rInquiries() {
    if (DATA.requests === null) return loadingTile();
    var reqs = DATA.requests;
    if (!reqs.length) return emptyTile('You haven’t raised any requests yet.', ['service-catalog.html', 'Raise a request →']);
    var BC = { 'Open': ['#E0E7FF', '#4338CA', '#4F6EF7'], 'In progress': ['#E0F2FE', '#0369A1', '#38BDF8'], 'Resolved': ['#DCFCE7', '#15803D', '#22C55E'], 'Closed': ['#E2E8F0', '#475569', '#94A3B8'] };
    var counts = {};
    reqs.forEach(function (r) { var b = reqBucket(r.status); counts[b] = (counts[b] || 0) + 1; });
    var donutData = ['Open', 'In progress', 'Resolved', 'Closed'].filter(function (k) { return counts[k]; }).map(function (k) { return { label: k, value: counts[k] }; });
    var list = reqs.slice(0, 5).map(function (q) {
      var c = BC[reqBucket(q.status)];
      return '<div class="inq"><div class="inq-mid"><div class="inq-t">' + esc(q.title) + '</div><div class="inq-m">' + esc([q.cat, q.ref].filter(Boolean).join(' · ')) + '</div></div>' +
        '<span class="st" style="background:' + c[0] + ';color:' + c[1] + '">' + esc(prettyStatus(q.status)) + '</span></div>';
    }).join('');
    var donut = C.donut(donutData, { centerLabel: 'requests', colorFn: function (l) { return (BC[l] || BC.Open)[2]; } });
    return '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:16px;align-items:center">' +
      '<div>' + donut + '</div><div>' + list + '</div></div>' +
      '<div class="tile-foot"><a class="tile-link-all" href="request-tracking.html">View all requests →</a></div>';
  }

  function rLeaveAtt() {
    return emptyTile('Attendance records aren’t connected to the portal yet.');
  }

  function rLeaveElig() {
    return emptyTile('Leave balances aren’t connected to the portal yet.', ['request-form.html?service=hr', 'Apply for leave →']);
  }

  /* ---- Section 2 ---- */
  function rQuick() {
    var items = [
      { h: 'request-form.html?service=it-ticket', bg: '#E0E7FF', fg: '#4F46E5', ico: '<line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/>', l: 'New Request' },
      { h: 'request-form.html?service=expense', bg: '#DCFCE7', fg: '#15803D', ico: '<line x1="12" y1="1" x2="12" y2="23"/><path d="M17 5H9.5a3.5 3.5 0 0 0 0 7h5a3.5 3.5 0 0 1 0 7H6"/>', l: 'Submit Expense' },
      { h: 'meeting-transcription.html', bg: '#F3E8FF', fg: '#7C3AED', ico: '<rect x="3" y="4" width="18" height="18" rx="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/>', l: 'Book Meeting' },
      { h: 'employee-directory.html', bg: '#FFE4E6', fg: '#E11D48', ico: '<circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/>', l: 'Find Colleague' },
      { h: 'knowledge-center.html', bg: '#CCFBF1', fg: '#0D9488', ico: '<path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20"/><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z"/>', l: 'Knowledge Base' },
      { h: 'request-form.html?service=it-ticket', bg: '#FFEDD5', fg: '#C2410C', ico: '<circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/>', l: 'Report Issue' }
    ];
    return '<div class="qa">' + items.map(function (q) {
      return '<a href="' + q.h + '"><span class="qi" style="background:' + q.bg + ';color:' + q.fg + '"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">' + q.ico + '</svg></span><span class="ql">' + q.l + '</span></a>';
    }).join('') + '</div>';
  }

  function rAnnounce() {
    if (DATA.announcements === null) return loadingTile();
    if (!DATA.announcements.length) return emptyTile('No announcements have been published yet.', ['announcements.html', 'Go to announcements →']);
    return DATA.announcements.slice(0, 4).map(function (a) {
      var sub = String(a.body || '').replace(/\s+/g, ' ').trim();
      if (sub.length > 70) sub = sub.slice(0, 67) + '…';
      return '<a class="an" href="announcements.html"><span class="an-ic" style="background:var(--primary-50);color:#4F6EF7">' + ic('mega') + '</span>' +
        '<span style="flex:1"><span class="an-tx"><b>' + esc(a.title) + '</b>' + (sub ? ' — ' + esc(sub) : '') + '</span><div class="an-time">' + esc(timeAgo(a.at)) + '</div></span></a>';
    }).join('') + '<div class="tile-foot"><a class="tile-link-all" href="announcements.html">All announcements →</a></div>';
  }

  function rSearch() {
    return '<div class="es-wrap"><span class="es-ic"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" style="width:16px;height:16px">' +
      '<circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg></span>' +
      '<input class="es-in" id="empSearch" placeholder="Search employees by name or role…" autocomplete="off"></div>' +
      '<div id="empResults"></div>';
  }

  function rApps() {
    return emptyTile('No applications have been assigned to you yet.');
  }

  /* extra / optional widgets */
  function rGoals() {
    return emptyTile('No development goals have been set for you yet.');
  }
  function rBirthdays() {
    return emptyTile('No birthdays on record.');
  }
  function rHolidays() {
    return emptyTile('No company holiday calendar has been published yet.');
  }
  function rNotes() {
    return '<textarea id="dashNotes" placeholder="Jot a quick note…" style="width:100%;min-height:120px;resize:vertical;border:1px solid var(--border);border-radius:12px;padding:12px;font-size:13px;font-family:inherit;background:var(--bg-tertiary);color:var(--text-primary);outline:none"></textarea>';
  }

  /* ---- Workplace services (book / apply) ---- */
  var SERVICES = [
    { id: 'room', short: 'Meeting Room', title: 'Book a Meeting Room', ic: 'cal', color: '#4F6EF7', prefix: 'MRB',
      fields: [ { k: 'room', label: 'Room', type: 'text', placeholder: 'Room name / location' }, { k: 'date', label: 'Date', type: 'date' }, { k: 'time', label: 'Start time', type: 'time' }, { k: 'att', label: 'Attendees', type: 'number', placeholder: 'e.g. 6' } ] },
    { id: 'entry', short: 'Entry Pass', title: 'Apply for an Entry Pass', ic: 'id', color: '#22C55E', prefix: 'ENP',
      fields: [ { k: 'visitor', label: 'Visitor name', type: 'text', placeholder: 'Full name' }, { k: 'company', label: 'Company', type: 'text', placeholder: 'Organisation' }, { k: 'date', label: 'Visit date', type: 'date' }, { k: 'host', label: 'Host / department', type: 'text', placeholder: 'Who they are visiting' } ] },
    { id: 'vehicle', short: 'Vehicle', title: 'Book a Vehicle', ic: 'car', color: '#EAB308', prefix: 'VHB',
      fields: [ { k: 'vehicle', label: 'Vehicle type', type: 'select', options: ['Van', 'Sedan', 'Bus / shuttle', 'Any available'] }, { k: 'date', label: 'Date', type: 'date' }, { k: 'time', label: 'Pickup time', type: 'time' }, { k: 'dest', label: 'Destination', type: 'text', placeholder: 'Where to?' } ] },
    { id: 'gate', short: 'Gate Pass', title: 'Apply for a Gate Pass', ic: 'gate', color: '#EF4444', prefix: 'GPS',
      fields: [ { k: 'item', label: 'Item(s)', type: 'text', placeholder: 'What is leaving the premises' }, { k: 'reason', label: 'Reason', type: 'text', placeholder: 'Purpose' }, { k: 'date', label: 'Date', type: 'date' }, { k: 'ret', label: 'Returnable?', type: 'select', options: ['Non-returnable', 'Returnable'] } ] },
    { id: 'parking', short: 'Parking', title: 'Reserve a Parking Slot', ic: 'park', color: '#38BDF8', prefix: 'PKS',
      fields: [ { k: 'zone', label: 'Zone', type: 'select', options: ['Zone A — Basement', 'Zone B — Ground', 'Zone C — Visitor'] }, { k: 'date', label: 'Date', type: 'date' }, { k: 'plate', label: 'Vehicle plate', type: 'text', placeholder: 'e.g. WP CAB-1234' } ] },
    { id: 'letter', short: 'Service Letter', title: 'Request a Service Letter', ic: 'doc', color: '#7C3AED', prefix: 'SLR',
      fields: [ { k: 'type', label: 'Letter type', type: 'select', options: ['Employment confirmation', 'Salary confirmation', 'No-objection (NOC)', 'Experience letter'] }, { k: 'copies', label: 'Copies', type: 'number', placeholder: '1' } ] },
    { id: 'maint', short: 'Maintenance', title: 'Log a Maintenance Request', ic: 'wrench', color: '#F97316', prefix: 'MNT',
      fields: [ { k: 'loc', label: 'Location', type: 'text', placeholder: 'Building / room' }, { k: 'issue', label: 'Issue', type: 'text', placeholder: 'Describe the problem' }, { k: 'pri', label: 'Priority', type: 'select', options: ['Low', 'Medium', 'High'] } ] },
    { id: 'courier', short: 'Courier', title: 'Request a Courier / Dispatch', ic: 'truck', color: '#0D9488', prefix: 'CUR',
      fields: [ { k: 'dest', label: 'Destination', type: 'text', placeholder: 'Delivery address' }, { k: 'date', label: 'Pickup date', type: 'date' }, { k: 'type', label: 'Type', type: 'select', options: ['Document', 'Parcel', 'Bulk'] } ] }
  ];
  function svcById(id) { for (var i = 0; i < SERVICES.length; i++) if (SERVICES[i].id === id) return SERVICES[i]; return null; }

  function rServices() {
    return '<div class="svc-grid">' + SERVICES.map(function (s) {
      return '<button class="svc" data-requires="requests.create" data-svc="' + s.id + '" type="button"><span class="svc-ic" style="background:' + s.color + '22;color:' + s.color + '">' + ic(s.ic) + '</span><span class="svc-l">' + esc(s.short) + '</span></button>';
    }).join('') + '</div>';
  }
  function rMeetingRooms() {
    return emptyTile('Live room availability isn’t connected yet.') .replace('</div>', '</div><div class="tile-foot"><a class="tile-link-all" href="#" data-requires="requests.create" data-svc="room">Request a room booking →</a></div>');
  }
  function rVehicles() {
    return emptyTile('Live fleet availability isn’t connected yet.').replace('</div>', '</div><div class="tile-foot"><a class="tile-link-all" href="#" data-requires="requests.create" data-svc="vehicle">Request a vehicle →</a></div>');
  }

  /* booking modal */
  function todayStr() { return new Date().toISOString().slice(0, 10); }
  function nextHour() { var d = new Date(); d.setHours(d.getHours() + 1, 0); return ('0' + d.getHours()).slice(-2) + ':00'; }
  function openBooking(id, pick) {
    var s = svcById(id); if (!s) return;
    $('bkIc').style.background = s.color + '22'; $('bkIc').style.color = s.color; $('bkIc').innerHTML = ic(s.ic);
    $('bkTitle').textContent = s.title;
    $('bkDesc').textContent = 'Complete the form — you’ll get a confirmation reference.';
    $('bkBody').innerHTML = s.fields.map(function (f) {
      var v = '';
      if (pick && f.options && (f.k === 'room' || f.k === 'vehicle')) v = matchOption(f.options, pick);
      if (f.type === 'date') v = todayStr();
      if (f.type === 'time') v = nextHour();
      var half = (f.type === 'date' || f.type === 'time' || f.type === 'number') ? ' half' : '';
      var input;
      if (f.type === 'select') input = '<select class="bk-in" data-k="' + f.k + '">' + f.options.map(function (o) { return '<option' + (o === v ? ' selected' : '') + '>' + esc(o) + '</option>'; }).join('') + '</select>';
      else input = '<input class="bk-in" data-k="' + f.k + '" type="' + (f.type || 'text') + '"' + (f.placeholder ? ' placeholder="' + esc(f.placeholder) + '"' : '') + (v ? ' value="' + esc(v) + '"' : '') + '>';
      return '<div class="bk-field' + half + '"><label>' + esc(f.label) + '</label>' + input + '</div>';
    }).join('');
    $('bkForm').dataset.svc = s.id; $('bkForm').dataset.title = s.short;
    $('bkOverlay').classList.add('show');
    var first = $('bkBody').querySelector('.bk-in'); if (first) setTimeout(function () { try { first.focus(); } catch (e) {} }, 60);
  }
  function matchOption(options, pick) { for (var i = 0; i < options.length; i++) { if (options[i].indexOf(pick) === 0 || pick.indexOf(options[i].split(' (')[0]) === 0) return options[i]; } return options[0]; }
  function closeBooking() { $('bkOverlay').classList.remove('show'); }
  // With the portal backend, each tile opens that service's own catalog form
  // (request-form.html?service=…). Supabase-only mode keeps the quick modal,
  // which files a row in the Supabase `requests` table.
  var CATALOG_SERVICE = { vehicle: 'vehicle-booking', letter: 'service-letter', maint: 'maintenance', courier: 'courier' };
  var CATALOG_MATCH = { room: /meeting room|room booking/i, entry: /entry pass|visitor/i, gate: /gate pass/i, parking: /parking/i };
  var catalogList = null;
  async function openCatalogService(id) {
    var target = CATALOG_SERVICE[id];
    if (!target && CATALOG_MATCH[id]) {
      try {
        if (!catalogList) catalogList = (await LC.get('/api/catalog')).services || [];
        var hit = catalogList.find(function (s) { return s.kind !== 'link' && CATALOG_MATCH[id].test(s.name + ' ' + (s.keywords || []).join(' ')); });
        if (hit) target = hit.id;
      } catch (e) { /* fall back to the catalog page */ }
    }
    location.href = target ? 'request-form.html?service=' + encodeURIComponent(target) : 'service-catalog.html#admin';
  }

  async function submitBooking(e) {
    e.preventDefault();
    var form = $('bkForm'), title = form.dataset.title || 'Request', svc = form.dataset.svc || '';
    var fields = { booking: title };
    Array.prototype.forEach.call($('bkBody').querySelectorAll('.bk-in'), function (el) { if (el.value) fields[el.dataset.k] = el.value; });
    var btn = form.querySelector('[type="submit"]'); if (btn) btn.disabled = true;
    try {
      var ref = null;
      if (window.LCData && await LCData.live()) {
        var now = new Date(), who = window.LCIdentity || {};
        var row = {
          id: 'REQ-' + now.getFullYear() + '-' + (Date.now().toString(36).slice(-4) + Math.random().toString(36).slice(2, 4)).toUpperCase(),
          service: title, cat: svc === 'letter' ? 'HR' : 'FM', priority: 'medium', status: 'open',
          created: now.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' }), sla: fields.date || 'Flexible',
          sla_overdue: false, assigned_to: 'Unassigned', requestor: who.name || null, requestor_dept: who.dept || null, sla_pct: 0, comments: [],
          timeline: [{ label: 'Submitted', time: now.toLocaleString('en-GB'), desc: Object.keys(fields).map(function (k) { return k + ': ' + fields[k]; }).join(' · '), state: 'done' }]
        };
        var res = await LCData.insert('requests', row);
        if (res.error) throw new Error(res.error.message);
        ref = (res.data && res.data.id) || row.id;
      }
      if (!ref) { if (window.showToast) showToast('Not submitted', 'Sign in to make a booking.', 'error'); return; }
      closeBooking();
      if (window.showToast) showToast(title + ' requested', 'Reference ' + ref + ' — track it under My Requests.', 'success');
      DATA.requests = await loadRequests(); render();
    } catch (err) {
      if (window.showToast) showToast('Not submitted', (err && err.message) || 'Could not file the booking.', 'error');
    } finally { if (btn) btn.disabled = false; }
  }

  /* ---------------- Registry ---------------- */
  var W = {
    welcome:   { title: 'Welcome', section: 1, span: 12, ico: 'star',    color: '#EAB308', render: rWelcome, klass: 'hero', desc: 'Personalised greeting & headline stats.' },
    inquiries: { title: 'My Requests', section: 1, span: 6, ico: 'help', color: '#38BDF8', render: rInquiries, desc: 'Requests you raised and their status.' },
    devices:   { title: 'Assigned Devices', section: 1, span: 6, ico: 'laptop', color: '#4F6EF7', render: rDevices, optional: true, desc: 'Company assets allocated to you.' },
    leaveatt:  { title: 'Leave & Attendance', section: 1, span: 6, ico: 'cal', color: '#22C55E', render: rLeaveAtt, optional: true, desc: 'Attendance summary & trend.' },
    leaveelig: { title: 'Leave Eligibility', section: 1, span: 6, ico: 'leaf', color: '#22C55E', render: rLeaveElig, optional: true, desc: 'Remaining leave balances.' },

    quick:     { title: 'Quick Actions', section: 2, span: 4, ico: 'bolt', color: '#4F46E5', render: rQuick, desc: 'Shortcuts to common actions.' },
    services:  { title: 'Book & Request', section: 2, span: 6, ico: 'grid', color: '#4F6EF7', render: rServices, desc: 'Book rooms, vehicles, passes & more.' },
    meetingrooms: { title: 'Meeting Rooms', section: 2, span: 4, ico: 'cal', color: '#4F6EF7', render: rMeetingRooms, optional: true, desc: 'Live room availability & booking.' },
    vehicles:  { title: 'Fleet & Vehicles', section: 2, span: 4, ico: 'car', color: '#EAB308', render: rVehicles, optional: true, desc: 'Book pool vehicles & shuttles.' },
    apps:      { title: 'My Applications (SSO)', section: 2, span: 4, ico: 'grid', color: '#0369A1', render: rApps, optional: true, desc: 'Launch allocated apps via SSO.' },
    empsearch: { title: 'Find an Employee', section: 2, span: 4, ico: 'search', color: '#E11D48', render: rSearch, desc: 'Quick employee directory search.' },
    announce:  { title: 'Announcements', section: 2, span: 6, ico: 'mega', color: '#4F6EF7', render: rAnnounce, desc: 'Latest company announcements.' },

    /* optional extras */
    goals:     { title: 'My Goals', section: 1, span: 4, ico: 'target', color: '#4F6EF7', render: rGoals, optional: true, desc: 'Personal development goals.' },
    birthdays: { title: 'Birthdays', section: 2, span: 4, ico: 'award', color: '#EC4899', render: rBirthdays, optional: true, desc: 'Upcoming team birthdays.' },
    holidays:  { title: 'Company Holidays', section: 2, span: 4, ico: 'cal', color: '#F59E0B', render: rHolidays, optional: true, desc: 'Upcoming public holidays.' },
    notes:     { title: 'Quick Notes', section: 1, span: 4, ico: 'help', color: '#64748B', render: rNotes, optional: true, desc: 'A scratchpad for yourself.' }
  };

  var DEFAULT = {
    // Single unified grid (no sections) — order kept from the old s1 then s2.
    s1: ['welcome', 'inquiries', 'announce', 'quick', 'services', 'empsearch'],
    s2: []
  };
  var KEY = 'lc-dash-v2';
  var COLS = 6;

  function loadLayout() {
    try {
      var s = JSON.parse(localStorage.getItem(KEY));
      if (s && s.s1) {
        // Migrate older two-section layouts into the single grid.
        if (s.s2 && s.s2.length) { s.s1 = s.s1.concat(s.s2); }
        s.s2 = [];
        s.sizes = s.sizes || {};
        return s;
      }
    } catch (e) {}
    return { s1: DEFAULT.s1.slice(), s2: [], sizes: {} };
  }
  function saveLayout(l) { try { localStorage.setItem(KEY, JSON.stringify(l)); } catch (e) {} }
  var layout = loadLayout();

  /* Size model — width in columns (1-6); height auto-fits content unless the
     user has explicitly resized it (then it's a fixed row-span). */
  function defW(id) { return Math.max(1, Math.min(COLS, Math.round((W[id].span || 6) / 2))); }
  function getW(id) { var s = layout.sizes[id]; return (s && s.w) || defW(id); }
  function getH(id) { var s = layout.sizes[id]; return (s && s.h) || null; }
  function setSize(id, w, h) { var s = layout.sizes[id] = layout.sizes[id] || {}; if (w != null) s.w = w; if (h !== undefined) s.h = h; saveLayout(layout); }

  // Widgets introduced after v2 — auto-add to existing saved layouts exactly once
  // (so returning users get them without losing their customisation).
  var SEEDED = ['services'];
  // Widgets that have no live data source yet — taken off saved layouts once
  // (they can be re-added from "Add widget" and show an empty state).
  var NO_SOURCE = ['devices', 'leaveatt', 'leaveelig', 'apps', 'goals', 'birthdays', 'holidays', 'meetingrooms', 'vehicles'];
  function ensureNew() {
    layout._seen = layout._seen || [];
    var changed = false;
    if (!layout._noSample) {
      layout._noSample = true; changed = true;
      layout.s1 = layout.s1.filter(function (id) { return NO_SOURCE.indexOf(id) === -1; });
    }
    SEEDED.forEach(function (id) {
      if (layout._seen.indexOf(id) > -1) return;
      layout._seen.push(id); changed = true;
      if (layout.s1.indexOf(id) === -1) { layout.s1.push(id); }
    });
    if (changed) saveLayout(layout);
  }

  /* ---------------- Render engine ---------------- */
  var RM = '<button class="tile-tool rm" title="Remove widget" aria-label="Remove"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/></svg></button>';
  var SZ = '<button class="tile-tool szbtn" title="Resize width" aria-label="Resize"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" y1="3" x2="14" y2="10"/><line x1="3" y1="21" x2="10" y2="14"/></svg></button>';
  var HANDLE = '<button class="tile-resize" title="Drag to resize" aria-label="Resize widget"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M20 10 10 20"/><path d="M20 16 16 20"/></svg></button>';

  function tileEl(id, idx) {
    var w = W[id]; if (!w) return null;
    var el = document.createElement('section');
    el.className = 'tile' + (w.klass ? ' ' + w.klass : '');
    el.dataset.id = id;
    el.style.setProperty('--i', idx);
    el.style.setProperty('--w', getW(id));
    var uh = getH(id); if (uh) el.style.setProperty('--h', uh);
    if (w.klass === 'hero') {
      el.innerHTML = '<div class="tile-body" style="position:relative">' + w.render() +
        '<header class="tile-head" draggable="true" style="position:absolute;inset:0;margin:0;background:transparent"></header>' +
        '<div class="tile-tools" style="position:absolute;top:14px;right:14px;z-index:4;color:rgba(255,255,255,.85)">' + SZ + RM + '</div></div>' + HANDLE;
    } else {
      var head = '<header class="tile-head" draggable="true">' +
        '<div class="tile-title"><span class="ti" style="background:' + w.color + '22;color:' + w.color + '">' + ic(w.ico) + '</span><span>' + esc(w.title) + '</span></div>' +
        '<div class="tile-tools"><button class="tile-tool drag" title="Drag to reorder" tabindex="-1"><svg viewBox="0 0 24 24" fill="currentColor" stroke="none"><circle cx="9" cy="6" r="1.6"/><circle cx="15" cy="6" r="1.6"/><circle cx="9" cy="12" r="1.6"/><circle cx="15" cy="12" r="1.6"/><circle cx="9" cy="18" r="1.6"/><circle cx="15" cy="18" r="1.6"/></svg></button>' + SZ + RM + '</div></header>';
      el.innerHTML = head + '<div class="tile-body">' + w.render() + '</div>' + HANDLE;
    }
    return el;
  }

  function render() {
    var grid = $('grid1');
    grid.innerHTML = '';
    ensureGuides(grid);
    layout.s1.forEach(function (id, i) {
      var el = tileEl(id, i);
      if (el) grid.appendChild(el);
    });
    wireGrid(grid, 's1');
    postRender();
  }

  /* ---- masonry auto-fit: give each tile a row-span that fits its content ---- */
  function ensureGuides(grid) {
    if (grid.querySelector('.bento-guides')) return;
    var g = document.createElement('div'); g.className = 'bento-guides';
    g.innerHTML = new Array(COLS + 1).join('<span></span>');
    grid.insertBefore(g, grid.firstChild);
  }
  var ROW_UNIT = 8, ROW_GAP = 16, ROW_STEP = ROW_UNIT + ROW_GAP; // 24px per row-span
  function rowsForHeight(px) { return Math.max(2, Math.ceil((px + 18) / ROW_STEP) + 1); }
  function fitHeights() {
    ['grid1', 'grid2'].forEach(function (gid) {
      var grid = $(gid); if (!grid) return;
      var kids = Array.prototype.slice.call(grid.querySelectorAll('.tile'));
      grid.classList.add('measuring');
      kids.forEach(function (t) { var h = getH(t.dataset.id); t.style.setProperty('--h', h ? h : '1'); });
      kids.forEach(function (t) {
        if (getH(t.dataset.id)) return;                 // user-set height — keep it
        t.style.setProperty('--h', rowsForHeight(t.scrollHeight));
      });
      grid.classList.remove('measuring');
    });
  }

  /* Charts that must fill their tile's width are rendered into slots and
     (re)generated at the slot's actual pixel size, so they scale with the
     widget instead of ballooning. */
  var CHART = {

  };
  function sizeCharts() {
    Array.prototype.forEach.call(document.querySelectorAll('.chart-slot'), function (slot) {
      var type = slot.dataset.chart; if (!CHART[type]) return;
      var w = Math.max(160, Math.round(slot.clientWidth || slot.getBoundingClientRect().width));
      if (!w) return;
      var h = Math.max(120, Math.min(210, Math.round(w * 0.42)));
      slot.innerHTML = CHART[type](w, h);
    });
  }
  var reflowT;
  function reflow() { clearTimeout(reflowT); reflowT = setTimeout(function () { sizeCharts(); fitHeights(); }, 30); }

  /* count-ups, gauge draw, interactions after (re)render */
  function postRender() {
    // count-ups
    Array.prototype.forEach.call(document.querySelectorAll('.num[data-to]'), function (el) {
      if (el.dataset.done) return; el.dataset.done = '1';
      countUp(el);
    });
    // gauge draw (transition from empty)
    Array.prototype.forEach.call(document.querySelectorAll('.lc-gauge-fill'), function (el) {
      var final = el.getAttribute('stroke-dashoffset');
      var full = el.getAttribute('stroke-dasharray');
      el.setAttribute('stroke-dashoffset', full);
      // force reflow then animate to final
      void el.getBoundingClientRect();
      setTimeout(function () { el.setAttribute('stroke-dashoffset', final); }, 60);
    });
    wireEmpSearch();
    wireApps();
    wireNotes();
    sizeCharts();     // size chart SVGs to their slot width first…
    fitHeights();     // …then fit tile heights to the resulting content
    wireResizeHandles();
  }

  /* ---- drag-to-resize (corner handle) + width popover ---- */
  function wireResizeHandles() {
    Array.prototype.forEach.call(document.querySelectorAll('.tile-resize'), function (h) {
      if (h._wired) return; h._wired = true;
      h.addEventListener('pointerdown', function (e) { startResize(e, h.closest('.tile')); });
    });
    Array.prototype.forEach.call(document.querySelectorAll('.tile-tool.szbtn'), function (b) {
      if (b._wired) return; b._wired = true;
      b.addEventListener('click', function (e) { e.stopPropagation(); openSizePop(b.closest('.tile')); });
    });
  }

  function startResize(e, tile) {
    if (!tile) return;
    e.preventDefault(); e.stopPropagation();
    var grid = tile.parentElement;
    var gr = grid.getBoundingClientRect();
    var cols = getComputedStyle(grid).gridTemplateColumns.split(' ').length || COLS;
    var colW = (gr.width - ROW_GAP * (cols - 1)) / cols;
    var tr = tile.getBoundingClientRect();
    var id = tile.dataset.id;
    grid.classList.add('guiding'); tile.classList.add('resizing');
    document.body.style.cursor = 'nwse-resize';
    var target = { w: getW(id), h: null };
    function move(ev) {
      var w = Math.max(1, Math.min(cols, Math.round((ev.clientX - tr.left + ROW_GAP) / (colW + ROW_GAP))));
      var rows = Math.max(6, Math.min(80, Math.round((ev.clientY - tr.top) / ROW_STEP)));
      target.w = w; target.h = rows;
      tile.style.setProperty('--w', w);
      tile.style.setProperty('--h', rows);
    }
    function up() {
      document.removeEventListener('pointermove', move);
      document.removeEventListener('pointerup', up);
      grid.classList.remove('guiding'); tile.classList.remove('resizing');
      document.body.style.cursor = '';
      setSize(id, target.w, target.h);
      // width changed → charts re-fill, then heights re-fit
      sizeCharts(); fitHeights();
    }
    document.addEventListener('pointermove', move);
    document.addEventListener('pointerup', up);
  }

  var sizePopTile = null;
  function openSizePop(tile) {
    var pop = $('sizePop'), chips = $('sizeChips'); if (!pop || !tile) return;
    if (sizePopTile === tile && pop.classList.contains('show')) { pop.classList.remove('show'); sizePopTile = null; return; }
    sizePopTile = tile;
    var cur = getW(tile.dataset.id);
    var html = '';
    for (var i = 1; i <= COLS; i++) html += '<button class="size-chip' + (i === cur ? ' active' : '') + '" data-w="' + i + '">' + i + '</button>';
    chips.innerHTML = html;
    pop.classList.add('show');
    var b = tile.querySelector('.szbtn').getBoundingClientRect();
    var pw = pop.offsetWidth || 190;
    var left = Math.min(window.innerWidth - pw - 12, Math.max(12, b.left + window.scrollX - pw + 30));
    pop.style.left = left + 'px';
    pop.style.top = (b.bottom + window.scrollY + 8) + 'px';
  }

  function countUp(el) {
    var to = parseFloat(el.dataset.to) || 0, dec = parseInt(el.dataset.dec || '0', 10), suf = el.dataset.suf || '', pre = el.dataset.pre || '';
    var dur = 900, start = (typeof performance !== 'undefined' ? performance.now() : Date.now());
    function now() { return (typeof performance !== 'undefined' ? performance.now() : Date.now()); }
    function fmt(v) { return pre + v.toFixed(dec) + suf; }
    el.textContent = fmt(0);
    // Timer-driven (not rAF) so numbers always reach their final value even when
    // the tab is backgrounded / rAF is throttled.
    var iv = setInterval(function () {
      var p = Math.min(1, (now() - start) / dur);
      el.textContent = fmt(to * (1 - Math.pow(1 - p, 3)));
      if (p >= 1) { clearInterval(iv); el.textContent = fmt(to); }
    }, 32);
  }

  /* ---------------- Interactions ---------------- */
  function wireGrid(grid, sec) {
    if (!grid._wired) {
      grid._wired = true;
      grid.addEventListener('click', function (e) {
        var rm = e.target.closest('.tile-tool.rm'); if (rm) { var tile = rm.closest('.tile'); removeWidget(tile.dataset.id); }
      });
      grid.addEventListener('dragover', function (e) {
        e.preventDefault();
        var dragging = grid._drag; if (!dragging) return;
        var after = afterElement(grid, e.clientX, e.clientY);
        if (after == null) grid.appendChild(dragging);
        else grid.insertBefore(dragging, after);
      });
    }
    // (re)wire drag handles on the freshly-rendered tiles
    var heads = grid.querySelectorAll('.tile-head');
    Array.prototype.forEach.call(heads, function (h) {
      h.addEventListener('dragstart', function (e) {
        var tile = h.closest('.tile'); tile.classList.add('dragging');
        grid._drag = tile; e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', tile.dataset.id); } catch (er) {}
      });
      h.addEventListener('dragend', function () {
        var tile = h.closest('.tile'); tile.classList.remove('dragging');
        grid._drag = null; persistFromDom();
      });
    });
  }
  function afterElement(grid, x, y) {
    var els = Array.prototype.slice.call(grid.querySelectorAll('.tile:not(.dragging)'));
    var closest = null, closestDist = Infinity;
    els.forEach(function (el) {
      var b = el.getBoundingClientRect();
      var cx = b.left + b.width / 2, cy = b.top + b.height / 2;
      // prefer same-row (y close), then x
      var d = Math.hypot(x - cx, (y - cy) * 1.4);
      if ((y < cy || (Math.abs(y - cy) < b.height / 2 && x < cx)) && d < closestDist) { closestDist = d; closest = el; }
    });
    return closest;
  }
  function persistFromDom() {
    layout.s1 = Array.prototype.map.call($('grid1').querySelectorAll('.tile'), function (t) { return t.dataset.id; });
    layout.s2 = [];
    saveLayout(layout);
  }

  function removeWidget(id) {
    ['s1', 's2'].forEach(function (s) { var i = layout[s].indexOf(id); if (i > -1) layout[s].splice(i, 1); });
    saveLayout(layout); render();
    if (window.showToast) showToast('Widget removed', 'Add it back anytime from “Add widget”.', 'info');
  }
  function addWidget(id) {
    var w = W[id]; if (!w) return;
    if (layout.s1.indexOf(id) === -1) layout.s1.push(id);
    saveLayout(layout); render();
    closeModal();
    if (window.showToast) showToast('Widget added', esc(w.title) + ' added to your dashboard.', 'success');
    // scroll to it
    setTimeout(function () { var el = document.querySelector('.tile[data-id="' + id + '"]'); if (el) el.scrollIntoView({ behavior: 'smooth', block: 'center' }); }, 80);
  }

  /* Add-widget modal */
  function openModal() {
    var used = layout.s1.concat(layout.s2);
    var avail = Object.keys(W).filter(function (id) { return used.indexOf(id) === -1; });
    var grid = $('wmGrid');
    if (!avail.length) { grid.innerHTML = '<div class="wm-empty">🎉 All widgets are already on your dashboard.</div>'; }
    else {
      grid.innerHTML = avail.map(function (id) {
        var w = W[id];
        return '<div class="wm-card" data-add="' + id + '"><span class="ic" style="background:' + w.color + '22;color:' + w.color + '">' + ic(w.ico) + '</span>' +
          '<div><h4>' + esc(w.title) + '</h4><p>' + esc(w.desc || '') + '</p></div>' +
          '<span class="add"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" style="width:18px;height:18px"><line x1="12" y1="5" x2="12" y2="19"/><line x1="5" y1="12" x2="19" y2="12"/></svg></span></div>';
      }).join('');
    }
    $('wmOverlay').classList.add('show');
  }
  function closeModal() { $('wmOverlay').classList.remove('show'); }

  /* employee search — live directory (backend, else Supabase employees) */
  var empSeq = 0;
  async function searchEmployees(q) {
    if (backendOn()) {
      try {
        var d = await LC.get('/api/directory?q=' + encodeURIComponent(q) + '&page=1&page_size=5');
        return (d.employees || []).map(function (e) { return { id: e.id, n: e.name, r: e.designation || e.department || '' }; });
      } catch (e) { /* fall through */ }
    }
    if (window.LCData) {
      try {
        var s = await LCData.employees();
        if (s.source === 'supabase') {
          var l = q.toLowerCase();
          return s.rows.filter(function (e) { return !l || ((e.name || '') + ' ' + (e.designation || e.role || '')).toLowerCase().indexOf(l) > -1; })
            .slice(0, 5).map(function (e) { return { id: e.id, n: e.name, r: e.designation || e.role || e.department || '' }; });
        }
      } catch (e) { /* fall through */ }
    }
    return [];
  }
  function wireEmpSearch() {
    var input = $('empSearch'), out = $('empResults'); if (!input || !out) return;
    async function draw(q) {
      var seq = ++empSeq;
      var list = await searchEmployees(q);
      if (seq !== empSeq) return;
      out.innerHTML = list.length ? list.map(function (e) {
        var ini = String(e.n || '?').split(/\s+/).map(function (w) { return w.charAt(0); }).join('').slice(0, 2).toUpperCase();
        return '<a class="es-r" href="employee.html?id=' + encodeURIComponent(e.id) + '"><div class="es-av" style="background:linear-gradient(135deg,#4F6EF7,#6D86FF)">' + esc(ini) + '</div><div style="flex:1"><div class="es-n">' + esc(e.n) + '</div><div class="es-role">' + esc(e.r) + '</div></div></a>';
      }).join('') : '<div style="padding:14px;text-align:center;color:var(--text-tertiary);font-size:12.5px">' + (q ? 'No matches' : 'No employees in the directory yet.') + '</div>';
      fitHeights();
    }
    var t; input.addEventListener('input', function () { clearTimeout(t); t = setTimeout(function () { draw(input.value.trim()); }, 200); });
    draw('');
  }
  function wireApps() {
    Array.prototype.forEach.call(document.querySelectorAll('.app[data-app]'), function (a) {
      a.addEventListener('click', function () {});
    });
  }
  function wireNotes() {
    var ta = $('dashNotes'); if (!ta) return;
    try { ta.value = localStorage.getItem('lc-dash-notes') || ''; } catch (e) {}
    ta.addEventListener('input', function () { try { localStorage.setItem('lc-dash-notes', ta.value); } catch (e) {} });
  }

  /* ---------------- boot ---------------- */
  function boot() {
    // greeting
    var hr = new Date().getHours();
    var g = $('greeting'); if (g) g.textContent = hr < 12 ? 'morning' : hr < 17 ? 'afternoon' : 'evening';
    var fn = $('firstName'); if (fn) fn.textContent = DATA.user.first;
    var tl = $('todayLine'); if (tl) tl.textContent = new Date().toLocaleDateString('en-US', { weekday: 'long', year: 'numeric', month: 'long', day: 'numeric' }) + ' · drag tiles to rearrange, or add your own.';

    ensureNew();
    render();

    // Pull the account's real requests, tasks and announcements, then redraw.
    Promise.all([loadRequests(), loadTasks(), loadAnnouncements()]).then(function (r) {
      DATA.requests = r[0]; DATA.tasks = r[1]; DATA.announcements = r[2];
      render();
    }).catch(function () { DATA.requests = DATA.requests || []; DATA.tasks = DATA.tasks || []; DATA.announcements = DATA.announcements || []; render(); });

    // A Supabase identity resolves after first paint — patch the greeting in place.
    document.addEventListener('lc-identity', function (e) {
      if (!useIdentity(e.detail)) return;
      if (fn) fn.textContent = DATA.user.first;
      var hn = document.querySelector('.hero-name'); if (hn) hn.textContent = 'Welcome back' + (DATA.user.first ? ', ' + DATA.user.first : '');
      var hs = document.querySelector('.hero-company .hc-sub'); if (hs && e.detail.dept) hs.textContent = DATA.user.dept;
      var hi = document.querySelector('.hero-photo-img'); if (hi) hi.remove();
      var hf = document.querySelector('.hero-photo-fallback'); if (hf) hf.textContent = DATA.user.avatar;
      var hp = document.querySelector('.hp-name'); if (hp) hp.textContent = DATA.user.first;
      var hr2 = document.querySelector('.hp-role'); if (hr2) hr2.textContent = DATA.user.role;
    });

    $('addBtn').addEventListener('click', openModal);
    $('wmClose').addEventListener('click', closeModal);
    $('wmOverlay').addEventListener('click', function (e) { if (e.target === $('wmOverlay')) closeModal(); });
    $('wmGrid').addEventListener('click', function (e) { var c = e.target.closest('.wm-card[data-add]'); if (c) addWidget(c.dataset.add); });
    $('resetBtn').addEventListener('click', function () {
      layout = { s1: DEFAULT.s1.slice(), s2: [], sizes: {} }; saveLayout(layout); render();
      if (window.showToast) showToast('Layout reset', 'Widget sizes and arrangement restored to default.', 'info');
    });
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') { closeModal(); closeSizePop(); closeBooking(); } });

    // workplace-service booking: open the modal from hub tiles / room+vehicle "Book"
    document.addEventListener('click', function (e) {
      var el = e.target.closest('[data-svc]'); if (!el || el.disabled) return;
      e.preventDefault();
      if (backendOn()) { openCatalogService(el.getAttribute('data-svc')); return; }
      openBooking(el.getAttribute('data-svc'), el.getAttribute('data-pick') || null);
    });
    $('bkClose').addEventListener('click', closeBooking);
    $('bkCancel').addEventListener('click', closeBooking);
    $('bkOverlay').addEventListener('click', function (e) { if (e.target === $('bkOverlay')) closeBooking(); });
    $('bkForm').addEventListener('submit', submitBooking);

    // size popover: chip click sets width; click outside closes
    $('sizeChips').addEventListener('click', function (e) {
      var chip = e.target.closest('.size-chip'); if (!chip || !sizePopTile) return;
      var id = sizePopTile.dataset.id, w = parseInt(chip.getAttribute('data-w'), 10);
      sizePopTile.style.setProperty('--w', w);
      setSize(id, w, getH(id));  // keep existing height mode
      Array.prototype.forEach.call($('sizeChips').children, function (c) { c.classList.toggle('active', c === chip); });
      sizeCharts(); fitHeights();
    });
    document.addEventListener('pointerdown', function (e) {
      if (!$('sizePop').contains(e.target) && !e.target.closest('.szbtn')) closeSizePop();
    });

    // reflow charts + masonry when the frame width changes (columns collapse etc.)
    window.addEventListener('resize', reflow);

    window.addEventListener('load', function () {
      setTimeout(function () { if (window.showToast) showToast('Welcome back' + (DATA.user.first ? ', ' + DATA.user.first : '') + '! 👋', 'Drag a tile’s corner to resize it across the 6 columns.', 'info'); }, 700);
    });
  }
  function closeSizePop() { var p = document.getElementById('sizePop'); if (p) p.classList.remove('show'); sizePopTile = null; }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
