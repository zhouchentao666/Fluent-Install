/**
 * 云存档 API 封装
 * 直接复用 wails3 generate bindings 生成的方法，保证方法 ID 与后端同步，
 * 避免手写 ID 过期导致 "unknown bound method id" 错误。
 */
export {
  GetCloudSaveStatus,
  EnableCloudSave,
  DisableCloudSave,
  SetCloudSyncPath,
  ResetCloudSyncPath,
  GetCloudDefaultSyncPath,
  GetRedirectedApps,
  OpenCloudSaveFolder,
  PreviewDeleteAppSaves,
  DeleteAppSaves,
  MigrateCloudSaves,
} from "../../bindings/FluentInstallWails/internal/app/app";

export type {
  CloudSaveStatus,
  CloudSaveResult,
  RedirectedApp,
  DeleteTarget,
  DeletePreview,
  MigrateResult,
} from "../../bindings/FluentInstallWails/internal/app/models";