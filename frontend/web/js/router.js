/* ============================================================
   router.js —— Hash 路由 + NavigationView 指示条动画
   路由 / 视图切换与指示条 stretch/snap 动画参考《WinUI闹钟.html》
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;

  var MAIN_ITEMS = [
    { id: 'home', icon: 'home', key: 'home' },
    { id: 'search', icon: 'search', key: 'search' }
  ];
  var FEATURE_ITEMS = [
    { id: 'launcher', icon: 'gamepad', key: 'launcher' },
    { id: 'resources', icon: 'library', key: 'resources' },
    { id: 'cloudsave', icon: 'cloud', key: 'cloud_save' },
    { id: 'drm', icon: 'shield', key: 'drm' },
    { id: 'achievements', icon: 'trophy', key: 'achievements' },
    { id: 'steamless', icon: 'wrench', key: 'steamless' },
    { id: 'uplay', icon: 'gamepad', key: 'uplay' },
    { id: 'extract', icon: 'file', key: 'extract_lua' },
    { id: 'manifestmon', icon: 'eye', key: 'manifest_monitor' }
  ];
  /* 重启 Steam 之下依次是赞助、设置（由 renderSidebar 写入 #navFoot） */
  var BOTTOM_ITEMS = [
    { id: 'donate', icon: 'heart', key: 'donate' },
    { id: 'settings', icon: 'settings', key: 'settings' }
  ];
  var TAB_ITEMS = ['home', 'search', 'resources', 'achievements', 'settings'];

  var pages = {};
  var currentPage = 'home';
  var currentQuery = {};

  function allItems() { return MAIN_ITEMS.concat(FEATURE_ITEMS, BOTTOM_ITEMS); }
  function itemById(id) { return allItems().filter(function (x) { return x.id === id; })[0]; }

  function titleOf(id) {
    var it = itemById(id);
    if (!it) return id;
    var s = FI.t(it.key);
    return s === it.key ? id : s;
  }

  /* ---------- 侧栏 / 底部导航渲染 ---------- */
  function navItemHTML(it, active) {
    return '<button type="button" class="nav-item' + (active ? ' active' : '') + '" data-page="' + it.id + '" data-nav>' +
      ICON(it.icon, 18) + '<span>' + esc(titleOf(it.id)) + '</span></button>';
  }

  function renderSidebar() {
    var cfg = FI.store.get();
    var map = {};
    (cfg.sidebar || []).forEach(function (x) { map[x.id] = x; });
    var features = FEATURE_ITEMS.filter(function (it) {
      var c = map[it.id];
      return !c || c.visible !== false;
    }).sort(function (a, b) {
      var oa = map[a.id] ? map[a.id].order : 999;
      var ob = map[b.id] ? map[b.id].order : 999;
      return oa - ob;
    });

    var html = MAIN_ITEMS.map(function (it) { return navItemHTML(it, currentPage === it.id); }).join('') +
      '<div class="nav-sep"></div>' +
      '<div class="nav-group-label">功能</div>' +
      features.map(function (it) { return navItemHTML(it, currentPage === it.id); }).join('') +
      '<div class="nav-sep"></div>';
    $('#navMain').innerHTML = html;

    /* 重启 Steam 在最上，赞助与设置依次排在其下方 */
    var foot = $('#navFoot');
    if (foot) {
      foot.innerHTML = '<button class="nav-item" id="navRestart" data-act="restart-steam"></button>' +
        BOTTOM_ITEMS.map(function (it) { return navItemHTML(it, currentPage === it.id); }).join('');
    }

    var restart = $('#navRestart');
    restart.innerHTML = ICON('restart', 18) + '<span>' + esc(FI.t('restart_steam')) + '</span>';
    restart.className = 'nav-item';

    var themeBtnIcon = FI.store.resolvedMode() === 'dark' ? 'sun' : 'moon';
    $('#themeBtn').innerHTML = ICON(themeBtnIcon, 16);
    $('#themeBtn').title = FI.store.resolvedMode() === 'dark' ? '切换为浅色' : '切换为深色';
    $('#menuBtn').innerHTML = '<svg class="menu-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M3 6h18M3 12h18M3 18h18"/></svg>';
    $('.win-btn[data-act="win-min"]').innerHTML = ICON('minus', 12);
    $('.win-btn[data-act="win-max"]').innerHTML = ICON('maximize', 12);
    $('.win-btn[data-act="win-close"]').innerHTML = ICON('close', 12);

    $('#tabbar').innerHTML = TAB_ITEMS.map(function (id) {
      var it = itemById(id);
      return '<div class="tab' + (currentPage === id ? ' active' : '') + '" data-page="' + id + '" data-nav>' +
        ICON(it.icon, 20) + '<span>' + esc(titleOf(id)) + '</span></div>';
    }).join('');

    positionIndicator(currentPage);
  }

  /* ---------- NavigationView 指示条：stretch + snap ---------- */
  var IND_SIZE = 16;
  var EASE_OUT = 'cubic-bezier(0.1, 0.9, 0.2, 1)';
  var EASE_ACCEL = 'cubic-bezier(0.9, 0.1, 1, 0.2)';
  var resting = {};
  var animId = 0, prevEl = null, lastEl = null;

  function rectRel(el) {
    var tr = $('#navIndicatorTrack').getBoundingClientRect();
    var r = el.getBoundingClientRect();
    return { top: r.top - tr.top, bottom: r.top - tr.top + el.offsetHeight, height: el.offsetHeight };
  }
  function readY(fallback) {
    var ind = $('#navIndicator');
    var t = getComputedStyle(ind).transform;
    if (t && t !== 'none') {
      var m = t.match(/^matrix\((.+)\)$/);
      if (m) { var p = m[1].split(',').map(parseFloat); if (isFinite(p[5])) return p[5]; }
    }
    var sm = (resting.transform || '').match(/translateY\(([-\d.]+)px\)/);
    return sm ? parseFloat(sm[1]) : fallback;
  }
  function setResting(style) {
    var ind = $('#navIndicator');
    Object.keys(resting).forEach(function (k) { if (!(k in style)) ind.style[k] = ''; });
    Object.keys(style).forEach(function (k) { ind.style[k] = style[k]; });
    resting = style;
  }
  function nextAnim() {
    animId += 1;
    $('#navIndicator').getAnimations().forEach(function (a) { a.cancel(); });
    return animId;
  }
  function snapToFinal() {
    requestAnimationFrame(function () {
      if (!lastEl || !$('#navIndicatorTrack').contains(lastEl)) return;
      var r = rectRel(lastEl);
      var y = r.top + r.height / 2 - IND_SIZE / 2;
      setResting({ transform: 'translateY(' + y + 'px)', height: IND_SIZE + 'px', opacity: '1', transition: 'none' });
      nextAnim();
    });
  }
  function moveIndicatorTo(el) {
    prevEl = lastEl; lastEl = el;
    var target = rectRel(el);
    var newY = target.top + target.height / 2 - IND_SIZE / 2;
    if (resting.opacity === undefined || !prevEl) {
      nextAnim();
      setResting({ transform: 'translateY(' + newY + 'px)', height: IND_SIZE + 'px', opacity: '1' });
      return;
    }
    var oldY = readY(newY), dist = Math.abs(newY - oldY);
    if (dist < 1) { setResting({ transform: 'translateY(' + newY + 'px)', height: IND_SIZE + 'px', opacity: '1' }); return; }
    setResting({ transform: 'translateY(' + newY + 'px)', height: IND_SIZE + 'px', opacity: '1', transition: 'none' });
    var id = nextAnim();
    var edge = Math.min(oldY, newY);
    var anim = $('#navIndicator').animate([
      { transform: 'translateY(' + oldY + 'px)', height: IND_SIZE + 'px', offset: 0, easing: EASE_ACCEL },
      { transform: 'translateY(' + edge + 'px)', height: (dist + IND_SIZE) + 'px', offset: 0.333, easing: EASE_OUT },
      { transform: 'translateY(' + newY + 'px)', height: IND_SIZE + 'px', offset: 1 }
    ], { duration: 550, fill: 'forwards' });
    anim.onfinish = function () { if (id === animId) snapToFinal(); };
  }
  function positionIndicator(page) {
    var el = $('.nav-item[data-page="' + page + '"]');
    if (!el) return;
    moveIndicatorTo(el);
    $('#navIndicator').classList.add('visible');
  }

  /* ---------- 路由 ---------- */
  function register(id, page) { pages[id] = page; }

  var lastRendered = null; // 最近一次渲染的页面：同页 refresh 时跳过入场动画重播与滚动静默

  function goto(page, query, opts) {
    if (!pages[page]) page = 'home';
    query = query || {};
    var isRefresh = page === lastRendered;
    var content = $('#content');
    /* 同页重绘前先记下滚动位置：innerHTML 替换 / 节点高度变化都会让浏览器夹紧 scrollTop */
    var savedScroll = isRefresh && content ? content.scrollTop : 0;
    lastRendered = page;
    currentPage = page; currentQuery = query;
    $$('.nav-item[data-nav], .tab[data-nav]').forEach(function (el) { cls(el, 'active', el.dataset.page === page); });
    positionIndicator(page);

    $$('.view').forEach(function (v) {
      /* 同页重绘时保持目标视图的 active：一旦短暂 display:none，
         内容高度塌陷会把 #content 的 scrollTop 夹到 0（点壁纸回顶的根因） */
      if (isRefresh && v.id === 'view-' + page) return;
      v.classList.remove('active');
      /* 非活动视图清空 DOM：状态都保存在 FI.store / 各页 state，
         返回时按状态重渲染，避免隐藏节点干扰 document 级查询 */
      if (v.id !== 'view-' + page) v.innerHTML = '';
    });
    var view = $('#view-' + page);
    if (!view) return;
    if (isRefresh) {
      /* 同页重绘：绝不 remove/add active —— 一旦 .view 短暂 display:none，
         内容高度塌陷会把 #content 的 scrollTop 夹到 0（点壁纸回顶的根因）。
         no-anim 只打在新插入的 stagger 容器上，避免入场动画重播且不影响弹出动画。 */
      view.classList.remove('no-anim');
    } else {
      view.classList.remove('no-anim');
      view.classList.remove('active');
      void view.offsetWidth; // 页面切换时重播 entrance 动画
      view.classList.add('active');
    }

    try { view.innerHTML = pages[page].render(view, query) || ''; }
    catch (err) {
      if (window.console && console.error) console.error('[FI] render failed:', page, err);
      view.innerHTML = '<div class="empty-state">' +
        '<span class="e-t">页面渲染失败</span><span>' + esc(err.message) + '</span>' +
        '<button class="btn" style="margin-top:12px" data-act="reset-page-data">' +
        ICON('restart', 14) + '重置本地数据并重试</button></div>';
    }
    if (isRefresh) {
      $$('.stagger, .card-grid, .stat-grid', view).forEach(function (c) { c.classList.add('no-anim'); });
    }
    FI.ui.bind(view);

    if (isRefresh && content) {
      /* 立即恢复 + 布局稳定后二次校准：杜绝图片/字体/异步区块导致的高度变化再次顶回 */
      content.scrollTop = savedScroll;
      requestAnimationFrame(function () {
        if (content.scrollTop !== savedScroll) content.scrollTop = savedScroll;
      });
    } else if (content) {
      content.scrollTop = 0;
    }

    var sub = $('.titlebar .tb-sub');
    if (sub) sub.textContent = titleOf(page) + ' · FluentInstall · v' + (FI.data.version || '');

    if (!opts || !opts.fromHash) {
      var qs = Object.keys(query).length ? '?' + Object.keys(query).map(function (k) {
        return encodeURIComponent(k) + '=' + encodeURIComponent(query[k]);
      }).join('&') : '';
      var hash = '#/' + page + qs;
      if (location.hash !== hash) history.replaceState(null, '', hash);
    }
    if ($('#sidebar').classList.contains('open')) setPane(false);
  }

  function refresh() { goto(currentPage, currentQuery, { fromHash: true }); }

  function routeFromHash() {
    var r = U.parseHash(location.hash);
    goto(r.page, r.query, { fromHash: true });
  }

  function setPane(open) {
    cls($('#sidebar'), 'open', open);
    cls($('#navScrim'), 'show', open);
  }

  function init() {
    document.addEventListener('click', function (e) {
      var el = e.target.closest ? e.target.closest('[data-nav]') : null;
      if (el && el.dataset.page) goto(el.dataset.page, {});
    });
    $('#menuBtn').addEventListener('click', function () { setPane(true); });
    $('#navScrim').addEventListener('click', function () { setPane(false); });
    window.addEventListener('hashchange', routeFromHash);
    window.addEventListener('resize', function () { positionIndicator(currentPage); });
    document.addEventListener('fi:config', renderSidebar);
    renderSidebar();
    routeFromHash();
  }

  FI.router = {
    init: init, register: register, goto: goto, refresh: refresh,
    renderSidebar: renderSidebar, titleOf: titleOf,
    allItems: allItems, featureItems: function () { return FEATURE_ITEMS.slice(); },
    current: function () { return currentPage; },
    query: function () { return currentQuery; },
    setPane: setPane
  };
})(window.FI = window.FI || {});