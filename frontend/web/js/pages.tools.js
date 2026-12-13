/* ============================================================
   pages.tools.js —— D加密 / Steamless / Uplay
   对应原 React 工程：
   - pages/DrmPage.tsx        → 路由 'drm'
       · plain      明文 tickets.txt 授权（提取 / 导入 / Lua 清单检查）
       · gbe        Goldberg Emu 授权
       · gl         GreenLuma 授权
       · ost        OpenSteamTools 授权
       · extractor  工具箱（E0 修复）
   - pages/SteamlessPage.tsx  → 路由 'steamless'（Steamless / GBE / Steam Loader）
   - pages/UplayPage.tsx      → 路由 'uplay'
   数据与动作全部来自真实后端绑定（FI.backend.call）与事件
   （FI.backend.on，事件名与 React 中 Events.On 完全一致）。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var t = FI.t;

  /* ---------------- 共用工具 ---------------- */

  /* 从 localStorage 恢复持久化状态（只合并 defaults 里存在的键） */
  function normalize(defaults, key) {
    var saved = FI.store.getData(key, {});
    var s = {};
    Object.keys(defaults).forEach(function (k) { s[k] = defaults[k]; });
    Object.keys(saved || {}).forEach(function (k) { if (k in defaults) s[k] = saved[k]; });
    return s;
  }

  function errText(err) {
    return String(err && (err.message || err.msg) || err);
  }

  function spinIcon(size) {
    return '<span class="animate-spin" style="display:inline-flex">' + ICON('refresh', size) + '</span>';
  }

  /* 按钮内容：图标 + 文案 */
  function btn(icon, label) {
    return ICON(icon, 14) + '<span>' + esc(label) + '</span>';
  }

  /* 日志等级 → .log-line 修饰类 */
  function logType(level) {
    return level === 'success' ? 'ok' : level === 'error' ? 'err' : level === 'warning' ? 'warn' : '';
  }

  /* 追加日志：写内存数组（供重渲染恢复）+ 直接写入 DOM 日志面板 */
  function addLog(list, logId, msg, level, cap) {
    var line = { time: U.nowTime(), msg: String(msg == null ? '' : msg), type: logType(level) };
    list.push(line);
    if (cap) while (list.length > cap) list.shift();
    UI.appendLog(logId, line.msg, line.type);
  }

  /* 输入控件 */
  function textInput(id, value, placeholder, attrs) {
    return '<input class="text-input" id="' + id + '" value="' + esc(value) + '" placeholder="' +
      esc(placeholder || '') + '"' + (attrs ? ' ' + attrs : '') + ' />';
  }

  function statusBox(st) {
    if (!st) return '';
    var msg = [st.message, st.detail].filter(Boolean).join(' · ');
    return '<div class="mt-8">' + UI.statusHTML(st.kind, st.title, msg) + '</div>';
  }

  /* 两栏自适应网格（对应 React xl:grid-cols-2） */
  function grid2(inner) {
    return '<div class="mb-16" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(340px,1fr));gap:16px;align-items:start">' +
      inner + '</div>';
  }

  /* =========================================================
     D加密（DrmPage）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-drm');

    /* 日志面板 id（每个标签页独立日志） */
    var LOGS = {
      denuvo: 'drmPlainLog',
      gbe: 'drmGbeLog',
      gl: 'drmGlLog',
      ost: 'drmOstLog',
      extractor: 'drmToolboxLog'
    };
    /* GBE / GL / OST 三个授权源：解析结果、路径、日志的键名映射 */
    var SRC = {
      gbe: { info: 'gbeInfo', path: 'gbeTicketsPath', log: 'gbe' },
      gl: { info: 'glInfo', path: 'glTicketsPath', log: 'gl' },
      ost: { info: 'ostInfo', path: 'ostTicketsPath', log: 'ost' }
    };

    /* 持久化 UI 状态（对应 React useState，切页不丢） */
    var state = normalize({
      tab: 'plain',                 // plain | gbe | gl | ost | extractor
      plainAppid: '',
      ticketsPath: '',
      gbeTicketsPath: '', glTicketsPath: '', ostTicketsPath: '',
      gbeExePath: '', gbeDlc: '', glDlc: ''
    }, 'drm.state');
    function save() { FI.store.setData('drm.state', state); }

    /* 运行时状态 */
    var R = {
      gbeInfo: null, glInfo: null, ostInfo: null,
      e0Info: null,                       // 任一标签页解析成功后供 E0 修复使用
      extractStatus: null, importStatus: null,
      legacyConfirm: null, lastImport: null,
      luaManifest: null, luaAppid: '',
      extracting: false, importing: false,
      gbeBusy: false, glBusy: false, ostBusy: false,
      logs: { denuvo: [], gbe: [], gl: [], ost: [], extractor: [] },
      bound: false
    };

    function log(key, msg, level) {
      var list = R.logs[key] || (R.logs[key] = []);
      addLog(list, LOGS[key], msg, level, 500);
    }

    /* ---------- 后端口径 ---------- */
    function B() { return FI.backend; }

    /* ---------- 渲染片段 ---------- */
    function tabsHTML() {
      return UI.tabsHTML('drmTab', [
        { value: 'plain', label: t('drm_tab_plain') },
        { value: 'gbe', label: t('drm_tab_gbe') },
        { value: 'gl', label: t('drm_tab_gl') },
        { value: 'ost', label: t('drm_tab_ost') },
        { value: 'extractor', label: t('drm_tab_toolbox') }
      ], state.tab);
    }

    function luaStatusLabel(status) {
      var map = {
        not_configured: 'drm_plain_lua_not_configured',
        not_found: 'drm_plain_lua_not_found',
        disabled_only: 'drm_plain_lua_disabled_only',
        no_addappid: 'drm_plain_lua_no_addappid',
        ready: 'drm_plain_lua_ready',
        read_failed: 'drm_plain_lua_read_failed'
      };
      return map[status] ? t(map[status]) : status;
    }
    function luaStatusKind(status) {
      if (status === 'ready') return 'success';
      if (status === 'read_failed') return 'error';
      if (status === 'disabled_only' || status === 'no_addappid') return 'warning';
      return 'info';
    }
    function badgeCls(kind) {
      return kind === 'success' ? 'ok' : kind === 'warning' ? 'warn' : kind === 'error' ? 'err' : 'accent';
    }

    /* 明文授权 —— 提取卡片 */
    function extractCard() {
      var ctl = '<div class="row gap-8" style="width:100%">' +
        textInput('drmPlainAppid', state.plainAppid, t('drm_plain_appid_placeholder'), 'style="flex:1;min-width:0"') +
        '<button type="button" class="btn btn-accent" data-act="drm-extract"' + (R.extracting ? ' disabled' : '') + '>' +
        (R.extracting ? spinIcon(14) : ICON('download', 14)) +
        '<span>' + esc(R.extracting ? t('drm_plain_extracting') : t('drm_plain_extract_btn')) + '</span></button>' +
        '</div>';
      var body = UI.groupRowHTML('download', t('appid'), t('drm_plain_extract_hint'), ctl);
      if (R.extracting) {
        body += '<div class="mt-8"><button type="button" class="btn" data-act="drm-cancel-extract">' +
          btn('close', t('drm_plain_cancel')) + '</button></div>';
      }
      body += statusBox(R.extractStatus);
      if (R.extractStatus && R.extractStatus.kind === 'success' && state.ticketsPath) {
        body += '<div class="mt-8"><button type="button" class="btn" data-act="drm-open-folder">' +
          btn('folder', t('drm_plain_open_folder')) + '</button></div>';
      }
      return UI.cardHTML(t('drm_plain_extract_card'), t('drm_plain_extract_desc'), body, 'download');
    }

    /* 明文授权 —— 导入卡片 */
    function legacyBox() {
      if (!R.legacyConfirm) return '';
      return '<div class="card card-pad mt-12" style="border-color:var(--warning);background:var(--warning-soft)">' +
        '<div class="small strong">' + esc(t('drm_plain_legacy_title')) + '</div>' +
        '<div class="tiny muted mt-8" style="line-height:1.6">' + esc(R.legacyConfirm.message) + '</div>' +
        '<div class="row gap-8 mt-12">' +
        '<button type="button" class="btn btn-accent" data-act="drm-legacy-confirm"' + (R.importing ? ' disabled' : '') + '>' +
        btn('alert', t('drm_plain_legacy_confirm')) + '</button>' +
        '<button type="button" class="btn" data-act="drm-legacy-cancel">' + esc(t('cancel')) + '</button>' +
        '</div></div>';
    }

    function lastImportBox() {
      var r = R.lastImport;
      if (!r || !r.success) return '';
      var rows = UI.metaRowHTML(t('drm_plain_registry'), 'HKCU\\' + (r.registry_path || '')) +
        UI.metaRowHTML(t('drm_plain_ticket_size'), 'AppTicket ' + r.app_ticket_len + 'B / ETicket ' + r.eticket_len + 'B') +
        UI.metaRowHTML(t('drm_plain_steamid'), String(r.steam_id));
      if (r.lua_path) rows += UI.metaRowHTML(t('drm_plain_lua_path'), r.lua_path);
      return '<div class="mt-12">' + rows + '</div>';
    }

    function importCard() {
      var pick = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state.ticketsPath) + '" placeholder="' +
        esc(t('drm_plain_tickets_placeholder')) + '" />' +
        '<button type="button" class="btn" data-act="drm-pick-tickets">' + esc(t('drm_browse')) + '</button>' +
        '</div>';
      var body = UI.groupRowHTML('file', 'tickets.txt', t('drm_plain_import_hint'), pick) +
        '<button type="button" class="btn mt-12" data-act="drm-pick-tickets" style="width:100%;height:72px;flex-direction:column;border-style:dashed">' +
        ICON('upload', 20) + '<span>' + esc(t('drm_plain_drop')) + '</span></button>' +
        '<div class="row gap-8 mt-12">' +
        '<button type="button" class="btn btn-accent" data-act="drm-import"' +
        (!state.ticketsPath || R.importing || R.extracting ? ' disabled' : '') + '>' +
        (R.importing ? spinIcon(14) : ICON('key', 14)) +
        '<span>' + esc(R.importing ? t('drm_plain_importing') : t('drm_plain_import_btn')) + '</span></button>' +
        (state.ticketsPath
          ? '<button type="button" class="btn" data-act="drm-open-folder">' + btn('folder', t('drm_plain_open_folder')) + '</button>'
          : '') +
        '</div>' + statusBox(R.importStatus) + legacyBox() + lastImportBox();
      return UI.cardHTML(t('drm_plain_import_card'), t('drm_plain_import_desc'), body, 'upload');
    }

    /* 明文授权 —— Lua 清单状态卡片 */
    function luaCard() {
      var m = R.luaManifest;
      var chip = m
        ? '<span class="badge ' + badgeCls(luaStatusKind(m.status)) + '">' + esc(luaStatusLabel(m.status)) + '</span>'
        : '<span class="badge">' + esc(t('drm_plain_lua_idle')) + '</span>';
      var info = m
        ? (R.luaAppid ? '<span class="mono">AppID ' + esc(R.luaAppid) + '</span>' : '') +
          (m.has_legacy ? ' · <span style="color:var(--warning)">' + esc(t('drm_plain_lua_legacy')) + '</span>' : '') +
          (m.message ? '<div class="mt-8">' + esc(m.message) + '</div>' : '') +
          (m.path ? '<div class="mt-8 mono tiny" style="word-break:break-all;opacity:.75">' + esc(m.path) + '</div>' : '')
        : esc(t('drm_plain_lua_idle'));
      var body = '<div class="row gap-12" style="width:100%;align-items:flex-start">' +
        '<div>' + chip + '</div>' +
        '<div class="grow small muted" style="min-width:0">' + info + '</div>' +
        '<button type="button" class="btn" data-act="drm-lua-check">' + btn('refresh', t('drm_plain_lua_check')) + '</button>' +
        '</div>';
      return UI.cardHTML(t('drm_plain_lua_title'), t('drm_plain_lua_desc'), body, 'list');
    }

    function plainTab() {
      return grid2(extractCard() + importCard()) +
        luaCard() +
        UI.logHTML(R.logs.denuvo, LOGS.denuvo);
    }

    /* 授权源解析卡片（GBE / GL / OST 共用） */
    function sourceCard(key) {
      var s = SRC[key];
      var ctl = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state[s.path]) + '" placeholder="' +
        esc(t('drm_plain_tickets_placeholder')) + '" />' +
        '<button type="button" class="btn btn-accent" data-act="drm-src-parse" data-value="' + key + '">' +
        btn('key', t('drm_parse')) + '</button>' +
        '</div>';
      return UI.cardHTML(t('drm_step1'), t('drm_tickets_hint'),
        UI.groupRowHTML('file', 'tickets.txt', t('drm_tickets_parse_hint'), ctl), 'file');
    }

    function infoCard(info) {
      var body = info
        ? UI.metaRowHTML('AppID', String(info.appid)) + UI.metaRowHTML('SteamID', String(info.steam_id))
        : '<div class="muted small">-</div>';
      return UI.cardHTML(t('drm_info_title'), '', body, 'info');
    }

    function gbeTab() {
      var exeCtl = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state.gbeExePath) + '" placeholder=".exe" />' +
        '<button type="button" class="btn" data-act="drm-pick-exe">' + btn('folder', t('drm_browse')) + '</button>' +
        '</div>';
      var dlcCtl = textInput('drmGbeDlc', state.gbeDlc, '123,456,789', 'style="width:100%"');
      var authBtn = '<div class="mt-12"><button type="button" class="btn btn-accent" data-act="drm-auth" data-value="gbe"' +
        (!R.gbeInfo || !state.gbeExePath || R.gbeBusy ? ' disabled' : '') + ' style="width:100%;height:40px">' +
        (R.gbeBusy ? spinIcon(16) : ICON('shield', 16)) +
        '<span>' + esc(R.gbeBusy ? t('processing') : t('drm_auth_btn_gbe')) + '</span></button></div>';
      return grid2(sourceCard('gbe') + infoCard(R.gbeInfo)) +
        UI.cardHTML(t('drm_step2_gbe'), '',
          UI.groupRowHTML('folder', t('drm_gbe_exe'), t('drm_gbe_exe_hint'), exeCtl) +
          UI.groupRowHTML('package', t('drm_dlcs'), t('drm_dlcs_hint'), dlcCtl) + authBtn, 'shield') +
        UI.logHTML(R.logs.gbe, LOGS.gbe);
    }

    function glTab() {
      var dlcCtl = textInput('drmGlDlc', state.glDlc, '123,456,789', 'style="width:100%"');
      var authBtn = '<div class="mt-12"><button type="button" class="btn btn-accent" data-act="drm-auth" data-value="gl"' +
        (!R.glInfo || R.glBusy ? ' disabled' : '') + ' style="width:100%;height:40px">' +
        (R.glBusy ? spinIcon(16) : ICON('shield', 16)) +
        '<span>' + esc(R.glBusy ? t('processing') : t('drm_auth_btn_gl')) + '</span></button></div>';
      return grid2(sourceCard('gl') + infoCard(R.glInfo)) +
        UI.cardHTML(t('drm_step2_gl'), t('drm_gl_desc'),
          UI.groupRowHTML('package', t('drm_dlcs'), t('drm_dlcs_hint'), dlcCtl) + authBtn, 'info') +
        UI.logHTML(R.logs.gl, LOGS.gl);
    }

    function ostTab() {
      var authBtn = '<button type="button" class="btn btn-accent" data-act="drm-auth" data-value="ost"' +
        (!R.ostInfo || R.ostBusy ? ' disabled' : '') + ' style="width:100%;height:40px">' +
        (R.ostBusy ? spinIcon(16) : ICON('shield', 16)) +
        '<span>' + esc(R.ostBusy ? t('processing') : t('drm_auth_btn_ost')) + '</span></button>';
      return grid2(sourceCard('ost') + infoCard(R.ostInfo)) +
        UI.cardHTML(t('drm_step2_ost'), t('drm_ost_desc'), authBtn, 'info') +
        UI.logHTML(R.logs.ost, LOGS.ost);
    }

    function toolboxTab() {
      var body = '<div class="row gap-12" style="width:100%">' +
        '<div class="grow">' +
        '<div class="small">' + esc(t('drm_fix_e0')) + '</div>' +
        '<div class="tiny muted mt-8">' + esc(R.e0Info ? t('drm_fix_e0_hint') : t('drm_tip_parse_first')) + '</div>' +
        '</div>' +
        '<button type="button" class="btn" data-act="drm-fix-e0"' + (R.e0Info ? '' : ' disabled') + '>' +
        btn('alert', t('drm_fix_e0')) + '</button>' +
        '</div>';
      return UI.cardHTML(t('drm_toolbox'), '', body, 'wrench') +
        UI.logHTML(R.logs.extractor, LOGS.extractor);
    }

    function tabBody() {
      switch (state.tab) {
        case 'gbe': return gbeTab();
        case 'gl': return glTab();
        case 'ost': return ostTab();
        case 'extractor': return toolboxTab();
        default: return plainTab();
      }
    }

    /* 只重绘标签页内容（保留 #content 滚动位置） */
    function patch() {
      var box = $('#drmBody', root);
      if (!box) return;
      box.innerHTML = tabBody();
      FI.ui.popIn(box);
      UI.bind(box);
    }

    function render() {
      ensureEvents();
      return '<div class="view-head"><h1>' + esc(t('drm_page_title')) + '</h1>' +
        '<span class="sub">' + esc(t('drm_page_desc')) + '</span></div>' +
        '<div class="mb-16">' + tabsHTML() + '</div>' +
        '<div id="drmBody">' + tabBody() + '</div>';
    }

    /* ---------- 明文授权：提取 / 取消 / 导入 / 打开目录 ---------- */
    function openFolder(path) {
      if (!path) return;
      B().call('OpenDenuvoPath', path).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function cancelExtract() {
      B().call('CancelDenuvoExtract').then(function () {
        log('denuvo', '⏹ ' + t('drm_plain_cancel'));
      }).catch(function (err) {
        log('denuvo', '❌ ' + errText(err), 'error');
      }).then(patch);
    }

    function refreshLua(appidRaw) {
      var raw = String(appidRaw != null ? appidRaw : state.plainAppid).trim();
      if (!/^\d+$/.test(raw)) {
        R.importStatus = { kind: 'warning', title: t('drm_tip_valid_appid') };
        patch();
        return;
      }
      B().call('GetDenuvoLuaStatus', Number(raw)).then(function (m) {
        R.luaManifest = m || null;
        R.luaAppid = raw;
      }).catch(function (err) {
        R.luaManifest = { status: 'read_failed', path: '', has_legacy: false, message: errText(err) };
        R.luaAppid = raw;
      }).then(patch);
    }

    function runExtract() {
      var raw = String(state.plainAppid || '').trim();
      if (!/^\d+$/.test(raw)) {
        log('denuvo', '⚠ ' + t('drm_tip_valid_appid'), 'warning');
        R.extractStatus = { kind: 'warning', title: t('drm_tip_valid_appid') };
        patch();
        return;
      }
      R.extracting = true;
      R.extractStatus = { kind: 'busy', title: t('drm_plain_extracting') };
      log('denuvo', '🔄 ' + t('drm_plain_start_extract') + ' ' + raw + ' ...');
      patch();

      B().call('ExtractDenuvoTicket', Number(raw)).then(function (res) {
        res = res || {};
        if (res.cancelled) {
          R.extractStatus = { kind: 'info', title: t('drm_plain_cancelled') };
          log('denuvo', '⏹ ' + t('drm_plain_cancelled'));
        } else if (res.success) {
          if (res.appid) { state.plainAppid = String(res.appid); save(); }
          if (res.path) { state.ticketsPath = res.path; save(); }
          var name = res.game_name || t('drm_plain_unknown_game');
          R.extractStatus = {
            kind: 'success',
            title: t('drm_plain_status_ok'),
            message: name + ' · ' + t('drm_plain_ticket_size') + ': AppTicket ' + res.app_ticket_len +
              'B / ETicket ' + res.eticket_len + 'B · SteamID ' + res.steam_id,
            detail: res.path
          };
          log('denuvo', '✅ ' + t('drm_plain_status_ok') + ': AppID ' + res.appid + ', SteamID ' + res.steam_id, 'success');
          if (res.path) log('denuvo', '   ' + res.path);
          refreshLua(String(res.appid || raw));
        } else {
          R.extractStatus = { kind: 'error', title: t('drm_plain_status_failed'), message: res.message };
          log('denuvo', '❌ ' + (res.message || ''), 'error');
        }
      }).catch(function (err) {
        R.extractStatus = { kind: 'error', title: t('drm_plain_status_failed'), message: errText(err) };
        log('denuvo', '❌ ' + errText(err), 'error');
      }).then(function () {
        R.extracting = false;
        patch();
      });
    }

    function pickTickets() {
      B().call('PickDenuvoTicketsFile').then(function (path) {
        if (!path) return;
        state.ticketsPath = path;
        save();
        R.importStatus = null;
        R.lastImport = null;
        R.legacyConfirm = null;
        patch();
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function runImport(path, removeLegacy) {
      if (R.importing) return;
      var target = String(path || '').trim();
      if (!target) {
        R.importStatus = { kind: 'warning', title: t('drm_plain_tickets_placeholder') };
        patch();
        return;
      }
      R.importing = true;
      R.legacyConfirm = null;
      R.importStatus = { kind: 'busy', title: t('drm_plain_importing') };
      log('denuvo', '🔄 ' + t('drm_plain_start_import') + ': ' + target);
      patch();

      B().call('ImportDenuvoTicket', target, !!removeLegacy).then(function (res) {
        res = res || {};
        if (res.appid) { state.plainAppid = String(res.appid); save(); }

        /* 需要二次确认（存在旧版 Lua 清单） */
        if (res.need_confirm_legacy) {
          R.legacyConfirm = { path: target, message: res.message || '' };
          R.importStatus = { kind: 'warning', title: t('drm_plain_legacy_title'), message: res.message };
          log('denuvo', '⚠ ' + t('drm_plain_legacy_title'), 'warning');
          return;
        }

        if (res.success) {
          R.lastImport = res;
          R.importStatus = {
            kind: res.warning ? 'warning' : 'success',
            title: t('drm_plain_status_ok'),
            message: res.warning || ('AppTicket ' + res.app_ticket_len + 'B / ETicket ' + res.eticket_len +
              'B · SteamID ' + res.steam_id + ' · ' + t('drm_plain_import_done_hint')),
            detail: 'HKCU\\' + res.registry_path
          };
          log('denuvo', '✅ ' + t('drm_plain_status_ok') + ': AppID ' + res.appid + ', SteamID ' + res.steam_id, 'success');
          log('denuvo', '   HKCU\\' + res.registry_path);
          if (res.warning) log('denuvo', '⚠ ' + res.warning, 'warning');
          refreshLua(String(res.appid || state.plainAppid));
        } else {
          R.lastImport = null;
          R.importStatus = {
            kind: 'error',
            title: t('drm_plain_status_failed'),
            message: res.message,
            detail: res.lua_path
          };
          log('denuvo', '❌ ' + (res.message || ''), 'error');
        }
      }).catch(function (err) {
        R.importStatus = { kind: 'error', title: t('drm_plain_status_failed'), message: errText(err) };
        log('denuvo', '❌ ' + errText(err), 'error');
      }).then(function () {
        R.importing = false;
        patch();
      });
    }

    /* ---------- 授权源：选择 + 解析 ---------- */
    function parseTickets(key, path) {
      var s = SRC[key];
      if (!path) {
        log(s.log, '⚠ ' + t('drm_tip_select_tickets'), 'warning');
        patch();
        return;
      }
      B().call('ParseTicketsTxt', path).then(function (info) {
        if (!info) throw new Error('null');
        R[s.info] = info;
        R.e0Info = info;
        log(s.log, '✅ ' + t('drm_parse') + ': AppID ' + info.appid + ', SteamID ' + info.steam_id, 'success');
      }).catch(function (err) {
        R[s.info] = null;
        log(s.log, '❌ ' + t('drm_parse_failed') + ': ' + errText(err), 'error');
      }).then(patch);
    }

    function pickAndParse(key) {
      var s = SRC[key];
      B().call('PickDenuvoTicketsFile').then(function (path) {
        if (!path) return;
        state[s.path] = path;
        save();
        R[s.info] = null;
        patch();
        parseTickets(key, path);
      }).catch(function (err) {
        log(s.log, '❌ ' + errText(err), 'error');
        patch();
      });
    }

    function pickExe() {
      B().call('SelectGameExecutable').then(function (p) {
        if (!p) return;
        state.gbeExePath = p;
        save();
        patch();
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    /* ---------- 授权 ---------- */
    function authorize(kind) {
      var b = B();
      if (kind === 'gbe') {
        if (!R.gbeInfo) { log('gbe', '⚠ ' + t('drm_tip_parse_first'), 'warning'); patch(); return; }
        if (!state.gbeExePath) { log('gbe', '⚠ ' + t('drm_gbe_exe'), 'warning'); patch(); return; }
        R.gbeBusy = true;
        patch();
        b.call('AuthorizeGbeMode', R.gbeInfo, state.gbeExePath, state.gbeDlc).then(function (res) {
          log('gbe', res.message || '', res.success ? 'success' : 'error');
        }).catch(function (err) {
          log('gbe', '❌ ' + t('drm_auth_failed') + ': ' + errText(err), 'error');
        }).then(function () { R.gbeBusy = false; patch(); });
      } else if (kind === 'gl') {
        if (!R.glInfo) { log('gl', '⚠ ' + t('drm_tip_parse_first'), 'warning'); patch(); return; }
        R.glBusy = true;
        patch();
        b.call('AuthorizeGlMode', R.glInfo, state.glDlc).then(function (res) {
          log('gl', res.message || '', res.success ? 'success' : 'error');
        }).catch(function (err) {
          log('gl', '❌ ' + t('drm_auth_failed') + ': ' + errText(err), 'error');
        }).then(function () { R.glBusy = false; patch(); });
      } else if (kind === 'ost') {
        if (!R.ostInfo) { log('ost', '⚠ ' + t('drm_tip_parse_first'), 'warning'); patch(); return; }
        R.ostBusy = true;
        patch();
        b.call('AuthorizeOstMode', R.ostInfo).then(function (res) {
          log('ost', res.message || '', res.success ? 'success' : 'error');
        }).catch(function (err) {
          log('ost', '❌ ' + t('drm_auth_failed') + ': ' + errText(err), 'error');
        }).then(function () { R.ostBusy = false; patch(); });
      }
    }

    /* ---------- 工具箱：E0 修复 ---------- */
    function fixE0() {
      if (!R.e0Info) { log('extractor', '⚠ ' + t('drm_tip_parse_first'), 'warning'); patch(); return; }
      B().call('FixE0Error', R.e0Info.appid, R.e0Info.steam_id).then(function (res) {
        log('extractor', res.message || '', res.success ? 'success' : 'error');
      }).catch(function (err) {
        log('extractor', '❌ ' + errText(err), 'error');
      }).then(patch);
    }

    /* ---------- 事件：drm:log（按 page 分流到各标签页日志） ---------- */
    function ensureEvents() {
      if (R.bound || !FI.backend) return;
      R.bound = true;
      FI.backend.on('drm:log', function (data) {
        if (!data) return;
        var key = data.page;
        if (!R.logs[key]) return;
        log(key, data.message);
        patch();
      });
    }

    /* 拖入 tickets.txt：主程序把后端事件转成 document 上的 fi:tickets-dropped */
    document.addEventListener('fi:tickets-dropped', function (e) {
      var path = e.detail && e.detail.path;
      if (!path) return;
      state.tab = 'plain';
      state.ticketsPath = path;
      save();
      R.lastImport = null;
      R.importStatus = null;
      R.legacyConfirm = null;
      log('denuvo', '📥 ' + path);
      patch();
      runImport(path, false);
    });

    /* ---------- 输入 / 标签页 / 动作 ---------- */
    root.addEventListener('input', function (e) {
      var id = e.target.id;
      if (id === 'drmPlainAppid') { state.plainAppid = e.target.value; save(); }
      else if (id === 'drmGbeDlc') { state.gbeDlc = e.target.value; save(); }
      else if (id === 'drmGlDlc') { state.glDlc = e.target.value; save(); }
    });

    root.addEventListener('fi:tab', function (e) {
      if (e.detail.group !== 'drmTab') return;
      state.tab = e.detail.value;
      save();
      patch();
    });

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'drm-extract': runExtract(); break;
        case 'drm-cancel-extract': cancelExtract(); break;
        case 'drm-pick-tickets': pickTickets(); break;
        case 'drm-import': runImport(state.ticketsPath, false); break;
        case 'drm-legacy-confirm': if (R.legacyConfirm) runImport(R.legacyConfirm.path, true); break;
        case 'drm-legacy-cancel': R.legacyConfirm = null; patch(); break;
        case 'drm-open-folder': openFolder(state.ticketsPath); break;
        case 'drm-lua-check': refreshLua(); break;
        case 'drm-src-parse': pickAndParse(d.value); break;
        case 'drm-pick-exe': pickExe(); break;
        case 'drm-auth': authorize(d.value); break;
        case 'drm-fix-e0': fixE0(); break;
        case 'clear-log':
          Object.keys(LOGS).forEach(function (k) {
            if (LOGS[k] === d.log) R.logs[k].length = 0;
          });
          break;
      }
    });

    FI.router.register('drm', { render: render });
  })();

  /* =========================================================
     Steamless（SteamlessPage：Steamless / GBE / Steam Loader）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-steamless');
    var LOG_ID = 'steamlessLog';

    var state = normalize({
      mode: 'steamless',              // steamless | gbe | steam_loader
      exePath: '', outputPath: '', launchPath: '',
      keepBind: false, zeroDosStub: false, noRealign: false, recalcChecksum: false,
      dumpPayload: false, dumpDrmp: false, experimental: false, stripDsstext: false,
      gbePath: '', appId: '', gbeMode: 'emu', useExperimental: false,
      useLocalSave: false, localSavePath: 'steam_settings/saves', generateInterfaces: false,
      steamLoaderPath: '', targetDll: 'winmm.dll', bypassMode: 'all'
    }, 'steamless.state');
    function save() { FI.store.setData('steamless.state', state); }

    var R = {
      busy: false, launching: false, gbeBusy: false, loaderBusy: false,
      goldbergAvailable: null, loaderAvailable: null,
      detectedApis: [], logs: [], bound: false, probed: false
    };

    /* 复选框 id → state 键 */
    var CHECK_MAP = {
      ssKeepBind: 'keepBind',
      ssZeroDosStub: 'zeroDosStub',
      ssNoRealign: 'noRealign',
      ssRecalcChecksum: 'recalcChecksum',
      ssDumpPayload: 'dumpPayload',
      ssDumpDrmp: 'dumpDrmp',
      ssExperimental: 'experimental',
      ssStripDsstext: 'stripDsstext',
      gbeUseExperimental: 'useExperimental',
      gbeUseLocalSave: 'useLocalSave',
      gbeGenerateInterfaces: 'generateInterfaces'
    };

    function log(msg, level) {
      addLog(R.logs, LOG_ID, msg, level, 800);
    }

    function B() { return FI.backend; }

    /* 首次进入探测 Goldberg / Steam Loader 是否可用（对齐 React useEffect） */
    function probe() {
      if (R.probed || !FI.backend) return;
      R.probed = true;
      B().call('GoldbergAvailable').then(function (v) { R.goldbergAvailable = !!v; patch(); })
        .catch(function () { R.goldbergAvailable = false; patch(); });
      B().call('SteamLoaderAvailable').then(function (v) { R.loaderAvailable = !!v; patch(); })
        .catch(function () { R.loaderAvailable = false; patch(); });
    }

    function tabsHTML() {
      return UI.tabsHTML('ssMode', [
        { value: 'steamless', label: t('mode_steamless') },
        { value: 'gbe', label: t('mode_gbe') },
        { value: 'steam_loader', label: t('mode_steam_loader') }
      ], state.mode);
    }

    /* Steamless 模式 */
    function steamlessBody() {
      var exeCtl = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state.exePath) + '" placeholder="' +
        esc(t('steamless_exe_placeholder')) + '" />' +
        '<button type="button" class="btn" data-act="ss-pick-exe">' + esc(t('browse')) + '</button></div>';
      var outCtl = textInput('ssOutputPath', state.outputPath, t('steamless_output_placeholder'), 'style="width:100%"');

      var checks = '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:10px 24px">' +
        UI.checkHTML({ label: t('opt_keep_bind'), on: state.keepBind, id: 'ssKeepBind' }) +
        UI.checkHTML({ label: t('opt_zero_dosstub'), on: state.zeroDosStub, id: 'ssZeroDosStub' }) +
        UI.checkHTML({ label: t('opt_no_realign'), on: state.noRealign, id: 'ssNoRealign' }) +
        UI.checkHTML({ label: t('opt_recalc_checksum'), on: state.recalcChecksum, id: 'ssRecalcChecksum' }) +
        UI.checkHTML({ label: t('opt_dump_payload'), on: state.dumpPayload, id: 'ssDumpPayload' }) +
        UI.checkHTML({ label: t('opt_dump_drmp'), on: state.dumpDrmp, id: 'ssDumpDrmp' }) +
        UI.checkHTML({ label: t('opt_experimental'), on: state.experimental, id: 'ssExperimental' }) +
        UI.checkHTML({ label: t('opt_strip_dsstext'), on: state.stripDsstext, id: 'ssStripDsstext' }) +
        '</div>';

      var launchCtl = '<div class="row gap-8" style="width:100%">' +
        textInput('ssLaunchPath', state.launchPath, t('steamless_exe_placeholder'), 'style="flex:1;min-width:0"') +
        '<button type="button" class="btn" data-act="ss-pick-launch">' + esc(t('browse')) + '</button></div>';

      return UI.cardHTML(t('steamless_step1'), '',
        UI.groupRowHTML('folder', t('steamless_exe'), t('steamless_exe_hint'), exeCtl) +
        UI.groupRowHTML('save', t('steamless_output'), t('steamless_output_hint'), outCtl), 'folder') +
        UI.cardHTML(t('steamless_step2'), t('steamless_opts_hint'), checks, 'settings') +
        '<button type="button" class="btn btn-accent mb-16" data-act="ss-unpack"' +
        (!state.exePath || R.busy ? ' disabled' : '') + ' style="width:100%;height:42px">' +
        (R.busy ? spinIcon(16) : ICON('shield', 16)) +
        '<span>' + esc(R.busy ? t('steamless_unpacking') : t('steamless_unpack_btn')) + '</span></button>' +
        UI.cardHTML(t('steamless_step3'), '',
          UI.groupRowHTML('file', t('steamless_launch_file'), t('steamless_launch_hint'), launchCtl) +
          '<div class="mt-12"><button type="button" class="btn" data-act="ss-launch"' +
          (!state.launchPath || R.launching ? ' disabled' : '') + ' style="width:100%;height:38px">' +
          (R.launching ? spinIcon(15) : ICON('play', 15)) +
          '<span>' + esc(R.launching ? t('steamless_launching') : t('steamless_launch_btn')) + '</span></button></div>',
          'play') +
        UI.logHTML(R.logs, LOG_ID);
    }

    /* GBE 模式 */
    function gbeBody() {
      var pathCtl = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state.gbePath) + '" placeholder="' +
        esc(t('gbe_game_path_placeholder')) + '" />' +
        '<button type="button" class="btn" data-act="ss-pick-gbe">' + esc(t('browse')) + '</button></div>';

      var apiChips = R.detectedApis.length
        ? '<div class="row gap-8 mt-8" style="flex-wrap:wrap"><span class="muted tiny">' + esc(t('gbe_detected')) + ':</span>' +
          R.detectedApis.map(function (a) {
            return '<span class="badge accent">' + esc(a) + '</span>';
          }).join('') + '</div>'
        : '';

      var modeSeg = '<div class="row gap-8">' +
        '<button type="button" class="btn' + (state.gbeMode === 'emu' ? ' btn-accent' : '') + '" data-act="ss-gbe-mode" data-value="emu">' +
        esc(t('gbe_mode_emu')) + '</button>' +
        '<button type="button" class="btn' + (state.gbeMode === 'lite' ? ' btn-accent' : '') + '" data-act="ss-gbe-mode" data-value="lite">' +
        esc(t('gbe_mode_lite')) + '</button></div>';

      var emuFields = state.gbeMode === 'emu'
        ? UI.groupRowHTML('package', t('gbe_appid'), t('gbe_appid_hint'),
            textInput('gbeAppId', state.appId, t('gbe_appid_placeholder'), 'style="width:100%"')) +
          '<div class="mt-8" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:10px 24px">' +
          UI.checkHTML({ label: t('gbe_use_experimental'), on: state.useExperimental, id: 'gbeUseExperimental' }) +
          UI.checkHTML({ label: t('gbe_generate_interfaces'), on: state.generateInterfaces, id: 'gbeGenerateInterfaces' }) +
          UI.checkHTML({ label: t('gbe_use_local_save'), on: state.useLocalSave, id: 'gbeUseLocalSave' }) +
          '</div>' +
          (state.useLocalSave
            ? UI.groupRowHTML('save', t('gbe_local_save_path'), t('gbe_local_save_path_hint'),
                textInput('gbeLocalSavePath', state.localSavePath, 'steam_settings/saves', 'style="width:100%"'))
            : '')
        : '<div class="mt-8">' +
          UI.checkHTML({ label: t('gbe_use_experimental'), on: state.useExperimental, id: 'gbeUseExperimental' }) +
          '</div>';

      var warn = R.goldbergAvailable === false
        ? '<div class="tiny mt-8" style="color:var(--warning)">⚠ ' + esc(t('gbe_not_available')) +
          ' - resources/goldberg/</div>'
        : '';

      return UI.cardHTML(t('gbe_step1'), '',
        UI.groupRowHTML('folder', t('gbe_game_path'), t('gbe_game_path_hint'), pathCtl) + apiChips, 'folder') +
        UI.cardHTML(t('gbe_step2'), '',
          UI.groupRowHTML('gamepad', t('gbe_mode'), t('gbe_mode_hint'), modeSeg) + emuFields, 'gamepad') +
        '<button type="button" class="btn btn-accent mb-16" data-act="ss-apply-gbe"' +
        (!state.gbePath || R.gbeBusy || R.goldbergAvailable === false ? ' disabled' : '') +
        ' style="width:100%;height:42px">' +
        (R.gbeBusy ? spinIcon(16) : ICON('gamepad', 16)) +
        '<span>' + esc(R.gbeBusy ? t('gbe_applying') : t('gbe_apply_btn')) + '</span></button>' + warn +
        UI.cardHTML(t('gbe_info'), '',
          '<div class="small muted" style="line-height:1.8">' +
          '<div>' + esc(t('gbe_info_desc1')) + '</div>' +
          '<div>' + esc(t('gbe_info_desc2')) + '</div>' +
          '<div>' + esc(t('gbe_info_desc3')) + '</div></div>', 'info') +
        UI.logHTML(R.logs, LOG_ID);
    }

    /* Steam Loader 模式 */
    function loaderBody() {
      var pathCtl = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state.steamLoaderPath) + '" placeholder="' +
        esc(t('steam_loader_game_path_placeholder')) + '" />' +
        '<button type="button" class="btn" data-act="ss-pick-loader">' + esc(t('browse')) + '</button></div>';

      function dllBtn(name) {
        return '<button type="button" class="btn' + (state.targetDll === name ? ' btn-accent' : '') +
          '" data-act="ss-target-dll" data-value="' + name + '">' + name + '</button>';
      }
      function bypassBtn(mode, label) {
        return '<button type="button" class="btn' + (state.bypassMode === mode ? ' btn-accent' : '') +
          '" data-act="ss-bypass-mode" data-value="' + mode + '">' + esc(label) + '</button>';
      }

      var warn = R.loaderAvailable === false
        ? '<div class="tiny mt-8" style="color:var(--warning)">⚠ ' + esc(t('steam_loader_not_available')) +
          ' - resources/steam_loader/</div>'
        : '';

      return UI.cardHTML(t('steam_loader_step1'), '',
        UI.groupRowHTML('folder', t('steam_loader_game_path'), t('steam_loader_game_path_hint'), pathCtl), 'folder') +
        UI.cardHTML(t('steam_loader_step2'), '',
          UI.groupRowHTML('package', t('steam_loader_target_dll'), t('steam_loader_target_dll_hint'),
            '<div class="row gap-8">' + dllBtn('winmm.dll') + dllBtn('version.dll') + dllBtn('winhttp.dll') + '</div>') +
          UI.groupRowHTML('shield', t('steam_loader_bypass_mode'), t('steam_loader_bypass_mode_hint'),
            '<div class="row gap-8">' +
            bypassBtn('all', t('steam_loader_bypass_all')) +
            bypassBtn('loader_only', t('steam_loader_bypass_loader_only')) +
            '</div>'), 'shield') +
        '<button type="button" class="btn btn-accent mb-16" data-act="ss-apply-loader"' +
        (!state.steamLoaderPath || R.loaderBusy || R.loaderAvailable === false ? ' disabled' : '') +
        ' style="width:100%;height:42px">' +
        (R.loaderBusy ? spinIcon(16) : ICON('shield', 16)) +
        '<span>' + esc(R.loaderBusy ? t('steam_loader_applying') : t('steam_loader_apply_btn')) + '</span></button>' + warn +
        UI.cardHTML(t('steam_loader_info'), '',
          '<div class="small muted" style="line-height:1.8">' +
          '<div>' + esc(t('steam_loader_info_desc1')) + '</div>' +
          '<div>' + esc(t('steam_loader_info_desc2')) + '</div>' +
          '<div>' + esc(t('steam_loader_info_desc3')) + '</div></div>', 'info') +
        UI.logHTML(R.logs, LOG_ID);
    }

    function tabBody() {
      if (state.mode === 'gbe') return gbeBody();
      if (state.mode === 'steam_loader') return loaderBody();
      return steamlessBody();
    }

    function patch() {
      var box = $('#ssBody', root);
      if (!box) return;
      box.innerHTML = tabBody();
      FI.ui.popIn(box);
      UI.bind(box);
    }

    function render() {
      ensureEvents();
      probe();
      return '<div class="view-head"><h1>' + esc(t('steamless_page_title')) + '</h1>' +
        '<span class="sub">' + esc(t('steamless_desc')) + '</span></div>' +
        '<div class="mb-16">' + tabsHTML() + '</div>' +
        '<div id="ssBody">' + tabBody() + '</div>';
    }

    /* ---------- 动作 ---------- */
    function pickExe() {
      B().call('SelectGameExecutable').then(function (p) {
        if (!p) return;
        state.exePath = p;
        if (!state.launchPath) state.launchPath = p;
        save();
        patch();
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function pickLaunch() {
      B().call('SelectGameExecutable').then(function (p) {
        if (!p) return;
        state.launchPath = p;
        save();
        patch();
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function pickGbe() {
      B().call('SelectGameExecutable').then(function (p) {
        if (!p) return;
        state.gbePath = p;
        save();
        patch();
        /* 选择后检测 steam_api DLL（对齐 React useEffect） */
        B().call('DetectSteamApiDll', p).then(function (apis) {
          R.detectedApis = apis || [];
          if (R.detectedApis.length) {
            log(t('gbe_detected_apis') + ': ' + R.detectedApis.join(', '));
          }
          patch();
        }).catch(function () { /* 检测失败忽略 */ });
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function pickLoader() {
      B().call('SelectGameExecutable').then(function (p) {
        if (!p) return;
        state.steamLoaderPath = p;
        save();
        patch();
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function doUnpack() {
      if (!state.exePath) { log('⚠ ' + t('steamless_tip_select_exe'), 'warning'); patch(); return; }
      R.busy = true;
      log('🔄 ' + t('steamless_unpacking') + ' ' + state.exePath);
      patch();
      B().call('SteamlessUnpack', {
        file_path: state.exePath,
        output_path: state.outputPath,
        keep_bind: state.keepBind,
        zero_dos_stub: state.zeroDosStub,
        no_realign: state.noRealign,
        recalc_checksum: state.recalcChecksum,
        dump_payload: state.dumpPayload,
        dump_drmp: state.dumpDrmp,
        experimental: state.experimental,
        strip_dsstext: state.stripDsstext
      }).then(function (res) {
        res = res || {};
        if (res.success) {
          log('✅ ' + t('steamless_success') + (res.variant ? ' [' + res.variant + ']' : ''), 'success');
          log(res.message || '');
          if (res.output_path) { state.launchPath = res.output_path; save(); }
        } else {
          log('❌ ' + t('steamless_failed') + ': ' + (res.message || ''), 'error');
        }
      }).catch(function (err) {
        log('❌ ' + t('steamless_failed') + ': ' + errText(err), 'error');
      }).then(function () {
        R.busy = false;
        patch();
      });
    }

    function doLaunch() {
      if (!state.launchPath) { log('⚠ ' + t('steamless_tip_unpack_first'), 'warning'); patch(); return; }
      R.launching = true;
      patch();
      B().call('SteamlessLaunch', state.launchPath).then(function (res) {
        res = res || {};
        log((res.success ? '▶ ' : '❌ ') + (res.message || ''), res.success ? 'success' : 'error');
      }).catch(function (err) {
        log('❌ ' + errText(err), 'error');
      }).then(function () {
        R.launching = false;
        patch();
      });
    }

    function doGbe() {
      if (!state.gbePath) { log('⚠ ' + t('gbe_tip_select_exe'), 'warning'); patch(); return; }
      if (R.goldbergAvailable === false) { log('❌ ' + t('gbe_not_available'), 'error'); patch(); return; }
      R.gbeBusy = true;
      log('🔄 ' + t('gbe_applying') + ' ...');
      patch();
      B().call('ApplyGoldbergBypass', {
        game_path: state.gbePath,
        app_id: String(state.appId || '').trim(),
        mode: state.gbeMode,
        use_experimental: state.useExperimental,
        use_local_save: state.useLocalSave,
        local_save_path: String(state.localSavePath || '').trim(),
        generate_interfaces: state.generateInterfaces
      }).then(function (res) {
        res = res || {};
        if (res.success) { log('✅ ' + t('gbe_success'), 'success'); log(res.message || ''); }
        else log('❌ ' + t('gbe_failed') + ': ' + (res.message || ''), 'error');
      }).catch(function (err) {
        log('❌ ' + t('gbe_failed') + ': ' + errText(err), 'error');
      }).then(function () {
        R.gbeBusy = false;
        patch();
      });
    }

    function doLoader() {
      if (!state.steamLoaderPath) { log('⚠ ' + t('steam_loader_tip_select_exe'), 'warning'); patch(); return; }
      if (R.loaderAvailable === false) { log('❌ ' + t('steam_loader_not_available'), 'error'); patch(); return; }
      R.loaderBusy = true;
      log('🔄 ' + t('steam_loader_applying') + ' ...');
      patch();
      B().call('ApplySteamLoader', {
        game_path: state.steamLoaderPath,
        target_dll: state.targetDll,
        bypass_mode: state.bypassMode,
        hook_time_n: []
      }).then(function (res) {
        res = res || {};
        if (res.success) { log('✅ ' + t('steam_loader_success'), 'success'); log(res.message || ''); }
        else log('❌ ' + t('steam_loader_failed') + ': ' + (res.message || ''), 'error');
      }).catch(function (err) {
        log('❌ ' + t('steam_loader_failed') + ': ' + errText(err), 'error');
      }).then(function () {
        R.loaderBusy = false;
        patch();
      });
    }

    /* ---------- 事件 ---------- */
    function ensureEvents() {
      if (R.bound || !FI.backend) return;
      R.bound = true;
      ['steamless:log', 'gbe:log', 'steam_loader:log'].forEach(function (name) {
        FI.backend.on(name, function (data) {
          log(String(data == null ? '' : data));
        });
      });
    }

    root.addEventListener('input', function (e) {
      var id = e.target.id;
      if (id === 'ssOutputPath') { state.outputPath = e.target.value; save(); }
      else if (id === 'ssLaunchPath') { state.launchPath = e.target.value; save(); }
      else if (id === 'gbeAppId') { state.appId = e.target.value; save(); }
      else if (id === 'gbeLocalSavePath') { state.localSavePath = e.target.value; save(); }
    });

    root.addEventListener('fi:check', function (e) {
      var id = e.detail.el && e.detail.el.id;
      var key = CHECK_MAP[id];
      if (!key) return;
      state[key] = e.detail.on;
      save();
      /* 勾选「本地存档」会切换路径输入行的显隐 */
      if (key === 'useLocalSave') patch();
    });

    root.addEventListener('fi:tab', function (e) {
      if (e.detail.group !== 'ssMode') return;
      state.mode = e.detail.value;
      save();
      patch();
    });

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'ss-pick-exe': pickExe(); break;
        case 'ss-pick-launch': pickLaunch(); break;
        case 'ss-pick-gbe': pickGbe(); break;
        case 'ss-pick-loader': pickLoader(); break;
        case 'ss-unpack': doUnpack(); break;
        case 'ss-launch': doLaunch(); break;
        case 'ss-gbe-mode':
          state.gbeMode = d.value === 'lite' ? 'lite' : 'emu';
          save(); patch();
          break;
        case 'ss-target-dll': state.targetDll = d.value; save(); patch(); break;
        case 'ss-bypass-mode': state.bypassMode = d.value; save(); patch(); break;
        case 'ss-apply-gbe': doGbe(); break;
        case 'ss-apply-loader': doLoader(); break;
        case 'clear-log':
          if (d.log === LOG_ID) R.logs.length = 0;
          break;
      }
    });

    FI.router.register('steamless', { render: render });
  })();

  /* =========================================================
     Uplay（UplayPage）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-uplay');
    var LOG_ID = 'uplayLog';

    var state = normalize({
      exePath: '', targetDll: '',
      username: 'Goldberg', userId: '', email: 'gold@berg',
      language: 'en-US', saveType: 0, savePath: 'SAVE_GAMES',
      dlcs: '', items: ''
    }, 'uplay.state');
    function save() { FI.store.setData('uplay.state', state); }

    var R = {
      commonTargets: [], detectedDlls: [],
      loaderAvailable: null,
      busy: false, logs: [], bound: false, probed: false
    };

    function log(msg, level) { addLog(R.logs, LOG_ID, msg, level, 500); }
    function B() { return FI.backend; }

    /* 首次进入：探测加载器 + 常见 DLL 名（对齐 React useEffect） */
    function probe() {
      if (R.probed || !FI.backend) return;
      R.probed = true;
      B().call('UplayLoaderAvailable').then(function (v) {
        R.loaderAvailable = !!v;
        if (!v) log('⚠ ' + t('uplay_loader_unavailable'), 'warning');
        patch();
      }).catch(function () { R.loaderAvailable = false; patch(); });
      B().call('UplayCommonTargets').then(function (list) {
        R.commonTargets = list || [];
        patch();
      }).catch(function () { /* ignore */ });
    }

    function dllChips() {
      var detected = R.detectedDlls.length
        ? '<div class="row gap-8 mt-8" style="flex-wrap:wrap"><span class="muted tiny">' + esc(t('uplay_detected')) + ':</span>' +
          R.detectedDlls.map(function (dll) {
            return '<button type="button" class="badge accent" style="cursor:pointer;border:0" data-act="up-target" data-value="' +
              esc(dll) + '">' + esc(dll) + '</button>';
          }).join('') + '</div>'
        : '';
      var common = R.commonTargets.length
        ? '<div class="row gap-8 mt-8" style="flex-wrap:wrap"><span class="muted tiny">' + esc(t('uplay_common_targets')) + ':</span>' +
          R.commonTargets.map(function (dll) {
            return '<button type="button" class="badge" style="cursor:pointer;border:0" data-act="up-target" data-value="' +
              esc(dll) + '">' + esc(dll) + '</button>';
          }).join('') + '</div>'
        : '';
      return detected + common;
    }

    function selectHTML(id, options, value) {
      return '<select class="text-input" id="' + id + '" style="width:100%">' +
        options.map(function (o) {
          var v = Array.isArray(o) ? o[0] : o.value;
          var label = Array.isArray(o) ? o[1] : o.label;
          return '<option value="' + esc(v) + '"' + (String(v) === String(value) ? ' selected' : '') + '>' +
            esc(label) + '</option>';
        }).join('') + '</select>';
    }

    function body() {
      var exeCtl = '<div class="row gap-8" style="width:100%">' +
        '<input class="text-input" style="flex:1;min-width:0" readonly value="' + esc(state.exePath) + '" placeholder="' +
        esc(t('uplay_exe_placeholder')) + '" />' +
        '<button type="button" class="btn" data-act="up-pick-exe">' + esc(t('browse')) + '</button></div>';

      var dllCtl = '<div style="width:100%">' +
        textInput('upTargetDll', state.targetDll, t('uplay_target_dll_placeholder'), 'style="width:100%"') +
        dllChips() + '</div>';

      var userCtl = textInput('upUsername', state.username, 'Goldberg', 'style="width:100%"');
      var idCtl = '<div class="row gap-8" style="width:100%">' +
        textInput('upUserId', state.userId, t('uplay_userid_placeholder'), 'style="flex:1;min-width:0"') +
        '<button type="button" class="btn" data-act="up-generate-id">' + esc(t('uplay_generate')) + '</button></div>';
      var emailCtl = textInput('upEmail', state.email, 'gold@berg', 'style="width:100%"');
      var langCtl = textInput('upLanguage', state.language, 'en-US', 'style="width:100%"');
      var saveTypeCtl = selectHTML('upSaveType', [
        { value: 0, label: t('uplay_save_type_0') },
        { value: 1, label: t('uplay_save_type_1') },
        { value: 2, label: t('uplay_save_type_2') }
      ], state.saveType);
      var savePathCtl = textInput('upSavePath', state.savePath, 'SAVE_GAMES', 'style="width:100%"');
      var dlcCtl = textInput('upDlcs', state.dlcs, t('uplay_dlcs_placeholder'), 'style="width:100%"');
      var itemCtl = textInput('upItems', state.items, t('uplay_items_placeholder'), 'style="width:100%"');

      var fields = '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(300px,1fr));gap:12px 20px">' +
        UI.groupRowHTML('user', t('uplay_username'), t('uplay_username_hint'), userCtl) +
        UI.groupRowHTML('shield', t('uplay_userid'), t('uplay_userid_hint'), idCtl) +
        UI.groupRowHTML('info', t('uplay_email'), t('uplay_email_hint'), emailCtl) +
        UI.groupRowHTML('globe', t('uplay_language'), t('uplay_language_hint'), langCtl) +
        UI.groupRowHTML('save', t('uplay_save_type'), t('uplay_save_type_hint'), saveTypeCtl) +
        UI.groupRowHTML('folder', t('uplay_save_path'), t('uplay_save_path_hint'), savePathCtl) +
        '</div>';

      var warn = R.loaderAvailable === false
        ? '<div class="tiny mt-8" style="color:var(--warning)">⚠ ' + esc(t('uplay_loader_unavailable')) + '</div>'
        : '';

      return UI.cardHTML(t('uplay_step1'), '',
        UI.groupRowHTML('folder', t('uplay_exe'), t('uplay_exe_hint'), exeCtl) +
        UI.groupRowHTML('gamepad', t('uplay_target_dll'), t('uplay_target_dll_hint'), dllCtl), 'folder') +
        UI.cardHTML(t('uplay_step2'), '',
          fields +
          '<div class="divider" style="margin:6px 0"></div>' +
          UI.groupRowHTML('package', t('uplay_dlcs'), t('uplay_dlcs_hint'), dlcCtl) +
          UI.groupRowHTML('package', t('uplay_items'), t('uplay_items_hint'), itemCtl), 'settings') +
        '<button type="button" class="btn btn-accent mb-16" data-act="up-apply"' +
        (!state.exePath || !state.targetDll || R.busy || R.loaderAvailable !== true ? ' disabled' : '') +
        ' style="width:100%;height:42px">' +
        (R.busy ? spinIcon(16) : ICON('shield', 16)) +
        '<span>' + esc(R.busy ? t('uplay_applying') : t('uplay_apply_btn')) + '</span></button>' + warn +
        UI.logHTML(R.logs, LOG_ID);
    }

    function patch() {
      var box = $('#upBody', root);
      if (!box) return;
      box.innerHTML = body();
      UI.bind(box);
    }

    function render() {
      ensureEvents();
      probe();
      return '<div class="view-head"><h1>' + esc(t('uplay_page_title')) + '</h1>' +
        '<span class="sub">' + esc(t('uplay_desc')) + '</span></div>' +
        '<div id="upBody">' + body() + '</div>';
    }

    function ensureEvents() {
      if (R.bound || !FI.backend) return;
      R.bound = true;
      FI.backend.on('uplay:log', function (data) { log(String(data == null ? '' : data)); });
    }

    function pickExe() {
      B().call('SelectGameExecutable').then(function (p) {
        if (!p) return;
        state.exePath = p;
        save();
        log(t('uplay_selected_exe') + ': ' + p);
        patch();
        /* 选择后检测游戏目录中的 Uplay DLL（对齐 React useEffect） */
        B().call('DetectUplayDll', p).then(function (dlls) {
          R.detectedDlls = dlls || [];
          if (R.detectedDlls.length && !state.targetDll) {
            state.targetDll = R.detectedDlls[0];
            save();
          }
          if (R.detectedDlls.length) log(t('uplay_detected_dlls') + ': ' + R.detectedDlls.join(', '));
          patch();
        }).catch(function () { /* ignore */ });
      }).catch(function (err) { UI.toast(errText(err), 'error'); });
    }

    function generateUUID() {
      return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, function (c) {
        var r = (Math.random() * 16) | 0;
        var v = c === 'x' ? r : (r & 0x3) | 0x8;
        return v.toString(16);
      });
    }

    function parseIds(input) {
      return String(input || '')
        .split(/[,\s]+/)
        .map(function (s) { return parseInt(s.trim(), 10); })
        .filter(function (n) { return !isNaN(n) && n > 0; });
    }

    function doApply() {
      if (!state.exePath) { log('⚠ ' + t('uplay_tip_select_exe'), 'warning'); patch(); return; }
      if (!state.targetDll) { log('⚠ ' + t('uplay_tip_select_dll'), 'warning'); patch(); return; }
      if (R.loaderAvailable !== true) { log('❌ ' + t('uplay_loader_unavailable'), 'error'); patch(); return; }

      R.busy = true;
      log('🔄 ' + t('uplay_applying') + ' ...');
      patch();

      var finalUserId = String(state.userId || '').trim() || generateUUID();
      B().call('ApplyUplayBypass', {
        game_exe_path: state.exePath,
        target_dll: state.targetDll,
        username: String(state.username || '').trim() || 'Goldberg',
        user_id: finalUserId,
        email: String(state.email || '').trim() || 'gold@berg',
        language: String(state.language || '').trim() || 'en-US',
        save_type: Number(state.saveType) || 0,
        save_path: String(state.savePath || '').trim() || 'SAVE_GAMES',
        dlcs: parseIds(state.dlcs),
        items: parseIds(state.items)
      }).then(function (res) {
        res = res || {};
        if (res.success) { log('✅ ' + t('uplay_success'), 'success'); log(res.message || ''); }
        else log('❌ ' + t('uplay_failed') + ': ' + (res.message || ''), 'error');
      }).catch(function (err) {
        log('❌ ' + t('uplay_failed') + ': ' + errText(err), 'error');
      }).then(function () {
        R.busy = false;
        patch();
      });
    }

    root.addEventListener('input', function (e) {
      var id = e.target.id;
      var map = {
        upTargetDll: 'targetDll', upUsername: 'username', upUserId: 'userId',
        upEmail: 'email', upLanguage: 'language', upSavePath: 'savePath',
        upDlcs: 'dlcs', upItems: 'items'
      };
      if (map[id]) { state[map[id]] = e.target.value; save(); }
    });

    root.addEventListener('change', function (e) {
      var id = e.target.id;
      if (id === 'upSaveType') { state.saveType = parseInt(e.target.value, 10) || 0; save(); }
    });

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'up-pick-exe': pickExe(); break;
        case 'up-target': state.targetDll = d.value; save(); patch(); break;
        case 'up-generate-id': state.userId = generateUUID(); save(); patch(); break;
        case 'up-apply': doApply(); break;
        case 'clear-log':
          if (d.log === LOG_ID) R.logs.length = 0;
          break;
      }
    });

    FI.router.register('uplay', { render: render });
  })();
})(window.FI = window.FI || {});
