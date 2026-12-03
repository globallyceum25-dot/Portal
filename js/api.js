/* ============================================================
   LYCEUM CONNECT — Frontend API client + access gate
   Thin wrapper over the Go backend. Holds the session token, attaches
   it to requests, and (when signed in through the backend) checks the
   account's status and permissions on every page:
     - pending / suspended / rejected accounts go to access.html
     - window.LCAccess = { user, status, roles, permissions }
     - LC.can('module.action') for showing/hiding controls
     - elements with data-requires="module.action" (comma = any of)
       stay hidden unless the account holds one of those permissions
     - an "Access Control" link is added to the sidebar for admins
   The backend still enforces every permission; this only shapes the UI.
   ============================================================ */
(function () {
  'use strict';

  var BASE = (window.LC_API_BASE) || 'http://localhost:8090';
  var page = location.pathname.split('/').pop() || 'index.html';
  var onLogin = /^login(\.html)?$/.test(page);
  var onAccess = /^access(\.html)?$/.test(page);

  function token() { return localStorage.getItem('lc-token') || ''; }

  function toAccessPage() {
    if (!onAccess && !onLogin) location.href = 'access.html';
  }

  async function req(method, path, body) {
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
      localStorage.removeItem('lc-token');
      localStorage.removeItem('lc-auth-session');
      if (!onLogin) location.href = 'login.html';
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

    // Backend health: { ok, devAuth } (ok=false when unreachable).
    status: async function () {
      try {
        var c = new AbortController();
        var t = setTimeout(function () { c.abort(); }, 1500);
        var r = await fetch(BASE + '/healthz', { signal: c.signal });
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

  function applyPermissionVisibility(root) {
    (root || document).querySelectorAll('[data-requires]').forEach(function (el) {
      el.hidden = !LC.canAny(el.getAttribute('data-requires'));
    });
  }
  LC.applyPermissionVisibility = applyPermissionVisibility;

  function addAdminNav() {
    if (!LC.canAny(ADMIN_KEYS)) return;
    var nav = document.querySelector('.sidebar-nav');
    if (!nav || nav.querySelector('[data-admin-nav]')) return;
    var label = document.createElement('div');
    label.className = 'sidebar-section-label';
    label.setAttribute('data-admin-nav', '');
    label.textContent = 'Administration';
    var a = document.createElement('a');
    a.href = 'access-admin.html';
    a.className = 'nav-item' + (/^access-admin(\.html)?$/.test(page) ? ' active' : '');
    a.setAttribute('data-admin-nav', '');
    a.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z"/><path d="m9 12 2 2 4-4"/></svg><span class="nav-item-text">Access Control</span>';
    nav.appendChild(label);
    nav.appendChild(a);
  }

  function ready(fn) {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', fn);
    else fn();
  }

  if (token() && !onLogin) {
    LC.me().then(function (m) {
      if (!m) return;
      window.LCAccess = m;
      if (m.status !== 'active') { toAccessPage(); return; }
      ready(function () {
        applyPermissionVisibility();
        addAdminNav();
        document.dispatchEvent(new CustomEvent('lc-access', { detail: m }));
      });
    }).catch(function () { /* backend unreachable: keep the page as is */ });
  } else {
    // No backend session: anything gated on a permission stays hidden.
    ready(function () { applyPermissionVisibility(); });
  }
})();
