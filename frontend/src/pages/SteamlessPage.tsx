import { useEffect, useRef, useState } from "react";
import {
  SteamlessUnpack,
  SteamlessLaunch,
  SelectGameExecutable,
} from "../../bindings/FluentInstallWails/app";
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
} from "lucide-react";

interface SteamlessResult {
  success: boolean;
  variant: string;
  message: string;
  output_path: string;
}

interface LogLine {
  time: string;
  message: string;
}

// ── 通用组件 ────────────────────────────────────────────────────────────────

function Card({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="rounded-xl border border-black/5 dark:border-white/10 bg-white dark:bg-[#1e1e1e] p-5 shadow-sm">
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
    <div className="flex-1 min-h-0 rounded-xl border border-black/5 dark:border-white/10 bg-white dark:bg-[#1e1e1e] p-5 shadow-sm flex flex-col">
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

// ── 主页面 ───────────────────────────────────────────────────────────────────

export default function SteamlessPage() {
  const { language: lang } = useConfig();

  const [exePath, setExePath] = useState("");
  const [outputPath, setOutputPath] = useState("");
  const [launchPath, setLaunchPath] = useState("");

  const [busy, setBusy] = useState(false);
  const [launching, setLaunching] = useState(false);

  // 脱壳选项
  const [keepBind, setKeepBind] = useState(false);
  const [zeroDosStub, setZeroDosStub] = useState(false);
  const [noRealign, setNoRealign] = useState(false);
  const [recalcChecksum, setRecalcChecksum] = useState(false);
  const [dumpPayload, setDumpPayload] = useState(false);
  const [dumpDrmp, setDumpDrmp] = useState(false);
  const [experimental, setExperimental] = useState(false);
  const [stripDsstext, setStripDsstext] = useState(false);

  const [logs, setLogs] = useState<LogLine[]>([]);
  const logRef = useRef<HTMLDivElement>(null);

  const log = (message: string) => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev, { time, message }]);
  };

  useEffect(() => {
    const unsub = Events.On("steamless:log", (event: { data: string }) => {
      log(String(event.data));
    });
    return () => unsub();
  }, []);

  useEffect(() => {
    const ref = logRef.current;
    if (ref) ref.scrollTop = ref.scrollHeight;
  }, [logs]);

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

  const doUnpack = async () => {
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

  const doLaunch = async () => {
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

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      <div>
        <h1 className="text-xl font-semibold text-foreground">{t("steamless_page_title", lang)}</h1>
        <p className="text-xs text-muted-foreground mt-1.5 max-w-3xl">{t("steamless_desc", lang)}</p>
      </div>

      {/* 步骤 1：选择文件 */}
      <Card title={t("steamless_step1", lang)}>
        <GroupRow icon={<FolderOpen className="w-4 h-4" />} title={t("steamless_exe", lang)} desc={t("steamless_exe_hint", lang)}>
          <div className="flex items-center gap-2">
            <input
              type="text"
              readOnly
              value={exePath}
              placeholder={t("steamless_exe_placeholder", lang)}
              className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-black/5 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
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
            className="w-full h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-black/5 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
          />
        </GroupRow>
      </Card>

      {/* 步骤 2：脱壳选项 */}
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
        onClick={doUnpack}
        disabled={!exePath || busy}
        className="flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium bg-primary hover:bg-primary/90 text-primary-foreground transition-all shadow-sm disabled:opacity-50"
      >
        <ShieldOff className="w-5 h-5" />
        {busy ? t("steamless_unpacking", lang) : t("steamless_unpack_btn", lang)}
      </button>

      {/* 步骤 3：免 Steam 启动 */}
      <Card title={t("steamless_step3", lang)}>
        <GroupRow icon={<FileArchive className="w-4 h-4" />} title={t("steamless_launch_file", lang)} desc={t("steamless_launch_hint", lang)}>
          <div className="flex items-center gap-2">
            <input
              type="text"
              value={launchPath}
              onChange={(e) => setLaunchPath(e.target.value)}
              placeholder={t("steamless_exe_placeholder", lang)}
              className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-black/5 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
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
          onClick={doLaunch}
          disabled={!launchPath || launching}
          className="flex items-center justify-center gap-2 h-10 rounded-xl text-sm font-medium bg-emerald-600 hover:bg-emerald-600/90 text-white transition-all shadow-sm disabled:opacity-50"
        >
          <Play className="w-4 h-4" />
          {launching ? t("steamless_launching", lang) : t("steamless_launch_btn", lang)}
        </button>
      </Card>

      <LogCard logs={logs} onClear={() => setLogs([])} innerRef={logRef} />
    </div>
  );
}
