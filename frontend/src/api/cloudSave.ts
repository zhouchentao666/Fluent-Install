/**
 * 云存档 API 封装
 * 对应的 Go 后端方法在 cloud_save.go 中定义，绑定由 wails3 generate bindings 自动生成。
 */
import { Call as $Call, CancellablePromise as $CancellablePromise } from "@wailsio/runtime";

export interface CloudSaveStatus {
  enabled: boolean;
  sync_path: string;
  dll_exists: boolean;
  can_enable: boolean;
}

export interface CloudSaveResult {
  success: boolean;
  message: string;
}

export interface RedirectedApp {
  app_id: number;
  save_dir: string;
  last_save_time: string;
}

export interface DeleteTarget {
  kind: string;
  account_id: string;
  path: string;
  file_count: number;
  total_bytes: number;
}

export interface DeletePreview {
  app_id: number;
  targets: DeleteTarget[];
  backup_dir: string;
}

export interface MigrateResult {
  moved_files: number;
  moved_bytes: number;
  failed_files: string[];
}

export function GetCloudSaveStatus(): $CancellablePromise<CloudSaveStatus> {
  return $Call.ByID(536564043);
}

export function EnableCloudSave(syncPath: string): $CancellablePromise<CloudSaveResult> {
  return $Call.ByID(1801184094, syncPath);
}

export function DisableCloudSave(): $CancellablePromise<CloudSaveResult> {
  return $Call.ByID(1679875325);
}

export function SetCloudSyncPath(path: string): $CancellablePromise<CloudSaveResult> {
  return $Call.ByID(4076149868, path);
}

export function ResetCloudSyncPath(): $CancellablePromise<CloudSaveResult> {
  return $Call.ByID(953905437);
}

export function GetCloudDefaultSyncPath(): $CancellablePromise<string> {
  return $Call.ByID(3240282581);
}

export function GetRedirectedApps(): $CancellablePromise<RedirectedApp[]> {
  return $Call.ByID(3408951538);
}

export function OpenCloudSaveFolder(appID: number): $CancellablePromise<CloudSaveResult> {
  return $Call.ByID(1798269659, appID);
}

export function PreviewDeleteAppSaves(appID: number): $CancellablePromise<DeletePreview | null> {
  return $Call.ByID(2488691451, appID);
}

export function DeleteAppSaves(appID: number): $CancellablePromise<CloudSaveResult> {
  return $Call.ByID(3805667557, appID);
}

export function MigrateCloudSaves(oldPath: string, newPath: string): $CancellablePromise<MigrateResult> {
  return $Call.ByID(2542048503, oldPath, newPath);
}