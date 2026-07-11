export type ViewMode = "grid" | "list" | "table";
export type SortMode = "default" | "az" | "za";

export interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
  is_listener?: boolean;
}

export interface GameDetailsData {
  appid: string;
  name: string;
  description: string;
  header_image: string;
  developers: string[];
  publishers: string[];
  genres: string[];
  release_date: string;
  short_description: string;
  is_free: boolean;
  platforms: { windows: boolean; mac: boolean; linux: boolean };
  price_overview: { final_formatted: string };
  metacritic: { score: number };
  categories: { description: string }[];
}

import { t, type Language } from "@/i18n";

export function sourceLabel(source: string, lang: Language): string {
  const map: Record<string, string> = {
    st: "SteamTools",
    ost: "OpenSteamTools",
    gl: "GreenLuma",
  };
  return map[source] || source;
}

export function modeLabel(mode: string, lang: Language): string {
  const map: Record<string, string> = {
    auto: t("mode_auto", lang),
    fixed: t("mode_fixed", lang),
  };
  return map[mode] || mode;
}

export const MODE_COLOR: Record<string, string> = {
  auto: "text-emerald-600",
  fixed: "text-amber-600",
};

export const SORT_LABEL: Record<SortMode, string> = {
  default: "默认排序",
  az: "A-Z",
  za: "Z-A",
};

export const VIEW_MODE_KEY = "fluentinstall_home_viewmode";
export const SORT_MODE_KEY = "fluentinstall_home_sortmode";

export function getKernelLabel(unlockerType: string, lang: Language) {
  const map: Record<string, string> = {
    steamtools: "SteamTools",
    opensteamtools: "OpenSteamTools",
    greenluma: "GreenLuma",
    none: t("none_detected", lang),
  };
  if (unlockerType.startsWith("conflict:")) {
    const parts = unlockerType.split(":");
    const conflicts = parts[1]?.split("+").map((c) => {
      const conflictMap: Record<string, string> = {
        st: "SteamTools",
        ost: "OpenSteamTools",
        gl: "GreenLuma",
      };
      return conflictMap[c] || c;
    }) || [];
    return `${t("conflict", lang)} (${conflicts.join(" + ")})`;
  }
  return map[unlockerType] || t("none_detected", lang);
}