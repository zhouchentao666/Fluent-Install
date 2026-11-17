import { useEffect, useRef, useState } from "react";
import {
  SteamlessUnpack,
  SteamlessLaunch,
  SelectGameExecutable,
  ApplyGoldbergBypass,
  ApplySteamLoader,
  DetectSteamApiDll,
  GoldbergAvailable,
  SteamLoaderAvailable,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { Events } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  FolderOpen,
  FileArchive,
  Play,
  Trash2,
  ShieldOff,
  Save,
  Gamepad2,
  Package,
  Loader,
} from "lucide-react";

interface SteamlessResult {
  success: boolean;
  variant: string;
  message: string;
  output_path: string;
}

interface GoldbergResult {
  success: boolean;
  message: string;
}

interface SteamLoaderResult {
  success: boolean;
  message: string;
}

interface LogLine {
  time: string;
  message: string;
}

type BypassMode = "steamless" | "gbe" | "steam_loader";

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

function CheckOption({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <label className="flex items-center gap-2 text-sm text-foreground cursor-pointer select-none">
      <input
        type="checkbox"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
        className="w-4 h-4 accent-primary"
      />
      {label}
    </label>
  );
}

function ModeTab({
  mode,
  active,
  onClick,
  icon: Icon,
  label,
}: {
  mode: BypassMode;
  active: boolean;
  onClick: (mode: BypassMode) => void;
  icon: React.ElementType;
  label: string;
}) {
  return (
    <button
      type="button"
      onClick={() => onClick(mode)}
      className={`flex items-center gap-2 px-4 py-2 rounded-lg text-sm font-medium transition-all ${
        active
          ? "bg-primary text-primary-foreground"
          : "bg-black/5 dark:bg-white/5 text-muted-foreground hover:bg-black/10 dark:hover:bg-white/10"
      }`}
    >
      <Icon className="w-4 h-4" />
      {label}
    </button>
  );
}

// ── 主页面 ───────────────────────────────────────────────────────────────────

export default function SteamlessPage() {
  const { language: lang } = useConfig();

  const [mode, setMode] = useState<BypassMode>("steamless");

  // Steamless 状态
  const [exePath, setExePath] = useState("");
  const [outputPath, setOutputPath] = useState("");
  const [launchPath, setLaunchPath] = useState("");
  const [busy, setBusy] = useState(false);
  const [launching, setLaunching] = useState(false);
  const [keepBind, setKeepBind] = useState(false);
  const [zeroDosStub, setZeroDosStub] = useState(false);
  const [noRealign, setNoRealign] = useState(false);
  const [recalcChecksum, setRecalcChecksum] = useState(false);
  const [dumpPayload, setDumpPayload] = useState(false);
  const [dumpDrmp, setDumpDrmp] = useState(false);
  const [experimental, setExperimental] = useState(false);
  const [stripDsstext, setStripDsstext] = useState(false);

  // GBE 状态
  const [gbePath, setGbePath] = useState("");
  const [gbeBusy, setGbeBusy] = useState(false);
  const [goldbergAvailable, setGoldbergAvailable] = useState(false);
  const [appId, setAppId] = useState("");
  const [gbeMode, setGbeMode] = useState<"emu" | "lite">("emu");
  const [useExperimental, setUseExperimental] = useState(false);
  const [useLocalSave, setUseLocalSave] = useState(false);
  const [localSavePath, setLocalSavePath] = useState("steam_settings/saves");
  const [generateInterfaces, setGenerateInterfaces] = useState(false);
  const [detectedApis, setDetectedApis] = useState<string[]>([]);

  // Steam Loader 状态
  const [steamLoaderPath, setSteamLoaderPath] = useState("");
  const [steamLoaderBusy, setSteamLoaderBusy] = useState(false);
  const [steamLoaderAvailable, setSteamLoaderAvailable] = useState(false);
  const [targetDll, setTargetDll] = useState("winmm.dll");
  const [bypassMode, setBypassMode] = useState("all");

  const [logs, setLogs] = useState<LogLine[]>([]);
  const logRef = useRef<HTMLDivElement>(null);

  const log = (message: string) => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev, { time, message }]);
  };

  useEffect(() => {
    const unsubSteamless = Events.On("steamless:log", (event: { data: string }) => {
      log(String(event.data));
    });
    const unsubGbe = Events.On("gbe:log", (event: { data: string }) => {
      log(String(event.data));
    });
    const unsubSteamLoader = Events.On("steam_loader:log", (event: { data: string }) => {
      log(String(event.data));
    });
    return () => {
      unsubSteamless();
      unsubGbe();
      unsubSteamLoader();
    };
  }, []);

  useEffect(() => {
    const ref = logRef.current;
    if (ref) ref.scrollTop = ref.scrollHeight;
  }, [logs]);

  // 检查Goldberg是否可用
  useEffect(() => {
    GoldbergAvailable().then((available) => {
      setGoldbergAvailable(available);
    });
  }, []);

  // 检查Steam Loader是否可用
  useEffect(() => {
    SteamLoaderAvailable().then((available) => {
      setSteamLoaderAvailable(available);
    });
  }, []);

  // GBE: 检测steam_api dll
  useEffect(() => {
    if (gbePath) {
      DetectSteamApiDll(gbePath).then((apis) => {
        setDetectedApis(apis || []);
        if (apis && apis.length > 0) {
          log(t("gbe_detected_apis", lang) + ": " + apis.join(", "));
        }
      });
    }
  }, [gbePath, lang]);

  const browseExe = async () => {
    const path = await SelectGameExecutable();
    if (path) {
      setExePath(path);
      if (!launchPath) setLaunchPath(path);
    }
  };

  const browseLaunch = async () => {
    const path = await SelectGameExecutable();
    if (path) setLaunchPath(path);
  };

  const browseGbe = async () => {
    const path = await SelectGameExecutable();
    if (path) {
      setGbePath(path);
    }
  };

  const browseSteamLoader = async () => {
    const path = await SelectGameExecutable();
    if (path) {
      setSteamLoaderPath(path);
    }
  };

  const doSteamlessUnpack = async () => {
    if (!exePath) {
      log(`⚠ ${t("steamless_tip_select_exe", lang)}`);
      return;
    }
    setBusy(true);
    log(`🔄 ${t("steamless_unpacking", lang)} ${exePath}`);
    try {
      const res = (await SteamlessUnpack({
        file_path: exePath,
        output_path: outputPath,
        keep_bind: keepBind,
        zero_dos_stub: zeroDosStub,
        no_realign: noRealign,
        recalc_checksum: recalcChecksum,
        dump_payload: dumpPayload,
        dump_drmp: dumpDrmp,
        experimental: experimental,
        strip_dsstext: stripDsstext,
      })) as SteamlessResult;
      if (res.success) {
        log(`✅ ${t("steamless_success", lang)}${res.variant ? ` [${res.variant}]` : ""}`);
        log(res.message);
        if (res.output_path) setLaunchPath(res.output_path);
      } else {
        log(`❌ ${t("steamless_failed", lang)}: ${res.message}`);
      }
    } catch (err) {
      log(`❌ ${t("steamless_failed", lang)}: ${String(err)}`);
    } finally {
      setBusy(false);
    }
  };

  const doSteamlessLaunch = async () => {
    if (!launchPath) {
      log(`⚠ ${t("steamless_tip_unpack_first", lang)}`);
      return;
    }
    setLaunching(true);
    try {
      const res = (await SteamlessLaunch(launchPath)) as SteamlessResult;
      if (res.success) {
        log(`▶ ${res.message}`);
      } else {
        log(`❌ ${res.message}`);
      }
    } catch (err) {
      log(`❌ ${String(err)}`);
    } finally {
      setLaunching(false);
    }
  };

  const doGbeApply = async () => {
    if (!gbePath) {
      log(`⚠ ${t("gbe_tip_select_exe", lang)}`);
      return;
    }
    if (!goldbergAvailable) {
      log(`❌ ${t("gbe_not_available", lang)}`);
      return;
    }
    setGbeBusy(true);
    log(`🔄 ${t("gbe_applying", lang)}...`);
    try {
      const res = (await ApplyGoldbergBypass({
        game_path: gbePath,
        app_id: appId.trim(),
        mode: gbeMode,
        use_experimental: useExperimental,
        use_local_save: useLocalSave,
        local_save_path: localSavePath.trim(),
        generate_interfaces: generateInterfaces,
      })) as GoldbergResult;
      if (res.success) {
        log(`✅ ${t("gbe_success", lang)}`);
        log(res.message);
      } else {
        log(`❌ ${t("gbe_failed", lang)}: ${res.message}`);
      }
    } catch (err) {
      log(`❌ ${t("gbe_failed", lang)}: ${String(err)}`);
    } finally {
      setGbeBusy(false);
    }
  };

  const doSteamLoaderApply = async () => {
    if (!steamLoaderPath) {
      log(`⚠ ${t("steam_loader_tip_select_exe", lang)}`);
      return;
    }
    if (!steamLoaderAvailable) {
      log(`❌ ${t("steam_loader_not_available", lang)}`);
      return;
    }
    setSteamLoaderBusy(true);
    log(`🔄 ${t("steam_loader_applying", lang)}...`);
    try {
      const res = (await ApplySteamLoader({
        game_path: steamLoaderPath,
        target_dll: targetDll,
        bypass_mode: bypassMode,
        hook_time_n: [],
      })) as SteamLoaderResult;
      if (res.success) {
        log(`✅ ${t("steam_loader_success", lang)}`);
        log(res.message);
      } else {
        log(`❌ ${t("steam_loader_failed", lang)}: ${res.message}`);
      }
    } catch (err) {
      log(`❌ ${t("steam_loader_failed", lang)}: ${String(err)}`);
    } finally {
      setSteamLoaderBusy(false);
    }
  };

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      <div>
        <h1 className="text-xl font-semibold text-foreground">{t("steamless_page_title", lang)}</h1>
        <p className="text-xs text-muted-foreground mt-1.5 max-w-3xl">{t("steamless_desc", lang)}</p>
      </div>

      {/* 模式切换 */}
      <div className="flex items-center gap-2 p-1 rounded-xl bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 w-fit">
        <ModeTab
          mode="steamless"
          active={mode === "steamless"}
          onClick={setMode}
          icon={ShieldOff}
          label={t("mode_steamless", lang)}
        />
        <ModeTab
          mode="gbe"
          active={mode === "gbe"}
          onClick={setMode}
          icon={Gamepad2}
          label={t("mode_gbe", lang)}
        />
        <ModeTab
          mode="steam_loader"
          active={mode === "steam_loader"}
          onClick={setMode}
          icon={Loader}
          label={t("mode_steam_loader", lang)}
        />
      </div>

      {mode === "steamless" && (
        <>
          {/* Steamless 模式 */}
          <Card title={t("steamless_step1", lang)}>
            <GroupRow icon={<FolderOpen className="w-4 h-4" />} title={t("steamless_exe", lang)} desc={t("steamless_exe_hint", lang)}>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={exePath}
                  placeholder={t("steamless_exe_placeholder", lang)}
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
            <GroupRow icon={<Save className="w-4 h-4" />} title={t("steamless_output", lang)} desc={t("steamless_output_hint", lang)}>
              <input
                type="text"
                value={outputPath}
                onChange={(e) => setOutputPath(e.target.value)}
                placeholder={t("steamless_output_placeholder", lang)}
                className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
              />
            </GroupRow>
          </Card>

          <Card title={t("steamless_step2", lang)}>
            <p className="text-xs text-muted-foreground -mt-1">{t("steamless_opts_hint", lang)}</p>
            <div className="grid grid-cols-2 gap-x-6 gap-y-3">
              <CheckOption label={t("opt_keep_bind", lang)} checked={keepBind} onChange={setKeepBind} />
              <CheckOption label={t("opt_zero_dosstub", lang)} checked={zeroDosStub} onChange={setZeroDosStub} />
              <CheckOption label={t("opt_no_realign", lang)} checked={noRealign} onChange={setNoRealign} />
              <CheckOption label={t("opt_recalc_checksum", lang)} checked={recalcChecksum} onChange={setRecalcChecksum} />
              <CheckOption label={t("opt_dump_payload", lang)} checked={dumpPayload} onChange={setDumpPayload} />
              <CheckOption label={t("opt_dump_drmp", lang)} checked={dumpDrmp} onChange={setDumpDrmp} />
              <CheckOption label={t("opt_experimental", lang)} checked={experimental} onChange={setExperimental} />
              <CheckOption label={t("opt_strip_dsstext", lang)} checked={stripDsstext} onChange={setStripDsstext} />
            </div>
          </Card>

          <button
            type="button"
            onClick={doSteamlessUnpack}
            disabled={!exePath || busy}
            className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
          >
            <ShieldOff className="w-5 h-5" />
            {busy ? t("steamless_unpacking", lang) : t("steamless_unpack_btn", lang)}
          </button>

          <Card title={t("steamless_step3", lang)}>
            <GroupRow icon={<FileArchive className="w-4 h-4" />} title={t("steamless_launch_file", lang)} desc={t("steamless_launch_hint", lang)}>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  value={launchPath}
                  onChange={(e) => setLaunchPath(e.target.value)}
                  placeholder={t("steamless_exe_placeholder", lang)}
                  className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                />
                <button
                  type="button"
                  onClick={browseLaunch}
                  className="h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
                >
                  {t("browse", lang)}
                </button>
              </div>
            </GroupRow>
            <button
              type="button"
              onClick={doSteamlessLaunch}
              disabled={!launchPath || launching}
              className="flex items-center justify-center gap-2 h-10 rounded-xl text-sm font-medium bg-emerald-600 hover:bg-emerald-600/90 text-white transition-all shadow-sm disabled:opacity-50"
            >
              <Play className="w-4 h-4" />
              {launching ? t("steamless_launching", lang) : t("steamless_launch_btn", lang)}
            </button>
          </Card>
        </>
      )}

      {mode === "gbe" && (
        <>
          {/* GBE 模式 */}
          <Card title={t("gbe_step1", lang)}>
            <GroupRow icon={<FolderOpen className="w-4 h-4" />} title={t("gbe_game_path", lang)} desc={t("gbe_game_path_hint", lang)}>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={gbePath}
                  placeholder={t("gbe_game_path_placeholder", lang)}
                  className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                />
                <button
                  type="button"
                  onClick={browseGbe}
                  className="h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
                >
                  {t("browse", lang)}
                </button>
              </div>
            </GroupRow>
            {detectedApis.length > 0 && (
              <div className="flex flex-wrap gap-1 mt-2">
                <span className="text-xs text-muted-foreground">{t("gbe_detected", lang)}:</span>
                {detectedApis.map((api) => (
                  <span key={api} className="text-xs px-2 py-0.5 rounded bg-primary/10 text-primary">
                    {api}
                  </span>
                ))}
              </div>
            )}
          </Card>

          <Card title={t("gbe_step2", lang)}>
            <GroupRow icon={<Gamepad2 className="w-4 h-4" />} title={t("gbe_mode", lang)} desc={t("gbe_mode_hint", lang)}>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setGbeMode("emu")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    gbeMode === "emu"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  {t("gbe_mode_emu", lang)}
                </button>
                <button
                  type="button"
                  onClick={() => setGbeMode("lite")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    gbeMode === "lite"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  {t("gbe_mode_lite", lang)}
                </button>
              </div>
            </GroupRow>

            {gbeMode === "emu" && (
              <>
                <GroupRow icon={<Package className="w-4 h-4" />} title={t("gbe_appid", lang)} desc={t("gbe_appid_hint", lang)}>
                  <input
                    type="text"
                    value={appId}
                    onChange={(e) => setAppId(e.target.value)}
                    placeholder={t("gbe_appid_placeholder", lang)}
                    className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                  />
                </GroupRow>

                <div className="h-px bg-black/5 dark:bg-white/10 my-2" />

                <div className="grid grid-cols-2 gap-x-6 gap-y-3">
                  <CheckOption label={t("gbe_use_experimental", lang)} checked={useExperimental} onChange={setUseExperimental} />
                  <CheckOption label={t("gbe_generate_interfaces", lang)} checked={generateInterfaces} onChange={setGenerateInterfaces} />
                  <CheckOption label={t("gbe_use_local_save", lang)} checked={useLocalSave} onChange={setUseLocalSave} />
                </div>

                {useLocalSave && (
                  <GroupRow icon={<Save className="w-4 h-4" />} title={t("gbe_local_save_path", lang)} desc={t("gbe_local_save_path_hint", lang)}>
                    <input
                      type="text"
                      value={localSavePath}
                      onChange={(e) => setLocalSavePath(e.target.value)}
                      placeholder="steam_settings/saves"
                      className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                    />
                  </GroupRow>
                )}
              </>
            )}

            {gbeMode === "lite" && (
              <div className="grid grid-cols-2 gap-x-6 gap-y-3">
                <CheckOption label={t("gbe_use_experimental", lang)} checked={useExperimental} onChange={setUseExperimental} />
              </div>
            )}
          </Card>

          <button
            type="button"
            onClick={doGbeApply}
            disabled={!gbePath || gbeBusy}
            className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
          >
            <Gamepad2 className="w-5 h-5" />
            {gbeBusy ? t("gbe_applying", lang) : t("gbe_apply_btn", lang)}
          </button>
          {!goldbergAvailable && (
            <div className="text-xs text-amber-600 dark:text-amber-400 -mt-2">
              ⚠ {t("gbe_not_available", lang)} - 请将 Goldberg DLL 放入 resources/goldberg/ 目录
            </div>
          )}

          <Card title={t("gbe_info", lang)}>
            <div className="text-xs text-muted-foreground space-y-2">
              <p>{t("gbe_info_desc1", lang)}</p>
              <p>{t("gbe_info_desc2", lang)}</p>
              <p>{t("gbe_info_desc3", lang)}</p>
            </div>
          </Card>
        </>
      )}

      {mode === "steam_loader" && (
        <>
          {/* Steam Loader 模式 */}
          <Card title={t("steam_loader_step1", lang)}>
            <GroupRow icon={<FolderOpen className="w-4 h-4" />} title={t("steam_loader_game_path", lang)} desc={t("steam_loader_game_path_hint", lang)}>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={steamLoaderPath}
                  placeholder={t("steam_loader_game_path_placeholder", lang)}
                  className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
                />
                <button
                  type="button"
                  onClick={browseSteamLoader}
                  className="h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
                >
                  {t("browse", lang)}
                </button>
              </div>
            </GroupRow>
          </Card>

          <Card title={t("steam_loader_step2", lang)}>
            <GroupRow icon={<Loader className="w-4 h-4" />} title={t("steam_loader_target_dll", lang)} desc={t("steam_loader_target_dll_hint", lang)}>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setTargetDll("winmm.dll")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    targetDll === "winmm.dll"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  winmm.dll
                </button>
                <button
                  type="button"
                  onClick={() => setTargetDll("version.dll")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    targetDll === "version.dll"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  version.dll
                </button>
                <button
                  type="button"
                  onClick={() => setTargetDll("winhttp.dll")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    targetDll === "winhttp.dll"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  winhttp.dll
                </button>
              </div>
            </GroupRow>

            <GroupRow icon={<Package className="w-4 h-4" />} title={t("steam_loader_bypass_mode", lang)} desc={t("steam_loader_bypass_mode_hint", lang)}>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setBypassMode("all")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    bypassMode === "all"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  {t("steam_loader_bypass_all", lang)}
                </button>
                <button
                  type="button"
                  onClick={() => setBypassMode("loader_only")}
                  className={`h-9 px-4 rounded-lg text-sm font-medium transition-colors ${
                    bypassMode === "loader_only"
                      ? "bg-primary text-primary-foreground"
                      : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                  }`}
                >
                  {t("steam_loader_bypass_loader_only", lang)}
                </button>
              </div>
            </GroupRow>
          </Card>

          <button
            type="button"
            onClick={doSteamLoaderApply}
            disabled={!steamLoaderPath || steamLoaderBusy}
            className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
          >
            <Loader className="w-5 h-5" />
            {steamLoaderBusy ? t("steam_loader_applying", lang) : t("steam_loader_apply_btn", lang)}
          </button>
          {!steamLoaderAvailable && (
            <div className="text-xs text-amber-600 dark:text-amber-400 -mt-2">
              ⚠ {t("steam_loader_not_available", lang)} - 请将 SteamAPICheckBypass DLL 放入 resources/steam_loader/ 目录
            </div>
          )}

          <Card title={t("steam_loader_info", lang)}>
            <div className="text-xs text-muted-foreground space-y-2">
              <p>{t("steam_loader_info_desc1", lang)}</p>
              <p>{t("steam_loader_info_desc2", lang)}</p>
              <p>{t("steam_loader_info_desc3", lang)}</p>
            </div>
          </Card>
        </>
      )}

      <LogCard logs={logs} onClear={() => setLogs([])} innerRef={logRef} />
    </div>
  );
}