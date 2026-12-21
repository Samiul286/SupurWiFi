/* Captive-window fixes carried over from the superwifi-bash portal. ES5, every engine. */
(function () {
  'use strict';
  function byID(id) { return document.getElementById(id); }
  function addClass(el, c) { if (el && (' ' + el.className + ' ').indexOf(' ' + c + ' ') < 0) el.className = (el.className ? el.className + ' ' : '') + c; }
  function removeClass(el, c) { if (el) el.className = (' ' + el.className + ' ').replace(' ' + c + ' ', ' ').replace(/^\s+|\s+$/g, ''); }

  /* Pressed feedback on every engine: iOS applies :active only when a touch listener exists. */
  var opts = false;
  try {
    var probe = Object.defineProperty({}, 'passive', { get: function () { opts = { passive: true }; return true; } });
    window.addEventListener('swprobe', null, probe); window.removeEventListener('swprobe', null, probe);
  } catch (e) {}
  function pressable(el) {
    while (el && el.nodeType === 1) { if (el.tagName === 'BUTTON' || el.tagName === 'A') return el; el = el.parentNode; }
    return null;
  }
  document.addEventListener('touchstart', function (e) { var b = pressable(e.target); if (b && !b.disabled) addClass(b, 'is-pressed'); }, opts);
  function release() { var p = document.querySelectorAll('.is-pressed'); for (var i = 0; i < p.length; i++) removeClass(p[i], 'is-pressed'); }
  document.addEventListener('touchend', release, opts);
  document.addEventListener('touchcancel', release, opts);

  /* The captive-portal window does not scroll a focused field above the keyboard (a normal browser
     does). Scroll just enough that the button sits above the keyboard, never past the message line. */
  var fullH = window.innerHeight, timer = null;
  function pageTop(el) { var y = 0; while (el) { y += el.offsetTop; el = el.offsetParent; } return y; }
  function visibleHeight() {
    var h = (window.visualViewport && window.visualViewport.height) || window.innerHeight;
    if (h > fullH * 0.8) h = Math.round(fullH * 0.55);   // window did not shrink: keyboard covers ~45%
    return h;
  }
  function lift() {
    if (window.innerWidth > 820) return;
    clearTimeout(timer);
    timer = setTimeout(function () {
      var btn = byID('submit-btn'), field = document.activeElement;
      if (!btn || !btn.offsetHeight || !field || !field.offsetHeight) return;
      var want = pageTop(btn) + btn.offsetHeight + 12 - visibleHeight();   // button just above the keyboard
      var limit = pageTop(field) - 48;                                     // keep the field's label on screen
      window.scrollTo(0, Math.max(0, Math.min(want, limit)));
    }, 350);
  }
  var ids = ['voucher', 'username', 'password', 'binding-code'];
  for (var i = 0; i < ids.length; i++) {
    var f = byID(ids[i]);
    if (f) { f.addEventListener('focus', lift, false); f.addEventListener('click', lift, false); }
  }
  window.addEventListener('resize', function () { if (window.innerHeight > fullH) fullH = window.innerHeight; }, false);
})();
