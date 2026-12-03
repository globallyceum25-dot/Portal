/* ============================================================
   LYCEUM CONNECT — Access Control (admin)
   Approve accounts, manage roles and their module permissions,
   review access, manage companies, read the audit log.
   Every action is checked again by the backend; the UI only offers
   what the signed-in account's permissions allow.
   ============================================================ */
(function () {
  'use strict';

  var root = document.getElementById('acRoot');
  var SCOPES = ['own', 'department', 'company', 'group'];
  var SCOPE_LABEL = { own: 'Own', department: 'Department', company: 'Company', group: 'All companies' };
  var ACTION_ORDER = ['view', 'create', 'update', 'delete', 'approve', 'review', 'fulfil', 'export'];
  var ACTION_LABEL = { view: 'View', create: 'Add', update: 'Edit', delete: 'Delete', approve: 'Approve', review: 'IT review', fulfil: 'Fulfil', export: 'Export' };
  var STATUS_CHIP = { pending: 'info', active: 'good', suspended: 'bad', rejected: 'warn' };

  var state = { me: null, tab: null, companies: [], roles: [], users: [], catalog: null };

  // ---- helpers -------------------------------------------------------------------
  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }
  function toast(title, msg, type) {
    if (window.showToast) window.showToast(title, msg || '', type || 'success');
  }
  function fail(err) { toast('Not done', (err && err.message) || 'Something went wrong.', 'error'); }
  function can(key, min) { return window.LC && LC.can(key, min); }
  function scopeRank(s) { return SCOPES.indexOf(s); }
  function myScope(key) { return (state.me && state.me.permissions && state.me.permissions[key]) || ''; }
  function fmtDate(v) {
    if (!v) return '—';
    var d = new Date(v);
    if (isNaN(d)) return '—';
    return d.toLocaleDateString('en-GB', { day: '2-digit', month: 'short', year: 'numeric' });
  }
  function fmtDateTime(v) {
    var d = new Date(v);
    if (isNaN(d)) return '—';
    return d.toLocaleString('en-GB', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' });
  }
  function companyName(id) {
    if (!id) return '—';
    var c = state.companies.find(function (x) { return x.id === id; });
    return c ? c.name : id;
  }
  function roleName(id) {
    var r = state.roles.find(function (x) { return x.id === id; });
    return r ? r.name : id;
  }
  function userName(id) {
    if (!id) return '—';
    if (id === 'bootstrap') return 'System (first admin)';
    var u = state.users.find(function (x) { return x.id === id; });
    return u ? (u.name || u.email) : id;
  }
  function chip(text, kind) { return '<span class="ac-chip ' + (kind || '') + '">' + esc(text) + '</span>'; }
  function empty(title, text) { return '<div class="ac-empty"><b>' + esc(title) + '</b>' + esc(text) + '</div>'; }
  function person(u) {
    return '<div class="ac-person"><b>' + esc(u.name || u.email) + '</b><span>' + esc(u.email) + '</span></div>';
  }
  function slug(name) {
    return String(name).toLowerCase()
      .replace(/\(private\)|\bprivate\b|\blimited\b|\bltd\b|\(pvt\)/g, ' ')
      .replace(/&/g, ' and ').replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60);
  }

  // Can the signed-in admin hand out this role? (Every grant must be within
  // their own permissions — the backend enforces the same rule.)
  function coverable(role) {
    return (role.grants || []).every(function (g) {
      var mine = myScope(g.module + '.' + g.action);
      return mine && scopeRank(mine) >= scopeRank(g.scope);
    });
  }
  // Roles assignable in a company: group-wide ones plus that company's own.
  function rolesFor(tenantId) {
    return state.roles.filter(function (r) { return !r.tenant_id || r.tenant_id === tenantId; });
  }
  // Companies this admin may place accounts into.
  function placeableCompanies(key) {
    if (can(key, 'group')) return state.companies;
    var mine = state.me.user.tenant_id;
    return state.companies.filter(function (c) { return c.id === mine; });
  }

  // ---- modal --------------------------------------------------------------------
  function modal(opts) {
    var overlay = document.createElement('div');
    overlay.className = 'ac-modal-overlay';
    overlay.innerHTML = '<div class="ac-modal' + (opts.wide ? ' wide' : '') + '" role="dialog" aria-modal="true" aria-label="' + esc(opts.title) + '">' +
      '<header><h2>' + esc(opts.title) + '</h2><button class="x" type="button" aria-label="Close">×</button></header>' +
      '<div class="body">' + opts.body + '<div class="ac-error" hidden></div></div>' +
      '<footer>' + (opts.footer || '') + '</footer></div>';
    function close() { overlay.remove(); document.removeEventListener('keydown', onKey); }
    function onKey(e) { if (e.key === 'Escape') close(); }
    overlay.addEventListener('click', function (e) { if (e.target === overlay) close(); });
    overlay.querySelector('.x').onclick = close;
    document.addEventListener('keydown', onKey);
    document.body.appendChild(overlay);
    var first = overlay.querySelector('input, select, textarea, button.btn-primary');
    if (first) first.focus();
    return {
      el: overlay, close: close,
      $: function (sel) { return overlay.querySelector(sel); },
      error: function (msg) { var e = overlay.querySelector('.ac-error'); e.textContent = msg || ''; e.hidden = !msg; },
    };
  }
  // Run an async action from a modal button, showing errors inside the modal.
  function busy(m, btn, fn) {
    btn.disabled = true;
    m.error('');
    return Promise.resolve().then(fn).then(function (r) { return r; }, function (err) {
      btn.disabled = false;
      m.error((err && err.message) || 'Something went wrong.');
    });
  }
  function reasonDialog(title, label, confirmText, danger, onOk) {
    var m = modal({
      title: title,
      body: '<div class="ac-field"><label class="form-label" for="acReason">' + esc(label) + '</label>' +
        '<textarea class="form-control" id="acReason" rows="3" maxlength="500"></textarea></div>',
      footer: '<button class="btn btn-ghost" type="button" data-x>Cancel</button>' +
        '<button class="btn ' + (danger ? 'btn-danger' : 'btn-primary') + '" type="button" data-ok>' + esc(confirmText) + '</button>',
    });
    m.$('[data-x]').onclick = m.close;
    m.$('[data-ok]').onclick = function () {
      var btn = this;
      busy(m, btn, function () { return onOk(m.$('#acReason').value.trim()).then(m.close); });
    };
  }

  // ---- data -------------------------------------------------------------------------
  function loadCompanies() {
    return LC.get('/api/companies').then(function (d) { state.companies = d.companies || []; });
  }
  function loadRoles() {
    if (!can('roles.view')) return Promise.resolve();
    return LC.get('/api/admin/roles').then(function (d) { state.roles = d.roles || []; });
  }
  function loadUsers() {
    if (!can('users.view')) return Promise.resolve();
    return LC.get('/api/admin/users').then(function (d) { state.users = d.users || []; });
  }
  function loadCatalog() {
    if (state.catalog || !can('roles.view')) return Promise.resolve();
    return LC.get('/api/admin/permissions').then(function (d) { state.catalog = d.modules || []; });
  }
  function refresh() {
    return Promise.all([loadCompanies(), loadRoles(), loadUsers()]).then(render);
  }

  // ---- layout -------------------------------------------------------------------------
  var TABS = [
    { id: 'approvals', label: 'Approvals', need: 'users.view' },
    { id: 'accounts', label: 'Accounts', need: 'users.view' },
    { id: 'roles', label: 'Roles & permissions', need: 'roles.view' },
    { id: 'review', label: 'Access review', need: 'users.view' },
    { id: 'companies', label: 'Companies', need: 'companies.create' },
    { id: 'audit', label: 'Audit log', need: 'audit.view' },
  ];

  function render() {
    var tabs = TABS.filter(function (t) { return can(t.need); });
    if (!tabs.length) {
      root.innerHTML = '<div class="ac-panel">' + empty('No access', 'Your roles don’t include any administration permissions.') + '</div>';
      return;
    }
    if (!state.tab || !tabs.some(function (t) { return t.id === state.tab; })) {
      state.tab = (location.hash || '').slice(1);
      if (!tabs.some(function (t) { return t.id === state.tab; })) state.tab = tabs[0].id;
    }
    var pending = state.users.filter(function (u) { return u.status === 'pending'; }).length;
    var active = state.users.filter(function (u) { return u.status === 'active'; }).length;
    var suspended = state.users.filter(function (u) { return u.status === 'suspended'; }).length;
    var stats = can('users.view')
      ? '<div class="ac-stats">' +
          '<div class="ac-stat"><b>' + pending + '</b><span>Waiting for approval</span></div>' +
          '<div class="ac-stat"><b>' + active + '</b><span>Active accounts</span></div>' +
          '<div class="ac-stat"><b>' + suspended + '</b><span>Suspended</span></div>' +
          (can('roles.view') ? '<div class="ac-stat"><b>' + state.roles.length + '</b><span>Roles</span></div>' : '') +
        '</div>'
      : '';
    root.innerHTML = stats +
      '<div class="ac-tabs" role="tablist">' + tabs.map(function (t) {
        var count = t.id === 'approvals' && pending ? '<span class="count">' + pending + '</span>' : '';
        return '<button type="button" role="tab" data-tab="' + t.id + '" aria-selected="' + (t.id === state.tab) + '"' +
          (t.id === state.tab ? ' class="active"' : '') + '>' + esc(t.label) + count + '</button>';
      }).join('') + '</div>' +
      '<section class="ac-panel" id="acPanel"></section>';
    root.querySelectorAll('[data-tab]').forEach(function (b) {
      b.onclick = function () { state.tab = b.getAttribute('data-tab'); history.replaceState(null, '', '#' + state.tab); render(); };
    });
    var panel = document.getElementById('acPanel');
    ({ approvals: renderApprovals, accounts: renderAccounts, roles: renderRoles, review: renderReview,
       companies: renderCompanies, audit: renderAudit })[state.tab](panel);
  }

  // ---- approvals ----------------------------------------------------------------------
  function renderApprovals(panel) {
    var list = state.users.filter(function (u) { return u.status === 'pending'; });
    if (!list.length) {
      panel.innerHTML = empty('No one is waiting', 'New sign-ins appear here once they ask to join a company you manage.');
      return;
    }
    panel.innerHTML = '<div class="ac-table-wrap"><table class="ac-table"><thead><tr>' +
      '<th>Person</th><th>Asked to join</th><th>Note</th><th>Signed up</th><th></th></tr></thead><tbody>' +
      list.map(function (u) {
        var asked = u.requested_tenant_id
          ? esc(companyName(u.requested_tenant_id)) + (u.requested_department ? '<div class="ac-muted">' + esc(u.requested_department) + '</div>' : '')
          : '<span class="ac-muted">Not chosen yet</span>';
        return '<tr><td>' + person(u) + (u.status_reason ? '<div class="ac-muted">' + esc(u.status_reason) + '</div>' : '') + '</td>' +
          '<td>' + asked + '</td><td>' + (u.request_note ? esc(u.request_note) : '<span class="ac-muted">—</span>') + '</td>' +
          '<td>' + fmtDate(u.created_at) + '</td><td><div class="ac-actions">' +
          (can('users.approve') ? '<button class="btn btn-primary btn-sm" data-approve="' + esc(u.id) + '">Approve</button>' +
            '<button class="btn btn-secondary btn-sm" data-reject="' + esc(u.id) + '">Reject</button>' : '') +
          (can('users.delete') ? '<button class="btn btn-ghost btn-sm" data-del="' + esc(u.id) + '" title="Delete this sign-up">Delete</button>' : '') +
          '</div></td></tr>';
      }).join('') + '</tbody></table></div>';
    panel.querySelectorAll('[data-approve]').forEach(function (b) { b.onclick = function () { accessDialog(findUser(b.dataset.approve), 'approve'); }; });
    panel.querySelectorAll('[data-reject]').forEach(function (b) {
      b.onclick = function () {
        var u = findUser(b.dataset.reject);
        reasonDialog('Reject ' + (u.name || u.email), 'Reason (shown to the person)', 'Reject request', true, function (reason) {
          return LC.post('/api/admin/users/' + encodeURIComponent(u.id) + '/reject', { reason: reason })
            .then(function () { toast('Request rejected', u.email); return refresh(); });
        });
      };
    });
    panel.querySelectorAll('[data-del]').forEach(function (b) {
      b.onclick = function () {
        var u = findUser(b.dataset.del);
        if (!confirm('Delete the sign-up for ' + u.email + '? They can sign up again later.')) return;
        LC.del('/api/admin/users/' + encodeURIComponent(u.id)).then(function () { toast('Sign-up deleted', u.email); return refresh(); }, fail);
      };
    });
  }

  function findUser(id) { return state.users.find(function (u) { return u.id === id; }); }

  // Approve a pending account, or change an approved account's access.
  function accessDialog(u, mode) {
    var key = mode === 'approve' ? 'users.approve' : 'users.update';
    var companies = placeableCompanies(key);
    var tenant = mode === 'approve' ? (u.requested_tenant_id || u.tenant_id) : u.tenant_id;
    if (!companies.some(function (c) { return c.id === tenant; })) tenant = companies.length ? companies[0].id : '';
    var dept = mode === 'approve' ? (u.requested_department || u.department || '') : (u.department || '');
    var selected = mode === 'approve' ? [] : (u.role_ids || []).slice();
    if (mode === 'approve' && !selected.length) selected = ['employee'];

    var m = modal({
      title: (mode === 'approve' ? 'Approve ' : 'Change access for ') + (u.name || u.email),
      body: '<p class="ac-muted" style="margin-bottom:12px">' + esc(u.email) + '</p>' +
        '<div class="ac-field"><label class="form-label" for="acCompany">Company</label>' +
          '<select class="form-control form-select" id="acCompany">' + companies.map(function (c) {
            return '<option value="' + esc(c.id) + '"' + (c.id === tenant ? ' selected' : '') + '>' + esc(c.name) + '</option>';
          }).join('') + '</select>' +
          (companies.length < 2 ? '<div class="hint">You can only place accounts in your own company.</div>' : '') + '</div>' +
        '<div class="ac-field"><label class="form-label" for="acDept">Department</label>' +
          '<input class="form-control" id="acDept" maxlength="120" value="' + esc(dept) + '" placeholder="e.g. Finance">' +
          '<div class="hint">Department-level permissions compare this name, so spell it the same way for everyone in a team.</div></div>' +
        '<div class="ac-field"><label class="form-label">Roles</label><div class="ac-rolepick" id="acRoles"></div></div>' +
        (mode === 'approve' ? '<div class="ac-field"><label class="form-label" for="acNote">Note for the audit log (optional)</label>' +
          '<input class="form-control" id="acNote" maxlength="500"></div>' : ''),
      footer: '<button class="btn btn-ghost" type="button" data-x>Cancel</button>' +
        '<button class="btn btn-primary" type="button" data-ok>' + (mode === 'approve' ? 'Approve account' : 'Save access') + '</button>',
    });
    function drawRoles() {
      var t = m.$('#acCompany').value;
      var box = m.$('#acRoles');
      var list = rolesFor(t);
      box.innerHTML = list.length ? list.map(function (r) {
        var ok = coverable(r);
        var on = selected.indexOf(r.id) >= 0;
        return '<label class="' + (ok ? '' : 'disabled') + '" title="' + (ok ? '' : 'This role has access you don’t hold') + '">' +
          '<input type="checkbox" value="' + esc(r.id) + '"' + (on ? ' checked' : '') + (ok ? '' : ' disabled') + '>' +
          '<span>' + esc(r.name) + (r.tenant_id ? '' : ' <span class="ac-muted">· all companies</span>') +
          '<small>' + esc(r.description || '') + '</small></span></label>';
      }).join('') : '<span class="ac-muted">No roles available.</span>';
      box.querySelectorAll('input').forEach(function (i) {
        i.onchange = function () {
          selected = selected.filter(function (x) { return x !== i.value; });
          if (i.checked) selected.push(i.value);
        };
      });
    }
    m.$('#acCompany').onchange = function () {
      var t = this.value;
      selected = selected.filter(function (id) { return rolesFor(t).some(function (r) { return r.id === id; }); });
      drawRoles();
    };
    drawRoles();
    m.$('[data-x]').onclick = m.close;
    m.$('[data-ok]').onclick = function () {
      var btn = this;
      var body = { tenant_id: m.$('#acCompany').value, department: m.$('#acDept').value.trim(), role_ids: selected };
      if (!body.role_ids.length) { m.error('Choose at least one role.'); return; }
      busy(m, btn, function () {
        var path = '/api/admin/users/' + encodeURIComponent(u.id) + (mode === 'approve' ? '/approve' : '/access');
        if (mode === 'approve') body.note = m.$('#acNote').value.trim();
        return (mode === 'approve' ? LC.post(path, body) : LC.put(path, body)).then(function () {
          m.close();
          toast(mode === 'approve' ? 'Account approved' : 'Access updated', u.email);
          return refresh();
        });
      });
    };
  }

  // ---- accounts -----------------------------------------------------------------------
  var acctFilter = { status: '', q: '' };
  function renderAccounts(panel) {
    panel.innerHTML = '<div class="ac-toolbar">' +
        '<input class="form-control" id="acSearch" placeholder="Search name, email, department" value="' + esc(acctFilter.q) + '">' +
        '<select class="form-control form-select" id="acStatus" style="max-width:180px">' +
          ['', 'active', 'pending', 'suspended', 'rejected'].map(function (s) {
            return '<option value="' + s + '"' + (s === acctFilter.status ? ' selected' : '') + '>' + (s ? s.charAt(0).toUpperCase() + s.slice(1) : 'All statuses') + '</option>';
          }).join('') + '</select>' +
        '<span class="spacer"></span>' +
        (can('users.create') ? '<button class="btn btn-primary btn-sm" id="acInvite">Add person</button>' : '') +
      '</div><div id="acAcctTable"></div>';
    var search = panel.querySelector('#acSearch');
    search.oninput = function () { acctFilter.q = this.value; drawAccounts(); };
    panel.querySelector('#acStatus').onchange = function () { acctFilter.status = this.value; drawAccounts(); };
    if (panel.querySelector('#acInvite')) panel.querySelector('#acInvite').onclick = inviteDialog;
    drawAccounts();
  }

  function drawAccounts() {
    var box = document.getElementById('acAcctTable');
    var q = acctFilter.q.trim().toLowerCase();
    var list = state.users.filter(function (u) {
      if (acctFilter.status && u.status !== acctFilter.status) return false;
      if (!q) return true;
      return [u.name, u.email, u.department, companyName(u.tenant_id)].join(' ').toLowerCase().indexOf(q) >= 0;
    });
    if (!list.length) { box.innerHTML = empty('No accounts match', 'Try another search or status.'); return; }
    var meId = state.me.user.id;
    box.innerHTML = '<div class="ac-table-wrap"><table class="ac-table"><thead><tr>' +
      '<th>Person</th><th>Company</th><th>Department</th><th>Roles</th><th>Status</th><th>Last sign-in</th><th></th></tr></thead><tbody>' +
      list.map(function (u) {
        var self = u.id === meId;
        var acts = '';
        if (!self && can('users.update') && (u.status === 'active' || u.status === 'suspended')) {
          acts += '<button class="btn btn-secondary btn-sm" data-edit="' + esc(u.id) + '">Change access</button>';
          acts += u.status === 'active'
            ? '<button class="btn btn-ghost btn-sm" data-suspend="' + esc(u.id) + '">Suspend</button>'
            : '<button class="btn btn-ghost btn-sm" data-reactivate="' + esc(u.id) + '">Reactivate</button>';
        }
        if (!self && u.status === 'pending' && can('users.approve')) acts += '<button class="btn btn-primary btn-sm" data-approve="' + esc(u.id) + '">Approve</button>';
        if (!self && u.status === 'rejected' && can('users.approve')) acts += '<button class="btn btn-secondary btn-sm" data-approve="' + esc(u.id) + '">Reconsider</button>';
        if (self) acts = '<span class="ac-muted">You</span>';
        var roles = (u.status === 'active' || u.status === 'suspended')
          ? (u.role_ids || []).map(function (id) { return chip(roleName(id)); }).join('') || '<span class="ac-muted">—</span>'
          : '<span class="ac-muted">—</span>';
        return '<tr><td>' + person(u) + '</td>' +
          '<td>' + esc(companyName(u.tenant_id || u.requested_tenant_id)) + '</td>' +
          '<td>' + esc(u.department || u.requested_department || '—') + '</td>' +
          '<td>' + roles + '</td>' +
          '<td>' + chip(u.status, STATUS_CHIP[u.status]) + (u.status_reason && u.status !== 'pending' ? '<div class="ac-muted">' + esc(u.status_reason) + '</div>' : '') + '</td>' +
          '<td>' + fmtDate(u.last_login_at) + '</td>' +
          '<td><div class="ac-actions">' + acts + '</div></td></tr>';
      }).join('') + '</tbody></table></div>';
    box.querySelectorAll('[data-edit]').forEach(function (b) { b.onclick = function () { accessDialog(findUser(b.dataset.edit), 'edit'); }; });
    box.querySelectorAll('[data-approve]').forEach(function (b) { b.onclick = function () { accessDialog(findUser(b.dataset.approve), 'approve'); }; });
    box.querySelectorAll('[data-suspend]').forEach(function (b) {
      b.onclick = function () {
        var u = findUser(b.dataset.suspend);
        reasonDialog('Suspend ' + (u.name || u.email), 'Reason (required, kept in the audit log)', 'Suspend access', true, function (reason) {
          if (!reason) return Promise.reject(new Error('Give a reason for the suspension.'));
          return LC.post('/api/admin/users/' + encodeURIComponent(u.id) + '/suspend', { reason: reason })
            .then(function () { toast('Access suspended', u.email); return refresh(); });
        });
      };
    });
    box.querySelectorAll('[data-reactivate]').forEach(function (b) {
      b.onclick = function () {
        var u = findUser(b.dataset.reactivate);
        LC.post('/api/admin/users/' + encodeURIComponent(u.id) + '/reactivate', {})
          .then(function () { toast('Access restored', u.email); return refresh(); }, fail);
      };
    });
  }

  function inviteDialog() {
    var companies = placeableCompanies('users.create');
    var selected = ['employee'];
    var m = modal({
      title: 'Add a person',
      body: '<p class="ac-muted" style="margin-bottom:12px">Creates an approved account. They get access as soon as they sign in with this email.</p>' +
        '<div class="ac-field"><label class="form-label" for="acEmail">Work email</label><input class="form-control" id="acEmail" type="email" maxlength="200"></div>' +
        '<div class="ac-field"><label class="form-label" for="acName">Full name</label><input class="form-control" id="acName" maxlength="120"></div>' +
        '<div class="ac-field"><label class="form-label" for="acCompany">Company</label><select class="form-control form-select" id="acCompany">' +
          companies.map(function (c) { return '<option value="' + esc(c.id) + '">' + esc(c.name) + '</option>'; }).join('') + '</select></div>' +
        '<div class="ac-field"><label class="form-label" for="acDept">Department</label><input class="form-control" id="acDept" maxlength="120"></div>' +
        '<div class="ac-field"><label class="form-label">Roles</label><div class="ac-rolepick" id="acRoles"></div></div>',
      footer: '<button class="btn btn-ghost" type="button" data-x>Cancel</button><button class="btn btn-primary" type="button" data-ok>Add person</button>',
    });
    function drawRoles() {
      var list = rolesFor(m.$('#acCompany').value);
      m.$('#acRoles').innerHTML = list.map(function (r) {
        var ok = coverable(r);
        return '<label class="' + (ok ? '' : 'disabled') + '"><input type="checkbox" value="' + esc(r.id) + '"' +
          (selected.indexOf(r.id) >= 0 ? ' checked' : '') + (ok ? '' : ' disabled') + '><span>' + esc(r.name) +
          '<small>' + esc(r.description || '') + '</small></span></label>';
      }).join('');
      m.$('#acRoles').querySelectorAll('input').forEach(function (i) {
        i.onchange = function () { selected = selected.filter(function (x) { return x !== i.value; }); if (i.checked) selected.push(i.value); };
      });
    }
    m.$('#acCompany').onchange = drawRoles;
    drawRoles();
    m.$('[data-x]').onclick = m.close;
    m.$('[data-ok]').onclick = function () {
      var btn = this;
      var body = { email: m.$('#acEmail').value.trim(), name: m.$('#acName').value.trim(), tenant_id: m.$('#acCompany').value,
        department: m.$('#acDept').value.trim(), role_ids: selected };
      if (!body.email) { m.error('Enter their work email.'); return; }
      if (!body.role_ids.length) { m.error('Choose at least one role.'); return; }
      busy(m, btn, function () {
        return LC.post('/api/admin/users', body).then(function () { m.close(); toast('Person added', body.email); return refresh(); });
      });
    };
  }

  // ---- roles ---------------------------------------------------------------------------
  function renderRoles(panel) {
    var list = state.roles.slice().sort(function (a, b) {
      if (a.locked !== b.locked) return a.locked ? -1 : 1;
      if (a.system !== b.system) return a.system ? -1 : 1;
      return a.name.localeCompare(b.name);
    });
    panel.innerHTML = '<div class="ac-toolbar"><span class="ac-muted">A role is a set of permissions. Everyone holding a role gets its changes on their next click.</span>' +
      '<span class="spacer"></span>' + (can('roles.create') ? '<button class="btn btn-primary btn-sm" id="acNewRole">New role</button>' : '') + '</div>' +
      '<div class="ac-roles">' + list.map(function (r) {
        var badges = (r.locked ? chip('Locked', 'warn') : r.system ? chip('Built-in', 'info') : chip('Custom', 'good')) +
          chip(r.tenant_id ? companyName(r.tenant_id) : 'All companies') +
          chip((r.grants || []).length + ' permissions') + chip(r.holders + (r.holders === 1 ? ' person' : ' people'));
        return '<article class="ac-role"><h3>' + esc(r.name) + '</h3><p>' + esc(r.description || 'No description.') + '</p>' +
          '<div class="meta">' + badges + '</div>' +
          '<div class="ac-actions" style="justify-content:flex-start"><button class="btn btn-secondary btn-sm" data-role="' + esc(r.id) + '">' +
          (r.locked || !canEditRole(r) ? 'View permissions' : 'Edit permissions') + '</button></div></article>';
      }).join('') + '</div>';
    if (panel.querySelector('#acNewRole')) panel.querySelector('#acNewRole').onclick = function () { loadCatalog().then(function () { roleDialog(null); }, fail); };
    panel.querySelectorAll('[data-role]').forEach(function (b) {
      b.onclick = function () {
        var r = state.roles.find(function (x) { return x.id === b.dataset.role; });
        loadCatalog().then(function () { roleDialog(r); }, fail);
      };
    });
  }

  function canEditRole(r) {
    if (r.locked) return false;
    if (!r.tenant_id) return can('roles.update', 'group');
    return can('roles.update') && (can('roles.update', 'group') || r.tenant_id === state.me.user.tenant_id) && coverable(r);
  }

  function roleDialog(role) {
    var editable = role ? canEditRole(role) : true;
    var grants = {};
    (role ? role.grants : []).forEach(function (g) { grants[g.module + '.' + g.action] = g.scope; });
    var groupAdmin = can('roles.create', 'group');
    var companyOpts = '';
    if (!role) {
      companyOpts = groupAdmin
        ? '<option value="">All companies (group-wide)</option>' + state.companies.map(function (c) {
            return '<option value="' + esc(c.id) + '">' + esc(c.name) + '</option>'; }).join('')
        : '<option value="' + esc(state.me.user.tenant_id) + '">' + esc(companyName(state.me.user.tenant_id)) + '</option>';
    }
    var actions = ACTION_ORDER.filter(function (a) {
      return state.catalog.some(function (mod) { return mod.actions.indexOf(a) >= 0; });
    });
    var matrix = '<table class="ac-matrix"><thead><tr><th>Module</th>' + actions.map(function (a) {
      return '<th>' + esc(ACTION_LABEL[a] || a) + '</th>'; }).join('') + '</tr></thead><tbody>' +
      state.catalog.map(function (mod) {
        return '<tr><td><b>' + esc(mod.label) + '</b><span>' + esc(mod.description) + '</span></td>' + actions.map(function (a) {
          if (mod.actions.indexOf(a) < 0) return '<td class="na">·</td>';
          var key = mod.key + '.' + a;
          var cur = grants[key] || '';
          var mine = myScope(key);
          var opts = '<option value="">—</option>' + mod.scopes.map(function (s) {
            var allowed = mine && scopeRank(mine) >= scopeRank(s);
            return '<option value="' + s + '"' + (s === cur ? ' selected' : '') + (allowed || s === cur ? '' : ' disabled') + '>' + esc(SCOPE_LABEL[s]) + '</option>';
          }).join('');
          return '<td><select data-key="' + esc(key) + '" aria-label="' + esc(mod.label + ' ' + (ACTION_LABEL[a] || a)) + '"' +
            (editable ? '' : ' disabled') + (cur ? ' class="on"' : '') + '>' + opts + '</select></td>';
        }).join('') + '</tr>';
      }).join('') + '</tbody></table>';

    var m = modal({
      wide: true,
      title: role ? (editable ? 'Edit role: ' : 'Role: ') + role.name : 'New role',
      body: '<div class="grid grid-2" style="gap:12px">' +
          '<div class="ac-field"><label class="form-label" for="acRName">Name</label><input class="form-control" id="acRName" maxlength="80" value="' + esc(role ? role.name : '') + '"' +
            (role && (role.system || !editable) ? ' disabled' : '') + '></div>' +
          '<div class="ac-field"><label class="form-label" for="acRCompany">Applies to</label>' + (role
            ? '<input class="form-control" disabled value="' + esc(role.tenant_id ? companyName(role.tenant_id) : 'All companies (group-wide)') + '">'
            : '<select class="form-control form-select" id="acRCompany">' + companyOpts + '</select>') + '</div>' +
        '</div>' +
        '<div class="ac-field"><label class="form-label" for="acRDesc">Description</label><input class="form-control" id="acRDesc" maxlength="300" value="' + esc(role ? role.description : '') + '"' + (editable ? '' : ' disabled') + '></div>' +
        '<p class="ac-legend"><b>Scope</b> sets how much data each permission covers: <b>Own</b> (what the person created or is assigned), ' +
          '<b>Department</b> (their department), <b>Company</b> (their company) or <b>All companies</b>. Options above your own access are greyed out.' +
          (role && role.locked ? ' <b>This role is locked.</b>' : '') + (role && !role.locked && !editable ? ' You can view this role but not change it.' : '') + '</p>' +
        '<div class="ac-table-wrap">' + matrix + '</div>',
      footer: (role && editable && !role.system && can('roles.delete') ? '<button class="btn btn-danger" type="button" data-del style="margin-right:auto">Delete role</button>' : '') +
        '<button class="btn btn-ghost" type="button" data-x>' + (editable ? 'Cancel' : 'Close') + '</button>' +
        (editable ? '<button class="btn btn-primary" type="button" data-ok>' + (role ? 'Save role' : 'Create role') + '</button>' : ''),
    });
    m.el.querySelectorAll('select[data-key]').forEach(function (s) {
      s.onchange = function () { s.classList.toggle('on', !!s.value); };
    });
    m.$('[data-x]').onclick = m.close;
    if (m.$('[data-del]')) {
      m.$('[data-del]').onclick = function () {
        var btn = this;
        if (role.holders > 0) { m.error(role.holders + ' account(s) still hold this role. Give them another role first.'); return; }
        if (!confirm('Delete the role "' + role.name + '"?')) return;
        busy(m, btn, function () {
          return LC.del('/api/admin/roles/' + encodeURIComponent(role.id)).then(function () { m.close(); toast('Role deleted', role.name); return refresh(); });
        });
      };
    }
    if (!editable) return;
    m.$('[data-ok]').onclick = function () {
      var btn = this;
      var out = [];
      m.el.querySelectorAll('select[data-key]').forEach(function (s) {
        if (!s.value) return;
        var k = s.getAttribute('data-key'), i = k.lastIndexOf('.');
        out.push({ module: k.slice(0, i), action: k.slice(i + 1), scope: s.value });
      });
      var body = { name: m.$('#acRName').value.trim(), description: m.$('#acRDesc').value.trim(), grants: out };
      if (!body.name) { m.error('Give the role a name.'); return; }
      if (!role) body.tenant_id = m.$('#acRCompany').value;
      busy(m, btn, function () {
        var p = role ? LC.put('/api/admin/roles/' + encodeURIComponent(role.id), body) : LC.post('/api/admin/roles', body);
        return p.then(function () { m.close(); toast(role ? 'Role saved' : 'Role created', body.name); return refresh(); });
      });
    };
  }

  // ---- access review -------------------------------------------------------------------
  function renderReview(panel) {
    panel.innerHTML = '<div class="ac-empty"><b>Loading…</b></div>';
    LC.get('/api/admin/access-review').then(function (d) {
      var rows = d.accounts || [];
      if (!rows.length) { panel.innerHTML = empty('Nothing to review', 'Approved accounts appear here.'); return; }
      var flagged = rows.filter(function (r) { return (r.flags || []).length; }).length;
      panel.innerHTML = '<div class="ac-toolbar"><span class="ac-muted">Review who has access at least every quarter. ' +
        flagged + ' of ' + rows.length + ' accounts have something to check. Privileged accounts are listed first.</span></div>' +
        '<div class="ac-table-wrap"><table class="ac-table"><thead><tr><th>Person</th><th>Company</th><th>Roles</th><th>Permissions</th><th>Last sign-in</th><th>Check</th></tr></thead><tbody>' +
        rows.map(function (r) {
          var u = r.user;
          return '<tr><td>' + person(u) + '</td><td>' + esc(companyName(u.tenant_id)) + (u.department ? '<div class="ac-muted">' + esc(u.department) + '</div>' : '') + '</td>' +
            '<td>' + (r.roles || []).map(function (n) { return chip(n); }).join('') + '</td><td>' + r.permissions + '</td>' +
            '<td>' + fmtDate(u.last_login_at) + '</td><td>' + ((r.flags || []).map(function (f) {
              return chip(f, /suspend|90|never/.test(f) ? 'warn' : 'info');
            }).join('') || chip('OK', 'good')) + '</td></tr>';
        }).join('') + '</tbody></table></div>';
    }, function (err) { panel.innerHTML = empty('Couldn’t load the review', err.message); });
  }

  // ---- companies --------------------------------------------------------------------------
  function hierarchyCompanies() {
    var out = [], seen = {};
    (typeof SECTORS_DATA !== 'undefined' ? SECTORS_DATA : []).forEach(function (sec) {
      (sec.companies || []).forEach(function (c) {
        var id = slug(c.name);
        if (id && !seen[id]) { seen[id] = 1; out.push({ id: id, name: c.name }); }
      });
    });
    return out;
  }

  function renderCompanies(panel) {
    var existing = {};
    state.companies.forEach(function (c) { existing[c.id] = 1; existing[slug(c.name)] = 1; });
    var missing = hierarchyCompanies().filter(function (c) { return !existing[c.id]; });
    panel.innerHTML = '<div class="ac-toolbar">' +
        '<input class="form-control" id="acCoName" placeholder="Company name" maxlength="160">' +
        '<input class="form-control" id="acCoId" placeholder="Short id, e.g. ncg-express" maxlength="60" style="max-width:220px">' +
        '<button class="btn btn-primary btn-sm" id="acCoAdd">Add company</button><span class="spacer"></span>' +
        (missing.length ? '<button class="btn btn-secondary btn-sm" id="acCoImport">Import ' + missing.length + ' from the company hierarchy</button>' : '') +
      '</div>' +
      '<div class="ac-table-wrap"><table class="ac-table"><thead><tr><th>Company</th><th>Id</th><th>People</th></tr></thead><tbody>' +
      state.companies.map(function (c) {
        var n = state.users.filter(function (u) { return u.tenant_id === c.id && u.status === 'active'; }).length;
        return '<tr><td>' + esc(c.name) + '</td><td class="ac-muted">' + esc(c.id) + '</td><td>' + n + '</td></tr>';
      }).join('') + '</tbody></table></div>';
    var nameIn = panel.querySelector('#acCoName'), idIn = panel.querySelector('#acCoId');
    nameIn.oninput = function () { if (!idIn.dataset.touched) idIn.value = slug(nameIn.value); };
    idIn.oninput = function () { idIn.dataset.touched = '1'; };
    panel.querySelector('#acCoAdd').onclick = function () {
      var body = { id: idIn.value.trim(), name: nameIn.value.trim() };
      if (!body.name || !body.id) { toast('Not done', 'Enter a name and an id.', 'error'); return; }
      LC.post('/api/admin/companies', body).then(function () { toast('Company added', body.name); return refresh(); }, fail);
    };
    var imp = panel.querySelector('#acCoImport');
    if (imp) imp.onclick = function () {
      imp.disabled = true;
      var done = 0, failed = 0;
      function wait(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
      // Paced, and retried when the API's rate limit (429) pushes back.
      function add(c, tries) {
        return LC.post('/api/admin/companies', c).then(function () { done++; }, function (err) {
          if (err && err.status === 429 && tries < 5) return wait(600 * (tries + 1)).then(function () { return add(c, tries + 1); });
          if (err && err.status === 409) { done++; return; } // already there
          failed++;
        });
      }
      missing.reduce(function (p, c) {
        return p.then(function () {
          imp.textContent = 'Importing ' + (done + failed + 1) + ' of ' + missing.length + '…';
          return add(c, 0).then(function () { return wait(80); });
        });
      }, Promise.resolve()).then(function () {
        toast('Companies imported', done + ' added' + (failed ? ', ' + failed + ' failed' : '') + '.', failed ? 'error' : 'success');
        return refresh();
      });
    };
  }

  // ---- audit log --------------------------------------------------------------------------
  function describeValue(k, v) {
    if (Array.isArray(v)) {
      if (k === 'roles') return v.map(roleName).join(', ') || 'none';
      if (v.length && v[0] && v[0].module) {
        return v.map(function (g) { return g.module + '.' + g.action + ' @ ' + g.scope; }).join(', ');
      }
      return v.join(', ') || 'none';
    }
    if (v && typeof v === 'object') return '(' + describeMeta(v) + ')';
    if (k === 'company') return companyName(v);
    return String(v);
  }
  function describeMeta(meta) {
    if (!meta) return '';
    var parts = [];
    Object.keys(meta).forEach(function (k) {
      var v = meta[k];
      if (v == null || v === '') return;
      parts.push(k.replace(/_/g, ' ') + ': ' + describeValue(k, v));
    });
    return parts.join(' · ');
  }
  function describeTarget(t) {
    if (!t) return '';
    var i = t.indexOf(':');
    var kind = t.slice(0, i), id = t.slice(i + 1);
    if (kind === 'user') return userName(id);
    if (kind === 'role') return 'Role ' + roleName(id);
    if (kind === 'company') return companyName(id);
    return t;
  }
  function renderAudit(panel) {
    panel.innerHTML = '<div class="ac-empty"><b>Loading…</b></div>';
    LC.get('/api/admin/audit').then(function (d) {
      var rows = d.entries || [];
      if (!rows.length) { panel.innerHTML = empty('No entries yet', 'Changes to accounts, roles and requests are recorded here.'); return; }
      panel.innerHTML = '<div class="ac-table-wrap"><table class="ac-table"><thead><tr><th>When</th><th>Who</th><th>What</th><th>On</th><th>Details</th></tr></thead><tbody>' +
        rows.map(function (e) {
          return '<tr><td>' + fmtDateTime(e.created_at) + '</td><td>' + esc(userName(e.actor_id)) + '</td>' +
            '<td>' + chip(e.action, /suspend|reject|delete|mismatch/.test(e.action) ? 'warn' : /approve|created|bootstrap/.test(e.action) ? 'good' : '') + '</td>' +
            '<td>' + esc(describeTarget(e.target)) + '</td><td class="ac-audit-meta">' + esc(describeMeta(e.meta)) + '</td></tr>';
        }).join('') + '</tbody></table></div>';
    }, function (err) { panel.innerHTML = empty('Couldn’t load the audit log', err.message); });
  }

  // ---- start -------------------------------------------------------------------------------
  window.addEventListener('hashchange', function () {
    var t = (location.hash || '').slice(1);
    if (state.me && t && t !== state.tab) { state.tab = t; render(); }
  });

  function start(m) {
    state.me = m;
    refresh().catch(function (err) {
      root.innerHTML = '<div class="ac-panel">' + empty('Couldn’t load', (err && err.message) || 'The portal service is unavailable.') + '</div>';
    });
  }

  if (!window.LC || !LC.token()) {
    root.innerHTML = '<div class="ac-panel">' + empty('Sign in through the portal service', 'Access Control needs the portal backend. Sign out and sign in again with it running.') + '</div>';
  } else if (window.LCAccess && window.LCAccess.status === 'active') {
    start(window.LCAccess);
  } else {
    document.addEventListener('lc-access', function (e) { start(e.detail); }, { once: true });
    LC.me().catch(function () {
      root.innerHTML = '<div class="ac-panel">' + empty('Can’t reach the portal service', 'Start the backend and reload this page.') + '</div>';
    });
  }
})();
