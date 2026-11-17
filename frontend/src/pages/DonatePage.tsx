import { useEffect, useState } from "react";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { GetWechatPayImage, GetAlipayImage } from "../../bindings/FluentInstallWails/internal/app/app";

function Card({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm overflow-visible">
      <h2 className="text-sm font-medium text-foreground mb-3">{title}</h2>
      <div className="flex flex-col gap-3 overflow-visible">{children}</div>
    </div>
  );
}

export default function DonatePage() {
  const { language: lang } = useConfig();
  const [wechatImg, setWechatImg] = useState<string>("");
  const [alipayImg, setAlipayImg] = useState<string>("");

  useEffect(() => {
    GetWechatPayImage().then(setWechatImg);
    GetAlipayImage().then(setAlipayImg);
  }, []);

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-6 overflow-y-auto custom-scrollbar">
      <div className="flex flex-col gap-2">
        <h1 className="text-2xl font-bold">{t("donate_page_title", lang)}</h1>
        <p className="text-sm text-muted-foreground">{t("donate_page_desc", lang)}</p>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
        <Card title={t("donate_wechat", lang)}>
          <div className="flex flex-col items-center gap-4">
            <div className="w-48 h-48 rounded-lg overflow-visible border-2 border-white/50 dark:border-white/20 bg-white relative">
              {wechatImg && (
                <img
                  src={wechatImg}
                  alt={t("donate_wechat", lang)}
                  className="w-full h-full object-contain cursor-zoom-in transition-transform duration-300 hover:scale-[3] relative z-10"
                  draggable={false}
                  onDragStart={(e) => e.preventDefault()}
                  title={t("hover_to_zoom", lang)}
                />
              )}
            </div>
            <p className="text-sm text-muted-foreground text-center">
              {t("donate_scan_wechat", lang)}
            </p>
          </div>
        </Card>

        <Card title={t("donate_alipay", lang)}>
          <div className="flex flex-col items-center gap-4">
            <div className="w-48 h-48 rounded-lg overflow-visible border-2 border-white/50 dark:border-white/20 bg-white relative">
              {alipayImg && (
                <img
                  src={alipayImg}
                  alt={t("donate_alipay", lang)}
                  className="w-full h-full object-contain cursor-zoom-in transition-transform duration-300 hover:scale-[3] relative z-10"
                  draggable={false}
                  onDragStart={(e) => e.preventDefault()}
                  title={t("hover_to_zoom", lang)}
                />
              )}
            </div>
            <p className="text-sm text-muted-foreground text-center">
              {t("donate_scan_alipay", lang)}
            </p>
          </div>
        </Card>
      </div>

      <div className="mt-4 p-4 rounded-lg bg-primary/10 border border-primary/20">
        <p className="text-sm text-center text-foreground/80">
          {t("support_power", lang)}
        </p>
      </div>
    </div>
  );
}