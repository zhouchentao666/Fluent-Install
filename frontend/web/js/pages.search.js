/* ============================================================
   pages.search.js —— 搜索入库
   对应原 React SearchPage.tsx，逻辑一一对应：
   - 搜索：SearchGames（按钮 / 回车触发；拖放 AppID 经 hash ?q= 自动搜索）
   - 推荐：GetFeaturedGames（20s 客户端超时，失败可手动刷新）
   - 入库：UnlockGameAsync（后端自动打开独立系统日志窗口），
     进度经 unlock-update 事件 + GetUnlockTask 每 2s 轮询兜底同步；
     取消 CancelUnlockTask；查看日志 OpenUnlockLogWindow
   - 状态：GetUnlockerStatus（Steam 路径 / 解锁内核，含强制指定标记）
   - 封面：CoverImage 的等价实现（首选 header_image → 多 CDN 节点
     依次回退 → EnsureGameCover 后端下载 base64 → “暂无封面”占位）
   说明：解锁内核（force_unlocker_type）、st_fixed 等全局参数由 Go 端
   在执行入库时读取配置（cfg.forceUnlocker / cfg.stFixed），前端请求
   UnlockRequest 仅含 React 版传入的 5 个字段。
   无任何演示数据（不使用 UI.simulate / FI.data）。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc;
  var root = document.getElementById('view-search');   // root 节点持久，view.innerHTML 每次重绘
  var t = FI.t;
  var B = null;                                        // FI.backend，在 render 时绑定

  /* ---------------- 常量（对齐 React SearchPage） ---------------- */
  var FLAGS_KEY = 'search.flags';   // 复选框/清单源持久化（React 用 localStorage 的 search_add_dlc / search_patch_key）
  var TASK_STATUS = {
    PENDING: 'pending',
    RUNNING: 'running',
    COMPLETED: 'completed',
    FAILED: 'failed',
    CANCELLED: 'cancelled'
  };
  var POLL_MS = 2000;             // 任务兜底轮询周期（React：setInterval 2000）
  var FEATURED_TIMEOUT = 20000;   // 推荐列表客户端超时（React：Promise.race 20s）

  /* 封面 CDN 节点顺序与 React CoverImage / Go 封面管线一致 */
  var COVER_CDNS = [
    'https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/{id}/header.jpg',
    'https://cdn.akamai.steamstatic.com/steam/apps/{id}/header.jpg',
    'https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/{id}/header.jpg',
    'https://shared.steamstatic.com/store_item_assets/steam/apps/{id}/header.jpg',
    'https://cdn.steamstatic.com/steam/apps/{id}/header.jpg',
    'https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/{id}/header.jpg',
    'https://cdn.cloudflare.steamstatic.com/steam/apps/{id}/header.jpg',
    'https://steamcdn-a.akamaihd.net/steam/apps/{id}/header.jpg'
  ];

  /* ---------------- 页面状态（React useState 的对应物） ---------------- */
  var state = {
    query: '',              // 输入框内容
    results: [],            // 搜索结果 [{appid, name, header_image}]
    loading: false,         // 搜索中
    source: 'auto',         // 清单源（下拉）
    addDlc: false,          // 添加所有 DLC
    patchKey: false,        // 修补 DepotKey
    tasks: {},              // appid -> UnlockTask（仅进行中的任务；终态即移除）
    status: null,           // GetUnlockerStatus 结果 {steam_path, unlocker_type, force_unlocker}
    featured: [],           // 推荐游戏
    featuredLoading: false,
    featuredFailed: false
  };

  var inited = false;       // 首次 render 一次性初始化标记（对齐 React useEffect([])）
  var flagsLoaded = false;  // 持久化选项是否已恢复
  var lastAutoQ = null;     // 最近一次由 hash ?q= 触发的自动搜索词（防止 refresh 重复搜索）
  var toastedRef = {};      // 轮询路径的提示幂等标记（React toastedRef）
  var featuredSeq = 0;      // 推荐请求序号：仅最新一次请求允许写入状态
  var coverState = {};      // appid -> 封面回退链状态 {appid, urls, idx, ensured, failed}
  var offUnlock = null;     // unlock-update 退订函数
  var pollTimer = null;     // 兜底轮询定时器

  /* ---------------- 小工具 ---------------- */
  function isTerminal(status) {
    return status === TASK_STATUS.COMPLETED ||
      status === TASK_STATUS.FAILED ||
      status === TASK_STATUS.CANCELLED;
  }
  function taskName(tk) { return (tk && (tk.game_name || tk.appid)) || ''; }

  /** 在搜索结果与推荐列表中找回卡片对应的条目（入库时需要 name） */
  function findResult(appid) {
    var list = state.results.concat(state.featured);
    for (var i = 0; i < list.length; i++) {
      if (String(list[i].appid) === String(appid)) return list[i];
    }
    return null;
  }

  /** 清单源选项（对齐 React SOURCE_OPTIONS；auto 用 i18n） */
  function sourceOptions() {
    return [
      { value: 'auto', label: t('auto_detect') },
      { value: 'sudama', label: 'Sudama' },
      { value: 'cysaw', label: 'Cysaw' },
      { value: 'gmrc', label: 'GMRC' },
      { value: 'github:Auiowu/ManifestAutoUpdate', label: 'GitHub: Auiowu/ManifestAutoUpdate' },
      { value: 'github:zhouchentao666/ManifestHubFork', label: 'GitHub: zhouchentao666/ManifestHubFork' },
      { value: 'github:satisl/MAU', label: 'GitHub: satisl/MAU' },
      { value: 'github:SteamAutoCracks/ManifestHub', label: 'GitHub: SteamAutoCracks/ManifestHub' }
    ];
  }

  /* ---------------- 选项持久化（FI.store：localStorage + 残缺数据自动补齐） ---------------- */
  function loadFlags() {
    if (flagsLoaded) return;
    flagsLoaded = true;
    var f = FI.store.getData(FLAGS_KEY, { addDlc: false, patchKey: false, source: 'auto' });
    state.addDlc = !!f.addDlc;
    state.patchKey = !!f.patchKey;
    state.source = f.source || 'auto';
  }
  function saveFlags() {
    FI.store.setData(FLAGS_KEY, { addDlc: state.addDlc, patchKey: state.patchKey, source: state.source });
  }

  /* ---------------- 封面（对齐 React CoverImage 的多级回退） ---------------- */
  function normalizeCoverUrl(url) {
    var v = String(url || '').trim();
    if (v.indexOf('//') === 0) return 'https:' + v;
    if (v.indexOf('http://') === 0 || v.indexOf('https://') === 0) return v;
    return '';
  }
  function ensureCoverState(appid, preferredSrc) {
    var st = coverState[appid];
    if (st) return st;
    var urls = COVER_CDNS.map(function (tpl) { return tpl.replace('{id}', encodeURIComponent(appid)); });
    var preferred = normalizeCoverUrl(preferredSrc);
    if (preferred) urls = [preferred].concat(urls.filter(function (u) { return u !== preferred; }));
    st = { appid: appid, urls: urls, idx: 0, ensured: false, failed: false };
    coverState[appid] = st;
    return st;
  }
  /** 渐变占位（离线兜底）之上叠真实封面图；图片加载失败由 root 捕获阶段统一处理 */
  function coverHTML(g) {
    var st = ensureCoverState(g.appid, g.header_image);
    var src = st.urls[st.idx] || '';
    return '<div class="cover cover-card" style="' + U.coverStyle(g.appid) + ';height:auto;aspect-ratio:460/215" data-cover="' + esc(g.appid) + '">' +
      '<span class="cover-mark">' + esc(String(g.name || '?').trim().charAt(0).toUpperCase()) + '</span>' +
      '<span class="cover-name">' + esc(g.name) + '</span>' +
      (st.failed ? '' :
        '<img class="fi-cover" data-appid="' + esc(g.appid) + '" alt="" loading="lazy" draggable="false" src="' + esc(src) + '"' +
        ' style="position:absolute;inset:0;z-index:2;width:100%;height:100%;object-fit:cover" />') +
      '</div>';
  }
  /** 所有节点失败：显示“暂无封面”占位（保留渐变底 + 名称） */
  function showNoCover(appid) {
    $$('[data-cover="' + appid + '"]', root).forEach(function (box) {
      var img = $('.fi-cover', box);
      if (img) img.style.display = 'none';
      if (!$('.cover-none', box)) {
        box.insertAdjacentHTML('beforeend',
          '<span class="cover-none" style="position:absolute;inset:0;z-index:1;display:flex;align-items:center;justify-content:center;' +
          'font-size:0.75rem;opacity:.75">' + esc(t('no_cover')) + '</span>');
      }
    });
  }
  /* 图片 error 不冒泡，用捕获阶段在 root 上统一接管（root 持久，监听只需挂一次） */
  root.addEventListener('error', function (e) {
    var img = e.target;
    if (!img || !img.classList || !img.classList.contains('fi-cover')) return;
    var appid = img.dataset.appid;
    var st = coverState[appid];
    if (!st) return;
    st.idx += 1;
    if (st.idx < st.urls.length) { img.src = st.urls[st.idx]; return; }
    if (!st.ensured) {
      /* CDN 全部失败：让后端经多节点 + 国内源下载封面并回传 base64（对齐 React EnsureGameCover） */
      st.ensured = true;
      img.style.display = 'none';
      B.call('EnsureGameCover', appid).then(function (dataUrl) {
        if (dataUrl) {
          st.urls = [dataUrl]; st.idx = 0; st.failed = false;
          $$('img.fi-cover[data-appid="' + appid + '"]', root).forEach(function (im) {
            im.src = dataUrl; im.style.display = '';
          });
          $$('[data-cover="' + appid + '"] .cover-none', root).forEach(function (n) { n.remove(); });
        } else { st.failed = true; showNoCover(appid); }
      }).catch(function () { st.failed = true; showNoCover(appid); });
    } else {
      st.failed = true;
      img.style.display = 'none';
      showNoCover(appid);
    }
  }, true);

  /* ---------------- 结果卡片（React：推荐与搜索结果共用同一卡片 JSX） ---------------- */
  function cardHTML(g) {
    var running = !!state.tasks[g.appid];
    return '<div class="game-card" data-appid="' + esc(g.appid) + '" style="cursor:default">' +
      coverHTML(g) +
      '<div class="gc-body">' +
      '<div class="gc-name" data-act="copy-name" data-value="' + esc(g.name) + '" data-id="' + esc(g.appid) + '"' +
      ' title="' + esc(t('click_to_copy_name')) + '"' +
      ' style="cursor:pointer;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;min-height:2.5rem">' +
      esc(g.name) + '</div>' +
      '<div class="gc-meta"><span class="mono" data-act="copy-appid" data-value="' + esc(g.appid) + '"' +
      ' title="' + esc(t('click_to_copy_appid')) + '" style="cursor:pointer">' +
      esc(t('appid')) + ': ' + esc(g.appid) + '</span></div>' +
      '<div class="gc-foot" style="gap:6px">' +
      (running
        ? '<button class="btn btn-accent grow" data-act="view-log" data-id="' + esc(g.appid) + '">' +
          ICON('file', 14) + esc(t('view_log')) + '</button>' +
          '<button class="btn" data-act="cancel-import" data-id="' + esc(g.appid) + '">' + esc(t('import_cancel')) + '</button>'
        : '<button class="btn btn-accent grow" data-act="do-import" data-id="' + esc(g.appid) + '">' +
          ICON('download', 14) + esc(t('add_to_library')) + '</button>') +
      '<button class="icon-btn" data-act="view-store" data-id="' + esc(g.appid) + '" title="' + esc(t('view_store_page')) + '">' +
      ICON('globe', 15) + '</button>' +
      '</div></div></div>';
  }

  /* ---------------- 结果区（loading / 推荐 / 空态 / 结果网格，React 同款分支） ---------------- */
  function loadingHTML() {
    return '<div class="empty-state"><span class="animate-spin" style="display:inline-flex">' +
      ICON('refresh', 44) + '</span><span>' + esc(t('resource_searching')) + '</span></div>';
  }
  function featuredHTML() {
    var head = '<div class="row" style="justify-content:space-between;margin-bottom:10px">' +
      '<span class="section-title" style="margin:0">' + esc(t('recommended_games')) + '</span>' +
      (state.featuredLoading
        ? '<span class="muted small row gap-8"><span class="animate-spin" style="display:inline-flex">' +
          ICON('refresh', 14) + '</span>' + esc(t('loading_recommendations')) + '</span>'
        : '') +
      '</div>';
    if (state.featured.length) {
      return head + '<div class="game-grid">' + state.featured.map(cardHTML).join('') + '</div>';
    }
    if (state.featuredLoading) return head;   // React：加载中时正文为空
    if (state.featuredFailed) {
      return head + '<div class="empty-state">' +
        '<span class="e-t">' + esc(t('recommendations_failed')) + '</span>' +
        '<button class="btn" data-act="reload-featured">' + ICON('refresh', 14) + esc(t('refresh')) + '</button></div>';
    }
    return head;
  }
  function resultsAreaHTML() {
    if (state.loading) return loadingHTML();
    var q = state.query.trim();
    if (!state.results.length && !q) return featuredHTML();   // 无关键词 → 推荐列表
    if (!state.results.length) {
      return '<div class="empty-state"><span>' + esc(t('start_search')) + '</span></div>';
    }
    return '<div class="game-grid">' + state.results.map(cardHTML).join('') + '</div>';
  }
  /** 局部重绘：只替换结果区，避免输入框/下拉焦点丢失（对齐 pages.home 的 applyFilter 模式） */
  function refreshResults() {
    var box = $('#searchResults', root);
    if (box) { box.innerHTML = resultsAreaHTML(); FI.ui.popIn(box); }
  }
  /** 搜索按钮 loading 态（转圈 + 禁用，对齐 React disabled={loading}） */
  function updateSearchBtn() {
    var btn = $('#searchGoBtn', root), icon = $('#searchGoIcon', root);
    if (!btn) return;
    btn.disabled = !!state.loading;
    if (icon) {
      icon.className = state.loading ? 'animate-spin' : '';
      icon.innerHTML = ICON(state.loading ? 'refresh' : 'search', 15);
    }
  }

  /* ---------------- 顶部状态区（GetUnlockerStatus） ---------------- */
  function statusInnerHTML() {
    var st = state.status;
    if (!st) return '';   // React：status 为 null 时不渲染
    var kernel = st.force_unlocker || st.unlocker_type || t('none_detected');
    return '<span>' + ICON('folder', 14) + ' Steam: <span class="mono">' +
      esc(st.steam_path || t('steam_path_not_found')) + '</span></span>' +
      '<span>' + ICON('cpu', 14) + ' ' + esc(t('unlocker')) + ': <span class="mono">' + esc(kernel) + '</span>' +
      (st.force_unlocker ? '<span class="muted tiny">(' + esc(t('forced')) + ')</span>' : '') + '</span>';
  }
  function loadStatus() {
    B.call('GetUnlockerStatus').then(function (st) {
      state.status = st || null;
    }).catch(function () {
      state.status = null;
    }).then(function () {
      var box = $('#searchStatus', root);
      if (!box) return;   // 页面已切走：下次 render 时按 state 重绘
      if (state.status) { box.innerHTML = statusInnerHTML(); box.style.display = ''; FI.ui.popIn(box); }
      else box.style.display = 'none';
    });
  }

  /* ---------------- 推荐列表（GetFeaturedGames，20s 超时 + 序号防串扰） ---------------- */
  function loadFeaturedGames() {
    var seq = ++featuredSeq;
    state.featuredLoading = true;
    state.featuredFailed = false;
    refreshResults();
    /* 后端/网络抖动绝不能让页面永远转圈：客户端 20s 超时兜底（对齐 React Promise.race） */
    var timeout = new Promise(function (resolve) { setTimeout(function () { resolve(null); }, FEATURED_TIMEOUT); });
    var req = B.call('GetFeaturedGames');
    req.catch(function () { /* 超时已兜底时避免 unhandled rejection */ });
    Promise.race([req, timeout]).then(function (games) {
      if (seq !== featuredSeq) return;
      state.featured = games || [];
      state.featuredFailed = !games || games.length === 0;
    }).catch(function (err) {
      if (seq !== featuredSeq) return;
      if (window.console && console.error) console.error('[search] Failed to load featured games:', err);
      state.featured = [];
      state.featuredFailed = true;
    }).then(function () {
      if (seq !== featuredSeq) return;
      state.featuredLoading = false;
      refreshResults();
    });
  }

  /* ---------------- 任务同步（unlock-update 事件 + 轮询兜底） ---------------- */
  function toastTaskEnd(tk) {
    if (tk.status === TASK_STATUS.COMPLETED) {
      UI.toast(taskName(tk) + ' ' + t('import_completed'), 'success');
    } else if (tk.status === TASK_STATUS.CANCELLED) {
      UI.toast(taskName(tk) + ' ' + t('cancelled'));          // info
    } else {
      UI.toast(taskName(tk) + ' ' + t('unlock_failed') + ': ' + (tk.message || ''), 'error');
    }
  }
  /** 后端推送任务进度；root 持久 + 订阅不随视图切换销毁，页面不在前台也保持状态更新 */
  function onUnlockUpdate(tk) {
    if (!tk) return;
    if (isTerminal(tk.status)) {
      delete state.tasks[tk.appid];
      toastTaskEnd(tk);
    } else {
      state.tasks[tk.appid] = tk;
    }
    refreshResults();
  }
  /** 兜底轮询：防止 unlock-update 事件丢失导致卡片永远停留在“入库中”（React 同款 2s 轮询） */
  function pollTasks() {
    var appids = Object.keys(state.tasks);
    if (!appids.length) return;
    appids.forEach(function (appid) {
      B.call('GetUnlockTask', appid).then(function (tk) {
        if (tk != null && !isTerminal(tk.status)) return;   // 仍在进行中
        if (!state.tasks[appid]) return;                    // 事件路径已处理
        delete state.tasks[appid];
        if (tk && isTerminal(tk.status) && !toastedRef[appid]) {
          toastedRef[appid] = true;
          toastTaskEnd(tk);
        }
        refreshResults();
      }).catch(function () { /* 瞬时错误：下个周期重试 */ });
    });
  }
  function ensureEvents() {
    if (offUnlock) return;
    offUnlock = B.on('unlock-update', onUnlockUpdate);
    pollTimer = setInterval(pollTasks, POLL_MS);
  }
  /** 首次进入：恢复进行中的入库任务（React GetRunningUnlockTasks） */
  function restoreTasks() {
    B.call('GetRunningUnlockTasks').then(function (list) {
      (list || []).forEach(function (tk) {
        if (tk && tk.appid) state.tasks[tk.appid] = tk;
      });
      refreshResults();
    }).catch(function () { /* ignore */ });
  }

  /* ---------------- 搜索（SearchGames） ---------------- */
  function doSearch(override) {
    var q = String(override != null ? override : state.query).trim();
    if (!q) {
      /* 关键词为空：清空结果回到推荐列表（React 行为） */
      state.results = [];
      refreshResults();
      return;
    }
    state.query = q;
    state.loading = true;
    state.results = [];
    updateSearchBtn();
    refreshResults();
    B.call('SearchGames', q).then(function (data) {
      state.results = data || [];
    }).catch(function (err) {
      /* React：仅记录日志，结果为空 → 空态文案 */
      if (window.console && console.error) console.error('[search] 搜索失败:', err);
    }).then(function () {
      state.loading = false;
      updateSearchBtn();
      refreshResults();
    });
  }

  /* ---------------- 入库（UnlockGameAsync） / 取消 / 日志 / 商店页 ---------------- */
  function startUnlock(r) {
    if (!r) return;
    /* 请求体严格对齐 React：appid / name / source（页面下拉）/ add_all_dlc / patch_depot_key；
       内核（force_unlocker_type）、st_fixed 等由后端读取全局配置决定 */
    B.call('UnlockGameAsync', {
      appid: String(r.appid),
      name: r.name || '',
      source: state.source,
      add_all_dlc: !!state.addDlc,
      patch_depot_key: !!state.patchKey
    }).then(function (appid) {
      if (!appid) { UI.toast(t('unlock_request_failed'), 'error'); return; }
      /* 后端会为本次入库打开专用系统日志窗口（React 注释：The backend opens a
         dedicated OS log window for this import）；本地先置 RUNNING 让卡片
         立即切换为“查看日志 / 取消” */
      state.tasks[appid] = {
        id: appid,
        appid: appid,
        game_name: r.name,
        status: TASK_STATUS.RUNNING,
        message: '',
        logs: [],
        start_time: new Date().toISOString(),
        end_time: ''
      };
      UI.toast(r.name + ' ' + t('import_started'));   // info
      refreshResults();
    }).catch(function () {
      UI.toast(t('unlock_request_failed'), 'error');
    });
  }
  function cancelTask(appid) {
    B.call('CancelUnlockTask', appid).catch(function () { /* ignore */ });
  }
  function viewLog(appid) {
    /* 入库日志在独立 OS 窗口展示（关闭该窗口即取消入库，后端语义） */
    B.call('OpenUnlockLogWindow', appid).catch(function () { /* ignore */ });
  }
  function viewStore(appid) {
    try {
      var p = B.Browser.OpenURL('https://store.steampowered.com/app/' + appid);
      if (p && typeof p.catch === 'function') p.catch(function () { /* ignore */ });
    } catch (e) { /* ignore */ }
  }

  /* ---------------- 复制（CopyTextToClipboard，失败回退浏览器剪贴板） ---------------- */
  function copyTextWithToast(text, okMsg) {
    B.call('CopyTextToClipboard', text).then(function (ok) {
      if (ok) { UI.toast(okMsg, 'success'); return null; }
      if (!navigator.clipboard) throw new Error('clipboard unavailable');
      return navigator.clipboard.writeText(text).then(function () { UI.toast(okMsg, 'success'); });
    }).catch(function () {
      UI.toast(t('copy_failed'), 'error');
    });
  }
  function copyAppId(appid) {
    copyTextWithToast(String(appid), t('appid') + ' ' + appid + ' ' + t('copied'));
  }
  function copyGameName(name) {
    copyTextWithToast(String(name || ''), t('name_copied'));
  }

  /* ---------------- 渲染入口 ---------------- */
  function render(view, query) {
    B = FI.backend;
    loadFlags();

    /* 首次进入：订阅事件 / 恢复任务 / 内核状态 / 推荐列表（对齐 React useEffect([])） */
    if (!inited) {
      inited = true;
      ensureEvents();
      loadStatus();
      restoreTasks();
      loadFeaturedGames();
    }

    /* 拖放 / open-search-appid 事件传入的 ?q=（如 #/search?q=730）：
       自动填入并立即搜索（对齐 React useSearchParams 的 dropQuery） */
    if (query && query.q != null && String(query.q) !== lastAutoQ) {
      lastAutoQ = String(query.q);
      state.query = String(query.q);
      doSearch(state.query);
    }

    return '<div class="view-head"><h1>' + esc(t('search_title')) + '</h1>' +
      '<span class="sub">' + esc(t('search_game_or_appid')) + '</span></div>' +

      /* 顶部状态区：Steam 路径 / 解锁内核（GetUnlockerStatus 异步回填） */
      '<div class="search-status mb-16" id="searchStatus"' + (state.status ? '' : ' style="display:none"') + '>' +
      statusInnerHTML() + '</div>' +

      /* 搜索栏：输入框（回车触发）+ 搜索按钮（loading 转圈禁用） */
      '<div class="toolbar">' +
      '<div class="search-box">' + ICON('search', 15) +
      '<input class="text-input" id="searchInput" type="text" placeholder="' + esc(t('search_game_or_appid')) + '"' +
      ' value="' + esc(state.query) + '" /></div>' +
      '<button class="btn btn-accent" id="searchGoBtn" data-act="do-search"' + (state.loading ? ' disabled' : '') + '>' +
      '<span id="searchGoIcon"' + (state.loading ? ' class="animate-spin"' : '') + ' style="display:inline-flex">' +
      ICON(state.loading ? 'refresh' : 'search', 15) + '</span>' +
      esc(t('trainer_search_button')) + '</button>' +
      '</div>' +

      /* 选项行：清单源下拉 + 两个复选框（对齐 React Options 区块） */
      '<div class="row wrap gap-16 mb-16">' +
      '<span class="muted small">' + esc(t('manifest_source')) + '</span>' +
      UI.comboHTML({ id: 'searchSource', value: state.source, options: sourceOptions(), width: 150 }) +
      UI.checkHTML({ id: 'chkAddDlc', on: state.addDlc, label: t('add_all_dlc') }) +
      UI.checkHTML({ id: 'chkPatchKey', on: state.patchKey, label: t('patch_depot_key') }) +
      '</div>' +

      /* 结果区：搜索中 / 推荐列表 / 空态 / 结果网格，动作只局部重绘此节点 */
      '<div id="searchResults">' + resultsAreaHTML() + '</div>';
  }

  /* ---------------- 事件（全部挂在持久的 root 上） ---------------- */
  root.addEventListener('input', function (e) {
    if (e.target.id === 'searchInput') state.query = e.target.value;
  });
  root.addEventListener('keydown', function (e) {
    if (e.key === 'Enter' && e.target.id === 'searchInput') doSearch();
  });
  root.addEventListener('fi:check', function (e) {
    var id = e.detail.el.id;
    if (id === 'chkAddDlc') { state.addDlc = e.detail.on; saveFlags(); }
    if (id === 'chkPatchKey') { state.patchKey = e.detail.on; saveFlags(); }
  });
  root.addEventListener('fi:combo', function (e) {
    if (e.detail.wrap.id === 'searchSource') { state.source = e.detail.value; saveFlags(); }
  });
  root.addEventListener('fi:action', function (e) {
    var d = e.detail, id = d.id;
    switch (d.act) {
      case 'do-search': doSearch(); break;
      case 'reload-featured': loadFeaturedGames(); break;
      case 'do-import': startUnlock(findResult(id)); break;
      case 'cancel-import': cancelTask(id); break;
      case 'view-log': viewLog(id); break;
      case 'view-store': viewStore(id); break;
      case 'copy-name': copyGameName(d.value); break;
      case 'copy-appid': copyAppId(d.value); break;
    }
  });

  FI.router.register('search', { render: render });
})(window.FI = window.FI || {});
