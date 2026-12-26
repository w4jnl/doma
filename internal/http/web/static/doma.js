// doma's own script for the family's pages, served from /static under the page's CSP, no
// library. The page hears that its household changed and asks for its rows again, says when
// doma cannot be reached, lets Escape leave a row being edited, and the arrow keys walk the
// matches under the add field.
(function () {
  'use strict';
  var shell = document.querySelector('[data-live]');
  // one line at the top of the page while doma cannot be reached
  var trouble = function (on) {
    var line = document.getElementById('trouble');
    if (line) line.hidden = !on;
  };
  document.body.addEventListener('htmx:sendError', function () { trouble(true); });
  document.body.addEventListener('htmx:responseError', function (e) {
    // a refusal with its own words (a line too long) is shown where it belongs
    if (e.detail && e.detail.xhr && e.detail.xhr.status >= 500) trouble(true);
  });
  document.body.addEventListener('htmx:afterRequest', function (e) {
    if (e.detail && e.detail.successful) trouble(false);
  });
  if (shell && window.EventSource) {
    var stream = null;
    var tell = function () {
      // a row being edited is not pulled from under the person; the save reads the rows again
      if (document.querySelector('[data-editing]')) return;
      // nor is a page whose field is being typed in: it catches up at the next change
      var at = document.activeElement;
      var page = document.getElementById('page');
      if (page && page.hasAttribute('hx-get') && at && page.contains(at) && /^(INPUT|SELECT|TEXTAREA)$/.test(at.tagName)) return;
      document.body.dispatchEvent(new Event('doma:changed'));
    };
    var open = function () {
      if (stream) return;
      stream = new EventSource(shell.getAttribute('data-live'));
      stream.addEventListener('changed', tell);
      // back after a gap (a restart, a dropped line): whatever happened meanwhile is asked for
      stream.onopen = function () { trouble(false); tell(); };
      // closed for good is a refusal, which is a session that ended: the page goes to the
      // sign-in. Anything else the browser retries by itself; say so meanwhile.
      stream.onerror = function () {
        if (stream && stream.readyState === 2) { stream = null; window.location.reload(); return; }
        trouble(true);
      };
    };
    var close = function () {
      if (!stream) return;
      stream.close();
      stream = null;
    };
    // a tab out of sight listens to nothing; back in sight it catches up at once
    document.addEventListener('visibilitychange', function () {
      if (document.visibilityState === 'visible') { open(); tell(); } else { close(); }
    });
    open();
  }
  // Escape leaves a row that is being edited as it was
  document.addEventListener('keydown', function (e) {
    if (e.key !== 'Escape') return;
    var row = e.target && e.target.closest ? e.target.closest('[data-editing]') : null;
    var cancel = row && row.querySelector('[data-cancel]');
    if (cancel) { e.preventDefault(); cancel.click(); }
  });
  document.addEventListener('keydown', function (e) {
    var add = document.getElementById('add');
    var box = document.getElementById('suggest');
    if (!add || !box) return;
    var rows = box.querySelectorAll('button');
    var at = Array.prototype.indexOf.call(rows, document.activeElement);
    if (document.activeElement !== add && at < 0) return;
    if (e.key === 'ArrowDown' && rows.length) {
      e.preventDefault();
      rows[Math.min(at + 1, rows.length - 1)].focus();
    } else if (e.key === 'ArrowUp' && at >= 0) {
      e.preventDefault();
      (at === 0 ? add : rows[at - 1]).focus();
    } else if (e.key === 'Escape' && rows.length) {
      box.textContent = '';
      add.focus();
    }
  });
})();
