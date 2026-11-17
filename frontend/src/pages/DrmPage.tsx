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
} from "../../bindings/FluentInstallWails/internal/app/app";
import { Events } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  FileText,
  CloudDownload,
  Link2,
  Tag,
  Users,
  Calendar,
  FolderOpen,
  ShieldCheck,
  Heart,
  Save,
  Trash2,
  ExternalLink,
  Wrench,
  AlertTriangle,
  Info,
} from "lucide-react";

// CW 授权信息（与后端 CwInfo 模型对应）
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

interface LogLine {
  time: string;
  message: string;
}

type TabKey = "gbe" | "gl" | "ost" | "extractor";

const TABS: { key: TabKey; label: string }[] = [
  { key: "gbe", label: t("drm_tab_gbe", "zh_CN") },
  { key: "gl", label: t("drm_tab_gl", "zh_CN") },
  { key: "ost", label: t("drm_tab_ost", "zh_CN") },
  { key: "extractor", label: t("drm_tab_extractor", "zh_CN") },
];

// ── 通用卡片组件 ────────────────────────────────────────────────────────────

function Card({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
      <h2 className="text-sm font-medium text-foreground mb-3">{title}</h2>
      <div className="flex flex-col gap-3">{children}</div>
    </div>
  );
}

function GroupRow({
  icon,
  title,
  desc,
  children,
}: {
  icon: React.ReactNode;
  title: string;
  desc?: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex items-center gap-3">
      <div className="shrink-0 text-muted-foreground">{icon}</div>
      <div className="shrink-0 w-40">
        <div className="text-sm text-foreground">{title}</div>
        {desc && <div className="text-xs text-muted-foreground mt-0.5">{desc}</div>}
      </div>
      <div className="flex-1 min-w-0">{children}</div>
    </div>
  );
}

function InfoField({
  icon,
  label,
  value,
}: {
  icon: React.ReactNode;
  label: string;
  value: string;
}) {
  return (
    <div className="flex items-center gap-3">
      <div className="shrink-0 text-muted-foreground">{icon}</div>
      <div className="shrink-0 w-40">
        <div className="text-sm text-foreground">{label}</div>
      </div>
      <div className="flex-1 min-w-0 text-sm text-foreground font-mono truncate">
        {value}
      </div>
    </div>
  );
}

function LogCard({
  logs,
  onClear,
  height = 150,
  innerRef,
}: {
  logs: LogLine[];
  onClear: () => void;
  height?: number;
  innerRef?: React.RefObject<HTMLDivElement>;
}) {
  return (
    <div className="flex-1 min-h-0 rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
      <div className="flex items-center justify-between mb-3">
        <h2 className="text-sm font-medium text-foreground">{t("log", "zh_CN")}</h2>
        <button
          type="button"
          onClick={onClear}
          className="flex items-center gap-1.5 h-7 px-2 rounded-md text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
        >
          <Trash2 className="w-3.5 h-3.5" />
          {t("clear", "zh_CN")}
        </button>
      </div>
      <div
        ref={innerRef}
        className="flex-1 min-h-[120px] overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
        style={{ maxHeight: height }}
      >
        {logs.length === 0 ? (
          <span className="text-muted-foreground">{t("system_initialized", "zh_CN")}</span>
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

function Segmented({
  active,
  onChange,
}: {
  active: TabKey;
  onChange: (k: TabKey) => void;
}) {
  return (
    <div className="inline-flex p-1 rounded-lg bg-black/[0.03] dark:bg-white/[0.03] border border-white/30 dark:border-white/10">
      {TABS.map((tab) => (
        <button
          key={tab.key}
          type="button"
          onClick={() => onChange(tab.key)}
          className={cn(
            "px-4 h-8 rounded-md text-sm font-medium transition-all",
            active === tab.key
              ? "bg-primary text-primary-foreground shadow-sm"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {tab.label}
        </button>
      ))}
    </div>
  );
}

// ── 主页面 ───────────────────────────────────────────────────────────────────

export default function DrmPage() {
  const { language: lang } = useConfig();

  const [activeTab, setActiveTab] = useState<TabKey>("gbe");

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

  // 忙碌状态
  const [gbeBusy, setGbeBusy] = useState(false);
  const [glBusy, setGlBusy] = useState(false);
  const [ostBusy, setOstBusy] = useState(false);
  const [extBusy, setExtBusy] = useState(false);

  // 日志
  const [gbeLogs, setGbeLogs] = useState<LogLine[]>([]);
  const [glLogs, setGlLogs] = useState<LogLine[]>([]);
  const [ostLogs, setOstLogs] = useState<LogLine[]>([]);
  const [extLogs, setExtLogs] = useState<LogLine[]>([]);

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
      gbe: gbeLogRef,
      gl: glLogRef,
      ost: ostLogRef,
      extractor: extLogRef,
    };
    const ref = refs[activeTab].current;
    if (ref) ref.scrollTop = ref.scrollHeight;
  }, [gbeLogs, glLogs, ostLogs, extLogs, activeTab]);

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
      logFn(`✅ 解密成功！AppID ${info.appid}, SteamID ${info.steam_id}`);
      logFn(`   生效: ${info.valid_from}  |  失效: ${info.valid_to}`);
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
      logFn(`   生效: ${info.valid_from}  |  失效: ${info.valid_to}`);
    } catch (err) {
      logFn(`❌ ${t("drm_download_failed", lang)}: ${String(err)}`);
    }
  };

  const browseGbeExe = async () => {
    const path = await SelectGameExecutable();
    if (path) setGbeExePath(path);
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

  // ── 渲染 ──────────────────────────────────────────────────────────────────
  const renderAuthCard = (
    cwPath: string,
    setCwPath: (p: string) => void,
    setCw: (c: CwInfo | null) => void,
    logFn: (m: string) => void,
    withLinks: boolean
  ) => (
    <Card title={t("drm_step1", lang)}>
      {/* CW 文件 */}
      <GroupRow icon={<FileText className="w-4 h-4" />} title={t("drm_cw_file", lang)} desc={t("drm_cw_file_hint", lang)}>
        <div className="flex items-center gap-2">
          <input
            type="text"
            readOnly
            value={cwPath}
            placeholder={t("drm_cw_placeholder", lang)}
            className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
          />
          <button
            type="button"
            onClick={() => browseCw(setCwPath)}
            className="h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
          >
            {t("drm_browse", lang)}
          </button>
          <button
            type="button"
            onClick={() => decryptCw(cwPath, setCw, logFn)}
            disabled={!cwPath}
            className="h-9 px-3 rounded-lg text-sm font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-colors disabled:opacity-50"
          >
            {t("drm_decrypt", lang)}
          </button>
        </div>
      </GroupRow>

      {/* 授权码 */}
      <GroupRow icon={<CloudDownload className="w-4 h-4" />} title={t("drm_auth_code", lang)} desc={t("drm_auth_code_hint", lang)}>
        <div className="flex items-center gap-2">
          <input
            type="text"
            value={authCode}
            onChange={(e) => setAuthCode(e.target.value)}
            placeholder={t("drm_auth_code_placeholder", lang)}
            className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
          />
          <button
            type="button"
            onClick={() => downloadByCode(authCode, setCw, logFn)}
            disabled={!authCode.trim()}
            className="h-9 px-3 rounded-lg text-sm font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-colors disabled:opacity-50"
          >
            {t("drm_download_decrypt", lang)}
          </button>
        </div>
      </GroupRow>

      {/* 在线授权链接 */}
      {withLinks && (
        <GroupRow icon={<Link2 className="w-4 h-4" />} title={t("drm_online_auth", lang)} desc={t("drm_online_auth_hint", lang)}>
          <div className="flex items-center gap-3">
            <a
              href="https://drm.steam.run"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-sm text-primary hover:underline"
            >
              {t("drm_link_stool", lang)} <ExternalLink className="w-3.5 h-3.5" />
            </a>
            <a
              href="https://steam.sakuranoyuki.de5.net"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-sm text-primary hover:underline"
            >
              {t("drm_link_sixing", lang)} <ExternalLink className="w-3.5 h-3.5" />
            </a>
          </div>
        </GroupRow>
      )}
    </Card>
  );

  const renderInfoCard = (cw: CwInfo | null) => (
    <Card title={t("drm_info_title", lang)}>
      {cw ? (
        <>
          <InfoField icon={<Tag className="w-4 h-4" />} label="AppID" value={String(cw.appid)} />
          <InfoField icon={<Users className="w-4 h-4" />} label="SteamID" value={String(cw.steam_id)} />
          <InfoField icon={<Calendar className="w-4 h-4" />} label={t("drm_valid_from", lang)} value={cw.valid_from} />
          <InfoField icon={<Calendar className="w-4 h-4" />} label={t("drm_valid_to", lang)} value={cw.valid_to} />
        </>
      ) : (
        <div className="text-xs text-muted-foreground">-</div>
      )}
    </Card>
  );

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      <h1 className="text-xl font-semibold text-foreground">{t("drm_page_title", lang)}</h1>

      <Segmented active={activeTab} onChange={setActiveTab} />

      {activeTab === "gbe" && (
        <>
          {renderAuthCard(gbeCwPath, setGbeCwPath, setGbeCw, (m) => log(setGbeLogs, m), true)}
          {renderInfoCard(gbeCw)}

          <Card title={t("drm_step2_gbe", lang)}>
            <GroupRow icon={<FolderOpen className="w-4 h-4" />} title={t("drm_gbe_exe", lang)} desc={t("drm_gbe_exe_hint", lang)}>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={gbeExePath}
                  placeholder="选择游戏的 .exe 文件"
                  className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                />
                <button
                  type="button"
                  onClick={browseGbeExe}
                  className="h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
                >
                  {t("drm_browse", lang)}
                </button>
              </div>
            </GroupRow>
            <GroupRow icon={<Tag className="w-4 h-4" />} title={t("drm_dlcs", lang)} desc={t("drm_dlcs_hint", lang)}>
              <div className="flex items-center gap-3">
                <input
                  type="text"
                  value={gbeDlc}
                  onChange={(e) => setGbeDlc(e.target.value)}
                  placeholder="123,456,789"
                  className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                />
                <label className="flex items-center gap-2 text-sm text-foreground cursor-pointer select-none">
                  <input
                    type="checkbox"
                    checked={gbeUseLua}
                    onChange={(e) => setGbeUseLua(e.target.checked)}
                    className="w-4 h-4 accent-primary"
                  />
                  {t("drm_use_lua", lang)}
                </label>
              </div>
            </GroupRow>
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

          <LogCard logs={gbeLogs} onClear={() => setGbeLogs([])} innerRef={gbeLogRef} />
        </>
      )}

      {activeTab === "gl" && (
        <>
          {renderAuthCard(glCwPath, setGlCwPath, setGlCw, (m) => log(setGlLogs, m), true)}
          {renderInfoCard(glCw)}

          <Card title={t("drm_step2_gl", lang)}>
            <GroupRow icon={<Info className="w-4 h-4" />} title={t("drm_gl_desc", lang)} desc="">
              <span className="text-xs text-muted-foreground">{t("drm_gl_desc", lang)}</span>
            </GroupRow>
          </Card>

          <button
            type="button"
            onClick={authorizeGl}
            disabled={!glCw || glBusy}
            className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
          >
            <ShieldCheck className="w-5 h-5" />
            {glBusy ? t("processing", lang) : t("drm_auth_btn_gl", lang)}
          </button>

          <LogCard logs={glLogs} onClear={() => setGlLogs([])} innerRef={glLogRef} />
        </>
      )}

      {activeTab === "ost" && (
        <>
          {renderAuthCard(ostCwPath, setOstCwPath, setOstCw, (m) => log(setOstLogs, m), false)}
          {renderInfoCard(ostCw)}

          <Card title={t("drm_step2_ost", lang)}>
            <GroupRow icon={<Info className="w-4 h-4" />} title={t("drm_ost_desc", lang)} desc="">
              <span className="text-xs text-muted-foreground">{t("drm_ost_desc", lang)}</span>
            </GroupRow>
          </Card>

          <button
            type="button"
            onClick={authorizeOst}
            disabled={!ostCw || ostBusy}
            className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
          >
            <ShieldCheck className="w-5 h-5" />
            {ostBusy ? t("processing", lang) : t("drm_auth_btn_ost", lang)}
          </button>

          <LogCard logs={ostLogs} onClear={() => setOstLogs([])} innerRef={ostLogRef} />
        </>
      )}

      {activeTab === "extractor" && (
        <>
          <Card title={t("drm_extract_title", lang)}>
            <GroupRow icon={<Tag className="w-4 h-4" />} title={t("drm_extract_appid", lang)} desc="">
              <input
                type="text"
                value={extractAppid}
                onChange={(e) => setExtractAppid(e.target.value)}
                placeholder={t("drm_extract_appid_hint", lang)}
                className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
              />
            </GroupRow>
            <GroupRow icon={<Wrench className="w-4 h-4" />} title={t("drm_extract_op_hint", lang)} desc="">
              <div className="flex items-center gap-3">
                <button
                  type="button"
                  onClick={extractAuthCode}
                  disabled={extBusy}
                  className="flex items-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
                >
                  <ShieldCheck className="w-4 h-4" />
                  {t("drm_gen_authcode", lang)}
                </button>
                <button
                  type="button"
                  onClick={extractCwFile}
                  disabled={extBusy}
                  className="flex items-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-colors disabled:opacity-50"
                >
                  <Save className="w-4 h-4" />
                  {t("drm_extract_cw", lang)}
                </button>
              </div>
            </GroupRow>
          </Card>

          <Card title={t("drm_toolbox", lang)}>
            <GroupRow icon={<Heart className="w-4 h-4" />} title={t("drm_fix_e0", lang)} desc={t("drm_fix_e0_hint", lang)}>
              <button
                type="button"
                onClick={fixE0}
                className="flex items-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <AlertTriangle className="w-4 h-4" />
                {t("drm_fix_e0", lang)}
              </button>
            </GroupRow>
          </Card>

          <LogCard logs={extLogs} onClear={() => setExtLogs([])} innerRef={extLogRef} height={200} />
        </>
      )}
    </div>
  );
}