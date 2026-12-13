/* ============================================================
   components.js —— WinUI 控件工厂 + 全局交互总线
   所有控件用 HTML 字符串生成，事件统一走 document 级委托，
   页面只需监听冒泡上来的 fi:action / fi:chip / fi:tab / fi:combo / fi:slider。
   ============================================================ */
(function (FI) {
  'use strict';

  var U = FI.utils;
  var $ = U.$, $$ = U.$$, esc = U.esc, cls = U.cls;
  var ICON = FI.icon;

  /* ---------------- Toast / InfoBar ---------------- */
  function toast(msg, type) {
    var t = $('#toast');
    if (!t) return;
    $('#toastMsg').textContent = msg;
    var iconName = type === 'success' ? 'circleCheck' : type === 'error' ? 'circleX' : type === 'warn' ? 'alert' : 'info';
    $('#toastIcon').innerHTML = ICON(iconName, 16);
    t.className = 'toast' + (type ? ' ' + type : '');
    void t.offsetWidth;
    t.classList.add('show');
    clearTimeout(t._tm);
    t._tm = setTimeout(function () { t.classList.remove('show'); }, 2600);
  }

  /* ---------------- ContentDialog ---------------- */
  var dialogButtons = [];
  var dialogOnClose = null;

  function closeDialog() {
    var scrim = $('#dialogScrim');
    if (!scrim || !scrim.classList.contains('show')) return;
    closeCombos();
    scrim.classList.remove('show');
    var cb = dialogOnClose;
    dialogButtons = []; dialogOnClose = null;
    if (cb) cb();
  }

  function dialog(opts) {
    opts = opts || {};
    var scrim = $('#dialogScrim'), box = $('#dialogBox');
    dialogButtons = opts.buttons || [];
    dialogOnClose = opts.onClose || null;
    var foot = dialogButtons.length ? '<div class="dialog-foot">' + dialogButtons.map(function (b, i) {
      return '<button class="btn ' + (b.kind || '') + '" data-dlg-btn="' + i + '">' + esc(b.text) + '</button>';
    }).join('') + '</div>' : '';
    box.innerHTML =
      '<button class="dialog-close" data-act="dialog-close" aria-label="关闭">' + ICON('close', 14) + '</button>' +
      (opts.title ? '<div class="dialog-title">' + esc(opts.title) + '</div>' : '') +
      '<div class="dialog-body">' + (opts.body || '') + '</div>' + foot;
    box.style.width = opts.width ? (opts.width + 'px') : '';
    scrim.classList.add('show');
    box.scrollTop = 0;
    return closeDialog;
  }

  function confirm(title, message, onYes, yesText) {
    return dialog({
      title: title,
      body: '<div style="line-height:1.7">' + esc(message) + '</div>',
      buttons: [
        { text: FI.t('cancel'), onClick: function () { closeDialog(); } },
        { text: yesText || FI.t('confirm'), kind: 'btn-accent', onClick: function () { closeDialog(); if (onYes) onYes(); } }
      ]
    });
  }

  /* ---------------- MenuFlyout / 右键菜单（支持二级子菜单） ---------------- */
  var menuItems = [];
  var submenuItems = [];
  function menuItemHTML(it, i, attr) {
    if (it.separator) return '<div class="menu-sep"></div>';
    return '<div class="menu-item' + (it.danger ? ' danger' : '') + (it.disabled ? ' disabled' : '') + '" data-' + attr + '="' + i + '">' +
      (it.icon ? ICON(it.icon, 14) : '') + '<span>' + esc(it.label) + '</span>' +
      (it.submenu ? '<span class="menu-chev">' + ICON('chevronRight', 12) + '</span>' : '') + '</div>';
  }
  function closeMenus() {
    var m = $('#contextMenu');
    if (m) m.classList.remove('open');
    var s = $('#submenuPop');
    if (s) s.classList.remove('open');
    menuItems = []; submenuItems = [];
  }
  function contextMenu(x, y, items) {
    var m = $('#contextMenu');
    menuItems = items || [];
    m.innerHTML = menuItems.map(function (it, i) { return menuItemHTML(it, i, 'menu-idx'); }).join('');
    m.classList.add('open');
    var w = m.offsetWidth, h = m.offsetHeight;
    m.style.left = Math.min(x, window.innerWidth - w - 8) + 'px';
    m.style.top = Math.min(y, window.innerHeight - h - 8) + 'px';
  }
  /** 二级菜单：对齐原工程 CopySubmenu / ManifestSourceSubmenu 的 flyout 行为 */
  function openSubmenu(x, y, items, label) {
    var s = $('#submenuPop');
    if (!s) return;
    submenuItems = items || [];
    s.innerHTML = (label ? '<div class="menu-head">' + esc(label) + '</div>' : '') +
      submenuItems.map(function (it, i) { return menuItemHTML(it, i, 'sub-idx'); }).join('');
    s.classList.add('open');
    var w = s.offsetWidth, h = s.offsetHeight;
    s.style.left = Math.min(x, window.innerWidth - w - 8) + 'px';
    s.style.top = Math.min(y, window.innerHeight - h - 8) + 'px';
  }

  /* ---------------- 控件 HTML ---------------- */
  function toggleHTML(o) {
    o = o || {};
    return '<div class="toggle-row">' +
      '<div><div class="t-label">' + esc(o.label || '') + '</div>' +
      (o.desc ? '<div class="t-desc">' + esc(o.desc) + '</div>' : '') + '</div>' +
      '<button type="button" class="toggle' + (o.on ? ' on' : '') + '" data-toggle' +
      (o.config ? ' data-config="' + esc(o.config) + '"' : '') +
      (o.id ? ' id="' + esc(o.id) + '"' : '') + ' aria-label="' + esc(o.label || '开关') + '">' +
      '<span class="t-track"></span><span class="t-knob"><span class="t-thumb"></span></span></button></div>';
  }

  function checkHTML(o) {
    o = o || {};
    return '<label class="check-row" data-check' + (o.config ? ' data-config="' + esc(o.config) + '"' : '') +
      (o.id ? ' id="' + esc(o.id) + '"' : '') + '>' +
      '<span class="check' + (o.on ? ' on' : '') + '">' + ICON('check', 12) + '</span>' +
      '<span class="c-label">' + esc(o.label || '') + '</span></label>';
  }

  function comboHTML(o) {
    o = o || {};
    var opts = o.options || [];
    var value = o.value != null ? o.value : (opts[0] && opts[0].value);
    var current = opts.filter(function (x) { return String(x.value) === String(value); })[0];
    var cid = U.uid('combo');
    return '<div class="combo-wrap" data-combo' +
      ' data-combo-id="' + esc(cid) + '"' +
      (o.config ? ' data-config="' + esc(o.config) + '"' : '') +
      (o.id ? ' id="' + esc(o.id) + '"' : '') +
      ' data-value="' + esc(value) + '"' + (o.width ? ' style="min-width:' + o.width + 'px"' : '') + '>' +
      '<div class="combo"><span>' + esc(current ? current.label : value) + '</span>' +
      '<span class="combo-chev">' + ICON('chevron', 12) + '</span></div>' +
      '<div class="combo-pop" data-combo-pop="' + esc(cid) + '">' + opts.map(function (x) {
        return '<div class="combo-opt' + (String(x.value) === String(value) ? ' sel' : '') + '" data-v="' + esc(x.value) + '">' +
          '<span>' + esc(x.label) + '</span>' + (String(x.value) === String(value) ? ICON('check', 14) : '') + '</div>';
      }).join('') + '</div></div>';
  }

  function sliderHTML(o) {
    o = o || {};
    var v = o.value == null ? 50 : o.value;
    var min = o.min == null ? 0 : o.min, max = o.max == null ? 100 : o.max;
    var pct = Math.round((v - min) / (max - min || 1) * 100);
    return '<div class="slider-wrap" data-slider' +
      (o.config ? ' data-config="' + esc(o.config) + '"' : '') +
      (o.id ? ' id="' + esc(o.id) + '"' : '') +
      ' data-value="' + v + '" data-min="' + min + '" data-max="' + max + '"' +
      (o.suffix ? ' data-suffix="' + esc(o.suffix) + '"' : '') +
      (o.label ? ' data-label="' + esc(o.label) + '"' : '') + '>' +
      '<div class="slider"><div class="track"><div class="fill" style="width:' + pct + '%"></div></div>' +
      '<div class="thumb" style="left:' + pct + '%"></div></div>' +
      '<div class="slider-val">' + esc(o.label ? o.label + '：' : '') + v + esc(o.suffix || '%') + '</div></div>';
  }

  function tabsHTML(group, items, active) {
    return '<div class="tabs" data-tabs="' + esc(group) + '">' + items.map(function (it) {
      return '<button type="button" class="tab-btn' + (it.value === active ? ' on' : '') + '" data-tab="' + esc(it.value) + '">' +
        esc(it.label) + '</button>';
    }).join('') + '</div>';
  }

  function panelHTML(group, value, content, on) {
    return '<div class="tab-panel' + (on ? ' on' : '') + '" data-panel-group="' + esc(group) + '" data-panel="' + esc(value) + '">' + content + '</div>';
  }

  function table(cols, rows) {
    if (!rows || !rows.length) return '';
    return '<div class="table-wrap"><table class="data-table"><thead><tr>' +
      cols.map(function (c) { return '<th' + (c.width ? ' style="width:' + c.width + '"' : '') + '>' + esc(c.label) + '</th>'; }).join('') +
      '</tr></thead><tbody>' + rows.map(function (r) {
        return '<tr>' + r.map(function (cell, i) {
          var align = cols[i] && cols[i].align === 'right' ? ' style="text-align:right"' : '';
          return '<td' + align + '>' + cell + '</td>';
        }).join('') + '</tr>';
      }).join('') + '</tbody></table></div>';
  }

  function logHTML(lines, id) {
    return '<div class="log-panel"><div class="log-head">' + ICON('terminal', 14) +
      '<strong>' + esc(FI.t('log')) + '</strong><span class="spacer"></span>' +
      '<button class="btn btn-text small" data-act="clear-log" data-log="' + esc(id) + '">' + ICON('trash', 13) + esc(FI.t('clear')) + '</button>' +
      '</div><div class="log-body" data-log-id="' + esc(id) + '">' +
      (lines && lines.length ? lines.map(logLineHTML).join('') : '<div class="log-empty">' + esc(FI.t('empty')) + '</div>') +
      '</div></div>';
  }

  function logLineHTML(l) {
    return '<div class="log-line ' + (l.type || '') + '"><span class="lt">' + esc(l.time) + '</span><span class="lm">' + esc(l.msg) + '</span></div>';
  }

  function appendLog(id, msg, type) {
    var body = $('.log-body[data-log-id="' + id + '"]');
    if (!body) return;
    var empty = $('.log-empty', body);
    if (empty) empty.remove();
    body.insertAdjacentHTML('beforeend', logLineHTML({ time: U.nowTime(), msg: msg, type: type || '' }));
    body.scrollTop = body.scrollHeight;
  }
  function clearLog(id) {
    var body = $('.log-body[data-log-id="' + id + '"]');
    if (body) body.innerHTML = '<div class="log-empty">' + esc(FI.t('empty')) + '</div>';
  }

  function empty(icon, title, desc) {
    return '<div class="empty-state">' + ICON(icon || 'package', 44) +
      '<span class="e-t">' + esc(title) + '</span>' +
      '<span>' + esc(desc || '') + '</span></div>';
  }

  function progressHTML(pct, id) {
    return '<div class="progress-row"><span class="grow">' + esc(FI.t('processing')) + '</span>' +
      '<span class="mono" data-progress-val="' + esc(id) + '">' + pct + '%</span></div>' +
      '<div class="progress" style="margin-top:6px"><span data-progress-bar="' + esc(id) + '" style="width:' + pct + '%"></span></div>';
  }

  /** 模拟一次耗时操作（下载 / 入库 / 脱壳 …） */
  function simulate(o) {
    o = o || {};
    var id = U.uid('prog');
    var pct = 0;
    var close = dialog({
      title: o.title || FI.t('processing'),
      width: 420,
      body: '<div class="stack">' +
        '<div class="muted small">' + esc(o.label || '') + '</div>' +
        progressHTML(0, id) +
        '<div class="muted tiny">浏览器演示模式：操作为模拟流程，不会读写本机文件</div></div>',
      buttons: [{ text: FI.t('cancel'), onClick: function () { clearInterval(timer); closeDialog(); } }],
      onClose: function () { clearInterval(timer); }
    });
    var timer = setInterval(function () {
      pct += Math.round(7 + Math.random() * 14);
      if (pct >= 100) {
        pct = 100; clearInterval(timer);
        var bar = $('[data-progress-bar="' + id + '"]'), val = $('[data-progress-val="' + id + '"]');
        if (bar) bar.style.width = '100%';
        if (val) val.textContent = '100%';
        setTimeout(function () {
          closeDialog();
          toast(o.doneMsg || FI.t('import_completed'), 'success');
          if (o.onDone) o.onDone();
        }, 260);
      } else {
        var bar = $('[data-progress-bar="' + id + '"]'), val = $('[data-progress-val="' + id + '"]');
        if (bar) bar.style.width = pct + '%';
        if (val) val.textContent = pct + '%';
        if (o.onStep) o.onStep(pct);
      }
    }, 220);
    return close;
  }

  /* ---------------- 扩展 WinUI 控件工厂（对齐原工程各页面区块） ---------------- */
  var STATUS_ICON = { busy: 'clock', success: 'circleCheck', error: 'circleX', warning: 'alert', info: 'info' };

  /** 原工程 StatusBar / InfoBar：标题 + 明细 + 图标 */
  function statusHTML(kind, title, message) {
    kind = kind || 'info';
    return '<div class="status-bar ' + kind + '">' + ICON(STATUS_ICON[kind] || 'info', 15) +
      '<div class="grow"><div class="sb-title">' + esc(title) + '</div>' +
      (message ? '<div class="sb-msg">' + esc(message) + '</div>' : '') + '</div></div>';
  }

  function infoBarHTML(type, text) {
    return '<div class="info-bar ' + (type || 'info') + '">' + ICON(STATUS_ICON[type] || 'info', 15) +
      '<span class="grow">' + esc(text) + '</span>' +
      '<button class="icon-btn tiny" data-act="infobar-close" title="关闭">' + ICON('close', 12) + '</button></div>';
  }

  /** 分段单选控件（沿用 .seg 的事件委托，可直接用 fi:chip 监听） */
  function segmentedHTML(group, options, value, config) {
    return '<div class="segmented">' + options.map(function (o) {
      return '<button type="button" class="seg' + (o.value === value ? ' on' : '') + '" data-group="' + esc(group) + '"' +
        ' data-value="' + esc(o.value) + '"' + (config ? ' data-config="' + esc(config) + '"' : '') + '>' +
        (o.icon ? ICON(o.icon, 14) : '') + '<span>' + esc(o.label) + '</span></button>';
    }).join('') + '</div>';
  }

  /** 可折叠设置分组：对齐原工程 SettingsExpandar（collapsible===false 时固定展开、不可折叠） */
  function expandarHTML(id, title, subtitle, icon, body, open, collapsible) {
    var isOpen = collapsible === false || !!open;
    return '<div class="expander' + (isOpen ? ' open' : '') + (collapsible === false ? ' static' : '') + '" data-expander="' + esc(id) + '">' +
      '<div class="exp-head"' + (collapsible === false ? '' : ' data-exp-head') + '>' +
      '<span class="exp-icon">' + (icon ? ICON(icon, 18) : '') + '</span>' +
      '<span class="exp-text"><span class="exp-title">' + esc(title) + '</span>' +
      (subtitle ? '<span class="exp-sub">' + esc(subtitle) + '</span>' : '') + '</span>' +
      (collapsible === false ? '' : '<span class="exp-chev">' + ICON('chevron', 14) + '</span>') +
      '</div><div class="exp-body"><div class="exp-body-inner">' + body + '</div></div></div>';
  }

  /** 键值信息行：对齐原工程 MetaRow */
  function metaRowHTML(label, value, mono) {
    return '<div class="meta-row"><span class="mr-k">' + esc(label) + '</span>' +
      '<span class="mr-v' + (mono === false ? '' : ' mono') + '">' + esc(value) + '</span></div>';
  }

  /** 图标 + 标题 + 说明 + 控件的表单行：对齐原工程 GroupRow */
  function groupRowHTML(icon, title, desc, control) {
    return '<div class="group-row"><span class="gr-icon">' + (icon ? ICON(icon, 17) : '') + '</span>' +
      '<div class="gr-text"><div class="gr-title">' + esc(title) + '</div>' +
      (desc ? '<div class="gr-desc">' + esc(desc) + '</div>' : '') + '</div>' +
      '<div class="gr-control">' + control + '</div></div>';
  }

  /** 带标题与说明的卡片：对齐原工程 Card */
  function cardHTML(title, desc, body, icon) {
    return '<div class="card g-demo mb-16">' +
      '<div class="g-title">' + (icon ? ICON(icon, 16) + ' ' : '') + esc(title) + '</div>' +
      (desc ? '<div class="g-desc">' + esc(desc) + '</div>' : '') +
      (body ? '<div class="g-body" style="width:100%">' + body + '</div>' : '') + '</div>';
  }

  /** 步骤卡片（保留现有 pages.tools.js 的 step 结构） */
  function stepCardHTML(no, title, body) {
    return '<div class="card g-demo mb-16"><div class="step-title"><span class="step-no">' + no + '</span>' + esc(title) + '</div>' + body + '</div>';
  }

  /** 确定性二维码风格 SVG（纯装饰，不含真实收款/验证信息） */
  function qrSVG(seed) {
    var rects = '', zones = [[0, 0], [18, 0], [0, 18]];
    function inFinder(x, y) {
      return zones.some(function (z) { return x >= z[0] - 1 && x <= z[0] + 7 && y >= z[1] - 1 && y <= z[1] + 7; });
    }
    var h = 0, s = String(seed);
    for (var k = 0; k < s.length; k++) h = (h * 31 + s.charCodeAt(k)) >>> 0;
    for (var y = 0; y < 25; y++) for (var x = 0; x < 25; x++) {
      if (inFinder(x, y)) continue;
      h = (h * 1103515245 + 12345) >>> 0;
      if ((h >>> 8) % 100 < 46) rects += '<rect x="' + x + '" y="' + y + '" width="1" height="1"/>';
    }
    var finders = zones.map(function (z) {
      return '<rect x="' + z[0] + '" y="' + z[1] + '" width="7" height="7" fill="#101010"/>' +
        '<rect x="' + (z[0] + 1) + '" y="' + (z[1] + 1) + '" width="5" height="5" fill="#fff"/>' +
        '<rect x="' + (z[0] + 2) + '" y="' + (z[1] + 2) + '" width="3" height="3" fill="#101010"/>';
    }).join('');
    return '<svg viewBox="0 0 25 25" width="100%" height="100%" style="display:block" shape-rendering="crispEdges">' +
      '<rect width="25" height="25" fill="#fff"/><g fill="#101010">' + rects + '</g>' + finders + '</svg>';
  }

  /** 下载进度块（名称 + 百分比 + 进度条） */
  function progressBlockHTML(label, pct, id) {
    var pid = id || U.uid('dl');
    return '<div class="dl-progress"><div class="row"><span class="grow ellipsis">' + esc(label) + '</span>' +
      '<span class="mono" data-progress-val="' + esc(pid) + '">' + pct + '%</span></div>' +
      '<div class="progress" style="margin-top:6px"><span data-progress-bar="' + esc(pid) + '" style="width:' + pct + '%"></span></div></div>';
  }

  /* ---------------- 配置绑定同步 ---------------- */
  function getCfg(path) { return FI.store.get()[path]; }

  function bind(root) {
    root = root || document;
    /* 下拉浮层统一挂到 body：脱离视图层叠上下文，避免被后续内容盖住或被折叠分组裁掉 */
    $$('body > .combo-pop').forEach(function (p) {
      var owner = comboWrapOf(p);
      if (!owner || !root.contains(owner)) p.remove();
    });
    $$('[data-combo]', root).forEach(function (w) {
      var pop = $('.combo-pop', w);
      if (pop) document.body.appendChild(pop);
    });
    var cfg = FI.store.get();
    $$('[data-toggle][data-config]', root).forEach(function (el) { cls(el, 'on', !!cfg[el.dataset.config]); });
    $$('[data-check][data-config]', root).forEach(function (el) {
      var box = $('.check', el);
      if (box) cls(box, 'on', !!cfg[el.dataset.config]);
    });
    $$('[data-combo][data-config]', root).forEach(function (wrap) {
      var v = cfg[wrap.dataset.config];
      if (v == null) return;
      setComboValue(wrap, v);
    });
    $$('[data-slider][data-config]', root).forEach(function (wrap) {
      var v = cfg[wrap.dataset.config];
      if (v != null) setSliderValue(wrap, v);
    });
  }

  /* 下拉浮层可能已挂到 body，统一按 data-combo-id 关联，不再依赖 DOM 父子关系 */
  function comboPopOf(wrap) {
    return $('.combo-pop[data-combo-pop="' + wrap.dataset.comboId + '"]') || $('.combo-pop', wrap);
  }
  function comboOptsOf(wrap) {
    var pop = comboPopOf(wrap);
    return pop ? $$('.combo-opt', pop) : [];
  }
  function comboWrapOf(pop) {
    return pop && pop.dataset.comboPop ? $('[data-combo-id="' + pop.dataset.comboPop + '"]') : null;
  }
  function closeCombos() {
    $$('.combo-pop.open').forEach(function (p) { p.classList.remove('open'); });
  }

  function setComboValue(wrap, v) {
    wrap.dataset.value = v;
    var opts = comboOptsOf(wrap);
    var opt = opts.filter(function (o) { return o.dataset.v === String(v); })[0];
    var span = $('.combo > span', wrap);
    if (span) span.textContent = opt ? opt.textContent.trim() : v;
    opts.forEach(function (o) {
      cls(o, 'sel', o.dataset.v === String(v));
      var svg = $('svg', o);
      if (o.dataset.v === String(v) && !svg) o.insertAdjacentHTML('beforeend', ICON('check', 14));
      else if (o.dataset.v !== String(v) && svg) svg.remove();
    });
  }

  function setSliderValue(wrap, v) {
    var min = parseFloat(wrap.dataset.min || 0), max = parseFloat(wrap.dataset.max || 100);
    var pct = Math.max(0, Math.min(100, Math.round((v - min) / (max - min || 1) * 100)));
    wrap.dataset.value = v;
    var fill = $('.fill', wrap), thumb = $('.thumb', wrap), val = $('.slider-val', wrap);
    if (fill) fill.style.width = pct + '%';
    if (thumb) thumb.style.left = pct + '%';
    if (val) val.textContent = (wrap.dataset.label ? wrap.dataset.label + '：' : '') + v + (wrap.dataset.suffix || '%');
  }

  /* 局部重绘的弹出动画 + 滚动守护：
     统一给「只替换 innerHTML」的内容容器补上弹出动画，并在重绘前后锁住
     #content 的滚动位置，避免内容高度变化把用户顶回页面顶部。 */
  function popIn(el) {
    if (!el) return;
    var content = document.getElementById('content');
    var saved = content ? content.scrollTop : 0;
    el.classList.remove('fi-pop-in');
    void el.offsetWidth;           /* 重排以重播动画（不隐藏元素，内容高度不塌陷） */
    el.classList.add('fi-pop-in');
    if (content && content.scrollTop !== saved) content.scrollTop = saved;
  }

  /* ---------------- ComboBox 浮层定位 ----------------
     浮层用 position:fixed 挂在触发按钮旁，彻底绕开 .expander / .content
     等 overflow 容器的裁剪；同时处理视口边界与向上翻转。 */
  function positionCombo(pop, wrap) {
    var combo = $('.combo', wrap);
    if (!combo) return;
    var r = combo.getBoundingClientRect();
    var vw = window.innerWidth, vh = window.innerHeight;
    var maxH = Math.min(260, Math.max(120, vh - 16));
    pop.style.maxHeight = maxH + 'px';
    var w = Math.max(r.width, 180, pop.offsetWidth || 0);
    var h = pop.offsetHeight || maxH;
    var left = Math.max(8, Math.min(r.left, vw - w - 8));
    var top = r.bottom + 4;
    /* 下方空间不足时翻到上方，仍不足则贴住视口底部 */
    if (top + h > vh - 8) {
      var above = r.top - h - 4;
      top = above >= 8 ? above : Math.max(8, vh - h - 8);
    }
    pop.style.left = left + 'px';
    pop.style.top = top + 'px';
    pop.style.minWidth = w + 'px';
    /* 自校正：祖先若存在 transform 让 fixed 退化为相对定位，按实测偏移补偿 */
    var a = pop.getBoundingClientRect();
    var dx = left - a.left, dy = top - a.top;
    if (Math.abs(dx) > 1 || Math.abs(dy) > 1) {
      pop.style.left = (left + dx) + 'px';
      pop.style.top = (top + dy) + 'px';
    }
  }
  function repositionCombos() {
    $$('.combo-pop.open').forEach(function (pop) {
      var wrap = comboWrapOf(pop);
      if (wrap) positionCombo(pop, wrap);
    });
  }

  /* ---------------- 全局交互总线（document 级委托） ---------------- */
  function init() {
    /* 通用动作：把 data-act 转成冒泡的 fi:action 事件 */
    document.addEventListener('click', function (e) {
      var el = e.target.closest ? e.target.closest('[data-act]') : null;
      if (!el) return;
      var ev = new CustomEvent('fi:action', {
        bubbles: true, cancelable: true,
        detail: { act: el.dataset.act, el: el, id: el.dataset.id, value: el.dataset.value, log: el.dataset.log, raw: el.dataset }
      });
      el.dispatchEvent(ev);
    });

    /* 对话框按钮 */
    document.addEventListener('click', function (e) {
      var btn = e.target.closest ? e.target.closest('[data-dlg-btn]') : null;
      if (btn) {
        var b = dialogButtons[parseInt(btn.dataset.dlgBtn, 10)];
        if (b && b.onClick) b.onClick();
        return;
      }
      if (e.target.id === 'dialogScrim') closeDialog();
    });

    /* 右键菜单项 / 二级子菜单 */
    document.addEventListener('click', function (e) {
      var it = e.target.closest ? e.target.closest('[data-menu-idx]') : null;
      if (it) {
        var m = menuItems[parseInt(it.dataset.menuIdx, 10)];
        if (m && m.disabled) return;
        if (m && m.submenu) {
          var r = it.getBoundingClientRect();
          openSubmenu(r.right - 6, r.top - 4, m.submenu, m.label);
          e.stopPropagation();
          return;
        }
        closeMenus();
        if (m && m.onClick) m.onClick();
        return;
      }
      var sub = e.target.closest ? e.target.closest('[data-sub-idx]') : null;
      if (sub) {
        var sm = submenuItems[parseInt(sub.dataset.subIdx, 10)];
        closeMenus();
        if (sm && !sm.disabled && sm.onClick) sm.onClick();
        return;
      }
      if (!e.target.closest || (!e.target.closest('#contextMenu') && !e.target.closest('#submenuPop'))) closeMenus();
    });
    document.addEventListener('contextmenu', function (e) {
      if (!e.target.closest || !e.target.closest('[data-context]')) return;
      e.preventDefault();
    });

    /* ToggleSwitch */
    document.addEventListener('click', function (e) {
      var el = e.target.closest ? e.target.closest('[data-toggle]') : null;
      if (!el) return;
      var on = !el.classList.contains('on');
      cls(el, 'on', on);
      var th = $('.t-thumb', el);
      if (th) {
        th.classList.remove('pulse'); void th.offsetWidth; th.classList.add('pulse');
        th.addEventListener('animationend', function () { th.classList.remove('pulse'); }, { once: true });
      }
      if (el.dataset.config) {
        var patch = {}; patch[el.dataset.config] = on; FI.store.set(patch);
      }
      el.dispatchEvent(new CustomEvent('fi:toggle', { bubbles: true, detail: { on: on, el: el } }));
    });

    /* CheckBox */
    document.addEventListener('click', function (e) {
      var el = e.target.closest ? e.target.closest('[data-check]') : null;
      if (!el) return;
      var box = $('.check', el);
      var on = !box.classList.contains('on');
      cls(box, 'on', on);
      if (el.dataset.config) { var p = {}; p[el.dataset.config] = on; FI.store.set(p); }
      el.dispatchEvent(new CustomEvent('fi:check', { bubbles: true, detail: { on: on, el: el } }));
    });

    /* ComboBox */
    document.addEventListener('click', function (e) {
      var combo = e.target.closest ? e.target.closest('.combo') : null;
      if (combo) {
        var wrap = combo.closest('[data-combo]');
        if (!wrap) return;
        var pop = comboPopOf(wrap);
        if (!pop) return;
        var willOpen = !pop.classList.contains('open');
        closeCombos();
        if (willOpen) { pop.classList.add('open'); positionCombo(pop, wrap); }
        e.stopPropagation();
        return;
      }
      var opt = e.target.closest ? e.target.closest('.combo-opt') : null;
      if (opt) {
        var pop = opt.closest('.combo-pop');
        var w = (pop ? comboWrapOf(pop) : null) || opt.closest('[data-combo]');
        if (!w) return;
        var v = opt.dataset.v;
        setComboValue(w, v);
        var ownPop = comboPopOf(w);
        if (ownPop) ownPop.classList.remove('open');
        if (w.dataset.config) { var p2 = {}; p2[w.dataset.config] = v; FI.store.set(p2); }
        w.dispatchEvent(new CustomEvent('fi:combo', { bubbles: true, detail: { value: v, wrap: w } }));
        e.stopPropagation();
        return;
      }
      closeCombos();
    });

    /* 视口变化 / 内容区滚动时，让已展开的下拉跟随触发按钮 */
    window.addEventListener('resize', repositionCombos);
    window.addEventListener('scroll', repositionCombos, true);

    /* Slider */
    var sliderDown = null;
    function sliderFromEvent(e) {
      var wrap = sliderDown;
      if (!wrap) return;
      var track = $('.slider', wrap);
      var r = track.getBoundingClientRect();
      var x = (e.clientX != null ? e.clientX : (e.touches && e.touches[0] ? e.touches[0].clientX : r.left)) - r.left;
      var min = parseFloat(wrap.dataset.min || 0), max = parseFloat(wrap.dataset.max || 100);
      var v = Math.round(min + Math.max(0, Math.min(1, x / r.width)) * (max - min));
      setSliderValue(wrap, v);
      if (wrap.dataset.config) {
        var p = {}; p[wrap.dataset.config] = v; FI.store.set(p, { silent: true });
      }
      wrap.dispatchEvent(new CustomEvent('fi:slider', { bubbles: true, detail: { value: v, wrap: wrap, dragging: true } }));
    }
    document.addEventListener('pointerdown', function (e) {
      var track = e.target.closest ? e.target.closest('.slider') : null;
      if (!track) return;
      sliderDown = track.closest('[data-slider]');
      if (!sliderDown) return;
      sliderFromEvent(e);
      e.preventDefault();
    });
    document.addEventListener('pointermove', function (e) { if (sliderDown) sliderFromEvent(e); });
    document.addEventListener('pointerup', function () {
      if (!sliderDown) return;
      var wrap = sliderDown; sliderDown = null;
      FI.store.apply();
      wrap.dispatchEvent(new CustomEvent('fi:slider', { bubbles: true, detail: { value: parseFloat(wrap.dataset.value), wrap: wrap, dragging: false } }));
    });

    /* Chip / Segmented 单选组 */
    document.addEventListener('click', function (e) {
      var chip = e.target.closest ? e.target.closest('.chip[data-group], .seg[data-group]') : null;
      if (!chip) return;
      var g = chip.dataset.group, v = chip.dataset.value;
      $$('.chip[data-group="' + g + '"], .seg[data-group="' + g + '"]').forEach(function (c) { cls(c, 'on', c === chip); });
      if (chip.dataset.config) { var p = {}; p[chip.dataset.config] = v; FI.store.set(p); }
      chip.dispatchEvent(new CustomEvent('fi:chip', { bubbles: true, detail: { group: g, value: v, el: chip } }));
    });

    /* Tabs */
    document.addEventListener('click', function (e) {
      var btn = e.target.closest ? e.target.closest('.tab-btn[data-tab]') : null;
      if (!btn) return;
      var tabs = btn.closest('[data-tabs]');
      if (!tabs) return;
      var group = tabs.dataset.tabs, v = btn.dataset.tab;
      $$('.tab-btn[data-tab]', tabs).forEach(function (b) { cls(b, 'on', b === btn); });
      $$('.tab-panel[data-panel-group="' + group + '"]').forEach(function (p) { cls(p, 'on', p.dataset.panel === v); });
      tabs.dispatchEvent(new CustomEvent('fi:tab', { bubbles: true, detail: { group: group, value: v } }));
    });

    /* 可折叠设置分组 */
    document.addEventListener('click', function (e) {
      var head = e.target.closest ? e.target.closest('[data-exp-head]') : null;
      if (!head) return;
      var box = head.closest('[data-expander]');
      if (!box) return;
      box.classList.toggle('open');
      box.dispatchEvent(new CustomEvent('fi:expander', {
        bubbles: true, detail: { id: box.dataset.expander, open: box.classList.contains('open') }
      }));
    });

    /* InfoBar 关闭 */
    document.addEventListener('click', function (e) {
      var btn = e.target.closest ? e.target.closest('[data-act="infobar-close"]') : null;
      if (btn && btn.closest('.info-bar')) btn.closest('.info-bar').remove();
    });

    /* Esc 关闭对话框 / 菜单 */
    document.addEventListener('keydown', function (e) {
      if (e.key !== 'Escape') return;
      closeMenus();
      closeDialog();
    });
  }

  FI.ui = {
    init: init, toast: toast, dialog: dialog, closeDialog: closeDialog, confirm: confirm,
    contextMenu: contextMenu, openSubmenu: openSubmenu, closeMenus: closeMenus,
    toggleHTML: toggleHTML, checkHTML: checkHTML, comboHTML: comboHTML, sliderHTML: sliderHTML,
    tabsHTML: tabsHTML, panelHTML: panelHTML, table: table,
    logHTML: logHTML, logLineHTML: logLineHTML, appendLog: appendLog, clearLog: clearLog,
    empty: empty, progressHTML: progressHTML, simulate: simulate,
    statusHTML: statusHTML, infoBarHTML: infoBarHTML, segmentedHTML: segmentedHTML,
    expandarHTML: expandarHTML, metaRowHTML: metaRowHTML, groupRowHTML: groupRowHTML,
    cardHTML: cardHTML, stepCardHTML: stepCardHTML, qrSVG: qrSVG, progressBlockHTML: progressBlockHTML,
    bind: bind, setComboValue: setComboValue, setSliderValue: setSliderValue, popIn: popIn
  };
})(window.FI = window.FI || {});