/* ============================================================
   pages.manifestmon.js —— 清单监听
   对齐 Fluent-Steam-Lua 的 ManifestMonitorService：
   实时 tail Steam 的 logs\content_log.txt，捕获内核的
   BYldRequestDepotManifest(App, Depot, Manifest) 请求并自动
   从清单源下载 manifest 写入 depotcache，修复下载/更新卡住问题。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var t = FI.t;
  var root = document.getElementById('view-manifestmon');
  var B = null;

  var state = {
    status: null,   // ManifestMonitorStatus
    logs: [],       // 最近日志
    loading: false,
    message: ''
  };

  function errMsg(err) { return String(err && (err.message || err.msg) || err); }

  /** 后端日志是 "HH:MM:SS 内容" 字符串，logHTML 需要 {time, msg} 结构 */
  function parseLogLine(s) {
    var m = /^(\d{2}:\d{2}:\d{2}) (.*)$/.exec(String(s || ''));
    return m ? { time: m[1], msg: m[2] } : { time: '', msg: String(s || '') };
  }
  function logItems() {
    return (state.logs || []).map(parseLogLine);
  }

  /* ---------------- 后端事件（backend 就绪后绑定一次） ---------------- */
  var eventsBound = false;
  function bindEvents() {
    if (eventsBound || !FI.backend || !FI.backend.on) return;
    eventsBound = true;
    FI.backend.on('manifestmon:log', function (msg) {
      state.logs.push(String(msg || ''));
      if (state.logs.length > 500) state.logs = state.logs.slice(-500);
      var body = $('.log-body[data-log-id="manifestmon"]');
      if (body) {
        var emptyEl = $('.log-empty', body);
        if (emptyEl) emptyEl.remove();
        body.insertAdjacentHTML('beforeend', UI.logLineHTML(parseLogLine(msg)));
        body.scrollTop = body.scrollHeight;
      }
    });
    FI.backend.on('manifestmon:status', function (s) {
      state.status = s || state.status;
      refreshStatus();
    });
  }

  /* ---------------- 数据加载 ---------------- */
  function load() {
    bindEvents();
    state.loading = true;
    refresh();
    return Promise.all([
      B.call('GetManifestMonitorStatus'),
      B.call('GetManifestMonitorLogs')
    ]).then(function (rs) {
      state.status = rs[0] || null;
      state.logs = rs[1] || [];
      state.message = '';
    }).catch(function (err) {
      state.message = errMsg(err);
    }).then(function () {
      state.loading = false;
      refresh();
    });
  }

  /* ---------------- 局部重绘 ---------------- */
  function refresh() {
    if (FI.router.current() !== 'manifestmon' || !root) return;
    var content = document.getElementById('content');
    var saved = content ? content.scrollTop : 0;
    FI.router.refresh();
    if (content && content.scrollTop !== saved) content.scrollTop = saved;
  }

  /** 只更新状态卡片与计数，不重绘日志（避免日志区闪烁） */
  function refreshStatus() {
    if (FI.router.current() !== 'manifestmon' || !root) return;
    var host = root.querySelector('[data-mon-status]');
    if (host) host.innerHTML = statusHTML();
    var logBody = $('.log-body[data-log-id="manifestmon"]', root);
    if (logBody) logBody.scrollTop = logBody.scrollHeight;
  }

  /* ---------------- 渲染 ---------------- */
  function statusHTML() {
    var s = state.status || {};
    var running = !!s.running;
    return '<div class="stack-tight">' +
      '<div class="meta-row"><span class="mr-k">' + esc(t('status')) + '</span>' +
      '<span class="mr-v"><span class="badge' + (running ? ' accent' : '') + '">' +
      (running ? esc(t('mon_running')) : esc(t('mon_stopped'))) +
      '</span></span></div>' +
      '<div class="meta-row"><span class="mr-k">' + esc(t('mon_stat_found')) + '</span>' +
      '<span class="mr-v mono">' + esc(String(s.found || 0)) + '</span></div>' +
      '<div class="meta-row"><span class="mr-k">' + esc(t('mon_stat_ok')) + '</span>' +
      '<span class="mr-v mono">' + esc(String(s.ok || 0)) + '</span></div>' +
      '<div class="meta-row"><span class="mr-k">' + esc(t('mon_stat_failed')) + '</span>' +
      '<span class="mr-v mono">' + esc(String(s.failed || 0)) + '</span></div>' +
      '<div class="meta-row"><span class="mr-k">' + esc(t('mon_log_file')) + '</span>' +
      '<span class="mr-v mono tiny">' + esc(s.log_path || '-') +
      (s.log_path && !s.log_exists ? ' · ' + esc(t('mon_log_missing')) : '') + '</span></div>' +
      '</div>';
  }

  function render() {
    B = B || FI.backend;
    bindEvents();
    var s = state.status || {};
    var running = !!s.running;
    var busy = state.loading;

    return '<div class="view-head"><h1>' + esc(t('manifest_monitor')) + '</h1>' +
      '<span class="sub">' + esc(t('manifest_monitor_hint')) + '</span></div>' +
      '<div class="settings-wrap">' +
      UI.infoBarHTML('info', t('manifest_monitor_desc')) +
      '<div class="row gap-8 wrap">' +
      '<button class="btn btn-accent" data-act="mon-start"' + (busy || running ? ' disabled' : '') + '>' +
      (busy ? ICON('refresh', 15) : ICON('play', 15)) + esc(t('mon_start')) + '</button>' +
      '<button class="btn" data-act="mon-stop"' + (busy || !running ? ' disabled' : '') + '>' +
      ICON('stop', 15) + esc(t('mon_stop')) + '</button>' +
      '<button class="btn btn-text small" data-act="mon-clear-log">' + ICON('trash', 13) + esc(t('clear')) + '</button>' +
      '</div>' +
      (state.message ? '<div class="tiny err-text">' + esc(state.message) + '</div>' : '') +
      '<div data-mon-status class="card g-demo"><div class="g-title">' + ICON('eye', 16) + ' ' + esc(t('status')) + '</div>' +
      '<div class="g-body" style="width:100%">' + statusHTML() + '</div></div>' +
      UI.logHTML(logItems(), 'manifestmon') +
      '</div>';
  }

  /* ---------------- 动作 ---------------- */
  root.addEventListener('fi:action', function (e) {
    var d = e.detail;
    switch (d.act) {
      case 'mon-start':
        state.loading = true;
        state.message = '';
        refresh();
        B.call('StartManifestMonitor').then(function (s) {
          state.status = s;
          state.message = (s && s.running) ? '' : t('mon_start_failed');
          return B.call('GetManifestMonitorLogs');
        }).then(function (logs) {
          state.logs = logs || [];
        }).catch(function (err) {
          state.message = errMsg(err);
        }).then(function () {
          state.loading = false;
          refresh();
        });
        break;
      case 'mon-stop':
        state.loading = true;
        refresh();
        B.call('StopManifestMonitor').then(function (s) {
          state.status = s;
          UI.toast(t('mon_stopped_msg'), 'info');
        }).catch(function (err) {
          state.message = errMsg(err);
        }).then(function () {
          state.loading = false;
          refresh();
        });
        break;
      case 'mon-clear-log':
        state.logs = [];
        refresh();
        break;
    }
  });

  /* 首次进入页面时加载状态（延后到首帧渲染完成后，避免渲染期内重入路由） */
  var loadedOnce = false;
  var _render = render;
  render = function () {
    B = B || FI.backend;
    if (!loadedOnce && B) {
      loadedOnce = true;
      Promise.resolve().then(load);
    }
    return _render();
  };

  FI.router.register('manifestmon', { render: render });
})(window.FI = window.FI || {});
