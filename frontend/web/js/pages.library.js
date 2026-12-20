/* ============================================================
   pages.library.js —— 联机游戏 / 资源 / 捐赠
   对应原 React 工程：
   - pages/LauncherPage.tsx                 → 路由 'launcher'（联机启动 / 480 指南 / OnlineFix / 已下载）
   - components/online/OnlineFixPanel.tsx   → 'launcher' 的 onlinefix 标签页
   - components/online/DownloadsPanel.tsx   → 'launcher' 的 downloads 标签页
   - pages/ResourcePage.tsx                 → 路由 'resources'（修改器 + 资源目录）
   - pages/DonatePage.tsx                   → 路由 'donate'（微信 / 支付宝收款码）
   数据与动作全部来自真实后端绑定（FI.backend.call / app.XXX）与事件
   （FI.backend.on，事件名与 React 中 Events.On 完全一致）。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var t = FI.t;

  /* 复制文本：优先走后端 CopyTextToClipboard（对齐 React 版），
     失败 / 不可用时回退浏览器剪贴板（U.copyText 自带提示）。 */
  function copyViaBackend(text) {
    var B = FI.backend;
    if (B && typeof B.call === 'function') {
      return B.call('CopyTextToClipboard', text).then(function (ok) {
        if (!ok && navigator.clipboard && navigator.clipboard.writeText) {
          return navigator.clipboard.writeText(text);
        }
        return ok;
      }).catch(function () { U.copyText(text); });
    }
    U.copyText(text);
    return Promise.resolve(true);
  }

  /* React 日志等级 → 本框架 .log-line 的 CSS 修饰类 */
  var LOG_TYPE = { success: 'ok', error: 'err', warning: 'warn' };
  function logType(level) { return LOG_TYPE[level] || ''; }

  /* 追加一条日志：写入内存数组（供重渲染恢复）+ 直接写入 DOM 日志面板 */
  function addLog(list, logId, msg, level, cap, time) {
    var line = { time: time || U.nowTime(), msg: String(msg == null ? '' : msg), type: logType(level) };
    list.push(line);
    if (cap) while (list.length > cap) list.shift();
    UI.appendLog(logId, line.msg, line.type);
  }

  /* 转圈图标（搜索 / 加载中） */
  function spinIcon(size) {
    return '<span class="animate-spin" style="display:inline-flex">' + ICON('refresh', size) + '</span>';
  }

  /* 从 localStorage 恢复持久化 UI 状态（仅合并 defaults 中已有的键） */
  function normalize(defaults, key) {
    var saved = FI.store.getData(key, {});
    var s = {};
    Object.keys(defaults).forEach(function (k) { s[k] = defaults[k]; });
    Object.keys(saved || {}).forEach(function (k) { if (k in defaults) s[k] = saved[k]; });
    return s;
  }

  /* =========================================================
     联机游戏（LauncherPage + OnlineFixPanel + DownloadsPanel）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-launcher');
    var LOG_ID = 'launcherLog';      // 运行日志面板 id
    var OFLOG_ID = 'onlineFixLog';   // OnlineFix 补丁日志面板 id
    var GUIDE480_PARAM = '-onlinefix';

    /* 持久化 UI 状态（对应 React 的 useState 初值） */
    var state = normalize({
      tab: 'launch',             // launch | guide480 | onlinefix | downloads
      mode: 'dll',               // dll | bat | changer | goldberg | args
      exePath: '',
      appID: '480',
      customArgs: '-onlinefix',
      experimental: false
    }, 'launcher.state');
    function save() { FI.store.setData('launcher.state', state); }

    /* 运行时状态（不持久化，与 React 组件内 state 对应） */
    var R = {
      running: false,            // GetOnlineGameStatus().running
      activeMode: '',            // GetOnlineGameStatus().mode
      goldbergReady: true,       // GoldbergAvailable()
      launcherLogs: [],          // 上限 500（React slice(-499) 后 push）
      ofQuery: '', ofProxy: '',
      ofProxySaving: false,
      ofSearching: false,
      ofResults: [],
      ofDetail: null,
      ofDetailLoading: false,
      ofDownloading: false,
      ofProgress: null,          // { percent, fileName, fileIndex, fileCount }
      ofLogs: [],                // 上限 200
      downloads: null,           // GetOnlineFixDownloads() 列表
      downloadsLoading: false,
      downloadsDirty: false,     // 补丁下载完成后置位，触发重取
      eventsBound: false,
      pollTimer: null
    };
    var B = null;

    /* 启动方式定义（与 React MODES 一致） */
    var MODES = [
      { value: 'dll', labelKey: 'dll_injection', descKey: 'dll_injection_desc', icon: 'cpu' },
      { value: 'bat', labelKey: 'bat_script', descKey: 'bat_script_desc', icon: 'file' },
      { value: 'changer', labelKey: 'appid_changer', descKey: 'appid_changer_desc', icon: 'restart' },
      { value: 'goldberg', labelKey: 'goldberg_mode', descKey: 'goldberg_mode_desc', icon: 'users' },
      { value: 'args', labelKey: 'args_mode', descKey: 'args_mode_desc', icon: 'terminal' }
    ];
    var TABS = ['launch', 'guide480', 'onlinefix', 'downloads'];
    function tabLabel(v) { return t('launcher_tab_' + v); }
    function currentMode() {
      return MODES.filter(function (m) { return m.value === state.mode; })[0] || MODES[0];
    }
    function activeModeLabel() {
      var m = MODES.filter(function (x) { return x.value === R.activeMode; })[0];
      return m ? t(m.labelKey) : R.activeMode;
    }

    /* 重绘（保留输入焦点：正在输入时跳过，事件驱动刷新不打断打字） */
    function safeRefresh() {
      var active = document.activeElement;
      var focusId = active && root.contains(active) ? active.id : '';
      var pos = (focusId && active.selectionStart != null) ? active.selectionStart : null;
      FI.router.refresh();
      if (focusId) {
        var el = $('#' + focusId, root);
        if (el && !el.disabled) {
          try { el.focus(); } catch (e) { /* ignore */ }
          if (pos != null && el.setSelectionRange) {
            try { el.setSelectionRange(pos, pos); } catch (e2) { /* ignore */ }
          }
        }
      }
    }

    /* ---------- 日志 ---------- */
    function addLaunchLog(msg, level, time) { addLog(R.launcherLogs, LOG_ID, msg, level, 500, time); }
    function addOFLog(msg, level, time) { addLog(R.ofLogs, OFLOG_ID, msg, level, 200, time); }

    /* ---------- 头部状态徽标（定向更新，避免整页重绘丢焦点） ---------- */
    function statusSubHTML() {
      return esc(t('status')) + '：<span class="badge ' + (R.running ? 'warn' : 'ok') + '">' +
        (R.running ? esc(t('running')) : esc(t('ready'))) + '</span>' +
        (R.running && activeModeLabel() ? ' (' + esc(activeModeLabel()) + ')' : '');
    }

    /* 运行状态变化时定向更新 DOM（对齐 React 的受控重渲染结果） */
    function updateRunUI() {
      var sub = $('#launcherStatusSub', root);
      if (sub) { sub.innerHTML = statusSubHTML(); FI.ui.popIn(sub); }
      var btn = $('#launcherStartBtn', root);
      if (btn) {
        btn.innerHTML = ICON(R.running ? 'stop' : 'play', 16) + esc(R.running ? t('stop_service') : t('start_online'));
        btn.disabled = !R.running && !state.exePath;
        cls(btn, 'btn-accent', !R.running);
        btn.style.background = R.running ? 'var(--danger)' : '';
        btn.style.borderColor = R.running ? 'var(--danger)' : '';
        btn.style.color = R.running ? '#fff' : '';
      }
      $$('[data-group="launcher-mode"]', root).forEach(function (chip) {
        var unavailable = chip.dataset.value === 'goldberg' && !R.goldbergReady;
        chip.disabled = R.running || unavailable;
        if (unavailable) chip.title = t('goldberg_unavailable');
      });
      ['launcherPath', 'launcherAppid', 'launcherArgs'].forEach(function (id) {
        var el = $('#' + id, root);
        if (el) el.disabled = R.running;
      });
      var browse = $('[data-act="launcher-browse"]', root);
      if (browse) browse.disabled = R.running;
      var detect = $('[data-act="launcher-detect"]', root);
      if (detect) detect.disabled = R.running || !state.exePath;
      var restore = $('[data-act="launcher-restore"]', root);
      if (restore) restore.disabled = R.running;
    }

    /* ---------- 事件订阅 + 首次数据加载 + 兜底轮询 ----------
       事件名与 React 中 Events.On 完全一致：
       online:launcher:log / online:launcher:state
       onlinefix:log / onlinefix:download:progress / onlinefix:download:done */
    function ensureEvents() {
      if (R.eventsBound || !FI.backend) return;
      R.eventsBound = true;
      B = FI.backend;

      /* 初次进入：状态 / Goldberg 可用性 / 历史日志 / 代理 */
      B.call('GetOnlineGameStatus').then(function (res) {
        if (!res) return;
        R.running = !!res.running;
        R.activeMode = res.mode || '';
        updateRunUI();
      }).catch(function () { /* ignore */ });
      B.call('GoldbergAvailable').then(function (ok) {
        R.goldbergReady = !!ok;
        updateRunUI();
      }).catch(function () { /* ignore */ });
      B.call('GetOnlineLauncherLogs').then(function (list) {
        if (!list) return;
        R.launcherLogs = list.map(function (e) {
          return { time: e.time || '', msg: e.message || '', type: logType(e.level) };
        });
        if (FI.router.current() === 'launcher') FI.router.refresh();
      }).catch(function () { /* ignore */ });
      B.call('GetOnlineProxy').then(function (v) { R.ofProxy = v || ''; }).catch(function () { /* ignore */ });

      /* 联机启动器日志 / 状态推送 */
      B.on('online:launcher:log', function (entry) {
        if (!entry || !entry.message) return;
        addLaunchLog(entry.message, entry.level, entry.time);
      });
      B.on('online:launcher:state', function (st) {
        R.running = !!(st && st.running);
        R.activeMode = (st && st.mode) || '';
        updateRunUI();
      });

      /* OnlineFix 补丁：日志 / 下载进度 / 下载完成 */
      B.on('onlinefix:log', function (data) {
        if (data && data.message) addOFLog(data.message, data.level || 'info', data.time);
      });
      B.on('onlinefix:download:progress', function (data) {
        var percent = Number(data && data.percent);
        R.ofProgress = {
          percent: isFinite(percent) ? Math.max(0, Math.min(100, percent)) : 0,
          fileName: (data && data.file_name) || '',
          fileIndex: (data && data.file_index) || 0,
          fileCount: (data && data.file_count) || 0
        };
        updateOfProgressDOM();
      });
      B.on('onlinefix:download:done', function (result) {
        R.ofDownloading = false;
        R.ofProgress = null;
        if (result && result.message) addOFLog(result.message, result.success ? 'success' : 'error');
        if (result && result.dir && result.success) {
          addOFLog(result.dir, 'info');
          R.downloadsDirty = true;      // 对齐 React onDownloaded → DownloadsPanel 重取
          maybeFetchDownloads();
        }
        safeRefresh();
      });

      /* 兜底轮询：事件是主来源，但慢事件 / 丢事件不能让页面卡在“运行中” */
      R.pollTimer = setInterval(function () {
        if (FI.router.current() !== 'launcher' || !FI.backend) return;
        FI.backend.call('GetOnlineGameStatus').then(function (res) {
          if (!res) return;
          var changed = (!!res.running) !== R.running || (res.mode || '') !== R.activeMode;
          R.running = !!res.running;
          R.activeMode = res.mode || '';
          if (changed) updateRunUI();
        }).catch(function () { /* ignore */ });
      }, 5000);
    }

    /* ---------- 已下载面板数据（对齐 DownloadsPanel 的 load） ---------- */
    function maybeFetchDownloads() {
      if (state.tab !== 'downloads') return;
      if (R.downloads && !R.downloadsDirty) return;
      if (R.downloadsLoading) return;
      B = FI.backend;
      R.downloadsLoading = true;
      B.call('GetOnlineFixDownloads').then(function (list) {
        R.downloads = list || [];
        R.downloadsDirty = false;
      }).catch(function () {
        R.downloads = [];
        R.downloadsDirty = false;
      }).then(function () {
        R.downloadsLoading = false;
        if (FI.router.current() === 'launcher') safeRefresh();
      });
    }

    /* ---------- 渲染：联机启动标签页 ---------- */
    function modeChipsHTML() {
      return MODES.map(function (m) {
        var unavailable = m.value === 'goldberg' && !R.goldbergReady;
        var disabled = R.running || unavailable;
        return '<button type="button" class="chip' + (state.mode === m.value ? ' on' : '') + '"' +
          ' data-group="launcher-mode" data-value="' + m.value + '"' +
          (disabled ? ' disabled' : '') +
          (unavailable ? ' title="' + esc(t('goldberg_unavailable')) + '"' : '') +
          '>' + ICON(m.icon, 14) + esc(t(m.labelKey)) + '</button>';
      }).join('');
    }

    function launchPanel() {
      var m = currentMode();
      var html = '';

      /* 启动方式卡片 */
      html += UI.cardHTML(t('launch_mode'), t(m.descKey),
        '<div class="chips" style="width:100%">' + modeChipsHTML() + '</div>');

      /* 游戏路径 / AppID / 自定义参数 / Goldberg 选项 */
      var fields = '';
      fields += '<div class="field"><label>' + esc(t('game_path')) + '</label>' +
        '<div class="input-with-btn">' +
        '<input class="text-input" id="launcherPath" placeholder="' + esc(t('select_game_exe')) + '" value="' + esc(state.exePath) + '"' + (R.running ? ' disabled' : '') + ' />' +
        '<button type="button" class="btn" data-act="launcher-browse"' + (R.running ? ' disabled' : '') + '>' + ICON('folder', 15) + esc(t('browse')) + '</button>' +
        '</div></div>';
      fields += '<div class="field"><label>' + esc(t('appid')) + '</label>' +
        '<div class="input-with-btn">' +
        '<input class="text-input" id="launcherAppid" value="' + esc(state.appID) + '"' + (R.running ? ' disabled' : '') + ' />' +
        '<button type="button" class="btn" data-act="launcher-detect"' + (R.running || !state.exePath ? ' disabled' : '') + '>' + ICON('search', 15) + esc(t('detect_appid')) + '</button>' +
        '</div><div class="hint">' + esc(t('appid_default_hint')) + '</div></div>';
      if (state.mode === 'args') {
        fields += '<div class="field full"><label>' + esc(t('custom_args')) + '</label>' +
          '<input class="text-input" id="launcherArgs" placeholder="' + esc(t('custom_args_placeholder')) + '" value="' + esc(state.customArgs) + '"' + (R.running ? ' disabled' : '') + ' /></div>';
      }
      if (state.mode === 'goldberg') {
        fields += '<div class="field full"><div class="row gap-16 wrap">' +
          UI.checkHTML({ id: 'tgExperimental', on: state.experimental, label: t('goldberg_experimental') }) +
          '<button type="button" class="btn" data-act="launcher-restore"' + (R.running ? ' disabled' : '') + '>' + ICON('restart', 15) + esc(t('goldberg_restore')) + '</button>' +
          '</div></div>';
      }
      html += UI.cardHTML(t('game_path'), '', '<div class="tool-form" style="width:100%">' + fields + '</div>');

      /* 启动 / 停止大按钮（运行中红色，对齐 React） */
      html += '<button type="button" class="btn big-btn mb-16" id="launcherStartBtn" data-act="launcher-start"' +
        (!R.running && !state.exePath ? ' disabled' : '') +
        (R.running ? ' style="background:var(--danger);border-color:var(--danger);color:#fff"' : '') + '>' +
        ICON(R.running ? 'stop' : 'play', 16) + esc(R.running ? t('stop_service') : t('start_online')) + '</button>';

      /* 运行日志 */
      html += '<div class="section-title">' + esc(t('operation_log')) + '</div>' + UI.logHTML(R.launcherLogs, LOG_ID);
      return html;
    }

    /* ---------- 渲染：480 指南标签页 ---------- */
    function guidePanel() {
      return UI.cardHTML(t('guide480_title'), '',
        '<div class="muted small" style="line-height:1.75">' + esc(t('guide480_body')) + '</div>') +
        UI.cardHTML(t('guide480_steps'), '',
          '<div class="stack-tight">' +
          '<div class="small">' + esc(t('guide480_step1')) + '</div>' +
          '<div class="small">' + esc(t('guide480_step2')) + '</div>' +
          '<div class="small">' + esc(t('guide480_step3')) + '</div>' +
          '</div>' +
          '<div class="row gap-8 mt-12" style="width:100%">' +
          '<div class="code-block grow">' + esc(GUIDE480_PARAM) + '</div>' +
          '<button type="button" class="btn" data-act="copy-param" data-value="' + esc(GUIDE480_PARAM) + '" title="' + esc(t('guide480_copy_tip')) + '">' + ICON('copy', 15) + esc(t('guide480_param')) + '</button>' +
          '</div>' +
          '<div class="tiny muted mt-8">' + esc(t('guide480_copy_tip')) + '</div>') +
        UI.statusHTML('warning', t('guide480_limit'), t('guide480_patch_hint'));
    }

    /* ---------- 渲染：OnlineFix 标签页 ---------- */
    function ofProgressLabel() {
      var p = R.ofProgress;
      if (!p) return t('onlinefix_download');
      if (p.fileName) return t('onlinefix_downloading', { file: p.fileName });
      return t('onlinefix_download') + ' ' + Math.round(p.percent) + '%';
    }

    /* 下载进行中：定向刷新进度条（label / 百分比 / 条宽） */
    function updateOfProgressDOM() {
      var p = R.ofProgress;
      if (!p) return;
      var val = $('[data-progress-val="ofProgress"]', root);
      var bar = $('[data-progress-bar="ofProgress"]', root);
      if (!val || !bar) return; // 进度块尚未渲染（其他标签页）
      var pct = Math.max(0, Math.min(100, Math.round(p.percent)));
      val.textContent = pct + '%';
      bar.style.width = pct + '%';
      var label = $('.dl-progress .grow', root);
      if (label) label.textContent = ofProgressLabel() + (p.fileCount > 0 ? ' (' + p.fileIndex + '/' + p.fileCount + ')' : '');
    }

    function ofResultsHTML() {
      if (!R.ofResults.length) {
        return '<div class="muted small" style="padding:18px;text-align:center">' +
          esc(R.ofSearching ? t('onlinefix_searching') : t('onlinefix_no_results')) + '</div>';
      }
      return R.ofResults.map(function (item, idx) {
        var meta = [item.version_text, item.source, item.updated_text].filter(Boolean).join(' · ');
        return '<button type="button" class="list-pick" data-act="of-pick" data-id="' + idx + '"' +
          (R.ofDetailLoading ? ' disabled' : '') + '>' +
          ICON('gamepad', 16) +
          '<span class="grow" style="text-align:left;min-width:0">' +
          '<span class="strong small ellipsis" style="display:block">' + esc(item.title) + '</span>' +
          '<span class="muted tiny ellipsis" style="display:block">' + esc(meta) + '</span>' +
          '</span>' + ICON('chevronRight', 13) + '</button>';
      }).join('');
    }

    function ofDetailHTML() {
      var d = R.ofDetail;
      if (!d) return '';
      var files = d.files || [];
      var filesHTML;
      if (!files.length) {
        filesHTML = '<div class="muted small" style="padding:14px;text-align:center">' + esc(t('onlinefix_no_files')) + '</div>';
      } else {
        filesHTML = files.map(function (f) {
          return '<div class="of-file">' +
            '<span class="grow ellipsis">' + ICON('file', 14) + ' ' + esc(f.name) + '</span>' +
            '<span class="mono muted tiny">' + esc(f.size_text || f.date_text || '') + '</span></div>';
        }).join('');
      }

      return '<div class="card g-demo mb-16">' +
        /* 标题 + 元信息 + 返回 */
        '<div class="row gap-8" style="align-items:flex-start">' +
        '<div class="grow" style="min-width:0"><div class="g-title" style="font-size:1rem;word-break:break-word">' + esc(d.title) + '</div>' +
        '<div class="row gap-16 wrap small muted mt-8">' +
        (d.version_text ? '<span>' + esc(t('onlinefix_version')) + ': ' + esc(d.version_text) + '</span>' : '') +
        (d.source ? '<span>' + esc(t('onlinefix_source')) + ': ' + esc(d.source) + '</span>' : '') +
        (d.updated_text ? '<span>' + esc(t('onlinefix_updated')) + ': ' + esc(d.updated_text) + '</span>' : '') +
        '</div></div>' +
        '<button type="button" class="btn" data-act="of-back"' + (R.ofDownloading ? ' disabled' : '') + '>' + ICON('chevronLeft', 14) + esc(t('onlinefix_back')) + '</button>' +
        '</div>' +
        UI.infoBarHTML('info', t('onlinefix_password_note')) +
        /* 文件列表 */
        '<div class="section-title">' + esc(t('onlinefix_files')) +
        ' <span class="muted tiny">' + esc(t('onlinefix_file_count', { count: files.length })) + '</span></div>' +
        '<div class="stack-tight" style="max-height:180px;overflow-y:auto">' + filesHTML + '</div>' +
        /* 使用说明 */
        '<div class="row mt-12"><span class="section-title grow" style="margin:0">' + esc(t('onlinefix_instructions')) + '</span>' +
        '<button type="button" class="btn btn-text small" data-act="of-copy-instructions"' + (d.instructions ? '' : ' disabled') + '>' + ICON('copy', 13) + esc(t('copy')) + '</button></div>' +
        '<pre class="code-block" style="white-space:pre-wrap;word-break:break-word;max-height:240px;overflow-y:auto">' +
        esc(d.instructions || t('onlinefix_no_files')) + '</pre>' +
        /* 下载进度 */
        (R.ofDownloading ? '<div class="mt-12">' +
          UI.progressBlockHTML(ofProgressLabel() +
            (R.ofProgress && R.ofProgress.fileCount > 0 ? ' (' + R.ofProgress.fileIndex + '/' + R.ofProgress.fileCount + ')' : ''),
            R.ofProgress ? Math.round(R.ofProgress.percent) : 0, 'ofProgress') + '</div>' : '') +
        /* 下载 / 取消按钮 */
        '<div class="row gap-8 mt-12">' +
        '<button type="button" class="btn btn-accent" data-act="of-download"' +
        (R.ofDownloading || !files.length ? ' disabled' : '') + '>' + ICON('download', 15) + esc(t('onlinefix_download')) + '</button>' +
        (R.ofDownloading ? '<button type="button" class="btn" data-act="of-cancel-download">' + ICON('close', 15) + esc(t('onlinefix_cancel_download')) + '</button>' : '') +
        '</div></div>';
    }

    function onlineFixPanel() {
      return UI.cardHTML(t('onlinefix_desc'), '',
        /* 搜索行 */
        '<div class="row gap-8 mb-12" style="width:100%"><div class="search-box grow">' + ICON('search', 15) +
        '<input class="text-input" id="ofSearch" placeholder="' + esc(t('onlinefix_search_placeholder')) + '" value="' + esc(R.ofQuery) + '"' +
        (R.ofSearching || R.ofDownloading ? ' disabled' : '') + ' /></div>' +
        '<button type="button" class="btn btn-accent" data-act="of-search"' +
        (R.ofSearching || R.ofDownloading ? ' disabled' : '') + '>' +
        (R.ofSearching ? spinIcon(14) : ICON('search', 14)) + esc(t('onlinefix_search')) + '</button></div>' +
        /* 代理行 */
        '<div class="row gap-8" style="width:100%">' +
        '<span class="small muted" style="min-width:70px;white-space:nowrap">' + esc(t('onlinefix_proxy')) + '</span>' +
        '<input class="text-input grow" id="ofProxy" placeholder="' + esc(t('onlinefix_proxy_placeholder')) + '" value="' + esc(R.ofProxy) + '" />' +
        '<button type="button" class="btn" data-act="of-save-proxy"' + (R.ofProxySaving ? ' disabled' : '') + '>' + ICON('save', 14) + esc(t('onlinefix_save_proxy')) + '</button></div>' +
        '<div class="tiny muted mt-8">' + esc(t('onlinefix_proxy_hint')) + '</div>') +
        /* 结果 / 详情 */
        (R.ofDetail ? ofDetailHTML() :
          '<div class="card g-demo mb-16"><div class="row"><div class="g-title grow">' + esc(t('onlinefix_search')) + '</div>' +
          (R.ofSearching ? '<span class="muted tiny">' + esc(t('onlinefix_searching')) + '</span>' : '') +
          '</div><div class="stack-tight" style="max-height:360px;overflow-y:auto">' + ofResultsHTML() + '</div></div>') +
        /* 补丁日志 */
        '<div class="section-title">' + esc(t('onlinefix_log')) + '</div>' + UI.logHTML(R.ofLogs, OFLOG_ID);
    }

    /* ---------- 渲染：已下载标签页（DownloadsPanel） ---------- */
    function downloadsPanel() {
      var list = R.downloads || [];
      var body;
      if (R.downloads == null && R.downloadsLoading) {
        body = '<div class="empty-state">' + spinIcon(30) + '<span class="e-t">' + esc(t('loading')) + '</span></div>';
      } else if (!list.length) {
        body = UI.empty('download', t('onlinefix_empty_downloads'));
      } else {
        body = '<div class="stack-tight">' + list.map(function (e) {
          return '<div class="dl-entry">' +
            '<div class="grow" style="min-width:0">' +
            '<div class="strong small ellipsis">' + esc(e.name) + '</div>' +
            '<div class="muted tiny">' + esc(t('onlinefix_file_count', { count: e.file_count || 0 })) +
            ' · ' + esc(U.fmtBytes(e.size_bytes || 0)) +
            (e.modified_at ? ' · ' + esc(e.modified_at) : '') + '</div></div>' +
            '<button type="button" class="icon-btn" data-act="dl-folder" data-id="' + esc(e.name) + '" title="' + esc(t('onlinefix_open_folder')) + '">' + ICON('folder', 15) + '</button>' +
            '<button type="button" class="icon-btn" data-act="dl-delete" data-id="' + esc(e.name) + '" title="' + esc(t('onlinefix_delete')) + '">' + ICON('trash', 15) + '</button>' +
            '</div>';
        }).join('') + '</div>';
      }
      return UI.cardHTML(t('launcher_tab_downloads'), t('onlinefix_password_note'),
        '<div class="row gap-8 mb-12" style="width:100%"><span class="grow"></span>' +
        '<button type="button" class="icon-btn" data-act="dl-refresh" title="' + esc(t('onlinefix_refresh')) + '"' + (R.downloadsLoading ? ' disabled' : '') + '>' +
        (R.downloadsLoading ? spinIcon(15) : ICON('refresh', 15)) + '</button></div>' + body);
    }

    /* ---------- 页面渲染 ---------- */
    function render() {
      B = FI.backend;
      ensureEvents();
      maybeFetchDownloads();

      var tabs = UI.tabsHTML('launcherTab', TABS.map(function (v) {
        return { value: v, label: tabLabel(v) };
      }), state.tab);
      var panels = TABS.map(function (v) {
        var body = v === 'launch' ? launchPanel()
          : v === 'guide480' ? guidePanel()
            : v === 'onlinefix' ? onlineFixPanel()
              : downloadsPanel();
        return UI.panelHTML('launcherTab', v, body, state.tab === v);
      }).join('');

      return '<div class="view-head"><h1>' + esc(t('launcher_title')) + '</h1>' +
        '<span class="sub" id="launcherStatusSub">' + statusSubHTML() + '</span></div>' +
        tabs + panels;
    }

    /* ---------- 输入绑定 ---------- */
    root.addEventListener('input', function (e) {
      var id = e.target.id;
      if (id === 'launcherPath') {
        state.exePath = e.target.value; save();
        var detect = $('[data-act="launcher-detect"]', root);
        if (detect) detect.disabled = R.running || !state.exePath;
        var btn = $('#launcherStartBtn', root);
        if (btn && !R.running) btn.disabled = !state.exePath;
        return;
      }
      if (id === 'launcherAppid') { state.appID = e.target.value; save(); return; }
      if (id === 'launcherArgs') { state.customArgs = e.target.value; save(); return; }
      if (id === 'ofSearch') { R.ofQuery = e.target.value; return; }
      if (id === 'ofProxy') { R.ofProxy = e.target.value; return; }
    });

    /* 回车触发补丁搜索（对齐 React onKeyDown） */
    root.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && e.target.id === 'ofSearch') doOfSearch();
    });

    root.addEventListener('fi:check', function (e) {
      if (e.detail.el.id === 'tgExperimental') { state.experimental = e.detail.on; save(); }
    });

    root.addEventListener('fi:chip', function (e) {
      if (e.detail.group !== 'launcher-mode') return;
      state.mode = e.detail.value; save();
      FI.router.refresh();
    });

    root.addEventListener('fi:tab', function (e) {
      if (e.detail.group !== 'launcherTab') return;
      state.tab = e.detail.value; save();
      if (state.tab === 'downloads') maybeFetchDownloads();
    });

    /* ---------- 动作 ---------- */
    function doOfSearch() {
      var q = String(R.ofQuery || '').trim();
      if (!q || R.ofSearching) return;
      R.ofSearching = true;
      R.ofDetail = null;           // 对齐 React：搜索时清空详情
      R.ofResults = [];
      addOFLog(t('onlinefix_search') + ': ' + q);
      FI.router.refresh();
      B.call('SearchOnlineFix', q).then(function (res) {
        if (res && res.items && res.items.length) {
          R.ofResults = res.items;
          addOFLog(t('onlinefix_found_count', { count: res.items.length }));
        } else {
          addOFLog((res && res.message) || t('onlinefix_no_results'), 'warning');
        }
      }).catch(function (err) {
        addOFLog(t('onlinefix_no_results') + ': ' + String(err), 'error');
      }).then(function () {
        R.ofSearching = false;
        if (FI.router.current() === 'launcher') FI.router.refresh();
      });
    }

    function doOfPick(idx) {
      if (R.ofDetailLoading) return;
      var item = R.ofResults[Number(idx)];
      if (!item) return;
      R.ofDetailLoading = true;
      addOFLog(t('onlinefix_loading_detail') + ' ' + item.title);
      FI.router.refresh();
      B.call('GetOnlineFixDetail', item.url).then(function (res) {
        if (res && res.success && res.detail) {
          R.ofDetail = res.detail;
        } else {
          addOFLog((res && res.message) || t('onlinefix_no_results'), 'warning');
        }
      }).catch(function (err) {
        addOFLog(t('onlinefix_loading_detail') + ': ' + String(err), 'error');
      }).then(function () {
        R.ofDetailLoading = false;
        if (FI.router.current() === 'launcher') FI.router.refresh();
      });
    }

    function doOfDownload() {
      var d = R.ofDetail;
      if (!d || R.ofDownloading) return;
      R.ofDownloading = true;
      R.ofProgress = { percent: 0, fileName: '', fileIndex: 0, fileCount: (d.files || []).length };
      FI.router.refresh();
      B.call('StartOnlineFixDownload', {
        article_url: d.article_url,
        game_dir_name: d.game_dir_name,
        title: d.title,
        version_text: d.version_text,
        source: d.source,
        instructions: d.instructions,
        uploads_base_url: d.uploads_base_url,
        files: d.files || []
      }).then(function (res) {
        if (!res || !res.success) {
          R.ofDownloading = false;
          R.ofProgress = null;
          addOFLog((res && res.message) || t('onlinefix_download_failed'), 'error');
          FI.router.refresh();
        }
        /* 成功时等待 onlinefix:download:done 事件收尾 */
      }).catch(function (err) {
        R.ofDownloading = false;
        R.ofProgress = null;
        addOFLog(t('onlinefix_download_failed') + ': ' + String(err), 'error');
        FI.router.refresh();
      });
    }

    function doLaunchStart() {
      /* 运行中 → 停止 */
      if (R.running) {
        B.call('StopOnlineGame').then(function (res) {
          R.running = !!res.running;
          R.activeMode = res.mode || '';
          addLaunchLog(res.message);
          FI.router.refresh();
        }).catch(function (err) { addLaunchLog(String(err), 'error'); });
        return;
      }
      if (!state.exePath) {
        addLaunchLog(t('select_game_exe'), 'warning');
        return;
      }
      var targetID = String(state.appID || '').trim() || '480';
      addLaunchLog(t('start_mode_log', { mode: t(currentMode().labelKey), appid: targetID }));
      var p;
      switch (state.mode) {
        case 'dll': p = B.call('LaunchOnlineGameDLL', state.exePath, targetID); break;
        case 'bat': p = B.call('LaunchOnlineGameBAT', state.exePath, targetID); break;
        case 'changer': p = B.call('LaunchOnlineGameChanger', state.exePath, targetID); break;
        case 'goldberg': p = B.call('LaunchOnlineGameGoldberg', state.exePath, targetID, state.experimental); break;
        case 'args': p = B.call('LaunchOnlineGameArgs', state.exePath, targetID, state.customArgs); break;
        default: return;
      }
      p.then(function (res) {
        if (!res) return;
        R.running = !!res.running;
        R.activeMode = res.mode || '';
        addLaunchLog(res.message, res.success ? 'success' : 'error');
        FI.router.refresh();
      }).catch(function (err) {
        addLaunchLog(t('call_failed') + ': ' + String(err), 'error');
      });
    }

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        /* 选择游戏 exe（SelectGameExecutable） */
        case 'launcher-browse':
          B.call('SelectGameExecutable').then(function (path) {
            if (!path) return;
            state.exePath = path; save();
            addLaunchLog(t('selected') + ': ' + path);
            FI.router.refresh();
          }).catch(function (err) { addLaunchLog(String(err), 'error'); });
          break;
        /* 自动识别 AppID（DetectGameAppID） */
        case 'launcher-detect':
          if (!state.exePath) return;
          B.call('DetectGameAppID', state.exePath).then(function (id) {
            if (id) {
              state.appID = id; save();
              addLaunchLog(t('appid_detected', { appid: id }), 'success');
            } else {
              addLaunchLog(t('appid_not_detected'), 'warning');
            }
            FI.router.refresh();
          }).catch(function (err) { addLaunchLog(String(err), 'error'); });
          break;
        /* 启动联机 / 停止服务 */
        case 'launcher-start': doLaunchStart(); break;
        /* 还原 Goldberg DLL（RestoreGoldbergOnline） */
        case 'launcher-restore':
          if (!state.exePath) { addLaunchLog(t('select_game_exe'), 'warning'); return; }
          B.call('RestoreGoldbergOnline', state.exePath).then(function (res) {
            addLaunchLog(res.message, res.success ? 'success' : 'error');
          }).catch(function (err) { addLaunchLog(String(err), 'error'); });
          break;
        /* 复制 480 启动参数 */
        case 'copy-param':
          copyViaBackend(d.value || GUIDE480_PARAM).then(function (ok) {
            addLaunchLog(ok ? t('guide480_copied') : t('copy_failed'), ok ? 'success' : 'error');
          }).catch(function (err) { addLaunchLog(String(err), 'error'); });
          break;
        /* ---- OnlineFix ---- */
        case 'of-search': doOfSearch(); break;
        case 'of-pick': doOfPick(d.id); break;
        case 'of-back':
          if (R.ofDownloading) return;
          R.ofDetail = null;
          FI.router.refresh();
          break;
        case 'of-save-proxy':
          R.ofProxySaving = true;
          FI.router.refresh();
          B.call('SetOnlineProxy', String(R.ofProxy || '').trim()).then(function () {
            addOFLog(t('onlinefix_proxy_saved'), 'success');
          }).catch(function (err) {
            addOFLog(t('onlinefix_proxy') + ': ' + String(err), 'error');
          }).then(function () {
            R.ofProxySaving = false;
            if (FI.router.current() === 'launcher') FI.router.refresh();
          });
          break;
        case 'of-copy-instructions':
          if (!(R.ofDetail && R.ofDetail.instructions)) return;
          copyViaBackend(R.ofDetail.instructions).then(function () {
            addOFLog(t('onlinefix_instructions_copied'), 'success');
          }).catch(function (err) { addOFLog(String(err), 'error'); });
          break;
        case 'of-download': doOfDownload(); break;
        case 'of-cancel-download':
          B.call('CancelOnlineFixDownload').then(function () {
            addOFLog(t('onlinefix_cancel_download'), 'warning');
          }).catch(function (err) { addOFLog(String(err), 'error'); });
          break;
        /* ---- 已下载管理 ---- */
        case 'dl-refresh':
          R.downloads = null;
          maybeFetchDownloads();
          break;
        case 'dl-folder':
          B.call('OpenOnlineFixFolder', d.id).catch(function () { /* 打开资源管理器尽力而为 */ });
          break;
        case 'dl-delete':
          UI.confirm(t('onlinefix_delete'), t('onlinefix_delete_confirm', { name: d.id }), function () {
            B.call('DeleteOnlineFixDownload', d.id).then(function (ok) {
              if (ok) {
                R.downloads = (R.downloads || []).filter(function (x) { return x.name !== d.id; });
                FI.router.refresh();
              }
            }).catch(function () { /* ignore */ });
          }, t('confirm'));
          break;
        /* 清空日志（DOM 清理由 app.js 全局处理，这里同步内存数组） */
        case 'clear-log':
          if (d.log === LOG_ID) R.launcherLogs.length = 0;
          else if (d.log === OFLOG_ID) R.ofLogs.length = 0;
          break;
      }
    });

    FI.router.register('launcher', { render: render });
  })();

  /* =========================================================
     资源（ResourcePage：修改器搜索 / 已安装 / 资源目录 / 进度 / 日志）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-resources');
    var RESLOG_ID = 'resLog';

    /* 持久化 UI 状态 */
    var state = normalize({
      category: 'trainer',       // trainer | all | crack | tools | other
      searchQuery: '',
      resourceQuery: ''
    }, 'resources.state');
    function save() { FI.store.setData('resources.state', state); }

    /* 运行时状态 */
    var R = {
      searchResults: [],         // SearchTrainers 结果
      searchLoading: false,
      selTrainer: null,          // 选中的修改器（对象引用，对齐 React）
      installed: [],             // ListInstalledTrainers 结果
      selInstalled: null,
      resourceData: null,        // LoadResourceJSON 结果
      resourceLoading: false,
      logs: [],                  // 无上限（对齐 React）
      progress: null,            // { downloaded, total }
      eventsBound: false,
      needInstallLoad: true,
      lastList: []               // 当前渲染的资源列表（供下载按钮按序号取值）
    };
    var B = null;

    var CATEGORY_KEYS = ['trainer', 'all', 'crack', 'tools', 'other'];
    var CATEGORY_LABEL = {
      trainer: 'category_trainer', all: 'category_all', crack: 'category_crack',
      tools: 'category_tools', other: 'category_other'
    };
    var CATEGORY_MAP = { crack: 'crack_patches', tools: 'tools', other: 'other_resources' };
    function categoryLabel(key) {
      var k = CATEGORY_LABEL[key];
      return k ? t(k) : key;
    }
    function sourceLabel(s) {
      if (s === 'main') return t('source_main');
      if (s === 'archive') return t('source_archive');
      return s;
    }

    function safeRefresh() {
      var active = document.activeElement;
      var focusId = active && root.contains(active) ? active.id : '';
      var pos = (focusId && active.selectionStart != null) ? active.selectionStart : null;
      FI.router.refresh();
      if (focusId) {
        var el = $('#' + focusId, root);
        if (el && !el.disabled) {
          try { el.focus(); } catch (e) { /* ignore */ }
          if (pos != null && el.setSelectionRange) {
            try { el.setSelectionRange(pos, pos); } catch (e2) { /* ignore */ }
          }
        }
      }
    }

    function addResLog(msg) { addLog(R.logs, RESLOG_ID, msg, '', 0); }

    /* ---------- 事件订阅（事件名与 React Events.On 一致） ---------- */
    function applyProgress(data) {
      R.progress = {
        downloaded: Number(data && data.downloaded) || 0,
        total: Number(data && data.total) || 0
      };
      updateProgressDOM();
    }
    function ensureEvents() {
      if (R.eventsBound || !FI.backend) return;
      R.eventsBound = true;
      B = FI.backend;
      B.on('trainer:download:log', function (data) { addResLog(data == null ? '' : String(data)); });
      B.on('resource:download:log', function (data) { addResLog(data == null ? '' : String(data)); });
      B.on('trainer:download:progress', applyProgress);
      B.on('resource:download:progress', applyProgress);
    }

    /* ---------- 进度 ---------- */
    function progressPct() {
      var p = R.progress;
      if (!p || !p.total || p.total <= 0) return 0;
      return Math.min(100, Math.round((p.downloaded / p.total) * 100));
    }
    function progressLabel() {
      var p = R.progress;
      if (p && p.total > 0) {
        return (p.downloaded / 1048576).toFixed(1) + ' MB / ' + (p.total / 1048576).toFixed(1) + ' MB';
      }
      return t('resource_downloading');
    }
    /* 下载进行中：定向刷新进度条 */
    function updateProgressDOM() {
      var val = $('[data-progress-val="resProgress"]', root);
      var bar = $('[data-progress-bar="resProgress"]', root);
      if (!val || !bar) return;
      var pct = progressPct();
      val.textContent = pct + '%';
      bar.style.width = pct + '%';
      var label = $('.dl-progress .grow', root);
      if (label) label.textContent = progressLabel();
    }

    /* ---------- 数据加载 ---------- */
    function loadInstalled() {
      B = FI.backend;
      B.call('ListInstalledTrainers').then(function (list) {
        R.installed = list || [];
        if (FI.router.current() === 'resources') safeRefresh();
      }).catch(function (err) {
        addResLog(t('trainer_installed') + ' ' + t('load_failed') + ': ' + String(err));
      });
    }

    function refreshResourceData(force) {
      if (R.resourceLoading) return;
      B = FI.backend;
      R.resourceLoading = true;
      addResLog(force ? t('resource_refresh') : t('resource_loading'));
      FI.router.refresh();
      B.call('LoadResourceJSON', force).then(function (data) {
        R.resourceData = data;
        addResLog(t('resource_loaded'));
      }).catch(function (err) {
        addResLog(t('resource_load_failed') + ': ' + String(err));
      }).then(function () {
        R.resourceLoading = false;
        if (FI.router.current() === 'resources') FI.router.refresh();
      });
    }

    /* ---------- 动作 ---------- */
    function doTrainerSearch() {
      var q = String(state.searchQuery || '').trim();
      if (!q) {
        R.searchResults = [];
        R.selTrainer = null;
        FI.router.refresh();
        return;
      }
      R.searchLoading = true;
      R.searchResults = [];
      R.selTrainer = null;
      FI.router.refresh();
      B.call('SearchTrainers', q).then(function (results) {
        R.searchResults = results || [];
        if (!R.searchResults.length) addResLog(t('resource_no_results'));
      }).catch(function (err) {
        addResLog(t('search_failed') + ': ' + String(err));
      }).then(function () {
        R.searchLoading = false;
        if (FI.router.current() === 'resources') safeRefresh();
      });
    }

    function doDownloadTrainer() {
      var tr = R.selTrainer;
      if (!tr) return;
      R.progress = { downloaded: 0, total: 0 };
      addResLog(t('download') + ': ' + (tr.trainer_name || tr.game_name));
      FI.router.refresh();
      B.call('DownloadTrainer', tr).then(function (res) {
        addResLog(res.message);
        if (res && res.success) loadInstalled();
      }).catch(function (err) {
        addResLog(t('download_failed') + ': ' + String(err));
      }).then(function () {
        R.progress = null;
        if (FI.router.current() === 'resources') FI.router.refresh();
      });
    }

    function doLaunchTrainer() {
      var it = R.selInstalled;
      if (!it || !it.exe) return;
      B.call('LaunchTrainer', it.exe).then(function (ok) {
        addResLog(ok ? t('launch') + ': ' + it.name : t('launch_failed'));
      }).catch(function (err) {
        addResLog(t('launch_failed') + ': ' + String(err));
      });
    }

    function doDeleteTrainer() {
      var it = R.selInstalled;
      if (!it) return;
      B.call('DeleteTrainer', it.path).then(function (ok) {
        addResLog(ok ? t('delete') + ': ' + it.name : t('delete_failed'));
        if (ok) {
          R.selInstalled = null;
          loadInstalled();
        }
      }).catch(function (err) {
        addResLog(t('delete_failed') + ': ' + String(err));
      });
    }

    function doDownloadResource(item) {
      R.progress = { downloaded: 0, total: 0 };
      FI.router.refresh();
      B.call('DownloadResource', item).then(function (res) {
        addResLog(res.message);
        if (res && res.path) addResLog(t('resource_path') + ': ' + res.path);
      }).catch(function (err) {
        addResLog(t('download_failed') + ': ' + String(err));
      }).then(function () {
        R.progress = null;
        if (FI.router.current() === 'resources') FI.router.refresh();
      });
    }

    /* ---------- 渲染：修改器标签页 ---------- */
    function trainerPanel() {
      var resultsHTML;
      if (!R.searchResults.length) {
        resultsHTML = '<div class="muted small" style="padding:18px;text-align:center">' +
          esc(R.searchLoading ? t('resource_searching') : t('resource_no_results')) + '</div>';
      } else {
        resultsHTML = R.searchResults.map(function (tr, i) {
          var on = R.selTrainer === tr;
          return '<button type="button" class="list-pick' + (on ? ' on' : '') + '" data-act="trainer-pick" data-id="' + i + '">' +
            ICON('gamepad', 16) +
            '<span class="grow" style="text-align:left;min-width:0">' +
            '<span class="strong small ellipsis" style="display:block">' + esc(tr.trainer_name || tr.game_name) + '</span>' +
            '<span class="muted tiny ellipsis" style="display:block">' +
            esc(tr.game_name) + ' · ' + esc(tr.author) + ' · ' + esc(sourceLabel(tr.source)) + '</span></span>' +
            (on ? ICON('check', 14) : '') + '</button>';
        }).join('');
      }

      var installedHTML;
      if (!R.installed.length) {
        installedHTML = '<div class="muted small" style="padding:18px;text-align:center">' +
          esc(t('trainer_installed')) + ' ' + esc(t('empty')) + '</div>';
      } else {
        installedHTML = R.installed.map(function (it, i) {
          var on = R.selInstalled === it;
          return '<button type="button" class="list-pick' + (on ? ' on' : '') + '" data-act="installed-pick" data-id="' + i + '">' +
            ICON('puzzle', 16) +
            '<span class="grow" style="text-align:left;min-width:0">' +
            '<span class="strong small ellipsis" style="display:block">' + esc(it.name) + '</span>' +
            '<span class="muted tiny ellipsis" style="display:block">' +
            esc(it.version || t('resource_unknown_version')) + ' · ' +
            esc(it.exe ? t('resource_executable') : t('resource_no_executable')) + '</span></span></button>';
        }).join('');
      }

      return UI.cardHTML(t('trainer_search'), '',
        '<div class="row gap-8 mb-12" style="width:100%"><div class="search-box grow">' + ICON('search', 15) +
        '<input class="text-input" id="trainerSearch" placeholder="' + esc(t('trainer_search_placeholder')) + '" value="' + esc(state.searchQuery) + '" /></div>' +
        '<button type="button" class="btn btn-accent" data-act="trainer-search"' + (R.searchLoading ? ' disabled' : '') + '>' +
        (R.searchLoading ? spinIcon(14) : ICON('search', 14)) + esc(t('trainer_search_button')) + '</button></div>' +
        '<div class="stack-tight" style="max-height:220px;overflow-y:auto">' + resultsHTML + '</div>' +
        '<div class="row" style="justify-content:flex-end;margin-top:12px">' +
        '<button type="button" class="btn btn-accent" data-act="trainer-download"' + (R.selTrainer ? '' : ' disabled') + '>' +
        ICON('download', 15) + esc(t('trainer_download_selected')) + '</button></div>') +
        UI.cardHTML(t('trainer_installed'), '',
          '<div class="stack-tight" style="max-height:220px;overflow-y:auto">' + installedHTML + '</div>' +
          '<div class="row gap-8" style="justify-content:flex-end;margin-top:12px">' +
          '<button type="button" class="btn" data-act="installed-delete"' + (R.selInstalled ? '' : ' disabled') + '>' +
          ICON('trash', 15) + esc(t('trainer_delete')) + '</button>' +
          '<button type="button" class="btn btn-accent" data-act="installed-launch"' +
          (R.selInstalled && R.selInstalled.exe ? '' : ' disabled') + '>' +
          ICON('play', 15) + esc(t('trainer_launch')) + '</button></div>');
    }

    /* ---------- 渲染：资源目录标签页 ---------- */
    function filteredResources() {
      var data = R.resourceData;
      if (!data || !data.resources) return [];
      if (state.category === 'all') {
        return [].concat(
          data.resources.trainers || [],
          data.resources.crack_patches || [],
          data.resources.tools || [],
          data.resources.other_resources || []
        );
      }
      var key = CATEGORY_MAP[state.category];
      return (key ? data.resources[key] : []) || [];
    }

    function resourcePanel() {
      var list = filteredResources();
      R.lastList = list;
      var q = String(state.resourceQuery || '').trim().toLowerCase();
      var shown = 0;
      var cards = list.map(function (item, i) {
        var search = (item.name + ' ' + (item.version || '') + ' ' + (item.tags || []).join(' ')).toLowerCase();
        var hit = !q || search.indexOf(q) >= 0;
        if (hit) shown++;
        return '<div class="card" data-res-item data-search="' + esc(search) + '"' +
          ' style="display:flex;align-items:center;justify-content:space-between;gap:12px;padding:12px 14px' + (hit ? '' : ';display:none') + '">' +
          '<div class="grow" style="min-width:0">' +
          '<div class="strong small ellipsis">' + esc(item.name) +
          (item.version ? ' <span class="muted tiny">[' + esc(item.version) + ']</span>' : '') + '</div>' +
          '<div class="row gap-8 mt-8 wrap">' +
          (item.size ? '<span class="muted tiny">' + esc(item.size) + '</span>' : '') +
          (item.tags || []).map(function (tag) {
            return '<span class="badge accent">' + esc(tag) + '</span>';
          }).join('') +
          '</div></div>' +
          '<button type="button" class="btn btn-accent" data-act="res-download" data-id="' + i + '"' +
          (R.progress ? ' disabled' : '') + ' style="flex:none">' +
          ICON('download', 14) + esc(t('download')) + '</button></div>';
      }).join('');

      var body;
      if (R.resourceLoading) {
        body = '<div class="empty-state">' + spinIcon(22) + '<span class="e-t">' + esc(t('resource_loading')) + '</span></div>';
      } else if (!list.length) {
        body = '<div class="empty-state">' + ICON('package', 36) + '<span class="e-t">' + esc(t('resource_empty')) + '</span></div>';
      } else {
        body = '<div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:10px;align-content:start;overflow-y:auto;max-height:520px">' +
          cards + '</div>' +
          '<div class="empty-state hidden" id="resFilteredEmpty">' + ICON('search', 36) +
          '<span class="e-t">' + esc(t('resource_empty')) + '</span></div>';
        /* 恢复已保存的过滤关键词对应的隐藏态 */
        if (shown === 0) {
          var fe = $('#resFilteredEmpty', root); // 尚未插入 DOM，改用渲染内联标记
        }
      }

      return '<div class="card g-demo mb-16" style="display:flex;flex-direction:column;min-height:320px">' +
        '<div class="row mb-12" style="width:100%"><div class="search-box">' + ICON('search', 15) +
        '<input class="text-input" id="resourceSearch" placeholder="' +
        esc(t('search_placeholder') + categoryLabel(state.category) + '...') + '" value="' + esc(state.resourceQuery) + '" /></div></div>' +
        body + '</div>' +
        (shown === 0 && list.length && !R.resourceLoading ? filterEmptyHTML() : '');
    }

    /* 过滤后全部隐藏时的空态（放在卡片外层，避免被 display:none 波及） */
    function filterEmptyHTML() {
      return '<div class="empty-state mb-16" id="resFilteredEmpty">' + ICON('search', 36) +
        '<span class="e-t">' + esc(t('resource_empty')) + '</span></div>';
    }

    /* 输入过滤：只切换 display，不重绘（保留输入焦点） */
    function applyResourceFilter() {
      var q = String(state.resourceQuery || '').trim().toLowerCase();
      var shown = 0;
      $$('[data-res-item]', root).forEach(function (el) {
        var hit = !q || (el.dataset.search || '').indexOf(q) >= 0;
        el.style.display = hit ? 'flex' : 'none';
        if (hit) shown++;
      });
      var emptyEl = $('#resFilteredEmpty', root);
      if (emptyEl) cls(emptyEl, 'hidden', shown !== 0);
    }

    /* ---------- 页面渲染 ---------- */
    function render() {
      B = FI.backend;
      ensureEvents();
      /* 首次进入加载已安装修改器（对齐 React useEffect） */
      if (R.needInstallLoad) { R.needInstallLoad = false; loadInstalled(); }
      /* 非修改器分类且清单未加载时拉取（对齐 React category effect），延迟到本次渲染完成后 */
      if (state.category !== 'trainer' && !R.resourceData && !R.resourceLoading) {
        setTimeout(function () {
          if (state.category !== 'trainer' && !R.resourceData && !R.resourceLoading) refreshResourceData(false);
        }, 0);
      }

      var cats = CATEGORY_KEYS.map(function (k) {
        return '<button type="button" class="chip' + (state.category === k ? ' on' : '') + '" data-group="res-cat" data-value="' + k + '">' +
          esc(categoryLabel(k)) + '</button>';
      }).join('');

      return '<div class="view-head"><h1>' + esc(t('resource_title')) + '</h1>' +
        '<div class="head-actions">' +
        '<button type="button" class="icon-btn" data-act="res-refresh" title="' + esc(t('resource_refresh')) + '"' + (R.resourceLoading ? ' disabled' : '') + '>' +
        (R.resourceLoading ? spinIcon(16) : ICON('refresh', 16)) + '</button>' +
        '<button type="button" class="icon-btn" data-act="res-folder" title="' + esc(t('resource_open_folder')) + '">' + ICON('folder', 16) + '</button>' +
        '</div></div>' +
        '<div class="chips mb-12">' + cats + '</div>' +
        (state.category === 'trainer' ? trainerPanel() : resourcePanel()) +
        (R.progress ? '<div class="card card-pad mb-16">' +
          UI.progressBlockHTML(progressLabel(), progressPct(), 'resProgress') + '</div>' : '') +
        '<div class="section-title">' + esc(t('resource_download_log')) + '</div>' +
        UI.logHTML(R.logs, RESLOG_ID);
    }

    /* ---------- 输入 / 事件绑定 ---------- */
    root.addEventListener('input', function (e) {
      if (e.target.id === 'trainerSearch') { state.searchQuery = e.target.value; save(); }
      else if (e.target.id === 'resourceSearch') { state.resourceQuery = e.target.value; save(); applyResourceFilter(); }
    });

    /* 回车触发修改器搜索（对齐 React onKeyDown） */
    root.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' && e.target.id === 'trainerSearch') doTrainerSearch();
    });

    root.addEventListener('fi:chip', function (e) {
      if (e.detail.group !== 'res-cat') return;
      state.category = e.detail.value; save();
      if (state.category !== 'trainer' && !R.resourceData && !R.resourceLoading) {
        refreshResourceData(false); /* 内部会刷新 UI（加载中） */
      } else {
        FI.router.refresh();
      }
    });

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        /* 刷新资源清单（LoadResourceJSON(true)） */
        case 'res-refresh': refreshResourceData(true); break;
        /* 打开修改器根目录（OpenTrainerFolder） */
        case 'res-folder': B.call('OpenTrainerFolder').catch(function () { /* ignore */ }); break;
        /* 修改器搜索（SearchTrainers） */
        case 'trainer-search': doTrainerSearch(); break;
        case 'trainer-pick': {
          var tr = R.searchResults[Number(d.id)];
          if (tr) { R.selTrainer = tr; FI.router.refresh(); }
          break;
        }
        /* 下载选中修改器（DownloadTrainer） */
        case 'trainer-download': doDownloadTrainer(); break;
        case 'installed-pick': {
          var it = R.installed[Number(d.id)];
          if (it) { R.selInstalled = it; FI.router.refresh(); }
          break;
        }
        /* 删除已安装修改器（DeleteTrainer） */
        case 'installed-delete': doDeleteTrainer(); break;
        /* 启动修改器（LaunchTrainer） */
        case 'installed-launch': doLaunchTrainer(); break;
        /* 下载资源项（DownloadResource） */
        case 'res-download': {
          var item = R.lastList[Number(d.id)];
          if (item) doDownloadResource(item);
          break;
        }
        /* 清空日志（DOM 清理由 app.js 全局处理，这里同步内存数组） */
        case 'clear-log':
          if (d.log === RESLOG_ID) R.logs.length = 0;
          break;
      }
    });

    FI.router.register('resources', { render: render });
  })();

  /* =========================================================
     捐赠（DonatePage：微信 / 支付宝收款码 + 赞助入口）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-donate');
    var GITHUB_URL = 'https://github.com/zhouchentao666/Fluent-Install';

    var R = { wechatImg: '', alipayImg: '', loading: false, loaded: false };
    var B = null;

    /* 拉取收款码（GetWechatPayImage / GetAlipayImage，对齐 React useEffect） */
    function loadImages() {
      if (R.loaded || R.loading || !FI.backend) return;
      B = FI.backend;
      R.loading = true;
      Promise.all([
        B.call('GetWechatPayImage').catch(function () { return ''; }),
        B.call('GetAlipayImage').catch(function () { return ''; })
      ]).then(function (rs) {
        R.wechatImg = rs[0] || '';
        R.alipayImg = rs[1] || '';
      }).then(function () {
        R.loading = false;
        R.loaded = true;
        /* 定向更新两个二维码容器，避免整页重绘 */
        updateQRBox('wechat');
        updateQRBox('alipay');
      });
    }

    function qrInner(kind) {
      var img = kind === 'wechat' ? R.wechatImg : R.alipayImg;
      if (img) {
        return '<img src="' + esc(img) + '" alt="' + esc(kind) + '" draggable="false"' +
          ' style="width:100%;height:100%;object-fit:contain" />';
      }
      if (R.loading) return '<span class="muted small">' + esc(t('loading')) + '</span>';
      return ICON('image', 40);
    }

    function updateQRBox(kind) {
      var box = $(kind === 'wechat' ? '#donateWechatBox' : '#donateAlipayBox', root);
      if (box) box.innerHTML = qrInner(kind);
    }

    function payCard(kind) {
      var title = kind === 'wechat' ? t('donate_wechat') : t('donate_alipay');
      var scan = kind === 'wechat' ? t('donate_scan_wechat') : t('donate_scan_alipay');
      return '<div class="card pay-card">' +
        '<div class="pay-title">' + ICON('qr', 18) + ' ' + esc(title) + '</div>' +
        '<div class="qr" id="' + (kind === 'wechat' ? 'donateWechatBox' : 'donateAlipayBox') + '"' +
        ' data-act="donate-open-qr" data-value="' + esc(kind) + '" role="button" tabindex="0"' +
        ' style="width:180px;height:180px;margin:14px auto 0;display:flex;align-items:center;justify-content:center;background:#fff">' +
        qrInner(kind) + '</div>' +
        '<div class="muted small mt-12">' + esc(scan) + '</div>' +
        '<div class="tiny muted mt-8">' + esc(t('click_to_view_image')) + '</div></div>';
    }

    function render() {
      B = FI.backend;
      loadImages();
      return '<div class="view-head"><h1>' + esc(t('donate_page_title')) + '</h1>' +
        '<span class="sub">' + esc(t('donate_page_desc')) + '</span></div>' +
        '<div class="pay-grid mb-16">' + payCard('wechat') + payCard('alipay') + '</div>' +
        '<div class="row gap-8 mb-16">' +
        '<button type="button" class="btn btn-accent" data-act="open-sponsor">' + ICON('heart', 15) + esc(t('donate_btn')) + '</button>' +
        '<button type="button" class="btn" data-act="donate-copy-link">' + ICON('copy', 15) + esc(t('copy')) + '</button>' +
        '</div>' +
        '<div class="card card-pad max-720 mb-16">' +
        '<div class="strong small">' + esc(t('sponsor_free_tip')) + '</div>' +
        '<div class="muted small mt-8" style="line-height:1.6">' + esc(t('sponsor_free_desc')) + '</div>' +
        '<div class="row gap-8 mt-8">' +
        '<button type="button" class="btn" data-act="open-external-link" data-value="https://pan.xunlei.com/s/VP9HO_7ifFVhzah3X0sHq2lCA1?pwd=32bj#">' +
        ICON('link', 14) + esc(t('sponsor_xunlei_software')) + '</button>' +
        '<button type="button" class="btn" data-act="open-external-link" data-value="https://pan.xunlei.com/s/VP9HObi8Wlf-_ZTJooAoiDUEA1?pwd=3suk#">' +
        ICON('link', 14) + esc(t('sponsor_xunlei_patch')) + '</button>' +
        '</div></div>' +
        '<div class="card card-pad max-720 mb-16">' +
        '<div class="strong small">' + esc(t('comm_title')) + '</div>' +
        '<div class="row gap-8 mt-8">' +
        '<button type="button" class="btn" data-act="open-external-link" data-value="https://pd.qq.com/s/fg1vd0v17">' +
        ICON('link', 14) + esc(t('comm_qq_channel')) + '</button>' +
        '<button type="button" class="btn" data-act="open-external-link" data-value="https://t.me/+vTrqXKpRJE9kNmVl">' +
        ICON('link', 14) + esc(t('comm_telegram')) + '</button>' +
        '</div>' +
        '<div class="row gap-8 mt-8">' +
        '<button type="button" class="btn" data-act="open-external-link" data-value="https://space.bilibili.com/3537117584034752">' +
        ICON('play', 14) + esc(t('bilibili')) + '</button>' +
        '<button type="button" class="btn" data-act="open-external-link" data-value="' + esc(GITHUB_URL) + '">' +
        ICON('link', 14) + esc(t('github')) + '</button>' +
        '</div></div>' +
        '<div class="card card-pad max-720" style="background:var(--accent-soft);border-color:var(--accent)">' +
        '<div class="small" style="text-align:center;line-height:1.7">' + esc(t('support_power')) + '</div></div>';
    }

    root.addEventListener('fi:action', function (e) {
      /* open-sponsor 由 windows.js 全局处理（FI.windows.sponsor 内部走
         GetDonateImageBase64），此处只处理复制链接 */
      if (e.detail.act === 'donate-copy-link') {
        copyViaBackend(GITHUB_URL);
      } else if (e.detail.act === 'donate-open-qr') {
        var kind = e.detail.value === 'alipay' ? 'alipay' : 'wechat';
        var src = kind === 'alipay' ? R.alipayImg : R.wechatImg;
        if (!src) { UI.toast(t('loading'), 'warn'); return; }
        UI.dialog({
          title: kind === 'alipay' ? t('donate_alipay') : t('donate_wechat'), width: 420,
          body: '<img src="' + esc(src) + '" alt="qr" style="display:block;width:100%;max-height:70vh;object-fit:contain;background:#fff" draggable="false" />',
          buttons: [{ text: t('cancel'), onClick: function () { UI.closeDialog(); } }]
        });
      }
    });

    FI.router.register('donate', { render: render });
  })();
})(window.FI = window.FI || {});