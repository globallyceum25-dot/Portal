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

   Only fields on the record are shown (identity, contact, role,
   tenure from the real joining date). Performance, attendance,
   appraisal, schedule and task widgets were sample data generated
   from a hash of the id and have been removed until those systems
   are connected.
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
      reports_to: e.reports_to || '', company: e.company || '',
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

  /* ---------- render (real record fields only) ---------- */
  function render(emp) {
    document.getElementById('crumbName').textContent = emp.name;
    document.title = emp.name + ' — Lyceum Connect';
    emp._co = companyFor(emp);
    var av = avatarStyle(emp);
    var grid = document.getElementById('dashGrid');
    var i = 0, html = '';

    html += '' +
      '<div class="hero col-4" style="--i:' + (i++) + '">' +
        '<div class="hero-bg" style="' + av + '">' + heroPhoto(emp) + '</div>' +
        '<div class="hero-mark"><span>' + esc(emp.initials) + '</span></div>' +
        (emp.online ? '<div class="hero-chip"><span class="dot"></span> Online</div>' : emp.location ? '<div class="hero-chip" style="background:rgba(255,255,255,.14)">' + esc(emp.location) + '</div>' : '') +
        '<div class="hero-info"><div class="hero-name">' + esc(emp.name) + '</div><div class="hero-role">' + esc(emp.designation) + '</div>' +
          (emp._co ? '<div class="hero-company">' + coTile(emp._co) + '<span class="co-cname">' + esc(tcase(emp._co.name)) + '</span></div>' : '') +
        '</div>' +
      '</div>';
    html += widget('col-8', i++, detailsHTML(emp), 'Details', '');
    html += widget('col-12', i++,
      '<div style="text-align:center;padding:28px 12px;color:var(--text-secondary);font-size:13px">' +
        '<div style="font-size:28px;margin-bottom:8px">📊</div>' +
        '<div style="font-weight:700;color:var(--text-primary);margin-bottom:4px">No performance or attendance data yet</div>' +
        'Attendance, performance, appraisal and task data will appear here once those HR systems are connected.' +
      '</div>', 'Activity', '');

    grid.innerHTML = html;
    document.getElementById('dashLoading').style.display = 'none';
    grid.style.display = 'grid';
    wireInteractions(emp);
  }

  function widget(cls, i, body, title, sub) {
    return '<div class="w ' + cls + '" style="--i:' + i + '">' +
      (title ? '<div class="w-title">' + esc(title) + (sub ? '<span class="w-sub">' + esc(sub) + '</span>' : '') + '</div>' : '') +
      '<div style="margin-top:' + (title ? '14px' : '0') + '">' + body + '</div></div>';
  }

  function kv(label, value) {
    return value ? '<div class="kv"><span>' + esc(label) + '</span><b>' + esc(value) + '</b></div>' : '';
  }

  function tenureText(joining) {
    if (!joining) return '';
    var t = tenure(joining);
    if (!t.totalMonths) return '';
    var parts = [];
    if (t.years) parts.push(t.years + (t.years === 1 ? ' year' : ' years'));
    if (t.months) parts.push(t.months + (t.months === 1 ? ' month' : ' months'));
    return parts.join(', ');
  }

  function detailsHTML(emp) {
    var co = emp._co;
    var sections = [];
    var job = kv('Designation', emp.designation) + kv('Department', emp.department) + kv('Function', emp.function) +
      kv('Category', emp.category) + kv('Reports to', emp.reports_to) + kv('Employee code', emp.emp_code) +
      kv('Joining date', emp.joining_date) + kv('Tenure', tenureText(emp.joining_date));
    sections.push(['Employment', job]);
    var contact = '';
    if (emp.email) contact += '<div class="kv"><span>Email</span><b><a href="mailto:' + esc(emp.email) + '" style="color:var(--primary);text-decoration:none">' + esc(emp.email) + '</a></b></div>';
    contact += kv('Phone', emp.phone) + kv('Location', emp.location);
    sections.push(['Contact', contact]);
    if (co) {
      sections.push(['Company',
        '<div class="co-detail">' + coTile(co, 'cd') + '<div><div class="co-name2">' + esc(tcase(co.name)) + '</div><div class="co-sector2">' + esc(co.sector) + '</div></div></div>' +
        kv('Sector', co.sector) + kv('Holding company', co.holding ? tcase(co.holding) : '') +
        (co.website ? '<div class="kv"><span>Website</span><b><a href="' + esc(co.website) + '" target="_blank" rel="noopener" style="color:var(--primary);text-decoration:none">Visit ↗</a></b></div>' : '')
      ]);
    }
    return sections.map(function (it, idx) {
      var body = it[1] || '<div style="font-size:12.5px;color:var(--text-tertiary)">Nothing on record.</div>';
      return '<div class="acc-item' + (idx < 2 ? ' open' : '') + '">' +
        '<div class="acc-head" data-acc>' + esc(it[0]) + '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="6 9 12 15 18 9"/></svg></div>' +
        '<div class="acc-body"><div class="acc-inner">' + body + '</div></div></div>';
    }).join('');
  }

  function wireInteractions(emp) {
    document.querySelectorAll('[data-acc]').forEach(function (h) {
      h.addEventListener('click', function () { this.parentElement.classList.toggle('open'); });
    });
    var msg = document.getElementById('msgBtn'), edit = document.getElementById('editBtn');
    if (msg) {
      if (emp.email) msg.addEventListener('click', function () { location.href = 'mailto:' + emp.email; });
      else msg.style.display = 'none';
    }
    if (edit) edit.addEventListener('click', function () { toast('Edit profile — coming soon', 'info'); });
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
  // The record's own company (matched by name against the hierarchy data).
  // Never assigned at random — no company field → no company shown.
  function companyFor(emp) {
    var want = String(emp.company || '').trim().toLowerCase();
    if (!want) return null;
    var list = companies();
    for (var k = 0; k < list.length; k++) if (list[k].name.toLowerCase() === want) return list[k];
    return { name: emp.company, logo: '', sector: '', holding: '', website: '' };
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
  function toast(msg, kind) {
    var c = document.getElementById('toastContainer'); if (!c) return;
    var t = document.createElement('div');
    t.textContent = msg;
    t.style.cssText = 'background:var(--surface-raised);border:1px solid var(--border);color:var(--text-primary);padding:12px 16px;border-radius:12px;box-shadow:var(--shadow-lg);margin-top:8px;font-size:13px;font-weight:500;animation:wIn .3s ease both';
    c.appendChild(t);
    setTimeout(function () { t.style.opacity = '0'; t.style.transition = 'opacity .3s'; setTimeout(function () { t.remove(); }, 300); }, 2400);
  }
  function esc(s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'); }

  if (document.readyState !== 'loading') init();
  else document.addEventListener('DOMContentLoaded', init);
})();
