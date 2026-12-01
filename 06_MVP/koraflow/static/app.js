/* KoraFlow: small progressive enhancements. Everything works without JavaScript. */
(function () {
  'use strict';

  function toast(msg) {
    var old = document.querySelector('.toast.js'); if (old) old.remove();
    var t = document.createElement('div'); t.className = 'toast js'; t.setAttribute('role', 'status'); t.textContent = msg;
    document.body.appendChild(t); setTimeout(function () { t.remove(); }, 5200);
  }

  // Copy buttons: <button data-copy="text">
  document.addEventListener('click', function (e) {
    var b = e.target.closest('[data-copy]'); if (!b) return;
    e.preventDefault();
    var text = b.getAttribute('data-copy');
    var done = function () { toast(b.getAttribute('data-copied') || 'Copied'); };
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(done, function () { window.prompt('Copy this:', text); });
    } else { window.prompt('Copy this:', text); }
  });

  // Native share sheet where available: <a data-share="url" data-text="...">
  document.addEventListener('click', function (e) {
    var a = e.target.closest('[data-share]'); if (!a || !navigator.share) return;
    e.preventDefault();
    navigator.share({ title: a.getAttribute('data-title') || document.title, text: a.getAttribute('data-text') || '', url: a.getAttribute('data-share') })
      .catch(function () {});
  });

  // Confirm dangerous actions, and stop double submits.
  document.addEventListener('submit', function (e) {
    var s = e.submitter, f = e.target;
    var msg = (s && s.getAttribute('data-confirm')) || f.getAttribute('data-confirm');
    if (msg && !window.confirm(msg)) { e.preventDefault(); return; }
    if (f.dataset.busy) { e.preventDefault(); return; }
    f.dataset.busy = '1';
    setTimeout(function () { delete f.dataset.busy; }, 4000);
  });

  // Auto-submit selects marked data-autosubmit.
  document.addEventListener('change', function (e) {
    var el = e.target;
    if (el.matches && el.matches('[data-autosubmit]') && el.form) {
      if (el.form.requestSubmit) el.form.requestSubmit(); else el.form.submit();
    }
  });

  // Close popup menus when tapping elsewhere.
  document.addEventListener('click', function (e) {
    document.querySelectorAll('details.menu[open]').forEach(function (d) { if (!d.contains(e.target)) d.removeAttribute('open'); });
  });

  // Keep the game page live: check for changes and swap in the new page when nobody is typing.
  var busy = false;
  function busyNow() {
    var a = document.activeElement;
    if (a && /^(INPUT|SELECT|TEXTAREA)$/.test(a.tagName) && a.value) return true;
    return !!document.querySelector('details.menu[open]');
  }
  function refresh() {
    var live = document.getElementById('live');
    if (!live || busy || document.hidden || busyNow()) return;
    busy = true;
    fetch(live.getAttribute('data-poll'), { cache: 'no-store' }).then(function (r) { return r.ok ? r.text() : null; })
      .then(function (v) {
        if (!v || v.trim() === live.getAttribute('data-version')) return;
        return fetch(location.pathname, { cache: 'no-store' }).then(function (r) { return r.text(); }).then(function (html) {
          if (busyNow()) return;
          var doc = new DOMParser().parseFromString(html, 'text/html');
          var next = doc.querySelector('main'); if (!next) return;
          var open = [];
          document.querySelectorAll('details[open][id]').forEach(function (d) { open.push(d.id); });
          next.querySelectorAll('.toast').forEach(function (t) { t.remove(); });
          document.querySelector('main').replaceWith(next);
          open.forEach(function (id) { var d = document.getElementById(id); if (d) d.setAttribute('open', ''); });
        });
      }).catch(function () {}).then(function () { busy = false; });
  }
  setInterval(refresh, 8000);
  document.addEventListener('visibilitychange', function () { if (!document.hidden) refresh(); });

  // Drop ?new=1 from the address bar so a reload doesn't show the welcome again.
  if (/[?&]new=1/.test(location.search) && history.replaceState) history.replaceState(null, '', location.pathname);
})();
