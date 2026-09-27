import { useCallback, useEffect, useRef, useState } from "react";
import QRCode from "qrcode";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  SyncAccountBox,
  GetAccountBoxAccounts,
  LoginAccountBox,
  BeginAccountBoxVerify,
  SubmitAccountBoxVerify,
  type AccountBoxAccount,
} from "@/api/accountBox";
import {
  ArrowSync20Regular,
  Search20Regular,
  Play20Regular,
} from "@fluentui/react-icons";

export default function AccountBoxPage() {
  const { language: lang } = useConfig();
  const [accounts, setAccounts] = useState<AccountBoxAccount[]>([]);
  const [version, setVersion] = useState(0);
  const [updatedAt, setUpdatedAt] = useState("");
  const [loading, setLoading] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [loggingIn, setLoggingIn] = useState<string | null>(null);
  const [toast, setToast] = useState<{ message: string; type: "success" | "error" } | null>(null);

  // Cloud-drive verification (网盘验证) dialog state
  const [verifyOpen, setVerifyOpen] = useState(false);
  const [verifyUrl, setVerifyUrl] = useState("");
  const [verifyDate, setVerifyDate] = useState("");
  const [verifyCode, setVerifyCode] = useState("");
  const [verifyError, setVerifyError] = useState("");
  const [qrDataUrl, setQrDataUrl] = useState("");
  const [verifying, setVerifying] = useState(false);
  const pendingAccount = useRef<AccountBoxAccount | null>(null);

  const [errorMsg, setErrorMsg] = useState("");

  const showToast = useCallback((message: string, type: "success" | "error" = "success") => {
    setToast({ message, type });
    setTimeout(() => setToast(null), 3000);
  }, []);

  const loadAccounts = useCallback(async (silent = true) => {
    setLoading(true);
    setErrorMsg("");
    try {
      const syncRes = await SyncAccountBox(silent);
      if (syncRes.success) {
        setAccounts(syncRes.accounts || []);
        setVersion(syncRes.version || 0);
        setUpdatedAt(syncRes.updated_at || "");
        if (!silent) {
          showToast(syncRes.message, "success");
        }
        return;
      }
      // Sync failed - show the error message from backend
      setErrorMsg(syncRes.message || t("account_box_sync_failed", lang));
      console.error("[AccountBox] Sync failed:", syncRes.message);
      // Try to load cached accounts as fallback
      const res = await GetAccountBoxAccounts();
      if (res.success) {
        setAccounts(res.accounts || []);
        setVersion(res.version || 0);
        setUpdatedAt(res.updated_at || "");
        setErrorMsg("");
      }
    } catch (err) {
      console.error("[AccountBox] Sync error:", err);
      setErrorMsg(String(err));
      try {
        const res = await GetAccountBoxAccounts();
        if (res.success) {
          setAccounts(res.accounts || []);
          setVersion(res.version || 0);
          setUpdatedAt(res.updated_at || "");
          setErrorMsg("");
        }
      } catch {
        // ignore
      }
    } finally {
      setLoading(false);
    }
  }, [lang, showToast]);

  const handleSync = useCallback(async () => {
    setSyncing(true);
    try {
      await loadAccounts(false);
    } finally {
      setSyncing(false);
    }
  }, [loadAccounts]);

  const doLogin = useCallback(async (account: AccountBoxAccount) => {
    if (loggingIn) return;
    setLoggingIn(account.id);
    try {
      const res = await LoginAccountBox(account.id);
      if (res.success) {
        showToast(res.message, "success");
      } else {
        showToast(res.message || t("account_box_login_failed", lang), "error");
      }
    } catch (err) {
      showToast(t("account_box_login_failed", lang) + ": " + String(err), "error");
    } finally {
      setLoggingIn(null);
    }
  }, [lang, loggingIn, showToast]);

  const handleLogin = useCallback(async (account: AccountBoxAccount) => {
    if (loggingIn) return;
    // 1) Cloud-drive daily verification gate (网盘验证)
    try {
      const v = await BeginAccountBoxVerify();
      if (!v.success) {
        showToast(v.message || t("account_box_verify_failed", lang), "error");
        return;
      }
      if (v.verified) {
        await doLogin(account);
        return;
      }
      if (v.need_code && v.url) {
        const qr = await QRCode.toDataURL(v.url, { width: 220, margin: 1 });
        pendingAccount.current = account;
        setQrDataUrl(qr);
        setVerifyUrl(v.url);
        setVerifyDate(v.date);
        setVerifyCode("");
        setVerifyError("");
        setVerifyOpen(true);
        return;
      }
    } catch (err) {
      showToast(t("account_box_verify_failed", lang) + ": " + String(err), "error");
      return;
    }
  }, [lang, loggingIn, showToast, doLogin]);

  const handleVerifySubmit = useCallback(async () => {
    if (verifying || verifyCode.length !== 6) return;
    setVerifying(true);
    setVerifyError("");
    try {
      const v = await SubmitAccountBoxVerify(verifyCode);
      if (v.success && v.verified) {
        setVerifyOpen(false);
        if (pendingAccount.current) {
          await doLogin(pendingAccount.current);
        }
      } else {
        setVerifyError(v.message || t("verify_code_error", lang));
      }
    } catch (err) {
      setVerifyError(String(err));
    } finally {
      setVerifying(false);
    }
  }, [verifying, verifyCode, doLogin, lang]);

  useEffect(() => {
    loadAccounts();
  }, [loadAccounts]);

  const filteredAccounts = accounts.filter((acc) => {
    if (!searchQuery.trim()) return true;
    const q = searchQuery.toLowerCase();
    return (
      acc.label?.toLowerCase().includes(q) ||
      acc.display_title?.toLowerCase().includes(q) ||
      acc.title?.toLowerCase().includes(q) ||
      acc.game?.toLowerCase().includes(q) ||
      acc.username_hint?.toLowerCase().includes(q) ||
      acc.note?.toLowerCase().includes(q)
    );
  });

  const getCoverUrl = (acc: AccountBoxAccount) => {
    if (acc.cover_url) return acc.cover_url;
    if (acc.app_id) {
      return `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${acc.app_id}/header.jpg`;
    }
    return "";
  };

  const formatSyncTime = (isoString: string) => {
    if (!isoString) return "";
    try {
      const d = new Date(isoString);
      return d.toLocaleString();
    } catch {
      return isoString;
    }
  };

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-4">
          <h1 className="text-xl font-semibold">{t("account_box_title", lang)}</h1>
          {version > 0 && (
            <span className="text-xs text-muted-foreground">
              v{version}
            </span>
          )}
          {updatedAt && (
            <span className="text-xs text-muted-foreground">
              {t("account_box_last_sync", lang)}: {formatSyncTime(updatedAt)}
            </span>
          )}
        </div>
        <button
          onClick={handleSync}
          disabled={syncing}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <ArrowSync20Regular className={cn("size-4", syncing && "animate-spin")} />
          {syncing ? t("account_box_syncing", lang) : t("account_box_sync", lang)}
        </button>
      </div>

      {/* Search */}
      <div className="relative">
        <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground pointer-events-none" />
        <input
          type="text"
          value={searchQuery}
          onChange={(e) => setSearchQuery(e.target.value)}
          placeholder={t("account_box_search", lang)}
          className="w-full h-10 pl-9 pr-4 rounded-lg bg-white/30 dark:bg-black/30 border border-black/5 dark:border-white/5 text-sm outline-none focus:border-primary/50 transition-colors placeholder:text-muted-foreground"
        />
      </div>

      {/* Account grid */}
      {/* Error message */}
      {errorMsg && (
        <div className="px-4 py-3 rounded-lg bg-red-500/10 border border-red-500/30 text-sm text-red-600 dark:text-red-400">
          <span className="font-medium">{t("account_box_sync_failed", lang)}: </span>
          {errorMsg}
        </div>
      )}

      {loading ? (
        <div className="flex-1 flex items-center justify-center">
          <ArrowSync20Regular className="size-8 animate-spin text-muted-foreground" />
        </div>
      ) : accounts.length === 0 ? (
        <div className="flex-1 flex flex-col items-center justify-center gap-3 text-muted-foreground">
          <span className="text-sm">
            {version === 0
              ? t("account_box_not_synced", lang)
              : t("account_box_no_accounts", lang)}
          </span>
          <button
            onClick={handleSync}
            disabled={syncing}
            className="flex items-center gap-1.5 px-4 py-2 rounded-md bg-primary text-primary-foreground text-sm hover:opacity-90 transition-opacity disabled:opacity-50"
          >
            <ArrowSync20Regular className={cn("size-4", syncing && "animate-spin")} />
            {t("account_box_sync", lang)}
          </button>
        </div>
      ) : filteredAccounts.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-sm text-muted-foreground">
          {t("empty", lang)}
        </div>
      ) : (
        <div className="flex-1 overflow-y-auto custom-scrollbar">
          <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5 gap-4">
            {filteredAccounts.map((account) => (
              <AccountCard
                key={account.id}
                account={account}
                coverUrl={getCoverUrl(account)}
                onLogin={handleLogin}
                loggingIn={loggingIn === account.id}
                loginLabel={t("account_box_login", lang)}
                loggingInLabel={t("account_box_logging_in", lang)}
              />
            ))}
          </div>
        </div>
      )}

      {/* Toast */}
      {toast && (
        <div
          className={cn(
            "fixed bottom-6 left-1/2 -translate-x-1/2 px-4 py-2 rounded-lg text-sm shadow-lg z-50 transition-all",
            toast.type === "success"
              ? "bg-green-600 text-white"
              : "bg-red-600 text-white"
          )}
        >
          {toast.message}
        </div>
      )}

      {/* Cloud-drive verification dialog (网盘验证): only QR + input box */}
      {verifyOpen && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-sm"
          onClick={() => setVerifyOpen(false)}
        >
          <div
            className="bg-white dark:bg-neutral-900 rounded-2xl p-6 w-[320px] flex flex-col items-center gap-4 shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="text-sm font-medium">{t("account_box_verify_title", lang)}</div>
            {qrDataUrl && (
              <img src={qrDataUrl} alt="verify" className="w-[200px] h-[200px] rounded-lg" />
            )}
            <div className="text-[11px] text-muted-foreground break-all text-center leading-relaxed">
              {verifyUrl}
            </div>
            <input
              type="text"
              inputMode="numeric"
              autoFocus
              maxLength={6}
              value={verifyCode}
              onChange={(e) => setVerifyCode(e.target.value.replace(/\D/g, ""))}
              onKeyDown={(e) => {
                if (e.key === "Enter") handleVerifySubmit();
              }}
              placeholder={t("account_box_verify_placeholder", lang)}
              className="w-full h-11 text-center text-lg tracking-[0.5em] rounded-lg bg-black/5 dark:bg-white/5 border border-black/10 dark:border-white/10 outline-none focus:border-primary transition-colors"
            />
            {verifyError && (
              <div className="text-xs text-red-500">{verifyError}</div>
            )}
            <div className="flex gap-2 w-full">
              <button
                onClick={() => setVerifyOpen(false)}
                className="flex-1 py-2 rounded-lg bg-black/5 dark:bg-white/5 text-sm hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
              >
                {t("cancel", lang)}
              </button>
              <button
                onClick={handleVerifySubmit}
                disabled={verifying || verifyCode.length !== 6}
                className="flex-1 py-2 rounded-lg bg-primary text-primary-foreground text-sm hover:opacity-90 transition-opacity disabled:opacity-50"
              >
                {verifying ? t("processing", lang) : t("confirm", lang)}
              </button>
            </div>
            <div className="text-[11px] text-muted-foreground text-center leading-relaxed">
              {t("account_box_verify_hint", lang)}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

function extractAppIdFromTitle(title: string): string {
  if (!title) return "";
  const match = title.match(/【(\d+)】/);
  return match ? match[1] : "";
}

function AccountCard({
  account,
  coverUrl,
  onLogin,
  loggingIn,
  loginLabel,
  loggingInLabel,
}: {
  account: AccountBoxAccount;
  coverUrl: string;
  onLogin: (account: AccountBoxAccount) => void;
  loggingIn: boolean;
  loginLabel: string;
  loggingInLabel: string;
}) {
  const [coverFailed, setCoverFailed] = useState(false);
  const [coverUrlIndex, setCoverUrlIndex] = useState(0);
  const [currentSrc, setCurrentSrc] = useState(coverUrl);

  const resolvedAppId = account.app_id || extractAppIdFromTitle(account.title);
  const fallbackUrls = resolvedAppId
    ? [
        `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${resolvedAppId}/header.jpg`,
        `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${resolvedAppId}/header.jpg`,
        `https://shared.steamstatic.com/store_item_assets/steam/apps/${resolvedAppId}/header.jpg`,
        `https://cdn.cloudflare.steamstatic.com/steam/apps/${resolvedAppId}/header.jpg`,
        `https://steamcdn-a.akamaihd.net/steam/apps/${resolvedAppId}/header.jpg`,
      ]
    : [];

  const allUrls = account.cover_url
    ? [account.cover_url, ...fallbackUrls]
    : fallbackUrls;

  const handleCoverError = () => {
    const next = coverUrlIndex + 1;
    if (next < allUrls.length) {
      setCoverUrlIndex(next);
      setCurrentSrc(allUrls[next]);
    } else {
      setCoverFailed(true);
    }
  };

  return (
    <div className="group flex flex-col rounded-lg overflow-hidden bg-white/40 dark:bg-black/40 border border-black/5 dark:border-white/5 hover:border-primary/30 transition-all hover:shadow-md">
      {/* Cover image */}
      <div className="relative aspect-[460/215] bg-black/5 dark:bg-white/5 overflow-hidden">
        {allUrls.length > 0 && !coverFailed ? (
          <img
            src={currentSrc}
            alt={account.display_title}
            className="w-full h-full object-cover"
            onError={handleCoverError}
            loading="lazy"
          />
        ) : (
          <div className="w-full h-full flex items-center justify-center">
            <span className="text-xs text-muted-foreground">{account.display_title}</span>
          </div>
        )}
        {/* Tags */}
        {account.tags && account.tags.length > 0 && (
          <div className="absolute top-2 left-2 flex gap-1 flex-wrap">
            {account.tags.slice(0, 3).map((tag: string) => (
              <span
                key={tag}
                className="px-1.5 py-0.5 text-[10px] rounded bg-black/60 text-white/80 backdrop-blur-sm"
              >
                {tag}
              </span>
            ))}
          </div>
        )}
      </div>

      {/* Info */}
      <div className="flex flex-col gap-1.5 p-3 flex-1">
        <div className="flex items-start justify-between gap-2">
          <div className="flex-1 min-w-0">
            <div className="text-sm font-medium truncate" title={account.display_title}>
              {account.label || account.display_title}
            </div>
            {account.title && account.title !== account.display_title && (
              <div className="text-[11px] text-muted-foreground truncate mt-0.5">
                {account.title}
              </div>
            )}
          </div>
        </div>

        {account.note && (
          <div className="text-[11px] text-muted-foreground line-clamp-2">
            {account.note}
          </div>
        )}

        {account.username_hint && (
          <div className="text-[11px] text-muted-foreground/70 truncate">
            {account.username_hint}
          </div>
        )}

        {/* Login button */}
        <button
          onClick={() => onLogin(account)}
          disabled={loggingIn}
          className={cn(
            "mt-auto flex items-center justify-center gap-1.5 w-full py-1.5 rounded-md text-xs font-medium transition-all",
            "bg-primary/10 text-primary hover:bg-primary/20 border border-primary/20",
            "disabled:opacity-50 disabled:cursor-not-allowed"
          )}
        >
          {loggingIn ? (
            <>
              <ArrowSync20Regular className="size-3.5 animate-spin" />
              {loggingInLabel}
            </>
          ) : (
            <>
              <Play20Regular className="size-3.5" />
              {loginLabel}
            </>
          )}
        </button>
      </div>
    </div>
  );
}