/* ============================================================
   windows.js —— 全局对话框 + 三个独立窗口
   对应原 React 工程 AboutDialog / UpdateDialog / SteamAccountDialog /
   SponsorDialog / UnlockLogWindow / GetManifestLogWindow /
   KernelSelectWindow，全部对接真实后端绑定与事件。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc;
  var t = FI.t;
  var B = null; // FI.backend，init 时赋值

  var GITHUB_URL = 'https://github.com/zhouchentao666/Fluent-Install';
  var GITHUB_RELEASES_URL = GITHUB_URL + '/releases';
  var LANZOU_URL = 'https://wwazq.lanzoub.com/b00odsy2kd';

  var NO_SWITCH = '__no_switch__';

  /* ---------- 关于（GetAppVersion / GetBuildInfo） ---------- */
  function about() {
    var close = UI.dialog({
      title: '关于 FluentInstall', width: 460,
      body: '<div class="about-dlg">' +
        '<div class="row gap-16"><div class="about-logo lg">F</div>' +
        '<div class="grow"><div class="strong" style="font-size:1.05rem">FluentInstall</div>' +
        '<div class="muted small">版本 ' + esc(FI.data.version) + '</div></div></div>' +
        '<div class="detail-grid mt-12" id="aboutBuildInfo">' +
        '<div class="d-item"><div class="d-k">构建日期</div><div class="d-v mono">—</div></div>' +
        '<div class="d-item"><div class="d-k">Go 版本</div><div class="d-v mono">—</div></div>' +
        '</div>' +
        '<p class="muted small mt-12" style="line-height:1.7">FluentInstall 是一款现代化的 Steam 游戏管理工具，支持 SteamTools、OpenSteamTools 和 GreenLuma 等多种解锁工具。采用 Fluent Design 设计语言，提供流畅的用户体验。</p>' +
        '<div class="row gap-8 mt-12"><span class="muted tiny">© 2025 FluentInstall</span><span class="spacer"></span>' +
        '<button class="btn small" data-act="open-github">' + ICON('external', 13) + 'GitHub</button></div>' +
        '</div>',
      buttons: [{ text: t('confirm'), kind: 'btn-accent', onClick: function () { UI.closeDialog(); } }]
    });
    B.call('GetBuildInfo').then(function (info) {
      var box = $('#aboutBuildInfo');
      if (!box || !info) return;
      box.innerHTML =
        '<div class="d-item"><div class="d-k">构建日期</div><div class="d-v mono">' + esc(info.buildDate || '—') + '</div></div>' +
        '<div class="d-item"><div class="d-k">Go 版本</div><div class="d-v mono">' + esc(info.goVersion || '—') + '</div></div>';
    }).catch(function () { /* 保持占位 */ });
    return close;
  }

  /* ---------- 更新对话框（CheckForUpdate 结果） ---------- */
  function update(result) {
    var r = result || {};
    UI.dialog({
      title: t('update_available'), width: 440,
      body: '<div class="stack">' +
        '<div class="muted small" style="text-align:center">' + esc(t('update_available_desc')) + '</div>' +
        '<div class="detail-grid">' +
        '<div class="d-item"><div class="d-k">' + esc(t('current_version_label')) + '</div><div class="d-v mono">' + esc(r.current_version || FI.data.version) + '</div></div>' +
        '<div class="d-item"><div class="d-k">' + esc(t('latest_version_label')) + '</div><div class="d-v mono" style="color:var(--accent)">' + esc(r.latest_version || '') + '</div></div>' +
        '</div>' +
        '<div class="strong small">' + esc(t('update_notes')) + '</div>' +
        '<pre class="code-block" style="white-space:pre-wrap;max-height:160px;overflow:auto">' + esc(r.release_body || t('no_release_notes')) + '</pre>' +
        '</div>',
      buttons: [
        { text: t('download_github'), kind: 'btn-accent', onClick: function () { UI.closeDialog(); B.Browser.OpenURL(GITHUB_RELEASES_URL); } },
        { text: t('download_lanzou'), onClick: function () { UI.closeDialog(); B.Browser.OpenURL(LANZOU_URL); } },
        { text: t('cancel'), onClick: function () { UI.closeDialog(); } }
      ]
    });
  }

  /* ---------- 账号切换（RestartSteamOptionally） ---------- */
  var acct = { accounts: [], active: '', selected: NO_SWITCH, avatars: {}, notes: {}, modes: {}, loading: false, busy: false, editing: null };

  function loadAccounts() {
    acct.loading = true;
    return Promise.all([
      B.call('GetSteamAccounts'),
      B.app.GetAccountNotes ? B.call('GetAccountNotes') : Promise.resolve({}),
      B.app.GetAccountUnlockModes ? B.call('GetAccountUnlockModes') : Promise.resolve({})
    ]).then(function (rs) {
      var res = rs[0] || {};
      if (res.success) {
        acct.accounts = res.accounts || [];
        acct.active = res.active || '';
        acct.notes = rs[1] || {};
        acct.modes = rs[2] || {};
        acct.accounts.forEach(function (a) {
          if (a.steamid && !acct.avatars[a.steamid]) {
            B.call('GetSteamAvatarBase64', a.steamid).then(function (d) {
              if (d) { acct.avatars[a.steamid] = d; refreshAccountDialog(); }
            }).catch(function () { /* 头像失败忽略 */ });
          }
        });
      } else {
        UI.toast(res.message || t('read_account_failed'), 'error');
      }
    }).catch(function (err) {
      UI.toast(t('read_account_failed') + ': ' + String(err), 'error');
    }).then(function () {
      acct.loading = false;
      refreshAccountDialog();
    });
  }

  function accountRowHTML(a) {
    var isSel = acct.selected === a.account_name;
    var isActive = acct.active && a.account_name === acct.active;
    var avatar = acct.avatars[a.steamid];
    var note = acct.notes[a.account_name] || '';
    var editing = acct.editing === a.account_name;
    var avatarHTML = avatar
      ? '<img src="' + esc(avatar) + '" alt="" style="width:100%;height:100%;object-fit:cover" />'
      : esc((a.persona_name || a.account_name || '?').charAt(0).toUpperCase());
    var right = editing
      ? '<input class="text-input tiny" data-note-input="' + esc(a.account_name) + '" value="' + esc(note) + '" placeholder="' + esc(t('account_note')) + '" style="width:120px" />'
      : note
        ? '<button class="btn btn-text small" data-act="win-note-edit" data-id="' + esc(a.account_name) + '"><span class="ellipsis" style="max-width:100px;display:inline-block">' + esc(note) + '</span>' + ICON('edit', 12) + '</button>'
        : '<button class="btn btn-text small" data-act="win-note-edit" data-id="' + esc(a.account_name) + '">' + esc(t('add_note')) + '</button>';
    return '<button type="button" class="account-pick' + (isSel ? ' on' : '') + '" data-act="win-account-pick" data-value="' + esc(a.account_name) + '" style="width:100%;text-align:left">' +
      '<span class="account-avatar sm" style="overflow:hidden;display:flex;align-items:center;justify-content:center;background:var(--accent-soft)">' + avatarHTML + '</span>' +
      '<span class="grow" style="text-align:left;min-width:0"><span class="strong small">' + esc(a.persona_name || a.account_name) + '</span>' +
      (isActive ? '<span class="badge ok" style="margin-left:6px">' + esc(t('current_account')) + '</span>' : '') +
      '<span class="muted tiny" style="display:block">' + esc(a.account_name) + ' · ' + esc(a.remember_password ? t('auto_login') : t('manual_password')) + '</span></span>' +
      (isSel ? '<span class="acc-check">' + ICON('circleCheck', 16) + '</span>' : '') +
      '</button>' +
      '<div class="row" style="justify-content:flex-end;padding:0 12px 6px">' + right + '</div>';
  }

  function accountBodyHTML() {
    var noSel = acct.selected === NO_SWITCH;
    var rows = acct.accounts.map(accountRowHTML).join('');
    var unlockMode = noSel ? true : (acct.modes[acct.selected] != null ? acct.modes[acct.selected] : true);
    return '<div class="stack">' +
      '<div class="strong small">' + esc(t('select_account')) + '</div>' +
      '<div class="account-pick-list">' +
      '<button class="account-pick' + (noSel ? ' on' : '') + '" data-act="win-account-pick" data-value="' + NO_SWITCH + '" style="width:100%;text-align:left">' +
      ICON('restart', 16) +
      '<span class="grow" style="text-align:left"><span class="strong small">' + esc(t('no_switch_account')) + '</span>' +
      '<span class="muted tiny" style="display:block">' + esc(t('no_switch_account_desc')) + '</span></span>' +
      (noSel ? '<span class="acc-check">' + ICON('circleCheck', 16) + '</span>' : '') + '</button>' +
      rows +
      '</div>' +
      (!noSel && !acct.loading
        ? '<label class="check-row" data-check id="winUnlockMode">' +
          '<span class="check' + (unlockMode ? ' on' : '') + '">' + ICON('check', 12) + '</span>' +
          '<span class="c-label">' + esc(t('account_unlock_mode')) + '</span></label>'
        : '') +
      '</div>';
  }

  function refreshAccountDialog() {
    var body = $('#dialogBodyAccount');
    if (body) { body.innerHTML = accountBodyHTML(); FI.ui.popIn(body); }
  }

  function steamAccountDialog() {
    acct.selected = NO_SWITCH;
    acct.editing = null;
    var close = UI.dialog({
      title: t('restart_steam_title'), width: 520,
      body: '<div id="dialogBodyAccount"><div class="empty-state" style="padding:24px 0">' + esc(t('loading')) + '</div></div>',
      buttons: [
        { text: t('cancel'), onClick: function () { UI.closeDialog(); } },
        { text: t('restart_steam'), kind: 'btn-accent', onClick: function () { restartSteamOptionally(); } }
      ]
    });
    loadAccounts();
    return close;
  }

  function restartSteamOptionally() {
    if (acct.busy) return;
    acct.busy = true;
    var noSel = acct.selected === NO_SWITCH;
    var name = noSel ? '' : acct.selected;
    var unlockMode = noSel ? true : (acct.modes[acct.selected] != null ? acct.modes[acct.selected] : true);
    B.call('RestartSteamOptionally', name, unlockMode).then(function (res) {
      acct.busy = false;
      if (res && res.success) UI.closeDialog();
      UI.toast((res && res.message) || '', res && res.success ? 'success' : 'error');
    }).catch(function (err) {
      acct.busy = false;
      UI.toast(t('restart_steam') + ' ' + t('call_failed') + ': ' + String(err), 'error');
    });
  }

  /* ---------- 赞助对话框（GetDonateImageBase64） ---------- */
  var sponsorImgs = { wechat: '', alipay: '', loaded: false, loading: false };

  function loadSponsorImages() {
    if (sponsorImgs.loaded || sponsorImgs.loading) return;
    sponsorImgs.loading = true;
    Promise.all([
      B.call('GetDonateImageBase64', 'wechat'),
      B.call('GetDonateImageBase64', 'alipay')
    ]).then(function (rs) {
      sponsorImgs.wechat = rs[0] && rs[0].success ? rs[0].data : '';
      sponsorImgs.alipay = rs[1] && rs[1].success ? rs[1].data : '';
      sponsorImgs.loaded = true;
      sponsorImgs.loading = false;
      refreshSponsorImage();
    }).catch(function () {
      sponsorImgs.loading = false;
      refreshSponsorImage();
    });
  }

  function refreshSponsorImage() {
    var box = $('#sponsorImgBox');
    if (!box) return;
    var tab = box.dataset.tab || 'wechat';
    var img = tab === 'alipay' ? sponsorImgs.alipay : sponsorImgs.wechat;
    if (sponsorImgs.loading && !sponsorImgs.loaded) {
      box.innerHTML = '<div class="muted small" style="width:160px;height:160px;display:flex;align-items:center;justify-content:center">' + esc(t('loading')) + '</div>';
    } else if (img) {
      box.innerHTML = '<img src="' + esc(img) + '" alt="qr" style="width:160px;height:160px;object-fit:contain" draggable="false" />';
    } else {
      box.innerHTML = '<div class="muted small" style="width:160px;height:160px;display:flex;align-items:center;justify-content:center">' + ICON('image', 40) + '</div>';
    }
  }

  function sponsorDialog() {
    var tabs = [
      { value: 'wechat', label: '微信支付', desc: '打开微信扫一扫，支持开发者继续维护项目' },
      { value: 'alipay', label: '支付宝', desc: '打开支付宝扫一扫，支持开发者继续维护项目' },
      { value: 'donate', label: '赞助', desc: '微信/支付宝通用赞助 · 扫描二维码即可支持开发者' }
    ];
    var cur = 'wechat';
    function bodyHTML() {
      var x = tabs.filter(function (v) { return v.value === cur; })[0];
      return '<div class="stack">' +
        '<div class="tabs" data-tabs="sponsorTab">' + tabs.map(function (v) {
          return '<button type="button" class="tab-btn' + (v.value === cur ? ' on' : '') + '" data-tab="' + v.value + '">' + esc(v.label) + '</button>';
        }).join('') + '</div>' +
        '<div class="muted small" style="text-align:center">' + esc(x.desc) + '</div>' +
        '<div class="sponsor-qr-wrap"><div class="qr" id="sponsorImgBox" data-act="sponsor-open-qr" data-tab="' + esc(cur) + '" style="display:block;padding:8px;background:#fff"></div></div>' +
        '<div class="muted tiny" style="text-align:center">扫描二维码即可支持开发者 · 您的支持是我继续开发的动力 ♥</div>' +
        '<div class="muted tiny" style="text-align:center">' + esc(t('click_to_view_image')) + '</div>' +
        '<div class="row gap-8"><button class="btn grow" data-act="sponsor-copy">' + ICON('copy', 14) + '复制链接</button></div>' +
        '<div class="comm-block"><div class="tiny muted">' + esc(t('sponsor_free_tip')) + '</div>' +
        '<div class="tiny muted mt-8" style="line-height:1.6">' + esc(t('sponsor_free_desc')) + '</div>' +
        '<div class="row gap-8 mt-8">' +
        '<button class="btn grow" data-act="open-external-link" data-value="https://pan.xunlei.com/s/VP9HO_7ifFVhzah3X0sHq2lCA1?pwd=32bj#">' + ICON('link', 14) + esc(t('sponsor_xunlei_software')) + '</button>' +
        '<button class="btn grow" data-act="open-external-link" data-value="https://pan.xunlei.com/s/VP9HObi8Wlf-_ZTJooAoiDUEA1?pwd=3suk#">' + ICON('link', 14) + esc(t('sponsor_xunlei_patch')) + '</button>' +
        '</div></div>' +
        '<div class="comm-block"><div class="tiny muted">' + esc(t('comm_title')) + '</div>' +
        '<div class="row gap-8">' +
        '<button class="btn grow" data-act="open-external-link" data-value="https://pd.qq.com/s/fg1vd0v17">' + ICON('link', 14) + esc(t('comm_qq_channel')) + '</button>' +
        '<button class="btn grow" data-act="open-external-link" data-value="https://t.me/+vTrqXKpRJE9kNmVl">' + ICON('link', 14) + esc(t('comm_telegram')) + '</button>' +
        '</div>' +
        '<div class="row gap-8 mt-8">' +
        '<button class="btn grow" data-act="open-external-link" data-value="https://space.bilibili.com/3537117584034752">' + ICON('play', 14) + esc(t('bilibili')) + '</button>' +
        '<button class="btn grow" data-act="open-external-link" data-value="https://github.com/zhouchentao666/Fluent-Install">' + ICON('link', 14) + esc(t('github')) + '</button>' +
        '</div></div>' +
        '</div>';
    }
    var close = UI.dialog({ title: '支持开发者', width: 440, body: bodyHTML(), buttons: [{ text: t('cancel'), onClick: function () { UI.closeDialog(); } }] });
    var box = $('#dialogBox');
    if (box._sponsorTabHandler) box.removeEventListener('fi:tab', box._sponsorTabHandler);
    box._sponsorTabHandler = function (e) {
      if (e.detail.group !== 'sponsorTab') return;
      cur = e.detail.value;
      var body = $('.dialog-body', box);
      if (body) { body.innerHTML = bodyHTML(); FI.ui.popIn(body); }
      loadSponsorImages();
      refreshSponsorImage();
    };
    box.addEventListener('fi:tab', box._sponsorTabHandler);
    loadSponsorImages();
    /* DOM 就绪后填充图片 */
    setTimeout(refreshSponsorImage, 0);
    return close;
  }

  /* ---------- 独立窗口（?view=unlocklog / manifestlog / kernelselect） ---------- */
  var TASK_STATUS = { PENDING: 'pending', RUNNING: 'running', COMPLETED: 'completed', FAILED: 'failed', CANCELLED: 'cancelled' };
  function isTerminal(status) {
    return status === TASK_STATUS.COMPLETED || status === TASK_STATUS.FAILED || status === TASK_STATUS.CANCELLED;
  }

  function taskStatusLabel(status, kind) {
    var map = kind === 'unlock'
      ? { completed: '入库完成', failed: '入库失败', cancelled: '已取消', running: '入库中…', pending: '入库中…' }
      : { completed: '获取清单完成', failed: '获取清单失败', cancelled: '已取消', running: '获取清单中…', pending: '获取清单中…' };
    return map[status] || '';
  }

  /** 独立日志窗口：Get*Task 回填 + 事件流 + 轮询兜底 + 取消 + 自动关闭 */
  function logWindowBody(view, appid) {
    var kind = view === 'unlocklog' ? 'unlock' : 'manifest';
    var getTitle = kind === 'unlock' ? 'GetUnlockTask' : 'GetManifestTask';
    var cancelFn = kind === 'unlock' ? 'CancelUnlockTask' : 'CancelGetManifestTask';
    var logEvent = (kind === 'unlock' ? 'unlock-log-' : 'manifest-log-') + appid;
    var updEvent = kind === 'unlock' ? 'unlock-update' : 'manifest-update';

    var state = { task: null, logs: [], finished: false, closeTimer: null };
    var root = $('#windowRoot');

    function scheduleClose() {
      if (state.closeTimer) return;
      state.closeTimer = setTimeout(function () {
        B.Window.Close().catch(function () { /* ignore */ });
      }, 2000);
    }

    function bannerHTML() {
      if (!state.finished || !state.task) return '';
      var st = state.task.status;
      var clsName = st === TASK_STATUS.COMPLETED ? 'success' : st === TASK_STATUS.CANCELLED ? 'warning' : 'error';
      return '<div class="status-bar ' + clsName + '" style="margin:12px 16px">' +
        ICON(st === TASK_STATUS.COMPLETED ? 'circleCheck' : 'circleX', 15) +
        '<div class="grow"><div class="sb-title">' + esc(state.task.message || taskStatusLabel(st, kind)) + '</div></div></div>';
    }

    function footHTML() {
      return '<div class="sw-foot"><button class="btn" data-act="sw-cancel" ' + (state.finished ? 'disabled' : '') + '>' +
        ICON('close', 14) + (kind === 'unlock' ? '取消入库' : '取消获取') + '</button></div>';
    }

    function render() {
      if (!root) return;
      var title = (state.task && state.task.game_name) || (kind === 'unlock' ? '入库日志' : '获取清单日志');
      var sub = 'AppID ' + (appid || '—') + (state.task ? ' · ' + taskStatusLabel(state.task.status, kind) : '');
      root.innerHTML = '<div class="standalone-window">' +
        '<div class="sw-head"><span class="grow"><span class="strong">' + esc(title) + '</span>' +
        '<span class="muted tiny"> · ' + esc(sub) + '</span></span>' +
        '<button class="icon-btn" data-act="sw-close" title="关闭">' + ICON('close', 14) + '</button></div>' +
        bannerHTML() +
        '<pre class="sw-log">' + esc(state.logs.join('\n')) + '</pre>' +
        footHTML() +
        '</div>';
      var pre = $('.sw-log', root);
      if (pre) pre.scrollTop = pre.scrollHeight;
    }

    function applyTask(task) {
      if (!task) return;
      state.task = task;
      if (task.logs) state.logs = task.logs;
      if (isTerminal(task.status) && !state.finished) {
        state.finished = true;
        scheduleClose();
      }
      render();
    }

    render();
    if (!appid) return;

    /* 回填窗口打开前已产生的日志 */
    B.call(getTitle, appid).then(applyTask).catch(function () { /* ignore */ });

    /* 事件流 */
    B.on(logEvent, function (line) {
      if (line == null) return;
      state.logs.push(String(line));
      render();
    });
    B.on(updEvent, function (task) {
      if (!task || task.appid !== appid) return;
      applyTask(task);
    });

    /* 轮询兜底：事件丢失时窗口不至于卡在“进行中” */
    var poll = setInterval(function () {
      B.call(getTitle, appid).then(applyTask).catch(function () { /* ignore */ });
    }, 1500);
    root._cleanup = function () { clearInterval(poll); };
  }

  /** 内核选择窗口：?view=kernelselect&appid=..&kernels=st,ost,gl */
  function kernelWindowBody(appid) {
    var q = new URLSearchParams(location.search);
    var ORDER = ['steamtools', 'opensteamtools', 'greenluma'];
    var kernels = (q.get('kernels') || '').split(',').map(function (k) { return k.trim(); })
      .filter(function (k) { return ORDER.indexOf(k) !== -1; });
    var LABEL = { steamtools: 'SteamTools', opensteamtools: 'OpenSteamTools', greenluma: 'GreenLuma' };

    function renderList() {
      var root = $('#windowRoot');
      if (!root) return;
      root.innerHTML = '<div class="standalone-window">' +
        '<div class="sw-head"><span class="grow"><span class="strong">' + esc(t('select_kernel_title')) + '</span>' +
        '<span class="muted tiny"> · AppID ' + esc(appid || '—') + '</span></span>' +
        '<button class="icon-btn" data-act="sw-cancel" title="' + esc(t('cancel')) + '">' + ICON('close', 14) + '</button></div>' +
        '<div class="stack" style="padding:16px">' +
        '<div class="muted small">' + esc(t('select_kernel_desc')) + '</div>' +
        '<div class="muted tiny">' + esc(t('select_kernel_save')) + '</div>' +
        '<div class="stack-tight" id="kernelList">' +
        (kernels.length ? kernels.map(function (k) {
          return '<button class="kernel-opt" data-act="sw-kernel" data-value="' + esc(k) + '">' +
            '<span class="row gap-8">' + ICON('circleCheck', 15) + '<span class="strong small">' + esc(LABEL[k] || k) + '</span></span>' +
            '<span class="muted tiny mono">' + esc(k) + '</span></button>';
        }).join('') : '<div class="muted small">—</div>') +
        '</div></div>' +
        '<div class="sw-foot"><button class="btn" data-act="sw-cancel">' + ICON('close', 14) + esc(t('cancel')) + '</button></div>' +
        '</div>';
    }

    renderList();
  }

  /** URL 形如 ?view=unlocklog&appid=730 时渲染真正的独立窗口视图 */
  function renderStandaloneFromURL() {
    var q = new URLSearchParams(location.search);
    var view = q.get('view');
    if (!view) return false;
    var appid = q.get('appid') || '';
    var app = $('.app');
    if (app) app.style.display = 'none';
    var root = $('#windowRoot');
    if (!root) return false;
    root.style.display = 'block';
    document.title = view === 'kernelselect' ? t('select_kernel_title')
      : (view === 'manifestlog' ? '获取清单日志' : '入库日志');
    if (view === 'kernelselect') kernelWindowBody(appid);
    else logWindowBody(view === 'manifestlog' ? 'manifestlog' : 'unlocklog', appid);
    return true;
  }

  /** 非独立窗口时以对话框形式展示（对齐原 showStandalone） */
  function showStandalone(view, appid) {
    if (view === 'kernelselect') {
      UI.dialog({
        title: t('select_kernel_title'), width: 520,
        body: '<div class="stack"><div class="muted small">' + esc(t('select_kernel_desc')) + '</div></div>',
        buttons: [{ text: t('cancel'), onClick: function () { UI.closeDialog(); } }]
      });
      return;
    }
    UI.dialog({ title: view === 'unlocklog' ? '入库日志' : '获取清单日志', width: 620, body: '<pre class="code-block" style="max-height:320px;overflow:auto">…</pre>' });
  }

  function init() {
    B = FI.backend;
    var standalone = renderStandaloneFromURL();

    document.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'open-about': about(); break;
        case 'open-update': update(FI.data.updateResult); break;
        case 'open-account': steamAccountDialog(); break;
        case 'open-sponsor': sponsorDialog(); break;
    case 'open-external-link':
      if (d.value) B.Browser.OpenURL(d.value);
      break;
    case 'sponsor-open-qr': {
      var qrBox = document.getElementById('sponsorImgBox');
      var kind = qrBox && qrBox.dataset.tab === 'alipay' ? 'alipay' : 'wechat';
      var src = sponsorImgs[kind];
      if (!src) { UI.toast(t('loading'), 'warn'); break; }
      UI.dialog({
        title: kind === 'alipay' ? '支付宝收款码' : '微信收款码', width: 420,
        body: '<img src="' + esc(src) + '" alt="qr" style="display:block;width:100%;max-height:70vh;object-fit:contain;background:#fff" draggable="false" />',
        buttons: [{ text: t('cancel'), onClick: function () { UI.closeDialog(); } }]
      });
      break;
    }
        case 'open-github': B.Browser.OpenURL(GITHUB_URL); break;
        case 'view-unlock-log': showStandalone('unlocklog', d.id); break;
        case 'view-manifest-log': showStandalone('manifestlog', d.id); break;
        case 'view-kernel-select': showStandalone('kernelselect', d.id); break;
        case 'sw-close':
          if (standalone) B.Window.Close().catch(function () { /* ignore */ });
          else UI.closeDialog();
          break;
        case 'sw-cancel':
          if (standalone) {
            var q = new URLSearchParams(location.search);
            var v = q.get('view'), id = q.get('appid') || '';
            if (v === 'unlocklog') B.call('CancelUnlockTask', id).catch(function () {});
            else if (v === 'manifestlog') B.call('CancelGetManifestTask', id).catch(function () {});
            else if (v === 'kernelselect') B.call('CancelKernelSelect', id).catch(function () {});
            B.Window.Close().catch(function () { /* ignore */ });
          } else UI.closeDialog();
          break;
        case 'sw-kernel':
          if (standalone) {
            var q2 = new URLSearchParams(location.search);
            var appid = q2.get('appid') || '';
            B.call('ChooseKernelForUnlock', appid, d.value).then(function (ok) {
              if (!ok) B.Window.Close().catch(function () {});
            }).catch(function () { B.Window.Close().catch(function () {}); });
          }
          break;
        case 'sponsor-copy': U.copyText(GITHUB_URL); break;
        case 'sponsor-thanks': UI.toast('感谢你的支持 ♥', 'success'); break;
        case 'win-account-pick':
          acct.selected = d.value === NO_SWITCH ? NO_SWITCH : (d.value || d.el && d.el.dataset.value || '');
          acct.editing = null;
          refreshAccountDialog();
          break;
        case 'win-note-edit':
          acct.editing = d.id;
          refreshAccountDialog();
          var input = $('[data-note-input]');
          if (input) { input.focus(); input.select(); }
          break;
      }
    });

    /* 备注编辑：回车 / 失焦保存（SetAccountNote） */
    document.addEventListener('keydown', function (e) {
      var inp = e.target.closest ? e.target.closest('[data-note-input]') : null;
      if (inp && e.key === 'Escape') { acct.editing = null; refreshAccountDialog(); }
    });
    document.addEventListener('change', function (e) {
      var inp = e.target.closest ? e.target.closest('[data-note-input]') : null;
      if (!inp) return;
      var name = inp.dataset.noteInput;
      var value = inp.value.trim();
      acct.editing = null;
      acct.notes[name] = value;
      B.call('SetAccountNote', name, value).catch(function (err) { UI.toast(String(err), 'error'); });
      refreshAccountDialog();
    });
    document.addEventListener('fi:check', function (e) {
      if (e.detail.el.id !== 'winUnlockMode') return;
      if (acct.selected === NO_SWITCH) return;
      acct.modes[acct.selected] = e.detail.on;
      B.call('SetAccountUnlockMode', acct.selected, e.detail.on).catch(function (err) { UI.toast(String(err), 'error'); });
    });

    return standalone;
  }

  FI.windows = {
    init: init, about: about, update: update, steamAccount: steamAccountDialog,
    sponsor: sponsorDialog, showStandalone: showStandalone, renderStandaloneFromURL: renderStandaloneFromURL
  };
})(window.FI = window.FI || {});