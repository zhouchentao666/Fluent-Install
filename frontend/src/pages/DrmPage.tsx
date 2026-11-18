import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import {
  DecryptCwFile,
  DownloadCwByAuthCode,
  SelectCwFile,
  SelectGameExecutable,
  AuthorizeGbeMode,
  AuthorizeGlMode,
  AuthorizeOstMode,
  FixE0Error,
  ExtractAuthCode,
  ExtractCwFile,
  ExtractDenuvoTicket,
  CancelDenuvoExtract,
  ImportDenuvoTicket,
  PickDenuvoTicketsFile,
  OpenDenuvoPath,
  GetDenuvoLuaStatus,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { Events } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  AlertTriangle,
  CheckCircle2,
  CloudDownload,
  Download,
  ExternalLink,
  FileKey2,
  FileText,
  FolderOpen,
  Heart,
  Info,
  ListChecks,
  Loader2,
  RefreshCw,
  Save,
  ShieldCheck,
  Tag,
  Trash2,
  Upload,
  Wrench,
  X,
  XCircle,
} from "lucide-react";

// ── 类型（与后端模型对应） ──────────────────────────────────────────────────

interface CwInfo {
  appid: number;
  steam_id: number;
  valid_from: string;
  valid_to: string;
  ticket_b64: string;
  encrypted_ticket_b64: string;
  raw_dlcs: string;
  has_lua: boolean;
}

interface DrmResult {
  success: boolean;
  message: string;
}

interface DenuvoExtractResult {
  success: boolean;
  message: string;
  cancelled: boolean;
  appid: number;
  steam_id: number;
  app_ticket_len: number;
  eticket_len: number;
  path: string;
  game_name: string;
}

interface DenuvoImportResult {
  success: boolean;
  message: string;
  code: string;
  appid: number;
  steam_id: number;
  app_ticket_len: number;
  eticket_len: number;
  registry_path: string;
  warning: string;
  need_confirm_legacy: boolean;
  lua_path: string;
}

interface DenuvoLuaManifest {
  status: string;
  path: string;
  has_legacy: boolean;
  message: string;
}

interface LogLine {
  time: string;
  message: string;
}

type TabKey = "plain" | "gbe" | "gl" | "ost" | "extractor";

type StatusKind = "busy" | "success" | "error" | "warning" | "info";

interface Status {
  kind: StatusKind;
  title: string;
  message?: string;
  detail?: string;
}

// ── 样式常量 ────────────────────────────────────────────────────────────────

const inputCls =
  "flex-1 min-w-0 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors";

const btnPrimary =
  "inline-flex items-center justify-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-colors disabled:opacity-50 disabled:cursor-not-allowed";

const btnSecondary =
  "inline-flex items-center justify-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50 disabled:cursor-not-allowed";

// ── 通用组件 ────────────────────────────────────────────────────────────────

function Card({
  icon,
  title,
  desc,
  children,
  className,
}: {
  icon?: React.ReactNode;
  title: string;
  desc?: string;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-4 shadow-sm flex flex-col gap-3",
        className
      )}
    >
      <div className="flex items-start gap-2">
        {icon && <div className="shrink-0 mt-0.5 text-muted-foreground">{icon}</div>}
        <div className="min-w-0">
          <h2 className="text-sm font-medium text-foreground">{title}</h2>
          {desc && (
            <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">{desc}</p>
          )}
        </div>
      </div>
      {children}
    </div>
  );
}

function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <div className="text-xs font-medium text-muted-foreground">{label}</div>
      {children}
      {hint && (
        <div className="text-[11px] leading-relaxed text-muted-foreground">{hint}</div>
      )}
    </div>
  );
}

function StatusBar({ status }: { status: Status | null }) {
  if (!status) return null;
  const meta: Record<StatusKind, { icon: React.ReactNode; cls: string }> = {
    busy: {
      icon: <Loader2 className="w-3.5 h-3.5 animate-spin" />,
      cls: "border-primary/30 bg-primary/10 text-primary",
    },
    success: {
      icon: <CheckCircle2 className="w-3.5 h-3.5" />,
      cls: "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
    },
    error: {
      icon: <XCircle className="w-3.5 h-3.5" />,
      cls: "border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400",
    },
    warning: {
      icon: <AlertTriangle className="w-3.5 h-3.5" />,
      cls: "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400",
    },
    info: {
      icon: <Info className="w-3.5 h-3.5" />,
      cls: "border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400",
    },
  };
  const current = meta[status.kind];
  return (
    <div className={cn("flex items-start gap-2 rounded-lg border px-3 py-2", current.cls)}>
      <span className="mt-0.5 shrink-0">{current.icon}</span>
      <div className="min-w-0 flex-1">
        <div className="text-xs font-medium">{status.title}</div>
        {status.message && (
          <div className="mt-0.5 text-[11px] leading-relaxed break-words opacity-90">
            {status.message}
          </div>
        )}
        {status.detail && (
          <div className="mt-0.5 text-[11px] leading-relaxed break-all font-mono opacity-70">
            {status.detail}
          </div>
        )}
      </div>
    </div>
  );
}

function MetaRow({
  label,
  value,
  mono = true,
}: {
  label: string;
  value: string;
  mono?: boolean;
}) {
  return (
    <div className="flex items-start gap-2 text-xs">
      <span className="shrink-0 text-muted-foreground">{label}</span>
      <span
        className={cn(
          "min-w-0 flex-1 text-right text-foreground break-all",
          mono && "font-mono"
        )}
      >
        {value || "-"}
      </span>
    </div>
  );
}

function LogPanel({
  logs,
  onClear,
  innerRef,
  height = 140,
}: {
  logs: LogLine[];
  onClear: () => void;
  innerRef?: React.RefObject<HTMLDivElement>;
  height?: number;
}) {
  const { language: lang } = useConfig();
  return (
    <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-4 shadow-sm flex flex-col">
      <div className="flex items-center justify-between mb-2">
        <h2 className="text-sm font-medium text-foreground">{t("log", lang)}</h2>
        <button
          type="button"
          onClick={onClear}
          className="flex items-center gap-1.5 h-7 px-2 rounded-md text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
        >
          <Trash2 className="w-3.5 h-3.5" />
          {t("clear", lang)}
        </button>
      </div>
      <div
        ref={innerRef}
        className="overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
        style={{ height }}
      >
        {logs.length === 0 ? (
          <span className="text-muted-foreground">{t("system_initialized", lang)}</span>
        ) : (
          logs.map((line, idx) => (
            <div key={idx} className="break-words">
              <span className="text-muted-foreground">[{line.time}]</span>{" "}
              <span className="text-foreground">{line.message}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}

// ── 主页面 ───────────────────────────────────────────────────────────────────

export default function DrmPage() {
  const { language: lang } = useConfig();

  const [activeTab, setActiveTab] = useState<TabKey>("plain");

  // 各标签页独立的 CW 结果（解密后填充）
  const [gbeCw, setGbeCw] = useState<CwInfo | null>(null);
  const [glCw, setGlCw] = useState<CwInfo | null>(null);
  const [ostCw, setOstCw] = useState<CwInfo | null>(null);
  // 供 e0 修复使用的共享结果（任一标签页解密后更新）
  const [e0Cw, setE0Cw] = useState<CwInfo | null>(null);

  // 路径与输入
  const [gbeCwPath, setGbeCwPath] = useState("");
  const [glCwPath, setGlCwPath] = useState("");
  const [ostCwPath, setOstCwPath] = useState("");
  const [gbeExePath, setGbeExePath] = useState("");
  const [gbeDlc, setGbeDlc] = useState("");
  const [gbeUseLua, setGbeUseLua] = useState(false);
  const [authCode, setAuthCode] = useState("");
  const [extractAppid, setExtractAppid] = useState("");

  // 明文授权
  const [plainAppid, setPlainAppid] = useState("");
  const [ticketsPath, setTicketsPath] = useState("");
  const [extracting, setExtracting] = useState(false);
  const [importing, setImporting] = useState(false);
  const [extractStatus, setExtractStatus] = useState<Status | null>(null);
  const [importStatus, setImportStatus] = useState<Status | null>(null);
  const [legacyConfirm, setLegacyConfirm] = useState<{ path: string; message: string } | null>(
    null
  );
  const [lastImport, setLastImport] = useState<DenuvoImportResult | null>(null);
  const [luaManifest, setLuaManifest] = useState<DenuvoLuaManifest | null>(null);
  const [luaAppid, setLuaAppid] = useState("");

  // 忙碌状态
  const [gbeBusy, setGbeBusy] = useState(false);
  const [glBusy, setGlBusy] = useState(false);
  const [ostBusy, setOstBusy] = useState(false);
  const [extBusy, setExtBusy] = useState(false);

  // 日志
  const [plainLogs, setPlainLogs] = useState<LogLine[]>([]);
  const [gbeLogs, setGbeLogs] = useState<LogLine[]>([]);
  const [glLogs, setGlLogs] = useState<LogLine[]>([]);
  const [ostLogs, setOstLogs] = useState<LogLine[]>([]);
  const [extLogs, setExtLogs] = useState<LogLine[]>([]);

  const plainLogRef = useRef<HTMLDivElement>(null);
  const gbeLogRef = useRef<HTMLDivElement>(null);
  const glLogRef = useRef<HTMLDivElement>(null);
  const ostLogRef = useRef<HTMLDivElement>(null);
  const extLogRef = useRef<HTMLDivElement>(null);

  const log = (setter: React.Dispatch<React.SetStateAction<LogLine[]>>, message: string) => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setter((prev) => [...prev, { time, message }]);
  };

  // 监听后端 drm:log 事件，按 page 路由到对应日志
  useEffect(() => {
    const unsub = Events.On("drm:log", (event: { data: { page: string; message: string } }) => {
      const { page, message } = event.data;
      switch (page) {
        case "denuvo":
          log(setPlainLogs, message);
          break;
        case "gbe":
          log(setGbeLogs, message);
          break;
        case "gl":
          log(setGlLogs, message);
          break;
        case "ost":
          log(setOstLogs, message);
          break;
        case "extractor":
          log(setExtLogs, message);
          break;
      }
    });
    return () => unsub();
  }, []);

  useEffect(() => {
    const refs: Record<TabKey, React.RefObject<HTMLDivElement>> = {
      plain: plainLogRef,
      gbe: gbeLogRef,
      gl: glLogRef,
      ost: ostLogRef,
      extractor: extLogRef,
    };
    const ref = refs[activeTab].current;
    if (ref) ref.scrollTop = ref.scrollHeight;
  }, [plainLogs, gbeLogs, glLogs, ostLogs, extLogs, activeTab]);

  // ── 解密 / 下载 ──────────────────────────────────────────────────────────
  const browseCw = async (setter: (p: string) => void) => {
    const path = await SelectCwFile();
    if (path) setter(path);
  };

  const decryptCw = async (
    path: string,
    setter: (c: CwInfo | null) => void,
    logFn: (m: string) => void
  ) => {
    if (!path) {
      logFn(`⚠ ${t("drm_tip_select_cw", lang)}`);
      return;
    }
    try {
      const info = (await DecryptCwFile(path)) as CwInfo | null;
      if (!info) throw new Error("null");
      setter(info);
      setE0Cw(info);
      logFn(`✅ ${t("drm_decrypt", lang)}: AppID ${info.appid}, SteamID ${info.steam_id}`);
      logFn(`   ${t("drm_valid_from", lang)}: ${info.valid_from}  |  ${t("drm_valid_to", lang)}: ${info.valid_to}`);
    } catch (err) {
      logFn(`❌ ${t("drm_decrypt_failed", lang)}: ${String(err)}`);
    }
  };

  const downloadByCode = async (
    code: string,
    setter: (c: CwInfo | null) => void,
    logFn: (m: string) => void
  ) => {
    if (!code.trim()) {
      logFn(`⚠ ${t("drm_tip_enter_code", lang)}`);
      return;
    }
    try {
      const info = (await DownloadCwByAuthCode(code.trim())) as CwInfo | null;
      if (!info) throw new Error("null");
      setter(info);
      setE0Cw(info);
      logFn(`✅ ${t("drm_download_decrypt", lang)}: AppID ${info.appid}`);
      logFn(`   ${t("drm_valid_from", lang)}: ${info.valid_from}  |  ${t("drm_valid_to", lang)}: ${info.valid_to}`);
    } catch (err) {
      logFn(`❌ ${t("drm_download_failed", lang)}: ${String(err)}`);
    }
  };

  const browseGbeExe = async () => {
    const path = await SelectGameExecutable();
    if (path) setGbeExePath(path);
  };

  // ── 明文授权 ──────────────────────────────────────────────────────────────
  const refreshLua = async (appidRaw?: string) => {
    const raw = (appidRaw ?? plainAppid).trim();
    if (!/^\d+$/.test(raw)) {
      setImportStatus({ kind: "warning", title: t("drm_tip_valid_appid", lang) });
      return;
    }
    try {
      const manifest = (await GetDenuvoLuaStatus(Number(raw))) as DenuvoLuaManifest;
      setLuaManifest(manifest);
      setLuaAppid(raw);
    } catch (err) {
      setLuaManifest({
        status: "read_failed",
        path: "",
        has_legacy: false,
        message: String(err),
      });
      setLuaAppid(raw);
    }
  };

  const runExtract = async () => {
    const raw = plainAppid.trim();
    if (!/^\d+$/.test(raw)) {
      log(setPlainLogs, `⚠ ${t("drm_tip_valid_appid", lang)}`);
      setExtractStatus({ kind: "warning", title: t("drm_tip_valid_appid", lang) });
      return;
    }
    setExtracting(true);
    setExtractStatus({ kind: "busy", title: t("drm_plain_extracting", lang) });
    log(setPlainLogs, `🔄 ${t("drm_plain_start_extract", lang)} ${raw} ...`);
    try {
      const res = (await ExtractDenuvoTicket(Number(raw))) as DenuvoExtractResult;
      if (res.cancelled) {
        setExtractStatus({ kind: "info", title: t("drm_plain_cancelled", lang) });
        log(setPlainLogs, `⏹ ${t("drm_plain_cancelled", lang)}`);
      } else if (res.success) {
        if (res.appid) setPlainAppid(String(res.appid));
        if (res.path) setTicketsPath(res.path);
        const name = res.game_name || t("drm_plain_unknown_game", lang);
        setExtractStatus({
          kind: "success",
          title: t("drm_plain_status_ok", lang),
          message: `${name} · ${t("drm_plain_ticket_size", lang)}: AppTicket ${res.app_ticket_len}B / ETicket ${res.eticket_len}B · SteamID ${res.steam_id}`,
          detail: res.path,
        });
        log(
          setPlainLogs,
          `✅ ${t("drm_plain_status_ok", lang)}: AppID ${res.appid}, SteamID ${res.steam_id}`
        );
        if (res.path) log(setPlainLogs, `   ${res.path}`);
        void refreshLua(String(res.appid || raw));
      } else {
        setExtractStatus({ kind: "error", title: t("drm_plain_status_failed", lang), message: res.message });
        log(setPlainLogs, `❌ ${res.message}`);
      }
    } catch (err) {
      setExtractStatus({ kind: "error", title: t("drm_plain_status_failed", lang), message: String(err) });
      log(setPlainLogs, `❌ ${String(err)}`);
    } finally {
      setExtracting(false);
    }
  };

  const cancelExtract = async () => {
    try {
      await CancelDenuvoExtract();
      log(setPlainLogs, `⏹ ${t("drm_plain_cancel", lang)}`);
    } catch (err) {
      log(setPlainLogs, `❌ ${String(err)}`);
    }
  };

  const pickTickets = async () => {
    const path = await PickDenuvoTicketsFile();
    if (!path) return;
    setTicketsPath(path);
    setImportStatus(null);
    setLastImport(null);
    setLegacyConfirm(null);
  };

  const runImport = async (path: string, removeLegacy: boolean) => {
    if (importing) return;
    const target = path.trim();
    if (!target) {
      setImportStatus({ kind: "warning", title: t("drm_plain_tickets_placeholder", lang) });
      return;
    }
    setImporting(true);
    setLegacyConfirm(null);
    setImportStatus({ kind: "busy", title: t("drm_plain_importing", lang) });
    log(setPlainLogs, `🔄 ${t("drm_plain_start_import", lang)}: ${target}`);
    try {
      const res = (await ImportDenuvoTicket(target, removeLegacy)) as DenuvoImportResult;
      if (res.appid) setPlainAppid(String(res.appid));

      if (res.need_confirm_legacy) {
        setLegacyConfirm({ path: target, message: res.message });
        setImportStatus({ kind: "warning", title: t("drm_plain_legacy_title", lang), message: res.message });
        log(setPlainLogs, `⚠ ${t("drm_plain_legacy_title", lang)}`);
        return;
      }

      if (res.success) {
        setLastImport(res);
        setImportStatus({
          kind: res.warning ? "warning" : "success",
          title: t("drm_plain_status_ok", lang),
          message:
            res.warning ||
            `AppTicket ${res.app_ticket_len}B / ETicket ${res.eticket_len}B · SteamID ${res.steam_id} · ${t("drm_plain_import_done_hint", lang)}`,
          detail: `HKCU\\${res.registry_path}`,
        });
        log(
          setPlainLogs,
          `✅ ${t("drm_plain_status_ok", lang)}: AppID ${res.appid}, SteamID ${res.steam_id}`
        );
        log(setPlainLogs, `   HKCU\\${res.registry_path}`);
        if (res.warning) log(setPlainLogs, `⚠ ${res.warning}`);
        void refreshLua(String(res.appid || plainAppid));
      } else {
        setLastImport(null);
        setImportStatus({
          kind: "error",
          title: t("drm_plain_status_failed", lang),
          message: res.message,
          detail: res.lua_path,
        });
        log(setPlainLogs, `❌ ${res.message}`);
      }
    } catch (err) {
      setImportStatus({ kind: "error", title: t("drm_plain_status_failed", lang), message: String(err) });
      log(setPlainLogs, `❌ ${String(err)}`);
    } finally {
      setImporting(false);
    }
  };

  // 拖入 tickets.txt：后端 drop handler 会发出事件，这里直接执行导入
  const importRef = useRef<(path: string, removeLegacy: boolean) => void>(() => {});
  importRef.current = (path, removeLegacy) => {
    void runImport(path, removeLegacy);
  };

  useEffect(() => {
    const off = Events.On("denuvo:tickets-dropped", (event: any) => {
      const path = event.data as string | undefined;
      if (!path) return;
      setActiveTab("plain");
      setTicketsPath(path);
      setLastImport(null);
      setImportStatus(null);
      setLegacyConfirm(null);
      log(setPlainLogs, `📥 ${path}`);
      importRef.current(path, false);
    });
    return () => off();
  }, []);

  const luaStatusLabel = (status: string) => {
    switch (status) {
      case "not_configured":
        return t("drm_plain_lua_not_configured", lang);
      case "not_found":
        return t("drm_plain_lua_not_found", lang);
      case "disabled_only":
        return t("drm_plain_lua_disabled_only", lang);
      case "no_addappid":
        return t("drm_plain_lua_no_addappid", lang);
      case "ready":
        return t("drm_plain_lua_ready", lang);
      case "read_failed":
        return t("drm_plain_lua_read_failed", lang);
      default:
        return status;
    }
  };

  const luaStatusKind = (status: string): StatusKind => {
    switch (status) {
      case "ready":
        return "success";
      case "read_failed":
        return "error";
      case "disabled_only":
      case "no_addappid":
        return "warning";
      default:
        return "info";
    }
  };

  // ── 授权 ──────────────────────────────────────────────────────────────────
  const authorizeGbe = async () => {
    if (!gbeCw) {
      log(setGbeLogs, `⚠ ${t("drm_tip_decrypt_first", lang)}`);
      return;
    }
    if (!gbeExePath) {
      log(setGbeLogs, `⚠ ${t("drm_gbe_exe", lang)}`);
      return;
    }
    setGbeBusy(true);
    try {
      const res = (await AuthorizeGbeMode(gbeCw, gbeExePath, gbeDlc, gbeUseLua)) as DrmResult;
      log(setGbeLogs, res.message);
    } catch (err) {
      log(setGbeLogs, `❌ ${t("drm_auth_failed", lang)}: ${String(err)}`);
    } finally {
      setGbeBusy(false);
    }
  };

  const authorizeGl = async () => {
    if (!glCw) {
      log(setGlLogs, `⚠ ${t("drm_tip_decrypt_first", lang)}`);
      return;
    }
    setGlBusy(true);
    try {
      const res = (await AuthorizeGlMode(glCw)) as DrmResult;
      log(setGlLogs, res.message);
    } catch (err) {
      log(setGlLogs, `❌ ${t("drm_auth_failed", lang)}: ${String(err)}`);
    } finally {
      setGlBusy(false);
    }
  };

  const authorizeOst = async () => {
    if (!ostCw) {
      log(setOstLogs, `⚠ ${t("drm_tip_decrypt_first", lang)}`);
      return;
    }
    setOstBusy(true);
    try {
      const res = (await AuthorizeOstMode(ostCw)) as DrmResult;
      log(setOstLogs, res.message);
    } catch (err) {
      log(setOstLogs, `❌ ${t("drm_auth_failed", lang)}: ${String(err)}`);
    } finally {
      setOstBusy(false);
    }
  };

  // ── 提取工具 ──────────────────────────────────────────────────────────────
  const extractAuthCode = async () => {
    if (!extractAppid.trim() || !/^\d+$/.test(extractAppid.trim())) {
      log(setExtLogs, `⚠ ${t("drm_tip_valid_appid", lang)}`);
      return;
    }
    setExtBusy(true);
    log(setExtLogs, `🔄 ${t("drm_extract_appid", lang)} ${extractAppid} ...`);
    try {
      const res = (await ExtractAuthCode(Number(extractAppid.trim()))) as DrmResult;
      log(setExtLogs, res.message);
    } catch (err) {
      log(setExtLogs, `❌ ${String(err)}`);
    } finally {
      setExtBusy(false);
    }
  };

  const extractCwFile = async () => {
    if (!extractAppid.trim() || !/^\d+$/.test(extractAppid.trim())) {
      log(setExtLogs, `⚠ ${t("drm_tip_valid_appid", lang)}`);
      return;
    }
    setExtBusy(true);
    log(setExtLogs, `🔄 ${t("drm_extract_cw", lang)} ${extractAppid} ...`);
    try {
      const res = (await ExtractCwFile(Number(extractAppid.trim()))) as DrmResult;
      log(setExtLogs, res.message);
    } catch (err) {
      log(setExtLogs, `❌ ${String(err)}`);
    } finally {
      setExtBusy(false);
    }
  };

  const fixE0 = async () => {
    if (!e0Cw) {
      log(setExtLogs, `⚠ ${t("drm_tip_decrypt_first", lang)}`);
      return;
    }
    try {
      const res = (await FixE0Error(e0Cw.appid, e0Cw.steam_id)) as DrmResult;
      log(setExtLogs, res.message);
    } catch (err) {
      log(setExtLogs, `❌ ${String(err)}`);
    }
  };

  // ── 渲染片段 ──────────────────────────────────────────────────────────────
  const renderCwSource = (
    cwPath: string,
    setCwPath: (p: string) => void,
    setCw: (c: CwInfo | null) => void,
    logFn: (m: string) => void,
    withLinks: boolean
  ) => (
    <Card
      icon={<FileText className="w-4 h-4" />}
      title={t("drm_step1", lang)}
      desc={t("drm_cw_file_hint", lang)}
    >
      <Field label={t("drm_cw_file", lang)}>
        <div className="flex items-center gap-2">
          <input
            type="text"
            readOnly
            value={cwPath}
            placeholder={t("drm_cw_placeholder", lang)}
            className={inputCls}
          />
          <button type="button" onClick={() => browseCw(setCwPath)} className={btnSecondary}>
            {t("drm_browse", lang)}
          </button>
          <button
            type="button"
            onClick={() => decryptCw(cwPath, setCw, logFn)}
            disabled={!cwPath}
            className={btnPrimary}
          >
            {t("drm_decrypt", lang)}
          </button>
        </div>
      </Field>

      <Field label={t("drm_auth_code", lang)} hint={t("drm_auth_code_hint", lang)}>
        <div className="flex items-center gap-2">
          <input
            type="text"
            value={authCode}
            onChange={(e) => setAuthCode(e.target.value)}
            placeholder={t("drm_auth_code_placeholder", lang)}
            className={inputCls}
          />
          <button
            type="button"
            onClick={() => downloadByCode(authCode, setCw, logFn)}
            disabled={!authCode.trim()}
            className={btnPrimary}
          >
            <CloudDownload className="w-4 h-4" />
            {t("drm_download_decrypt", lang)}
          </button>
        </div>
      </Field>

      {withLinks && (
        <div className="flex items-center gap-4 pt-0.5">
          <span className="text-xs text-muted-foreground">{t("drm_online_auth", lang)}</span>
          <a
            href="https://drm.steam.run"
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
          >
            {t("drm_link_stool", lang)} <ExternalLink className="w-3 h-3" />
          </a>
          <a
            href="https://steam.sakuranoyuki.de5.net"
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
          >
            {t("drm_link_sixing", lang)} <ExternalLink className="w-3 h-3" />
          </a>
        </div>
      )}
    </Card>
  );

  const renderInfoCard = (cw: CwInfo | null) => (
    <Card icon={<Info className="w-4 h-4" />} title={t("drm_info_title", lang)}>
      {cw ? (
        <div className="flex flex-col gap-1.5">
          <MetaRow label="AppID" value={String(cw.appid)} />
          <MetaRow label="SteamID" value={String(cw.steam_id)} />
          <MetaRow label={t("drm_valid_from", lang)} value={cw.valid_from} mono={false} />
          <MetaRow label={t("drm_valid_to", lang)} value={cw.valid_to} mono={false} />
        </div>
      ) : (
        <div className="text-xs text-muted-foreground">-</div>
      )}
    </Card>
  );

  const tabs: { key: TabKey; label: string; icon: React.ReactNode }[] = [
    { key: "plain", label: t("drm_tab_plain", lang), icon: <FileKey2 className="w-3.5 h-3.5" /> },
    { key: "gbe", label: t("drm_tab_gbe", lang), icon: <ShieldCheck className="w-3.5 h-3.5" /> },
    { key: "gl", label: t("drm_tab_gl", lang), icon: <ShieldCheck className="w-3.5 h-3.5" /> },
    { key: "ost", label: t("drm_tab_ost", lang), icon: <ShieldCheck className="w-3.5 h-3.5" /> },
    { key: "extractor", label: t("drm_tab_extractor", lang), icon: <Wrench className="w-3.5 h-3.5" /> },
  ];

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-4 overflow-y-auto custom-scrollbar">
      <div>
        <h1 className="text-xl font-semibold text-foreground">{t("drm_page_title", lang)}</h1>
        <p className="mt-0.5 text-xs text-muted-foreground">{t("drm_page_desc", lang)}</p>
      </div>

      <div className="inline-flex self-start flex-wrap gap-1 p-1 rounded-xl bg-black/[0.03] dark:bg-white/[0.03] border border-white/30 dark:border-white/10">
        {tabs.map((tab) => (
          <button
            key={tab.key}
            type="button"
            onClick={() => setActiveTab(tab.key)}
            className={cn(
              "inline-flex items-center gap-1.5 px-3 h-8 rounded-lg text-sm font-medium transition-all",
              activeTab === tab.key
                ? "bg-primary text-primary-foreground shadow-sm"
                : "text-muted-foreground hover:text-foreground"
            )}
          >
            {tab.icon}
            {tab.label}
          </button>
        ))}
      </div>

      {activeTab === "plain" && (
        <>
          <div className="grid gap-4 xl:grid-cols-2">
            <Card
              icon={<Download className="w-4 h-4" />}
              title={t("drm_plain_extract_card", lang)}
              desc={t("drm_plain_extract_desc", lang)}
            >
              <Field label={t("drm_extract_appid", lang)} hint={t("drm_plain_extract_hint", lang)}>
                <div className="flex items-center gap-2">
                  <input
                    type="text"
                    value={plainAppid}
                    onChange={(e) => setPlainAppid(e.target.value)}
                    placeholder={t("drm_plain_appid_placeholder", lang)}
                    className={inputCls}
                  />
                  <button
                    type="button"
                    onClick={runExtract}
                    disabled={extracting}
                    className={btnPrimary}
                  >
                    {extracting ? (
                      <Loader2 className="w-4 h-4 animate-spin" />
                    ) : (
                      <Download className="w-4 h-4" />
                    )}
                    {extracting ? t("drm_plain_extracting", lang) : t("drm_plain_extract_btn", lang)}
                  </button>
                </div>
              </Field>

              {extracting && (
                <button type="button" onClick={cancelExtract} className={cn(btnSecondary, "self-start")}>
                  <X className="w-4 h-4" />
                  {t("drm_plain_cancel", lang)}
                </button>
              )}

              <StatusBar status={extractStatus} />

              {extractStatus?.kind === "success" && ticketsPath && (
                <button
                  type="button"
                  onClick={() => OpenDenuvoPath(ticketsPath)}
                  className={cn(btnSecondary, "self-start")}
                >
                  <FolderOpen className="w-4 h-4" />
                  {t("drm_plain_open_folder", lang)}
                </button>
              )}
            </Card>

            <Card
              icon={<Upload className="w-4 h-4" />}
              title={t("drm_plain_import_card", lang)}
              desc={t("drm_plain_import_desc", lang)}
            >
              <Field label="tickets.txt" hint={t("drm_plain_import_hint", lang)}>
                <div className="flex items-center gap-2">
                  <input
                    type="text"
                    readOnly
                    value={ticketsPath}
                    placeholder={t("drm_plain_tickets_placeholder", lang)}
                    className={inputCls}
                  />
                  <button type="button" onClick={pickTickets} className={btnSecondary}>
                    {t("drm_browse", lang)}
                  </button>
                </div>
              </Field>

              <button
                type="button"
                onClick={pickTickets}
                className="flex flex-col items-center justify-center gap-1.5 h-20 rounded-lg border border-dashed border-white/40 dark:border-white/15 bg-black/[0.02] dark:bg-white/[0.02] text-xs text-muted-foreground hover:border-primary/50 hover:text-foreground transition-colors"
              >
                <Upload className="w-5 h-5" />
                {t("drm_plain_drop", lang)}
              </button>

              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => runImport(ticketsPath, false)}
                  disabled={!ticketsPath || importing || extracting}
                  className={btnPrimary}
                >
                  {importing ? (
                    <Loader2 className="w-4 h-4 animate-spin" />
                  ) : (
                    <FileKey2 className="w-4 h-4" />
                  )}
                  {importing ? t("drm_plain_importing", lang) : t("drm_plain_import_btn", lang)}
                </button>
                {ticketsPath && (
                  <button
                    type="button"
                    onClick={() => OpenDenuvoPath(ticketsPath)}
                    className={btnSecondary}
                  >
                    <FolderOpen className="w-4 h-4" />
                    {t("drm_plain_open_folder", lang)}
                  </button>
                )}
              </div>

              <StatusBar status={importStatus} />

              {legacyConfirm && (
                <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 flex flex-col gap-2">
                  <div className="text-xs font-medium text-amber-600 dark:text-amber-400">
                    {t("drm_plain_legacy_title", lang)}
                  </div>
                  <div className="text-[11px] leading-relaxed text-muted-foreground break-words">
                    {legacyConfirm.message}
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => runImport(legacyConfirm.path, true)}
                      disabled={importing}
                      className={btnPrimary}
                    >
                      <AlertTriangle className="w-4 h-4" />
                      {t("drm_plain_legacy_confirm", lang)}
                    </button>
                    <button
                      type="button"
                      onClick={() => setLegacyConfirm(null)}
                      className={btnSecondary}
                    >
                      {t("cancel", lang)}
                    </button>
                  </div>
                </div>
              )}

              {lastImport?.success && (
                <div className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.02] px-3 py-2 flex flex-col gap-1.5">
                  <MetaRow label={t("drm_plain_registry", lang)} value={`HKCU\\${lastImport.registry_path}`} />
                  <MetaRow label={t("drm_plain_ticket_size", lang)} value={`AppTicket ${lastImport.app_ticket_len}B / ETicket ${lastImport.eticket_len}B`} />
                  <MetaRow label={t("drm_plain_steamid", lang)} value={String(lastImport.steam_id)} />
                  {lastImport.lua_path && (
                    <MetaRow label={t("drm_plain_lua_path", lang)} value={lastImport.lua_path} />
                  )}
                </div>
              )}
            </Card>
          </div>

          <Card icon={<ListChecks className="w-4 h-4" />} title={t("drm_plain_lua_title", lang)} desc={t("drm_plain_lua_desc", lang)}>
            <div className="flex items-start gap-3">
              {luaManifest ? (
                <span
                  className={cn(
                    "shrink-0 inline-flex items-center gap-1 px-2 h-6 rounded-md border text-[11px] font-medium",
                    luaStatusKind(luaManifest.status) === "success" &&
                      "border-emerald-500/30 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400",
                    luaStatusKind(luaManifest.status) === "warning" &&
                      "border-amber-500/30 bg-amber-500/10 text-amber-600 dark:text-amber-400",
                    luaStatusKind(luaManifest.status) === "error" &&
                      "border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400",
                    luaStatusKind(luaManifest.status) === "info" &&
                      "border-sky-500/30 bg-sky-500/10 text-sky-600 dark:text-sky-400"
                  )}
                >
                  {luaStatusLabel(luaManifest.status)}
                </span>
              ) : (
                <span className="shrink-0 inline-flex items-center px-2 h-6 rounded-md border border-white/30 dark:border-white/10 text-[11px] text-muted-foreground">
                  {t("drm_plain_lua_idle", lang)}
                </span>
              )}
              <div className="min-w-0 flex-1 text-[11px] leading-relaxed text-muted-foreground">
                {luaManifest ? (
                  <>
                    {luaAppid && <span className="font-mono">AppID {luaAppid}</span>}
                    {luaManifest.has_legacy && (
                      <span className="ml-1 text-amber-600 dark:text-amber-400">
                        · {t("drm_plain_lua_legacy", lang)}
                      </span>
                    )}
                    {luaManifest.message && <div className="mt-0.5 break-words">{luaManifest.message}</div>}
                    {luaManifest.path && (
                      <div className="mt-0.5 break-all font-mono opacity-70">{luaManifest.path}</div>
                    )}
                  </>
                ) : (
                  t("drm_plain_lua_idle", lang)
                )}
              </div>
              <button
                type="button"
                onClick={() => refreshLua()}
                className={cn(btnSecondary, "shrink-0")}
              >
                <RefreshCw className="w-4 h-4" />
                {t("drm_plain_lua_check", lang)}
              </button>
            </div>
          </Card>

          <LogPanel logs={plainLogs} onClear={() => setPlainLogs([])} innerRef={plainLogRef} />
        </>
      )}

      {activeTab === "gbe" && (
        <>
          <div className="grid gap-4 xl:grid-cols-2">
            {renderCwSource(gbeCwPath, setGbeCwPath, setGbeCw, (m) => log(setGbeLogs, m), true)}
            {renderInfoCard(gbeCw)}
          </div>

          <Card
            icon={<ShieldCheck className="w-4 h-4" />}
            title={t("drm_step2_gbe", lang)}
          >
            <Field label={t("drm_gbe_exe", lang)} hint={t("drm_gbe_exe_hint", lang)}>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={gbeExePath}
                  placeholder=".exe"
                  className={inputCls}
                />
                <button type="button" onClick={browseGbeExe} className={btnSecondary}>
                  <FolderOpen className="w-4 h-4" />
                  {t("drm_browse", lang)}
                </button>
              </div>
            </Field>
            <Field label={t("drm_dlcs", lang)} hint={t("drm_dlcs_hint", lang)}>
              <div className="flex items-center gap-3">
                <input
                  type="text"
                  value={gbeDlc}
                  onChange={(e) => setGbeDlc(e.target.value)}
                  placeholder="123,456,789"
                  className={inputCls}
                />
                <label className="flex items-center gap-2 text-sm text-foreground cursor-pointer select-none shrink-0">
                  <input
                    type="checkbox"
                    checked={gbeUseLua}
                    onChange={(e) => setGbeUseLua(e.target.checked)}
                    className="w-4 h-4 accent-primary"
                  />
                  {t("drm_use_lua", lang)}
                </label>
              </div>
            </Field>
          </Card>

          <button
            type="button"
            onClick={authorizeGbe}
            disabled={!gbeCw || !gbeExePath || gbeBusy}
            className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
          >
            <ShieldCheck className="w-5 h-5" />
            {gbeBusy ? t("processing", lang) : t("drm_auth_btn_gbe", lang)}
          </button>

          <LogPanel logs={gbeLogs} onClear={() => setGbeLogs([])} innerRef={gbeLogRef} />
        </>
      )}

      {activeTab === "gl" && (
        <>
          <div className="grid gap-4 xl:grid-cols-2">
            {renderCwSource(glCwPath, setGlCwPath, setGlCw, (m) => log(setGlLogs, m), true)}
            {renderInfoCard(glCw)}
          </div>

          <Card icon={<Info className="w-4 h-4" />} title={t("drm_step2_gl", lang)} desc={t("drm_gl_desc", lang)}>
            <button
              type="button"
              onClick={authorizeGl}
              disabled={!glCw || glBusy}
              className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
            >
              <ShieldCheck className="w-5 h-5" />
              {glBusy ? t("processing", lang) : t("drm_auth_btn_gl", lang)}
            </button>
          </Card>

          <LogPanel logs={glLogs} onClear={() => setGlLogs([])} innerRef={glLogRef} />
        </>
      )}

      {activeTab === "ost" && (
        <>
          <div className="grid gap-4 xl:grid-cols-2">
            {renderCwSource(ostCwPath, setOstCwPath, setOstCw, (m) => log(setOstLogs, m), false)}
            {renderInfoCard(ostCw)}
          </div>

          <Card icon={<Info className="w-4 h-4" />} title={t("drm_step2_ost", lang)} desc={t("drm_ost_desc", lang)}>
            <button
              type="button"
              onClick={authorizeOst}
              disabled={!ostCw || ostBusy}
              className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
            >
              <ShieldCheck className="w-5 h-5" />
              {ostBusy ? t("processing", lang) : t("drm_auth_btn_ost", lang)}
            </button>
          </Card>

          <LogPanel logs={ostLogs} onClear={() => setOstLogs([])} innerRef={ostLogRef} />
        </>
      )}

      {activeTab === "extractor" && (
        <>
          <Card icon={<Tag className="w-4 h-4" />} title={t("drm_extract_title", lang)} desc={t("drm_extract_op_hint", lang)}>
            <Field label={t("drm_extract_appid", lang)} hint={t("drm_extract_appid_hint", lang)}>
              <input
                type="text"
                value={extractAppid}
                onChange={(e) => setExtractAppid(e.target.value)}
                placeholder={t("drm_extract_appid_hint", lang)}
                className={cn(inputCls, "w-full flex-none")}
              />
            </Field>
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={extractAuthCode}
                disabled={extBusy}
                className={btnSecondary}
              >
                <ShieldCheck className="w-4 h-4" />
                {t("drm_gen_authcode", lang)}
              </button>
              <button
                type="button"
                onClick={extractCwFile}
                disabled={extBusy}
                className={btnPrimary}
              >
                <Save className="w-4 h-4" />
                {t("drm_extract_cw", lang)}
              </button>
            </div>
          </Card>

          <Card icon={<Heart className="w-4 h-4" />} title={t("drm_toolbox", lang)}>
            <div className="flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <div className="text-sm text-foreground">{t("drm_fix_e0", lang)}</div>
                <div className="text-[11px] text-muted-foreground">{t("drm_fix_e0_hint", lang)}</div>
              </div>
              <button type="button" onClick={fixE0} className={btnSecondary}>
                <AlertTriangle className="w-4 h-4" />
                {t("drm_fix_e0", lang)}
              </button>
            </div>
          </Card>

          <LogPanel logs={extLogs} onClear={() => setExtLogs([])} innerRef={extLogRef} height={180} />
        </>
      )}
    </div>
  );
}
