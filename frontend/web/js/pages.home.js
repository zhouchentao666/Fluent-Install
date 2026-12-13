/* ============================================================
   pages.home.js —— 主页：已入库的游戏
   对应原 React HomePage / GameListView / GameContextMenu /
   CopySubmenu / ManifestSourceSubmenu / GameDetailModal / useGames。
   数据全部来自真实后端绑定与事件。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var root = document.getElementById('view-home');
  var t = FI.t;
  var B = null;

  var VIEW_KEY = 'fluentinstall_home_viewmode';
  var SORT_KEY = 'fluentinstall_home_sortmode';

  var state = {
    games: [], unlockerType: 'steamtools', coverMap: {},
    query: '', loading: true,
    view: localStorage.getItem(VIEW_KEY) || 'grid',
    sort: localStorage.getItem(SORT_KEY) || 'default',
    copiedId: null, detail: null, detailData: null, detailLoading: false
  };
  function saveView() { localStorage.setItem(VIEW_KEY, state.view); }
  function saveSort() { localStorage.setItem(SORT_KEY, state.sort); }

  function sourceLabel(s) {
    var map = { st: 'SteamTools', ost: 'OpenSteamTools', gl: 'GreenLuma' };
    return map[s] || s;
  }
  function modeLabel(m) { return m === 'fixed' ? t('mode_fixed') : t('mode_auto'); }

  function getKernelLabel(type) {
    var map = { steamtools: 'SteamTools', opensteamtools: 'OpenSteamTools', greenluma: 'GreenLuma', none: t('none_detected') };
    if (type && type.indexOf('conflict:') === 0) {
      var parts = type.split(':');
      var conflictMap = { st: 'SteamTools', ost: 'OpenSteamTools', gl: 'GreenLuma' };
      var conflicts = (parts[1] || '').split('+').map(function (c) { return conflictMap[c] || c; });
      return t('conflict') + ' (' + conflicts.join(' + ') + ')';
    }
    return map[type] || t('none_detected');
  }

  function coverUrl(appid) {
    return state.coverMap[appid] ||
      'https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/' + appid + '/header.jpg';
  }
  function coverHTML(appid, clsName) {
    return '<div class="' + clsName + '"><img src="' + esc(coverUrl(appid)) + '" alt="" loading="lazy" draggable="false" ' +
      'onerror="this.style.display=\'none\'" /></div>';
  }

  /* ---------------- 数据加载（对齐 useGames） ---------------- */
  function gameById(id) {
    return state.games.filter(function (g) { return g.appid === id; })[0];
  }

  /* 批量补全名称/封面：后端并发解析，前端按块请求并局部更新 DOM，
     不再为每个游戏串行等待，也不再每拿到一张封面就整页重绘。 */
  var infoSeq = 0;
  function fetchGameInfo(games) {
    var seq = ++infoSeq;
    var ids = (games || []).filter(function (g) {
      return g && g.appid && !g.is_listener;
    }).map(function (g) { return g.appid; });
    ids = ids.filter(function (id) {
      var g = gameById(id);
      return !state.coverMap[id] || (g && String(g.game_name || '').indexOf('AppID ') === 0);
    });
    if (!ids.length) return;

    var chunks = U.chunk(ids, 12);
    var next = 0;
    function worker() {
      if (seq !== infoSeq || next >= chunks.length) return Promise.resolve();
      var part = chunks[next++];
      return B.call('FetchGamesInfoBatch', part).then(function (map) {
        if (seq === infoSeq) applyGameInfo(map || {});
        return worker();
      }).catch(function () { return worker(); });
    }
    /* 两块并发：名称/封面都由后端限流，前端无需再排队 */
    Promise.all([worker(), worker()]);
  }

  function applyGameInfo(map) {
    Object.keys(map).forEach(function (id) {
      var info = map[id];
      if (!info) return;
      var g = gameById(id);
      if (g && info.name && g.game_name !== info.name) g.game_name = info.name;
      if (info.cover) state.coverMap[id] = info.cover;
      patchGameCard(id);
    });
  }

  /* 只更新一张卡片，避免 router.refresh() 把所有图片重新加载一遍 */
  function patchGameCard(id) {
    var g = gameById(id);
    if (!g) return;
    $$('[data-context="game"][data-appid="' + id + '"]', root).forEach(function (el) {
      el.dataset.search = (g.game_name + ' ' + id).toLowerCase();
      $$('.gc-name, .g-name, .g-name-cell', el).forEach(function (nameEl) {
        if (nameEl.textContent !== g.game_name) nameEl.textContent = g.game_name;
      });
      var img = $('img', el);
      /* CDN 已经加载成功时不再替换为 base64，避免重复解码大图 */
      if (img && state.coverMap[id] && img.src !== state.coverMap[id] &&
        (!img.complete || img.naturalWidth === 0)) {
        img.src = state.coverMap[id];
        img.style.display = '';
      }
    });
  }

  function loadGames(sort, isRefresh) {
    state.loading = true;
    infoSeq++; // 让上一轮批量补全结果失效
    if (FI.router.current() === 'home') refreshListOnly();
    var fn = isRefresh ? 'RefreshInstalledGames' : 'GetInstalledGames';
    B.call(fn, sort).then(function (result) {
      state.games = (result && result.games) || [];
      state.unlockerType = (result && result.unlocker_type) || 'steamtools';
    }).catch(function (err) {
      if (window.console) console.error('[home] load games failed:', err);
    }).then(function () {
      state.loading = false;
      if (FI.router.current() === 'home') {
        FI.router.refresh();
        /* 首屏先用 CDN 占位，随后批量替换为本地缓存封面与本地化名称 */
        fetchGameInfo(state.games);
      }
    });
  }

  function fetchMissingNames() {
    var missing = state.games.filter(function (g) { return g.game_name.indexOf('AppID ') === 0; });
    if (!missing.length) { UI.toast(t('get_names') + '：0', 'success'); return; }

    B.call('FetchGameNamesBatch', missing.map(function (g) { return g.appid; })).then(function (map) {
      var updated = 0;
      Object.keys(map || {}).forEach(function (id) {
        var g = gameById(id);
        if (!g || !map[id] || g.game_name === map[id]) return;
        g.game_name = map[id];
        updated += 1;
        patchGameCard(id);
      });
      UI.toast(t('get_names') + '：' + updated, 'success');
    }).catch(function (err) { console.error('[home] fetch names failed:', err); });
  }

  /* ---------------- 渲染 ---------------- */
  function filteredGames() {
    var q = state.query.toLowerCase().trim();
    if (!q) return state.games;
    return state.games.filter(function (g) {
      return g.game_name.toLowerCase().indexOf(q) >= 0 || g.appid.indexOf(q) >= 0;
    });
  }

  var MODE_CLS = { auto: 'ok', fixed: 'warn' };

  function gameCardHTML(g) {
    return '<div class="game-card" data-context="game" data-appid="' + esc(g.appid) + '" data-search="' + esc((g.game_name + ' ' + g.appid).toLowerCase()) + '">' +
      coverHTML(g.appid, 'cover-card') +
      '<div class="gc-body"><div class="gc-name ellipsis" data-act="copy-name" data-id="' + esc(g.appid) + '" title="' + esc(t('click_to_copy_name')) + '">' + esc(g.game_name) + '</div>' +
      '<div class="gc-meta"><span class="mono" data-act="copy-appid" data-id="' + esc(g.appid) + '" title="' + esc(t('click_to_copy_appid')) + '">' +
      (state.copiedId === g.appid ? esc(t('copied')) : esc(g.appid)) + '</span>' +
      (!g.is_listener && g.source_type !== 'gl' ? '<span class="badge ' + (MODE_CLS[g.mode] || '') + '">' + esc(modeLabel(g.mode)) + '</span>' : '') +
      '</div></div></div>';
  }

  function gameRowHTML(g) {
    var copied = state.copiedId === g.appid;
    return '<div class="game-row" data-context="game" data-appid="' + esc(g.appid) + '" data-search="' + esc((g.game_name + ' ' + g.appid).toLowerCase()) + '">' +
      (g.is_listener
        ? '<span class="cover-row listener-cover">' + ICON('database', 22) + '</span>'
        : coverHTML(g.appid, 'cover-row')) +
      '<div class="g-info"><div class="g-name ellipsis" data-act="copy-name" data-id="' + esc(g.appid) + '" title="' + esc(t('click_to_copy_name')) + '">' + esc(g.game_name) + '</div>' +
      '<div class="g-meta"><span class="mono" data-act="copy-appid" data-id="' + esc(g.appid) + '" title="' + esc(t('click_to_copy_appid')) + '">' +
      t('appid') + ': ' + (copied ? esc(t('copied')) : esc(g.appid)) + '</span>' +
      (g.is_listener ? '<span class="badge accent">' + esc(t('manifest_listener')) + '</span>' :
        (g.source_type !== 'gl' ? '<span class="badge ' + (MODE_CLS[g.mode] || '') + '">' + esc(modeLabel(g.mode)) + '</span>' : '')) +
      '</div></div>' +
      '<div class="g-actions"><button class="icon-btn" data-act="game-menu" data-id="' + esc(g.appid) + '" title="更多">' + ICON('more', 15) + '</button></div></div>';
  }

  function gameTrHTML(g) {
    var copied = state.copiedId === g.appid;
    return '<tr data-context="game" data-appid="' + esc(g.appid) + '" data-search="' + esc((g.game_name + ' ' + g.appid).toLowerCase()) + '">' +
      '<td><div class="row gap-8">' +
      (g.is_listener
        ? '<span class="cover-table listener-cover">' + ICON('database', 14) + '</span>'
        : coverHTML(g.appid, 'cover-table')) +
      '<span class="g-name-cell" data-act="copy-name" data-id="' + esc(g.appid) + '" title="' + esc(t('click_to_copy_name')) + '">' + esc(g.game_name) + '</span></div></td>' +
      '<td class="mono" data-act="copy-appid" data-id="' + esc(g.appid) + '" title="' + esc(t('click_to_copy_appid')) + '">' + (copied ? esc(t('copied')) : esc(g.appid)) + '</td>' +
      '<td>' + (g.is_listener
        ? '<span class="badge accent">' + esc(t('manifest_listener')) + '</span>'
        : '<span class="badge ' + (MODE_CLS[g.mode] || '') + '">' + esc(modeLabel(g.mode)) + '</span>') + '</td>' +
      '</tr>';
  }

  function listHTML(list) {
    if (!list.length) return UI.empty('package', t('no_games'), t('search_game_or_appid'));
    if (state.view === 'table') {
      return '<div class="table-wrap"><table class="data-table"><thead><tr>' +
        [t('game_name'), t('appid'), t('mode')].map(function (x) { return '<th>' + esc(x) + '</th>'; }).join('') +
        '</tr></thead><tbody>' + list.map(gameTrHTML).join('') + '</tbody></table></div>' +
        '<div class="empty-state hidden" id="homeFilteredEmpty">' + ICON('search', 40) +
        '<span class="e-t">' + esc(t('no_games')) + '</span></div>';
    }
    var wrapClass = state.view === 'grid' ? 'game-grid' : 'game-list';
    return '<div class="' + wrapClass + '" id="gameListWrap">' + list.map(state.view === 'grid' ? gameCardHTML : gameRowHTML).join('') + '</div>' +
      '<div class="empty-state hidden" id="homeFilteredEmpty">' + ICON('search', 40) +
      '<span class="e-t">' + esc(t('no_games')) + '</span></div>';
  }

  function counts(list) {
    var c = { st: 0, ost: 0, gl: 0 };
    list.forEach(function (g) {
      if (g.source_type === 'st') c.st++;
      else if (g.source_type === 'ost') c.ost++;
      else if (g.source_type === 'gl') c.gl++;
    });
    return c;
  }

  function render(view, query) {
    B = FI.backend;
    if (query && query.q != null) state.query = String(query.q);
    var games = filteredGames();
    var c = counts(state.games);

    var viewSeg = '<div class="segmented">' +
      ['list', 'grid', 'table'].map(function (v) {
        return '<button type="button" class="seg' + (state.view === v ? ' on' : '') + '" data-group="home-view" data-value="' + v + '" title="' + v + '">' +
          ICON(v === 'list' ? 'list' : v === 'grid' ? 'grid' : 'table', 14) + '</button>';
      }).join('') + '</div>';

    var sortCombo = UI.comboHTML({
      id: 'homeSort', value: state.sort,
      options: [
        { value: 'default', label: t('default_sort') },
        { value: 'az', label: t('az_sort') },
        { value: 'za', label: t('za_sort') }
      ]
    });

    return '<div class="view-head"><h1>' + esc(t('installed_games_title')) + '</h1>' +
      '<span class="sub">' + esc(t('current_kernel')) + ': ' + esc(getKernelLabel(state.unlockerType)) + ' · ' +
      esc(t('games_total', { total: state.games.length })) + '</span>' +
      '<div class="head-actions">' +
      '<button class="btn" data-act="home-refresh">' + ICON('refresh', 16) + esc(t('refresh')) + '</button>' +
      '</div></div>' +

      '<div class="stat-grid mb-16">' +
      '<div class="card stat-card"><div class="s-label">' + esc(t('installed_games_title')) + '</div><div class="s-value">' + state.games.length + '</div><div class="s-sub">' + esc(t('games_total', { total: state.games.length })) + '</div></div>' +
      '<div class="card stat-card"><div class="s-label">SteamTools</div><div class="s-value">' + c.st + '</div><div class="s-sub">' + esc(t('steamtools_count', { count: c.st })) + '</div></div>' +
      '<div class="card stat-card"><div class="s-label">OpenSteamTools</div><div class="s-value">' + c.ost + '</div><div class="s-sub">' + esc(t('opensteamtools_count', { count: c.ost })) + '</div></div>' +
      '<div class="card stat-card"><div class="s-label">GreenLuma</div><div class="s-value">' + c.gl + '</div><div class="s-sub">' + esc(t('greenluma_count', { count: c.gl })) + '</div></div>' +
      '</div>' +

      '<div class="toolbar">' +
      '<div class="search-box">' + ICON('search', 15) +
      '<input class="text-input" id="homeSearch" placeholder="' + esc(t('search_game_or_appid')) + '" value="' + esc(state.query) + '" />' +
      '</div>' +
      '<span class="muted small">' + esc(t('view')) + '</span>' + viewSeg +
      '<div class="toolbar-right">' + sortCombo +
      '<button class="btn" data-act="home-get-names">' + ICON('globe', 16) + esc(t('get_names')) + '</button>' +
      '</div></div>' +

      (state.loading
        ? '<div class="empty-state">' + ICON('refresh', 30) + '<span class="e-t">' + esc(t('loading')) + '</span></div>'
        : listHTML(games));
  }

  function refreshListOnly() {
    var list = $('#homeList', root);
    if (list) { list.innerHTML = listHTML(filteredGames()); FI.ui.popIn(list); }
  }

  /* ---------------- 过滤（不重绘，避免输入焦点丢失） ---------------- */
  function applyFilter() {
    var q = String(state.query || '').toLowerCase().trim();
    var shown = 0;
    $$('[data-context="game"]', root).forEach(function (el) {
      var hit = !q || (el.dataset.search || '').indexOf(q) >= 0;
      el.style.display = hit ? '' : 'none';
      if (hit) shown++;
    });
    var emptyEl = $('#homeFilteredEmpty', root);
    if (emptyEl) cls(emptyEl, 'hidden', shown !== 0);
  }

  /* ---------------- 详情弹窗（GetGameDetails 全字段） ---------------- */
  function showDetail(id) {
    var g = state.games.filter(function (x) { return x.appid === id; })[0];
    if (!g) return;
    state.detail = g;
    state.detailData = null;
    state.detailLoading = true;
    var bodyHTML = function () {
      var d = state.detailData;
      var rows = [
        UI.metaRowHTML(t('appid'), g.appid),
        UI.metaRowHTML(t('source'), sourceLabel(g.source_type), false)
      ];
      if (g.source_type !== 'gl') rows.push(UI.metaRowHTML(t('mode'), modeLabel(g.mode), false));
      rows.push(UI.metaRowHTML(t('current_kernel'), getKernelLabel(state.unlockerType), false));
      if (d) {
        if (d.release_date) rows.push(UI.metaRowHTML(t('release_date'), d.release_date, false));
        if (d.developers && d.developers.length) rows.push(UI.metaRowHTML(t('developer'), d.developers.join(', '), false));
        if (d.publishers && d.publishers.length) rows.push(UI.metaRowHTML(t('publisher'), d.publishers.join(', '), false));
        if (d.genres && d.genres.length) rows.push(UI.metaRowHTML(t('genre'), d.genres.join(', '), false));
        if (d.categories && d.categories.length) rows.push(UI.metaRowHTML(t('tags'), d.categories.slice(0, 6).map(function (x) { return x.description; }).join(', '), false));
        rows.push(UI.metaRowHTML(t('price'), d.is_free ? t('free') : (d.price_overview && d.price_overview.final_formatted) || '-', false));
        if (d.metacritic && d.metacritic.score > 0) rows.push(UI.metaRowHTML(t('metacritic'), String(d.metacritic.score)));
        if (d.platforms) {
          var plats = [];
          if (d.platforms.windows) plats.push('Windows');
          if (d.platforms.mac) plats.push('Mac');
          if (d.platforms.linux) plats.push('Linux');
          rows.push(UI.metaRowHTML(t('platform'), plats.join(' / '), false));
        }
      }
      return '<div class="detail-head">' + coverHTML(g.appid, 'cover-lg') +
        '<div class="grow"><div class="strong" style="font-size:1rem">' + esc((d && d.name) || g.game_name) + '</div>' +
        '<div class="muted small mt-8">AppID ' + esc(g.appid) + ' · ' + esc(sourceLabel(g.source_type)) + '</div></div></div>' +
        (state.detailLoading ? '<div class="muted small mt-12">' + esc(t('loading')) + '…</div>' : '') +
        (d && d.short_description ? '<p class="muted small mt-12" style="line-height:1.7">' + esc(d.short_description) + '</p>' : '') +
        '<div class="divider"></div><div class="detail-rows">' + rows.join('') + '</div>';
    };
    var refresh = function () {
      var body = $('#dialogBox .dialog-body');
      if (body && state.detail === g) { body.innerHTML = bodyHTML(); FI.ui.popIn(body); }
    };
    UI.dialog({ title: t('view_details'), width: 560, body: bodyHTML() });
    B.call('GetGameDetails', g.appid).then(function (data) {
      if (state.detail !== g) return;
      state.detailData = data;
      state.detailLoading = false;
      refresh();
    }).catch(function () {
      if (state.detail !== g) return;
      state.detailLoading = false;
      refresh();
    });
  }

  /* ---------------- 右键菜单（对齐 GameContextMenu + 子菜单） ---------------- */
  function copyTextToClipboard(text) {
    B.call('CopyTextToClipboard', text).then(function (ok) {
      if (!ok && navigator.clipboard) return navigator.clipboard.writeText(text);
    }).catch(function () {
      U.copyText(text);
    });
  }

  function openContext(e, id) {
    var g = state.games.filter(function (x) { return x.appid === id; })[0];
    if (!g) return;

    function openFolder() {
      B.call('OpenGameFolder', g.appid, g.source_type).catch(function () {});
    }
    function editLua() {
      B.call('OpenLuaFile', g.appid, g.source_type).catch(function () {});
    }
    function removeGame() {
      UI.confirm(t('delete'), t('delete') + ': ' + g.game_name + ' ?', function () {
        B.call('RemoveGame', g.appid, g.source_type).then(function () { loadGames(state.sort); })
          .catch(function (err) { console.error('[home] remove failed:', err); });
      }, t('delete'));
    }
    function toggleVersion() {
      B.call('ToggleSTVersion', g.appid, g.source_type).then(function (res) {
        if (res && res.success) loadGames(state.sort);
        else if (res) UI.toast(res.message || '', 'error');
      }).catch(function (err) { console.error('[home] toggle failed:', err); });
    }

    var copySubmenu = [
      { label: t('copy_cover'), icon: 'image', onClick: function () {
        B.call('CopyImageToClipboard', g.appid).catch(function () {});
      } },
      { label: t('copy_cover_url'), icon: 'link', onClick: function () { copyTextToClipboard(coverUrl(g.appid)); } },
      { label: t('copy_appid'), icon: 'code', onClick: function () { copyTextToClipboard(g.appid); } },
      { label: t('copy_game_name'), icon: 'text', onClick: function () { copyTextToClipboard(g.game_name); } }
    ];
    var manifestSources = [
      { value: 'auto', label: t('manifest_source_auto') },
      { value: 'gmrc', label: 'GMRC' },
      { value: 'cysaw', label: 'Cysaw' },
      { value: 'github', label: 'GitHub' },
      { value: '20770407', label: '苏大妈' }
    ];
    var manifestSubmenu = manifestSources.map(function (s) {
      return { label: s.label, icon: 'database', onClick: function () {
        B.call('GetManifestAsync', g.appid, s.value, g.game_name).catch(function () {});
      } };
    });

    var items = g.is_listener ? [
      { label: t('open_location'), icon: 'folder', onClick: openFolder },
      { label: t('edit_lua'), icon: 'edit', onClick: editLua },
      { separator: true },
      { label: t('delete'), icon: 'trash', danger: true, onClick: removeGame }
    ] : [
      { label: t('view_details'), icon: 'info', onClick: function () { showDetail(id); } },
      { label: t('copy'), icon: 'copy', submenu: copySubmenu },
      { label: t('get_manifest'), icon: 'database', submenu: manifestSubmenu },
      { label: t('view_store_page'), icon: 'external', onClick: function () { FI.backend.Browser.OpenURL('https://store.steampowered.com/app/' + g.appid); } },
      { label: t('view_steamdb'), icon: 'database', onClick: function () { FI.backend.Browser.OpenURL('https://steamdb.info/app/' + g.appid); } },
      { label: t('open_location'), icon: 'folder', onClick: openFolder },
      { label: t('edit_lua'), icon: 'edit', disabled: g.source_type === 'gl', onClick: editLua },
      { label: t('switch_version_mode'), icon: 'restart', disabled: g.source_type === 'gl', onClick: toggleVersion },
      { separator: true },
      { label: t('delete'), icon: 'trash', danger: true, onClick: removeGame }
    ];
    UI.contextMenu(e.clientX, e.clientY, items);
  }

  /* ---------------- 事件 ---------------- */
  root.addEventListener('input', function (e) {
    if (e.target.id === 'homeSearch') { state.query = e.target.value; applyFilter(); }
  });
  root.addEventListener('contextmenu', function (e) {
    var el = e.target.closest ? e.target.closest('[data-context="game"]') : null;
    if (!el) return;
    e.preventDefault(); openContext(e, el.dataset.appid);
  });
  root.addEventListener('click', function (e) {
    var el = e.target.closest ? e.target.closest('[data-context="game"]') : null;
    if (el && !e.target.closest('button') && !e.target.closest('[data-act]')) showDetail(el.dataset.appid);
  });
  root.addEventListener('fi:chip', function (e) {
    if (e.detail.group !== 'home-view') return;
    state.view = e.detail.value; saveView(); FI.router.refresh();
  });
  root.addEventListener('fi:combo', function (e) {
    if (e.detail.wrap.id !== 'homeSort') return;
    state.sort = e.detail.value; saveSort(); loadGames(state.sort);
  });
  root.addEventListener('fi:action', function (e) {
    var d = e.detail, id = d.id;
    switch (d.act) {
      case 'home-refresh': loadGames(state.sort, true); break;
      case 'home-get-names': fetchMissingNames(); break;
      case 'game-detail': showDetail(id); break;
      case 'game-menu':
        var row = $('[data-context="game"][data-appid="' + id + '"]', root);
        var r = row ? row.getBoundingClientRect() : { left: 200, top: 200 };
        openContext({ clientX: Math.min(r.left + 40, window.innerWidth - 220), clientY: r.top + 30 }, id);
        break;
      case 'copy-name':
        var g1 = state.games.filter(function (x) { return x.appid === id; })[0];
        if (g1) { copyTextToClipboard(g1.game_name); flashCopied(id); }
        break;
      case 'copy-appid':
        copyTextToClipboard(id); flashCopied(id);
        break;
    }
  });

  function flashCopied(id) {
    state.copiedId = id;
    setTimeout(function () {
      state.copiedId = null;
      if (FI.router.current() === 'home') FI.router.refresh();
    }, 1200);
    FI.router.refresh();
  }

  /* ---------------- 全局事件（game:name:updated / game:cover:updated） ---------------- */
  FI.events = FI.events || { subs: [] };
  FI.events.subs.push(function (B) {
    B.on('game:name:updated', function (data) {
      if (!data) return;
      var g = gameById(data.appid);
      if (g) { g.game_name = data.name; patchGameCard(data.appid); }
    });
    B.on('game:cover:updated', function (data) {
      if (!data || !data.appid || state.coverMap[data.appid]) return;
      B.call('GetGameCoverBase64', data.appid).then(function (dataUrl) {
        if (!dataUrl) return;
        state.coverMap[data.appid] = dataUrl;
        patchGameCard(data.appid);
      }).catch(function () {});
    });
  });

  /* 首次进入页面时加载数据（loadGames 内部已按当前路由刷新 UI） */
  FI.pages = FI.pages || {};
  FI.pages.homeLoad = function () {
    state.loadedOnce = true;
    loadGames(state.sort);
  };

  FI.router.register('home', { render: render });
})(window.FI = window.FI || {});
