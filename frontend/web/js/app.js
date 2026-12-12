/* ============================================================
   app.js —— 启动、窗口控制、背景层、全局动作、拖放、事件桥
   对应原 React RootLayout / TitleBar / useConfig。
   由 backend.js 在绑定就绪后调用 FI.boot()。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc;
  var t = FI.t;
  var B = null;

  var GITHUB_RELEASES_URL = 'https://github.com/zhouchentao666/Fluent-Install/releases';
  var LANZOU_URL = 'https://wwazq.lanzoub.com/b00odsy2kd';

  /* ---------------- 自定义 / 动态壁纸层 ---------------- */
  var bgLayer = { imgEl: null, videoEl: null, overlayEl: null, url: '' };

  function ensureLayers() {
    if (bgLayer.overlayEl) return;
    var img = document.createElement('img');
    img.className = 'fi-bg-layer';
    img.alt = '';
    img.draggable = false;
    var video = document.createElement('video');
    video.className = 'fi-bg-layer';
    video.autoplay = true; video.loop = true; video.playsInline = true;
    video.setAttribute('playsinline', '');
    var overlay = document.createElement('div');
    overlay.className = 'fi-bg-overlay';
    document.body.appendChild(img);
    document.body.appendChild(video);
    document.body.appendChild(overlay);
    bgLayer.imgEl = img; bgLayer.videoEl = video; bgLayer.overlayEl = overlay;

    /* 窗口隐藏时暂停视频，节省资源 */
    document.addEventListener('visibilitychange', function () {
      if (!video.src) return;
      if (document.hidden) video.pause();
      else video.play().catch(function () { /* 自动播放可能被阻止 */ });
    });
  }

  function applyBackground(cfg) {
    var effect = cfg.effect;
    var wantCustom = effect === 'custom';
    var wantDynamic = effect === 'dynamic';
    ensureLayers();
    var img = bgLayer.imgEl, video = bgLayer.videoEl, overlay = bgLayer.overlayEl;

    if (!wantCustom && !wantDynamic) {
      img.src = ''; video.pause(); video.removeAttribute('src'); video.load();
      img.style.display = 'none'; video.style.display = 'none'; overlay.style.display = 'none';
      return;
    }

    if (wantCustom) {
      video.pause(); video.removeAttribute('src'); video.load();
      video.style.display = 'none';
      FI.backend.call('GetCustomBackgroundBase64').then(function (url) {
        if (FI.store.get().effect !== 'custom') return;
        if (url) { img.src = url; img.style.display = 'block'; }
        else img.style.display = 'none';
      }).catch(function () { img.style.display = 'none'; });
      img.style.filter = 'blur(' + (cfg.bgBlur || 0) + 'px)';
      overlay.style.display = 'block';
      overlay.style.opacity = String((cfg.bgOpacity || 0) / 100);
    } else if (wantDynamic) {
      img.src = ''; img.style.display = 'none';
      FI.backend.call('GetDynamicBackgroundURL').then(function (url) {
        if (FI.store.get().effect !== 'dynamic') return;
        if (url) {
          bgLayer.url = url;
          video.src = url;
          video.muted = !!cfg.muted;
          video.volume = Math.max(0, Math.min(1, (cfg.volume || 0) / 100));
          video.style.display = 'block';
          video.play().catch(function () { /* 自动播放可能被阻止 */ });
        } else video.style.display = 'none';
      }).catch(function () { video.style.display = 'none'; });
      video.style.filter = 'blur(' + (cfg.dynamicBgBlur != null ? cfg.dynamicBgBlur : cfg.bgBlur || 0) + 'px)';
      overlay.style.display = 'block';
      overlay.style.opacity = String((cfg.bgOpacity || 0) / 100);
    }
  }

  /* ---------------- 更新检查（自动 + 手动 fi:check-update） ---------------- */
  function showUpdateResult(res) {
    if (res && res.has_update) {
      FI.data.updateResult = res;
      FI.windows.update(res);
    }
    return res;
  }

  function checkUpdate(manual) {
    if (manual) UI.toast(t('checking_update'));
    return FI.backend.call('CheckForUpdate').then(function (res) {
      if (manual) {
        if (res && res.has_update) { UI.closeDialog(); showUpdateResult(res); }
        else if (res && res.error) UI.toast(t('check_update_failed'), 'error');
        else UI.toast(t('already_latest'), 'success');
      }
      return res;
    }).catch(function () {
      if (manual) UI.toast(t('check_update_failed'), 'error');
      return null;
    });
  }

  /* ---------------- 主启动流程（backend 就绪后调用） ---------------- */
  function boot() {
    B = FI.backend;
    FI.ui.init();

    /* 标题栏应用图标：恢复为 build/appicon.png */
    B.call('GetAppIconBase64').then(function (url) {
      if (!url) return;
      var mark = $('#appMark');
      if (mark) {
        mark.innerHTML = '';
        var img = document.createElement('img');
        img.src = url;
        img.alt = '';
        mark.appendChild(img);
      }
      var fav = document.querySelector('link[rel="icon"]');
      if (fav) fav.setAttribute('href', url);
    }).catch(function () {});

    /* 标题栏账号 / 关于入口 */
    var accountBtn = $('#accountBtn'), aboutBtn = $('#aboutBtn');
    if (accountBtn) accountBtn.innerHTML = FI.icon('user', 16);
    if (aboutBtn) aboutBtn.innerHTML = FI.icon('info', 16);

    /* 全局对话框与独立窗口（返回是否为独立窗口模式） */
    var standalone = FI.windows.init();

    /* 先加载后端配置并应用主题，再初始化路由 */
    FI.store.load().then(function () {
      FI.store.apply({ silent: true });
      applyBackground(FI.store.get());
      if (!standalone) FI.router.init();

      /* 语言变化时刷新当前页 */
      var lastLang = FI.i18n.lang;
      document.addEventListener('fi:config', function () {
        if (FI.i18n.lang !== lastLang) {
          lastLang = FI.i18n.lang;
          if (!standalone) FI.router.renderSidebar();
          FI.router.refresh();
        }
      });

      /* 启动页配置 */
      if (!standalone && !location.hash && FI.store.get().startup === 'search') {
        FI.router.goto('search', {});
      }

      /* 主页数据预加载 */
      if (!standalone && FI.pages && typeof FI.pages.homeLoad === 'function') FI.pages.homeLoad();
    }).catch(function (err) {
      if (window.console && console.error) console.error('[FI] config load failed:', err);
      if (!standalone) FI.router.init();
    });

    /* 后端推送的配置变更 */
    B.on('config:changed', function (cfg) {
      FI.store.onBackendConfigChanged(cfg);
      applyBackground(FI.store.get());
    });

    /* 标题栏主题按钮 */
    function cycle() {
      FI.store.cycleMode();
      FI.router.renderSidebar();
    }
    $('#themeBtn').addEventListener('click', cycle);

    /* 全局动作（不在具体视图内的按钮） */
    document.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'dialog-close': UI.closeDialog(); break;
        case 'win-min': B.Window.Minimise().catch(function () {}); break;
        case 'win-max': B.Window.ToggleMaximise().catch(function () {}); break;
        case 'win-close':
          var cfg = FI.store.get();
          if (cfg.tray && cfg.closeToTray) B.call('HideToTray').catch(function () {});
          else B.Application.Quit();
          break;
        case 'restart-steam':
          /* 对齐原 AppSidebar：打开账号切换 / 重启 Steam 对话框 */
          FI.windows.steamAccount();
          break;
        case 'check-update': checkUpdate(true); break;
        case 'clear-log': UI.clearLog(d.log); break;
        case 'reset-page-data':
          try {
            Object.keys(localStorage).filter(function (k) { return k.indexOf('fluentinstall.data.') === 0; })
              .forEach(function (k) { localStorage.removeItem(k); });
          } catch (err) { /* 隐私模式下忽略 */ }
          location.reload();
          break;
        case 'copy': if (d.value) U.copyText(d.value); break;
      }
    });

    /* 手动检查更新（设置页触发） */
    window.addEventListener('fi:check-update', function () { checkUpdate(true); });

    /* 后端事件：拖放提示 / 打开搜索 */
    B.on('drop-toast', function (data) {
      if (!data) return;
      UI.toast(data.message, data.type === 'error' ? 'error' : data.type === 'success' ? 'success' : undefined);
    });
    B.on('open-search-appid', function (appid) {
      if (appid) FI.router.goto('search', { q: String(appid) });
    });
    B.on('denuvo:tickets-dropped', function (path) {
      if (!path) return;
      FI.router.goto('drm', {});
      document.dispatchEvent(new CustomEvent('fi:tickets-dropped', { detail: { path: path } }));
    });

    /* 拖放 Steam 链接 / AppID：OS 文件拖放交给 Go 后端处理 */
    var hint = $('#dropHint');
    var dragDepth = 0;
    window.addEventListener('dragenter', function (e) {
      if (!e.dataTransfer) return;
      var types = Array.prototype.slice.call(e.dataTransfer.types || []);
      if (types.indexOf('Files') !== -1 || types.indexOf('text/uri-list') !== -1) {
        dragDepth++;
        hint.innerHTML = '<div>' + esc(t('drop_hint')) + '</div>';
        hint.classList.add('show');
        e.preventDefault();
      }
    });
    window.addEventListener('dragover', function (e) { e.preventDefault(); });
    window.addEventListener('dragleave', function () {
      dragDepth = Math.max(0, dragDepth - 1);
      if (!dragDepth) hint.classList.remove('show');
    });
    window.addEventListener('drop', function (e) {
      dragDepth = 0;
      hint.classList.remove('show');
      /* OS 文件拖放由 Go 后端接收（RegisterFileDropHandler） */
      if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files.length > 0) {
        e.preventDefault();
        return;
      }
      var text = (e.dataTransfer && (e.dataTransfer.getData('text/uri-list') || e.dataTransfer.getData('text/plain'))) || '';
      var id = U.extractAppID(text);
      if (id) {
        e.preventDefault();
        FI.router.goto('search', { q: id });
        UI.toast('已识别 AppID：' + id, 'success');
      } else if (text) {
        FI.router.goto('search', { q: text });
      }
    });

    /* 快捷键：Ctrl+K 聚焦当前页搜索框；Esc 由 UI 统一处理 */
    document.addEventListener('keydown', function (e) {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        var input = $('.view.active input.text-input');
        if (input) { e.preventDefault(); input.focus(); input.select(); }
      }
    });

    /* 自动检查更新：启动 3 秒后静默执行一次 */
    FI.store.load().then(function () {
      if (FI.store.get().autoUpdate) {
        setTimeout(function () { checkUpdate(false).then(showUpdateResult); }, 3000);
      }
    }).catch(function () { /* ignore */ });

    /* 标题栏双击最大化 */
    var tb = document.querySelector('.titlebar');
    if (tb) {
      tb.setAttribute('data-wails-drag', '');
      tb.addEventListener('dblclick', function (e) {
        if (e.target.closest('button')) return;
        B.Window.ToggleMaximise().catch(function () {});
      });
    }
    $$('.titlebar button, .titlebar input').forEach(function (el) {
      el.setAttribute('data-wails-no-drag', '');
    });
  }

  FI.boot = boot;
})(window.FI = window.FI || {});