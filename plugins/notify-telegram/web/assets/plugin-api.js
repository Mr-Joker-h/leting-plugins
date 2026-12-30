/* Shared helpers for Leting notification plugin iframe pages (classic script). */
(function () {
  'use strict';

  var DEFAULT_PID = 'com.leting.notify.telegram';

  function parseHash() {
    var raw = String(location.hash || '').replace(/^#/, '');
    var out = { api: '', token: '', pid: DEFAULT_PID, ctx: {} };
    if (!raw || raw.indexOf('=') === -1) return out;
    var params = new URLSearchParams(raw);
    out.api = (params.get('api') || '').replace(/\/+$/, '');
    out.token = params.get('t') || params.get('token') || '';
    out.pid = params.get('pid') || DEFAULT_PID;
    var ctxRaw = params.get('ctx');
    if (ctxRaw) {
      try {
        var parsed = JSON.parse(ctxRaw);
        if (parsed && typeof parsed === 'object') out.ctx = parsed;
      } catch (e) { /* ignore malformed ctx */ }
    }
    return out;
  }

  function pickError(data, status) {
    if (data && typeof data.error === 'string' && data.error) return data.error;
    if (status === 401) return '登录状态已失效，请重新登录后再试。';
    if (status === 403) return '没有权限执行此操作。';
    if (status === 404) return '接口不存在。';
    if (status === 422) return '配置校验失败，请先完善通知推送设置。';
    if (status === 413) return '请求内容过大。';
    if (status >= 500) return '服务暂时不可用，请稍后重试。';
    return '请求失败（HTTP ' + status + '）';
  }

  function apiFetch(path, options) {
    var info = parseHash();
    var opts = options || {};
    var base = String(info.api || '').replace(/\/+$/, '');
    var url = base + '/api/plugins/' + encodeURIComponent(info.pid || DEFAULT_PID) + '/proxy' + path;
    var headers = { Accept: 'application/json' };
    if (opts.headers) {
      Object.keys(opts.headers).forEach(function (k) { headers[k] = opts.headers[k]; });
    }
    if (info.token) headers.Authorization = 'Bearer ' + info.token;
    var init = { method: opts.method || 'GET', headers: headers, cache: 'no-store' };
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
    return fetch(url, init).then(function (res) {
      return res.text().then(function (text) {
        var data = null;
        if (text) {
          try { data = JSON.parse(text); } catch (e) { data = null; }
        }
        if (!res.ok) {
          var err = new Error(pickError(data, res.status));
          err.status = res.status;
          err.code = (data && data.code) || '';
          err.data = data;
          throw err;
        }
        return data === null ? {} : data;
      });
    });
  }

  function el(tag, attrs, children) {
    var node = document.createElement(tag);
    if (attrs) {
      Object.keys(attrs).forEach(function (k) {
        var v = attrs[k];
        if (v === null || v === undefined || v === false) return;
        if (k === 'class') node.className = v;
        else if (k === 'text') node.textContent = v;
        else if (k === 'dataset') {
          Object.keys(v).forEach(function (dk) { node.dataset[dk] = v[dk]; });
        } else if (k.indexOf('on') === 0 && typeof v === 'function') {
          node.addEventListener(k.slice(2), v);
        } else if (v === true) node.setAttribute(k, '');
        else node.setAttribute(k, String(v));
      });
    }
    (Array.isArray(children) ? children : [children]).forEach(function (child) {
      if (child === null || child === undefined) return;
      if (child instanceof Node) node.appendChild(child);
      else node.appendChild(document.createTextNode(String(child)));
    });
    return node;
  }

  function clear(node) {
    if (!node) return;
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function setHidden(node, hidden) {
    if (!node) return;
    if (hidden) node.setAttribute('hidden', '');
    else node.removeAttribute('hidden');
  }

  function fmtTime(raw) {
    var s = String(raw || '');
    if (!s) return '—';
    return s.replace('T', ' ').replace(/\.\d+Z$/, '').replace(/Z$/, '');
  }

  window.LetingPlugin = {
    parseHash: parseHash,
    apiFetch: apiFetch,
    el: el,
    clear: clear,
    setHidden: setHidden,
    fmtTime: fmtTime
  };
})();
