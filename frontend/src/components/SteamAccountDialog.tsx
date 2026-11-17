import { useState, useEffect, useCallback, useRef } from "react";
import { createPortal } from "react-dom";
import { motion, AnimatePresence } from "framer-motion";
import { cn } from "@/lib/utils";
import {
  Dismiss20Regular,
  ArrowClockwise20Regular,
  CheckmarkCircle20Filled,
  Person20Regular,
  Edit20Regular,
} from "@fluentui/react-icons";
import {
  GetSteamAccounts,
  RestartSteamOptionally,
  GetSteamAvatarBase64,
  GetAccountNotes,
  SetAccountNote,
  GetAccountUnlockModes,
  SetAccountUnlockMode,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { SteamAccount, SteamAccountResult } from "../../bindings/FluentInstallWails/internal/app/models";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import FluentCheckbox from "./FluentCheckbox";

interface SteamAccountDialogProps {
  isOpen: boolean;
  onClose: () => void;
}

const NO_SWITCH_VALUE = "__no_switch__";

export default function SteamAccountDialog({ isOpen, onClose }: SteamAccountDialogProps) {
  const { language: lang } = useConfig();
  const [accounts, setAccounts] = useState<SteamAccount[]>([]);
  const [active, setActive] = useState("");
  const [selected, setSelected] = useState<string>(NO_SWITCH_VALUE);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [avatars, setAvatars] = useState<Record<string, string>>({});
  const [notes, setNotes] = useState<Record<string, string>>({});
  const [unlockModes, setUnlockModes] = useState<Record<string, boolean>>({});
  const [editingNote, setEditingNote] = useState<string | null>(null);
  const [noteDraft, setNoteDraft] = useState("");
  const [toast, setToast] = useState<{ message: string; type: "success" | "error" } | null>(null);
  const noteInputRef = useRef<HTMLInputElement>(null);

  const showToast = (message: string, type: "success" | "error" = "success") => {
    setToast({ message, type });
    setTimeout(() => setToast(null), 3000);
  };

  const fetchAvatar = useCallback(async (steamid: string) => {
    if (!steamid || avatars[steamid]) return;
    try {
      const data = await GetSteamAvatarBase64(steamid);
      if (data) {
        setAvatars((prev) => ({ ...prev, [steamid]: data }));
      }
    } catch {
      // ignore avatar fetch errors
    }
  }, [avatars]);

  const load = async () => {
    setLoading(true);
    try {
      const [res, noteMap, modeMap] = await Promise.all([
        GetSteamAccounts() as Promise<SteamAccountResult>,
        GetAccountNotes() as Promise<Record<string, string>>,
        GetAccountUnlockModes() as Promise<Record<string, boolean>>,
      ]);
      if (res.success) {
        const list = res.accounts || [];
        setAccounts(list);
        setActive(res.active || "");
        setSelected(NO_SWITCH_VALUE);
        setNotes(noteMap || {});
        setUnlockModes(modeMap || {});
        list.forEach((acc) => fetchAvatar(acc.steamid));
      } else {
        showToast(res.message || t("read_account_failed", lang), "error");
      }
    } catch (err) {
      showToast(t("read_account_failed", lang) + ": " + String(err), "error");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (isOpen) {
      load();
    }
  }, [isOpen]);

  useEffect(() => {
    if (!toast) return;
    const timer = setTimeout(() => setToast(null), 3000);
    return () => clearTimeout(timer);
  }, [toast]);

  useEffect(() => {
    if (editingNote && noteInputRef.current) {
      noteInputRef.current.focus();
    }
  }, [editingNote]);

  const selectedUnlockMode = selected === NO_SWITCH_VALUE ? true : (unlockModes[selected] ?? true);

  const handleUnlockModeChange = async (checked: boolean) => {
    if (selected === NO_SWITCH_VALUE) return;
    const next = { ...unlockModes, [selected]: checked };
    setUnlockModes(next);
    try {
      await SetAccountUnlockMode(selected, checked);
    } catch (err) {
      showToast(String(err), "error");
      setUnlockModes(unlockModes);
    }
  };

  const handleRestart = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const accountName = selected === NO_SWITCH_VALUE ? "" : selected;
      const unlockMode = selected === NO_SWITCH_VALUE ? true : (unlockModes[selected] ?? true);
      const res = (await RestartSteamOptionally(accountName, unlockMode)) as SteamAccountResult;
      if (res.success) {
        onClose();
      }
      showToast(res.message, res.success ? "success" : "error");
    } catch (err) {
      showToast(t("restart_steam", lang) + " " + t("call_failed", lang) + ": " + String(err), "error");
    } finally {
      setBusy(false);
    }
  };

  const startEditNote = (accountName: string, current: string) => {
    setEditingNote(accountName);
    setNoteDraft(current);
  };

  const commitNote = async (accountName: string) => {
    const value = noteDraft.trim();
    setEditingNote(null);
    setNoteDraft("");
    const prev = notes[accountName] || "";
    if (value === prev) return;
    setNotes((prevMap) => ({ ...prevMap, [accountName]: value }));
    try {
      await SetAccountNote(accountName, value);
    } catch (err) {
      showToast(String(err), "error");
      setNotes((prevMap) => ({ ...prevMap, [accountName]: prev }));
    }
  };

  const cancelEditNote = () => {
    setEditingNote(null);
    setNoteDraft("");
  };

  const renderAccountCard = (account: SteamAccount) => {
    const isSelected = selected === account.account_name;
    const isActiveAccount = active && account.account_name === active;
    const avatar = avatars[account.steamid];
    const note = notes[account.account_name] || "";
    const isEditing = editingNote === account.account_name;

    return (
      <div
        key={account.steamid}
        className={cn(
          "group w-full flex items-center gap-3 p-3 rounded-lg border text-left transition-all",
          isSelected
            ? "bg-primary/5 border-primary/40 shadow-sm"
            : "bg-black/[0.02] dark:bg-white/[0.02] border-black/5 dark:border-white/5 hover:bg-black/[0.04] dark:hover:bg-white/[0.04] hover:border-black/10 dark:hover:border-white/10"
        )}
      >
        <button
          type="button"
          onClick={() => setSelected(account.account_name)}
          className="flex items-center gap-3 flex-1 min-w-0"
        >
          <div className="relative shrink-0">
            <div className="w-10 h-10 rounded-full bg-gradient-to-br from-slate-200 to-slate-300 dark:from-slate-700 dark:to-slate-600 flex items-center justify-center overflow-hidden">
              {avatar ? (
                <img src={avatar} alt="" className="w-full h-full object-cover" />
              ) : (
                <Person20Regular className="w-5 h-5 text-slate-500 dark:text-slate-300" />
              )}
            </div>
            {isSelected && (
              <div className="absolute -bottom-0.5 -right-0.5 w-4 h-4 rounded-full bg-primary flex items-center justify-center border-2 border-white dark:border-[#1e1e1e]">
                <CheckmarkCircle20Filled className="w-3 h-3 text-white" />
              </div>
            )}
          </div>

          <div className="flex-1 min-w-0">
            <div className="flex items-center gap-2">
              <span className="text-sm font-medium text-foreground truncate">
                {account.persona_name || account.account_name}
              </span>
              {isActiveAccount && (
                <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-primary/10 text-primary shrink-0">
                  {t("current_account", lang)}
                </span>
              )}
            </div>
            <div className="text-xs text-muted-foreground truncate">
              {account.account_name}
              {account.remember_password
                ? ` · ${t("auto_login", lang)}`
                : ` · ${t("manual_password", lang)}`}
            </div>
          </div>
        </button>

        <div className="shrink-0 flex items-center justify-end min-w-[80px]">
          {isEditing ? (
            <form
              className="flex items-center gap-1"
              onSubmit={(e) => {
                e.preventDefault();
                commitNote(account.account_name);
              }}
              onClick={(e) => e.stopPropagation()}
            >
              <input
                ref={noteInputRef}
                type="text"
                value={noteDraft}
                onChange={(e) => setNoteDraft(e.target.value)}
                onBlur={() => commitNote(account.account_name)}
                onKeyDown={(e) => {
                  if (e.key === "Escape") cancelEditNote();
                }}
                placeholder={t("account_note", lang)}
                className="w-28 h-7 px-2 text-xs rounded-md bg-white/40 dark:bg-black/40 border border-black/10 dark:border-white/10 outline-none focus:border-primary"
              />
            </form>
          ) : note ? (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                startEditNote(account.account_name, note);
              }}
              className="group/note flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground transition-colors"
            >
              <span className="max-w-[100px] truncate">{note}</span>
              <Edit20Regular className="w-3.5 h-3.5 opacity-0 group-hover/note:opacity-100 transition-opacity" />
            </button>
          ) : (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                startEditNote(account.account_name, "");
              }}
              className="text-xs text-muted-foreground opacity-0 group-hover:opacity-100 hover:text-foreground transition-all"
            >
              {t("add_note", lang)}
            </button>
          )}
        </div>
      </div>
    );
  };

  const dialog = (
    <AnimatePresence>
      {isOpen && (
        <>
          {/* Backdrop */}
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            className="fixed inset-0 bg-black/40 backdrop-blur-sm z-[10001]"
            onClick={onClose}
          />

          {/* Dialog container */}
          <div className="fixed inset-0 z-[10002] flex items-center justify-center p-4 pointer-events-none">
            <motion.div
              initial={{ opacity: 0, scale: 0.95, y: 20 }}
              animate={{ opacity: 1, scale: 1, y: 0 }}
              exit={{ opacity: 0, scale: 0.95, y: 20 }}
              transition={{ duration: 0.25, ease: [0.16, 1, 0.3, 1] }}
              className={cn(
                "w-[460px] max-w-[calc(100vw-2rem)] rounded-xl overflow-hidden pointer-events-auto",
                "bg-white dark:bg-[#1e1e1e]",
                "border border-black/10 dark:border-white/10",
                "shadow-2xl"
              )}
            >
              {/* Header */}
              <div className="flex items-center justify-between px-5 py-4 border-b border-black/5 dark:border-white/5">
                <h2 className="text-base font-semibold text-foreground">{t("restart_steam_title", lang)}</h2>
                <button
                  onClick={onClose}
                  disabled={busy}
                  className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
                >
                  <Dismiss20Regular className="w-4 h-4 text-foreground/70" />
                </button>
              </div>

              {/* Content */}
              <div className="px-5 py-4 max-h-[60vh] overflow-y-auto custom-scrollbar">
                {loading ? (
                  <div className="py-8 flex flex-col items-center justify-center gap-3 text-muted-foreground">
                    <ArrowClockwise20Regular className="w-6 h-6 animate-spin" />
                    <span className="text-sm">{t("loading", lang)}</span>
                  </div>
                ) : (
                  <div className="space-y-2">
                    {/* No-switch option */}
                    <button
                      type="button"
                      onClick={() => setSelected(NO_SWITCH_VALUE)}
                      className={cn(
                        "w-full flex items-center gap-3 p-3 rounded-lg border text-left transition-all",
                        selected === NO_SWITCH_VALUE
                          ? "bg-primary/5 border-primary/40 shadow-sm"
                          : "bg-black/[0.02] dark:bg-white/[0.02] border-black/5 dark:border-white/5 hover:bg-black/[0.04] dark:hover:bg-white/[0.04] hover:border-black/10 dark:hover:border-white/10"
                      )}
                    >
                      <div className="w-10 h-10 rounded-full bg-black/5 dark:bg-white/10 flex items-center justify-center shrink-0">
                        <ArrowClockwise20Regular className="w-5 h-5 text-foreground/60" />
                      </div>
                      <div className="flex-1 min-w-0">
                        <div className="text-sm font-medium text-foreground">{t("no_switch_account", lang)}</div>
                        <div className="text-xs text-muted-foreground">{t("no_switch_account_desc", lang)}</div>
                      </div>
                      {selected === NO_SWITCH_VALUE && (
                        <CheckmarkCircle20Filled className="w-5 h-5 text-primary shrink-0" />
                      )}
                    </button>

                    {accounts.length > 0 && (
                      <>
                        <div className="pt-2 pb-1 text-xs font-medium text-muted-foreground uppercase tracking-wide">
                          {t("select_account", lang)}
                        </div>
                        {accounts.map(renderAccountCard)}
                      </>
                    )}

                    {accounts.length === 0 && !loading && (
                      <div className="py-4 text-center">
                        <p className="text-sm text-muted-foreground">{t("no_saved_accounts", lang)}</p>
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* Footer */}
              <div className="flex items-center justify-between gap-2 px-5 py-4 bg-black/[0.02] dark:bg-white/[0.02] border-t border-black/5 dark:border-white/5">
                {selected !== NO_SWITCH_VALUE && !loading ? (
                  <FluentCheckbox
                    checked={selectedUnlockMode}
                    onChange={handleUnlockModeChange}
                    label={t("account_unlock_mode", lang)}
                  />
                ) : (
                  <span />
                )}
                <div className="flex items-center gap-2">
                  <button
                    onClick={onClose}
                    disabled={busy}
                    className="px-4 h-8 rounded-md text-sm font-medium text-foreground bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
                  >
                    {t("cancel", lang)}
                  </button>
                  <button
                    onClick={handleRestart}
                    disabled={busy || loading}
                    className="flex items-center gap-2 px-4 h-8 rounded-md text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
                  >
                    <ArrowClockwise20Regular className={cn("w-4 h-4", busy && "animate-spin")} />
                    {busy ? t("processing", lang) : t("restart_steam", lang)}
                  </button>
                </div>
              </div>
            </motion.div>
          </div>

          {/* Toast */}
          {toast && (
            <div className="fixed top-4 left-1/2 -translate-x-1/2 z-[10003]">
              <div
                className={cn(
                  "flex items-center gap-3 px-4 py-3 rounded-lg shadow-xl backdrop-blur-xl border",
                  toast.type === "success"
                    ? "bg-emerald-500/90 border-emerald-400/30 text-white"
                    : "bg-red-500/90 border-red-400/30 text-white"
                )}
              >
                <span className="text-sm">{toast.message}</span>
                <button onClick={() => setToast(null)}>
                  <Dismiss20Regular className="w-4 h-4" />
                </button>
              </div>
            </div>
          )}
        </>
      )}
    </AnimatePresence>
  );

  return createPortal(dialog, document.body);
}
