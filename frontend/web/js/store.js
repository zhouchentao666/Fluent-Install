/* ============================================================
   store.js —— 配置读写（Wails GetConfig/SetConfig）+ 主题应用
   原 React 版 useConfig 的等价实现：
   - 后端配置键（config.json）与 UI 键双向映射；
     opacity / volume 后端用 0~1 小数，UI 用 0~100 整数。
   - 纯 UI 偏好（win11/win10 风格、提示音等）保存于 localStorage。
   - getData/setData：各页面轻量 UI 状态（视图模式、排序等），
     存 localStorage 并按默认值递归归并，残缺数据自动补齐。
   ============================================================ */
(function (FI) {
  'use strict';

  var UI_KEY = 'fluentinstall.uiprefs.v1';
  var DATA_PREFIX = 'fluentinstall.data.';

  /* ---------- UI 键（页面/控件使用的口径）默认值 ---------- */
  var DEFAULT_CONFIG = {
    theme: 'auto',                 // light / dark / auto        ↔ theme
    style: 'win11',                // win11 / win10（仅 UI，存本地）
    accent: 'blue',                //                            ↔ accent_color
    font: 'medium',                // small / medium / large     ↔ font_size
    effect: 'acrylic',             // none/mica/acrylic/custom/dynamic ↔ window_effect
    language: 'system',            // system / zh_CN / en_US / zh_TW ↔ language
    startup: 'home',               // home / search              ↔ startup_page
    autoStart: false,              //                            ↔ auto_start
    tray: true,                    //                            ↔ tray_enabled
    closeToTray: false,            //                            ↔ close_to_tray
    autoUpdate: true,              //                            ↔ auto_check_update
    stFixed: false,                //                            ↔ st_fixed
    fixedManifest: true,           //                            ↔ st_fixed_manifest
    manifestListener: false,       //                            ↔ manifest_listener
    forceUnlocker: 'auto',         //                            ↔ force_unlocker_type
    manifestSource: '',            // '' = 自动                  ↔ manifest_source
    updateMode: 'auto',            // auto / never               ↔ manifest_source_update_mode
    bgOpacity: 40,                 // 0~100                      ↔ custom_bg_overlay_opacity
    bgBlur: 0,                     // px                         ↔ custom_bg_blur
    volume: 50,                    // 0~100                      ↔ dynamic_bg_volume
    muted: true,                   //                            ↔ dynamic_bg_muted
    sound: true,                   // 仅 UI
    notify: true,                  // 仅 UI
    /* 后端原样键（页面直接读取） */
    customBgPath: '',              //                            ↔ custom_bg_path
    dynamicBgPath: '',             //                            ↔ dynamic_bg_path
    accountNotes: {},              //                            ↔ account_notes
    accountUnlockMode: {},         //                            ↔ account_unlock_mode
    ostInstalledVersion: '',       //                            ↔ ost_installed_version
    ostKernelRepo: '',             //                            ↔ ost_kernel_repo
    manifestSources: [],           //                            ↔ manifest_sources
    onlineProxy: '',               //                            ↔ online_proxy
    sidebar: [                     //                            ↔ sidebar_items（账号盒子已移除）
      { id: 'launcher', visible: true, order: 0 },
      { id: 'resources', visible: true, order: 1 },
      { id: 'cloudsave', visible: true, order: 2 },
      { id: 'drm', visible: true, order: 3 },
      { id: 'achievements', visible: true, order: 4 },
      { id: 'steamless', visible: true, order: 5 },
      { id: 'uplay', visible: true, order: 6 },
      { id: 'extract', visible: true, order: 7 },
      { id: 'manifestmon', visible: true, order: 8 },
      { id: 'donate', visible: true, order: 9 }
    ]
  };

  /* ---------- UI 键 ↔ 后端键映射 ---------- */
  var TO_BACKEND = {
    theme: 'theme',
    accent: 'accent_color',
    font: 'font_size',
    effect: 'window_effect',
    language: 'language',
    startup: 'startup_page',
    autoStart: 'auto_start',
    tray: 'tray_enabled',
    closeToTray: 'close_to_tray',
    autoUpdate: 'auto_check_update',
    stFixed: 'st_fixed',
    fixedManifest: 'st_fixed_manifest',
    manifestListener: 'manifest_listener',
    forceUnlocker: 'force_unlocker_type',
    manifestSource: 'manifest_source',
    updateMode: 'manifest_source_update_mode',
    bgOpacity: 'custom_bg_overlay_opacity',
    bgBlur: 'custom_bg_blur',
    volume: 'dynamic_bg_volume',
    muted: 'dynamic_bg_muted',
    customBgPath: 'custom_bg_path',
    dynamicBgPath: 'dynamic_bg_path',
    accountNotes: 'account_notes',
    accountUnlockMode: 'account_unlock_mode',
    ostInstalledVersion: 'ost_installed_version',
    ostKernelRepo: 'ost_kernel_repo',
    manifestSources: 'manifest_sources',
    onlineProxy: 'online_proxy',
    sidebar: 'sidebar_items'
  };
  /* 值转换：后端 → UI（读），UI → 后端（写） */
  var FROM_BACKEND_VALUE = {
    custom_bg_overlay_opacity: function (v) { return Math.round((Number(v) || 0) * 100); },
    dynamic_bg_volume: function (v) { return Math.round((Number(v) == null ? 0.5 : Number(v)) * 100); }
  };
  var TO_BACKEND_VALUE = {
    custom_bg_overlay_opacity: function (v) { return (Number(v) || 0) / 100; },
    dynamic_bg_volume: function (v) { return (Number(v) == null ? 0.5 : Number(v)) / 100; }
  };

  /* 强调色：浅色 / 深色两套，行内变量覆盖 theme.css 的默认值 */
  var ACCENTS = {
    blue:   { light: ['#0067c0','#1975c5','#3184ce','#005a9e','rgba(0,103,192,0.12)','#ffffff'], dark: ['#4cc2ff','#6ed0ff','#8ddaff','#2d8bb8','rgba(76,194,255,0.16)','#00293f'] },
    purple: { light: ['#7a44c9','#8b57d5','#9c6bde','#6533ad','rgba(122,68,201,0.12)','#ffffff'], dark: ['#b98af0','#c79df5','#d4b0f9','#8f61c4','rgba(185,138,240,0.16)','#20102f'] },
    green:  { light: ['#0f7b3f','#178f4c','#2aa15c','#0a5f30','rgba(15,123,63,0.12)','#ffffff'], dark: ['#6ccb5f','#84d878','#9be390','#4ca343','rgba(108,203,95,0.16)','#0d2510'] },
    orange: { light: ['#c35a00','#d5690f','#e37b26','#a04a00','rgba(195,90,0,0.12)','#ffffff'], dark: ['#ffb35c','#ffc27b','#ffd09a','#d98c33','rgba(255,179,92,0.16)','#2b1705'] },
    red:    { light: ['#c42b1c','#d13c2d','#dc5143','#9e2015','rgba(196,43,28,0.12)','#ffffff'], dark: ['#ff99a4','#ffadb6','#ffc1c8','#d16a76','rgba(255,153,164,0.16)','#2b0d10'] },
    pink:   { light: ['#c2397f','#ce4d90','#d963a0','#a32a68','rgba(194,57,127,0.12)','#ffffff'], dark: ['#f28ac1','#f5a0cd','#f8b5d9','#cc679d','rgba(242,138,193,0.16)','#2b0f20'] },
    black:  { light: ['#1f1f1f','#333333','#454545','#101010','rgba(0,0,0,0.10)','#ffffff'], dark: ['#d6d6d6','#e4e4e4','#efefef','#b8b8b8','rgba(214,214,214,0.14)','#101010'] }
  };
  var ACCENT_LABELS = { blue: '蓝色', purple: '紫色', green: '绿色', orange: '橙色', red: '红色', pink: '粉色', black: '黑色' };

  /* ---------- UI 偏好（不进后端配置） ---------- */
  var uiPrefs = (function () {
    try { return JSON.parse(localStorage.getItem(UI_KEY) || '{}') || {}; } catch (e) { return {}; }
  })();
  function saveUiPrefs() {
    try { localStorage.setItem(UI_KEY, JSON.stringify(uiPrefs)); } catch (e) { /* ignore */ }
  }

  /* ---------- 配置对象 ---------- */
  var config = (function () {
    var c = {};
    Object.keys(DEFAULT_CONFIG).forEach(function (k) { c[k] = DEFAULT_CONFIG[k]; });
    if (!Array.isArray(c.sidebar)) c.sidebar = DEFAULT_CONFIG.sidebar.map(function (x) { return Object.assign({}, x); });
    return c;
  })();
  var loaded = false;           // 后端配置是否已加载
  var resolvedLanguage = null;  // 后端 GetLanguage 的解析结果

  function isPlainObject(v) {
    return v !== null && typeof v === 'object' && !Array.isArray(v);
  }

  /* 旧版本 / 残缺 / 损坏的 state 自动补齐字段（字典递归归并、数组按类型校验、标量保留用户值） */
  function mergeState(saved, fallback) {
    if (!isPlainObject(fallback)) return saved === undefined ? fallback : saved;
    if (!isPlainObject(saved)) return fallback;
    var out = {}, k;
    for (k in fallback) if (Object.prototype.hasOwnProperty.call(fallback, k)) out[k] = fallback[k];
    for (k in saved) if (Object.prototype.hasOwnProperty.call(saved, k)) {
      var fv = fallback[k], sv = saved[k];
      if (isPlainObject(fv)) out[k] = mergeState(sv, fv);
      else if (Array.isArray(fv)) out[k] = Array.isArray(sv) ? sv : fv;
      else out[k] = sv;
    }
    return out;
  }

  /* ---------- 后端配置 → UI 配置 ---------- */
  function adoptBackend(raw) {
    var bc = raw || {};
    Object.keys(TO_BACKEND).forEach(function (uiKey) {
      var bk = TO_BACKEND[uiKey];
      if (!(bk in bc) || bc[bk] == null) return;
      var v = bc[bk];
      if (FROM_BACKEND_VALUE[bk]) v = FROM_BACKEND_VALUE[bk](v);
      if (uiKey === 'sidebar' && !Array.isArray(v)) return;
      if (uiKey === 'accountNotes' && !isPlainObject(v)) return;
      if (uiKey === 'accountUnlockMode' && !isPlainObject(v)) return;
      config[uiKey] = v;
    });
    if (!Array.isArray(config.sidebar) || !config.sidebar.length) {
      config.sidebar = DEFAULT_CONFIG.sidebar.map(function (x) { return Object.assign({}, x); });
    }
    /* 账号盒子已删除：过滤侧栏配置中的残留项 */
    config.sidebar = config.sidebar.filter(function (x) {
      return x && x.id !== 'accountbox';
    });
    loaded = true;
  }

  /* ---------- UI 配置 → 后端补丁 ---------- */
  function toBackendPatch(patch) {
    var out = {};
    Object.keys(patch || {}).forEach(function (uiKey) {
      var bk = TO_BACKEND[uiKey];
      if (!bk) return; // 仅 UI 键
      var v = patch[uiKey];
      if (TO_BACKEND_VALUE[bk]) v = TO_BACKEND_VALUE[bk](v);
      out[bk] = v;
    });
    return out;
  }

  /* 从当前 config 生成完整后端配置（SetConfig 需要全量） */
  function toBackendFull() {
    var patch = {};
    Object.keys(DEFAULT_CONFIG).forEach(function (k) { patch[k] = config[k]; });
    return toBackendPatch(patch);
  }

  /* ---------- 从后端加载 ---------- */
  function load() {
    var B = FI.backend;
    return Promise.all([
      B.call('GetConfig'),
      B.app.GetLanguage ? B.call('GetLanguage') : Promise.resolve(null)
    ]).then(function (rs) {
      adoptBackend(rs[0]);
      resolvedLanguage = rs[1] || null;
      apply({ silent: true });
      return config;
    });
  }

  /* ---------- 保存（全量 SetConfig，对齐 React save()） ---------- */
  function set(patch, opts) {
    Object.keys(patch || {}).forEach(function (k) { if (k in DEFAULT_CONFIG) config[k] = patch[k]; });
    if (!Array.isArray(config.sidebar)) config.sidebar = DEFAULT_CONFIG.sidebar.map(function (x) { return Object.assign({}, x); });
    var backendPatch = toBackendPatch(patch);
    var hasBackendKeys = Object.keys(backendPatch).length > 0;
    var p = hasBackendKeys ? FI.backend.call('SetConfig', toBackendFull()) : Promise.resolve();
    return p.then(function () {
      if (patch.language && FI.backend.app.GetLanguage) {
        return FI.backend.call('GetLanguage').then(function (v) { resolvedLanguage = v; });
      }
    }).catch(function (err) {
      if (window.console && console.error) console.error('[FI] save config failed:', err);
    }).then(function () {
      apply(opts);
      return config;
    });
  }

  function resolvedMode() {
    if (config.theme !== 'auto') return config.theme;
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }

  function resolvedLang() {
    if (resolvedLanguage && resolvedLanguage !== 'system') return resolvedLanguage;
    if (config.language !== 'system') return config.language;
    var n = (navigator.language || 'zh-CN').toLowerCase();
    if (n.indexOf('zh-tw') === 0 || n.indexOf('zh-hk') === 0) return 'zh_TW';
    if (n.indexOf('zh') === 0) return 'zh_CN';
    return 'en_US';
  }

  function apply(opts) {
    var h = document.documentElement;
    var mode = resolvedMode();
    h.classList.remove('ui-win11', 'ui-win10');
    h.classList.add('ui-' + (uiPrefs.style || config.style || 'win11'));
    h.dataset.mode = mode;
    h.dataset.modeSetting = config.theme;
    h.dataset.accent = config.accent;
    h.dataset.font = config.font;
    h.dataset.effect = config.effect;

    var pal = (ACCENTS[config.accent] || ACCENTS.blue)[mode];
    h.style.setProperty('--accent', pal[0]);
    h.style.setProperty('--accent-hover', pal[1]);
    h.style.setProperty('--accent-active', pal[2]);
    h.style.setProperty('--accent-pressed', pal[3]);
    h.style.setProperty('--accent-soft', pal[4]);
    h.style.setProperty('--accent-text', pal[5]);
    h.style.setProperty('--nav-indicator', pal[0]);
    h.style.setProperty('--toggle-on-thumb', pal[5]);

    FI.i18n.lang = resolvedLang();
    var meta = document.getElementById('metaTheme');
    if (meta) meta.setAttribute('content', mode === 'dark' ? '#202020' : '#f3f3f3');

    if (!opts || !opts.silent) document.dispatchEvent(new CustomEvent('fi:config', { detail: config }));
  }

  function setStyle(style) {
    uiPrefs.style = style === 'win10' ? 'win10' : 'win11';
    saveUiPrefs();
    apply();
  }

  function setUiPref(key, value) {
    uiPrefs[key] = value;
    saveUiPrefs();
  }
  function getUiPref(key, fallback) {
    return (key in uiPrefs) ? uiPrefs[key] : fallback;
  }

  function cycleMode() {
    var next = resolvedMode() === 'light' ? 'dark' : 'light';
    set({ theme: next });
    FI.ui.toast(next === 'light' ? '已切换为浅色' : '已切换为深色');
  }

  function setSidebar(items) { config.sidebar = items; set({ sidebar: items }); }

  function getData(key, fallback) {
    try {
      var raw = localStorage.getItem(DATA_PREFIX + key);
      return raw === null ? fallback : mergeState(JSON.parse(raw), fallback);
    } catch (e) { return fallback; }
  }
  function setData(key, value) {
    try { localStorage.setItem(DATA_PREFIX + key, JSON.stringify(value)); } catch (e) { /* ignore */ }
  }
  function reset() {
    try {
      Object.keys(localStorage).filter(function (k) { return k.indexOf('fluentinstall.') === 0; })
        .forEach(function (k) { localStorage.removeItem(k); });
    } catch (e) { /* ignore */ }
  }

  /* 后端推送的配置变更（其他窗口 / 进程修改） */
  function onBackendConfigChanged(raw) {
    adoptBackend(raw);
    apply();
  }

  FI.store = {
    defaults: DEFAULT_CONFIG,
    accents: ACCENTS,
    accentLabels: ACCENT_LABELS,
    get: function () { return config; },
    isLoaded: function () { return loaded; },
    load: load,
    set: set,
    apply: apply,
    resolvedMode: resolvedMode,
    resolvedLang: resolvedLang,
    cycleMode: cycleMode,
    setSidebar: setSidebar,
    setStyle: setStyle,
    getUiPref: getUiPref,
    setUiPref: setUiPref,
    getData: getData,
    setData: setData,
    onBackendConfigChanged: onBackendConfigChanged,
    reset: reset
  };
})(window.FI = window.FI || {});