/* ============================================================
   pages.settings.js —— 设置页
   对应原 React SettingsPage.tsx 的全部逻辑，逐节移植：
   常规 / 系统 / 个性化 / 内核 / 关于，含 OST 内核管理、
   清单源管理、Steam 路径、净化 Steam、OnlineFix 代理、
   侧栏排序显隐、重置全部配置。
   - 配置读写走 FI.store（UI 键 ↔ 后端键自动映射，SetConfig 全量保存）
   - 纯展示开关（theme/accent/effect/font 等）由 data-config 自动同步
   - 需要调用后端绑定的开关（autoStart/tray/closeToTray/listener）
     不带 config，由 fi:toggle 手工处理，失败时回滚并 toast
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var t = FI.t;
  var root = document.getElementById('view-settings');
  var B = null; // FI.backend，render 时兜底赋值

  /* ---------------- 页面级易失状态（进入页面时重置，配置本体在 FI.store） ---------------- */
  var state = {
    version: '',            // GetAppVersion
    autoStart: false,       // 以 GetAutoStartStatus 为准
    ostStatus: null,        // OSTKernelStatus
    ostRemote: null,        // OSTRemoteInfo
    ostMode: 'dwmapi',      // 当前注入模式
    ostMessage: '',         // OST 区块消息
    ostLoading: false,      // 安装/卸载/切换模式 busy
    ostUpdateLoading: false,// 检查更新/更新内核 busy
    ostKernelRepo: '',      // 自定义内核仓库输入框
    foreignRes: null,       // ForeignKernelResult
    foreignLoading: false,
    pathInfo: null,         // SteamPathInfo
    customSteamPath: '',    // Steam 路径输入框
    ostLuaPath: '',         // OST Lua 目录输入框
    pathLoading: false,
    pathMessage: '',
    proxy: null,            // GetOnlineProxy 结果（null = 未加载）
    previewUrl: '',         // 自定义背景预览 dataURL
    previewKey: '',         // 防重复加载标记
    dynamicPreviewUrl: '',  // 动态壁纸预览 URL
    dynamicKey: '',
    listenerMessage: '',    // 清单源监听错误消息
    systemTrayLoading: false,
    purgePreview: null,     // { will_keep, will_remove, steam_path }
    purgeLoading: false,
    purgeMessage: '',
    newSource: ''           // 自定义清单源输入框
  };

  /* 内置清单源（对齐 React BUILTIN_SOURCES） */
  var BUILTIN_SOURCES = [
    { value: 'github:Auiowu/ManifestAutoUpdate', label: 'GitHub: Auiowu/ManifestAutoUpdate' },
    { value: 'github:zhouchentao666/ManifestHubFork', label: 'GitHub: zhouchentao666/ManifestHubFork' },
    { value: 'github:satisl/MAU', label: 'GitHub: satisl/MAU' },
    { value: 'github:SteamAutoCracks/ManifestHub', label: 'GitHub: SteamAutoCracks/ManifestHub' }
  ];

  /* OST 内核自定义仓库预设（'' = 默认，空字符串对应后端回退 pvzcxw/OpenSteamTool-plus）。
     ZSteamTool（hazjy/ZSteamTool）为修复 OST 内核失效的两 DLL 方案（无注入入口）。
     huanyuejue/OpenSteamTool 为 Fluent-Steam-Lua（SteamLuaManager）个人维护的内核分支。
     label 为函数：渲染时求值，保证随界面语言切换即时刷新。 */
  var OST_REPO_PRESETS = [
    { value: '', label: function () { return 'pvzcxw/OpenSteamTool-plus (' + t('ost_kernel_repo_default_tag') + ')'; } },
    { value: 'hazjy/ZSteamTool', label: function () { return 'hazjy/ZSteamTool (' + t('ost_kernel_ztool_tag') + ')'; } },
    { value: 'huanyuejue/OpenSteamTool', label: function () { return 'huanyuejue/OpenSteamTool (' + t('ost_kernel_fsl_tag') + ')'; } },
    { value: 'madoiscool/BetterSteamTools', label: function () { return 'madoiscool/BetterSteamTools'; } },
    { value: 'aitronz/OpenSteamTool-exp', label: function () { return 'aitronz/OpenSteamTool-exp'; } },
    { value: 'isxlan0/OpenSteamTool', label: function () { return 'isxlan0/OpenSteamTool'; } },
    { value: 'AllRange1337/OpenSteamTool', label: function () { return 'AllRange1337/OpenSteamTool'; } },
    { value: 'OpenSteam001/OpenSteamTool', label: function () { return 'OpenSteam001/OpenSteamTool'; } }
  ];

  /* ZSteamTool 内核仓库（两 DLL 方案，无 dwmapi/version 注入入口） */
  var ZTOOL_REPO = 'hazjy/ZSteamTool';

  /* 快捷链接（对齐 React quick_links 区块） */
  var QUICK_LINKS = [
    { name: 'bilibili', url: 'https://space.bilibili.com/3537117584034752', bg: '#FB7299', icon: 'play' },
    { name: 'github', url: 'https://github.com/zhouchentao666/Fluent-Install', bg: '#24292e', icon: 'code' },
    { name: 'telegram', url: 'https://t.me/+vTrqXKpRJE9kNmVl', bg: '#0088cc', icon: 'link' },
    { name: 'qq_channel', url: 'https://pd.qq.com/s/fg1vd0v17', bg: '#12B7F5', icon: 'qr' },
    { name: 'docs', url: 'https://zhouchentao666.github.io/Fluent-Install/', bg: '', icon: 'file' }
  ];

  /* ---------------- 小工具 ---------------- */
  function errMsg(err) { return String(err && (err.message || err.msg) || err); }
  /** i18n 占位符替换：fmt('key', v0, v1...) 替换 {0} {1} */
  function fmt(key) {
    var s = t(key);
    for (var i = 1; i < arguments.length; i++) s = s.split('{' + (i - 1) + '}').join(String(arguments[i]));
    return s;
  }
  /** 单选项设置分组：整个分组只有一行 —— 图标 + 标题 + 控件同处 exp-head。
      不再生成 exp-head（标题/副标题两行）+ exp-body（set-row 又一行）两块，
      说明文字收进 title 悬停提示，信息不丢失。 */
  function expSingle(id, title, subtitle, icon, actions) {
    return '<div class="expander single-row" data-expander="' + esc(id) + '"' +
      (subtitle ? ' title="' + esc(subtitle) + '"' : '') + '>' +
      '<div class="exp-head">' +
      '<span class="exp-icon">' + (icon ? ICON(icon, 18) : '') + '</span>' +
      '<span class="exp-text"><span class="exp-title">' + esc(title) + '</span></span>' +
      '<div class="exp-actions">' + actions + '</div>' +
      '</div></div>';
  }
  /** 行内开关（不含 label/desc 文本，供单行分组的 exp-actions 使用） */
  function toggleBtnHTML(on, opts) {
    opts = opts || {};
    return '<button type="button" class="toggle' + (on ? ' on' : '') + '" data-toggle' +
      (opts.config ? ' data-config="' + esc(opts.config) + '"' : '') +
      (opts.id ? ' id="' + esc(opts.id) + '"' : '') +
      (opts.label ? ' aria-label="' + esc(opts.label) + '"' : '') + '>' +
      '<span class="t-track"></span><span class="t-knob"><span class="t-thumb"></span></span></button>';
  }
  /** 单行开关分组：标题一行 + 开关同处行尾，替代
      「exp-head 标题/副标题两行 + exp-body toggle-row 重复同一对文本」的旧两块结构 */
  function expToggleRow(id, title, subtitle, icon, on, opts) {
    opts = opts || {};
    var btn = toggleBtnHTML(on, { config: opts.config, id: opts.toggleId, label: title });
    var dim = opts.dimmed ? ' style="opacity:.45;pointer-events:none"' : '';
    return '<div class="expander single-row" data-expander="' + esc(id) + '"' +
      (subtitle ? ' title="' + esc(subtitle) + '"' : '') + '>' +
      '<div class="exp-head">' +
      '<span class="exp-icon">' + (icon ? ICON(icon, 18) : '') + '</span>' +
      '<span class="exp-text"><span class="exp-title">' + esc(title) + '</span></span>' +
      '<div class="exp-actions"' + dim + '>' + btn + '</div>' +
      '</div></div>';
  }
  /** 设置分组：所有选项直接展开显示，不再支持折叠 */
  function exp(id, title, subtitle, icon, body) {
    return UI.expandarHTML(id, title, subtitle, icon, body, true, false);
  }
  function swatch(value, label, color, active) {
    return '<button class="swatch' + (active ? ' on' : '') + '" style="background:' + color + '"' +
      ' data-act="set-accent" data-value="' + esc(value) + '" title="' + esc(label) + '" aria-label="' + esc(label) + '">' +
      (active ? ICON('check', 14) : '') + '</button>';
  }
  function previewBox(src, height) {
    return '<div style="width:100%;height:' + height + 'px;border-radius:8px;overflow:hidden;' +
      'border:1px solid var(--border);background:var(--input-bg)">' +
      '<img src="' + esc(src) + '" alt="" style="width:100%;height:100%;object-fit:cover" draggable="false" /></div>';
  }
  function badgeOK(x) { return '<span class="badge ok">' + esc(x) + '</span>'; }
  function badgeErr(x) { return '<span class="badge err" title="' + esc(x) + '">' + esc(x) + '</span>'; }

  /* ---------------- 异步数据加载 ---------------- */
  function refreshOstStatus() {
    return B.call('GetOSTKernelStatus').then(function (status) {
      state.ostStatus = status || null;
      if (status && status.injection_mode) {
        state.ostMode = status.injection_mode;
      } else if (status) {
        /* 状态里没有注入模式时兜底查询，并链入本次 Promise，保证调用方在此之后渲染 */
        return B.call('GetOSTInjectionMode').then(function (m) {
          if (m) state.ostMode = String(m);
        }).catch(function () { /* ignore */ });
      }
    }).catch(function () { state.ostStatus = null; });
  }

  function loadPathInfo() {
    return B.call('GetSteamPathInfo').then(function (info) {
      state.pathInfo = info || null;
      if (info) {
        state.customSteamPath = info.custom_path || '';
        state.ostLuaPath = info.ost_lua_path || '';
      }
    }).catch(function () { /* ignore */ });
  }

  /** 自定义背景 / 动态壁纸预览：只要有配置就一直加载（分组始终显示） */
  function loadPreviews() {
    var cfg = FI.store.get();
    if (!cfg.customBgPath) {
      state.previewUrl = ''; state.previewKey = '';
    } else if (state.previewKey !== 'custom') {
      state.previewKey = 'custom';
      B.call('GetCustomBackgroundBase64').then(function (url) {
        state.previewUrl = url || '';
        if (FI.router.current() === 'settings') FI.router.refresh();
      }).catch(function () { state.previewUrl = ''; });
    }
    if (!cfg.dynamicBgPath) {
      if (state.dynamicPreviewUrl || state.dynamicKey) { state.dynamicPreviewUrl = ''; state.dynamicKey = ''; }
    } else {
      var key = 'dynamic:' + (cfg.dynamicBgPath || '');
      if (state.dynamicKey !== key) {
        state.dynamicKey = key;
        B.call('GetDynamicBackgroundURL').then(function (url) {
          state.dynamicPreviewUrl = url || '';
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function () { state.dynamicPreviewUrl = ''; });
      }
    }
  }

  /** 进入页面（等价 React useEffect []）时的初始化加载 */
  function initialLoad() {
    B.call('GetAppVersion').then(function (v) {
      state.version = String(v || '');
      var el = document.getElementById('aboutVersionText');
      if (el) el.textContent = 'FluentInstall v' + (state.version || '...');
    }).catch(function () { /* ignore */ });

    B.call('GetAutoStartStatus').then(function (enabled) {
      state.autoStart = Boolean(enabled);
      var el = document.getElementById('toggleAutoStart');
      if (el) cls(el, 'on', state.autoStart);
    }).catch(function () { /* ignore */ });

    B.call('GetOnlineProxy').then(function (v) {
      state.proxy = v == null ? '' : String(v);
      var el = document.getElementById('onlineProxyInput');
      if (el && document.activeElement !== el) el.value = state.proxy;
    }).catch(function () { /* ignore */ });

    refreshOstStatus().then(function () {
      renderOstSection();
    });
    loadPathInfo().then(function () {
      renderSteamPathSection();
    });
  }

  /* ---------------- 就地区块重绘：替换指定 data-expander，避免整页刷新重放入场动画/丢失滚动 ---------------- */
  function rerenderExp(id, title, subtitle, icon, body) {
    if (FI.router.current() !== 'settings' || !root) return;
    var host = root.querySelector('[data-expander="' + id + '"]');
    if (!host || !host.parentNode) return;
    var content = document.getElementById('content');
    var saved = content ? content.scrollTop : 0;
    var wrap = document.createElement('div');
    wrap.innerHTML = exp(id, title, subtitle, icon, body);
    var fresh = wrap.firstElementChild;
    if (!fresh) return;
    fresh.style.animation = 'none'; /* 就地替换不重播 stagger 入场动画 */
    host.parentNode.replaceChild(fresh, host);
    /* 局部节点替换同样可能改变内容高度，守护滚动位置，杜绝回到顶部 */
    if (content && content.scrollTop !== saved) content.scrollTop = saved;
  }

  /** Steam 路径分组内容（含 OST Lua 路径） */
  function steamPathBodyHTML() {
    var pi = state.pathInfo || {};
    return '<div class="stack-tight">' +
      UI.groupRowHTML('folder', t('steam_path'), t('steam_path_hint'),
        '<div class="input-with-btn">' +
        '<input class="text-input" id="steamPathInput" value="' + esc(state.customSteamPath || pi.steam_path || '') + '" placeholder="' + esc(t('steam_path_default')) + '" />' +
        '<button class="btn" data-act="steam-path-select">' + ICON('folder', 14) + esc(t('steam_path_select')) + '</button>' +
        '<button class="btn" data-act="steam-path-apply">' + ICON('check', 14) + esc(t('apply_changes')) + '</button>' +
        (state.customSteamPath ? '<button class="btn" data-act="steam-path-reset">' + ICON('restart', 14) + esc(t('steam_path_reset')) + '</button>' : '') +
        '</div>') +
      (pi.has_ost_kernel ?
        UI.groupRowHTML('code', t('ost_lua_path'),
          t('ost_lua_path_hint') + (pi.ost_toml_exists ? '' : ' · ' + t('ost_toml_not_found')),
          '<div class="input-with-btn">' +
          '<input class="text-input" id="ostLuaPathInput" value="' + esc(state.ostLuaPath) + '" placeholder="' + esc(t('ost_lua_path_default')) + '" />' +
          '<button class="btn" data-act="lua-path-select">' + ICON('folder', 14) + esc(t('steam_path_select')) + '</button>' +
          '<button class="btn" data-act="lua-path-apply"' + (state.pathLoading ? ' disabled' : '') + '>' + ICON('check', 14) + esc(t('apply_changes')) + '</button>' +
          '</div>')
        : '') +
      '<div class="tiny ' + (state.pathMessage && state.pathMessage.indexOf(t('apply_success')) === 0 ? '' : 'err-text') + '" id="pathMsg">' + esc(state.pathMessage || '') + '</div>' +
      '</div>';
  }

  function renderSteamPathSection() {
    rerenderExp('sys-steam-path', t('steam_path_settings'), t('steam_path_settings_hint'), 'folder', steamPathBodyHTML());
  }

  /** OST 内核分组内容 */
  function ostBodyHTML() {
    var st = state.ostStatus;
    var remote = state.ostRemote;
    var hasPath = !!(st && st.steam_path);
    var foundList = (state.foreignRes && state.foreignRes.found) || [];

    var versionRow =
      '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_version')) + '</span>' +
      '<span class="mr-v mono">' + esc((st && st.version) || '-') +
      (remote && remote.remote_version && remote.remote_version !== (st && st.version)
        ? ' <span style="color:var(--accent);font-size:0.6875rem">(' + esc(t('ost_kernel_remote_version')) + ' ' + esc(remote.remote_version) + ')</span>'
        : '') +
      '</span></div>';

    /* ZSteamTool 内核无注入入口 DLL（仅由 xinput1_4.dll 加载），隐藏切换按钮并给出说明 */
    var isZtool = (state.ostKernelRepo || '') === ZTOOL_REPO ||
      (st && st.injection_mode === 'none');
    /* 入口形态：modern（1.5.1+）为 bin\dwmapi / 根 winmm；classic 为根 dwmapi / version */
    var isModern = st && st.entry_kind === 'modern';
    function modeBtn(m, label) {
      var sel = state.ostMode === m;
      return '<button class="btn small' + (sel ? ' btn-accent' : '') + '" data-act="ost-mode" data-value="' + m + '"' +
        (state.ostLoading || !(st && st.installed) || sel ? ' disabled' : '') + '>' + esc(label) + '</button>';
    }
    var modeBtns = isModern
      ? modeBtn('dwmapi', 'dwmapi.dll (bin)') + modeBtn('winmm', 'winmm.dll')
      : modeBtn('dwmapi', 'dwmapi.dll') + modeBtn('version', 'version.dll');
    var modeRow = isZtool
      ? '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_mode')) + '</span>' +
        '<span class="mr-v muted">' + esc(t('ost_kernel_ztool_hint')) + '</span></div>'
      : '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_mode')) + '</span>' +
        '<span class="mr-v"><span class="row gap-8 wrap">' + modeBtns + '</span></span></div>';

    var updateHint = remote
      ? (remote.error ? remote.error : (remote.has_update ? t('ost_kernel_update_available') : t('ost_kernel_up_to_date')))
      : t('ost_kernel_update_none');
    var updateRow =
      '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_update')) + '</span>' +
      '<span class="mr-v"><span class="row gap-8 wrap">' +
      '<button class="btn small" data-act="ost-check-update"' + (state.ostUpdateLoading || !hasPath ? ' disabled' : '') + '>' +
      (state.ostUpdateLoading ? ICON('refresh', 13) : ICON('refresh', 13)) + esc(t('ost_kernel_check_update')) + '</button>' +
      '<button class="btn small btn-accent" data-act="ost-update"' + (state.ostUpdateLoading || !hasPath || !remote || !remote.download_url ? ' disabled' : '') + '>' +
      ICON('download', 13) + esc(t('ost_kernel_update_btn')) + '</button>' +
      '</span></span></div>' +
      '<div class="tiny muted">' + esc(updateHint) + '</div>';

    var curRepo = (state.ostKernelRepo || '').trim() === '' ? '' : state.ostKernelRepo;
    var presetBtns = OST_REPO_PRESETS.map(function (p) {
      var sel = curRepo === p.value || (p.value === '' && curRepo === 'pvzcxw/OpenSteamTool-plus');
      return '<button class="badge' + (sel ? ' accent' : '') + '" style="cursor:pointer;border:0;line-height:inherit"' +
        ' data-act="ost-repo-preset" data-value="' + esc(p.value) + '"' + (state.ostUpdateLoading ? ' disabled' : '') + '>' +
        esc(p.label()) + '</button>';
    }).join('');
    var repoRow =
      '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_repo')) + '</span>' +
      '<span class="mr-v"><span class="row gap-8 wrap">' + presetBtns + '</span></span></div>' +
      '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_repo_custom')) + '</span>' +
      '<span class="mr-v"><span class="row gap-8 wrap">' +
      '<input class="text-input" id="ostKernelRepoInput" style="flex:1;min-width:160px" value="' + esc(state.ostKernelRepo) +
      '" placeholder="' + esc(t('ost_kernel_repo_default')) + '" />' +
      '<button class="btn small" data-act="ost-repo-save"' + (state.ostUpdateLoading ? ' disabled' : '') + '>' +
      ICON('save', 13) + esc(t('save')) + '</button>' +
      '</span></span></div>' +
      '<div class="tiny muted">' + esc(t('ost_kernel_repo_hint')) + '</div>';

    var purifyRow =
      '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_purify')) + '</span>' +
      '<span class="mr-v"><span class="row gap-8 wrap">' +
      '<button class="btn small" data-act="ost-scan"' + (state.foreignLoading || !hasPath ? ' disabled' : '') + '>' +
      (state.foreignLoading ? ICON('refresh', 13) : ICON('search', 13)) + esc(t('ost_kernel_scan')) + '</button>' +
      '<button class="btn small btn-danger" data-act="ost-purify"' + (state.foreignLoading || !foundList.length ? ' disabled' : '') + '>' +
      ICON('shield', 13) + esc(t('ost_kernel_purify_btn')) + '</button>' +
      '</span></span></div>';

    return '<div class="stack-tight">' +
      '<div class="row gap-8 wrap">' +
      '<button class="btn btn-accent" data-act="ost-install"' + (state.ostLoading || !hasPath ? ' disabled' : '') + '>' +
      (state.ostLoading ? ICON('refresh', 15) : ICON('download', 15)) + esc(t('ost_kernel_install')) + '</button>' +
      '<button class="btn" data-act="ost-uninstall"' + (state.ostLoading || !hasPath ? ' disabled' : '') + '>' +
      ICON('trash', 15) + esc(t('ost_kernel_uninstall')) + '</button>' +
      '</div>' +
      UI.metaRowHTML(t('ost_kernel_steam_path'), (st && st.steam_path) || '-', false) +
      UI.metaRowHTML(t('ost_kernel_status'),
        st ? (st.installed ? t('ost_kernel_installed') : t('ost_kernel_not_installed')) : t('loading'), false) +
      versionRow + modeRow + updateRow + repoRow + purifyRow +
      (foundList.length
        ? '<div><div class="tiny" style="color:var(--danger)">' + esc(fmt('ost_kernel_purify_found', foundList.length)) + '</div>' +
          '<div class="row gap-8 wrap mt-8">' + foundList.map(function (f) {
            return '<span class="badge err" title="' + esc(f.owner || '') + '">' + esc(f.relative_path) + '</span>';
          }).join('') + '</div></div>'
        : '') +
      (st && st.steam_running
        ? '<div class="meta-row"><span class="mr-k">' + esc(t('ost_kernel_steam_running')) + '</span>' +
          '<span class="mr-v" style="color:var(--warning)">' + esc(t('ost_kernel_steam_running')) + '</span></div>'
        : '') +
      (state.ostMessage ? '<div class="tiny" style="color:var(--accent)">' + esc(state.ostMessage) + '</div>' : '') +
      '<div><button class="btn btn-text small" data-act="ost-restart-steam"' + (!hasPath ? ' disabled' : '') + '>' +
      ICON('restart', 14) + esc(t('restart_steam')) + '</button></div>' +
      '</div>';
  }

  function renderOstSection() {
    rerenderExp('kernel-ost', t('ost_kernel_title'), t('ost_kernel_subtitle'), 'cpu', ostBodyHTML());
  }

  /* ---------------- 配置变化签名：仅结构相关的键变化时才重绘 ---------------- */
  var renderedSig = '';
  function configSig(cfg) {
    return [
      cfg.effect, cfg.tray, cfg.muted, cfg.forceUnlocker,
      cfg.customBgPath, cfg.dynamicBgPath,
      cfg.manifestSource, (cfg.manifestSources || []).join('|'),
      (cfg.sidebar || []).map(function (x) { return x.id + ':' + x.visible + ':' + x.order; }).join('|')
    ].join('~');
  }

  /* ================= 渲染 ================= */
  function render() {
    B = B || FI.backend;
    var cfg = FI.store.get();
    var freshMount = root.childElementCount === 0; // 路由切走时会清空视图，等价 React 重新挂载
    if (freshMount) {
      state.version = ''; state.autoStart = false;
      state.ostStatus = null; state.ostRemote = null; state.ostMode = 'dwmapi';
      state.ostMessage = ''; state.ostLoading = false; state.ostUpdateLoading = false;
      state.ostKernelRepo = FI.store.get().ostKernelRepo || '';
      state.foreignRes = null; state.foreignLoading = false;
      state.pathInfo = null; state.customSteamPath = ''; state.ostLuaPath = '';
      state.pathLoading = false; state.pathMessage = '';
      state.proxy = null;
      state.previewUrl = ''; state.previewKey = '';
      state.dynamicPreviewUrl = ''; state.dynamicKey = '';
      state.listenerMessage = ''; state.systemTrayLoading = false;
      state.purgePreview = null; state.purgeLoading = false; state.purgeMessage = '';
      state.newSource = '';
    }

    /* ---- 选项集（对齐 React 各 OPTIONS 常量） ---- */
    var langOpts = Object.keys(FI.i18n.labels).map(function (k) {
      return { value: k, label: FI.i18n.labels[k] };
    });
    var startupOpts = [
      { value: 'home', label: t('home'), icon: 'home' },
      { value: 'search', label: t('search'), icon: 'search' }
    ];
    var themeOpts = [
      { value: 'light', label: t('theme_light'), icon: 'sun' },
      { value: 'dark', label: t('theme_dark'), icon: 'moon' },
      { value: 'auto', label: t('theme_auto'), icon: 'monitor' }
    ];
    var effectOpts = [
      { value: 'none', label: t('effect_none') },
      { value: 'acrylic', label: t('effect_acrylic') },
      { value: 'mica', label: t('effect_mica') },
      { value: 'custom', label: t('effect_custom_bg') },
      { value: 'dynamic', label: t('effect_dynamic_bg') }
    ];
    var fontOpts = [
      { value: 'small', label: t('font_small') },
      { value: 'medium', label: t('font_medium') },
      { value: 'large', label: t('font_large') }
    ];
    var unlockerOpts = [
      { value: 'auto', label: t('auto_detect') },
      { value: 'opensteamtools', label: t('force_opensteamtools') },
      { value: 'steamtools', label: t('force_steamtools') },
      { value: 'greenluma', label: t('force_greenluma') }
    ];
    /* 当前内核是否为 SteamTools / OpenSteamTools（非 GreenLuma），决定 stFixed/监听器可用性 */
    var kernelSupportsVersion = cfg.forceUnlocker !== 'greenluma';
    var mode = FI.store.resolvedMode();
    function accentColor(k) {
      var pal = FI.store.accents[k];
      return (pal && pal[mode] && pal[mode][0]) || '#0067c0';
    }

    /* ================= 常规 ================= */
    var general =
      expSingle('general-lang', t('language'), t('language_hint'), 'language',
        UI.segmentedHTML('setLanguage', langOpts, cfg.language, 'language')) +
      expSingle('general-startup', t('startup_page'), t('startup_page_hint'), 'home',
        UI.segmentedHTML('setStartup', startupOpts, cfg.startup, 'startup'));

    /* ================= 系统 ================= */
    var steamPathBody = steamPathBodyHTML();

    var system =
      expToggleRow('sys-autostart', t('auto_start'), t('auto_start_hint'), 'sparkles',
        state.autoStart, { toggleId: 'toggleAutoStart' }) +
      expToggleRow('sys-tray', t('tray_enabled'), t('tray_enabled_hint'), 'monitor',
        !!cfg.tray, { toggleId: 'toggleTray' }) +
      expToggleRow('sys-close-tray', t('close_to_tray'), t('close_to_tray_hint'), 'monitor',
        !!cfg.closeToTray, { toggleId: 'toggleCloseTray', dimmed: !cfg.tray }) +
      exp('sys-steam-path', t('steam_path_settings'), t('steam_path_settings_hint'), 'folder', steamPathBody) +
      expSingle('sys-purge', t('steam_purge'), t('steam_purge_hint'), 'sparkles',
        '<button class="btn" data-act="steam-purge">' + ICON('sparkles', 14) + esc(t('steam_purge_btn')) + '</button>') +
      expSingle('sys-proxy', t('onlinefix_proxy'), t('onlinefix_proxy_hint'), 'link',
        '<div class="input-with-btn" style="width:min(300px,46vw)">' +
        '<input class="text-input" id="onlineProxyInput" value="' + esc(state.proxy != null ? state.proxy : (cfg.onlineProxy || '')) + '" placeholder="' + esc(t('onlinefix_proxy_placeholder')) + '" />' +
        '<button class="btn" data-act="proxy-save">' + ICON('save', 14) + esc(t('onlinefix_save_proxy')) + '</button>' +
        '</div>');

    /* ================= 个性化 ================= */
    var swatches = Object.keys(FI.store.accents).map(function (k) {
      return swatch(k, FI.store.accentLabels[k] || k, accentColor(k), cfg.accent === k);
    }).join('');

    var customBgBody =
      exp('pers-custom-bg', t('custom_bg_settings'), '', 'image',
        '<div class="stack-tight">' +
        '<div class="row gap-8"><button class="btn" data-act="choose-image">' + ICON('image', 15) +
        esc(cfg.customBgPath ? t('change_image') : t('choose_image')) + '</button>' +
        (cfg.customBgPath ? '<button class="btn btn-danger" data-act="remove-image">' + ICON('trash', 15) + esc(t('remove_video')) + '</button>' : '') + '</div>' +
        ((state.previewUrl || cfg.customBgPath) && state.previewUrl ? previewBox(state.previewUrl, 96) : '') +
        UI.sliderHTML({ config: 'bgOpacity', value: cfg.bgOpacity, label: t('custom_bg_opacity'), suffix: '%' }) +
        UI.sliderHTML({ config: 'bgBlur', value: cfg.bgBlur, label: t('custom_bg_blur'), suffix: 'px' }) +
        '</div>');

    var dynamicBgBody =
      exp('pers-dynamic-bg', t('dynamic_bg_settings'), t('dynamic_bg_settings_hint'), 'image',
        '<div class="stack-tight">' +
        '<div class="row gap-8">' +
        (cfg.dynamicBgPath ? '<button class="btn btn-danger" data-act="remove-video">' + ICON('trash', 15) + esc(t('remove_video')) + '</button>' : '') +
        '<button class="btn" data-act="choose-video">' + ICON('image', 15) +
        esc(cfg.dynamicBgPath ? t('change_video') : t('choose_video')) + '</button></div>' +
        (state.dynamicPreviewUrl
          ? '<div style="width:100%;height:128px;border-radius:8px;overflow:hidden;border:1px solid var(--border);background:var(--input-bg)">' +
            '<video src="' + esc(state.dynamicPreviewUrl) + '" autoplay loop muted playsinline style="width:100%;height:100%;object-fit:cover"></video></div>'
          : '') +
        UI.sliderHTML({ config: 'bgOpacity', value: cfg.bgOpacity, label: t('dynamic_bg_opacity'), suffix: '%' }) +
        UI.sliderHTML({ config: 'bgBlur', value: cfg.bgBlur, label: t('dynamic_bg_blur'), suffix: 'px' }) +
        UI.toggleHTML({ config: 'muted', label: t('dynamic_bg_mute'), desc: t('dynamic_bg_mute') }) +
        '<div' + (cfg.muted ? ' style="opacity:.45;pointer-events:none"' : '') + '>' +
        UI.sliderHTML({ config: 'volume', value: cfg.volume, label: t('dynamic_bg_volume'), suffix: '%' }) + '</div>' +
        '</div>');

    /* 侧栏排序 + 显隐（React 用 framer-motion Reorder，这里用上移/下移按钮实现同等能力） */
    var featureMap = {};
    FI.router.featureItems().forEach(function (x) { featureMap[x.id] = x; });
    var sideItems = (cfg.sidebar || []).filter(function (it) { return featureMap[it.id]; })
      .slice().sort(function (a, b) { return a.order - b.order; });
    var sidebarRows = sideItems.map(function (it, i) {
      var meta = featureMap[it.id];
      var name = meta ? t(meta.key) : it.id;
      return '<div class="sidebar-setting-row">' +
        '<span class="ss-order mono">' + (i + 1) + '</span>' +
        ICON(meta ? meta.icon : 'puzzle', 16) +
        '<span class="ss-name ellipsis">' + esc(name) + '</span>' +
        '<button class="icon-btn" data-act="sidebar-up" data-id="' + esc(it.id) + '" title="上移"' + (i === 0 ? ' disabled' : '') + '>' + ICON('chevronUp', 14) + '</button>' +
        '<button class="icon-btn" data-act="sidebar-down" data-id="' + esc(it.id) + '" title="下移"' + (i === sideItems.length - 1 ? ' disabled' : '') + '>' + ICON('chevron', 14) + '</button>' +
        '<span class="tiny muted" style="width:34px;text-align:center">' + esc(it.visible ? t('sidebar_show') : t('sidebar_hide')) + '</span>' +
        /* 手写 toggle（结构与 UI.toggleHTML 一致），带 data-sid 供 fi:toggle 处理 */
        '<button type="button" class="toggle' + (it.visible ? ' on' : '') + '" data-toggle data-sid="' + esc(it.id) + '" aria-label="' + esc(name) + '">' +
        '<span class="t-track"></span><span class="t-knob"><span class="t-thumb"></span></span></button>' +
        '</div>';
    }).join('');

    var personalization =
      expSingle('pers-theme', t('theme_mode'), t('theme_mode_hint'), 'palette',
        UI.segmentedHTML('setTheme', themeOpts, cfg.theme, 'theme')) +
      expSingle('pers-color', t('theme_color'), t('theme_color_hint'), 'palette',
        '<div class="accent-swatches">' + swatches + '</div>') +
      expSingle('pers-effect', t('window_effect'), t('window_effect_hint'), 'image',
        UI.segmentedHTML('setEffect', effectOpts, cfg.effect, 'effect')) +
      customBgBody + dynamicBgBody +
      expSingle('pers-font', t('font_size'), t('font_size_hint'), 'text',
        UI.segmentedHTML('setFont', fontOpts, cfg.font, 'font')) +
      exp('pers-sidebar', t('sidebar_settings'), t('sidebar_settings_hint') + ' · ' + t('sidebar_drag'), 'layout', sidebarRows);

    /* ================= 内核 ================= */
    var ostBody = ostBodyHTML();

    /* 清单源管理：自动 + 内置 + 自定义（可增删） */
    function sourceRow(value, label, custom) {
      var sel = (cfg.manifestSource || '') === value;
      if (custom) {
        return '<div class="source-row' + (sel ? ' on' : '') + '">' +
          '<button class="btn btn-text small grow ellipsis" style="text-align:left" data-act="source-select" data-value="' + esc(value) + '" title="' + esc(value) + '">' + esc(label) + '</button>' +
          (sel ? '<span class="badge accent">' + esc(t('selected')) + '</span>' : '') +
          '<button class="icon-btn" data-act="source-remove" data-value="' + esc(value) + '" title="' + esc(t('delete')) + '">' + ICON('trash', 14) + '</button>' +
          '</div>';
      }
      return '<button class="source-row' + (sel ? ' on' : '') + '" data-act="source-select" data-value="' + esc(value) + '" title="' + esc(value) + '">' +
        ICON('database', 14) + '<span class="grow ellipsis" style="text-align:left">' + esc(label) + '</span>' +
        (sel ? '<span class="badge accent">' + esc(t('selected')) + '</span>' : '') +
        '</button>';
    }
    var sourcesBody =
      '<div class="stack-tight">' +
      sourceRow('', t('manifest_source_auto'), false) +
      BUILTIN_SOURCES.map(function (s) { return sourceRow(s.value, s.label, false); }).join('') +
      (cfg.manifestSources || []).map(function (s) { return sourceRow(s, s, true); }).join('') +
      '<div class="row gap-8 mt-8">' +
      '<input class="text-input grow" id="customSourceInput" placeholder="' + esc(t('custom_manifest_source')) + '" value="' + esc(state.newSource) + '" />' +
      '<button class="btn" data-act="source-add">' + ICON('plus', 14) + esc(t('add')) + '</button>' +
      '</div></div>';

    var kernel =
      expSingle('kernel-mode', t('unlocker_mode'), t('force_unlocker_hint'), 'cpu',
        UI.segmentedHTML('setUnlocker', unlockerOpts, cfg.forceUnlocker, 'forceUnlocker')) +
      exp('kernel-ost', t('ost_kernel_title'), t('ost_kernel_subtitle'), 'cpu', ostBody) +
      (kernelSupportsVersion
        ? expToggleRow('kernel-st-fixed', t('st_fixed'), t('st_fixed_hint'), 'refresh', !!cfg.stFixed, { config: 'stFixed' }) +
          expToggleRow('kernel-st-manifest', t('st_fixed_manifest'), t('st_fixed_manifest_hint'), 'refresh', !!cfg.fixedManifest, { config: 'fixedManifest' })
        : '') +
      exp('kernel-sources', t('manifest_source_mgmt'), t('manifest_source_mgmt_hint'), 'database', sourcesBody) +
      expToggleRow('kernel-listener', t('manifest_listener'), t('manifest_listener_hint'), 'link',
        !!cfg.manifestListener, { toggleId: 'toggleListener', dimmed: !kernelSupportsVersion }) +
      expSingle('kernel-update-mode', t('manifest_source_update_mode'), t('manifest_source_update_mode_hint'), 'clock',
        UI.comboHTML({
            id: 'setUpdateMode', config: 'updateMode', value: cfg.updateMode, width: 200,
            options: [
              { value: 'auto', label: t('manifest_source_update_auto') },
              { value: 'never', label: t('manifest_source_update_never') }
            ]
          }));

    /* ================= 关于 ================= */
    var about =
      exp('about-version', t('about_title'), t('about_subtitle'), 'info',
        '<div class="row gap-8 wrap">' +
        '<span class="muted small grow" id="aboutVersionText">FluentInstall v' + esc(state.version || FI.data.version || '...') + '</span>' +
        '<button class="btn" data-act="open-about">' + ICON('info', 14) + esc(t('about_title')) + '</button>' +
        '<button class="btn" data-act="open-sponsor">' + ICON('heart', 14) + esc(t('donate')) + '</button>' +
        '</div>', true) +
      expSingle('about-update', t('check_update'), t('check_update_subtitle'), 'refresh',
        '<button class="btn btn-accent" data-act="check-update">' + ICON('refresh', 14) + esc(t('check_update')) + '</button>') +
      expToggleRow('about-auto-update', t('auto_check_update'), t('auto_check_update_hint'), 'refresh',
        !!cfg.autoUpdate, { config: 'autoUpdate' }) +
      exp('about-links', t('quick_links'), t('quick_links_hint'), 'link',
        '<div class="link-row">' + QUICK_LINKS.map(function (l) {
          return '<button class="btn' + (l.bg ? '' : ' btn-accent') + '"' +
            (l.bg ? ' style="background:' + l.bg + ';border-color:' + l.bg + ';color:#fff"' : '') +
            ' data-act="open-link" data-value="' + esc(l.url) + '">' + ICON(l.icon, 14) + esc(t(l.name)) + '</button>';
        }).join('') + '</div>') +
      expSingle('about-reset', '重置全部配置', '将所有设置恢复为默认值，并清除主题偏好、侧栏、游戏库状态、备注等本地数据', 'trash',
        '<button class="btn btn-danger" data-act="reset-config">' + ICON('trash', 14) + '重置</button>');

    var html =
      '<div class="view-head"><h1>' + esc(t('settings')) + '</h1>' +
      '<span class="sub">' + esc(t('settings_general')) + ' · ' + esc(t('settings_personalization')) + ' · ' + esc(t('settings_kernel')) + '</span></div>' +
      '<div class="settings-wrap stagger">' +
      '<div class="section-title">' + esc(t('settings_general')) + '</div>' + general +
      '<div class="section-title">' + esc(t('settings_system')) + '</div>' + system +
      '<div class="section-title">' + esc(t('settings_personalization')) + '</div>' + personalization +
      '<div class="section-title">' + esc(t('settings_kernel')) + '</div>' + kernel +
      '<div class="section-title">' + esc(t('about')) + '</div>' + about +
      '</div>';

    renderedSig = configSig(cfg);
    if (freshMount) initialLoad();
    loadPreviews();
    return html;
  }

  /* ================= OST 内核操作（安装/卸载/更新共用「强制关闭 Steam」确认流） ================= */
  function ostFinish(message, loadingKey, res, kind) {
    if (message != null) state.ostMessage = message;
    if (kind === 'update' && res && state.ostRemote) {
      /* 对齐 React handleOstUpdate：更新后 has_update=false，成功时本地版本记为远端版本 */
      var rv = state.ostRemote.remote_version || '';
      state.ostRemote = Object.assign({}, state.ostRemote, {
        has_update: false,
        local_version: res.success ? (rv || state.ostRemote.local_version) : state.ostRemote.local_version
      });
    }
    state[loadingKey] = false;
    refreshOstStatus().then(function () {
      renderOstSection();
    });
  }

  function runOstOp(kind) {
    var loadingKey = kind === 'update' ? 'ostUpdateLoading' : 'ostLoading';
    if (state[loadingKey]) return;
    var binding = kind === 'install' ? 'InstallOSTKernel' : kind === 'uninstall' ? 'UninstallOSTKernel' : 'UpdateOSTKernel';
    function call(force) { return B.call(binding, force); }
    state[loadingKey] = true;
    state.ostMessage = '';
    renderOstSection(); // 立即进入 busy 态（按钮禁用 + 旋转图标，仅就地重绘 OST 分组）

    call(false).then(function (res) {
      res = res || {};
      if (!res.success && state.ostStatus && state.ostStatus.steam_running) {
        /* 对齐 React：失败且 Steam 运行中 → 询问强制关闭后重试 */
        UI.confirm(t('confirm'), t('ost_kernel_close_steam_confirm'), function () {
          call(true).then(function (res2) { ostFinish(res2 && res2.message, loadingKey, res2, kind); })
            .catch(function (err) { ostFinish(errMsg(err), loadingKey, null, kind); });
        }, t('ost_kernel_force_close_steam'));
        state[loadingKey] = false;
        renderOstSection();
        return;
      }
      ostFinish(res.message, loadingKey, res, kind);
    }).catch(function (err) {
      ostFinish(errMsg(err), loadingKey, null, kind);
    });
  }

  function checkOstUpdate() {
    if (state.ostUpdateLoading) return;
    state.ostUpdateLoading = true;
    state.ostMessage = '';
    renderOstSection();
    B.call('CheckOSTUpdate').then(function (info) {
      state.ostRemote = info || null;
      if (info && info.error) state.ostMessage = info.error;
    }).catch(function (err) {
      state.ostMessage = errMsg(err);
    }).then(function () {
      state.ostUpdateLoading = false;
      renderOstSection();
    });
  }

  function saveOstKernelRepo() {
    var val = (state.ostKernelRepo || '').trim().replace(/^https?:\/\/[^/]+\//i, '');
    var invalid = val !== '' && !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(val);
    if (invalid) {
      UI.toast(t('ost_kernel_repo_invalid'), 'error');
      return;
    }
    FI.store.set({ ostKernelRepo: val }).then(function () {
      UI.toast(t('saved'));
      state.ostKernelRepo = val;
      state.ostRemote = null;
      state.ostMessage = '';
      renderOstSection();
    }).catch(function (err) {
      UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
    });
  }

  function selectOstRepoPreset(v) {
    state.ostKernelRepo = v || '';
    saveOstKernelRepo();
  }

  function switchOstMode(m) {
    if (state.ostLoading) return;
    state.ostLoading = true;
    state.ostMessage = '';
    renderOstSection();
    B.call('SwitchOSTInjectionMode', m).then(function (res) {
      state.ostMessage = (res && res.message) || '';
      if (res && res.success) state.ostMode = m;
      state.ostLoading = false;
      return refreshOstStatus();
    }).catch(function (err) {
      state.ostMessage = errMsg(err);
      state.ostLoading = false;
    }).then(function () {
      renderOstSection();
    });
  }

  function scanForeign() {
    if (state.foreignLoading) return;
    state.foreignLoading = true;
    state.ostMessage = '';
    renderOstSection();
    B.call('ScanForeignKernels').then(function (res) {
      state.foreignRes = res || { found: [], removed: 0, failed: [] };
    }).catch(function (err) {
      state.foreignRes = { found: [], removed: 0, failed: [errMsg(err)] };
    }).then(function () {
      state.foreignLoading = false;
      renderOstSection();
    });
  }

  function purifyForeign() {
    var found = (state.foreignRes && state.foreignRes.found) || [];
    if (!found.length) return;
    var names = found.map(function (f) { return f.relative_path; }).join('\n');
    UI.dialog({
      title: t('ost_kernel_purify'),
      body: '<div style="white-space:pre-wrap;line-height:1.7">' + esc(fmt('ost_kernel_purify_confirm', names)) + '</div>',
      buttons: [
        { text: t('cancel'), onClick: function () { UI.closeDialog(); } },
        { text: t('ost_kernel_purify_btn'), kind: 'btn-accent', onClick: function () {
          UI.closeDialog();
          if (state.foreignLoading) return;
          state.foreignLoading = true;
          state.ostMessage = '';
          renderOstSection();
          B.call('PurifyForeignKernels', found.map(function (f) { return f.relative_path; })).then(function (res) {
            state.foreignRes = res || { found: [], removed: 0, failed: [] };
            var failed = (res && res.failed) || [];
            state.ostMessage = failed.length
              ? fmt('ost_kernel_purify_partial', (res && res.removed) || 0, failed.length, failed.join('\n'))
              : fmt('ost_kernel_purify_done', (res && res.removed) || 0);
            return refreshOstStatus();
          }).catch(function (err) {
            state.ostMessage = errMsg(err);
          }).then(function () {
            state.foreignLoading = false;
            renderOstSection();
          });
        } }
      ]
    });
  }

  /* ================= 净化 Steam（预览 + 确认执行，对齐 React purgeDialog） ================= */
  function purgeBodyHTML() {
    var p = state.purgePreview;
    return '<div class="stack-tight">' +
      UI.infoBarHTML('warning', t('steam_purge_warning') + ' ' + t('steam_purge_accelerator_hint')) +
      (!p && !state.purgeMessage
        ? '<div class="empty-state" style="padding:18px 0">' + ICON('refresh', 26) + '<span class="e-t">' + esc(t('loading')) + '</span></div>'
        : '') +
      (p ?
        '<div class="tiny muted">' + esc(t('steam_purge_path')) + ': <span class="mono">' + esc(p.steam_path) + '</span></div>' +
        '<div><div class="strong small">' + esc(t('steam_purge_keep')) + ' (' + p.will_keep.length + ')</div>' +
        '<div class="row gap-8 wrap mt-8">' + p.will_keep.map(badgeOK).join('') + '</div></div>' +
        (p.will_remove.length
          ? '<div><div class="strong small">' + esc(t('steam_purge_remove')) + ' (' + p.will_remove.length + ')</div>' +
            '<div class="row gap-8 wrap mt-8" style="max-height:128px;overflow:auto">' + p.will_remove.map(badgeErr).join('') + '</div></div>'
          : '<div class="small" style="color:var(--success);text-align:center;padding:10px 0">' + esc(t('steam_purge_already_clean')) + '</div>')
        : '') +
      (state.purgeMessage
        ? '<div class="small" style="text-align:center;color:' +
          ((state.purgeMessage.indexOf('失败') >= 0 || state.purgeMessage.indexOf('错误') >= 0) ? 'var(--danger)' : 'var(--success)') + '">' +
          esc(state.purgeMessage) + '</div>'
        : '') +
      '</div>';
  }

  function refreshPurgeDialog() {
    var body = $('#dialogBox .dialog-body');
    if (body) { body.innerHTML = purgeBodyHTML(); FI.ui.popIn(body); }
    /* 确认按钮：加载中 / 无可删除项时禁用 */
    var foot = $('#dialogBox .dialog-foot');
    if (foot) {
      var btns = $$('.btn', foot);
      var confirmBtn = btns[btns.length - 1];
      if (confirmBtn) {
        confirmBtn.disabled = state.purgeLoading || !state.purgePreview || !state.purgePreview.will_remove.length;
        confirmBtn.innerHTML = (state.purgeLoading ? ICON('refresh', 14) : ICON('sparkles', 14)) +
          esc(state.purgeLoading ? t('processing') : t('steam_purge_confirm'));
      }
    }
  }

  function openPurgeDialog() {
    state.purgePreview = null;
    state.purgeMessage = '';
    state.purgeLoading = false;
    UI.dialog({
      title: t('steam_purge_dialog_title'), width: 480,
      body: purgeBodyHTML(),
      buttons: [
        { text: t('cancel'), onClick: function () { if (!state.purgeLoading) UI.closeDialog(); } },
        { text: t('steam_purge_confirm'), kind: 'btn-accent', onClick: doPurgeSteam }
      ]
    });
    B.call('GetSteamPurgePreview').then(function (preview) {
      if (preview && preview.success) {
        state.purgePreview = {
          will_keep: preview.will_keep || [],
          will_remove: preview.will_remove || [],
          steam_path: preview.steam_path || ''
        };
      } else {
        state.purgeMessage = (preview && preview.message) || t('steam_purge_preview_failed');
      }
      refreshPurgeDialog();
    }).catch(function (err) {
      state.purgeMessage = errMsg(err);
      refreshPurgeDialog();
    });
  }

  function doPurgeSteam() {
    if (state.purgeLoading || !state.purgePreview || !state.purgePreview.will_remove.length) return;
    state.purgeLoading = true;
    state.purgeMessage = '';
    refreshPurgeDialog();
    B.call('PurgeSteam').then(function (res) {
      state.purgeMessage = (res && res.message) || '';
      state.purgeLoading = false;
      refreshPurgeDialog();
      if (res && res.success) setTimeout(function () { UI.closeDialog(); }, 2000);
    }).catch(function (err) {
      state.purgeLoading = false;
      state.purgeMessage = errMsg(err);
      refreshPurgeDialog();
    });
  }

  /* ================= 开关类操作（需调用后端绑定，失败回滚 + toast） ================= */
  function setAutoStart(on, el) {
    if (state.systemTrayLoading) return;
    state.systemTrayLoading = true;
    B.call('SetAutoStart', on).then(function () {
      state.autoStart = on;
      return FI.store.set({ autoStart: on });
    }).catch(function (err) {
      cls(el, 'on', !on); // 回滚开关视觉
      UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
    }).then(function () { state.systemTrayLoading = false; });
  }

  function setTrayEnabled(on, el) {
    if (state.systemTrayLoading) return;
    state.systemTrayLoading = true;
    B.call('SetTrayEnabled', on).then(function () {
      var p = FI.store.set({ tray: on });
      /* 对齐 React：关闭托盘时同时关闭「关闭时隐藏到托盘」 */
      if (!on) {
        return B.call('SetCloseToTray', false).then(function () { return FI.store.set({ closeToTray: false }); })
          .catch(function () { return p; });
      }
      return p;
    }).catch(function (err) {
      cls(el, 'on', !on);
      UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
    }).then(function () { state.systemTrayLoading = false; });
  }

  function setCloseToTray(on, el) {
    if (state.systemTrayLoading) return;
    state.systemTrayLoading = true;
    B.call('SetCloseToTray', on).then(function () {
      return FI.store.set({ closeToTray: on });
    }).catch(function (err) {
      cls(el, 'on', !on);
      UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
    }).then(function () { state.systemTrayLoading = false; });
  }

  function setManifestListener(on, el) {
    state.listenerMessage = '';
    B.call('SetManifestListener', on).then(function () {
      return FI.store.set({ manifestListener: on });
    }).catch(function (err) {
      cls(el, 'on', !on);
      state.listenerMessage = errMsg(err);
      UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
      if (FI.router.current() === 'settings') FI.router.refresh();
    });
  }

  /* ================= 侧栏排序 / 显隐 ================= */
  function moveSidebar(id, dir) {
    /* 只在可排序的功能项之间交换（donate/settings 是底部固定项，不参与排序，
       否则最后一项“下移”会与 donate 隐性交换位置） */
    var featureIds = {};
    FI.router.featureItems().forEach(function (x) { featureIds[x.id] = true; });
    var items = (FI.store.get().sidebar || [])
      .filter(function (x) { return featureIds[x.id]; })
      .map(function (x) { return Object.assign({}, x); });
    items.sort(function (a, b) { return a.order - b.order; });
    var idx = -1;
    items.forEach(function (x, i) { if (x.id === id) idx = i; });
    var j = idx + dir;
    if (idx < 0 || j < 0 || j >= items.length) return;
    var tmp = items[idx].order;
    items[idx].order = items[j].order;
    items[j].order = tmp;
    FI.store.setSidebar(items); // fi:config（document 级）→ 签名变化 → 重绘
  }

  function toggleSidebar(id, on) {
    var items = (FI.store.get().sidebar || []).map(function (x) { return Object.assign({}, x); });
    var it = items.filter(function (x) { return x.id === id; })[0];
    if (!it) return;
    it.visible = on;
    FI.store.setSidebar(items);
  }

  /* ================= 清单源管理 ================= */
  function addCustomSource() {
    var inp = $('#customSourceInput', root);
    var v = ((inp && inp.value) || state.newSource || '').trim();
    if (!v) { UI.toast(t('custom_manifest_source'), 'warn'); return; }
    var existing = FI.store.get().manifestSources || [];
    state.newSource = '';
    if (existing.indexOf(v) >= 0) { /* 对齐 React：已存在仅清空输入框 */
      if (FI.router.current() === 'settings') FI.router.refresh();
      return;
    }
    FI.store.set({ manifestSources: existing.concat([v]) });
  }

  function removeCustomSource(src) {
    var cfg = FI.store.get();
    var next = (cfg.manifestSources || []).filter(function (s) { return s !== src; });
    var patch = { manifestSources: next };
    /* 对齐 React：删除当前选中的源时回退为自动 */
    if (cfg.manifestSource === src) patch.manifestSource = '';
    FI.store.set(patch);
  }

  /* ================= 事件：data-act 动作分发 ================= */
  root.addEventListener('fi:action', function (e) {
    var d = e.detail, id = d.id;
    switch (d.act) {
      /* ---- 强调色（就地更新色块，避免整页重绘） ---- */
      case 'set-accent':
        FI.store.set({ accent: d.value });
        $$('.swatch', root).forEach(function (s) {
          var on = s.dataset.value === d.value;
          cls(s, 'on', on);
          s.innerHTML = on ? ICON('check', 14) : '';
        });
        UI.toast((FI.store.accentLabels[d.value] ? '强调色：' + FI.store.accentLabels[d.value] : 'accent: ' + d.value));
        break;

      /* ---- Steam 路径 / OST Lua 目录 ---- */
      case 'steam-path-select':
        B.call('SelectFolder').then(function (folder) {
          if (!folder) return;
          state.customSteamPath = String(folder);
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function (err) { UI.toast(t('call_failed') + ': ' + errMsg(err), 'error'); });
        break;
      case 'steam-path-apply': {
        var inp = $('#steamPathInput', root);
        var p = ((inp && inp.value) || '').trim();
        if (state.pathLoading) break;
        state.pathLoading = true;
        B.call('SetCustomSteamPath', p).then(function () {
          return loadPathInfo();
        }).then(function () {
          state.pathMessage = t('apply_success');
        }).catch(function (err) {
          state.pathMessage = errMsg(err) || t('apply_failed');
          UI.toast(t('apply_failed') + ': ' + errMsg(err), 'error');
        }).then(function () {
          state.pathLoading = false;
          if (FI.router.current() === 'settings') FI.router.refresh();
        });
        break;
      }
      case 'steam-path-reset':
        if (state.pathLoading) break;
        state.pathLoading = true;
        B.call('SetCustomSteamPath', '').then(function () {
          return loadPathInfo();
        }).then(function () {
          state.pathMessage = t('apply_success');
        }).catch(function (err) {
          state.pathMessage = errMsg(err);
        }).then(function () {
          state.pathLoading = false;
          if (FI.router.current() === 'settings') FI.router.refresh();
        });
        break;
      case 'lua-path-select':
        B.call('SelectFolder').then(function (folder) {
          if (!folder) return;
          state.ostLuaPath = String(folder);
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function (err) { UI.toast(t('call_failed') + ': ' + errMsg(err), 'error'); });
        break;
      case 'lua-path-apply': {
        if (state.pathLoading) break;
        /* 对齐 React：未安装 OST 内核时直接提示，不调用后端 */
        if (!(state.pathInfo && state.pathInfo.has_ost_kernel)) {
          state.pathMessage = t('ost_kernel_not_installed_hint');
          if (FI.router.current() === 'settings') FI.router.refresh();
          break;
        }
        var luaInp = $('#ostLuaPathInput', root);
        var lv = ((luaInp && luaInp.value) || '').trim();
        state.pathLoading = true;
        B.call('SetOstLuaPath', lv).then(function () {
          return loadPathInfo();
        }).then(function () {
          state.pathMessage = t('apply_success');
        }).catch(function (err) {
          state.pathMessage = errMsg(err) || t('apply_failed');
          UI.toast(t('apply_failed') + ': ' + errMsg(err), 'error');
        }).then(function () {
          state.pathLoading = false;
          if (FI.router.current() === 'settings') FI.router.refresh();
        });
        break;
      }

      /* ---- 净化 Steam ---- */
      case 'steam-purge': openPurgeDialog(); break;

      /* ---- OnlineFix 代理 ---- */
      case 'proxy-save': {
        var proxyInp = $('#onlineProxyInput', root);
        var pv = ((proxyInp && proxyInp.value) || '').trim();
        state.proxy = pv;
        B.call('SetOnlineProxy', pv).then(function () {
          return FI.store.set({ onlineProxy: pv });
        }).then(function () {
          UI.toast(t('onlinefix_proxy_saved'), 'success');
        }).catch(function (err) {
          UI.toast(t('call_failed') + ': ' + errMsg(err), 'error');
        });
        break;
      }

      /* ---- 自定义背景 / 动态壁纸 ---- */
      case 'choose-image':
        B.call('SelectCustomBackground').then(function (url) {
          if (url) state.previewUrl = url;
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function (err) { UI.toast(t('call_failed') + ': ' + errMsg(err), 'error'); });
        break;
      case 'choose-video':
        B.call('SelectDynamicBackground').then(function (url) {
          if (url) {
            state.dynamicPreviewUrl = url;
            state.dynamicKey = 'dynamic:' + (FI.store.get().dynamicBgPath || '');
          }
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function (err) { UI.toast(t('call_failed') + ': ' + errMsg(err), 'error'); });
        break;
      case 'remove-video':
        B.call('RemoveDynamicBackground').then(function () {
          state.dynamicPreviewUrl = '';
          state.dynamicKey = '';
          return FI.store.set({ dynamicBgPath: '' });
        }).then(function () {
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function (err) { UI.toast(t('call_failed') + ': ' + errMsg(err), 'error'); });
        break;
      case 'remove-image':
        FI.store.set({ customBgPath: '' }).then(function () {
          state.previewUrl = '';
          state.previewKey = '';
          if (FI.router.current() === 'settings') FI.router.refresh();
        }).catch(function (err) { UI.toast(t('call_failed') + ': ' + errMsg(err), 'error'); });
        break;

      /* ---- 侧栏排序 / 显隐（显隐开关走 fi:toggle） ---- */
      case 'sidebar-up': moveSidebar(id, -1); break;
      case 'sidebar-down': moveSidebar(id, 1); break;

      /* ---- OST 内核 ---- */
      case 'ost-install': runOstOp('install'); break;
      case 'ost-uninstall': runOstOp('uninstall'); break;
      case 'ost-update': runOstOp('update'); break;
      case 'ost-check-update': checkOstUpdate(); break;
      case 'ost-repo-save': saveOstKernelRepo(); break;
      case 'ost-repo-preset': selectOstRepoPreset(d.value); break;
      case 'ost-mode': switchOstMode(d.value); break;
      case 'ost-scan': scanForeign(); break;
      case 'ost-purify': purifyForeign(); break;
      case 'ost-restart-steam':
        /* 对齐 React handleRestartSteam：直接重启 Steam（与侧栏「重启 Steam」入口不同） */
        B.call('RestartSteam').then(function () {
          state.ostMessage = 'Steam 已重启';
        }).catch(function (err) {
          state.ostMessage = '重启 Steam 失败: ' + errMsg(err);
        }).then(function () {
          renderOstSection();
        });
        break;

      /* ---- 清单源管理 ---- */
      case 'source-select':
        FI.store.set({ manifestSource: d.value || '' }); // '' = 自动
        break;
      case 'source-add': addCustomSource(); break;
      case 'source-remove': removeCustomSource(d.value); break;

      /* ---- 快捷链接（WebView 内 target=_blank 不可靠，走系统浏览器） ---- */
      case 'open-link':
        if (d.value) FI.backend.Browser.OpenURL(d.value);
        break;

      /* ---- 重置全部配置 ---- */
      case 'reset-config':
        UI.confirm('重置全部配置', '将所有设置恢复为默认值，并清除主题偏好、侧栏、游戏库状态、备注等本地数据，然后重新加载。', function () {
          var defaults = JSON.parse(JSON.stringify(FI.store.defaults));
          FI.store.set(defaults).then(function () {
            FI.store.reset();
            location.reload();
          });
        }, '重置');
        break;

      /* check-update / open-about / open-sponsor / restart-steam
         由 app.js / windows.js 的全局动作处理，这里不重复实现 */
    }
  });

  /* ================= 事件：需要后端绑定的开关 ================= */
  root.addEventListener('fi:toggle', function (e) {
    var el = e.detail.el, on = e.detail.on;
    switch (el.id) {
      case 'toggleAutoStart': setAutoStart(on, el); break;
      case 'toggleTray': setTrayEnabled(on, el); break;
      case 'toggleCloseTray':
        if (FI.store.get().tray) setCloseToTray(on, el);
        else cls(el, 'on', false);
        break;
      case 'toggleListener': setManifestListener(on, el); break;
      default:
        /* 侧栏显隐开关（data-sid） */
        if (el.dataset.sid) toggleSidebar(el.dataset.sid, on);
        break;
      /* 其余（stFixed / fixedManifest / muted / autoUpdate）由 data-config 自动同步 */
    }
  });

  /* ================= 事件：文本输入（不重绘，保持焦点） ================= */
  root.addEventListener('input', function (e) {
    var id = e.target.id;
    if (id === 'steamPathInput') state.customSteamPath = e.target.value;
    else if (id === 'ostLuaPathInput') state.ostLuaPath = e.target.value;
    else if (id === 'ostKernelRepoInput') state.ostKernelRepo = e.target.value;
    else if (id === 'customSourceInput') state.newSource = e.target.value;
    else if (id === 'onlineProxyInput') state.proxy = e.target.value;
  });

  /* 自定义清单源输入框：回车添加 */
  root.addEventListener('keydown', function (e) {
    if (e.target.id === 'customSourceInput' && e.key === 'Enter') {
      e.preventDefault();
      addCustomSource();
    }
  });

  /* ================= 事件：配置被改（含后端推送）→ 结构相关键变化时重绘 =================
     注意：fi:config 由 store.apply() 派发在 document 上（不冒泡到子元素），
     必须监听 document——此前挂在 root 上永远收不到，导致侧栏上移/下移后
     设置列表不刷新（看起来像“无法更换侧栏选项的上下位置”）。 */
  document.addEventListener('fi:config', function () {
    if (FI.router.current() !== 'settings') return;
    var sig = configSig(FI.store.get());
    if (sig !== renderedSig) FI.router.refresh();
  });

  /* 注册路由 */
  FI.router.register('settings', { render: render });
})(window.FI = window.FI || {});