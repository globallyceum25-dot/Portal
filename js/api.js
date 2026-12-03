/* ============================================================
   LYCEUM CONNECT — Frontend API client + access gate
   Thin wrapper over the Go backend. Holds the session token, attaches
   it to requests, and (when signed in through the backend) checks the
   account's status and permissions on every page:
     - pending / suspended / rejected accounts go to access.html
     - window.LCAccess = { user, status, roles, permissions }
     - LC.can('module.action') for showing/hiding controls
     - elements with data-requires="module.action" (comma = any of)
       stay hidden unless the account holds one of those permissions,
       including elements other scripts add later
     - links (sidebar and in-page) to pages the account can't use are
       hidden, and opening such a page directly shows "no access"
     - an "Access Control" link is added to the sidebar for admins
   Without a backend session (Supabase-only mode) nothing is hidden here;
   Supabase's own rules apply.
   The backend still enforces every permission; this only shapes the UI.
   ============================================================ */
(function () {
  'use strict';

  // Where the backend is. Local development: its own port (8090). Anywhere
  // else (portal.lgh.lk): the same site, under /api, so no cross-site calls.
  // A page can override this with window.LC_API_BASE.
  var host = location.hostname;
  var localDev = location.protocol === 'file:' || host === 'localhost' || host === '127.0.0.1' ||
    host === '[::1]' || /\.localhost$/.test(host);
  var BASE = window.LC_API_BASE != null ? String(window.LC_API_BASE).replace(/\/$/, '')
    : (localDev ? 'http://localhost:8090' : '');
  // Page name with .html, also when the server drops it (portal.lgh.lk/catalog-admin).
  var page = location.pathname.split('/').pop() || 'index.html';
  if (!/\.html$/.test(page)) page += '.html';
  var onLogin = /^login(\.html)?$/.test(page);
  var onAccess = /^access(\.html)?$/.test(page);

  function token() { return localStorage.getItem('lc-token') || ''; }

  function toAccessPage() {
    if (!onAccess && !onLogin) location.href = 'access.html';
  }

  // A Supabase sign-in proves who someone is; the backend decides what they
  // may do. When a page has a Supabase session but no (or an expired)
  // backend session, exchange the Supabase token for one, quietly. One
  // exchange at a time per page.
  var renewing = null;
  function renewFromSupabase() {
    if (renewing) return renewing;
    renewing = (async function () {
      try {
        var sb = window.LCSupabaseReady ? await window.LCSupabaseReady : null;
        if (!sb) return false;
        var s = (await sb.auth.getSession()).data.session;
        if (!s || !s.access_token) return false;
        var r = await fetch(BASE + '/api/auth/supabase', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ access_token: s.access_token }),
        });
        if (!r.ok) return false;
        var d = await r.json();
        if (!d || !d.token) return false;
        localStorage.setItem('lc-token', d.token);
        localStorage.setItem('lc-auth-session', 'true');
        mePromise = null;
        return true;
      } catch (e) { return false; }
    })();
    renewing.then(function () { renewing = null; });
    return renewing;
  }

  async function hasSupabaseSession() {
    try {
      var sb = window.LCSupabaseReady ? await window.LCSupabaseReady : null;
      return !!(sb && (await sb.auth.getSession()).data.session);
    } catch (e) { return false; }
  }

  async function req(method, path, body, retried) {
    var res = await fetch(BASE + path, {
      method: method,
      headers: Object.assign(
        { 'Content-Type': 'application/json' },
        token() ? { Authorization: 'Bearer ' + token() } : {}
      ),
      body: body ? JSON.stringify(body) : undefined,
    });
    var data = {};
    try { data = await res.json(); } catch (e) {}
    if (res.status === 401) {
      // Expired or unknown backend session: renew it from the Supabase
      // sign-in if there is one, and retry once.
      localStorage.removeItem('lc-token');
      if (!retried && !onLogin && await renewFromSupabase()) return req(method, path, body, true);
      if (!(await hasSupabaseSession())) {
        localStorage.removeItem('lc-auth-session');
        if (!onLogin) location.href = 'login.html';
      }
      throw new Error('unauthorized');
    }
    if (res.status === 403 && data && typeof data.code === 'string' && data.code.indexOf('account_') === 0) {
      toAccessPage();
    }
    if (!res.ok) {
      var err = new Error((data && data.error) || res.statusText);
      err.status = res.status;
      err.code = data && data.code;
      err.permission = data && data.permission;
      err.fields = data && data.fields; // per-question errors from form validation
      throw err;
    }
    return data;
  }

  // Decode (not verify) the JWT payload for display: name, email, subject.
  function claims() {
    var t = token();
    if (!t) return null;
    try {
      var p = t.split('.')[1].replace(/-/g, '+').replace(/_/g, '/');
      return JSON.parse(decodeURIComponent(escape(atob(p))));
    } catch (e) { return null; }
  }

  var mePromise = null;

  function storeSession(d) {
    LC.setToken(d.token);
    localStorage.setItem('lc-auth-session', 'true');
    mePromise = null;
    return d;
  }

  var LC = {
    base: BASE,
    token: token,
    claims: claims,
    setToken: function (t) { localStorage.setItem('lc-token', t); },
    clear: function () {
      localStorage.removeItem('lc-token');
      localStorage.removeItem('lc-auth-session');
      mePromise = null;
    },
    get: function (p) { return req('GET', p); },
    post: function (p, b) { return req('POST', p, b); },
    put: function (p, b) { return req('PUT', p, b); },
    patch: function (p, b) { return req('PATCH', p, b); },
    del: function (p) { return req('DELETE', p); },

    // Sign in by email only — local development backend (DEV_AUTH) only.
    // Grants nothing: new accounts wait for approval.
    devLogin: async function (email, name) {
      return storeSession(await req('POST', '/api/auth/dev-login', { email: email, name: name }));
    },
    // Exchange a Supabase access token for a backend session.
    supabaseLogin: async function (accessToken) {
      return storeSession(await req('POST', '/api/auth/supabase', { access_token: accessToken }));
    },

    // Upload one file for a file question on a service's form (multipart,
    // not JSON). Resolves {id, name, size, content_type}.
    upload: async function (serviceId, fieldKey, file) {
      var fd = new FormData();
      fd.append('service_id', serviceId);
      fd.append('field', fieldKey);
      fd.append('file', file, file.name);
      var res = await fetch(BASE + '/api/uploads', {
        method: 'POST',
        headers: token() ? { Authorization: 'Bearer ' + token() } : {},
        body: fd,
      });
      var data = {};
      try { data = await res.json(); } catch (e) {}
      if (res.status === 401) { LC.clear(); if (!onLogin) location.href = 'login.html'; throw new Error('unauthorized'); }
      if (!res.ok) {
        var err = new Error((data && (data.error || data.message)) || 'Upload failed (' + res.status + ')');
        err.status = res.status;
        throw err;
      }
      return data;
    },
    // Fetch a request attachment (needs the bearer token, so not a plain link).
    fetchFile: async function (ref, id) {
      var res = await fetch(BASE + '/api/requests/' + encodeURIComponent(ref) + '/files/' + encodeURIComponent(id), {
        headers: token() ? { Authorization: 'Bearer ' + token() } : {},
      });
      if (!res.ok) {
        var data = {};
        try { data = await res.json(); } catch (e) {}
        throw new Error((data && data.error) || 'Couldn’t download the file (' + res.status + ')');
      }
      return res.blob();
    },

    // Backend health: { ok, devAuth } (ok=false when unreachable).
    status: async function () {
      try {
        var c = new AbortController();
        var t = setTimeout(function () { c.abort(); }, 1500);
        var r = await fetch(BASE + '/api/healthz', { signal: c.signal });
        clearTimeout(t);
        if (!r.ok) return { ok: false, devAuth: false };
        var d = await r.json();
        return { ok: true, devAuth: !!d.dev_auth };
      } catch (e) { return { ok: false, devAuth: false }; }
    },
    health: async function () { return (await LC.status()).ok; },

    // The signed-in account: { user, status, roles, permissions }. Cached
    // for the page; pass true to refresh.
    me: function (refresh) {
      if (!token()) return Promise.resolve(null);
      if (refresh || !mePromise) {
        mePromise = req('GET', '/api/me').catch(function (e) { mePromise = null; throw e; });
      }
      return mePromise;
    },
    // Whether the account holds a permission ("module.action"), optionally
    // at a minimum scope (own < department < company < group).
    can: function (key, minScope) {
      var a = window.LCAccess;
      if (!a || !a.permissions) return false;
      var s = a.permissions[key];
      if (!s) return false;
      if (!minScope) return true;
      var order = ['own', 'department', 'company', 'group'];
      return order.indexOf(s) >= order.indexOf(minScope);
    },
    canAny: function (keys) {
      return String(keys).split(',').some(function (k) { return LC.can(k.trim()); });
    },
  };

  window.LC = LC;

  // ---- Page gate ---------------------------------------------------------------
  var ADMIN_KEYS = 'users.view,roles.view,audit.view,companies.create';
  var CATALOG_ADMIN_KEYS = 'service_catalog.create,service_catalog.update';

  // What each page needs. Pages not listed are open to every active account.
  var PAGE_NEEDS = {
    'dashboards.html': 'reports.view',
    'service-catalog.html': 'service_catalog.view',
    'request-form.html': 'requests.create',
    'request-tracking.html': 'requests.view',
    'knowledge-center.html': 'knowledge.view',
    'announcements.html': 'announcements.view',
    'employee-directory.html': 'directory.view',
    'employee.html': 'directory.view',
    'meeting-transcription.html': 'meetings.view,meetings.create',
    'tasks.html': 'tasks.view',
    'access-admin.html': ADMIN_KEYS,
    'catalog-admin.html': CATALOG_ADMIN_KEYS,
  };
  LC.pageNeeds = PAGE_NEEDS;

  function pageOf(href) {
    if (!href || /^(https?:|mailto:|tel:|#|javascript:)/i.test(href)) return '';
    return href.split('#')[0].split('?')[0].split('/').pop();
  }

  var accessKnown = false;

  function applyPermissionVisibility(root) {
    if (!accessKnown) return;
    var scope = root && root.querySelectorAll ? root : document;
    var nodes = Array.prototype.slice.call(scope.querySelectorAll('[data-requires], a[href]'));
    if (scope !== document && scope.matches && scope.matches('[data-requires], a[href]')) nodes.push(scope);
    nodes.forEach(function (el) {
      var need = el.getAttribute('data-requires');
      if (need == null && el.tagName === 'A') need = PAGE_NEEDS[pageOf(el.getAttribute('href'))];
      if (!need) return;
      var ok = LC.canAny(need);
      el.toggleAttribute('data-perm-hidden', !ok);
      if (el.hasAttribute('data-requires')) el.hidden = !ok;
    });
  }
  LC.applyPermissionVisibility = applyPermissionVisibility;

  function blockPage() {
    var need = PAGE_NEEDS[page];
    if (!need || page === 'access-admin.html' || page === 'catalog-admin.html' || LC.canAny(need)) return;
    var main = document.querySelector('main.page-content, main');
    if (!main) return;
    main.innerHTML = '<div style="max-width:520px;margin:48px auto;text-align:center;padding:32px;border:1px solid var(--border);' +
      'border-radius:18px;background:var(--surface)"><div style="font-size:30px;margin-bottom:10px">🔒</div>' +
      '<h1 style="font-size:20px;font-weight:800;color:var(--text-primary);margin-bottom:6px">You don’t have access to this page</h1>' +
      '<p style="color:var(--text-secondary);font-size:14px;line-height:1.5">Your roles don’t include it. If you need it for your work, ask your company administrator.</p>' +
      '<a href="index.html" class="btn btn-primary" style="margin-top:16px;display:inline-flex">Back to dashboard</a></div>';
  }

  // Hide gated elements until permissions are known (no flash of buttons),
  // and keep hidden ones hidden even if a script sets their display.
  var style = document.createElement('style');
  style.textContent = 'html.lc-perm-loading [data-requires]{visibility:hidden!important}' +
    '[data-perm-hidden]{display:none!important}';
  (document.head || document.documentElement).appendChild(style);

  function permissionsReady() {
    accessKnown = true;
    document.documentElement.classList.remove('lc-perm-loading');
    applyPermissionVisibility();
    addAdminNav();
    blockPage();
    // Keep applying to anything other scripts render later.
    new MutationObserver(function (muts) {
      muts.forEach(function (m) {
        m.addedNodes.forEach(function (n) { if (n.nodeType === 1) applyPermissionVisibility(n); });
      });
    }).observe(document.body, { childList: true, subtree: true });
  }

  function addAdminNav() {
    var links = [];
    if (LC.canAny(ADMIN_KEYS)) links.push({ href: 'access-admin.html', label: 'Access Control',
      icon: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/>' });
    if (LC.canAny(CATALOG_ADMIN_KEYS)) links.push({ href: 'catalog-admin.html', label: 'Service Catalog',
      icon: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><path d="M14 17.5h7M17.5 14v7"/>' });
    if (!links.length) return;
    var nav = document.querySelector('.sidebar-nav');
    if (!nav || nav.querySelector('[data-admin-nav]')) return;
    var label = document.createElement('div');
    label.className = 'sidebar-section-label';
    label.setAttribute('data-admin-nav', '');
    label.textContent = 'Administration';
    nav.appendChild(label);
    links.forEach(function (l) {
      var a = document.createElement('a');
      a.href = l.href;
      a.className = 'nav-item' + (page === l.href || page + '.html' === l.href ? ' active' : '');
      a.setAttribute('data-admin-nav', '');
      a.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' +
        l.icon + '</svg><span class="nav-item-text">' + l.label + '</span>';
      nav.appendChild(a);
    });
  }


  function ready(fn) {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', fn);
    else fn();
  }

  // The account's access, once known (null without an active backend session).
  LC.access = function () {
    return LC.me().then(function (m) { return m && m.status === 'active' ? m : null; }, function () { return null; });
  };

  function startGate() {
    document.documentElement.classList.add('lc-perm-loading');
    LC.me().then(function (m) {
      if (!m) return;
      window.LCAccess = m;
      if (m.status !== 'active') { toAccessPage(); return; }
      ready(function () {
        permissionsReady();
        document.dispatchEvent(new CustomEvent('lc-access', { detail: m }));
      });
    }).catch(function () {
      // Backend unreachable: show the page as it is.
      document.documentElement.classList.remove('lc-perm-loading');
    });
  }

  if (!onLogin) {
    if (token()) {
      sessionStorage.removeItem('lc-renewed');
      startGate();
    } else {
      // Signed in with Supabase only (e.g. the backend was down at sign-in):
      // get a backend session now so permissions and admin pages apply.
      // Page scripts chose their mode at load, so reload once to start them
      // with the session (guarded against loops).
      renewFromSupabase().then(function (ok) {
        if (!ok) return;
        if (sessionStorage.getItem('lc-renewed') !== location.pathname) {
          sessionStorage.setItem('lc-renewed', location.pathname);
          location.reload();
        } else {
          startGate();
        }
      });
    }
  }
})();
