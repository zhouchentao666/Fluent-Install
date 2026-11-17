import { useEffect, useRef, useState } from "react";
import {
  ApplyUplayBypass,
  DetectUplayDll,
  SelectGameExecutable,
  UplayCommonTargets,
  UplayLoaderAvailable,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { Events } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  FolderOpen,
  Gamepad2,
  Trash2,
  Shield,
  User,
  Mail,
  Globe,
  Save,
  Package,
} from "lucide-react";

interface UplayBypassResult {
  success: boolean;
  message: string;
}

interface LogLine {
  time: string;
  message: string;
}

// ── 通用组件 ────────────────────────────────────────────────────────────────

function Card({ title, children }: { title: string; children: React.ReactNode }) {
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
      <div className="shrink-0 w-44">
        <div className="text-sm text-foreground">{title}</div>
        {desc && <div className="text-xs text-muted-foreground mt-0.5">{desc}</div>}
      </div>
      <div className="flex-1 min-w-0">{children}</div>
    </div>
  );
}

function LogCard({
  logs,
  onClear,
  innerRef,
  height = 200,
}: {
  logs: LogLine[];
  onClear: () => void;
  innerRef?: React.RefObject<HTMLDivElement>;
  height?: number;
}) {
  const { language: lang } = useConfig();
  return (
    <div className="flex-1 min-h-0 rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
      <div className="flex items-center justify-between mb-3">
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
        className="flex-1 min-h-[120px] overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
        style={{ maxHeight: height }}
      >
        {logs.length === 0 ? (
          <span className="text-muted-foreground">-</span>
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

export default function UplayPage() {
  const { language: lang } = useConfig();

  const [exePath, setExePath] = useState("");
  const [targetDll, setTargetDll] = useState("");
  const [commonTargets, setCommonTargets] = useState<string[]>([]);
  const [detectedDlls, setDetectedDlls] = useState<string[]>([]);
  const [loaderAvailable, setLoaderAvailable] = useState(false);

  // 配置项
  const [username, setUsername] = useState("Goldberg");
  const [userId, setUserId] = useState("");
  const [email, setEmail] = useState("gold@berg");
  const [language, setLanguage] = useState("en-US");
  const [saveType, setSaveType] = useState(0);
  const [savePath, setSavePath] = useState("SAVE_GAMES");
  const [dlcs, setDlcs] = useState("");
  const [items, setItems] = useState("");

  const [busy, setBusy] = useState(false);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const logRef = useRef<HTMLDivElement>(null);

  const log = (message: string) => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev, { time, message }]);
  };

  useEffect(() => {
    const unsub = Events.On("uplay:log", (event: { data: string }) => {
      log(String(event.data));
    });
    return () => unsub();
  }, []);

  useEffect(() => {
    const ref = logRef.current;
    if (ref) ref.scrollTop = ref.scrollHeight;
  }, [logs]);

  // 初始化加载
  useEffect(() => {
    UplayLoaderAvailable().then((available) => {
      setLoaderAvailable(available);
      if (!available) {
        log("⚠ " + t("uplay_loader_unavailable", lang));
      }
    });
    UplayCommonTargets().then((targets) => {
      setCommonTargets(targets || []);
    });
  }, [lang]);

  // 当exe路径改变时检测DLL
  useEffect(() => {
    if (exePath) {
      DetectUplayDll(exePath).then((dlls) => {
        setDetectedDlls(dlls || []);
        if (dlls && dlls.length > 0 && !targetDll) {
          setTargetDll(dlls[0]);
          log(t("uplay_detected_dlls", lang) + ": " + dlls.join(", "));
        }
      });
    }
  }, [exePath, lang]);

  const browseExe = async () => {
    const path = await SelectGameExecutable();
    if (path) {
      setExePath(path);
      log(t("uplay_selected_exe", lang) + ": " + path);
    }
  };

  const generateUUID = () => {
    return "xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx".replace(/[xy]/g, (c) => {
      const r = (Math.random() * 16) | 0;
      const v = c === "x" ? r : (r & 0x3) | 0x8;
      return v.toString(16);
    });
  };

  const parseIds = (input: string): number[] => {
    return input
      .split(/[,\s]+/)
      .map((s) => parseInt(s.trim(), 10))
      .filter((n) => !isNaN(n) && n > 0);
  };

  const doApply = async () => {
    if (!exePath) {
      log(`⚠ ${t("uplay_tip_select_exe", lang)}`);
      return;
    }
    if (!targetDll) {
      log(`⚠ ${t("uplay_tip_select_dll", lang)}`);
      return;
    }
    if (!loaderAvailable) {
      log(`❌ ${t("uplay_loader_unavailable", lang)}`);
      return;
    }

    setBusy(true);
    log(`🔄 ${t("uplay_applying", lang)}...`);

    try {
      const finalUserId = userId.trim() || generateUUID();
      const res = (await ApplyUplayBypass({
        game_exe_path: exePath,
        target_dll: targetDll,
        username: username.trim() || "Goldberg",
        user_id: finalUserId,
        email: email.trim() || "gold@berg",
        language: language.trim() || "en-US",
        save_type: saveType,
        save_path: savePath.trim() || "SAVE_GAMES",
        dlcs: parseIds(dlcs),
        items: parseIds(items),
      })) as UplayBypassResult;

      if (res.success) {
        log(`✅ ${t("uplay_success", lang)}`);
        log(res.message);
      } else {
        log(`❌ ${t("uplay_failed", lang)}: ${res.message}`);
      }
    } catch (err) {
      log(`❌ ${t("uplay_failed", lang)}: ${String(err)}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      <div>
        <h1 className="text-xl font-semibold text-foreground">{t("uplay_page_title", lang)}</h1>
        <p className="text-xs text-muted-foreground mt-1.5 max-w-3xl">{t("uplay_desc", lang)}</p>
      </div>

      {/* 步骤 1：选择游戏文件 */}
      <Card title={t("uplay_step1", lang)}>
        <GroupRow
          icon={<FolderOpen className="w-4 h-4" />}
          title={t("uplay_exe", lang)}
          desc={t("uplay_exe_hint", lang)}
        >
          <div className="flex items-center gap-2">
            <input
              type="text"
              readOnly
              value={exePath}
              placeholder={t("uplay_exe_placeholder", lang)}
              className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
            />
            <button
              type="button"
              onClick={browseExe}
              className="h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
            >
              {t("browse", lang)}
            </button>
          </div>
        </GroupRow>

        <GroupRow
          icon={<Gamepad2 className="w-4 h-4" />}
          title={t("uplay_target_dll", lang)}
          desc={t("uplay_target_dll_hint", lang)}
        >
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-2">
              <input
                type="text"
                value={targetDll}
                onChange={(e) => setTargetDll(e.target.value)}
                placeholder={t("uplay_target_dll_placeholder", lang)}
                className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
              />
            </div>
            {detectedDlls.length > 0 && (
              <div className="flex flex-wrap gap-1">
                <span className="text-xs text-muted-foreground">{t("uplay_detected", lang)}:</span>
                {detectedDlls.map((dll) => (
                  <button
                    key={dll}
                    type="button"
                    onClick={() => setTargetDll(dll)}
                    className="text-xs px-2 py-0.5 rounded bg-primary/10 text-primary hover:bg-primary/20 transition-colors"
                  >
                    {dll}
                  </button>
                ))}
              </div>
            )}
            <div className="flex flex-wrap gap-1">
              <span className="text-xs text-muted-foreground">{t("uplay_common_targets", lang)}:</span>
              {commonTargets.map((dll) => (
                <button
                  key={dll}
                  type="button"
                  onClick={() => setTargetDll(dll)}
                  className="text-xs px-2 py-0.5 rounded bg-black/5 dark:bg-white/5 text-muted-foreground hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
                >
                  {dll}
                </button>
              ))}
            </div>
          </div>
        </GroupRow>
      </Card>

      {/* 步骤 2：模拟器配置 */}
      <Card title={t("uplay_step2", lang)}>
        <div className="grid grid-cols-2 gap-4">
          <GroupRow icon={<User className="w-4 h-4" />} title={t("uplay_username", lang)} desc={t("uplay_username_hint", lang)}>
            <input
              type="text"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="Goldberg"
              className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
            />
          </GroupRow>

          <GroupRow icon={<Shield className="w-4 h-4" />} title={t("uplay_userid", lang)} desc={t("uplay_userid_hint", lang)}>
            <div className="flex items-center gap-2">
              <input
                type="text"
                value={userId}
                onChange={(e) => setUserId(e.target.value)}
                placeholder={t("uplay_userid_placeholder", lang)}
                className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
              />
              <button
                type="button"
                onClick={() => setUserId(generateUUID())}
                className="h-9 px-2 rounded-lg text-xs font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                {t("uplay_generate", lang)}
              </button>
            </div>
          </GroupRow>

          <GroupRow icon={<Mail className="w-4 h-4" />} title={t("uplay_email", lang)} desc={t("uplay_email_hint", lang)}>
            <input
              type="text"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="gold@berg"
              className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
            />
          </GroupRow>

          <GroupRow icon={<Globe className="w-4 h-4" />} title={t("uplay_language", lang)} desc={t("uplay_language_hint", lang)}>
            <select
              value={language}
              onChange={(e) => setLanguage(e.target.value)}
              className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
            >
              <option value="en-US">English (US)</option>
              <option value="zh-CN">简体中文</option>
              <option value="zh-TW">繁體中文</option>
              <option value="ja-JP">日本語</option>
              <option value="ko-KR">한국어</option>
              <option value="fr-FR">Français</option>
              <option value="de-DE">Deutsch</option>
              <option value="es-ES">Español</option>
              <option value="ru-RU">Русский</option>
              <option value="pt-BR">Português (Brasil)</option>
            </select>
          </GroupRow>

          <GroupRow icon={<Save className="w-4 h-4" />} title={t("uplay_save_type", lang)} desc={t("uplay_save_type_hint", lang)}>
            <select
              value={saveType}
              onChange={(e) => setSaveType(parseInt(e.target.value))}
              className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
            >
              <option value={0}>{t("uplay_save_type_0", lang)}</option>
              <option value={1}>{t("uplay_save_type_1", lang)}</option>
              <option value={2}>{t("uplay_save_type_2", lang)}</option>
            </select>
          </GroupRow>

          <GroupRow icon={<FolderOpen className="w-4 h-4" />} title={t("uplay_save_path", lang)} desc={t("uplay_save_path_hint", lang)}>
            <input
              type="text"
              value={savePath}
              onChange={(e) => setSavePath(e.target.value)}
              placeholder="SAVE_GAMES"
              className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
            />
          </GroupRow>
        </div>

        <div className="h-px bg-black/5 dark:bg-white/10 my-2" />

        <GroupRow icon={<Package className="w-4 h-4" />} title={t("uplay_dlcs", lang)} desc={t("uplay_dlcs_hint", lang)}>
          <input
            type="text"
            value={dlcs}
            onChange={(e) => setDlcs(e.target.value)}
            placeholder={t("uplay_dlcs_placeholder", lang)}
            className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
          />
        </GroupRow>

        <GroupRow icon={<Package className="w-4 h-4" />} title={t("uplay_items", lang)} desc={t("uplay_items_hint", lang)}>
          <input
            type="text"
            value={items}
            onChange={(e) => setItems(e.target.value)}
            placeholder={t("uplay_items_placeholder", lang)}
            className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
          />
        </GroupRow>
      </Card>

      <button
        type="button"
        onClick={doApply}
        disabled={!exePath || !targetDll || busy || !loaderAvailable}
        className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
      >
        <Shield className="w-5 h-5" />
        {busy ? t("uplay_applying", lang) : t("uplay_apply_btn", lang)}
      </button>

      <LogCard logs={logs} onClear={() => setLogs([])} innerRef={logRef} />
    </div>
  );
}