import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import GameCover from "@/components/GameCover";
import FluentSwitch from "@/components/FluentSwitch";
import {
  ListAchievementGames,
  LoadGameAchievements,
  SaveGameAchievements,
  FetchGameNameAuto,
} from "../../bindings/FluentInstallWails/internal/app/app";
import type {
  Achievement,
  AchievementGame,
} from "../../bindings/FluentInstallWails/internal/app/models";
import {
  Trophy20Regular,
  Trophy20Filled,
  ArrowSync20Regular,
  Search20Regular,
  Dismiss20Regular,
  LockClosed20Regular,
  LockOpen20Regular,
  EyeOff20Regular,
  ArrowSwap20Regular,
  CheckmarkCircle20Regular,
} from "@fluentui/react-icons";

const EMPTY_COVERS: Record<string, string> = {};

function isPlaceholderName(name: string) {
  return /^AppID\s/i.test(name) || name.trim() === "";
}

function formatTime(unix: number) {
  if (!unix) return "";
  try {
    return new Date(unix * 1000).toLocaleString();
  } catch {
    return "";
  }
}

export default function AchievementPage() {
  const { language: lang } = useConfig();
  const [games, setGames] = useState<AchievementGame[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [manualAppid, setManualAppid] = useState("");
  const [selected, setSelected] = useState<AchievementGame | null>(null);
  const mountedRef = useRef(true);

  const resolveNames = useCallback(async (list: AchievementGame[]) => {
    const pending = list.filter((g) => isPlaceholderName(g.name));
    if (pending.length === 0) return;
    let index = 0;
    const worker = async () => {
      while (index < pending.length) {
        const game = pending[index++];
        try {
          const name = await FetchGameNameAuto(game.appid);
          if (mountedRef.current && name) {
            setGames((prev) =>
              prev.map((x) => (x.appid === game.appid ? { ...x, name } : x))
            );
          }
        } catch {
          // 名称解析失败时保留 AppID 占位名
        }
      }
    };
    await Promise.all([worker(), worker(), worker()]);
  }, []);

  const refresh = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const list = (await ListAchievementGames()) || [];
      if (!mountedRef.current) return;
      setGames(list);
      setLoading(false);
      void resolveNames(list);
    } catch (err) {
      if (mountedRef.current) {
        setError(t("load_failed", lang) + ": " + String(err));
        setLoading(false);
      }
    }
  }, [lang, resolveNames]);

  useEffect(() => {
    mountedRef.current = true;
    void refresh();
    return () => {
      mountedRef.current = false;
    };
  }, [refresh]);

  const filtered = useMemo(() => {
    const kw = query.trim().toLowerCase();
    if (!kw) return games;
    return games.filter(
      (g) => g.name.toLowerCase().includes(kw) || g.appid.includes(kw)
    );
  }, [games, query]);

  const openManual = useCallback(async () => {
    const appid = manualAppid.trim();
    if (!/^\d+$/.test(appid) || Number(appid) <= 0) {
      setError(t("achievement_appid_invalid", lang));
      return;
    }
    setError("");
    const existing = games.find((g) => g.appid === appid);
    if (existing) {
      setSelected(existing);
      return;
    }
    const placeholder: AchievementGame = {
      appid,
      name: `AppID ${appid}`,
      has_schema: false,
      is_installed: false,
    };
    setSelected(placeholder);
    try {
      const name = await FetchGameNameAuto(appid);
      if (name) {
        setGames((prev) =>
          prev.some((g) => g.appid === appid)
            ? prev
            : [...prev, { ...placeholder, name }]
        );
        setSelected((cur) =>
          cur && cur.appid === appid ? { ...cur, name } : cur
        );
      }
    } catch {
      // 忽略名称获取失败
    }
  }, [games, lang, manualAppid]);

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold flex items-center gap-2">
            <Trophy20Regular className="size-5 text-primary" />
            {t("achievements", lang)}
          </h1>
          <p className="text-xs text-muted-foreground mt-1">
            {t("achievement_subtitle", lang)}
          </p>
        </div>
        <button
          onClick={refresh}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <ArrowSync20Regular className={cn("size-4", loading && "animate-spin")} />
          {t("refresh", lang)}
        </button>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <div className="relative flex-1 min-w-[220px]">
          <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("achievement_search", lang)}
            className="w-full h-9 pl-9 pr-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none focus:border-primary/60 transition-colors"
          />
        </div>
        <div className="flex items-center gap-2">
          <input
            value={manualAppid}
            onChange={(e) => setManualAppid(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void openManual();
            }}
            placeholder={t("achievement_appid_placeholder", lang)}
            className="w-52 h-9 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none focus:border-primary/60 transition-colors"
          />
          <button
            onClick={() => void openManual()}
            className="h-9 px-3 rounded-md text-sm font-medium bg-primary text-[var(--primary-foreground,white)] hover:opacity-90 transition-opacity"
          >
            {t("achievement_open", lang)}
          </button>
        </div>
      </div>

      {error && (
        <div className="px-4 py-2 rounded-lg text-sm bg-red-500/10 border border-red-500/30 text-red-600 dark:text-red-400 whitespace-pre-line">
          {error}
        </div>
      )}

      {loading ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          <ArrowSync20Regular className="size-5 animate-spin mr-2" />
          {t("loading", lang)}
        </div>
      ) : filtered.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground text-sm">
          {t("achievement_no_games", lang)}
        </div>
      ) : (
        <div className="flex-1 min-h-0 overflow-y-auto custom-scrollbar pr-1">
          <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-4">
            {filtered.map((game) => (
              <button
                key={game.appid}
                type="button"
                onClick={() => setSelected(game)}
                className="text-left flex flex-col items-center p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
              >
                <GameCover
                  appid={game.appid}
                  className="w-full aspect-[460/215]"
                  coverMap={EMPTY_COVERS}
                />
                <div className="mt-3 text-center w-full">
                  <p className="text-sm font-medium line-clamp-2 min-h-[2.5rem]">
                    {game.name}
                  </p>
                  <div className="flex items-center justify-center gap-1.5 mt-1">
                    <span className="text-[11px] text-muted-foreground">
                      {t("appid", lang)}: {game.appid}
                    </span>
                    {game.has_schema && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded bg-primary/10 text-primary">
                        {t("achievement_has_data", lang)}
                      </span>
                    )}
                    {game.is_installed && !game.has_schema && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded bg-black/5 dark:bg-white/10 text-muted-foreground">
                        {t("achievement_installed", lang)}
                      </span>
                    )}
                  </div>
                </div>
              </button>
            ))}
          </div>
        </div>
      )}

      {selected && (
        <AchievementEditor
          game={selected}
          onClose={() => setSelected(null)}
        />
      )}
    </div>
  );
}

interface AchievementEditorProps {
  game: AchievementGame;
  onClose: () => void;
}

function AchievementEditor({ game, onClose }: AchievementEditorProps) {
  const { language: lang } = useConfig();
  const [items, setItems] = useState<Achievement[]>([]);
  const [originals, setOriginals] = useState<Record<string, boolean>>({});
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [info, setInfo] = useState("");
  const mountedRef = useRef(true);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    setNotice("");
    setInfo("");
    try {
      const res = await LoadGameAchievements(game.appid);
      if (!mountedRef.current) return;
      if (res.error) {
        setError(res.error);
        setItems([]);
        setOriginals({});
        setInfo(res.message || "");
        return;
      }
      const list = res.achievements || [];
      setItems(list);
      const map: Record<string, boolean> = {};
      for (const item of list) map[item.id] = item.achieved;
      setOriginals(map);
      if (list.length === 0) setInfo(res.message || t("achievement_empty", lang));
    } catch (err) {
      if (mountedRef.current) setError(String(err));
    } finally {
      if (mountedRef.current) setLoading(false);
    }
  }, [game.appid, lang]);

  useEffect(() => {
    mountedRef.current = true;
    void load();
    return () => {
      mountedRef.current = false;
    };
  }, [load]);

  const unlocked = useMemo(
    () => items.filter((a) => a.achieved).length,
    [items]
  );
  const total = items.length;
  const percent = total > 0 ? Math.round((unlocked / total) * 100) : 0;

  const changes = useMemo(
    () =>
      items
        .filter((a) => a.achieved !== originals[a.id])
        .map((a) => ({ id: a.id, achieved: a.achieved })),
    [items, originals]
  );
  const dirty = changes.length > 0;

  const toggle = useCallback((id: string, achieved: boolean) => {
    setItems((prev) =>
      prev.map((a) => (a.id === id ? { ...a, achieved } : a))
    );
    setNotice("");
  }, []);

  const applyAll = useCallback((mode: "unlock" | "lock" | "invert") => {
    setItems((prev) =>
      prev.map((a) => {
        if (mode === "unlock") return a.achieved ? a : { ...a, achieved: true };
        if (mode === "lock") return a.achieved ? { ...a, achieved: false } : a;
        return { ...a, achieved: !a.achieved };
      })
    );
    setNotice("");
  }, []);

  const save = useCallback(async () => {
    if (saving || loading || !dirty) return;
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const res = await SaveGameAchievements({
        appid: game.appid,
        achievements: changes,
      });
      if (!mountedRef.current) return;
      if (!res.success) {
        setError(res.message || t("achievement_save_failed", lang));
        return;
      }
      const now = Math.floor(Date.now() / 1000);
      const changedIds = new Set(changes.map((c) => c.id));
      setItems((prev) =>
        prev.map((a) =>
          changedIds.has(a.id) && a.achieved && !a.unlock_time
            ? { ...a, unlock_time: now }
            : a
        )
      );
      setOriginals((prev) => {
        const next = { ...prev };
        for (const c of changes) next[c.id] = c.achieved;
        return next;
      });
      setNotice(t("achievement_saved", lang));
    } catch (err) {
      if (mountedRef.current) setError(String(err));
    } finally {
      if (mountedRef.current) setSaving(false);
    }
  }, [changes, dirty, game.appid, lang, loading, saving]);

  const requestClose = useCallback(() => {
    if (saving) return;
    if (dirty && !window.confirm(t("achievement_discard_confirm", lang))) return;
    onClose();
  }, [dirty, lang, onClose, saving]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        requestClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [requestClose]);

  return createPortal(
    <div
      className="fixed inset-0 z-[9999] flex items-center justify-center bg-black/30 backdrop-blur-sm p-6"
      onClick={requestClose}
    >
      <div
        className={cn(
          "relative w-full max-w-4xl max-h-[88vh] rounded-2xl overflow-hidden flex flex-col",
          "bg-white/85 dark:bg-black/85 backdrop-blur-xl",
          "border border-white/30 dark:border-white/10 shadow-2xl"
        )}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-4 p-5 border-b border-black/5 dark:border-white/10">
          <div className="min-w-0">
            <h2 className="text-lg font-semibold truncate flex items-center gap-2">
              <Trophy20Filled className="size-5 text-primary shrink-0" />
              {game.name}
            </h2>
            <div className="text-xs text-muted-foreground mt-1">
              {t("appid", lang)}: {game.appid}
            </div>
            {!loading && total > 0 && (
              <div className="mt-3 flex items-center gap-3">
                <div className="w-48 h-1.5 rounded-full bg-black/10 dark:bg-white/10 overflow-hidden">
                  <div
                    className="h-full bg-primary transition-all"
                    style={{ width: `${percent}%` }}
                  />
                </div>
                <span className="text-xs text-muted-foreground">
                  {t("achievement_unlocked_count", lang)
                    .replace("{done}", String(unlocked))
                    .replace("{total}", String(total))}
                </span>
              </div>
            )}
          </div>
          <button
            type="button"
            onClick={requestClose}
            className="p-1.5 rounded-full hover:bg-black/5 dark:hover:bg-white/10 shrink-0"
          >
            <Dismiss20Regular className="size-5" />
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2 px-5 py-3 border-b border-black/5 dark:border-white/10">
          <button
            type="button"
            onClick={() => applyAll("unlock")}
            disabled={loading || saving || total === 0}
            className="flex items-center gap-1.5 h-8 px-3 rounded-md text-xs font-medium bg-white/50 dark:bg-white/5 border border-black/5 dark:border-white/10 hover:bg-white/70 dark:hover:bg-white/10 transition-colors disabled:opacity-40"
          >
            <LockOpen20Regular className="size-4" />
            {t("achievement_unlock_all", lang)}
          </button>
          <button
            type="button"
            onClick={() => applyAll("lock")}
            disabled={loading || saving || total === 0}
            className="flex items-center gap-1.5 h-8 px-3 rounded-md text-xs font-medium bg-white/50 dark:bg-white/5 border border-black/5 dark:border-white/10 hover:bg-white/70 dark:hover:bg-white/10 transition-colors disabled:opacity-40"
          >
            <LockClosed20Regular className="size-4" />
            {t("achievement_lock_all", lang)}
          </button>
          <button
            type="button"
            onClick={() => applyAll("invert")}
            disabled={loading || saving || total === 0}
            className="flex items-center gap-1.5 h-8 px-3 rounded-md text-xs font-medium bg-white/50 dark:bg-white/5 border border-black/5 dark:border-white/10 hover:bg-white/70 dark:hover:bg-white/10 transition-colors disabled:opacity-40"
          >
            <ArrowSwap20Regular className="size-4" />
            {t("achievement_invert", lang)}
          </button>

          <div className="flex-1" />

          <button
            type="button"
            onClick={() => void load()}
            disabled={loading || saving}
            className="flex items-center gap-1.5 h-8 px-3 rounded-md text-xs font-medium bg-white/50 dark:bg-white/5 border border-black/5 dark:border-white/10 hover:bg-white/70 dark:hover:bg-white/10 transition-colors disabled:opacity-40"
          >
            <ArrowSync20Regular className={cn("size-4", loading && "animate-spin")} />
            {t("achievement_reload", lang)}
          </button>
          <button
            type="button"
            onClick={() => void save()}
            disabled={loading || saving || !dirty}
            className="flex items-center gap-1.5 h-8 px-4 rounded-md text-xs font-semibold bg-primary text-[var(--primary-foreground,white)] hover:opacity-90 transition-opacity disabled:opacity-40"
          >
            <CheckmarkCircle20Regular className="size-4" />
            {saving ? t("achievement_saving", lang) : t("achievement_save", lang)}
          </button>
        </div>

        {(error || notice || info) && (
          <div className="px-5 pt-3">
            {error && (
              <div className="px-3 py-2 rounded-lg text-xs bg-red-500/10 border border-red-500/30 text-red-600 dark:text-red-400 whitespace-pre-line">
                {error}
              </div>
            )}
            {notice && (
              <div className="px-3 py-2 rounded-lg text-xs bg-green-500/10 border border-green-500/30 text-green-600 dark:text-green-400">
                {notice}
              </div>
            )}
            {!error && !notice && info && (
              <div className="px-3 py-2 rounded-lg text-xs bg-black/5 dark:bg-white/5 text-muted-foreground">
                {info}
              </div>
            )}
          </div>
        )}

        <div className="flex-1 min-h-0 overflow-y-auto custom-scrollbar p-5 flex flex-col gap-2">
          {loading ? (
            <div className="flex-1 flex items-center justify-center text-muted-foreground text-sm">
              <ArrowSync20Regular className="size-5 animate-spin mr-2" />
              {t("achievement_loading", lang)}
            </div>
          ) : items.length === 0 ? (
            <div className="flex-1 flex items-center justify-center text-muted-foreground text-sm">
              {t("achievement_empty", lang)}
            </div>
          ) : (
            items.map((item) => {
              const revealHidden = item.hidden && !item.achieved;
              const name = revealHidden ? t("achievement_hidden", lang) : item.name;
              const desc = revealHidden
                ? t("achievement_hidden_desc", lang)
                : item.description;
              const unlockedAt =
                item.achieved && item.unlock_time > 0
                  ? t("achievement_unlocked_at", lang).replace(
                      "{time}",
                      formatTime(item.unlock_time)
                    )
                  : t("achievement_locked", lang);
              return (
                <div
                  key={item.id}
                  className={cn(
                    "flex items-center gap-3 p-3 rounded-lg border transition-colors",
                    item.achieved
                      ? "bg-primary/[0.06] border-primary/20"
                      : "bg-white/40 dark:bg-black/40 border-black/5 dark:border-white/5"
                  )}
                >
                  <div className="size-12 shrink-0 rounded-md overflow-hidden bg-black/5 dark:bg-white/10 flex items-center justify-center">
                    {item.icon ? (
                      <img
                        src={item.icon}
                        alt=""
                        className={cn(
                          "size-12 object-cover",
                          !item.achieved && "grayscale opacity-60"
                        )}
                      />
                    ) : (
                      <Trophy20Regular className="size-6 text-muted-foreground" />
                    )}
                  </div>
                  <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2">
                      <span
                        className={cn(
                          "text-sm font-medium truncate",
                          !item.achieved && "text-muted-foreground"
                        )}
                      >
                        {name}
                      </span>
                      {revealHidden && (
                        <EyeOff20Regular
                          className="size-3.5 text-muted-foreground shrink-0"
                          title={t("achievement_hidden", lang)}
                        />
                      )}
                      {item.achieved && (
                        <CheckmarkCircle20Regular className="size-4 text-green-500 shrink-0" />
                      )}
                    </div>
                    {desc && (
                      <p className="text-xs text-muted-foreground line-clamp-2 mt-0.5">
                        {desc}
                      </p>
                    )}
                    <p className="text-[11px] text-muted-foreground/70 mt-1">
                      {unlockedAt}
                    </p>
                  </div>
                  <FluentSwitch
                    checked={item.achieved}
                    onChange={(checked) => toggle(item.id, checked)}
                    disabled={saving}
                  />
                </div>
              );
            })
          )}
        </div>
      </div>
    </div>,
    document.body
  );
}
