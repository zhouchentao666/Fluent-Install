/* ============================================================
   pages.account.js —— 云存档 / 成就
   对应原 React 工程：
   - pages/CloudSavePage.tsx   → 路由 'cloudsave'
       GetCloudSaveStatus / GetRedirectedApps / FetchGameNamesBatch /
       EnableCloudSave / DisableCloudSave / SelectFolder / SetCloudSyncPath /
       ResetCloudSyncPath / OpenCloudSaveFolder /
       PreviewDeleteAppSaves / DeleteAppSaves
   - pages/AchievementPage.tsx → 路由 'achievements'
       ListAchievementGames / FetchGameNamesBatch / FetchGamesInfoBatch /
       EnsureGameCover / LoadGameAchievements / SaveGameAchievements /
       CloseAchievementSession
   全部动作来自真实后端绑定（FI.backend.call），无演示数据。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils, ICON = FI.icon, UI = FI.ui;
  var $ = U.$, $$ = U.$$, esc = U.esc;
  var t = FI.t;

  /* ---------------- 共用小工具 ---------------- */
  function errText(err) {
    return String(err && (err.message || err.msg) || err);
  }
  function spinIcon(size) {
    return '<span class="animate-spin" style="display:inline-flex">' + ICON('refresh', size) + '</span>';
  }
  function btn(icon, label) {
    return ICON(icon, 14) + '<span>' + esc(label) + '</span>';
  }
  function statusBox(st) {
    if (!st) return '';
    return '<div class="mb-16">' + UI.statusHTML(st.kind, st.title, st.message || '') + '</div>';
  }

  /* 封面 CDN 节点顺序与 React GameCover 完全一致 */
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

  /* =========================================================
     云存档（CloudSavePage）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-cloudsave');

    var R = {
      loading: false,
      busy: false,
      status: null,        // CloudSaveStatus
      apps: [],            // RedirectedApp[]
      names: {},           // appid -> 游戏名
      message: null,       // {kind, title, message}
      bound: false
    };

    function B() { return FI.backend; }

    function setMessage(kind, text) {
      R.message = text ? { kind: kind, title: text, message: '' } : null;
      patch();
    }

    function appName(app) {
      return R.names[app.app_id] || ('AppID ' + app.app_id);
    }

    function patchCloudName(appid, name) {
      var entry = $('[data-cloud-id="' + appid + '"]', root);
      if (!entry) return;
      var el = $('.cloud-name', entry);
      if (el && el.textContent !== name) el.textContent = name;
    }

    /* ---------- 数据加载（对齐 React refreshStatus + refreshApps） ---------- */
    function refreshAll(silent) {
      if (R.loading) return;
      R.loading = true;
      if (!silent) R.message = null;
      patch();
      Promise.all([
        B().call('GetCloudSaveStatus'),
        B().call('GetRedirectedApps')
      ]).then(function (rs) {
        R.status = rs[0] || null;
        R.apps = rs[1] || [];
        patch();
        /* 批量解析游戏名：一次 RPC 由后端并发解析，只回填对应行 */
        var pending = R.apps.filter(function (app) {
          return R.names[app.app_id] == null;
        }).map(function (app) {
          R.names[app.app_id] = null;
          return String(app.app_id);
        });
        if (pending.length) {
          B().call('FetchGameNamesBatch', pending).then(function (map) {
            map = map || {};
            Object.keys(map).forEach(function (appid) {
              var name = map[appid];
              if (!name) return;
              R.names[appid] = name;
              patchCloudName(appid, name);
            });
          }).catch(function () { /* 名称解析失败保留 AppID 占位 */ });
        }
      }).catch(function (err) {
        R.message = { kind: 'error', title: t('load_failed'), message: errText(err) };
      }).then(function () {
        R.loading = false;
        patch();
      });
    }

    /* ---------- 渲染 ---------- */
    function toggleCard() {
      var enabled = !!(R.status && R.status.enabled);
      return '<div class="card card-pad mb-16"><div class="row gap-16" style="width:100%;align-items:center">' +
        '<span class="cloud-icon' + (enabled ? ' on' : '') + '">' + ICON('cloud', 26) + '</span>' +
        '<div class="grow">' +
        '<div class="strong">' + esc(t('cloud_save')) + '</div>' +
        '<div class="muted small">' + esc(enabled
          ? '已开启 · Lua 游戏存档将重定向到本地目录'
          : '关闭 · 开启后 Lua 游戏存档将重定向到本地目录') + '</div>' +
        '</div>' +
        '<button type="button" class="toggle' + (enabled ? ' on' : '') + '" data-toggle id="cloudEnabled"' +
        (R.busy || R.loading ? ' aria-disabled="true" style="opacity:.5"' : '') +
        ' aria-label="' + esc(t('cloud_save')) + '">' +
        '<span class="t-track"></span><span class="t-knob"><span class="t-thumb"></span></span></button>' +
        '</div></div>';
    }

    function pathCard() {
      var path = (R.status && R.status.sync_path) || '未配置';
      return '<div class="card card-pad mb-16"><div class="row gap-8" style="width:100%;align-items:center">' +
        '<div class="grow" style="min-width:0">' +
        '<div class="strong small">本地重定向目录</div>' +
        '<div class="mono muted tiny ellipsis" title="' + esc(path) + '">' + esc(path) + '</div>' +
        '</div>' +
        '<button type="button" class="btn" data-act="cloud-browse"' + (R.busy ? ' disabled' : '') + '>' +
        btn('folder', '自定义') + '</button>' +
        '<button type="button" class="btn" data-act="cloud-reset"' + (R.busy ? ' disabled' : '') + '>' +
        btn('restart', '重置') + '</button>' +
        '</div></div>';
    }

    function appsCard() {
      var list = R.apps;
      var body;
      if (!list.length) {
        body = '<div class="muted small" style="text-align:center;padding:28px 0">' + esc(
          R.status && R.status.enabled
            ? '暂无已重定向游戏：启用后进游戏存一次档即会出现在列表'
            : '请先开启云存档功能') + '</div>';
      } else {
        body = '<div class="stack-tight">' + list.map(function (app) {
          return '<div class="cloud-entry" data-cloud-id="' + esc(app.app_id) + '">' +
            '<div class="grow">' +
            '<div class="strong small ellipsis cloud-name">' + esc(appName(app)) + '</div>' +
            (app.last_save_time
              ? '<div class="muted tiny mono">上次存档: ' + esc(app.last_save_time) + '</div>'
              : '') +
            '</div>' +
            '<button type="button" class="btn" data-act="cloud-folder" data-id="' + esc(app.app_id) + '">' +
            btn('folder', '打开路径') + '</button>' +
            '<button type="button" class="btn btn-danger" data-act="cloud-delete" data-id="' + esc(app.app_id) + '"' +
            (R.busy ? ' disabled' : '') + '>' + btn('trash', '删除存档') + '</button>' +
            '</div>';
        }).join('') + '</div>';
      }
      return '<div class="card card-pad">' +
        '<div class="row" style="justify-content:space-between;margin-bottom:12px">' +
        '<div class="strong small">已重定向游戏（共 ' + list.length + ' 个）</div>' +
        '</div>' + body + '</div>';
    }

    function bodyHTML() {
      return toggleCard() + pathCard() + statusBox(R.message) + appsCard();
    }

    function patch() {
      var box = $('#cloudBody', root);
      if (!box) return;
      box.innerHTML = bodyHTML();
      FI.ui.popIn(box);
      UI.bind(box);
    }

    function render() {
      ensureEvents();
      refreshAll(true);
      return '<div class="view-head"><h1>' + esc(t('cloud_save')) + '</h1>' +
        '<span class="sub">将 Lua 游戏的 Steam 云存档重定向到本地目录，以修复云存档报错问题</span>' +
        '<div class="head-actions"><button type="button" class="btn" data-act="cloud-refresh"' +
        (R.loading || R.busy ? ' disabled' : '') + '>' +
        (R.loading ? spinIcon(15) : ICON('refresh', 15)) + '<span>' + esc(t('refresh')) + '</span></button></div></div>' +
        '<div id="cloudBody">' + bodyHTML() + '</div>';
    }

    /* ---------- 动作 ---------- */
    function toggleCloud() {
      if (R.busy || R.loading || !R.status) return;
      R.busy = true;
      R.message = null;
      patch();
      var p = R.status.enabled ? B().call('DisableCloudSave') : B().call('EnableCloudSave', '');
      p.then(function (res) {
        res = res || {};
        R.busy = false;
        if (res.success) {
          R.message = { kind: 'success', title: res.message || '', message: '' };
          refreshAll(true);
        } else {
          R.message = { kind: 'error', title: res.message || '操作失败', message: '' };
          patch();
        }
      }).catch(function (err) {
        R.busy = false;
        R.message = { kind: 'error', title: errText(err), message: '' };
        patch();
      });
    }

    function browseSyncPath() {
      if (R.busy) return;
      R.busy = true;
      R.message = null;
      patch();
      B().call('SelectFolder').then(function (selected) {
        if (!selected) { R.busy = false; patch(); return; }
        return B().call('SetCloudSyncPath', selected).then(function (res) {
          res = res || {};
          R.busy = false;
          if (res.success) {
            R.message = { kind: 'success', title: res.message || '', message: '' };
            refreshAll(true);
          } else {
            R.message = { kind: 'error', title: res.message || '设置失败', message: '' };
            patch();
          }
        });
      }).catch(function (err) {
        R.busy = false;
        R.message = { kind: 'error', title: errText(err), message: '' };
        patch();
      });
    }

    function resetSyncPath() {
      if (R.busy) return;
      R.busy = true;
      R.message = null;
      patch();
      B().call('ResetCloudSyncPath').then(function (res) {
        res = res || {};
        R.busy = false;
        if (res.success) {
          R.message = { kind: 'success', title: res.message || '', message: '' };
          refreshAll(true);
        } else {
          R.message = { kind: 'error', title: res.message || '重置失败', message: '' };
          patch();
        }
      }).catch(function (err) {
        R.busy = false;
        R.message = { kind: 'error', title: errText(err), message: '' };
        patch();
      });
    }

    function openFolder(id) {
      B().call('OpenCloudSaveFolder', Number(id)).then(function (res) {
        res = res || {};
        if (!res.success) setMessage('error', res.message || '打开失败');
      }).catch(function (err) { setMessage('error', errText(err)); });
    }

    function deleteSaves(id) {
      if (R.busy) return;
      var app = R.apps.filter(function (a) { return String(a.app_id) === String(id); })[0];
      if (!app) return;
      UI.confirm('删除存档', '确定要删除《' + appName(app) + '》的全部存档吗？删除前会自动备份，可在备份目录中恢复。', function () {
        R.busy = true;
        R.message = null;
        patch();
        B().call('PreviewDeleteAppSaves', Number(id)).then(function (preview) {
          preview = preview || {};
          if (!preview.targets || !preview.targets.length) {
            R.busy = false;
            R.message = { kind: 'warning', title: '没有可删除的存档', message: '' };
            patch();
            return;
          }
          return B().call('DeleteAppSaves', Number(id)).then(function (res) {
            res = res || {};
            R.busy = false;
            R.message = { kind: res.success ? 'success' : 'error', title: res.message || '', message: '' };
            if (res.success) refreshAll(true); else patch();
          });
        }).catch(function (err) {
          R.busy = false;
          R.message = { kind: 'error', title: errText(err), message: '' };
          patch();
        });
      }, t('delete'));
    }

    /* ---------- 事件 ---------- */
    function ensureEvents() {
      if (R.bound || !FI.backend) return;
      R.bound = true;
    }

    root.addEventListener('fi:toggle', function (e) {
      if (!e.detail.el || e.detail.el.id !== 'cloudEnabled') return;
      if (R.loading || !R.status) return;
      toggleCloud();
    });

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'cloud-refresh': refreshAll(false); break;
        case 'cloud-browse': browseSyncPath(); break;
        case 'cloud-reset': resetSyncPath(); break;
        case 'cloud-folder': openFolder(d.id); break;
        case 'cloud-delete': deleteSaves(d.id); break;
      }
    });

    FI.router.register('cloudsave', { render: render });
  })();

  /* =========================================================
     成就（AchievementPage + AchievementEditor）
     ========================================================= */
  (function () {
    var root = document.getElementById('view-achievements');

    var saved = FI.store.getData('achievements.state', { query: '', manual: '' });

    var R = {
      games: [],
      loading: false,
      error: '',
      query: saved.query || '',
      manual: saved.manual || '',
      cover: {},           // appid -> {urls, idx, failed, fallback, ensured}
      editor: null,        // 编辑器状态（null = 关闭）
      bound: false
    };

    function B() { return FI.backend; }
    function saveState() {
      FI.store.setData('achievements.state', { query: R.query, manual: R.manual });
    }

    function isPlaceholderName(name) {
      return /^AppID\s/i.test(name || '') || String(name || '').trim() === '';
    }
    function fmtTime(unix) {
      if (!unix) return '';
      try { return new Date(unix * 1000).toLocaleString(); } catch (e) { return ''; }
    }

    /* ---------- 封面（对齐 React GameCover） ---------- */
    function ensureCover(appid) {
      var st = R.cover[appid];
      if (st) return st;
      st = {
        urls: COVER_CDNS.map(function (tpl) { return tpl.replace('{id}', encodeURIComponent(appid)); }),
        idx: 0,
        failed: false,
        fallback: '',
        ensured: false
      };
      R.cover[appid] = st;
      return st;
    }
    function coverHTML(appid) {
      var st = ensureCover(appid);
      var src = st.fallback || st.urls[st.idx] || '';
      return '<div class="cover cover-card" data-ach-cover="' + esc(appid) + '" style="' + U.coverStyle(appid) +
        ';height:auto;width:100%;aspect-ratio:460/215">' +
        '<span class="cover-mark">' + esc(String(appid).charAt(0)) + '</span>' +
        (st.failed ? '' :
          '<img class="fi-ach-cover" data-appid="' + esc(appid) + '" alt="" loading="lazy" draggable="false" src="' + esc(src) + '"' +
          ' style="position:absolute;inset:0;z-index:2;width:100%;height:100%;object-fit:cover" />') +
        '</div>';
    }

    root.addEventListener('error', function (e) {
      var img = e.target;
      if (!img || !img.classList || !img.classList.contains('fi-ach-cover')) return;
      var appid = img.dataset.appid;
      var st = R.cover[appid];
      if (!st) return;
      st.idx += 1;
      if (st.idx < st.urls.length) { img.src = st.urls[st.idx]; return; }
      if (!st.ensured) {
        st.ensured = true;
        img.style.display = 'none';
        B().call('EnsureGameCover', appid).then(function (dataUrl) {
          if (dataUrl) {
            st.fallback = dataUrl;
            st.idx = 0;
            st.failed = false;
            $$('img.fi-ach-cover[data-appid="' + appid + '"]', root).forEach(function (im) {
              im.src = dataUrl;
              im.style.display = '';
            });
          } else {
            st.failed = true;
          }
        }).catch(function () {
          st.failed = true;
        });
      } else {
        st.failed = true;
        img.style.display = 'none';
      }
    }, true);

    /* ---------- 数据加载 ---------- */
    function loadGames() {
      if (R.loading) return;
      R.loading = true;
      R.error = '';
      patchGrid();
      B().call('ListAchievementGames').then(function (list) {
        R.games = list || [];
        R.loading = false;
        patchGrid();
        resolveNames();
        prefetchCovers();
      }).catch(function (err) {
        R.loading = false;
        R.error = t('load_failed') + ': ' + errText(err);
        patchGrid();
      });
    }

    /* 批量解析占位名：一次 RPC 由后端 8 并发解析，替代原来的串行链 */
    function resolveNames() {
      var pending = R.games.filter(function (g) { return isPlaceholderName(g.name); });
      if (!pending.length) return;
      B().call('FetchGameNamesBatch', pending.map(function (g) { return g.appid; })).then(function (map) {
        Object.keys(map || {}).forEach(function (appid) {
          var name = map[appid];
          if (!name) return;
          var g = R.games.filter(function (x) { return x.appid === appid; })[0];
          if (g) g.name = name;
          if (R.editor && R.editor.game && R.editor.game.appid === appid) {
            R.editor.game.name = name;
            renderEditor();
          }
          patchGameName(appid, name);
        });
      }).catch(function () { /* 名称获取失败保留占位 */ });
    }

    /* 批量补全封面：后端 6 并发、本地缓存优先，结果直接替换 img，不重绘整页 */
    var coverSeq = 0;
    function prefetchCovers() {
      var seq = ++coverSeq;
      var ids = R.games.map(function (g) { return g.appid; }).filter(function (id) {
        var st = R.cover[id];
        return id && !(st && st.fallback);
      });
      if (!ids.length) return;
      var chunks = U.chunk(ids, 12);
      var next = 0;
      function worker() {
        if (seq !== coverSeq || next >= chunks.length) return Promise.resolve();
        var part = chunks[next++];
        return B().call('FetchGamesInfoBatch', part).then(function (map) {
          if (seq === coverSeq) applyBatchInfo(map || {});
          return worker();
        }).catch(function () { return worker(); });
      }
      Promise.all([worker(), worker()]);
    }

    function applyBatchInfo(map) {
      Object.keys(map).forEach(function (appid) {
        var info = map[appid];
        if (!info) return;
        var st = ensureCover(appid);
        if (info.cover) {
          st.fallback = info.cover;
          st.idx = 0;
          st.failed = false;
          $$('img.fi-ach-cover[data-appid="' + appid + '"]', root).forEach(function (img) {
            /* CDN 已成功加载就保留，只有失败/未加载时才换成后端本地封面 */
            if (img.complete && img.naturalWidth > 0) return;
            img.src = info.cover;
            img.style.display = '';
          });
        }
        if (info.name && !isPlaceholderName(info.name)) {
          var g = R.games.filter(function (x) { return x.appid === appid; })[0];
          if (g) g.name = info.name;
          if (R.editor && R.editor.game && R.editor.game.appid === appid) {
            R.editor.game.name = info.name;
            renderEditor();
          }
          patchGameName(appid, info.name);
        }
      });
    }

    function patchGameName(appid, name) {
      var card = $('[data-act="ach-pick"][data-id="' + appid + '"]', root);
      if (!card) return;
      var el = $('.strong.small', card);
      if (el && el.textContent !== name) el.textContent = name;
    }

    /* ---------- 列表渲染 ---------- */
    function filteredGames() {
      var kw = R.query.trim().toLowerCase();
      if (!kw) return R.games;
      return R.games.filter(function (g) {
        return String(g.name || '').toLowerCase().indexOf(kw) >= 0 || String(g.appid).indexOf(kw) >= 0;
      });
    }

    function gridHTML() {
      if (R.loading) {
        return '<div class="empty-state">' + ICON('refresh', 32) + '<span class="e-t">' + esc(t('loading')) + '</span></div>';
      }
      var list = filteredGames();
      if (!list.length) {
        return '<div class="empty-state">' + ICON('trophy', 40) + '<span class="e-t">' + esc(t('achievement_no_games')) + '</span></div>';
      }
      return '<div class="ach-grid">' + list.map(function (g) {
        return '<button type="button" class="ach-grid-card" data-act="ach-pick" data-id="' + esc(g.appid) + '">' +
          coverHTML(g.appid) +
          '<div class="strong small" style="min-height:2.5em;line-height:1.25;overflow:hidden">' + esc(g.name) + '</div>' +
          '<div class="muted tiny">' + esc(t('appid')) + ': ' + esc(g.appid) + '</div>' +
          '<div class="row gap-8" style="flex-wrap:wrap;margin-top:6px">' +
          (g.has_schema ? '<span class="badge accent">' + esc(t('achievement_has_data')) + '</span>' : '') +
          (g.is_installed && !g.has_schema ? '<span class="badge">' + esc(t('achievement_installed')) + '</span>' : '') +
          '</div></button>';
      }).join('') + '</div>';
    }

    function patchGrid() {
      var box = $('#achGrid', root);
      if (!box) return;
      box.innerHTML = gridHTML();
      FI.ui.popIn(box);
      UI.bind(box);
    }

    function render() {
      ensureEvents();
      loadGames();
      return '<div class="view-head"><h1>' + ICON('trophy', 20) + ' ' + esc(t('achievements')) + '</h1>' +
        '<span class="sub">' + esc(t('achievement_subtitle')) + '</span>' +
        '<div class="head-actions"><button type="button" class="btn" data-act="ach-refresh"' +
        (R.loading ? ' disabled' : '') + '>' +
        (R.loading ? spinIcon(15) : ICON('refresh', 15)) + '<span>' + esc(t('refresh')) + '</span></button></div></div>' +
        '<div class="toolbar">' +
        '<div class="search-box">' + ICON('search', 15) +
        '<input class="text-input" id="achSearch" placeholder="' + esc(t('achievement_search')) + '" value="' + esc(R.query) + '" /></div>' +
        '<input class="text-input" id="achManualAppid" style="max-width:220px" placeholder="' +
        esc(t('achievement_appid_placeholder')) + '" value="' + esc(R.manual) + '" />' +
        '<button type="button" class="btn btn-accent" data-act="ach-open">' +
        btn('external', t('achievement_open')) + '</button>' +
        '</div>' +
        (R.error
          ? '<div class="mb-16">' + UI.statusHTML('error', t('load_failed'), R.error) + '</div>'
          : '') +
        '<div id="achGrid">' + gridHTML() + '</div>';
    }

    /* ---------- 编辑器 ---------- */
    function editorIsDirty() {
      var E = R.editor;
      if (!E) return false;
      return E.items.some(function (a) { return a.achieved !== E.originals[a.id]; });
    }
    function editorChanges() {
      var E = R.editor;
      if (!E) return [];
      return E.items
        .filter(function (a) { return a.achieved !== E.originals[a.id]; })
        .map(function (a) { return { id: a.id, achieved: a.achieved }; });
    }

    function openEditor(game) {
      R.editor = {
        game: game,
        items: [],
        originals: {},
        loading: true,
        saving: false,
        error: '',
        notice: '',
        info: ''
      };
      buildEditor();
      document.addEventListener('keydown', onEditorKey);
      loadAchievements();
    }

    function closeEditor() {
      var E = R.editor;
      if (!E) return;
      if (E.saving) return;
      var doClose = function () {
        var appid = E.game && E.game.appid;
        R.editor = null;
        var ov = $('#achEditorOverlay');
        if (ov) ov.remove();
        document.removeEventListener('keydown', onEditorKey);
        if (appid && FI.backend) {
          FI.backend.call('CloseAchievementSession', String(appid)).catch(function () { /* ignore */ });
        }
      };
      if (editorIsDirty()) {
        UI.confirm('关闭', t('achievement_discard_confirm'), doClose);
      } else {
        doClose();
      }
    }

    function onEditorKey(e) {
      if (e.key !== 'Escape') return;
      /* 确认对话框打开时（z-index 更高），Esc 交给对话框处理 */
      var scrim = $('#dialogScrim');
      if (scrim && scrim.classList.contains('show')) return;
      e.preventDefault();
      closeEditor();
    }

    function buildEditor() {
      var ov = document.createElement('div');
      ov.id = 'achEditorOverlay';
      /* z-index 低于 #dialogScrim（200）：编辑器内的确认框必须能盖在它上面 */
      ov.style.cssText = 'position:fixed;inset:0;z-index:150;display:flex;align-items:center;justify-content:center;' +
        'background:rgba(0,0,0,.32);backdrop-filter:blur(4px);padding:24px';
      ov.innerHTML = '<div id="achEditorPanel" class="card" style="width:100%;max-width:900px;max-height:88vh;' +
        'display:flex;flex-direction:column;overflow:hidden;padding:0;border-radius:16px;' +
        'box-shadow:0 24px 70px rgba(0,0,0,.35)"></div>';
      document.body.appendChild(ov);

      ov.addEventListener('click', function (e) {
        if (e.target === ov) closeEditor();
      });

      var panel = $('#achEditorPanel', ov);
      panel.addEventListener('fi:action', function (e) {
        var d = e.detail;
        switch (d.act) {
          case 'ach-close': closeEditor(); break;
          case 'ach-unlock-all': applyAll('unlock'); break;
          case 'ach-lock-all': applyAll('lock'); break;
          case 'ach-invert': applyAll('invert'); break;
          case 'ach-editor-reload': loadAchievements(); break;
          case 'ach-save': saveAchievements(); break;
        }
      });
      panel.addEventListener('fi:toggle', function (e) {
        var el = e.detail.el;
        if (!el || !el.dataset.achId || !R.editor) return;
        var item = R.editor.items.filter(function (a) { return a.id === el.dataset.achId; })[0];
        if (!item) return;
        item.achieved = !!e.detail.on;
        if (R.editor.notice) {
          R.editor.notice = '';
          var notice = $('#achEditorNotice', panel);
          if (notice) notice.remove();
        }
        patchEditorRow(el.closest ? el.closest('.ach-row') : null, item);
        patchEditorSummary();
      });

      renderEditor();
    }

    function loadAchievements() {
      var E = R.editor;
      if (!E) return;
      E.loading = true;
      E.error = '';
      E.notice = '';
      E.info = '';
      renderEditor();
      B().call('LoadGameAchievements', E.game.appid).then(function (res) {
        if (!R.editor) return;
        res = res || {};
        E.loading = false;
        if (res.error) {
          E.error = res.error;
          E.items = [];
          E.originals = {};
          E.info = res.message || '';
        } else {
          /* 复制一份，避免直接改动绑定返回值 */
          E.items = (res.achievements || []).map(function (a) { return Object.assign({}, a); });
          E.originals = {};
          E.items.forEach(function (a) { E.originals[a.id] = a.achieved; });
          if (!E.items.length) E.info = res.message || t('achievement_empty');
        }
        renderEditor();
      }).catch(function (err) {
        if (!R.editor) return;
        E.loading = false;
        E.error = errText(err);
        renderEditor();
      });
    }

    function applyAll(mode) {
      var E = R.editor;
      if (!E || E.loading || E.saving || !E.items.length) return;
      E.items.forEach(function (a) {
        if (mode === 'unlock') a.achieved = true;
        else if (mode === 'lock') a.achieved = false;
        else a.achieved = !a.achieved;
      });
      E.notice = '';
      renderEditor();
    }

    function saveAchievements() {
      var E = R.editor;
      if (!E || E.saving || E.loading) return;
      var changes = editorChanges();
      if (!changes.length) return;
      E.saving = true;
      E.error = '';
      E.notice = '';
      renderEditor();
      B().call('SaveGameAchievements', { appid: E.game.appid, achievements: changes }).then(function (res) {
        if (!R.editor) return;
        res = res || {};
        E.saving = false;
        if (!res.success) {
          E.error = res.message || t('achievement_save_failed');
          renderEditor();
          return;
        }
        var now = Math.floor(Date.now() / 1000);
        var changed = {};
        changes.forEach(function (c) { changed[c.id] = true; });
        E.items.forEach(function (a) {
          if (changed[a.id] && a.achieved && !a.unlock_time) a.unlock_time = now;
        });
        changes.forEach(function (c) { E.originals[c.id] = c.achieved; });
        E.notice = t('achievement_saved');
        renderEditor();
      }).catch(function (err) {
        if (!R.editor) return;
        E.saving = false;
        E.error = errText(err);
        renderEditor();
      });
    }

    function editorBodyHTML(E) {
      var game = E.game;
      var total = E.items.length;
      var unlocked = E.items.filter(function (a) { return a.achieved; }).length;
      var pct = total ? Math.round(unlocked / total * 100) : 0;
      var dirty = editorIsDirty();
      var disabled = E.loading || E.saving;

      var head = '<div style="display:flex;align-items:flex-start;gap:16px;padding:20px 22px;border-bottom:1px solid var(--border)">' +
        '<div style="min-width:0;flex:1">' +
        '<h2 style="font-size:1.0625rem;font-weight:600;display:flex;align-items:center;gap:8px;min-width:0">' +
        '<span style="color:var(--accent);display:inline-flex">' + ICON('trophy', 18) + '</span>' +
        '<span class="ellipsis">' + esc(game.name) + '</span></h2>' +
        '<div class="tiny muted" style="margin-top:4px">' + esc(t('appid')) + ': ' + esc(game.appid) + '</div>' +
        (!E.loading && total
          ? '<div class="row gap-12" style="margin-top:10px;align-items:center">' +
            '<div class="progress" id="achEditorProgress" style="max-width:220px"><span style="width:' + pct + '%"></span></div>' +
            '<span class="tiny muted" id="achEditorCount">' + esc(t('achievement_unlocked_count', { done: unlocked, total: total })) + '</span>' +
            '</div>'
          : '') +
        '</div>' +
        '<button type="button" class="icon-btn" data-act="ach-close" title="' + esc(t('cancel')) + '">' +
        ICON('close', 15) + '</button></div>';

      var tools = '<div style="display:flex;flex-wrap:wrap;align-items:center;gap:8px;padding:10px 22px;border-bottom:1px solid var(--border)">' +
        '<button type="button" class="btn" data-act="ach-unlock-all"' + (disabled || !total ? ' disabled' : '') + '>' +
        btn('unlock', t('achievement_unlock_all')) + '</button>' +
        '<button type="button" class="btn" data-act="ach-lock-all"' + (disabled || !total ? ' disabled' : '') + '>' +
        btn('lock', t('achievement_lock_all')) + '</button>' +
        '<button type="button" class="btn" data-act="ach-invert"' + (disabled || !total ? ' disabled' : '') + '>' +
        btn('restart', t('achievement_invert')) + '</button>' +
        '<span style="flex:1"></span>' +
        '<button type="button" class="btn" data-act="ach-editor-reload"' + disabled + '>' +
        (E.loading ? spinIcon(14) : ICON('refresh', 14)) + '<span>' + esc(t('achievement_reload')) + '</span></button>' +
        '<button type="button" class="btn btn-accent" id="achEditorSave" data-act="ach-save"' + (disabled || !dirty ? ' disabled' : '') + '>' +
        btn('check', E.saving ? t('achievement_saving') : t('achievement_save')) + '</button></div>';

      var msg = '';
      if (E.error) msg += '<div style="padding:10px 22px 0">' + UI.statusHTML('error', E.error, '') + '</div>';
      if (E.notice) msg += '<div id="achEditorNotice" style="padding:10px 22px 0">' + UI.statusHTML('success', E.notice, '') + '</div>';
      if (!E.error && !E.notice && E.info) msg += '<div style="padding:10px 22px 0">' + UI.statusHTML('info', E.info, '') + '</div>';

      var list;
      if (E.loading) {
        list = '<div class="empty-state">' + ICON('refresh', 32) + '<span class="e-t">' + esc(t('achievement_loading')) + '</span></div>';
      } else if (!E.items.length) {
        list = '<div class="empty-state">' + ICON('trophy', 36) + '<span class="e-t">' + esc(t('achievement_empty')) + '</span></div>';
      } else {
        list = E.items.map(function (a) {
          var revealHidden = a.hidden && !a.achieved;
          var name = revealHidden ? t('achievement_hidden') : a.name;
          var desc = revealHidden ? t('achievement_hidden_desc') : a.description;
          var unlockedAt = a.achieved && a.unlock_time > 0
            ? t('achievement_unlocked_at', { time: fmtTime(a.unlock_time) })
            : t('achievement_locked');
          var iconBox;
          if (a.icon) {
            iconBox = '<span style="width:40px;height:40px;flex:none;border-radius:8px;overflow:hidden;background:var(--input-bg)">' +
              '<img src="' + esc(a.icon) + '" alt="" loading="lazy" draggable="false" onerror="this.style.display=\'none\'" style="width:100%;height:100%;object-fit:cover' +
              (a.achieved ? '' : ';filter:grayscale(1);opacity:.6') + '" /></span>';
          } else {
            iconBox = '<span class="a-icon" style="width:40px;height:40px;flex:none">' +
              ICON(a.achieved ? 'trophy' : 'lock', 18) + '</span>';
          }
          return '<div class="ach-row' + (a.achieved ? ' unlocked' : '') + '" data-ach-row="' + esc(a.id) + '" style="border:1px solid var(--border);' +
            'border-radius:10px;background:' + (a.achieved ? 'var(--accent-soft)' : 'var(--input-bg)') + '">' +
            iconBox +
            '<div class="grow" style="min-width:0">' +
            '<div class="row gap-8" style="align-items:center;min-width:0">' +
            '<span class="a-name ellipsis">' + esc(name) + '</span>' +
            '<span class="a-hidden-mark" style="display:' + (revealHidden ? 'inline-flex' : 'none') + '">' + ICON('eye', 13) + '</span>' +
            '<span class="a-check" style="display:' + (a.achieved ? 'inline-flex' : 'none') + ';color:var(--success)">' + ICON('circleCheck', 15) + '</span>' +
            '</div>' +
            '<div class="a-desc" style="overflow:hidden;display:' + (desc ? 'block' : 'none') + '">' + esc(desc || '') + '</div>' +
            '<div class="tiny muted a-time" style="margin-top:4px;opacity:.75">' + esc(unlockedAt) + '</div>' +
            '</div>' +
            '<button type="button" class="toggle' + (a.achieved ? ' on' : '') + '" data-toggle data-ach-id="' + esc(a.id) + '"' +
            (E.saving ? ' style="opacity:.5"' : '') + ' aria-label="' + esc(name) + '">' +
            '<span class="t-track"></span><span class="t-knob"><span class="t-thumb"></span></span></button>' +
            '</div>';
        }).join('');
      }

      return head + tools + msg +
        '<div id="achEditorScroll" class="custom-scrollbar" style="flex:1;min-height:0;overflow-y:auto;padding:16px 22px;' +
        'display:flex;flex-direction:column;gap:8px">' + list + '</div>';
    }

    function renderEditor() {
      var panel = $('#achEditorPanel');
      if (!panel || !R.editor) return;
      var scroll = $('#achEditorScroll');
      var top = scroll ? scroll.scrollTop : 0;
      panel.innerHTML = editorBodyHTML(R.editor);
      FI.ui.popIn(panel);
      UI.bind(panel);
      var next = $('#achEditorScroll');
      if (next) next.scrollTop = top;
    }

    /* 只更新被切换的那一行与顶部统计：成就很多时避免整列表 DOM 重建 */
    function patchEditorRow(row, a) {
      if (!row) return;
      var unlocked = !!a.achieved;
      if (unlocked) row.classList.add('unlocked'); else row.classList.remove('unlocked');
      row.style.background = unlocked ? 'var(--accent-soft)' : 'var(--input-bg)';
      var toggle = $('[data-toggle]', row);
      if (toggle) { if (unlocked) toggle.classList.add('on'); else toggle.classList.remove('on'); }
      var revealHidden = a.hidden && !unlocked;
      var nameEl = $('.a-name', row);
      if (nameEl) nameEl.textContent = revealHidden ? t('achievement_hidden') : a.name;
      var hiddenMark = $('.a-hidden-mark', row);
      if (hiddenMark) hiddenMark.style.display = revealHidden ? 'inline-flex' : 'none';
      var check = $('.a-check', row);
      if (check) check.style.display = unlocked ? 'inline-flex' : 'none';
      var desc = revealHidden ? t('achievement_hidden_desc') : a.description;
      var descEl = $('.a-desc', row);
      if (descEl) { descEl.textContent = desc || ''; descEl.style.display = desc ? 'block' : 'none'; }
      var timeEl = $('.a-time', row);
      if (timeEl) {
        timeEl.textContent = unlocked && a.unlock_time > 0
          ? t('achievement_unlocked_at', { time: fmtTime(a.unlock_time) })
          : t('achievement_locked');
      }
      var img = $('img', row);
      if (img) { img.style.filter = unlocked ? '' : 'grayscale(1)'; img.style.opacity = unlocked ? '' : '.6'; }
    }

    function patchEditorSummary() {
      var panel = $('#achEditorPanel');
      if (!panel || !R.editor) return;
      var E = R.editor;
      var total = E.items.length;
      var unlocked = E.items.filter(function (a) { return a.achieved; }).length;
      var bar = $('#achEditorProgress span', panel);
      if (bar) bar.style.width = (total ? Math.round(unlocked / total * 100) : 0) + '%';
      var count = $('#achEditorCount', panel);
      if (count) count.textContent = t('achievement_unlocked_count', { done: unlocked, total: total });
      var saveBtn = $('#achEditorSave', panel);
      if (saveBtn) saveBtn.disabled = E.loading || E.saving || !editorIsDirty();
    }

    /* ---------- 手动打开 AppID（对齐 React openManual） ---------- */
    function openManual() {
      var appid = String(R.manual || '').trim();
      if (!/^\d+$/.test(appid) || Number(appid) <= 0) {
        R.error = t('achievement_appid_invalid');
        patchGrid();
        return;
      }
      R.error = '';
      var existing = R.games.filter(function (g) { return g.appid === appid; })[0];
      if (existing) { openEditor(existing); return; }

      var placeholder = { appid: appid, name: 'AppID ' + appid, has_schema: false, is_installed: false };
      openEditor(placeholder);
      B().call('FetchGameNameAuto', appid).then(function (name) {
        if (!name) return;
        placeholder.name = name;
        if (R.editor && R.editor.game && R.editor.game.appid === appid) {
          R.editor.game.name = name;
          renderEditor();
        }
        if (!R.games.some(function (g) { return g.appid === appid; })) {
          R.games.push(placeholder);
          patchGrid();
        }
      }).catch(function () { /* 名称获取失败保留占位 */ });
    }

    function ensureEvents() {
      if (R.bound || !FI.backend) return;
      R.bound = true;
      /* 离开页面时关闭编辑器（编辑器挂在 body 上，不随 view 清空） */
      document.addEventListener('click', function (e) {
        var nav = e.target.closest ? e.target.closest('[data-nav]') : null;
        if (nav && nav.dataset.page !== 'achievements' && R.editor) closeEditor();
      });
      window.addEventListener('hashchange', function () {
        if (R.editor && FI.router.current() !== 'achievements') closeEditor();
      });
    }

    /* ---------- 事件 ---------- */
    root.addEventListener('input', function (e) {
      var id = e.target.id;
      if (id === 'achSearch') {
        R.query = e.target.value;
        saveState();
        patchGrid();
      } else if (id === 'achManualAppid') {
        R.manual = e.target.value;
        saveState();
      }
    });

    root.addEventListener('keydown', function (e) {
      if (e.target.id === 'achManualAppid' && e.key === 'Enter') {
        e.preventDefault();
        openManual();
      }
    });

    root.addEventListener('fi:action', function (e) {
      var d = e.detail;
      switch (d.act) {
        case 'ach-refresh': loadGames(); break;
        case 'ach-open': openManual(); break;
        case 'ach-pick':
          var g = R.games.filter(function (x) { return x.appid === d.id; })[0];
          if (g) openEditor(g);
          break;
      }
    });

    FI.router.register('achievements', { render: render });
  })();
})(window.FI = window.FI || {});
