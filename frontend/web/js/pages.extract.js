/* ============================================================
   pages.extract.js —— Lua 提取
   完整对齐 Fluent-Steam-Lua 的提取页（ExtractionView）：
   - AppID 输入 + 提取/停止 + 清除日志（同一行）
   - 本机账号状态行（当前账号 + 密钥源）
   - 三个选项：固定游戏版本 / 提取成就文件 / 提取 Manifest 清单
   - 日志区：空态「暂无日志」+ 实时日志 + 复制日志按钮
   - 完成后弹出「是否打开提取目录」
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var t = FI.t;
  var root = document.getElementById('view-extract');
  var B = null;

  var state = {
    status: null,     // LuaExtractStatus
    account: null,    // SteamAccountInfo
    opts: FI.store.getData('extract.opts', { pin: false, ach: false, manifest: true }),
    busy: false,
    message: '',
    doneShown: ''     // 已弹过完成提示的目录（避免重复弹窗）
  };

  function errMsg(err) { return String(err && (err.message || err.msg) || err); }
  function isRunning() { return !!(state.status && state.status.running); }
  function saveOpts() { FI.store.setData('extract.opts', state.opts); }

  /* ---------------- 后端事件（backend 就绪后绑定一次） ---------------- */
  var eventsBound = false;
  function bindEvents() {
    if (eventsBound || !FI.backend || !FI.backend.on) return;
    eventsBound = true;
    FI.backend.on('extract:log', function (msg) {
      if (state.status) {
        state.status.logs = state.status.logs || [];
        state.status.logs.push(String(msg || ''));
      }
      appendLogLine(String(msg || ''));
    });
    FI.backend.on('extract:status', function (s) {
      state.status = s || state.status;
      state.busy = false;
      renderAll();
      maybeShowDoneDialog();
    });
  }

  /* ---------------- 数据加载 ---------------- */
  function load() {
    bindEvents();
    state.busy = true;
    return Promise.all([
      B.call('GetLuaExtractStatus'),
      B.call('GetSteamAccountInfo')
    ]).then(function (rs) {
      state.status = rs[0] || { running: false, logs: [] };
      state.account = rs[1] || null;
      state.message = '';
    }).catch(function (err) {
      state.message = errMsg(err);
    }).then(function () {
      state.busy = false;
      renderAll();
      maybeShowDoneDialog();
    });
  }

  /* ---------------- 局部重绘 ---------------- */
  function refresh() {
    if (FI.router.current() !== 'extract' || !root) return;
    var content = document.getElementById('content');
    var saved = content ? content.scrollTop : 0;
    FI.router.refresh();
    if (content && content.scrollTop !== saved) content.scrollTop = saved;
  }

  function renderAll() {
    if (FI.router.current() !== 'extract' || !root) return;
    var host = root.querySelector('[data-ex-top]');
    if (host) host.innerHTML = topCardHTML();
    var logHost = root.querySelector('[data-ex-log]');
    if (logHost) logHost.innerHTML = logCardHTML();
    FI.ui.bind(root);
  }

  /* ---------------- 渲染 ---------------- */
  function accountText() {
    var a = state.account;
    if (!a || !a.account_name) return esc(t('extract_account_none'));
    return esc(t('extract_account_ok', { name: a.persona_name || a.account_name }));
  }

  function checkRowHTML(id, label, tip, on) {
    return '<label class="check-row" data-check id="' + id + '" title="' + esc(tip) + '">' +
      '<span class="check' + (on ? ' on' : '') + '">' + ICON('check', 12) + '</span>' +
      '<span class="c-label">' + esc(label) + '</span></label>';
  }

  function topCardHTML() {
    var running = isRunning();
    var inputDisabled = running || state.busy;
    return '<div class="card g-demo extract-card">' +
      '<div class="g-body" style="width:100%">' +
      '<div class="extract-input-row">' +
      '<input class="text-input grow" id="extractAppIdInput" value="' + esc((state.status && state.status.appid) || '') + '"' +
      ' placeholder="' + esc(t('extract_appid_watermark')) + '"' + (inputDisabled ? ' disabled' : '') + ' />' +
      '<button class="btn' + (running ? '' : ' btn-accent') + '" data-act="extract-run"' + (state.busy ? ' disabled' : '') + '>' +
      (running ? ICON('stop', 14) : ICON('play', 14)) + esc(running ? t('extract_stop') : t('extract_run')) + '</button>' +
      '<button class="btn" data-act="extract-clear-log"' + (state.busy ? ' disabled' : '') + '>' +
      ICON('trash', 14) + esc(t('extract_clear_log')) + '</button>' +
      '</div>' +
      '<div class="extract-login-row">' +
      '<span class="small muted">' + accountText() + '</span>' +
      '<span class="tiny muted">' + esc(t('extract_key_source', {
        n: state.account ? String(state.account.depot_key_count || 0) : '0',
        s: state.account && state.account.public_keys_ready ? t('extract_keys_ready') : t('extract_keys_missing')
      })) + '</span>' +
      '<button class="btn btn-text tiny" data-act="extract-refresh-account"' + (state.busy ? ' disabled' : '') + '>' +
      ICON('refresh', 12) + esc(t('refresh')) + '</button>' +
      '</div>' +
      '<div class="extract-options">' +
      checkRowHTML('exOptPin', t('extract_pin'), t('extract_pin_tip'), !!state.opts.pin) +
      checkRowHTML('exOptAch', t('extract_ach'), t('extract_ach_tip'), !!state.opts.ach) +
      checkRowHTML('exOptManifest', t('extract_manifest_dl'), t('extract_manifest_dl_tip'), !!state.opts.manifest) +
      '</div>' +
      (state.message ? '<div class="tiny err-text mt-8">' + esc(state.message) + '</div>' : '') +
      '</div></div>';
  }

  function logCardHTML() {
    var logs = (state.status && state.status.logs) || [];
    var lines = logs.map(function (l) {
      return '<div class="extract-log-line">' + esc(l) + '</div>';
    }).join('');
    return '<div class="card g-demo extract-log-card">' +
      (logs.length
        ? '<button class="btn btn-text tiny extract-copy-btn" data-act="extract-copy-log">' + ICON('copy', 12) + esc(t('extract_copy_log')) + '</button>'
        : '') +
      (logs.length
        ? '<div class="extract-log">' + lines + '</div>'
        : '<div class="empty-state" style="padding:26px 0">' + ICON('file', 30) +
          '<span class="e-t">' + esc(t('extract_no_log')) + '</span></div>') +
      '</div>';
  }

  function render() {
    B = B || FI.backend;
    bindEvents();
    return '<div class="view-head"><h1>' + esc(t('extract_title')) + '</h1>' +
      '<span class="sub">' + esc(t('extract_lua')) + '</span></div>' +
      '<div class="extract-page">' +
      '<div class="extract-desc tiny muted">' + esc(t('extract_desc1')) + '</div>' +
      '<div class="extract-desc tiny muted">' + esc(t('extract_desc2')) + '</div>' +
      '<div data-ex-top>' + topCardHTML() + '</div>' +
      '<div data-ex-log>' + logCardHTML() + '</div>' +
      '</div>';
  }

  /* ---------------- 日志追加（不整页重绘） ---------------- */
  function appendLogLine(msg) {
    if (FI.router.current() !== 'extract' || !root) return;
    var box = $('.extract-log', root);
    if (!box) { renderAll(); return; } /* 空态 → 有日志：整卡重绘补复制按钮 */
    box.insertAdjacentHTML('beforeend', '<div class="extract-log-line">' + esc(msg) + '</div>');
    box.scrollTop = box.scrollHeight;
  }

  /* ---------------- 完成弹窗（对齐参考实现的 ShowOpenDirectoryPrompt） ---------------- */
  function maybeShowDoneDialog() {
    var s = state.status;
    if (!s || s.running || !s.done_dir || !s.matched) return;
    if (state.doneShown === s.done_dir) return;
    state.doneShown = s.done_dir;
    var dir = s.done_dir;
    UI.dialog({
      title: t('extract_done_title'),
      body: '<div style="white-space:pre-wrap;line-height:1.7">' +
        esc(t('extract_done_body', { dir: dir })) + '</div>',
      buttons: [
        { text: t('extract_open_dir'), kind: 'btn-accent', onClick: function () {
          UI.closeDialog();
          B.call('OpenExtractFolder', dir).catch(function (err) {
            UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
          });
        } },
        { text: t('cancel'), onClick: function () { UI.closeDialog(); } }
      ]
    });
  }

  /* ---------------- 动作 ---------------- */
  var sudamaUnsub = null;

  function runOrStop() {
    if (isRunning()) {
      B.call('CancelLuaExtract').catch(function (err) {
        UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
      });
      return;
    }
    var inp = $('#extractAppIdInput', root);
    var appid = ((inp && inp.value) || '').trim();
    if (!appid) {
      state.message = t('extract_enter_appid');
      renderAll();
      return;
    }
    if (!/^\d+$/.test(appid) || parseInt(appid, 10) <= 0) {
      state.message = t('extract_appid_invalid');
      renderAll();
      return;
    }
    state.message = '';
    state.doneShown = '';
    state.status = { running: true, appid: appid, logs: state.status ? state.status.logs : [], matched: 0 };
    /* 公共密钥库下载进度走 unlock-log-{appid} 事件，桥接进提取日志 */
    if (sudamaUnsub) { try { sudamaUnsub(); } catch (e) { /* ignore */ } }
    sudamaUnsub = FI.backend.on('unlock-log-' + appid, function (msg) {
      appendLogLine(String(msg || ''));
    });
    B.call('StartLuaExtract', {
      appid: appid,
      pin_manifest: !!state.opts.pin,
      extract_achievements: !!state.opts.ach,
      download_manifests: !!state.opts.manifest
    }).then(function (id) {
      if (!id) {
        state.status.running = false;
        state.message = t('load_failed');
        renderAll();
      } else {
        renderAll();
      }
    }).catch(function (err) {
      state.status.running = false;
      state.message = errMsg(err);
      renderAll();
    });
  }

  root.addEventListener('fi:action', function (e) {
    var d = e.detail;
    switch (d.act) {
      case 'extract-run': runOrStop(); break;
      case 'extract-clear-log':
        state.status = state.status || {};
        state.status.logs = [];
        state.status.done_dir = '';
        renderAll();
        break;
      case 'extract-copy-log':
        var logs = (state.status && state.status.logs) || [];
        U.copyText(logs.join('\n'));
        UI.toast(t('extract_copied'), 'success');
        break;
      case 'extract-refresh-account':
        state.busy = true;
        renderAll();
        B.call('GetSteamAccountInfo').then(function (a) {
          state.account = a || null;
        }).catch(function (err) {
          state.message = errMsg(err);
        }).then(function () {
          state.busy = false;
          renderAll();
        });
        break;
    }
  });

  /* AppID 输入回车即提取 */
  root.addEventListener('keydown', function (e) {
    if (e.target && e.target.id === 'extractAppIdInput' && e.key === 'Enter') {
      e.preventDefault();
      runOrStop();
    }
  });

  /* 选项复选框（fi:check 由 components.js 的 data-check 委托派发） */
  root.addEventListener('fi:check', function (e) {
    var id = e.detail.el.id;
    var on = e.detail.on;
    if (id === 'exOptPin') state.opts.pin = on;
    else if (id === 'exOptAch') state.opts.ach = on;
    else if (id === 'exOptManifest') state.opts.manifest = on;
    else return;
    saveOpts();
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

  FI.router.register('extract', { render: render });
})(window.FI = window.FI || {});
