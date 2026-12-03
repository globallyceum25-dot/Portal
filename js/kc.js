/* ============================================================
   LYCEUM CONNECT — Knowledge Center (view-only)
   Modern document library. Clicking a document opens a
   read-only reader — no download / no print.

   Documents come from real sources only: Supabase `documents`
   when signed in there, else the Go backend (GET /api/documents).
   No source / no rows → "No documents yet". The reader shows the
   document's real metadata and a link to the file when one is on
   record; it never invents document text.
   ============================================================ */
(function () {
  'use strict';
  var $ = function (id) { return document.getElementById(id); };
  function esc(s) { return String(s == null ? '' : s).replace(/[&<>"]/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]; }); }

  /* ---------------- data ---------------- */
  var CAT = {
    'hr-policies': { label: 'Human Resources Policies', icon: '👥', color: '#4F6EF7', bg: 'var(--primary-50)' },
    'it-policies': { label: 'IT Policies & Security', icon: '🛡️', color: '#7C3AED', bg: 'rgba(124,58,237,.10)' },
    'operations':  { label: 'Operations & Facilities', icon: '⚙️', color: '#0D9488', bg: 'rgba(13,148,136,.10)' },
    'finance':     { label: 'Finance', icon: '💰', color: '#D97706', bg: 'rgba(245,158,11,.12)' },
    'legal':       { label: 'Legal & Compliance', icon: '⚖️', color: '#EF4444', bg: 'rgba(239,68,68,.10)' },
    'templates':   { label: 'Forms & Templates', icon: '📝', color: '#059669', bg: 'rgba(16,185,129,.12)' }
  };
  var TYPE = { PDF: 'type-pdf', Word: 'type-word', Excel: 'type-excel' };

  var DOCS = [];   // filled from Supabase (documents table) once signed in
  var byId = {}; DOCS.forEach(function (d) { byId[d.id] = d; });

  /* ---------------- reader content (real metadata only) ---------------- */
  function genPages(d) {
    var catLabel = (CAT[d.cat] && CAT[d.cat].label) || d.type || 'Document';
    var meta = [d.type, d.version ? 'Version ' + d.version : '', d.updated ? 'Updated ' + d.updated : ''].filter(Boolean).join(' · ');
    var body = '<div class="pg-cover"><div class="pg-crest">' + esc(d.icon || '📄') + '</div>' +
      '<h1>' + esc(d.title) + '</h1><div class="sub">' + esc(catLabel) + (d.company ? ' · ' + esc(d.company) : '') + '</div>' +
      (meta ? '<div class="sub">' + esc(meta) + '</div>' : '') +
      (d.tags && d.tags.length ? '<div class="sub">' + esc(d.tags.join(', ')) + '</div>' : '') +
      '</div>';
    if (d.summary) body += '<div class="pg-h">Summary</div><p class="pg-p">' + esc(d.summary) + '</p>';
    if (d.url && /^https?:\/\//i.test(d.url)) {
      body += '<p class="pg-p"><a href="' + esc(d.url) + '" target="_blank" rel="noopener" style="color:var(--primary);font-weight:600">Open the document ↗</a></p>';
    } else {
      body += '<p class="pg-p" style="color:var(--text-tertiary)">The document file isn’t available in the portal yet.</p>';
    }
    return wrapPages(d, [body]);
  }
  function wrapPages(d, pages) {
    var n = pages.length;
    return pages.map(function (html, i) {
      return '<div class="doc-page" id="rdpg-' + i + '"><div class="wm">LYCEUM · VIEW ONLY</div>' + html +
        '<div class="pg-foot"><span>' + esc(d.title) + ' · Confidential</span><span>Page ' + (i + 1) + ' of ' + n + '</span></div></div>';
    }).join('');
  }

  /* ---------------- render library ---------------- */
  function typeIcon(t) { return t === 'Excel' ? 'XLS' : t === 'Word' ? 'DOC' : 'PDF'; }
  function fmt(n) { return n >= 1000 ? (n / 1000).toFixed(n % 1000 === 0 ? 0 : 1) + 'k' : n; }
  function metaLine(d) {
    return [d.type, d.pages ? d.pages + ' page' + (d.pages === 1 ? '' : 's') : '', d.version ? 'v' + d.version : '', d.updated ? 'Updated ' + d.updated : '']
      .filter(Boolean).join(' · ');
  }
  function viewsText(d) { return typeof d.views === 'number' ? fmt(d.views) + ' views' : ''; }

  var CAT_OTHER = { label: 'Other Documents', icon: '📄', color: '#64748B', bg: 'var(--bg-tertiary)' };
  function catOf(d) { return CAT[d.cat] || CAT_OTHER; }

  function renderFeatured() {
    var feat = DOCS.filter(function (d) { return d.featured; });
    $('featuredSection').style.display = feat.length ? '' : 'none';
    $('featuredSection').innerHTML = feat.map(function (d, i) {
      var c = catOf(d);
      return '<div class="featured-card" data-open="' + esc(d.id) + '" style="--i:' + i + '; --fc-color:' + c.color + '; --fc-bg:' + c.bg + '; --fc-glow:' + c.color + '2e">' +
        '<div class="fc-header"><span class="fc-icon">' + esc(d.icon || '📄') + '</span><span class="fc-badge">' + esc(c.label.split(' ')[0]) + '</span></div>' +
        '<div class="fc-title">' + esc(d.title) + '</div>' +
        '<div class="fc-meta">' + [d.pages ? d.pages + ' pages' : '', d.updated ? 'Updated ' + d.updated : '', viewsText(d)].filter(Boolean).map(function (t) { return '<span>' + esc(t) + '</span>'; }).join('') + '</div>' +
        '<span class="fc-view">View document <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg></span>' +
        '</div>';
    }).join('');
  }

  function docRow(d) {
    return '<button class="doc-row" data-open="' + esc(d.id) + '" data-search="' + esc([d.title, d.summary, d.type, (d.tags || []).join(' ')].filter(Boolean).join(' ').toLowerCase()) + '" type="button">' +
      '<span class="dr-ic ' + (TYPE[d.type] || 'type-pdf') + '">' + typeIcon(d.type) + '</span>' +
      '<span class="dr-main"><span class="dr-title">' + esc(d.title) + '</span><span class="dr-sub">' + esc(metaLine(d)) + '</span></span>' +
      '<span class="dr-views">' + esc(viewsText(d)) + '</span>' +
      '<span class="dr-view">View <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z"/><circle cx="12" cy="12" r="3"/></svg></span>' +
      '</button>';
  }

  function renderSections() {
    var html = Object.keys(CAT).concat('other').map(function (catKey) {
      var docs = DOCS.filter(function (d) { return catKey === 'other' ? !CAT[d.cat] : d.cat === catKey; });
      if (!docs.length) return '';
      var c = CAT[catKey] || CAT_OTHER;
      return '<div class="doc-list-section" data-doc-cat="' + catKey + '">' +
        '<div class="dls-head"><span class="si" style="background:' + c.bg + '">' + c.icon + '</span><h3>' + esc(c.label) + '</h3><span class="cnt">' + docs.length + ' document' + (docs.length === 1 ? '' : 's') + '</span></div>' +
        docs.map(docRow).join('') + '</div>';
    }).join('');
    if (!DOCS.length) {
      html = '<div class="doc-list-section" data-doc-cat="empty"><div class="dls-head"><span class="si" style="background:var(--bg-tertiary)">📂</span><h3>No documents yet</h3></div>' +
        '<p style="margin:0;padding:4px 2px 8px;color:var(--text-secondary);font-size:13px">Policies, manuals and forms published by your administrators will appear here.</p></div>';
    }
    $('documentListsContainer').innerHTML = html;
  }

  // Header stats (total, added this month, most viewed) from the live catalogue.
  function renderStats() {
    var cnts = document.querySelectorAll('.kc-stats .cnt[data-to]');
    var now = new Date();
    var thisMonth = DOCS.filter(function (d) {
      var t = d.created_at ? new Date(d.created_at) : null;
      return t && t.getFullYear() === now.getFullYear() && t.getMonth() === now.getMonth();
    }).length;
    if (cnts[0]) cnts[0].dataset.to = DOCS.length;
    if (cnts[1]) cnts[1].dataset.to = thisMonth;
    // "Most viewed" only when real view counts exist.
    var top = DOCS.filter(function (d) { return d.views > 0; }).sort(function (a, b) { return b.views - a.views; })[0];
    var big = document.querySelector('.kc-stats .big');
    if (big) big.textContent = top ? top.title : '—';
    var ft = $('featuredTitle'); if (ft) ft.style.display = DOCS.some(function (d) { return d.featured; }) ? '' : 'none';
  }

  // Most-viewed documents as quick-access chips.
  function renderRecent() {
    var top = DOCS.filter(function (d) { return d.views > 0; }).sort(function (a, b) { return b.views - a.views; }).slice(0, 4);
    var title = $('recentRow').previousElementSibling;
    if (title) title.style.display = top.length ? '' : 'none';
    $('recentRow').innerHTML = top.map(function (d) {
      return '<div class="recent-chip" data-open="' + esc(d.id) + '">' + (d.icon || '📄') + ' ' + esc(d.title) + '</div>';
    }).join('');
  }

  /* ---------------- reader (view-only) ---------------- */
  var reader = { pages: 0, page: 0, zoom: 1 };
  window.openDoc = function (id) {
    var d = byId[id]; if (!d) return;
    openViewer(d);
    if (typeof d.views === 'number') d.views++; // reflect a view
  };
  function openViewer(d) {
    reader.doc = d;
    $('rdIc').textContent = typeIcon(d.type);
    $('rdIc').className = 'rd-ic ' + (TYPE[d.type] || 'type-pdf');
    $('rdTitle').textContent = d.title;
    $('rdMeta').textContent = [metaLine(d), viewsText(d)].filter(Boolean).join(' · ');
    $('rdPages').innerHTML = genPages(d);
    reader.pages = $('rdPages').querySelectorAll('.doc-page').length;
    reader.page = 0; reader.zoom = 1;
    applyZoom(); updatePageLabel();
    $('rdBody').scrollTop = 0;
    $('rdRead').textContent = 'Mark as read'; $('rdRead').disabled = false;
    $('rdOverlay').classList.add('show');
    $('rdOverlay').setAttribute('aria-hidden', 'false');
  }
  function closeViewer() { $('rdOverlay').classList.remove('show'); $('rdOverlay').setAttribute('aria-hidden', 'true'); }
  function applyZoom() { $('rdPages').style.transform = 'scale(' + reader.zoom + ')'; $('rdZoomLbl').textContent = Math.round(reader.zoom * 100) + '%'; }
  function updatePageLabel() {
    $('rdPageLbl').textContent = 'Page ' + (reader.page + 1) + ' / ' + reader.pages;
    $('rdPrev').disabled = reader.page <= 0;
    $('rdNext').disabled = reader.page >= reader.pages - 1;
  }
  function goPage(n) {
    reader.page = Math.max(0, Math.min(reader.pages - 1, n));
    var pg = $('rdpg-' + reader.page);
    if (pg) $('rdBody').scrollTo({ top: pg.offsetTop - 20, behavior: 'smooth' });
    updatePageLabel();
  }

  /* ---------------- interactions ---------------- */
  window.filterChips = function (category, btn) {
    document.querySelectorAll('.chip-btn').forEach(function (b) { b.classList.remove('active'); });
    if (btn) btn.classList.add('active');
    var kc = $('kcSearch'); if (kc) kc.value = '';
    document.querySelectorAll('.doc-row, .faq-item').forEach(function (r) { r.style.display = ''; });
    var feat = $('featuredSection'), ft = $('featuredTitle');
    var showFeat = category === 'all';
    if (feat) feat.style.display = showFeat ? 'grid' : 'none';
    if (ft) ft.style.display = showFeat ? 'flex' : 'none';
    document.querySelectorAll('.doc-list-section').forEach(function (s) {
      s.style.display = (category === 'all' || s.getAttribute('data-doc-cat') === category) ? 'block' : 'none';
    });
  };

  window.searchKB = function (q) {
    q = (q || '').trim().toLowerCase();
    var feat = $('featuredSection'), ft = $('featuredTitle');
    if (!q) {
      document.querySelectorAll('.doc-row, .faq-item').forEach(function (r) { r.style.display = ''; });
      document.querySelectorAll('.doc-list-section').forEach(function (s) { s.style.display = 'block'; });
      if (feat) feat.style.display = 'grid'; if (ft) ft.style.display = 'flex';
      return;
    }
    if (feat) feat.style.display = 'none'; if (ft) ft.style.display = 'none';
    document.querySelectorAll('.doc-list-section').forEach(function (s) {
      var hits = 0;
      s.querySelectorAll('.doc-row, .faq-item').forEach(function (r) {
        var t = r.getAttribute('data-search') || r.textContent.toLowerCase();
        var match = t.indexOf(q) > -1;
        r.style.display = match ? '' : 'none';
        if (match) hits++;
      });
      s.style.display = hits ? 'block' : 'none';
    });
  };

  async function boot() {
    // Hydrate the catalogue: Supabase when signed in there, else the Go backend.
    var rows = null;
    try {
      if (window.LCData) {
        var live = await window.LCData.documents();
        if (live.source === 'supabase') rows = live.rows || [];
      }
    } catch (e) { /* no Supabase session */ }
    if (!rows) rows = await backendDocs();
    DOCS.length = 0;
    Array.prototype.push.apply(DOCS, rows || []);
    byId = {}; DOCS.forEach(function (d) { byId[d.id] = d; });

    renderStats();
    renderFeatured();
    renderSections();
    renderRecent();

    // open handlers (delegated)
    document.addEventListener('click', function (e) {
      var open = e.target.closest('[data-open]');
      if (open) { e.preventDefault(); window.openDoc(open.getAttribute('data-open')); return; }
      var faq = e.target.closest('.faq-question');
      if (faq) {
        var item = faq.parentElement, wasOpen = item.classList.contains('open');
        item.parentElement.querySelectorAll('.faq-item').forEach(function (i) { i.classList.remove('open'); });
        if (!wasOpen) item.classList.add('open');
      }
    });

    // reader controls
    $('rdClose').addEventListener('click', closeViewer);
    $('rdOverlay').addEventListener('click', function (e) { if (e.target === $('rdOverlay')) closeViewer(); });
    $('rdPrev').addEventListener('click', function () { goPage(reader.page - 1); });
    $('rdNext').addEventListener('click', function () { goPage(reader.page + 1); });
    $('rdZoomIn').addEventListener('click', function () { reader.zoom = Math.min(1.5, reader.zoom + 0.1); applyZoom(); });
    $('rdZoomOut').addEventListener('click', function () { reader.zoom = Math.max(0.6, reader.zoom - 0.1); applyZoom(); });
    $('rdRead').addEventListener('click', function () {
      var btn = this, d = reader.doc;
      btn.disabled = true;
      var done = function (ok) {
        btn.textContent = ok ? '✓ Marked as read' : 'Mark as read'; btn.disabled = ok;
        if (window.showToast) showToast(ok ? 'Read confirmed' : 'Could not record', ok ? 'Your acknowledgement has been recorded.' : 'Please try again.', ok ? 'success' : 'error');
      };
      if (d && d._backend && window.LC) LC.post('/api/documents/' + encodeURIComponent(d.id) + '/read', {}).then(function () { done(true); }, function () { done(false); });
      else done(true);
    });
    $('rdBody').addEventListener('scroll', function () {
      var top = this.scrollTop + 60, cur = 0;
      for (var i = 0; i < reader.pages; i++) { var pg = $('rdpg-' + i); if (pg && pg.offsetTop <= top) cur = i; }
      if (cur !== reader.page) { reader.page = cur; updatePageLabel(); }
    });
    // deter download/print of the reader content
    $('rdBody').addEventListener('contextmenu', function (e) { e.preventDefault(); });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') closeViewer();
      var open = $('rdOverlay').classList.contains('show');
      if (open && (e.metaKey || e.ctrlKey) && (e.key === 'p' || e.key === 's')) { e.preventDefault(); if (window.showToast) showToast('Not permitted', 'Downloading and printing are disabled for this document.', 'error'); }
      if (open && e.key === 'ArrowRight') goPage(reader.page + 1);
      if (open && e.key === 'ArrowLeft') goPage(reader.page - 1);
    });

    // count-up stats
    document.querySelectorAll('.cnt[data-to]').forEach(function (el) {
      var to = +el.dataset.to, s = performance.now(), dur = 800;
      var iv = setInterval(function () {
        var p = Math.min(1, (performance.now() - s) / dur);
        el.textContent = Math.round(to * (1 - Math.pow(1 - p, 3)));
        if (p >= 1) { clearInterval(iv); el.textContent = to; }
      }, 30);
    });
    // spotlight follow on featured cards
    document.addEventListener('pointermove', function (e) {
      var c = e.target.closest('.featured-card'); if (!c) return;
      var r = c.getBoundingClientRect();
      c.style.setProperty('--mx', ((e.clientX - r.left) / r.width * 100) + '%');
      c.style.setProperty('--my', ((e.clientY - r.top) / r.height * 100) + '%');
    });
  }

  /* Go backend documents → the same shape as Supabase rows. */
  function catFor(d) {
    var t = String(d.doc_type || ''), hay = [t, d.company, d.title].concat(d.tags || []).join(' ').toLowerCase();
    if (t === 'Form' || t === 'Template') return 'templates';
    if (/\b(hr|human resources|leave|onboarding|payroll)\b/.test(hay)) return 'hr-policies';
    if (/\b(it|security|password|network)\b/.test(hay)) return 'it-policies';
    if (/\b(legal|compliance|pdpa|privacy)\b/.test(hay)) return 'legal';
    if (/\b(finance|budget|expense)\b/.test(hay)) return 'finance';
    if (/\b(facility|facilities|operations|vehicle)\b/.test(hay)) return 'operations';
    return 'other';
  }
  async function backendDocs() {
    if (!window.LC || !LC.token || !LC.token()) return [];
    try {
      if (!(await LC.health())) return [];
      var r = await LC.get('/api/documents');
      return ((r && r.documents) || []).map(function (d) {
        var at = d.updated_at && !/^0001-/.test(d.updated_at) ? new Date(d.updated_at) : null;
        return {
          id: d.id, title: d.title || 'Untitled document', type: d.doc_type || 'Document', cat: catFor(d),
          company: d.company || '', tags: d.tags || [], version: d.version || '', url: d.url || '',
          updated: at ? at.toLocaleDateString('en-GB', { day: '2-digit', month: 'short', year: 'numeric' }) : '',
          created_at: d.updated_at || null, icon: '📄', summary: '', _backend: true
        };
      });
    } catch (e) { return []; }
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
