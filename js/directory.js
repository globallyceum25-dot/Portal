/* ============================================================
   LYCEUM CONNECT — Employee Directory (Phase 5+)
   Modern card grid with staggered entrance, pointer-tracked
   spotlight hover, skeleton loading, animated count-up, chip
   filters, debounced search, grid/list views, windowed
   pagination and a spring slide-in detail drawer.

   Data sources, in order:
     1. Supabase `employees` (window.LCData) whenever the visitor
        has a real session — always used, even when the table is
        empty (renders the "No employees yet" empty state).
        Search/filter/paging run client-side over the live rows.
     2. The Go backend (GET /api/directory — server-side search/
        filter/paginate) when there is no Supabase session but the
        backend is reachable with a token.
     3. Otherwise an empty roster. No sample/demo people are ever
        generated in the browser.

   Avatars: an employee's own `photo_url` when present, else the
   gradient + initials avatar. No stock/placeholder photos.
   ============================================================ */
(function () {
  'use strict';

  var PAGE_SIZE = 12;
  var $ = function (id) { return document.getElementById(id); };
  var reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  var state = { q: '', dept: '', tag: '', page: 1, view: 'grid', grand: 0 };
  var useApi = false;
  var roster = null;      // client-side roster (live Supabase rows; [] when there is no data source)
  var lastResult = null;
  var searchTimer = null;

  /* ---------- boot ---------- */
  async function init() {
    wire();

    // 1. Live Supabase directory whenever the user has a real session —
    //    used as-is even when empty (that's an empty state, never demo data).
    var usedSupabase = false;
    try {
      if (window.LCData) {
        var d = await window.LCData.employees();
        if (d.source === 'supabase') {
          roster = (d.rows || []).map(normalizeEmp);
          usedSupabase = true;
        }
      }
    } catch (e) { /* no session / query error → try the backend */ }

    if (usedSupabase) {
      useApi = false;              // search/paging run client-side over the live roster
    } else {
      // 2. Go backend, if reachable with a token. 3. Otherwise nothing.
      try { useApi = !!(window.LC && LC.token() && await LC.health()); } catch (e) { useApi = false; }
      if (!useApi) roster = [];
    }
    await load(true);
  }

  // Shape a Supabase employees row like the local roster (derive initials, defaults).
  function normalizeEmp(e) {
    var parts = String(e.name || '').trim().split(/\s+/);
    var derived = ((parts[0] || '')[0] || '') + ((parts[parts.length - 1] || '')[0] || '');
    return {
      id: e.id, name: e.name, designation: e.designation, department: e.department,
      function: e.function, category: e.category, tags: e.tags || [],
      emp_code: e.emp_code, joining_date: e.joining_date, email: e.email, phone: e.phone,
      location: e.location, reports_to: e.reports_to,
      initials: (e.initials || derived || '?').toUpperCase(),
      hue: e.hue != null ? e.hue : 220, online: !!e.online,
      photo_url: e.photo_url || ''
    };
  }

  // Admin-only: create an employee in Supabase, then refresh the live roster.
  async function onAddEmployee() {
    var admin = false;
    try { admin = !!(window.LCData && await window.LCData.isAdmin()); } catch (e) { }
    if (!admin) { toast('Admins only — sign in with an admin account to add employees', 'error'); return; }

    var name = prompt('Full name:'); if (!name) return;
    var designation = (prompt('Designation:', '') || '').trim();
    var department = (prompt('Department:', '') || '').trim();
    var email = (prompt('Work email:', '') || '').trim();
    var senior = /manager|director|lead|head|chief|officer of|vp|president/i.test(designation);
    var category = designation ? (senior ? 'Management' : 'Non-Management') : '';
    // Only what the admin entered (plus an id) — no invented location,
    // manager, join date or employee code.
    var row = {
      id: 'emp_' + Date.now(), name: name.trim(), designation: designation, department: department,
      category: category, email: email,
      tags: category ? [category] : [], hue: Math.floor(Math.random() * 360), online: false
    };
    try {
      var res = await window.LCData.createEmployee(row);
      if (res.error) throw new Error(res.error.message);
      toast('Employee added — ' + row.name, 'success');
      var d = await window.LCData.employees();
      if (d.source === 'supabase') {
        roster = (d.rows || []).map(normalizeEmp);
        useApi = false; state.page = 1; load();
      }
    } catch (e) { toast('Add failed: ' + (e.message || e), 'error'); }
  }

  function wire() {
    var search = $('dirSearch');
    search.addEventListener('input', function () {
      $('dirSearchWrap').classList.toggle('has-text', !!search.value);
      clearTimeout(searchTimer);
      searchTimer = setTimeout(function () { state.q = search.value.trim(); state.page = 1; load(); }, 260);
    });
    $('dirSearchClear').addEventListener('click', function () {
      search.value = ''; state.q = ''; state.page = 1;
      $('dirSearchWrap').classList.remove('has-text'); load(); search.focus();
    });

    $('filterBtn').addEventListener('click', function () {
      var open = $('filtersPanel').classList.toggle('open');
      this.classList.toggle('active', open);
    });

    // Category / role chips inside the filters panel
    $('filtersPanel').addEventListener('click', function (e) {
      var chip = e.target.closest('.chip'); if (!chip) return;
      state.tag = chip.getAttribute('data-tag') || '';
      state.page = 1;
      syncTagChips();
      $('filterBtn').classList.toggle('has-filters', !!(state.tag || state.dept));
      load();
    });

    // Department chips
    $('deptChips').addEventListener('click', function (e) {
      var chip = e.target.closest('.chip'); if (!chip) return;
      state.dept = chip.getAttribute('data-dept') || '';
      state.page = 1;
      $('filterBtn').classList.toggle('has-filters', !!(state.tag || state.dept));
      load();
    });

    $('gridViewBtn').addEventListener('click', function () { setView('grid'); });
    $('listViewBtn').addEventListener('click', function () { setView('list'); });

    // Card / row click → drawer (event delegation)
    $('empGrid').addEventListener('click', onEmpClick);
    $('empList').addEventListener('click', onEmpClick);

    // Drawer close
    $('drawerClose').addEventListener('click', closeDrawer);
    $('drawerOverlay').addEventListener('click', closeDrawer);
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeDrawer(); });

    // Header actions
    $('addBtn').addEventListener('click', onAddEmployee);
    $('importBtn').addEventListener('click', function () { toast('Import flow — connect your HRIS to sync', 'info'); });
  }

  function syncTagChips() {
    Array.prototype.forEach.call($('filtersPanel').querySelectorAll('.chip'), function (c) {
      c.classList.toggle('active', (c.getAttribute('data-tag') || '') === state.tag);
    });
  }

  function setView(v) {
    if (state.view === v) return;
    state.view = v;
    $('gridViewBtn').classList.toggle('active', v === 'grid');
    $('listViewBtn').classList.toggle('active', v === 'list');
    render(lastResult);
  }

  /* ---------- data ---------- */
  async function load(initial) {
    showSkeleton();
    var res;
    try {
      res = useApi ? await fetchApi() : queryLocal();
    } catch (e) {
      // API failed mid-session → fall back to whatever real roster we hold
      // (none when the backend was the only source → empty state).
      roster = roster || [];
      useApi = false;
      res = queryLocal();
    }
    lastResult = res;
    if (initial || state.grand !== res.grand_total) {
      countUp($('empCount'), res.grand_total);
      state.grand = res.grand_total;
    }
    renderDeptChips(res.departments);
    render(res);
  }

  function fetchApi() {
    var qs = new URLSearchParams({ q: state.q, dept: state.dept, tag: state.tag, page: state.page, page_size: PAGE_SIZE });
    return LC.get('/api/directory?' + qs.toString());
  }

  function queryLocal() {
    var term = state.q.toLowerCase();
    // Real rows can have empty columns — keep them out of search text / chip labels.
    var deptOf = function (e) { return e.department || 'Unassigned'; };
    var searched = roster.filter(function (e) {
      if (term && [e.name, e.designation, e.department, e.emp_code, e.email].filter(Boolean).join(' ').toLowerCase().indexOf(term) === -1) return false;
      if (state.tag && (e.tags || []).indexOf(state.tag) === -1) return false;
      return true;
    });
    var deptCount = {};
    searched.forEach(function (e) { var k = deptOf(e); deptCount[k] = (deptCount[k] || 0) + 1; });
    var matched = searched.filter(function (e) { return !state.dept || deptOf(e) === state.dept; });
    var total = matched.length;
    var pages = Math.max(1, Math.ceil(total / PAGE_SIZE));
    var start = (state.page - 1) * PAGE_SIZE;
    var facets = Object.keys(deptCount).map(function (k) { return { label: k, count: deptCount[k] }; })
      .sort(function (a, b) { return b.count - a.count || a.label.localeCompare(b.label); });
    return {
      employees: matched.slice(start, start + PAGE_SIZE),
      total: total, grand_total: roster.length, page: state.page, page_size: PAGE_SIZE, pages: pages, departments: facets
    };
  }

  /* ---------- render ---------- */
  function showSkeleton() {
    if (state.view === 'list') { return; }
    var grid = $('empGrid');
    grid.style.display = 'grid';
    $('empList').style.display = 'none';
    $('empEmpty').style.display = 'none';
    $('dirPager').style.display = 'none';
    var cards = '';
    for (var i = 0; i < PAGE_SIZE; i++) {
      cards += '<div class="skel-card">' +
        '<div style="display:flex;gap:12px;align-items:center;margin-bottom:14px">' +
        '<div class="skel" style="width:46px;height:46px;border-radius:14px"></div>' +
        '<div style="flex:1"><div class="skel" style="height:12px;width:70%;margin-bottom:7px"></div><div class="skel" style="height:10px;width:45%"></div></div></div>' +
        '<div class="skel" style="height:20px;width:60%;margin-bottom:14px;border-radius:999px"></div>' +
        '<div class="skel" style="height:11px;width:80%;margin-bottom:7px"></div>' +
        '<div class="skel" style="height:11px;width:65%"></div></div>';
    }
    grid.innerHTML = cards;
  }

  // Role chips come from the tags on real records (Category chips are fixed).
  var knownRoles = {};
  function renderRoleChips(res) {
    var row = $('roleChips'); if (!row) return;
    var before = Object.keys(knownRoles).length;
    (roster || res.employees || []).forEach(function (e) {
      (e.tags || []).forEach(function (t) { if (t && t !== 'Management' && t !== 'Non-Management') knownRoles[t] = 1; });
    });
    var roles = Object.keys(knownRoles).sort();
    if (roles.length === before && row.querySelector('.chip, [data-none]')) return;
    row.innerHTML = '<span class="filters-label">Role</span>' + (roles.length
      ? roles.map(function (t) { return '<button class="chip" data-tag="' + esc(t) + '">' + esc(t) + '</button>'; }).join('')
      : '<span class="filters-label" style="text-transform:none;font-weight:500" data-none>No roles yet</span>');
    syncTagChips();
  }

  function render(res) {
    if (!res) return;
    renderRoleChips(res);
    var empty = res.employees.length === 0;
    if (empty) renderEmpty(!res.grand_total);
    $('empEmpty').style.display = empty ? 'block' : 'none';
    $('empGrid').style.display = (!empty && state.view === 'grid') ? 'grid' : 'none';
    $('empList').style.display = (!empty && state.view === 'list') ? 'block' : 'none';

    if (!empty) {
      if (state.view === 'grid') $('empGrid').innerHTML = res.employees.map(cardHTML).join('');
      else $('empList').innerHTML = res.employees.map(rowHTML).join('');
    }
    renderPager(res);
  }

  // Two flavours of empty: no employees exist at all vs. nothing matches the filters.
  function renderEmpty(noEmployees) {
    var title = noEmployees ? 'No employees yet' : 'No employees found';
    var hint = noEmployees
      ? 'Employee records will appear here once they are added. Admins can use <b>Add New Employee</b> to create the first one.'
      : 'Try a different search term or clear the filters.';
    $('empEmpty').innerHTML =
      '<div class="em-emoji">' + (noEmployees ? '👥' : '🔍') + '</div>' +
      '<div style="font-weight:700; color:var(--text-primary); margin-bottom:4px">' + title + '</div>' +
      '<div>' + hint + '</div>';
  }

  function avatarStyle(e) {
    var h = e.hue != null ? e.hue : 220;
    return 'background:linear-gradient(140deg, hsl(' + h + ',68%,58%), hsl(' + ((h + 40) % 360) + ',66%,46%))';
  }
  // Real photos only: the employee's own photo_url when present; otherwise no
  // <img>, so the gradient + initials avatar shows. A broken URL removes itself.
  function photoImg(e) {
    return e.photo_url ? '<img class="av-photo" src="' + esc(e.photo_url) + '" alt="" onerror="this.remove()">' : '';
  }

  function tagClass(t) {
    if (t === 'Management') return 'mgmt';
    if (t === 'Non-Management') return 'nonmgmt';
    return 'role';
  }

  function cardHTML(e, i) {
    var tags = e.tags.map(function (t) { return '<span class="emp-tag ' + tagClass(t) + '">' + esc(t) + '</span>'; }).join('');
    var online = e.online ? '<span class="emp-online"></span>' : '';
    return '' +
      '<div class="emp-card" data-id="' + esc(e.id) + '" style="--i:' + i + '">' +
        '<div class="emp-top">' +
          '<div class="emp-avatar" style="' + avatarStyle(e) + '"><span class="ring"></span>' + esc(e.initials) + photoImg(e) + online + '</div>' +
          '<div class="emp-idcol"><div class="emp-name">' + esc(e.name) + '</div><div class="emp-role">' + esc(e.designation) + '</div></div>' +
          '<div class="emp-menu" data-menu="1">' +
            '<svg width="16" height="16" viewBox="0 0 24 24" fill="currentColor"><circle cx="5" cy="12" r="1.7"/><circle cx="12" cy="12" r="1.7"/><circle cx="19" cy="12" r="1.7"/></svg>' +
          '</div>' +
        '</div>' +
        '<div class="emp-tags">' + tags + '</div>' +
        '<div class="emp-meta">' +
          '<div class="emp-meta-row"><svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 10h18"/></svg> Emp Code: <b>' + esc(e.emp_code) + '</b></div>' +
          '<div class="emp-meta-row"><svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="3" y="4" width="18" height="18" rx="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/></svg> Joining Date: <b>' + esc(e.joining_date) + '</b></div>' +
        '</div>' +
      '</div>';
  }

  function rowHTML(e, i) {
    return '' +
      '<div class="emp-row" data-id="' + esc(e.id) + '" style="--i:' + i + '">' +
        '<div class="who"><div class="emp-avatar" style="' + avatarStyle(e) + '">' + esc(e.initials) + photoImg(e) + '</div>' +
          '<div><div class="rn">' + esc(e.name) + '</div><div class="rr">' + esc(e.designation) + '</div></div></div>' +
        '<div class="col-hide">' + esc(e.department) + '</div>' +
        '<div class="col-hide">' + esc(e.emp_code) + '</div>' +
        '<div class="col-hide" style="text-align:right">' + esc(e.joining_date) + '</div>' +
      '</div>';
  }

  function renderDeptChips(facets) {
    var total = facets.reduce(function (a, f) { return a + f.count; }, 0);
    var html = '<button class="chip' + (state.dept === '' ? ' active' : '') + '" data-dept="">All <span class="chip-count">' + total + '</span></button>';
    html += facets.map(function (f) {
      return '<button class="chip' + (state.dept === f.label ? ' active' : '') + '" data-dept="' + esc(f.label) + '">' +
        esc(f.label) + ' <span class="chip-count">' + f.count + '</span></button>';
    }).join('');
    $('deptChips').innerHTML = html;
  }

  function renderPager(res) {
    var pager = $('dirPager');
    if (res.total === 0) { pager.style.display = 'none'; return; }
    pager.style.display = 'flex';
    var from = (res.page - 1) * res.page_size + 1;
    var to = Math.min(res.page * res.page_size, res.total);
    $('pagerInfo').textContent = 'Showing ' + from + '–' + to + ' of ' + res.total + ' employees';

    var btns = '';
    btns += pbtn('‹ Previous', res.page - 1, res.page <= 1, false, 'prev');
    windowPages(res.page, res.pages).forEach(function (p) {
      if (p === '…') btns += '<span class="page-ellipsis">…</span>';
      else btns += pbtn(String(p), p, false, p === res.page, 'num');
    });
    btns += pbtn('Next ›', res.page + 1, res.page >= res.pages, false, 'next');
    $('pagerBtns').innerHTML = btns;
    Array.prototype.forEach.call($('pagerBtns').querySelectorAll('.page-btn'), function (b) {
      b.addEventListener('click', function () {
        var p = parseInt(b.getAttribute('data-p'), 10);
        if (!isNaN(p) && p !== state.page) { state.page = p; load(); scrollTop(); }
      });
    });
  }

  function pbtn(label, p, disabled, active, kind) {
    return '<button class="page-btn' + (active ? ' active' : '') + '" data-p="' + p + '"' + (disabled ? ' disabled' : '') + '>' + label + '</button>';
  }

  function windowPages(cur, total) {
    var out = [];
    if (total <= 7) { for (var i = 1; i <= total; i++) out.push(i); return out; }
    out.push(1);
    var start = Math.max(2, cur - 1), end = Math.min(total - 1, cur + 1);
    if (start > 2) out.push('…');
    for (var j = start; j <= end; j++) out.push(j);
    if (end < total - 1) out.push('…');
    out.push(total);
    return out;
  }

  function scrollTop() {
    var m = document.querySelector('.page-content');
    if (m) m.scrollIntoView({ behavior: reduceMotion ? 'auto' : 'smooth', block: 'start' });
  }

  /* ---------- interactions ---------- */
  function onEmpClick(e) {
    var el = e.target.closest('[data-id]'); if (!el) return;
    var id = el.getAttribute('data-id');
    // The "⋯" menu opens the quick-peek drawer; clicking the card opens the
    // full per-employee dashboard.
    if (e.target.closest('[data-menu]')) {
      var emp = (lastResult.employees || []).find(function (x) { return x.id === id; });
      if (emp) openDrawer(emp);
      return;
    }
    location.href = 'employee.html?id=' + encodeURIComponent(id);
  }

  function openDrawer(e) {
    $('dwAvatar').innerHTML = esc(e.initials) + photoImg(e);
    $('dwAvatar').setAttribute('style', avatarStyle(e));
    $('dwName').textContent = e.name;
    $('dwRole').textContent = e.designation;
    $('dwBadges').innerHTML = e.tags.map(function (t) { return '<span class="emp-tag ' + tagClass(t) + '">' + esc(t) + '</span>'; }).join('');
    var fields = [
      ['Employee ID', e.emp_code], ['Joining Date', e.joining_date],
      ['Department', e.department], ['Function', e.function],
      ['Category', e.category], ['Location', e.location],
      ['Reports To', e.reports_to], ['Status', e.online ? 'Online now' : 'Offline'],
      ['Email', e.email, true], ['Phone', e.phone, true]
    ];
    $('dwFields').innerHTML = fields.map(function (f) {
      return '<div' + (f[2] ? ' class="df-full"' : '') + '><div class="df-label">' + esc(f[0]) + '</div><div class="df-value">' + esc(f[1] || '—') + '</div></div>';
    }).join('');
    $('dwEmail').setAttribute('href', 'mailto:' + (e.email || ''));
    $('dwChat').onclick = function () { toast('Opening chat with ' + e.name.split(' ')[0] + '…', 'success'); };

    $('drawerOverlay').classList.add('open');
    $('empDrawer').classList.add('open');
    $('empDrawer').setAttribute('aria-hidden', 'false');
  }

  function closeDrawer() {
    $('drawerOverlay').classList.remove('open');
    $('empDrawer').classList.remove('open');
    $('empDrawer').setAttribute('aria-hidden', 'true');
  }

  /* ---------- pointer-tracked spotlight ---------- */
  if (!reduceMotion) {
    document.addEventListener('pointermove', function (e) {
      var card = e.target.closest && e.target.closest('.emp-card');
      if (!card) return;
      var r = card.getBoundingClientRect();
      card.style.setProperty('--mx', (e.clientX - r.left) + 'px');
      card.style.setProperty('--my', (e.clientY - r.top) + 'px');
    }, { passive: true });
  }

  /* ---------- count-up ---------- */
  function countUp(el, target) {
    if (reduceMotion) { el.textContent = target; return; }
    var start = parseInt(el.textContent, 10) || 0;
    var t0 = performance.now(), dur = 700;
    function step(now) {
      var k = Math.min(1, (now - t0) / dur);
      var val = Math.round(start + (target - start) * (1 - Math.pow(1 - k, 3)));
      el.textContent = val;
      if (k < 1) requestAnimationFrame(step);
    }
    requestAnimationFrame(step);
  }

  /* ---------- toast (uses portal container) ---------- */
  function toast(msg, kind) {
    var c = $('toastContainer'); if (!c) { console.log(msg); return; }
    var t = document.createElement('div');
    t.className = 'toast toast-' + (kind || 'info');
    t.textContent = msg;
    t.style.cssText = 'background:var(--surface-raised);border:1px solid var(--border);color:var(--text-primary);padding:12px 16px;border-radius:12px;box-shadow:var(--shadow-lg);margin-top:8px;font-size:13px;font-weight:500;animation:empIn .3s ease both';
    c.appendChild(t);
    setTimeout(function () { t.style.opacity = '0'; t.style.transition = 'opacity .3s'; setTimeout(function () { t.remove(); }, 300); }, 2600);
  }

  function esc(s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'); }

  if (document.readyState !== 'loading') init();
  else document.addEventListener('DOMContentLoaded', init);
})();
