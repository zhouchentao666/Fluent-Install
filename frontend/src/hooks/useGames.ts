import { useState, useEffect } from "react";
import {
  GetInstalledGames,
  RefreshInstalledGames,
  FetchGameNameAuto,
  GetGameCoverURL,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { Events } from "@wailsio/runtime";
import { Game, SortMode, VIEW_MODE_KEY, SORT_MODE_KEY } from "@/pages/homeTypes";

export interface UseGamesResult {
  games: Game[];
  loading: boolean;
  unlockerType: string;
  coverMap: Record<string, string>;
  query: string;
  setQuery: (q: string) => void;
  sortMode: SortMode;
  setSortMode: (m: SortMode) => void;
  viewMode: "grid" | "list" | "table";
  setViewMode: (m: "grid" | "list" | "table") => void;
  refreshGames: () => Promise<void>;
  fetchMissingNames: () => Promise<void>;
}

export function useGames(): UseGamesResult {
  const [games, setGames] = useState<Game[]>([]);
  const [loading, setLoading] = useState(true);
  const [unlockerType, setUnlockerType] = useState("steamtools");
  const [query, setQuery] = useState("");
  const [sortMode, setSortMode] = useState<SortMode>(() => {
    const saved = localStorage.getItem(SORT_MODE_KEY);
    return (saved as SortMode) || "default";
  });
  const [viewMode, setViewMode] = useState<"grid" | "list" | "table">(() => {
    const saved = localStorage.getItem(VIEW_MODE_KEY);
    return (saved as "grid" | "list" | "table") || "grid";
  });
  const [coverMap, setCoverMap] = useState<Record<string, string>>({});

  const loadGames = async (currentSort: SortMode = sortMode) => {
    setLoading(true);
    try {
      const result = await GetInstalledGames(currentSort);
      const games = result.games || [];
      setGames(games);
      setUnlockerType(result.unlocker_type);
      updateCoverMap(games);
    } catch (err) {
      console.error("Failed to load games:", err);
    } finally {
      setLoading(false);
    }
  };

  const refreshGames = async () => {
    setLoading(true);
    try {
      const result = await RefreshInstalledGames(sortMode);
      const games = result.games || [];
      setGames(games);
      setUnlockerType(result.unlocker_type);
      updateCoverMap(games);
    } catch (err) {
      console.error("Failed to refresh games:", err);
    } finally {
      setLoading(false);
    }
  };

  const updateCoverMap = async (gameList: Game[]) => {
    const next: Record<string, string> = {};
    // Loopback HTTP URLs (a few dozen bytes each) replace the former base64
    // payloads, so preloading every local cover no longer balloons the JS heap.
    await Promise.all(
      gameList.map(async (g) => {
        const coverUrl = await GetGameCoverURL(g.appid);
        if (coverUrl) {
          next[g.appid] = coverUrl;
        }
      })
    );
    setCoverMap((prev) => ({ ...prev, ...next }));
  };

  const fetchMissingNames = async () => {
    const missing = games.filter((g) => g.game_name.startsWith("AppID "));
    if (missing.length === 0) return;

    setLoading(true);
    try {
      const updated = [...games];
      for (const game of missing) {
        const name = await FetchGameNameAuto(game.appid);
        if (name && !name.startsWith("AppID ")) {
          const idx = updated.findIndex((g) => g.appid === game.appid);
          if (idx !== -1) {
            updated[idx] = { ...updated[idx], game_name: name };
          }
        }
      }
      setGames(updated);
    } catch (err) {
      console.error("Failed to fetch game names:", err);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadGames();

    const unsubName = Events.On("game:name:updated", (event) => {
      const data = event.data as { appid: string; name: string };
      setGames((prev) =>
        prev.map((g) => (g.appid === data.appid ? { ...g, game_name: data.name } : g))
      );
    });

    const unsubCover = Events.On("game:cover:updated", (event) => {
      const data = event.data as { appid: string; coverUrl: string };
      if (data.coverUrl) {
        setCoverMap((prev) => ({
          ...prev,
          [data.appid]: data.coverUrl,
        }));
      }
    });

    return () => {
      unsubName();
      unsubCover();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    loadGames(sortMode);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sortMode]);

  useEffect(() => {
    localStorage.setItem(VIEW_MODE_KEY, viewMode);
  }, [viewMode]);

  useEffect(() => {
    localStorage.setItem(SORT_MODE_KEY, sortMode);
  }, [sortMode]);

  return {
    games,
    loading,
    unlockerType,
    coverMap,
    query,
    setQuery,
    sortMode,
    setSortMode,
    viewMode,
    setViewMode,
    refreshGames,
    fetchMissingNames,
  };
}