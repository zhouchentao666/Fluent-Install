import { useState, useEffect } from "react";
import { GetGameDetails } from "../../bindings/FluentInstallWails/internal/app/app";
import { Game, GameDetailsData } from "@/pages/homeTypes";

export interface UseGameDetailResult {
  detailGame: Game | null;
  setDetailGame: (game: Game | null) => void;
  detailData: GameDetailsData | null;
  detailLoading: boolean;
}

export function useGameDetail(): UseGameDetailResult {
  const [detailGame, setDetailGame] = useState<Game | null>(null);
  const [detailData, setDetailData] = useState<GameDetailsData | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);

  useEffect(() => {
    if (!detailGame) {
      setDetailData(null);
      return;
    }
    const main = document.querySelector("main");
    const originalOverflow = main ? main.style.overflow : "";
    if (main) {
      main.style.overflow = "hidden";
    }
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setDetailGame(null);
    };
    document.addEventListener("keydown", handleKey);

    setDetailLoading(true);
    setDetailData(null);
    GetGameDetails(detailGame.appid)
      .then((data) => setDetailData(data as unknown as GameDetailsData))
      .finally(() => setDetailLoading(false));

    return () => {
      if (main) {
        main.style.overflow = originalOverflow;
      }
      document.removeEventListener("keydown", handleKey);
    };
  }, [detailGame]);

  return {
    detailGame,
    setDetailGame,
    detailData,
    detailLoading,
  };
}
