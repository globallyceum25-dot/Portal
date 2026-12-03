/* ============================================================
   LYCEUM CONNECT — Request form renderer (window.LCForm)
   Renders a catalog service's form definition (fields from
   GET /api/catalog/services/:id) and collects answers in the shape the
   backend validates (docs/SERVICE_CATALOG.md "Answer values").

     var f = LCForm.render(container, fields, {
       values: {},                  // initial answers
       readOnly: false,             // preview without inputs
       upload: function (field, file) → Promise<{id,name,size}>,  // file questions
       onChange: function (values) {},
     });
     f.values()       → answers object (hidden questions left out)
     f.validate()     → [{field, message}]  (also shows the messages)
     f.setErrors(list)  show server-side errors
     f.focusFirstError()
     f.destroy()

   The browser checks are for convenience; the server validates again.
   Accessible: every input has a <label>, help and errors are tied with
   aria-describedby, invalid inputs get aria-invalid (WCAG 2.2 AA).
   ============================================================ */
(function () {
  'use strict';

  var CSS = '' +
    '.lcf{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px 16px}' +
    '.lcf-f{grid-column:1/-1;display:flex;flex-direction:column;gap:6px;min-width:0}' +
    '.lcf-f.half{grid-column:auto}' +
    '@media (max-width:640px){.lcf{grid-template-columns:1fr}.lcf-f.half{grid-column:1/-1}}' +
    '.lcf-f[hidden]{display:none!important}' +
    '.lcf-label{font-size:13px;font-weight:600;color:var(--text-primary)}' +
    '.lcf-req{color:var(--error,#DC2626);margin-left:3px}' +
    '.lcf-help{font-size:12px;color:var(--text-tertiary);line-height:1.45}' +
    '.lcf-err{font-size:12px;color:var(--error,#DC2626);font-weight:500}' +
    '.lcf-err:empty{display:none}' +
    '.lcf-f.invalid .form-control{border-color:var(--error,#DC2626)}' +
    '.lcf-section{grid-column:1/-1;margin-top:6px;padding-top:12px;border-top:1px solid var(--border)}' +
    '.lcf-section h3{font-size:15px;font-weight:700;color:var(--text-primary)}' +
    '.lcf-section p{font-size:12.5px;color:var(--text-secondary);margin-top:2px}' +
    '.lcf-info{grid-column:1/-1;font-size:13px;color:var(--text-secondary);background:var(--bg-tertiary);border-radius:10px;padding:10px 12px;line-height:1.5}' +
    '.lcf-choices{display:flex;flex-direction:column;gap:6px}' +
    '.lcf-choices.inline{flex-direction:row;flex-wrap:wrap;gap:6px 16px}' +
    '.lcf-choice{display:flex;gap:8px;align-items:center;font-size:13.5px;color:var(--text-primary);cursor:pointer}' +
    '.lcf-choice input{width:16px;height:16px;accent-color:var(--primary)}' +
    '.lcf-range{display:flex;gap:8px;align-items:center}' +
    '.lcf-range span{font-size:12px;color:var(--text-tertiary)}' +
    '.lcf-money{display:flex;align-items:stretch}' +
    '.lcf-money .cur{display:flex;align-items:center;padding:0 10px;font-size:12px;font-weight:700;color:var(--text-secondary);' +
      'border:1px solid var(--border);border-right:0;border-radius:var(--radius-md) 0 0 var(--radius-md);background:var(--bg-tertiary)}' +
    '.lcf-money .form-control{border-radius:0 var(--radius-md) var(--radius-md) 0}' +
    '.lcf-drop{border:1.5px dashed var(--border);border-radius:12px;padding:14px;text-align:center;font-size:13px;color:var(--text-secondary);cursor:pointer;background:var(--bg-tertiary)}' +
    '.lcf-drop.over{border-color:var(--primary);color:var(--primary)}' +
    '.lcf-drop input{position:absolute;width:1px;height:1px;opacity:0}' +
    '.lcf-files{display:flex;flex-direction:column;gap:6px;margin-top:6px}' +
    '.lcf-file{display:flex;align-items:center;gap:8px;font-size:12.5px;padding:6px 10px;border:1px solid var(--border);border-radius:8px;background:var(--surface)}' +
    '.lcf-file .n{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--text-primary)}' +
    '.lcf-file .s{color:var(--text-tertiary)}' +
    '.lcf-file button{border:0;background:transparent;color:var(--text-tertiary);cursor:pointer;font-size:15px}' +
    '.lcf-ro{font-size:13.5px;color:var(--text-primary);padding:8px 0;border-bottom:1px dashed var(--border);min-height:20px}' +
    '.lcf-ro.empty{color:var(--text-tertiary)}';

  function injectCSS() {
    if (document.getElementById('lcf-css')) return;
    var s = document.createElement('style');
    s.id = 'lcf-css';
    s.textContent = CSS;
    document.head.appendChild(s);
  }

  function esc(v) {
    return String(v == null ? '' : v).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }
  function el(tag, attrs, html) {
    var e = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      if (attrs[k] === false || attrs[k] == null) return;
      if (k === 'class') e.className = attrs[k];
      else e.setAttribute(k, attrs[k] === true ? '' : attrs[k]);
    });
    if (html != null) e.innerHTML = html;
    return e;
  }
  function today(offsetDays) {
    var d = new Date();
    d.setDate(d.getDate() + (offsetDays || 0));
    var m = String(d.getMonth() + 1).padStart(2, '0'), day = String(d.getDate()).padStart(2, '0');
    return d.getFullYear() + '-' + m + '-' + day;
  }
  function fmtSize(n) { return n >= 1048576 ? (n / 1048576).toFixed(1) + ' MB' : Math.max(1, Math.round(n / 1024)) + ' KB'; }

  var NO_ANSWER = { section: 1, info: 1 };

  // ---- conditions (same rules as internal/forms.Evaluate) ----
  function isEmpty(v) {
    if (v == null) return true;
    if (typeof v === 'string') return v.trim() === '';
    if (Array.isArray(v)) return v.length === 0;
    if (typeof v === 'boolean') return !v;
    if (typeof v === 'object') return Object.keys(v).length === 0;
    return false;
  }
  function num(v) {
    if (v && typeof v === 'object' && 'from' in v) return rangeDays(v);
    if (typeof v === 'boolean') return v ? 1 : 0;
    var n = parseFloat(String(v).replace(/,/g, ''));
    return isNaN(n) ? null : n;
  }
  function rangeDays(v) {
    if (!v || !v.from || !v.to) return null;
    return Math.round((new Date(v.to) - new Date(v.from)) / 86400000) + 1;
  }
  function eq(v, want) {
    if (typeof v === 'boolean') return String(v) === String(want).toLowerCase();
    var a = num(v), b = num(want);
    if (a != null && b != null && typeof v !== 'string') return a === b;
    return String(v) === String(want);
  }
  function evaluate(c, values) {
    if (!c) return true;
    var has = Object.prototype.hasOwnProperty.call(values, c.field) && !isEmpty(values[c.field]);
    var v = values[c.field];
    switch (c.op) {
      case 'filled': return has;
      case 'empty': return !has;
    }
    if (!has) return c.op === 'not_equals' || c.op === 'not_in';
    var list = Array.isArray(c.value) ? c.value : [c.value];
    switch (c.op) {
      case 'equals': return eq(v, c.value);
      case 'not_equals': return !eq(v, c.value);
      case 'in': return list.some(function (x) { return eq(v, x); });
      case 'not_in': return !list.some(function (x) { return eq(v, x); });
      case 'contains': return Array.isArray(v) ? v.indexOf(String(c.value)) >= 0 : String(v).toLowerCase().indexOf(String(c.value).toLowerCase()) >= 0;
      case 'gt': return num(v) > num(c.value);
      case 'gte': return num(v) >= num(c.value);
      case 'lt': return num(v) < num(c.value);
      case 'lte': return num(v) <= num(c.value);
    }
    return false;
  }

  // ---- render ----
  function render(container, fields, opts) {
    injectCSS();
    opts = opts || {};
    var values = {};
    Object.keys(opts.values || {}).forEach(function (k) { values[k] = opts.values[k]; });
    var files = {}; // key -> [{id,name,size}]
    var wraps = {}; // key -> wrapper element
    var uid = 'lcf' + Math.random().toString(36).slice(2, 8);
    var root = el('div', { class: 'lcf' });
    container.innerHTML = '';
    container.appendChild(root);

    (fields || []).forEach(function (f) {
      if (f.default != null && values[f.key] == null) values[f.key] = f.default;
      if (f.type === 'section') {
        var s = el('div', { class: 'lcf-section', 'data-key': f.key }, '<h3>' + esc(f.label) + '</h3>' + (f.help ? '<p>' + esc(f.help) + '</p>' : ''));
        wraps[f.key] = s; root.appendChild(s); return;
      }
      if (f.type === 'info') {
        var i = el('div', { class: 'lcf-info', 'data-key': f.key }, (f.label ? '<b>' + esc(f.label) + '</b><br>' : '') + esc(f.help || ''));
        wraps[f.key] = i; root.appendChild(i); return;
      }
      var id = uid + '-' + f.key, helpId = id + '-h', errId = id + '-e';
      var w = el('div', { class: 'lcf-f' + (f.width === 'half' ? ' half' : ''), 'data-key': f.key });
      var groupType = f.type === 'radio' || f.type === 'checkboxes';
      var labelTag = groupType ? 'span' : 'label';
      var lab = el(labelTag, { class: 'lcf-label', for: groupType ? null : id, id: id + '-l' },
        esc(f.label) + (f.required ? '<span class="lcf-req" aria-hidden="true">*</span>' : ''));
      w.appendChild(lab);
      if (f.help) w.appendChild(el('div', { class: 'lcf-help', id: helpId }, esc(f.help)));
      var describedBy = (f.help ? helpId + ' ' : '') + errId;
      if (opts.readOnly) {
        w.appendChild(el('div', { class: 'lcf-ro empty' }, esc(placeholderFor(f))));
      } else {
        w.appendChild(control(f, id, describedBy));
      }
      w.appendChild(el('div', { class: 'lcf-err', id: errId, role: 'alert' }));
      wraps[f.key] = w;
      root.appendChild(w);
    });
    refresh();

    function placeholderFor(f) {
      var t = { text: 'Short answer', textarea: 'Long answer', number: 'Number', currency: (f.currency || 'LKR') + ' amount', email: 'name@company.com',
        phone: '+94 …', date: 'Date', datetime: 'Date and time', time: 'Time', date_range: 'Start date – end date', select: 'Choose one',
        radio: 'Choose one', multiselect: 'Choose any', checkboxes: 'Tick any', checkbox: 'Tick box', file: 'File upload' }[f.type] || '';
      if (f.options && f.options.length && /select|radio|checkboxes/.test(f.type)) t += ': ' + f.options.map(function (o) { return o.label; }).join(' · ');
      return t;
    }

    function set(key, v) {
      values[key] = v;
      clearError(key);
      refresh();
      if (opts.onChange) opts.onChange(collect());
    }

    function control(f, id, describedBy) {
      var common = { id: id, name: f.key, 'aria-describedby': describedBy, 'aria-required': f.required ? 'true' : null };
      var v = values[f.key];
      var input;
      switch (f.type) {
        case 'textarea':
          input = el('textarea', Object.assign({ class: 'form-control', rows: 4, maxlength: f.max_length || 5000, placeholder: f.placeholder || '' }, common));
          input.value = v || '';
          input.addEventListener('input', function () { set(f.key, input.value); });
          return input;
        case 'select':
        case 'multiselect': {
          input = el('select', Object.assign({ class: 'form-control form-select', multiple: f.type === 'multiselect' }, common));
          if (f.type === 'select') input.appendChild(el('option', { value: '' }, esc(f.placeholder || 'Choose…')));
          (f.options || []).forEach(function (o) {
            var opt = el('option', { value: o.value }, esc(o.label));
            if (f.type === 'select' ? v === o.value : (Array.isArray(v) && v.indexOf(o.value) >= 0)) opt.selected = true;
            input.appendChild(opt);
          });
          if (f.type === 'multiselect') input.size = Math.min(6, (f.options || []).length);
          input.addEventListener('change', function () {
            if (f.type === 'select') set(f.key, input.value);
            else set(f.key, Array.prototype.filter.call(input.options, function (o) { return o.selected; }).map(function (o) { return o.value; }));
          });
          return input;
        }
        case 'radio':
        case 'checkboxes': {
          var box = el('div', { class: 'lcf-choices' + ((f.options || []).length <= 4 ? ' inline' : ''), role: f.type === 'radio' ? 'radiogroup' : 'group',
            'aria-labelledby': id + '-l', 'aria-describedby': describedBy });
          (f.options || []).forEach(function (o, i) {
            var oid = id + '-' + i;
            var inp = el('input', { type: f.type === 'radio' ? 'radio' : 'checkbox', id: oid, name: id, value: o.value });
            if (f.type === 'radio' ? v === o.value : (Array.isArray(v) && v.indexOf(o.value) >= 0)) inp.checked = true;
            inp.addEventListener('change', function () {
              if (f.type === 'radio') set(f.key, o.value);
              else set(f.key, Array.prototype.filter.call(box.querySelectorAll('input'), function (x) { return x.checked; }).map(function (x) { return x.value; }));
            });
            var lab = el('label', { class: 'lcf-choice', for: oid });
            lab.appendChild(inp);
            lab.appendChild(document.createTextNode(o.label));
            box.appendChild(lab);
          });
          return box;
        }
        case 'checkbox': {
          var cb = el('input', Object.assign({ type: 'checkbox' }, common));
          cb.checked = v === true;
          cb.addEventListener('change', function () { set(f.key, cb.checked); });
          var l = el('label', { class: 'lcf-choice', for: id });
          l.appendChild(cb);
          l.appendChild(document.createTextNode(f.placeholder || 'Yes'));
          return l;
        }
        case 'date_range': {
          var r = el('div', { class: 'lcf-range', role: 'group', 'aria-labelledby': id + '-l' });
          var from = el('input', Object.assign({ type: 'date', class: 'form-control', 'aria-label': f.label + ' — start' }, common));
          var to = el('input', { type: 'date', class: 'form-control', id: id + '-to', 'aria-label': f.label + ' — end', 'aria-describedby': describedBy });
          if (f.min != null) { from.min = today(f.min); to.min = today(f.min); }
          if (f.max != null) { from.max = today(f.max); to.max = today(f.max); }
          if (v && v.from) from.value = v.from;
          if (v && v.to) to.value = v.to;
          var upd = function () {
            if (from.value && (!to.value || to.value < from.value)) to.min = from.value;
            set(f.key, from.value || to.value ? { from: from.value, to: to.value } : null);
          };
          from.addEventListener('change', upd); to.addEventListener('change', upd);
          r.appendChild(from); r.appendChild(el('span', {}, 'to')); r.appendChild(to);
          return r;
        }
        case 'currency': {
          var m = el('div', { class: 'lcf-money' });
          m.appendChild(el('span', { class: 'cur', 'aria-hidden': 'true' }, esc(f.currency || 'LKR')));
          var n = el('input', Object.assign({ type: 'number', class: 'form-control', step: '0.01', inputmode: 'decimal', min: f.min, max: f.max, placeholder: f.placeholder || '0.00' }, common));
          if (v != null) n.value = v;
          n.addEventListener('input', function () { set(f.key, n.value === '' ? null : Number(n.value)); });
          m.appendChild(n);
          return m;
        }
        case 'file':
          return fileControl(f, id, describedBy);
        default: {
          var type = { number: 'number', email: 'email', phone: 'tel', date: 'date', datetime: 'datetime-local', time: 'time' }[f.type] || 'text';
          input = el('input', Object.assign({ type: type, class: 'form-control', placeholder: f.placeholder || '' }, common));
          if (f.type === 'text') { input.maxLength = f.max_length || 300; if (f.pattern) input.pattern = f.pattern; }
          if (f.type === 'number') { if (f.min != null) input.min = f.min; if (f.max != null) input.max = f.max; input.step = 'any'; }
          if (f.type === 'date') { if (f.min != null) input.min = today(f.min); if (f.max != null) input.max = today(f.max); }
          if (f.type === 'datetime' && f.min != null) input.min = today(f.min) + 'T00:00';
          if (f.type === 'phone') input.autocomplete = 'tel';
          if (f.type === 'email') input.autocomplete = 'email';
          if (v != null) input.value = v;
          input.addEventListener('input', function () {
            set(f.key, f.type === 'number' ? (input.value === '' ? null : Number(input.value)) : input.value);
          });
          return input;
        }
      }
    }

    function fileControl(f, id, describedBy) {
      var wrap = el('div', {});
      var accept = (f.accept || []).map(function (x) { return '.' + x; }).join(',');
      var max = f.max_files || 1, mb = f.max_size_mb || 10;
      var drop = el('label', { class: 'lcf-drop', for: id },
        '📎 <b>Choose file' + (max > 1 ? 's' : '') + '</b> or drop ' + (max > 1 ? 'them' : 'it') + ' here' +
        '<div class="lcf-help">' + esc((f.accept || []).join(', ').toUpperCase()) + ' · up to ' + mb + ' MB' + (max > 1 ? ' · max ' + max + ' files' : '') + '</div>');
      var inp = el('input', { type: 'file', id: id, accept: accept, multiple: max > 1, 'aria-describedby': describedBy });
      drop.appendChild(inp);
      var list = el('div', { class: 'lcf-files' });
      files[f.key] = (values[f.key] && values[f.key].files) || [];
      wrap.appendChild(drop); wrap.appendChild(list);

      function draw() {
        list.innerHTML = '';
        files[f.key].forEach(function (x, i) {
          var row = el('div', { class: 'lcf-file' }, '<span>' + (x.pending ? '⏳' : '📄') + '</span><span class="n">' + esc(x.name) + '</span><span class="s">' +
            (x.pending ? 'uploading…' : fmtSize(x.size)) + '</span>');
          if (!x.pending) {
            var rm = el('button', { type: 'button', 'aria-label': 'Remove ' + x.name }, '×');
            rm.onclick = function () { files[f.key].splice(i, 1); sync(); };
            row.appendChild(rm);
          }
          list.appendChild(row);
        });
        drop.style.display = files[f.key].length >= max ? 'none' : '';
      }
      function sync() {
        draw();
        set(f.key, files[f.key].filter(function (x) { return x.id; }).map(function (x) { return x.id; }));
      }
      function add(fileList) {
        Array.prototype.slice.call(fileList, 0, max - files[f.key].length).forEach(function (file) {
          var ext = (file.name.split('.').pop() || '').toLowerCase();
          if (f.accept && f.accept.length && f.accept.indexOf(ext) < 0) { showError(f.key, 'Only ' + f.accept.join(', ') + ' files are accepted.'); return; }
          if (file.size > mb * 1048576) { showError(f.key, file.name + ' is larger than ' + mb + ' MB.'); return; }
          if (!opts.upload) { showError(f.key, 'File uploads aren’t available here.'); return; }
          var entry = { name: file.name, size: file.size, pending: true };
          files[f.key].push(entry);
          draw();
          opts.upload(f, file).then(function (r) {
            entry.id = r.id; entry.name = r.name || file.name; entry.size = r.size || file.size; entry.pending = false;
            sync();
          }, function (err) {
            files[f.key].splice(files[f.key].indexOf(entry), 1);
            draw();
            showError(f.key, (err && err.message) || 'Upload failed.');
          });
        });
        inp.value = '';
      }
      inp.addEventListener('change', function () { add(inp.files); });
      ['dragenter', 'dragover'].forEach(function (t) { drop.addEventListener(t, function (e) { e.preventDefault(); drop.classList.add('over'); }); });
      ['dragleave', 'drop'].forEach(function (t) { drop.addEventListener(t, function (e) { e.preventDefault(); drop.classList.remove('over'); }); });
      drop.addEventListener('drop', function (e) { if (e.dataTransfer) add(e.dataTransfer.files); });
      draw();
      return wrap;
    }

    // Show/hide questions by their conditions.
    function refresh() {
      var visible = {};
      (fields || []).forEach(function (f) {
        var show = evaluate(f.show_if, visibleValues(visible));
        if (wraps[f.key]) wraps[f.key].hidden = !show;
        if (show && !NO_ANSWER[f.type]) visible[f.key] = true;
      });
    }
    function visibleValues(visible) {
      var out = {};
      Object.keys(visible).forEach(function (k) { if (values[k] != null) out[k] = values[k]; });
      return out;
    }

    function collect() {
      var out = {};
      (fields || []).forEach(function (f) {
        if (NO_ANSWER[f.type] || (wraps[f.key] && wraps[f.key].hidden)) return;
        var v = values[f.key];
        if (v == null || (typeof v === 'string' && v.trim() === '') || (Array.isArray(v) && !v.length)) return;
        if (f.type === 'date_range' && (!v.from || !v.to)) { out[f.key] = v; return; }
        out[f.key] = typeof v === 'string' ? v.trim() : v;
      });
      return out;
    }

    function showError(key, msg) {
      var w = wraps[key];
      if (!w) return;
      var e = w.querySelector('.lcf-err');
      if (e) e.textContent = msg || '';
      w.classList.toggle('invalid', !!msg);
      w.querySelectorAll('input,select,textarea').forEach(function (i) {
        if (msg) i.setAttribute('aria-invalid', 'true'); else i.removeAttribute('aria-invalid');
      });
    }
    function clearError(key) { showError(key, ''); }

    function validate() {
      var errs = [], vals = collect();
      (fields || []).forEach(function (f) {
        if (NO_ANSWER[f.type] || (wraps[f.key] && wraps[f.key].hidden)) return;
        var v = vals[f.key], msg = '';
        if (files[f.key] && files[f.key].some(function (x) { return x.pending; })) msg = 'Wait for the upload to finish.';
        else if (v == null || (f.type === 'checkbox' && v !== true)) {
          if (f.required) msg = f.type === 'checkbox' ? 'Please tick this box.' : 'This is required.';
        } else if (f.type === 'email' && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v)) msg = 'Enter a valid email address.';
        else if (f.type === 'phone' && !/^\+?[0-9][0-9 ()\-]{5,19}$/.test(v)) msg = 'Enter a valid phone number.';
        else if (f.type === 'text' && f.pattern && !(new RegExp(f.pattern)).test(v)) msg = f.pattern_hint || 'This isn’t in the expected format.';
        else if ((f.type === 'text' || f.type === 'textarea') && f.min_length && v.length < f.min_length) msg = 'Use at least ' + f.min_length + ' characters.';
        else if ((f.type === 'number' || f.type === 'currency') && f.min != null && v < f.min) msg = 'Must be at least ' + f.min + '.';
        else if ((f.type === 'number' || f.type === 'currency') && f.max != null && v > f.max) msg = 'Must be at most ' + f.max + '.';
        else if (f.type === 'date_range' && (!v.from || !v.to)) msg = 'Choose a start and an end date.';
        else if (f.type === 'date_range' && v.to < v.from) msg = 'The end date is before the start date.';
        else if ((f.type === 'date' || f.type === 'date_range') && f.min != null && (v.from || v) < today(f.min)) msg = f.min === 0 ? 'Can’t be in the past.' : 'Must be at least ' + f.min + ' day(s) from today.';
        showError(f.key, msg);
        if (msg) errs.push({ field: f.key, message: msg });
      });
      return errs;
    }

    function setErrors(list) {
      Object.keys(wraps).forEach(clearError);
      (list || []).forEach(function (e) {
        var msg = String(e.message || '');
        if (msg) msg = msg.charAt(0).toUpperCase() + msg.slice(1) + (/[.!?]$/.test(msg) ? '' : '.');
        showError(e.field, msg);
      });
    }

    function focusFirstError() {
      var w = root.querySelector('.lcf-f.invalid');
      if (!w) return;
      w.scrollIntoView({ behavior: 'smooth', block: 'center' });
      var i = w.querySelector('input,select,textarea');
      if (i) i.focus({ preventScroll: true });
    }

    return {
      values: collect,
      validate: validate,
      setErrors: setErrors,
      focusFirstError: focusFirstError,
      files: function () { return files; },
      destroy: function () { container.innerHTML = ''; },
    };
  }

  // A read-only summary of submitted answers (job card answers[]).
  function summary(container, answers, opts) {
    injectCSS();
    opts = opts || {};
    container.innerHTML = '';
    var dl = el('div', { class: 'lcf' });
    (answers || []).forEach(function (a) {
      var w = el('div', { class: 'lcf-f' + (String(a.display || '').length < 40 && a.type !== 'textarea' ? ' half' : '') });
      w.appendChild(el('div', { class: 'lcf-label' }, esc(a.label)));
      var v = el('div', { class: 'lcf-ro' + (a.display ? '' : ' empty') });
      if (a.type === 'file' && opts.fileLinks) {
        v.innerHTML = '';
        opts.fileLinks(a, v);
      } else {
        v.textContent = a.display || '—';
        v.style.whiteSpace = a.type === 'textarea' ? 'pre-wrap' : '';
      }
      w.appendChild(v);
      dl.appendChild(w);
    });
    if (!answers || !answers.length) dl.appendChild(el('div', { class: 'lcf-info' }, 'No answers recorded.'));
    container.appendChild(dl);
  }

  window.LCForm = { render: render, summary: summary, evaluate: evaluate };
})();
