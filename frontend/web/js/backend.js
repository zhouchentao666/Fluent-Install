/* ============================================================
   backend.js —— Wails 后端绑定层（ES module）
   唯一允许接触 Wails 运行时与生成绑定的文件：
   - /wails/runtime.js：Wails 内置运行时（Events / Window / Application /
     Browser / Clipboard / Screens 等，与 npm @wailsio/runtime 同一 API 面）
   - ../bindings/**：`wails3 generate bindings -b` 生成的纯 JS 绑定
   就绪后把 API 挂到 window.FI.backend 并触发 FI.boot()。
   ============================================================ */
import * as wails from '/wails/runtime.js';
import * as app from '../bindings/FluentInstallWails/internal/app/app.js';
import * as models from '../bindings/FluentInstallWails/internal/app/models.js';

(function (FI) {
  'use strict';

  /* ---- 事件桥：on(event, cb) 返回取消函数；事件负载统一取 event.data ---- */
  function on(name, cb) {
    return wails.Events.On(name, function (event) {
      var data = event && Object.prototype.hasOwnProperty.call(event, 'data') ? event.data : event;
      try { cb(data, event); } catch (err) {
        if (window.console && console.error) console.error('[FI] event handler failed:', name, err);
      }
    });
  }

  /* ---- 通用调用包装：出错时抛出后端 message ---- */
  function unwrap(promise) {
    return Promise.resolve(promise).catch(function (err) {
      var msg = err && (err.message || err.msg);
      throw new Error(msg || String(err));
    });
  }

  var backend = {
    /* wails 运行时原语 */
    Events: wails.Events,
    Window: wails.Window,
    Application: wails.Application,
    Browser: wails.Browser,
    Clipboard: wails.Clipboard,
    Screens: wails.Screens,

    /* 生成绑定：FI.backend.app.XXX(...) */
    app: app,
    models: models,

    /* 快捷封装 */
    on: on,
    unwrap: unwrap,
    call: function (name) {
      var args = Array.prototype.slice.call(arguments, 1);
      var fn = app[name];
      if (typeof fn !== 'function') return Promise.reject(new Error('unknown binding: ' + name));
      return unwrap(fn.apply(null, args));
    },

    ready: null
  };

  backend.ready = Promise.resolve();
  FI.backend = backend;

  /* 版本号：供标题栏与关于对话框使用 */
  if (typeof app.GetVersion === 'function') {
    app.GetVersion().then(function (v) {
      if (v) FI.data.version = String(v);
    }).catch(function () { /* 保持默认 */ });
  } else if (typeof app.GetAppVersion === 'function') {
    app.GetAppVersion().then(function (v) {
      if (v) FI.data.version = String(v);
    }).catch(function () { /* 保持默认 */ });
  }

  /* 后端就绪：通知 app.js 启动 */
  function boot() {
    if (typeof FI.boot === 'function') FI.boot();
    else document.dispatchEvent(new CustomEvent('fi:backend-ready'));
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})(window.FI = window.FI || {});
