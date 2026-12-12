/* ============================================================
   data.js —— 全局元数据
   原纯前端版的演示数据已移除：页面数据一律通过 FI.backend
   （bindings + Events）读写真实 Go 后端，见 backend.js。
   ============================================================ */
(function (FI) {
  'use strict';

  FI.data = {
    version: '3.1.7', // 后端就绪后由 GetVersion 刷新
    APP_NAME: 'FluentInstall'
  };
})(window.FI = window.FI || {});
