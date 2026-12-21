/* Browser transport only. ES5 + XHR; all authorization stays on the node/backend. */
(function (global) {
  'use strict';
  var routes = {
    config: ['GET', '/api/portal-config'], known: ['GET', '/api/known-device'], status: ['GET', '/api/status'],
    preview: ['POST', '/api/preview'], connections: ['GET', '/api/connections'], disconnect: ['POST', '/api/disconnect'], login: ['POST', '/api/login'], resume: ['POST', '/api/resume'], logout: ['POST', '/api/logout'], devices: ['GET', '/api/devices'], deviceCreate: ['POST', '/api/devices'], deviceUpdate: ['PATCH', '/api/devices/'], devicePrimary: ['POST', '/api/devices/']
  };
  function request(operation, payload, done, deviceID) {
    var route = routes[operation];
    if (!route) throw new Error('Unknown API operation');
    var path = route[1];
    if (operation === 'deviceUpdate' || operation === 'devicePrimary') {
      if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(deviceID || '')) throw new Error('Invalid device ID');
      path += encodeURIComponent(deviceID) + (operation === 'devicePrimary' ? '/primary' : '');
    }
    var writes = route[0] !== 'GET';
    var xhr = new XMLHttpRequest();
    var completed = false;
    var guard = null;
    function finish(error, value) {
      if (completed) return;
      completed = true;
      if (guard) clearTimeout(guard);
      done(error, value);
    }
    xhr.open(route[0], path, true);
    try { xhr.timeout = 20000; } catch (error) {}
    /* some captive WebViews ignore xhr.timeout: a timer of our own always ends the request */
    guard = setTimeout(function () { try { xhr.abort(); } catch (error) {} finish({code: 'network_error'}); }, 20500);
    if (writes) xhr.setRequestHeader('Content-Type', 'application/json');
    xhr.onload = function () {
      var value;
      try { value = JSON.parse(xhr.responseText); }
      catch (error) { finish({code: 'backend_unavailable'}); return; }
      if (xhr.status < 200 || xhr.status >= 300) {
        finish(value.error || {code: xhr.status === 429 ? 'rate_limited' : 'backend_unavailable'});
        return;
      }
      finish(null, value);
    };
    xhr.onerror = function () { finish({code: 'network_error'}); };
    xhr.onabort = function () { finish({code: 'network_error'}); };
    xhr.ontimeout = function () { finish({code: 'network_error'}); };
    xhr.send(writes ? JSON.stringify(payload || {}) : null);
    return {cancel: function () { completed = true; xhr.abort(); }};
  }
  function requestID() {
    var source = global.crypto || global.msCrypto;
    var bytes = [];
    var i;
    if (source && source.getRandomValues && global.Uint8Array) {
      bytes = new Uint8Array(16);
      source.getRandomValues(bytes);
    } else {
      // A request identifier is a deduplication cursor, never an authentication secret.
      for (i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256);
    }
    bytes[6] = (bytes[6] & 15) | 64;
    bytes[8] = (bytes[8] & 63) | 128;
    var hex = [];
    for (i = 0; i < 16; i++) hex.push(('0' + bytes[i].toString(16)).slice(-2));
    return hex.slice(0,4).join('') + '-' + hex.slice(4,6).join('') + '-' +
      hex.slice(6,8).join('') + '-' + hex.slice(8,10).join('') + '-' + hex.slice(10).join('');
  }
  global.SuperWiFiAPI = {request: request, requestID: requestID};
})(window);
