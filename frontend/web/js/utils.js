/* ============================================================
   utils.js —— DOM / 格式化 / 事件委托等通用工具
   ============================================================ */
(function (FI) {
  'use strict';

  var $ = function (sel, root) { return (root || document).querySelector(sel); };
  var $$ = function (sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); };

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function cls(el, name, force) {
    if (!el) return;
    if (force === undefined) { el.classList.toggle(name); return; }
    if (force) { if (!el.classList.contains(name)) el.classList.add(name); }
    else if (el.classList.contains(name)) el.classList.remove(name);
  }

  function pad(n) { return String(n).padStart(2, '0'); }

  function nowTime() {
    var d = new Date();
    return pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds());
  }

  function fmtDate(ts) {
    var d = new Date(ts);
    return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
  }

  function fmtBytes(n) {
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    if (n < 1024 * 1024 * 1024) return (n / 1048576).toFixed(1) + ' MB';
    return (n / 1073741824).toFixed(2) + ' GB';
  }

  function uid(prefix) { return (prefix || 'id') + '-' + Math.random().toString(36).slice(2, 9); }

  /** 由字符串生成稳定的封面配色（离线可用，不依赖图片 CDN） */
  function coverStyle(seed) {
    var h1 = 0, h2 = 0;
    var s = String(seed || 'x');
    for (var i = 0; i < s.length; i++) { h1 = (h1 * 31 + s.charCodeAt(i)) % 360; h2 = (h2 * 17 + s.charCodeAt(i)) % 360; }
    return '--c1:hsl(' + h1 + ',52%,38%);--c2:hsl(' + ((h2 + 45) % 360) + ',58%,24%)';
  }

  /** 生成封面 HTML */
  function coverHTML(name, seed, clsName) {
    var initial = String(name || '?').trim().charAt(0).toUpperCase();
    return '<div class="cover ' + (clsName || 'cover-sm') + '" style="' + coverStyle(seed || name) + '">' +
      '<span class="cover-mark">' + esc(initial) + '</span>' +
      '<span class="cover-name">' + esc(name) + '</span></div>';
  }

  /** 事件委托：在 root 上监听 selector 匹配的元素的冒泡事件 */
  function on(root, evt, selector, handler) {
    root.addEventListener(evt, function (e) {
      var t = e.target;
      while (t && t !== root) {
        if (t.matches && t.matches(selector)) { handler.call(t, e, t); return; }
        t = t.parentNode;
      }
    });
  }

  function debounce(fn, ms) {
    var tm;
    return function () {
      var args = arguments, self = this;
      clearTimeout(tm);
      tm = setTimeout(function () { fn.apply(self, args); }, ms || 200);
    };
  }

  /** 把数组按固定长度切块（批量后端调用用） */
  function chunk(list, size) {
    var out = [];
    size = size > 0 ? size : 1;
    for (var i = 0; i < list.length; i += size) out.push(list.slice(i, i + size));
    return out;
  }

  function copyText(text) {
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text);
      } else {
        var ta = document.createElement('textarea');
        ta.value = text; document.body.appendChild(ta); ta.select();
        document.execCommand('copy'); document.body.removeChild(ta);
      }
      FI.ui.toast(FI.t('copied') + '：' + text, 'success');
    } catch (e) { FI.ui.toast(FI.t('copy_failed'), 'error'); }
  }

  /** 解析 hash 查询参数：#/search?q=730 */
  function parseHash(hash) {
    var raw = String(hash || location.hash || '').replace(/^#\/?/, '');
    var qi = raw.indexOf('?');
    var page = qi >= 0 ? raw.slice(0, qi) : raw;
    var q = {};
    if (qi >= 0) {
      raw.slice(qi + 1).split('&').forEach(function (kv) {
        if (!kv) return;
        var p = kv.split('=');
        q[decodeURIComponent(p[0])] = decodeURIComponent(p.slice(1).join('=') || '');
      });
    }
    return { page: page || 'home', query: q };
  }

  /** 从文本（Steam 链接或纯数字）中提取 AppID */
  function extractAppID(text) {
    var m = String(text || '').match(/(?:store\.steampowered\.com\/app\/|steamcommunity\.com\/app\/|steam:\/\/(?:run|app|store)\/)(\d+)/);
    if (m) return m[1];
    var s = String(text || '').trim();
    return /^\d{3,}$/.test(s) ? s : '';
  }

  FI.utils = {
    $: $, $$: $$, esc: esc, cls: cls, pad: pad, nowTime: nowTime, fmtDate: fmtDate,
    fmtBytes: fmtBytes, uid: uid, coverStyle: coverStyle, coverHTML: coverHTML,
    on: on, debounce: debounce, chunk: chunk, copyText: copyText, parseHash: parseHash, extractAppID: extractAppID
  };
})(window.FI = window.FI || {});
