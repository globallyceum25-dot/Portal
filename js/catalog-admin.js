/* ============================================================
   LYCEUM CONNECT — Service Catalog Admin
   Catalog managers (service_catalog.create/update/delete) maintain the
   catalog here: services, categories, who may request, approval chains,
   fulfilment and SLAs, and each service's request form (a no-code
   builder with live preview, drafts, publishing and version history).
   The backend checks every change (docs/SERVICE_CATALOG.md).
   ============================================================ */
(function () {
  'use strict';

  var root = document.getElementById('caRoot');
  var NO_ANSWER = { section: 1, info: 1 };
  var CHOICE = { select: 1, radio: 1, multiselect: 1, checkboxes: 1 };
  var OP_LABEL = { equals: 'is', not_equals: 'is not', in: 'is one of', not_in: 'is not one of', gt: 'is more than', gte: 'is at least',
    lt: 'is less than', lte: 'is at most', filled: 'is answered', empty: 'is not answered', contains: 'includes' };
  var APPROVER = { line_manager: 'Line manager', role: 'Role', user: 'Named person' };
  var STATUS_CHIP = { published: 'good', draft: 'info', retired: 'warn' };

  var S = {
    me: null, companies: [], categories: [], services: [], roles: [], types: [], ops: [], exts: [], maxMB: 25, maxFields: 60,
    drafts: {}, // service id → true when it has unpublished form changes
    filter: { q: '', status: '', company: '', vis: '' },
  };
  var E = null; // the open editor

  // ---- helpers -------------------------------------------------------------------
  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }
  function toast(t, m, type) { if (window.showToast) window.showToast(t, m || '', type || 'success'); }
  function can(k, min) { return !!(window.LC && LC.can(k, min)); }
  function chip(t, k) { return '<span class="ac-chip ' + (k || '') + '">' + esc(t) + '</span>'; }
  function clone(x) { return JSON.parse(JSON.stringify(x)); }
  function myTenant() { return (S.me && S.me.user && S.me.user.tenant_id) || ''; }
  function groupAdmin() { return can('service_catalog.create', 'group') || can('service_catalog.update', 'group'); }
  function companyName(id) {
    if (!id || id === 'lgh') return 'Group-wide';
    var c = S.companies.find(function (x) { return x.id === id; });
    return c ? c.name : id;
  }
  function catOf(id) { return S.categories.find(function (c) { return c.id === id; }); }
  function slug(s, sep) {
    return String(s || '').toLowerCase().replace(/[^a-z0-9]+/g, sep).replace(new RegExp('^\\' + sep + '+|\\' + sep + '+$', 'g'), '');
  }
  function keyFrom(label) {
    var k = slug(label, '_').slice(0, 40);
    if (!/^[a-z]/.test(k)) k = 'q_' + k;
    return k.replace(/_+$/, '').slice(0, 40) || 'question';
  }
  function fmtHours(h) {
    if (!h) return '—';
    if (h % 24 === 0) return (h / 24) + (h === 24 ? ' day' : ' days');
    return h + (h === 1 ? ' hour' : ' hours');
  }
  function typeLabel(t) {
    var x = S.types.find(function (y) { return (y.Type || y.type) === t; });
    return x ? (x.Label || x.label) : t;
  }
  function confirmBox(title, text, okLabel, danger) {
    return new Promise(function (resolve) {
      var d = document.createElement('div');
      d.className = 'ca-dialog';
      d.innerHTML = '<div role="alertdialog" aria-modal="true" aria-labelledby="caDlgT"><h3 id="caDlgT">' + esc(title) + '</h3><p>' + esc(text) + '</p>' +
        '<div class="acts"><button class="btn btn-ghost" type="button" data-n>Cancel</button><button class="btn ' + (danger ? 'btn-danger' : 'btn-primary') +
        '" type="button" data-y>' + esc(okLabel || 'OK') + '</button></div></div>';
      function done(v) { d.remove(); document.removeEventListener('keydown', key); resolve(v); }
      function key(e) { if (e.key === 'Escape') done(false); }
      d.querySelector('[data-n]').onclick = function () { done(false); };
      d.querySelector('[data-y]').onclick = function () { done(true); };
      document.addEventListener('keydown', key);
      document.body.appendChild(d);
      d.querySelector('[data-y]').focus();
    });
  }
  function apiErr(err) { return (err && err.message) || 'Something went wrong.'; }

  // LC.put/post/del throw Error(message) — we also want the per-field list,
  // so call fetch directly for saves.
  function send(method, path, body) {
    return fetch(LC.base + path, {
      method: method,
      headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + LC.token() },
      body: body ? JSON.stringify(body) : undefined,
    }).then(function (r) {
      return r.text().then(function (t) {
        var d = {};
        try { d = t ? JSON.parse(t) : {}; } catch (e) {}
        if (!r.ok) {
          var err = new Error((d && d.error) || r.statusText);
          err.status = r.status; err.fields = (d && d.fields) || [];
          throw err;
        }
        return d;
      });
    });
  }

  // ---- loading ---------------------------------------------------------------------
  function loadAll() {
    return Promise.all([
      LC.get('/api/admin/catalog/services'),
      LC.get('/api/companies').catch(function () { return { companies: [] }; }),
      LC.get('/api/catalog/field-types'),
      can('roles.view') ? LC.get('/api/admin/roles').catch(function () { return { roles: [] }; }) : Promise.resolve({ roles: [] }),
    ]).then(function (r) {
      S.services = r[0].services || [];
      S.categories = r[0].categories || [];
      S.companies = r[1].companies || [];
      S.types = r[2].types || [];
      S.ops = r[2].operators || [];
      S.exts = r[2].extensions || [];
      S.maxMB = r[2].max_file_mb || 25;
      S.maxFields = r[2].max_fields || 60;
      S.roles = r[3].roles || [];
      renderList();
      scanDrafts();
    });
  }

  // Find which services have unpublished form changes, a few at a time (the
  // API is rate-limited).
  var scanning = false;
  function scanDrafts() {
    if (scanning) return;
    scanning = true;
    var ids = S.services.filter(function (s) { return s.kind !== 'link'; }).map(function (s) { return s.id; });
    var i = 0;
    (function next() {
      if (i >= ids.length) { scanning = false; return; }
      var id = ids[i++];
      LC.get('/api/admin/catalog/services/' + encodeURIComponent(id)).then(function (v) {
        var had = !!S.drafts[id];
        S.drafts[id] = !!v.draft;
        if (had !== S.drafts[id]) markDraft(id);
        setTimeout(next, 150);
      }, function (e) {
        if (e && e.status === 429) i--; // rate-limited: try the same one again
        setTimeout(next, e && e.status === 429 ? 1500 : 150);
      });
    })();
  }
  function markDraft(id) {
    var row = root.querySelector('.ca-row[data-id="' + CSS.escape(id) + '"] .draftchip');
    if (row) row.hidden = !S.drafts[id];
  }

  // ---- visibility ---------------------------------------------------------------------
  // "Everyone" changes the item itself; "company" hides a group-wide item for the
  // admin's own company. Hiding a category hides every service in it; showing it
  // again brings them back with their own settings.
  function companyAdminOnly() { return !groupAdmin() && myTenant() && myTenant() !== 'lgh'; }
  function hiddenForMe(x) { return (x.hidden_for || []).indexOf(myTenant()) >= 0; }
  function catHiddenState(c) {
    if (!c) return '';
    if (c.hidden) return 'everyone';
    if (hiddenForMe(c)) return 'company';
    return '';
  }
  function svcHiddenState(s) {
    if (s.hidden) return 'everyone';
    if (hiddenForMe(s)) return 'company';
    return '';
  }
  // Which visibility the current admin can change for an item owned by tenant.
  function visScope(owner) {
    owner = owner || 'lgh';
    if (owner === 'lgh') {
      if (groupAdmin()) return 'everyone';
      return companyAdminOnly() && can('service_catalog.update') ? 'company' : '';
    }
    return can('service_catalog.update') && (groupAdmin() || owner === myTenant()) ? 'everyone' : '';
  }
  // Is the item hidden at the level this admin controls?
  function hiddenAt(x, scope) { return scope === 'company' ? hiddenForMe(x) : !!x.hidden; }
  // A service is shown to requesters (in this admin's company) only when it,
  // and its category, are shown.
  function effectivelyShown(s) {
    return !svcHiddenState(s) && !catHiddenState(catOf(s.category));
  }
  function visSwitch(kind, id, scope, hidden, label) {
    if (!scope) return '';
    var what = scope === 'company' ? ' in your company' : ' for everyone';
    return '<button type="button" class="ca-vis" role="switch" aria-checked="' + (!hidden) + '" data-vis="' + kind + '" data-id="' + esc(id) +
      '" data-scope="' + scope + '" title="' + esc((hidden ? 'Show ' : 'Hide ') + label + what) + '" aria-label="' + esc(label + ' visible' + what) + '">' +
      '<span class="knob" aria-hidden="true"></span>' + (hidden ? 'Hidden' : 'Visible') + (scope === 'company' ? ' · my company' : '') + '</button>';
  }
  function setVisibility(kind, id, scope, hide) {
    var path = '/api/admin/catalog/' + (kind === 'cat' ? 'categories/' : 'services/') + encodeURIComponent(id) + '/visibility';
    return send('POST', path, { hidden: hide, scope: scope }).then(function (out) {
      var list = kind === 'cat' ? S.categories : S.services;
      var i = list.findIndex(function (x) { return x.id === id; });
      if (i >= 0) { list[i].hidden = out.hidden; list[i].hidden_for = out.hidden_for; }
      renderList();
      var name = (list[i] || {}).name || id;
      var n = kind === 'cat' ? S.services.filter(function (x) { return x.category === id; }).length : 0;
      toast(hide ? 'Hidden' : 'Visible again', kind === 'cat'
        ? '“' + name + '” and its ' + n + ' service' + (n === 1 ? '' : 's') + (hide ? ' are no longer shown' : ' are shown again') + (scope === 'company' ? ' in your company.' : '.')
        : '“' + name + '” is ' + (hide ? 'no longer shown' : 'shown again') + (scope === 'company' ? ' in your company.' : '.'));
    }, function (e) { toast('Not changed', apiErr(e), 'error'); });
  }
  function onVisClick(btn) {
    var kind = btn.getAttribute('data-vis'), id = btn.getAttribute('data-id'), scope = btn.getAttribute('data-scope');
    var hide = btn.getAttribute('aria-checked') === 'true';
    if (kind === 'cat' && hide) {
      var c = catOf(id) || {};
      var n = S.services.filter(function (x) { return x.category === id; }).length;
      return confirmBox('Hide “' + (c.name || id) + '”?',
        'Its ' + n + ' service' + (n === 1 ? '' : 's') + ' will disappear from the catalog' + (scope === 'company' ? ' in your company' : ' for everyone') +
        ' and can’t be requested. Requests already made are not affected. Showing the category again brings each service back with its own setting.',
        'Hide category', true).then(function (ok) { if (ok) setVisibility(kind, id, scope, true); });
    }
    btn.disabled = true;
    setVisibility(kind, id, scope, hide);
  }

  // ---- collapsible groups -------------------------------------------------------------
  // Which categories are collapsed, remembered per browser.
  var COLLAPSE_KEY = 'lc-catadmin-collapsed';
  var collapsed = (function () {
    try { return JSON.parse(localStorage.getItem(COLLAPSE_KEY) || '{}') || {}; } catch (e) { return {}; }
  })();
  function saveCollapsed() { try { localStorage.setItem(COLLAPSE_KEY, JSON.stringify(collapsed)); } catch (e) {} }
  // While searching or filtering, every group with matches is open.
  function filtering() { var f = S.filter; return !!(f.q.trim() || f.status || f.company || f.vis); }
  function setGroupOpen(grp, open) {
    var id = grp.getAttribute('data-cat');
    grp.classList.toggle('is-collapsed', !open);
    var btn = grp.querySelector('.ca-grp-toggle');
    if (btn) btn.setAttribute('aria-expanded', String(open));
    var body = grp.querySelector('.ca-grp-body');
    if (body) body.hidden = !open;
    if (!filtering()) { if (open) delete collapsed[id]; else collapsed[id] = 1; saveCollapsed(); }
  }

  // ---- list --------------------------------------------------------------------------
  function renderList() {
    var f = S.filter;
    var q = f.q.trim().toLowerCase();
    var list = S.services.filter(function (s) {
      var st = s.status || 'published';
      if (f.status && st !== f.status) return false;
      if (f.company === 'group' && s.tenant_id !== 'lgh') return false;
      if (f.company && f.company !== 'group' && s.tenant_id !== f.company) return false;
      if (f.vis === 'shown' && !effectivelyShown(s)) return false;
      if (f.vis === 'hidden' && effectivelyShown(s)) return false;
      if (!q) return true;
      return [s.name, s.id, s.summary, s.department, (s.keywords || []).join(' ')].join(' ').toLowerCase().indexOf(q) >= 0;
    });
    var companies = {};
    S.services.forEach(function (s) { if (s.tenant_id && s.tenant_id !== 'lgh') companies[s.tenant_id] = 1; });
    var counts = { published: 0, draft: 0, retired: 0 };
    S.services.forEach(function (s) { counts[s.status || 'published']++; });
    var hiddenCount = S.services.filter(function (s) { return !effectivelyShown(s); }).length;

    var html = '<div class="ac-stats">' +
      '<div class="ac-stat"><b>' + counts.published + '</b><span>Published</span></div>' +
      '<div class="ac-stat"><b>' + counts.draft + '</b><span>Drafts</span></div>' +
      '<div class="ac-stat"><b>' + counts.retired + '</b><span>Retired</span></div>' +
      '<div class="ac-stat"><b>' + hiddenCount + '</b><span>Hidden' + (companyAdminOnly() ? ' in your company' : '') + '</span></div>' +
      '<div class="ac-stat"><b>' + S.categories.length + '</b><span>Categories</span></div></div>' +
      '<section class="ac-panel"><div class="ac-toolbar">' +
        '<label class="sr-only" for="caQ">Search services</label>' +
        '<input class="form-control" id="caQ" placeholder="Search name, id, department, keyword" value="' + esc(f.q) + '">' +
        '<label class="sr-only" for="caSt">Status</label>' +
        '<select class="form-control form-select" id="caSt" style="max-width:160px">' +
          [['', 'All statuses'], ['published', 'Published'], ['draft', 'Draft'], ['retired', 'Retired']].map(function (o) {
            return '<option value="' + o[0] + '"' + (o[0] === f.status ? ' selected' : '') + '>' + o[1] + '</option>'; }).join('') + '</select>' +
        '<label class="sr-only" for="caCo">Company</label>' +
        '<select class="form-control form-select" id="caCo" style="max-width:220px"><option value="">All companies</option><option value="group"' +
          (f.company === 'group' ? ' selected' : '') + '>Group-wide only</option>' +
          Object.keys(companies).map(function (id) { return '<option value="' + esc(id) + '"' + (f.company === id ? ' selected' : '') + '>' + esc(companyName(id)) + '</option>'; }).join('') +
        '</select>' +
        '<label class="sr-only" for="caVis">Visibility</label>' +
        '<select class="form-control form-select" id="caVis" style="max-width:170px">' +
          [['', 'Any visibility'], ['shown', 'Visible'], ['hidden', 'Hidden']].map(function (o) {
            return '<option value="' + o[0] + '"' + (o[0] === f.vis ? ' selected' : '') + '>' + o[1] + '</option>'; }).join('') + '</select>' +
        '<span class="spacer"></span>' +
        '<button class="btn btn-ghost btn-sm" id="caExpand" type="button">Expand all</button>' +
        '<button class="btn btn-ghost btn-sm" id="caCollapse" type="button">Collapse all</button>' +
        (groupAdmin() ? '<button class="btn btn-secondary btn-sm" id="caCats" type="button">Categories</button>' : '') +
        (can('service_catalog.create') ? '<button class="btn btn-primary btn-sm" id="caNew" type="button">New service</button>' : '') +
      '</div><div id="caList"></div></section>';
    root.innerHTML = html;

    var body = '';
    var cats = S.categories.slice().sort(function (a, b) { return (a.sort || 0) - (b.sort || 0); });
    var known = {};
    cats.forEach(function (c) { known[c.id] = 1; });
    var orphan = list.filter(function (s) { return !known[s.category]; });
    if (orphan.length) cats = cats.concat([{ id: '__none', name: 'Uncategorised', icon: '❔' }]);
    cats.forEach(function (c) {
      var items = c.id === '__none' ? orphan : list.filter(function (s) { return s.category === c.id; });
      var catState = c.id === '__none' ? '' : catHiddenState(c);
      var scope = c.id === '__none' ? '' : visScope(c.tenant_id);
      // Show hidden categories even when empty after filtering, so they can be turned back on.
      if (!items.length && !(catState && !f.q && !f.status && !f.company && f.vis !== 'shown')) return;
      var open = filtering() || !collapsed[c.id];
      var bodyId = 'caGrp-' + c.id.replace(/[^a-z0-9_-]/gi, '');
      body += '<div class="ca-grp' + (catState ? ' is-hidden' : '') + (open ? '' : ' is-collapsed') + '" data-cat="' + esc(c.id) + '"><h2>' +
        '<button type="button" class="ca-grp-toggle" aria-expanded="' + open + '" aria-controls="' + bodyId + '">' +
        '<span class="caret" aria-hidden="true">▸</span><span aria-hidden="true">' + esc(c.icon || '') + '</span>' + esc(c.name) +
        ' <span class="ac-muted">' + items.length + '</span></button>' +
        (catState === 'everyone' ? chip('Hidden for everyone', 'bad') : catState === 'company' ? chip('Hidden in your company', 'bad') : '') +
        '<span class="grow"></span>' + visSwitch('cat', c.id, scope, hiddenAt(c, scope), 'Category “' + c.name + '”') + '</h2>' +
        '<div class="ca-grp-body" id="' + bodyId + '"' + (open ? '' : ' hidden') + '>' +
        (catState ? '<div class="ca-vis-note">Every service in this category is hidden from the catalog' + (catState === 'company' ? ' in your company' : '') +
          '. Turning the category back on restores each service’s own setting.</div>' : '') +
        items.map(rowHTML).join('') + '</div></div>';
    });
    document.getElementById('caList').innerHTML = body || '<div class="ac-empty"><b>No services match</b>Try another search or filter.</div>';

    var qi = document.getElementById('caQ');
    qi.oninput = function () { f.q = qi.value; var pos = qi.selectionStart; renderList(); var n = document.getElementById('caQ'); n.focus(); n.setSelectionRange(pos, pos); };
    document.getElementById('caSt').onchange = function () { f.status = this.value; renderList(); };
    document.getElementById('caCo').onchange = function () { f.company = this.value; renderList(); };
    document.getElementById('caVis').onchange = function () { f.vis = this.value; renderList(); };
    root.querySelectorAll('.ca-vis').forEach(function (b) {
      b.onclick = function (e) { e.stopPropagation(); onVisClick(b); };
      b.onkeydown = function (e) { e.stopPropagation(); };
    });
    if (document.getElementById('caNew')) document.getElementById('caNew').onclick = function () { openEditor(null); };
    if (document.getElementById('caCats')) document.getElementById('caCats').onclick = categoriesDialog;
    root.querySelectorAll('.ca-grp-toggle').forEach(function (b) {
      b.onclick = function () { var g = b.closest('.ca-grp'); setGroupOpen(g, g.classList.contains('is-collapsed')); };
    });
    document.getElementById('caExpand').onclick = function () {
      root.querySelectorAll('.ca-grp').forEach(function (g) { setGroupOpen(g, true); });
    };
    document.getElementById('caCollapse').onclick = function () {
      root.querySelectorAll('.ca-grp').forEach(function (g) { setGroupOpen(g, false); });
    };
    root.querySelectorAll('.ca-row').forEach(function (r) {
      r.onclick = function () { openEditor(r.getAttribute('data-id')); };
      r.onkeydown = function (e) { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); openEditor(r.getAttribute('data-id')); } };
    });
  }

  function rowHTML(s) {
    var st = s.status || 'published';
    var own = svcHiddenState(s), byCat = catHiddenState(catOf(s.category));
    var scope = visScope(s.tenant_id);
    var meta = chip(st, STATUS_CHIP[st]) +
      (own === 'everyone' ? chip('Hidden', 'bad') : own === 'company' ? chip('Hidden in your company', 'bad') : '') +
      (byCat ? chip('Hidden by its category', 'warn') : '') +
      (s.kind === 'link' ? chip('Link') : chip('Form v' + (s.form_version || 0))) +
      '<span class="ac-chip warn draftchip"' + (S.drafts[s.id] ? '' : ' hidden') + '>Draft changes</span>' +
      chip(companyName(s.tenant_id)) +
      (s.kind === 'link' ? '' : chip('SLA ' + fmtHours(s.sla_hours))) +
      ((s.approvals || []).length ? chip((s.approvals || []).length + ' approval step' + ((s.approvals || []).length > 1 ? 's' : ''), 'info') : '') +
      (s.lgh_it_review_required ? chip('LGH IT → ZTE') : '');
    return '<div class="ca-row' + (own ? ' is-hidden' : '') + '" role="button" tabindex="0" data-id="' + esc(s.id) + '" aria-label="Edit ' + esc(s.name) + '">' +
      '<span class="ic" aria-hidden="true">' + esc(s.icon || '•') + '</span>' +
      '<div class="main"><b>' + esc(s.name) + '</b><span>' + esc(s.id) + (s.department ? ' · ' + esc(s.department) : '') + '</span></div>' +
      '<div class="meta">' + meta + '</div>' + visSwitch('svc', s.id, scope, hiddenAt(s, scope), s.name) + '</div>';
  }

  // ---- categories --------------------------------------------------------------------
  function refInput(v, label) {
    return '<input class="form-control" data-k="ref_prefix" aria-label="' + esc(label) + '" maxlength="5" placeholder="e.g. HR" ' +
      'autocapitalize="characters" spellcheck="false" style="width:84px;text-transform:uppercase;font-family:ui-monospace,monospace" value="' + esc(v || '') + '">';
  }
  function categoriesDialog() {
    var d = document.createElement('div');
    d.className = 'ac-modal-overlay';
    var groupCats = S.categories.slice().sort(function (a, b) { return (a.sort || 0) - (b.sort || 0); });
    function draw() {
      d.innerHTML = '<div class="ac-modal wide" role="dialog" aria-modal="true" aria-label="Categories"><header><h2>Categories</h2>' +
        '<button class="x" type="button" aria-label="Close">×</button></header><div class="body">' +
        '<p class="ac-muted" style="margin-bottom:10px">Categories group services on the catalog page. A category can only be deleted when no service uses it. Its <b>reference code</b> starts every request number, e.g. <code>HR-2026-000045</code>: 2–5 letters, unique, numbered from 1 each year. Changing it only affects new requests; services in a category without a code get <code>REQ-…</code>.</p>' +
        '<div class="ac-table-wrap"><table class="ac-table"><thead><tr><th>Icon</th><th>Name</th><th>Ref. code</th><th>Description</th><th>Colour</th><th>Order</th><th></th></tr></thead><tbody>' +
        groupCats.map(function (c, i) {
          var used = S.services.filter(function (s) { return s.category === c.id; }).length;
          return '<tr data-i="' + i + '"><td><input class="form-control" data-k="icon" aria-label="Icon" style="width:56px" value="' + esc(c.icon) + '"></td>' +
            '<td><input class="form-control" data-k="name" aria-label="Name" value="' + esc(c.name) + '"><div class="ac-muted">' + esc(c.id) + ' · ' + used + ' service(s)</div></td>' +
            '<td>' + refInput(c.ref_prefix, 'Reference code for ' + c.name) + '</td>' +
            '<td><input class="form-control" data-k="description" aria-label="Description" value="' + esc(c.description) + '"></td>' +
            '<td><input type="color" data-k="color" aria-label="Colour" value="' + esc(/^#[0-9a-f]{6}$/i.test(c.color || '') ? c.color : '#4F6EF7') + '"></td>' +
            '<td><input class="form-control" type="number" data-k="sort" aria-label="Order" style="width:76px" value="' + esc(c.sort || 0) + '"></td>' +
            '<td><div class="ac-actions"><button class="btn btn-secondary btn-sm" data-save type="button">Save</button>' +
            (used ? '' : '<button class="btn btn-ghost btn-sm" data-del type="button">Delete</button>') + '</div></td></tr>';
        }).join('') +
        '<tr data-i="new"><td><input class="form-control" data-k="icon" aria-label="New category icon" style="width:56px" placeholder="📁"></td>' +
        '<td><input class="form-control" data-k="name" aria-label="New category name" placeholder="New category"></td>' +
        '<td>' + refInput('', 'New category reference code') + '</td>' +
        '<td><input class="form-control" data-k="description" aria-label="New category description" placeholder="What belongs here"></td>' +
        '<td><input type="color" data-k="color" aria-label="New category colour" value="#4F6EF7"></td>' +
        '<td><input class="form-control" type="number" data-k="sort" aria-label="New category order" style="width:76px" value="' + ((groupCats.length + 1) * 10) + '"></td>' +
        '<td><button class="btn btn-primary btn-sm" data-save type="button">Add</button></td></tr>' +
        '</tbody></table></div></div></div>';
      d.querySelector('.x').onclick = close;
      d.querySelectorAll('tr[data-i]').forEach(function (tr) {
        var i = tr.getAttribute('data-i');
        function read() {
          var c = i === 'new' ? { tenant_id: 'lgh' } : clone(groupCats[+i]);
          tr.querySelectorAll('[data-k]').forEach(function (inp) { c[inp.getAttribute('data-k')] = inp.getAttribute('data-k') === 'sort' ? Number(inp.value || 0) : inp.value.trim(); });
          c.ref_prefix = (c.ref_prefix || '').toUpperCase();
          return c;
        }
        var sv = tr.querySelector('[data-save]');
        if (sv) sv.onclick = function () {
          var c = read();
          if (!c.name) { toast('Not saved', 'A category needs a name.', 'error'); return; }
          if (c.ref_prefix && !/^[A-Z]{2,5}$/.test(c.ref_prefix)) { toast('Not saved', 'The reference code must be 2–5 letters, e.g. HR.', 'error'); return; }
          var p = i === 'new' ? send('POST', '/api/admin/catalog/categories', c) : send('PUT', '/api/admin/catalog/categories/' + encodeURIComponent(c.id), c);
          p.then(function (saved) {
            if (i === 'new') groupCats.push(saved); else groupCats[+i] = saved;
            S.categories = groupCats.slice();
            toast('Category saved', saved.name); draw();
          }, function (e) { toast('Not saved', apiErr(e), 'error'); });
        };
        var dl = tr.querySelector('[data-del]');
        if (dl) dl.onclick = function () {
          var c = groupCats[+i];
          confirmBox('Delete “' + c.name + '”?', 'The category is empty, so no service is affected.', 'Delete', true).then(function (ok) {
            if (!ok) return;
            send('DELETE', '/api/admin/catalog/categories/' + encodeURIComponent(c.id)).then(function () {
              groupCats.splice(+i, 1); S.categories = groupCats.slice(); toast('Category deleted', c.name); draw();
            }, function (e) { toast('Not deleted', apiErr(e), 'error'); });
          });
        };
      });
    }
    function close() { d.remove(); document.removeEventListener('keydown', key); renderList(); }
    function key(e) { if (e.key === 'Escape') close(); }
    d.addEventListener('click', function (e) { if (e.target === d) close(); });
    document.addEventListener('keydown', key);
    draw();
    document.body.appendChild(d);
    d.classList.add('active');
  }

  // ---- editor ----------------------------------------------------------------------
  function detailsFrom(s) {
    return {
      id: s.id || '', tenant_id: s.tenant_id || '', name: s.name || '', category: s.category || '', summary: s.summary || '',
      description: s.description || '', icon: s.icon || '', keywords: (s.keywords || []).slice(), kind: s.kind || 'request', link_url: s.link_url || '',
      department: s.department || '', owner_department: s.owner_department || '', response_hours: s.response_hours || 0, sla_hours: s.sla_hours || 24,
      lgh_it_review_required: !!s.lgh_it_review_required,
      audience: { departments: ((s.audience || {}).departments || []).slice(), role_ids: ((s.audience || {}).role_ids || []).slice() },
      approvals: clone(s.approvals || []),
    };
  }

  function openEditor(id) {
    if (!id) {
      var t = groupAdmin() ? 'lgh' : myTenant();
      E = { create: true, view: { editable: true, versions: [] }, d: detailsFrom({ tenant_id: t, category: (S.categories[0] || {}).id }),
        fields: [], sel: -1, tab: 'details', dirty: { details: false, form: false }, errs: { details: {}, fields: {}, general: '' }, idTouched: false, device: 'desktop' };
      E.d.kind = 'request';
      drawEditor();
      return;
    }
    LC.get('/api/admin/catalog/services/' + encodeURIComponent(id)).then(function (v) {
      S.drafts[id] = !!v.draft;
      var src = v.draft || v.published;
      E = { create: false, view: v, d: detailsFrom(v), fields: clone((src && src.fields) || []), sel: -1, tab: 'details',
        dirty: { details: false, form: false }, errs: { details: {}, fields: {}, general: '' }, device: 'desktop' };
      E.fields.forEach(function (f) { f._keyTouched = true; });
      if (E.fields.length) E.sel = 0;
      drawEditor();
    }, function (e) { toast('Couldn’t open', apiErr(e), 'error'); });
  }

  function editable() { return E && (E.create || E.view.editable); }
  function anyDirty() { return E && (E.dirty.details || E.dirty.form); }

  window.addEventListener('beforeunload', function (e) { if (anyDirty()) { e.preventDefault(); e.returnValue = ''; } });

  function closeEditor(force) {
    if (!E) return Promise.resolve(true);
    var go = function () {
      var o = document.querySelector('.ca-ed');
      if (o) o.remove();
      document.removeEventListener('keydown', edKey);
      E = null;
      renderList();
      return true;
    };
    if (force || !anyDirty()) return Promise.resolve(go());
    return confirmBox('Discard unsaved changes?', 'You have changes that aren’t saved. Close the editor anyway?', 'Discard changes', true).then(function (ok) { return ok ? go() : false; });
  }
  function edKey(e) { if (e.key === 'Escape' && !document.querySelector('.ca-dialog')) closeEditor(); }

  function drawEditor() {
    var o = document.querySelector('.ca-ed');
    if (!o) {
      o = document.createElement('div');
      o.className = 'ca-ed';
      document.body.appendChild(o);
      document.addEventListener('keydown', edKey);
    }
    var v = E.view, d = E.d, isLink = d.kind === 'link';
    var st = E.create ? 'new' : (v.status || 'published');
    var tabs = [['details', 'Details'], ['fulfilment', 'Fulfilment & SLA'], ['audience', 'Who can request'], ['approvals', 'Approvals'], ['form', 'Form'], ['versions', 'Versions']]
      .filter(function (t) { return !isLink || t[0] === 'details' || t[0] === 'audience'; })
      .filter(function (t) { return !(E.create && t[0] === 'versions'); });
    if (isLink && (E.tab !== 'details')) E.tab = 'details';
    o.innerHTML = '<div class="ca-ed-box" role="dialog" aria-modal="true" aria-labelledby="caEdT">' +
      '<div class="ca-ed-head"><span aria-hidden="true" style="font-size:22px">' + esc(d.icon || '•') + '</span><h2 id="caEdT">' + (E.create ? 'New service' : esc(d.name || v.name)) + '</h2>' +
        (E.create ? '' : chip(st, STATUS_CHIP[st]) + (isLink ? '' : chip('Form v' + (v.form_version || 0))) + (v.draft ? chip('Draft changes', 'warn') : '')) +
        '<button class="ca-iconbtn" type="button" id="caEdX" aria-label="Close editor">✕</button></div>' +
      '<div class="ca-ed-tabs" role="tablist">' + tabs.map(function (t) {
        var dot = (t[0] === 'form' && E.dirty.form) || (t[0] !== 'form' && t[0] !== 'versions' && E.dirty.details && t[0] === E.tab) ? '' : '';
        return '<button type="button" role="tab" data-tab="' + t[0] + '" aria-selected="' + (E.tab === t[0]) + '" class="' + (E.tab === t[0] ? 'active' : '') + '">' + t[1] +
          ((t[0] === 'form' && E.dirty.form) ? '<span class="dot" title="Unsaved form changes"></span>' : '') +
          ((t[0] !== 'form' && t[0] !== 'versions' && E.dirty.details) ? '' : '') + '</button>';
      }).join('') + '</div>' +
      '<div class="ca-ed-body" id="caEdBody"></div>' +
      '<div class="ca-ed-foot" id="caEdFoot"></div></div>';
    o.querySelector('#caEdX').onclick = function () { closeEditor(); };
    o.querySelectorAll('[data-tab]').forEach(function (b) { b.onclick = function () { E.tab = b.getAttribute('data-tab'); drawEditor(); }; });
    var body = o.querySelector('#caEdBody');
    var banner = '';
    if (!editable()) banner = '<div class="ca-banner warn">You can view this service but not change it: ' +
      (v.tenant_id === 'lgh' ? 'group-wide services are managed by Group Super Admins.' : 'it belongs to a company outside your authority.') +
      (v.tenant_id === 'lgh' && can('service_catalog.update') ? ' You can still hide it for your company.' : '') + '</div>';
    if (E.errs.general) banner += '<div class="ca-banner warn" role="alert">' + esc(E.errs.general) + '</div>';
    body.innerHTML = banner + '<div id="caTab"></div>';
    var tab = body.querySelector('#caTab');
    ({ details: tabDetails, fulfilment: tabFulfilment, audience: tabAudience, approvals: tabApprovals, form: tabForm, versions: tabVersions })[E.tab](tab);
    if (!editable()) tab.querySelectorAll('input,select,textarea,button:not([data-ro-ok])').forEach(function (x) { x.disabled = true; });
    drawFoot();
  }

  function fieldBox(key, label, inner, hint, full) {
    var err = E.errs.details[key] || '';
    return '<div class="ca-field' + (full ? ' full' : '') + (err ? ' bad' : '') + '" data-ek="' + key + '"><label for="caF_' + key + '">' + esc(label) + '</label>' + inner +
      (hint ? '<div class="hint">' + hint + '</div>' : '') + '<div class="err" role="alert">' + esc(err) + '</div></div>';
  }
  function bindDetails(container) {
    container.querySelectorAll('[data-d]').forEach(function (inp) {
      var k = inp.getAttribute('data-d');
      var ev = inp.type === 'checkbox' || inp.tagName === 'SELECT' ? 'change' : 'input';
      inp.addEventListener(ev, function () {
        var val = inp.type === 'checkbox' ? inp.checked : inp.value;
        if (inp.type === 'number') val = inp.value === '' ? 0 : Number(inp.value);
        E.d[k] = val;
        E.dirty.details = true;
        delete E.errs.details[k];
        var box = inp.closest('.ca-field');
        if (box) { box.classList.remove('bad'); var er = box.querySelector('.err'); if (er) er.textContent = ''; }
        if (k === 'name' && E.create && !E.idTouched) {
          E.d.id = slug(val, '-').slice(0, 60);
          var idi = container.querySelector('[data-d="id"]');
          if (idi) idi.value = E.d.id;
        }
        if (k === 'id') E.idTouched = true;
        if (k === 'kind' || k === 'tenant_id' || k === 'icon') drawEditor();
        drawFoot();
      });
    });
  }

  function tabDetails(t) {
    var d = E.d;
    var cats = S.categories.filter(function (c) { return !c.tenant_id || c.tenant_id === 'lgh' || c.tenant_id === d.tenant_id; });
    var companyCtl;
    if (E.create && groupAdmin()) {
      companyCtl = '<select class="form-control form-select" id="caF_tenant_id" data-d="tenant_id"><option value="lgh"' + (d.tenant_id === 'lgh' ? ' selected' : '') +
        '>Group-wide (every company)</option>' + S.companies.filter(function (c) { return c.id !== 'lgh'; }).map(function (c) {
          return '<option value="' + esc(c.id) + '"' + (c.id === d.tenant_id ? ' selected' : '') + '>' + esc(c.name) + '</option>'; }).join('') + '</select>';
    } else {
      companyCtl = '<input class="form-control" id="caF_tenant_id" disabled value="' + esc(companyName(d.tenant_id)) + '">';
    }
    t.innerHTML = '<div class="ca-grid2">' +
      fieldBox('name', 'Name', '<input class="form-control" id="caF_name" data-d="name" maxlength="120" value="' + esc(d.name) + '">') +
      fieldBox('id', 'Service id', '<input class="form-control" id="caF_id" data-d="id" maxlength="60" value="' + esc(d.id) + '"' + (E.create ? '' : ' disabled') + '>',
        E.create ? 'Used in links. Lowercase letters, digits and dashes; can’t be changed later.' : 'Can’t be changed: requests and links refer to it.') +
      fieldBox('tenant_id', 'Offered by', companyCtl, E.create ? (groupAdmin() ? 'Group-wide services appear in every company.' : 'Services you add belong to your company.') : '') +
      fieldBox('category', 'Category', '<select class="form-control form-select" id="caF_category" data-d="category"><option value="">Choose…</option>' +
        cats.map(function (c) { return '<option value="' + esc(c.id) + '"' + (c.id === d.category ? ' selected' : '') + '>' + esc((c.icon ? c.icon + ' ' : '') + c.name) + '</option>'; }).join('') + '</select>') +
      fieldBox('summary', 'Summary', '<input class="form-control" id="caF_summary" data-d="summary" maxlength="300" value="' + esc(d.summary) + '">', 'One line shown on the catalog card.', true) +
      fieldBox('description', 'Description', '<textarea class="form-control" id="caF_description" data-d="description" rows="4" maxlength="4000">' + esc(d.description) + '</textarea>',
        'What the service covers, what to prepare, what happens next.', true) +
      fieldBox('icon', 'Icon', '<input class="form-control" id="caF_icon" data-d="icon" maxlength="16" value="' + esc(d.icon) + '" placeholder="e.g. 🧾" style="max-width:120px">', 'An emoji.') +
      fieldBox('keywords', 'Search keywords', '<div class="ca-chips" id="caKw"></div>', 'Press Enter or comma to add. Helps people find the service.') +
      fieldBox('kind', 'Type', '<select class="form-control form-select" id="caF_kind" data-d="kind"' + (E.create ? '' : ' disabled') + '>' +
        '<option value="request"' + (d.kind !== 'link' ? ' selected' : '') + '>Request — people fill in a form</option>' +
        '<option value="link"' + (d.kind === 'link' ? ' selected' : '') + '>Link — points to another page</option></select>',
        E.create ? '' : 'Can’t be changed after creation.') +
      (d.kind === 'link' ? fieldBox('link_url', 'Link address', '<input class="form-control" id="caF_link_url" data-d="link_url" maxlength="300" value="' + esc(d.link_url) + '" placeholder="knowledge-center.html">') : '') +
      '</div>';
    bindDetails(t);
    chips(t.querySelector('#caKw'), E.d.keywords, 'Add keyword', 'caF_keywords');
  }

  // A free-text chip input bound to an array.
  function chips(box, arr, placeholder, id) {
    function draw() {
      box.innerHTML = arr.map(function (k, i) { return '<span class="ca-chip">' + esc(k) + '<button type="button" data-i="' + i + '" aria-label="Remove ' + esc(k) + '">×</button></span>'; }).join('') +
        '<input id="' + id + '" placeholder="' + esc(placeholder) + '" aria-label="' + esc(placeholder) + '">';
      var inp = box.querySelector('input');
      box.querySelectorAll('button[data-i]').forEach(function (b) {
        b.onclick = function () { arr.splice(+b.getAttribute('data-i'), 1); E.dirty.details = true; draw(); drawFoot(); box.querySelector('input').focus(); };
      });
      inp.onkeydown = function (e) {
        if ((e.key === 'Enter' || e.key === ',') && inp.value.trim()) {
          e.preventDefault();
          var v = inp.value.trim().replace(/,$/, '');
          if (arr.indexOf(v) < 0) arr.push(v);
          E.dirty.details = true; draw(); drawFoot(); box.querySelector('input').focus();
        } else if (e.key === 'Backspace' && !inp.value && arr.length) {
          arr.pop(); E.dirty.details = true; draw(); drawFoot(); box.querySelector('input').focus();
        }
      };
      inp.onblur = function () {
        var v = inp.value.trim();
        if (v && arr.indexOf(v) < 0) { arr.push(v); E.dirty.details = true; draw(); drawFoot(); }
      };
    }
    draw();
  }

  // Hours or days for SLA inputs.
  function durationCtl(key, value) {
    var days = value && value % 24 === 0 && value >= 24;
    return '<div style="display:flex;gap:6px"><input class="form-control" type="number" min="0" id="caF_' + key + '" data-dur="' + key + '" value="' + (value ? (days ? value / 24 : value) : '') + '" style="max-width:120px">' +
      '<select class="form-control form-select" data-unit="' + key + '" aria-label="Unit" style="max-width:110px"><option value="h"' + (days ? '' : ' selected') + '>hours</option><option value="d"' + (days ? ' selected' : '') + '>days</option></select></div>';
  }

  function tabFulfilment(t) {
    var d = E.d;
    t.innerHTML = '<div class="ca-grid2">' +
      fieldBox('department', 'Fulfilled by (department)', '<input class="form-control" id="caF_department" data-d="department" maxlength="120" value="' + esc(d.department) + '" placeholder="e.g. IT, Human Resources">',
        'Staff in this department work the request. Department-level permissions compare this name, so spell it like the department names on accounts.') +
      fieldBox('owner_department', 'Service owner (department)', '<input class="form-control" id="caF_owner_department" data-d="owner_department" maxlength="120" value="' + esc(d.owner_department) + '">',
        'Accountable for the service, if different from who fulfils it (ITIL service owner).') +
      fieldBox('response_hours', 'First response within', durationCtl('response_hours', d.response_hours), 'Time to acknowledge. Leave empty for no target.') +
      fieldBox('sla_hours', 'Resolved within (SLA)', durationCtl('sla_hours', d.sla_hours), 'Sets the request’s due date.') +
      '<div class="ca-field full"><label class="ca-check" for="caF_lgh"><input type="checkbox" id="caF_lgh" data-d="lgh_it_review_required"' + (d.lgh_it_review_required ? ' checked' : '') + '>' +
        '<span><b>Review by LGH Group IT, then fulfilment by ZTE</b><br><span class="ac-muted">ZTE is an outsourced IT provider, so IT requests go to the LGH IT review queue first and are forwarded to ZTE from there. Turn off for services handled directly by the department above.</span></span></label></div>' +
      '</div>';
    bindDetails(t);
    t.querySelectorAll('[data-dur]').forEach(function (inp) {
      var k = inp.getAttribute('data-dur');
      var unit = t.querySelector('[data-unit="' + k + '"]');
      function upd() {
        var n = Number(inp.value || 0);
        E.d[k] = Math.round(unit.value === 'd' ? n * 24 : n);
        E.dirty.details = true;
        delete E.errs.details[k];
        drawFoot();
      }
      inp.addEventListener('input', upd);
      unit.addEventListener('change', upd);
    });
  }

  function tabAudience(t) {
    var a = E.d.audience;
    var everyone = !a.departments.length && !a.role_ids.length;
    t.innerHTML = '<div class="ca-banner">' + (everyone ? '<b>Everyone</b> in ' + esc(E.d.tenant_id === 'lgh' ? 'every company' : companyName(E.d.tenant_id)) + ' can request this service.' :
      'Only people matching <b>any</b> of the departments or roles below can see and request it.') + '</div>' +
      '<div class="ca-grid2">' +
      fieldBox('audience', 'Departments', '<div class="ca-chips" id="caAudD"></div>', 'Leave empty for all departments. Matched against the department on each account.') +
      '<div class="ca-field"><span class="lbl" id="caAudRL">Roles</span><div class="ca-rolepick ac-rolepick" role="group" aria-labelledby="caAudRL" style="max-height:260px">' +
        (S.roles.length ? S.roles.map(function (r) {
          return '<label class="ca-check"><input type="checkbox" value="' + esc(r.id) + '"' + (a.role_ids.indexOf(r.id) >= 0 ? ' checked' : '') + '><span>' + esc(r.name) +
            (r.tenant_id ? ' <span class="ac-muted">· ' + esc(companyName(r.tenant_id)) + '</span>' : '') + '</span></label>';
        }).join('') : '<span class="ac-muted">You can’t view roles.</span>') +
      '</div><div class="hint">Leave all unticked for every role.</div></div></div>';
    chips(t.querySelector('#caAudD'), a.departments, 'Add department', 'caF_audience');
    t.querySelectorAll('.ca-rolepick input').forEach(function (cb) {
      cb.onchange = function () {
        a.role_ids = a.role_ids.filter(function (x) { return x !== cb.value; });
        if (cb.checked) a.role_ids.push(cb.value);
        E.dirty.details = true; drawFoot();
      };
    });
  }

  // ---- approvals -------------------------------------------------------------------
  function publishedFields() {
    var v = E.view;
    return ((v.published && v.published.fields) || []).filter(function (f) { return !NO_ANSWER[f.type]; });
  }

  // condition editor bound to obj.key (step.when / field.show_if)
  function conditionHTML(prefix, cond, questions, label) {
    var q = cond && questions.find(function (f) { return f.key === cond.field; });
    var on = !!cond;
    var h = '<div class="ca-field full"><label class="ca-check" for="' + prefix + 'On"><input type="checkbox" id="' + prefix + 'On" data-c="on"' + (on ? ' checked' : '') +
      (questions.length ? '' : ' disabled') + '><span>' + esc(label) + '</span></label>' +
      (questions.length ? '' : '<div class="hint">No questions available to base this on yet.</div>');
    if (on) {
      h += '<div class="ca-cond" style="margin-top:8px">' +
        '<div><label class="sr-only" for="' + prefix + 'Q">Question</label><select class="form-control form-select" id="' + prefix + 'Q" data-c="field">' +
        questions.map(function (f) { return '<option value="' + esc(f.key) + '"' + (cond.field === f.key ? ' selected' : '') + '>' + esc(f.label || f.key) + '</option>'; }).join('') + '</select></div>' +
        '<div><label class="sr-only" for="' + prefix + 'O">Operator</label><select class="form-control form-select" id="' + prefix + 'O" data-c="op">' +
        opsFor(q).map(function (op) { return '<option value="' + op + '"' + (cond.op === op ? ' selected' : '') + '>' + esc(OP_LABEL[op] || op) + '</option>'; }).join('') + '</select></div>' +
        '<div>' + condValueHTML(prefix, cond, q) + '</div></div>';
    }
    return h + '</div>';
  }
  function opsFor(q) {
    var all = S.ops.length ? S.ops : Object.keys(OP_LABEL);
    if (!q) return all;
    var t = q.type;
    var pick;
    if (t === 'number' || t === 'currency' || t === 'date_range') pick = ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte', 'filled', 'empty'];
    else if (t === 'checkbox') pick = ['equals', 'filled', 'empty'];
    else if (t === 'multiselect' || t === 'checkboxes') pick = ['contains', 'filled', 'empty'];
    else if (CHOICE[t]) pick = ['equals', 'not_equals', 'in', 'not_in', 'filled', 'empty'];
    else if (t === 'file') pick = ['filled', 'empty'];
    else pick = ['equals', 'not_equals', 'contains', 'filled', 'empty'];
    return pick.filter(function (x) { return all.indexOf(x) >= 0; });
  }
  function condValueHTML(prefix, cond, q) {
    if (cond.op === 'filled' || cond.op === 'empty') return '<span class="ac-muted" style="font-size:12px">No value needed</span>';
    var id = prefix + 'V';
    if (q && q.type === 'checkbox') {
      return '<label class="sr-only" for="' + id + '">Value</label><select class="form-control form-select" id="' + id + '" data-c="value"><option value="true"' +
        (cond.value === true || cond.value === 'true' ? ' selected' : '') + '>Ticked</option><option value="false"' + (cond.value === false || cond.value === 'false' ? ' selected' : '') + '>Not ticked</option></select>';
    }
    if (q && CHOICE[q.type]) {
      var multi = cond.op === 'in' || cond.op === 'not_in';
      var vals = Array.isArray(cond.value) ? cond.value : (cond.value != null ? [String(cond.value)] : []);
      if (multi) {
        return '<div role="group" aria-label="Values" style="display:flex;flex-direction:column;gap:4px;max-height:140px;overflow:auto">' + (q.options || []).map(function (o, i) {
          return '<label class="ca-check" for="' + id + i + '"><input type="checkbox" id="' + id + i + '" data-cv="' + esc(o.value) + '"' + (vals.indexOf(o.value) >= 0 ? ' checked' : '') + '><span>' + esc(o.label) + '</span></label>';
        }).join('') + '</div>';
      }
      return '<label class="sr-only" for="' + id + '">Value</label><select class="form-control form-select" id="' + id + '" data-c="value">' + (q.options || []).map(function (o) {
        return '<option value="' + esc(o.value) + '"' + (String(cond.value) === o.value ? ' selected' : '') + '>' + esc(o.label) + '</option>'; }).join('') + '</select>';
    }
    var num = q && (q.type === 'number' || q.type === 'currency' || q.type === 'date_range');
    return '<label class="sr-only" for="' + id + '">Value</label><input class="form-control" id="' + id + '" data-c="value"' + (num ? ' type="number" step="any"' : '') +
      ' value="' + esc(cond.value == null ? '' : cond.value) + '" placeholder="' + (q && q.type === 'date_range' ? 'number of days' : 'value') + '">';
  }
  // Wire a condition editor rendered in `box`; get/set the condition object.
  function bindCondition(box, questions, get, set, onChange) {
    var on = box.querySelector('[data-c="on"]');
    if (on) on.onchange = function () {
      if (on.checked) {
        var q = questions[questions.length - 1];
        var ops = opsFor(q);
        var c = { field: q.key, op: ops[0] };
        c.value = defaultValue(q, c.op);
        set(c);
      } else set(null);
      onChange(true);
    };
    var cf = box.querySelector('[data-c="field"]');
    if (cf) cf.onchange = function () {
      var q = questions.find(function (f) { return f.key === cf.value; });
      var c = { field: cf.value, op: opsFor(q)[0] };
      c.value = defaultValue(q, c.op);
      set(c); onChange(true);
    };
    var co = box.querySelector('[data-c="op"]');
    if (co) co.onchange = function () {
      var c = get();
      var q = questions.find(function (f) { return f.key === c.field; });
      c.op = co.value;
      if (c.op === 'filled' || c.op === 'empty') delete c.value;
      else if ((c.op === 'in' || c.op === 'not_in') && !Array.isArray(c.value)) c.value = c.value != null && c.value !== '' ? [String(c.value)] : [];
      else if (!(c.op === 'in' || c.op === 'not_in') && Array.isArray(c.value)) c.value = c.value[0] != null ? c.value[0] : defaultValue(q, c.op);
      else if (c.value == null) c.value = defaultValue(q, c.op);
      set(c); onChange(true);
    };
    var cv = box.querySelector('[data-c="value"]');
    if (cv) cv.addEventListener(cv.tagName === 'SELECT' ? 'change' : 'input', function () {
      var c = get();
      var q = questions.find(function (f) { return f.key === c.field; });
      if (q && q.type === 'checkbox') c.value = cv.value === 'true';
      else if (cv.type === 'number') c.value = cv.value === '' ? null : Number(cv.value);
      else c.value = cv.value;
      set(c); onChange(false);
    });
    box.querySelectorAll('[data-cv]').forEach(function (x) {
      x.onchange = function () {
        var c = get();
        var arr = Array.isArray(c.value) ? c.value.slice() : [];
        var v = x.getAttribute('data-cv');
        arr = arr.filter(function (y) { return y !== v; });
        if (x.checked) arr.push(v);
        c.value = arr; set(c); onChange(false);
      };
    });
  }
  function defaultValue(q, op) {
    if (op === 'filled' || op === 'empty') return undefined;
    if (!q) return '';
    if (q.type === 'checkbox') return true;
    if (CHOICE[q.type]) return (op === 'in' || op === 'not_in') ? [] : ((q.options || [])[0] || {}).value || '';
    if (q.type === 'number' || q.type === 'currency' || q.type === 'date_range') return 0;
    return '';
  }

  function tabApprovals(t) {
    var steps = E.d.approvals;
    var qs = publishedFields();
    var h = '<div class="ca-banner">Steps run in order. A step with a condition only applies when the answers match it. Nobody can approve their own request; Group Super Admins can step in as an escalation (recorded). ' +
      (E.create || !E.view.form_version ? '<br><b>Publish the form first</b> to base conditions on its questions.' : 'Conditions use the questions on the <b>published</b> form (v' + E.view.form_version + ').') + '</div>';
    h += '<div class="ca-steps">';
    if (!steps.length) h += '<div class="ac-empty" style="padding:20px"><b>No approval needed</b>Requests go straight to the fulfilling team (an ITIL “standard request”).</div>';
    steps.forEach(function (st, i) {
      var err = E.errs.details['approvals[' + (i + 1) + ']'] || '';
      h += '<div class="ca-step" data-i="' + i + '"><div class="ca-step-head"><b>Step ' + (i + 1) + '</b>' +
        '<button class="ca-iconbtn" type="button" data-mv="-1" aria-label="Move step ' + (i + 1) + ' up"' + (i === 0 ? ' disabled' : '') + '>↑</button>' +
        '<button class="ca-iconbtn" type="button" data-mv="1" aria-label="Move step ' + (i + 1) + ' down"' + (i === steps.length - 1 ? ' disabled' : '') + '>↓</button>' +
        '<button class="ca-iconbtn" type="button" data-rm aria-label="Remove step ' + (i + 1) + '">Remove</button></div>' +
        '<div class="ca-grid2">' +
        '<div class="ca-field"><label for="caSN' + i + '">Step name</label><input class="form-control" id="caSN' + i + '" data-s="name" maxlength="80" value="' + esc(st.name) + '" placeholder="e.g. Line manager"></div>' +
        '<div class="ca-field"><label for="caSA' + i + '">Approved by</label><select class="form-control form-select" id="caSA' + i + '" data-s="approver">' +
          Object.keys(APPROVER).map(function (k) { return '<option value="' + k + '"' + (st.approver === k ? ' selected' : '') + '>' + APPROVER[k] + '</option>'; }).join('') + '</select>' +
          '<div class="hint">' + (st.approver === 'line_manager' ? 'Anyone who can approve requests for the requester’s department (e.g. their HOD).' :
            st.approver === 'role' ? 'Anyone holding this role in the request’s company.' : 'Only this person.') + '</div></div>' +
        (st.approver === 'role' ? '<div class="ca-field"><label for="caSR' + i + '">Role</label><select class="form-control form-select" id="caSR' + i + '" data-s="role_id"><option value="">Choose a role…</option>' +
          S.roles.map(function (r) { return '<option value="' + esc(r.id) + '"' + (st.role_id === r.id ? ' selected' : '') + '>' + esc(r.name) + (r.tenant_id ? ' · ' + esc(companyName(r.tenant_id)) : '') + '</option>'; }).join('') +
          '</select></div>' : '') +
        (st.approver === 'user' ? '<div class="ca-field"><label for="caSU' + i + '">Approver’s email</label><input class="form-control" type="email" id="caSU' + i + '" data-s="user_email" value="' + esc(st.user_email || '') + '" placeholder="name@company.com"></div>' : '') +
        conditionHTML('caSC' + i, st.when, qs, 'Only when…') +
        '</div>' + (err ? '<div class="ca-field bad"><div class="err" role="alert">' + esc(err) + '</div></div>' : '') + '</div>';
    });
    h += '</div>';
    if (steps.length < 5) h += '<button class="btn btn-secondary btn-sm" type="button" id="caAddStep" style="margin-top:12px">+ Add approval step</button>';
    else h += '<p class="ac-muted" style="margin-top:10px">At most 5 steps.</p>';
    t.innerHTML = h;
    t.querySelectorAll('.ca-step').forEach(function (box) {
      var i = +box.getAttribute('data-i');
      var st = steps[i];
      box.querySelectorAll('[data-s]').forEach(function (inp) {
        var k = inp.getAttribute('data-s');
        inp.addEventListener(inp.tagName === 'SELECT' ? 'change' : 'input', function () {
          st[k] = inp.value;
          if (k === 'approver') { delete st.role_id; delete st.user_email; }
          E.dirty.details = true;
          delete E.errs.details['approvals[' + (i + 1) + ']'];
          if (k === 'approver') drawEditor(); else drawFoot();
        });
      });
      box.querySelectorAll('[data-mv]').forEach(function (b) {
        b.onclick = function () {
          var j = i + Number(b.getAttribute('data-mv'));
          var tmp = steps[i]; steps[i] = steps[j]; steps[j] = tmp;
          E.dirty.details = true; drawEditor();
        };
      });
      box.querySelector('[data-rm]').onclick = function () { steps.splice(i, 1); E.dirty.details = true; drawEditor(); };
      bindCondition(box, qs, function () { return st.when; }, function (c) { if (c) st.when = c; else delete st.when; }, function (redraw) {
        E.dirty.details = true; if (redraw) drawEditor(); else drawFoot();
      });
    });
    var add = t.querySelector('#caAddStep');
    if (add) add.onclick = function () {
      steps.push({ name: steps.length ? 'Approval ' + (steps.length + 1) : 'Line manager', approver: 'line_manager' });
      E.dirty.details = true; drawEditor();
    };
  }

  // ---- form builder ----------------------------------------------------------------
  function cleanFields(list) {
    return (list || []).map(function (f) {
      var o = {};
      Object.keys(f).forEach(function (k) { if (k.charAt(0) !== '_' && f[k] !== '' && f[k] != null) o[k] = f[k]; });
      ['required', 'pii'].forEach(function (k) { if (!o[k]) delete o[k]; });
      if (!CHOICE[o.type]) delete o.options;
      return o;
    });
  }
  function newField(type) {
    var n = E.fields.length + 1;
    var label = type === 'section' ? 'New section' : type === 'info' ? 'Please note' : 'Question ' + n;
    var f = { key: uniqueKey(keyFrom(label)), type: type, label: label };
    if (CHOICE[type]) f.options = [{ value: 'option_1', label: 'Option 1' }, { value: 'option_2', label: 'Option 2' }];
    if (type === 'file') { f.accept = ['pdf', 'jpg', 'jpeg', 'png']; f.max_size_mb = 10; f.max_files = 1; }
    if (type === 'currency') f.currency = 'LKR';
    if (type === 'info') f.help = 'Explain something to the requester here.';
    return f;
  }
  function uniqueKey(k, except) {
    var base = k, i = 2;
    while (E.fields.some(function (f, idx) { return f.key === k && idx !== except; })) k = (base + '_' + i++).slice(0, 40);
    return k;
  }
  function fieldError(f, i) {
    if (E.errs.fields[f.key]) return E.errs.fields[f.key];
    if (E.errs.fields['field ' + (i + 1)]) return E.errs.fields['field ' + (i + 1)];
    if (!/^[a-z][a-z0-9_]{0,39}$/.test(f.key || '')) return 'Key must start with a letter and use a-z, 0-9 and _.';
    if (E.fields.some(function (g, j) { return j !== i && g.key === f.key; })) return 'This key is used twice.';
    if (!f.label) return 'Needs a label.';
    if (CHOICE[f.type] && !(f.options || []).length) return 'Needs at least one option.';
    if (f.show_if && !E.fields.slice(0, i).some(function (g) { return g.key === f.show_if.field && !NO_ANSWER[g.type]; })) return 'Its condition refers to a question that isn’t above it.';
    return '';
  }

  function tabForm(t) {
    var v = E.view;
    if (E.create) { t.innerHTML = '<div class="ac-empty"><b>Save the details first</b>Then build the request form here.</div>'; return; }
    var src = v.draft ? 'Editing the <b>draft</b> (version ' + v.draft.version + '). Publish it to make it live.' :
      (v.published ? 'Editing will create a draft from the published form (v' + v.published.version + ').' : 'This service has no form yet.') +
      (!v.form_version ? ' Until it has one, requesters see a single “What do you need?” box.' : '');
    t.innerHTML = '<div class="ca-banner">' + src + ' Requests already made keep the version they were made with.</div>' +
      '<div class="ca-builder"><div><div class="ca-flist" id="caFL" role="listbox" aria-label="Questions"></div>' +
        '<div style="margin-top:10px;display:flex;gap:6px"><label class="sr-only" for="caAddType">Question type</label><select class="form-control form-select" id="caAddType">' +
          S.types.map(function (x) { return '<option value="' + esc(x.Type || x.type) + '">' + esc(x.Label || x.label) + '</option>'; }).join('') + '</select>' +
          '<button class="btn btn-primary btn-sm" type="button" id="caAddQ">Add</button></div>' +
        '<div class="hint ac-muted" style="font-size:11.5px;margin-top:6px">' + E.fields.length + ' of ' + S.maxFields + ' questions</div></div>' +
      '<div class="ca-panel" id="caFE"></div>' +
      '<div class="ca-preview-col"><div class="ca-panel"><h3>Live preview <span class="spacer" style="flex:1"></span>' +
        '<button class="ca-iconbtn" type="button" data-dev="desktop" data-ro-ok aria-pressed="' + (E.device === 'desktop') + '">Desktop</button>' +
        '<button class="ca-iconbtn" type="button" data-dev="mobile" data-ro-ok aria-pressed="' + (E.device === 'mobile') + '">Mobile</button></h3>' +
        '<div class="ca-preview' + (E.device === 'mobile' ? ' mobile' : '') + '" id="caPV"></div>' +
        '<div class="hint ac-muted" style="font-size:11.5px;margin-top:8px">Try the form: conditions and checks behave as they will for requesters. Nothing is submitted; files aren’t uploaded.</div></div></div>' +
      '</div>';
    drawFieldList();
    drawFieldEditor();
    drawPreview();
    t.querySelectorAll('[data-dev]').forEach(function (b) {
      b.onclick = function () { E.device = b.getAttribute('data-dev'); t.querySelector('#caPV').classList.toggle('mobile', E.device === 'mobile');
        t.querySelectorAll('[data-dev]').forEach(function (x) { x.setAttribute('aria-pressed', String(x === b)); }); };
    });
    t.querySelector('#caAddQ').onclick = function () {
      if (E.fields.length >= S.maxFields) { toast('Too many questions', 'A form can have at most ' + S.maxFields + '.', 'error'); return; }
      var f = newField(t.querySelector('#caAddType').value);
      E.fields.splice(E.sel + 1, 0, f);
      E.sel = E.sel + 1;
      formChanged(true);
      var lab = document.getElementById('caQE_label');
      if (lab) { lab.focus(); lab.select(); }
    };
  }

  function formChanged(structural) {
    E.dirty.form = true;
    if (structural) { drawFieldList(); drawFieldEditor(); }
    else drawFieldList();
    schedulePreview();
    drawFoot();
    var tabBtn = document.querySelector('.ca-ed-tabs [data-tab="form"]');
    if (tabBtn && !tabBtn.querySelector('.dot')) tabBtn.insertAdjacentHTML('beforeend', '<span class="dot" title="Unsaved form changes"></span>');
  }

  function drawFieldList() {
    var box = document.getElementById('caFL');
    if (!box) return;
    if (!E.fields.length) { box.innerHTML = '<div class="ac-empty" style="padding:18px"><b>No questions</b>Add the first one below.</div>'; return; }
    box.innerHTML = E.fields.map(function (f, i) {
      var err = fieldError(f, i);
      var tags = chip(typeLabel(f.type)) + (f.required ? chip('Required', 'info') : '') + (f.pii ? chip('Personal data', 'warn') : '') +
        (f.show_if ? chip('Conditional') : '') + (f.width === 'half' ? chip('Half width') : '');
      return '<div class="ca-fitem' + (i === E.sel ? ' sel' : '') + (err ? ' bad' : '') + '" role="option" tabindex="0" aria-selected="' + (i === E.sel) + '" data-i="' + i + '">' +
        '<b>' + (NO_ANSWER[f.type] ? '' : (i + 1) + '. ') + esc(f.label || '(no label)') + '</b><span class="ac-muted" style="font-size:11px">' + esc(f.key) + '</span>' +
        '<div class="tags">' + tags + '</div>' + (err ? '<div class="ferr">' + esc(err) + '</div>' : '') +
        (editable() ? '<div class="ca-fbar">' +
          '<button class="ca-iconbtn" type="button" data-a="up" aria-label="Move up"' + (i === 0 ? ' disabled' : '') + '>↑</button>' +
          '<button class="ca-iconbtn" type="button" data-a="down" aria-label="Move down"' + (i === E.fields.length - 1 ? ' disabled' : '') + '>↓</button>' +
          '<button class="ca-iconbtn" type="button" data-a="dup" aria-label="Duplicate">⧉</button>' +
          '<button class="ca-iconbtn" type="button" data-a="del" aria-label="Delete">🗑</button></div>' : '') + '</div>';
    }).join('');
    box.querySelectorAll('.ca-fitem').forEach(function (it) {
      var i = +it.getAttribute('data-i');
      it.onclick = function (e) {
        if (e.target.closest('[data-a]')) return;
        E.sel = i; drawFieldList(); drawFieldEditor();
      };
      it.onkeydown = function (e) { if ((e.key === 'Enter' || e.key === ' ') && e.target === it) { e.preventDefault(); E.sel = i; drawFieldList(); drawFieldEditor(); } };
      it.querySelectorAll('[data-a]').forEach(function (b) {
        b.onclick = function () {
          var a = b.getAttribute('data-a');
          if (a === 'up' || a === 'down') {
            var j = a === 'up' ? i - 1 : i + 1;
            var tmp = E.fields[i]; E.fields[i] = E.fields[j]; E.fields[j] = tmp;
            E.sel = j;
          } else if (a === 'dup') {
            var c = clone(E.fields[i]);
            c.key = uniqueKey(c.key + '_copy'); c.label = c.label + ' (copy)'; c._keyTouched = true;
            E.fields.splice(i + 1, 0, c); E.sel = i + 1;
          } else if (a === 'del') {
            var f = E.fields[i];
            var dependents = E.fields.filter(function (g) { return g.show_if && g.show_if.field === f.key; });
            E.fields.splice(i, 1);
            dependents.forEach(function (g) { delete g.show_if; });
            if (dependents.length) toast('Conditions removed', dependents.length + ' question(s) depended on “' + f.label + '” and now always show.', 'info');
            E.sel = Math.min(i, E.fields.length - 1);
          }
          formChanged(true);
        };
      });
    });
  }

  function drawFieldEditor() {
    var box = document.getElementById('caFE');
    if (!box) return;
    var f = E.fields[E.sel];
    if (!f) { box.innerHTML = '<div class="ac-empty"><b>Select a question</b>Its settings appear here.</div>'; return; }
    var t = f.type, i = E.sel;
    var earlier = E.fields.slice(0, i).filter(function (g) { return !NO_ANSWER[g.type] && g.type !== 'file'; });
    function fld(id, label, inner, hint, full) {
      return '<div class="ca-field' + (full ? ' full' : '') + '"><label for="caQE_' + id + '">' + esc(label) + '</label>' + inner + (hint ? '<div class="hint">' + hint + '</div>' : '') + '</div>';
    }
    function num(id, k, label, hint, attrs) {
      return fld(id, label, '<input class="form-control" type="number" id="caQE_' + id + '" data-q="' + k + '" data-num' + (attrs || '') + ' value="' + esc(f[k] == null ? '' : f[k]) + '">', hint);
    }
    var h = '<h3>' + esc(typeLabel(t)) + '</h3><div class="ca-grid2">' +
      fld('label', NO_ANSWER[t] ? 'Heading' : 'Question', '<input class="form-control" id="caQE_label" data-q="label" maxlength="200" value="' + esc(f.label) + '">', '', true) +
      (NO_ANSWER[t] ? '' : fld('key', 'Key', '<input class="form-control" id="caQE_key" data-q="key" maxlength="40" value="' + esc(f.key) + '" spellcheck="false">',
        'Stored with each answer and used by conditions. Changing it on a published form breaks conditions that use it.')) +
      fld('type', 'Type', '<select class="form-control form-select" id="caQE_type" data-q="type">' + S.types.map(function (x) {
        var v = x.Type || x.type; return '<option value="' + esc(v) + '"' + (v === t ? ' selected' : '') + '>' + esc(x.Label || x.label) + '</option>'; }).join('') + '</select>') +
      fld('help', t === 'info' ? 'Text' : 'Help text', '<textarea class="form-control" id="caQE_help" data-q="help" rows="2" maxlength="600">' + esc(f.help || '') + '</textarea>', '', true);
    if (!NO_ANSWER[t]) {
      if (!CHOICE[t] || t === 'select') h += fld('placeholder', t === 'checkbox' ? 'Tick box text' : 'Placeholder', '<input class="form-control" id="caQE_placeholder" data-q="placeholder" maxlength="120" value="' + esc(f.placeholder || '') + '">');
      h += fld('width', 'Width', '<select class="form-control form-select" id="caQE_width" data-q="width"><option value=""' + (f.width !== 'half' ? ' selected' : '') + '>Full width</option><option value="half"' + (f.width === 'half' ? ' selected' : '') + '>Half width</option></select>') +
        '<div class="ca-field full" style="display:flex;gap:18px;flex-wrap:wrap">' +
          '<label class="ca-check" for="caQE_required"><input type="checkbox" id="caQE_required" data-q="required"' + (f.required ? ' checked' : '') + '><span>' + (t === 'checkbox' ? 'Must be ticked' : 'Required') + '</span></label>' +
          '<label class="ca-check" for="caQE_pii"><input type="checkbox" id="caQE_pii" data-q="pii"' + (f.pii ? ' checked' : '') + '><span>Personal data (PII)<br><span class="ac-muted" style="font-size:11.5px">Masked in lists, summaries, logs and the assistant; full value only for people handling the request.</span></span></label>' +
        '</div>';
    }
    if (CHOICE[t]) {
      h += '<div class="ca-field full"><span class="lbl">Options</span><div class="ca-opts" id="caOpts">' + (f.options || []).map(function (o, j) {
        return '<div class="ca-opt" data-j="' + j + '"><input class="form-control" aria-label="Option ' + (j + 1) + ' label" data-o="label" value="' + esc(o.label) + '" placeholder="Label">' +
          '<input class="form-control" aria-label="Option ' + (j + 1) + ' value" data-o="value" value="' + esc(o.value) + '" placeholder="value" spellcheck="false">' +
          '<span style="display:flex;gap:4px"><button class="ca-iconbtn" type="button" data-oa="up" aria-label="Move option up"' + (j === 0 ? ' disabled' : '') + '>↑</button>' +
          '<button class="ca-iconbtn" type="button" data-oa="down" aria-label="Move option down"' + (j === f.options.length - 1 ? ' disabled' : '') + '>↓</button>' +
          '<button class="ca-iconbtn" type="button" data-oa="del" aria-label="Remove option">×</button></span></div>';
      }).join('') + '</div><button class="btn btn-ghost btn-sm" type="button" id="caOptAdd" style="margin-top:6px">+ Add option</button>' +
        '<div class="hint">The value is stored with the answer and used by conditions; the label is what people see.</div></div>';
    }
    if (t === 'text' || t === 'textarea') {
      h += num('min_length', 'min_length', 'Minimum length', 'Characters.', ' min="0"') + num('max_length', 'max_length', 'Maximum length', 'Default ' + (t === 'textarea' ? '5000' : '300') + '.', ' min="1"');
    }
    if (t === 'text') {
      h += fld('pattern', 'Pattern (regular expression)', '<input class="form-control" id="caQE_pattern" data-q="pattern" spellcheck="false" value="' + esc(f.pattern || '') + '" placeholder="^[0-9]{9}[VvXx]$">', 'Optional. e.g. NIC: ^([0-9]{9}[VvXx]|[0-9]{12})$') +
        fld('pattern_hint', 'Message when the pattern doesn’t match', '<input class="form-control" id="caQE_pattern_hint" data-q="pattern_hint" value="' + esc(f.pattern_hint || '') + '" placeholder="Enter your NIC number">');
    }
    if (t === 'number' || t === 'currency') h += num('min', 'min', 'Minimum', '', ' step="any"') + num('max', 'max', 'Maximum', '', ' step="any"');
    if (t === 'currency') h += fld('currency', 'Currency', '<input class="form-control" id="caQE_currency" data-q="currency" maxlength="3" value="' + esc(f.currency || 'LKR') + '" style="max-width:100px;text-transform:uppercase">', 'ISO 4217 code, e.g. LKR, USD.');
    if (t === 'date' || t === 'datetime' || t === 'date_range') {
      h += num('min', 'min', 'Earliest (days from today)', '0 = not in the past; 7 = at least a week ahead; −30 = up to a month back. Empty for no limit.', ' step="1"') +
        num('max', 'max', 'Latest (days from today)', 'e.g. 90 = within three months. Empty for no limit.', ' step="1"');
    }
    if (t === 'file') {
      h += '<div class="ca-field full"><span class="lbl">Accepted file types</span><div class="ca-exts">' + S.exts.map(function (x) {
        return '<label class="ca-check" for="caQE_ext_' + x + '"><input type="checkbox" id="caQE_ext_' + x + '" data-ext="' + x + '"' + ((f.accept || []).indexOf(x) >= 0 ? ' checked' : '') + '><span>.' + x + '</span></label>';
      }).join('') + '</div><div class="hint">Executables, scripts and archives are never accepted. Files are checked by content, not just name.</div></div>' +
        num('max_size_mb', 'max_size_mb', 'Max size per file (MB)', 'Up to ' + S.maxMB + ' MB.', ' min="1" max="' + S.maxMB + '"') +
        num('max_files', 'max_files', 'Max number of files', 'Up to 10.', ' min="1" max="10"');
    }
    h += '</div><div style="margin-top:12px" id="caQCond">' + conditionHTML('caQC', f.show_if, earlier, 'Show this only when…') + '</div>';
    box.innerHTML = h;

    box.querySelectorAll('[data-q]').forEach(function (inp) {
      var k = inp.getAttribute('data-q');
      var ev = inp.type === 'checkbox' || inp.tagName === 'SELECT' ? 'change' : 'input';
      inp.addEventListener(ev, function () {
        var val = inp.type === 'checkbox' ? inp.checked : inp.value;
        if (inp.hasAttribute('data-num')) val = inp.value === '' ? null : Number(inp.value);
        if (k === 'currency') val = String(val).toUpperCase();
        if (k === 'key') {
          var old = f.key;
          f._keyTouched = true;
          f.key = val.trim();
          E.fields.forEach(function (g) { if (g.show_if && g.show_if.field === old) g.show_if.field = f.key; });
          delete E.errs.fields[old];
        } else if (val === null || val === '' || val === false) {
          delete f[k];
        } else {
          f[k] = val;
        }
        if (k === 'label' && !f._keyTouched && !NO_ANSWER[f.type]) {
          var old2 = f.key;
          f.key = uniqueKey(keyFrom(val), E.sel);
          E.fields.forEach(function (g) { if (g.show_if && g.show_if.field === old2) g.show_if.field = f.key; });
          var ki = document.getElementById('caQE_key'); if (ki) ki.value = f.key;
        }
        if (k === 'type') {
          if (CHOICE[val] && !(f.options || []).length) f.options = [{ value: 'option_1', label: 'Option 1' }, { value: 'option_2', label: 'Option 2' }];
          if (val === 'file' && !f.accept) { f.accept = ['pdf', 'jpg', 'jpeg', 'png']; f.max_size_mb = 10; f.max_files = 1; }
          if (val === 'currency' && !f.currency) f.currency = 'LKR';
          if (NO_ANSWER[val]) { delete f.required; delete f.pii; }
          formChanged(true);
          return;
        }
        formChanged(false);
      });
    });
    var opts = box.querySelector('#caOpts');
    if (opts) {
      opts.querySelectorAll('.ca-opt').forEach(function (row) {
        var j = +row.getAttribute('data-j');
        row.querySelectorAll('[data-o]').forEach(function (inp) {
          inp.addEventListener('input', function () {
            var o = f.options[j], k = inp.getAttribute('data-o');
            if (k === 'label' && (o.value === '' || o.value === slug(o.label, '_') || /^option_\d+$/.test(o.value))) {
              o.value = slug(inp.value, '_') || o.value;
              row.querySelector('[data-o="value"]').value = o.value;
            }
            o[k] = inp.value;
            formChanged(false);
          });
        });
        row.querySelectorAll('[data-oa]').forEach(function (b) {
          b.onclick = function () {
            var a = b.getAttribute('data-oa');
            if (a === 'del') f.options.splice(j, 1);
            else { var k2 = a === 'up' ? j - 1 : j + 1; var tmp = f.options[j]; f.options[j] = f.options[k2]; f.options[k2] = tmp; }
            formChanged(true);
          };
        });
      });
      box.querySelector('#caOptAdd').onclick = function () {
        var n = (f.options || []).length + 1;
        f.options = f.options || [];
        f.options.push({ value: 'option_' + n, label: 'Option ' + n });
        formChanged(true);
        var rows = box.querySelectorAll('.ca-opt [data-o="label"]');
        if (rows.length) { rows[rows.length - 1].focus(); rows[rows.length - 1].select(); }
      };
    }
    box.querySelectorAll('[data-ext]').forEach(function (cb) {
      cb.onchange = function () {
        var x = cb.getAttribute('data-ext');
        f.accept = (f.accept || []).filter(function (y) { return y !== x; });
        if (cb.checked) f.accept.push(x);
        formChanged(false);
      };
    });
    var condBox = box.querySelector('#caQCond');
    var getC = function () { return f.show_if; };
    var setC = function (c) { if (c) f.show_if = c; else delete f.show_if; };
    var onC = function (redraw) {
      if (redraw) {
        condBox.innerHTML = conditionHTML('caQC', f.show_if, earlier, 'Show this only when…');
        bindCondition(condBox, earlier, getC, setC, onC);
      }
      formChanged(false);
    };
    bindCondition(condBox, earlier, getC, setC, onC);
    if (!editable()) box.querySelectorAll('input,select,textarea,button').forEach(function (x) { x.disabled = true; });
  }

  var pvTimer = null;
  function schedulePreview() { clearTimeout(pvTimer); pvTimer = setTimeout(drawPreview, 180); }
  function drawPreview() {
    var pv = document.getElementById('caPV');
    if (!pv || !window.LCForm) return;
    try {
      LCForm.render(pv, cleanFields(E.fields), {
        upload: function (field, file) { return Promise.resolve({ id: 'preview_' + Date.now(), name: file.name, size: file.size }); },
      });
      if (!E.fields.length) pv.innerHTML = '<div class="ac-muted" style="font-size:13px">The form is empty.</div>';
    } catch (e) {
      pv.innerHTML = '<div class="ca-banner warn">The preview couldn’t be drawn: ' + esc(e.message) + '</div>';
    }
  }

  // ---- versions -------------------------------------------------------------------
  function tabVersions(t) {
    var v = E.view;
    var vs = (v.versions || []).slice().sort(function (a, b) { return b - a; });
    if (!vs.length) { t.innerHTML = '<div class="ac-empty"><b>No form versions yet</b>Build the form and publish it.</div>'; return; }
    t.innerHTML = '<div class="ca-banner">Published versions never change. Each request records the version it was made with.</div><div class="ca-versions">' +
      vs.map(function (n) {
        var label = n === v.form_version ? chip('Live', 'good') : (v.draft && v.draft.version === n ? chip('Draft', 'info') : chip('Earlier', ''));
        return '<div class="ca-ver"><b>Version ' + n + '</b>' + label + '<span class="spacer"></span><button class="btn btn-secondary btn-sm" type="button" data-ro-ok data-v="' + n + '">View</button></div>';
      }).join('') + '</div><div class="ca-panel" style="margin-top:14px" id="caVerPV" hidden><h3 id="caVerT"></h3><div class="ca-preview" id="caVerForm"></div></div>';
    t.querySelectorAll('[data-v]').forEach(function (b) {
      b.disabled = false;
      b.onclick = function () {
        var n = b.getAttribute('data-v');
        LC.get('/api/admin/catalog/services/' + encodeURIComponent(v.id) + '/versions/' + n).then(function (f) {
          var box = document.getElementById('caVerPV');
          box.hidden = false;
          document.getElementById('caVerT').textContent = 'Version ' + f.version + ' · ' + (f.status || '') + (f.published_at ? ' · published ' + new Date(f.published_at).toLocaleDateString('en-GB') : '') + ' · ' + (f.fields || []).length + ' fields';
          LCForm.render(document.getElementById('caVerForm'), f.fields || [], { readOnly: true });
          box.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
        }, function (e) { toast('Couldn’t load', apiErr(e), 'error'); });
      };
    });
  }

  // ---- footer & actions ------------------------------------------------------------
  function drawFoot() {
    var foot = document.getElementById('caEdFoot');
    if (!foot || !E) return;
    var v = E.view, ed = editable(), isLink = E.d.kind === 'link';
    var st = v.status || 'published';
    var h = '';
    if (E.create) {
      h = '<span class="ac-muted" style="font-size:12px">New services start as drafts. Build the form, then publish.</span><span class="spacer"></span>' +
        '<button class="btn btn-ghost" type="button" data-act="close">Cancel</button>' +
        '<button class="btn btn-primary" type="button" data-act="create">Create service</button>';
    } else {
      var hiddenHere = v.tenant_id === 'lgh' && (v.hidden_for || []).indexOf(myTenant()) >= 0;
      var showHide = v.tenant_id === 'lgh' && myTenant() && myTenant() !== 'lgh' && can('service_catalog.update');
      h += (ed && can('service_catalog.delete') && st === 'draft' && !v.form_version ? '<button class="btn btn-danger btn-sm" type="button" data-act="delete">Delete</button>' : '') +
        (ed && st === 'published' ? '<button class="btn btn-ghost btn-sm" type="button" data-act="retire">Retire</button>' : '') +
        (ed && st === 'retired' ? '<button class="btn btn-ghost btn-sm" type="button" data-act="restore">Restore</button>' : '') +
        (showHide ? '<button class="btn btn-ghost btn-sm" type="button" data-act="' + (hiddenHere ? 'show' : 'hide') + '" data-ro-ok>' + (hiddenHere ? 'Show again for my company' : 'Hide for my company') + '</button>' : '') +
        '<span class="spacer"></span>';
      if (ed) {
        if (E.tab === 'form' && !isLink) {
          h += (v.draft ? '<button class="btn btn-ghost" type="button" data-act="discard">Discard draft</button>' : '') +
            '<button class="btn btn-secondary" type="button" data-act="saveform"' + (E.dirty.form ? '' : ' disabled') + '>Save draft</button>';
        } else if (E.tab !== 'versions') {
          h += '<button class="btn btn-secondary" type="button" data-act="savedetails"' + (E.dirty.details ? '' : ' disabled') + '>Save changes</button>';
        }
        if (!isLink && (v.draft || E.dirty.form || st === 'draft')) h += '<button class="btn btn-primary" type="button" data-act="publish">Publish</button>';
      }
      h += '<button class="btn btn-ghost" type="button" data-act="close" data-ro-ok>Close</button>';
    }
    foot.innerHTML = h;
    foot.querySelectorAll('[data-act]').forEach(function (b) { b.onclick = function () { act(b.getAttribute('data-act'), b); }; });
  }

  function busy(btn, p) {
    if (btn) btn.disabled = true;
    return p.then(function (r) { if (btn) btn.disabled = false; return r; }, function (e) { if (btn) btn.disabled = false; throw e; });
  }

  function detailErrors(err) {
    E.errs.details = {};
    E.errs.general = '';
    (err.fields || []).forEach(function (f) { E.errs.details[f.field] = f.message; });
    if (!(err.fields || []).length) E.errs.general = apiErr(err);
    // Jump to the tab holding the first problem.
    var first = (err.fields || [])[0];
    if (first) {
      var tabFor = { department: 'fulfilment', owner_department: 'fulfilment', sla_hours: 'fulfilment', response_hours: 'fulfilment', audience: 'audience' };
      E.tab = tabFor[first.field] || (/^approvals/.test(first.field) ? 'approvals' : 'details');
    } else if (/approval step/i.test(E.errs.general)) E.tab = 'approvals';
    drawEditor();
  }

  function saveDetails(btn) {
    var body = clone(E.d);
    body.approvals = (body.approvals || []).map(function (s) {
      var o = { name: s.name, approver: s.approver };
      if (s.approver === 'role') o.role_id = s.role_id;
      if (s.approver === 'user') o.user_email = s.user_email;
      if (s.when) o.when = s.when;
      return o;
    });
    var p = E.create ? send('POST', '/api/admin/catalog/services', body) : send('PUT', '/api/admin/catalog/services/' + encodeURIComponent(E.view.id), body);
    return busy(btn, p).then(function (s) {
      E.errs.details = {}; E.errs.general = '';
      var wasCreate = E.create;
      upsertService(s);
      toast(wasCreate ? 'Service created' : 'Changes saved', s.name);
      E.dirty.details = false;
      if (wasCreate) {
        var dirtyForm = E.dirty.form;
        return LC.get('/api/admin/catalog/services/' + encodeURIComponent(s.id)).then(function (v) {
          E.create = false; E.view = v; E.d = detailsFrom(v); E.tab = 'form'; E.dirty.form = dirtyForm; drawEditor();
        });
      }
      return refreshView();
    }, function (err) { detailErrors(err); throw err; });
  }

  function saveForm(btn) {
    return busy(btn, send('PUT', '/api/admin/catalog/services/' + encodeURIComponent(E.view.id) + '/form', { fields: cleanFields(E.fields) })).then(function (f) {
      E.errs.fields = {}; E.errs.general = '';
      E.dirty.form = false;
      S.drafts[E.view.id] = true;
      toast('Draft saved', 'Version ' + f.version + ' — not live until you publish.');
      return refreshView(true);
    }, function (err) {
      E.errs.fields = {};
      (err.fields || []).forEach(function (f) { E.errs.fields[f.field] = f.message; });
      E.errs.general = (err.fields || []).length ? 'Some questions need fixing — see the highlighted items.' : apiErr(err);
      drawEditor();
      throw err;
    });
  }

  // Re-read the service (keeps unsaved local form edits unless told to reload).
  function refreshView(reloadForm) {
    return LC.get('/api/admin/catalog/services/' + encodeURIComponent(E.view.id)).then(function (v) {
      E.view = v;
      if (!E.dirty.details) E.d = detailsFrom(v);
      if (reloadForm || !E.dirty.form) {
        var src = v.draft || v.published;
        var sel = E.sel;
        E.fields = clone((src && src.fields) || []);
        E.fields.forEach(function (f) { f._keyTouched = true; });
        E.sel = Math.min(Math.max(sel, 0), E.fields.length - 1);
      }
      S.drafts[v.id] = !!v.draft;
      upsertService(v);
      drawEditor();
    });
  }

  function upsertService(s) {
    var plain = {};
    Object.keys(s).forEach(function (k) { if (['draft', 'published', 'versions', 'editable'].indexOf(k) < 0) plain[k] = s[k]; });
    var i = S.services.findIndex(function (x) { return x.id === plain.id; });
    if (i >= 0) S.services[i] = plain; else S.services.push(plain);
  }

  function act(a, btn) {
    var v = E.view, id = v.id && encodeURIComponent(v.id);
    var fail = function (e) { if (e && !e.fields) toast('Not done', apiErr(e), 'error'); };
    switch (a) {
      case 'close': closeEditor(); return;
      case 'create':
      case 'savedetails': saveDetails(btn).catch(function () {}); return;
      case 'saveform': saveForm(btn).catch(function () {}); return;
      case 'discard':
        confirmBox('Discard the draft?', 'Unpublished form changes are thrown away. The live form stays as it is.', 'Discard draft', true).then(function (ok) {
          if (!ok) return;
          busy(btn, send('DELETE', '/api/admin/catalog/services/' + id + '/form')).then(function () {
            E.dirty.form = false; S.drafts[v.id] = false; toast('Draft discarded', v.name); return refreshView(true);
          }).catch(fail);
        });
        return;
      case 'publish': {
        var chain = Promise.resolve();
        var pre = [];
        if (E.dirty.details) pre.push('your unsaved details');
        if (E.dirty.form) pre.push('the form changes');
        var text = 'People will request with the new form from now on. Requests already made keep the form version they were made with.' +
          (pre.length ? ' This also saves ' + pre.join(' and ') + '.' : '') +
          (v.status === 'draft' ? ' The service becomes visible in the catalog.' : '');
        confirmBox('Publish “' + (E.d.name || v.name) + '”?', text, 'Publish').then(function (ok) {
          if (!ok) return;
          if (E.dirty.form) chain = chain.then(function () { return saveForm(); });
          if (E.dirty.details) chain = chain.then(function () { return saveDetails(); });
          chain.then(function () {
            return busy(btn, send('POST', '/api/admin/catalog/services/' + id + '/publish'));
          }).then(function (s) {
            S.drafts[v.id] = false;
            toast('Published', s.name + ' — form version ' + s.form_version);
            E.dirty.form = false;
            return refreshView(true);
          }).catch(function (e) {
            if (!e) return;
            if (e.fields && !e.fields.length && /approval step/i.test(e.message || '')) { E.errs.general = e.message; E.tab = 'approvals'; drawEditor(); return; }
            fail(e);
          });
        });
        return;
      }
      case 'retire':
        confirmBox('Retire this service?', 'It disappears from the catalog and takes no new requests. Existing requests carry on. You can restore it later.', 'Retire', true).then(function (ok) {
          if (!ok) return;
          busy(btn, send('POST', '/api/admin/catalog/services/' + id + '/retire')).then(function (s) { toast('Retired', s.name); return refreshView(); }).catch(fail);
        });
        return;
      case 'restore':
        busy(btn, send('POST', '/api/admin/catalog/services/' + id + '/restore')).then(function (s) { toast('Restored', s.name); return refreshView(); }).catch(fail);
        return;
      case 'hide':
      case 'show':
        busy(btn, send('POST', '/api/admin/catalog/services/' + id + '/' + a)).then(function (s) {
          toast(a === 'hide' ? 'Hidden for your company' : 'Visible again', s.name);
          upsertService(s); E.view.hidden_for = s.hidden_for; drawFoot(); drawEditor();
        }).catch(fail);
        return;
      case 'delete':
        confirmBox('Delete “' + v.name + '”?', 'This draft has never been published, so no requests use it. This can’t be undone.', 'Delete', true).then(function (ok) {
          if (!ok) return;
          busy(btn, send('DELETE', '/api/admin/catalog/services/' + id)).then(function () {
            S.services = S.services.filter(function (x) { return x.id !== v.id; });
            toast('Deleted', v.name);
            closeEditor(true);
          }).catch(fail);
        });
        return;
    }
  }

  // ---- start -----------------------------------------------------------------------
  function start(m) {
    S.me = m;
    if (!can('service_catalog.create') && !can('service_catalog.update') && !can('service_catalog.delete')) {
      root.innerHTML = '<div class="ac-panel"><div class="ac-empty"><b>No access</b>Managing the catalog needs the “Service catalog: add, edit or delete” permission.</div></div>';
      return;
    }
    loadAll().catch(function (e) {
      root.innerHTML = '<div class="ac-panel"><div class="ac-empty"><b>Couldn’t load the catalog</b>' + esc(apiErr(e)) + '</div></div>';
    });
  }

  if (!window.LC || !LC.token()) {
    root.innerHTML = '<div class="ac-panel"><div class="ac-empty"><b>Sign in through the portal service</b>Catalog management needs the portal backend.</div></div>';
  } else if (window.LCAccess && window.LCAccess.status === 'active') {
    start(window.LCAccess);
  } else {
    document.addEventListener('lc-access', function (e) { start(e.detail); }, { once: true });
    LC.me().catch(function () {
      root.innerHTML = '<div class="ac-panel"><div class="ac-empty"><b>Can’t reach the portal service</b>Start the backend and reload this page.</div></div>';
    });
  }

  // For tests / debugging in the console.
  window.__catalogAdmin = { state: S, editor: function () { return E; } };
})();
