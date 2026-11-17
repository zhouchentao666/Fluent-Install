import { useState, useEffect } from "react";
import { motion, AnimatePresence } from "framer-motion";
import { cn } from "@/lib/utils";
import { Dismiss20Regular, Copy20Regular, Checkmark20Regular } from "@fluentui/react-icons";
import { GetDonateImageBase64 } from "../../bindings/FluentInstallWails/internal/app/app";

interface SponsorDialogProps {
  isOpen: boolean;
  onClose: () => void;
}

export default function SponsorDialog({ isOpen, onClose }: SponsorDialogProps) {
  const [activeTab, setActiveTab] = useState<"wechat" | "alipay" | "donate">("wechat");
  const [copied, setCopied] = useState(false);
  const [images, setImages] = useState<{
    wechat: string;
    alipay: string;
  }>({
    wechat: "",
    alipay: "",
  });
  const [loading, setLoading] = useState(true);

  // 加载捐赠图片
  useEffect(() => {
    const loadImages = async () => {
      setLoading(true);
      try {
        const [wechatResult, alipayResult] = await Promise.all([
          GetDonateImageBase64("wechat"),
          GetDonateImageBase64("alipay"),
        ]);
        setImages({
          wechat: wechatResult.success ? wechatResult.data : "",
          alipay: alipayResult.success ? alipayResult.data : "",
        });
      } catch {
        // ignore
      } finally {
        setLoading(false);
      }
    };

    if (isOpen) {
      loadImages();
    }
  }, [isOpen]);

  // 重置状态当对话框打开时
  useEffect(() => {
    if (isOpen) {
      setActiveTab("wechat");
      setCopied(false);
    }
  }, [isOpen]);

  const handleCopyLink = async () => {
    try {
      await navigator.clipboard.writeText("https://github.com/zhouchentao666/Fluent-Install");
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      // ignore
    }
  };

  const tabContent = {
    wechat: {
      title: "微信支付",
      description: "打开微信扫一扫，支持开发者继续维护项目",
      image: images.wechat,
      bgColor: "bg-green-50 dark:bg-green-950/20",
      borderColor: "border-green-200 dark:border-green-800",
      textColor: "text-green-700 dark:text-green-400",
    },
    alipay: {
      title: "支付宝",
      description: "打开支付宝扫一扫，支持开发者继续维护项目",
      image: images.alipay,
      bgColor: "bg-blue-50 dark:bg-blue-950/20",
      borderColor: "border-blue-200 dark:border-blue-800",
      textColor: "text-blue-700 dark:text-blue-400",
    },
    donate: {
      title: "赞助",
      description: "微信/支付宝通用赞助",
      image: images.wechat,
      bgColor: "bg-amber-50 dark:bg-amber-950/20",
      borderColor: "border-amber-200 dark:border-amber-800",
      textColor: "text-amber-700 dark:text-amber-400",
    },
  };

  const currentTab = tabContent[activeTab];

  return (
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

          {/* Dialog */}
          <motion.div
            initial={{ opacity: 0, scale: 0.95, y: 20 }}
            animate={{ opacity: 1, scale: 1, y: 0 }}
            exit={{ opacity: 0, scale: 0.95, y: 20 }}
            transition={{ duration: 0.2, ease: "easeOut" }}
            className={cn(
              "fixed left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2",
              "w-[420px] rounded-xl overflow-visible",
              "bg-white dark:bg-[#1e1e1e]",
              "border border-black/10 dark:border-white/10",
              "shadow-2xl z-[10002]"
            )}
          >
            {/* Header */}
            <div className="flex items-center justify-between px-5 py-4 border-b border-black/5 dark:border-white/5">
              <div className="flex items-center gap-3">
                <div className="w-8 h-8 rounded-lg bg-gradient-to-br from-pink-500 to-rose-600 flex items-center justify-center">
                  <span className="text-white text-sm font-bold">♥</span>
                </div>
                <h2 className="text-base font-semibold text-foreground">支持开发者</h2>
              </div>
              <button
                onClick={onClose}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <Dismiss20Regular className="w-4 h-4 text-foreground/70" />
              </button>
            </div>

            {/* Tabs */}
            <div className="flex border-b border-black/5 dark:border-white/5">
              {([
                { id: "wechat", label: "微信支付" },
                { id: "alipay", label: "支付宝" },
                { id: "donate", label: "赞助" },
              ] as const).map((tab) => (
                <button
                  key={tab.id}
                  onClick={() => setActiveTab(tab.id)}
                  className={cn(
                    "flex-1 py-3 text-sm font-medium transition-colors",
                    activeTab === tab.id
                      ? "text-foreground border-b-2 border-primary"
                      : "text-muted-foreground hover:text-foreground"
                  )}
                >
                  {tab.label}
                </button>
              ))}
            </div>

            {/* Content */}
            <div className={cn("p-6 overflow-visible", currentTab.bgColor)}>
              <div className="text-center space-y-4 overflow-visible">
                <h3 className={cn("text-lg font-semibold", currentTab.textColor)}>
                  {currentTab.title}
                </h3>
                <p className="text-sm text-muted-foreground">{currentTab.description}</p>

                {/* QR Code */}
                <div
                  className={cn(
                    "inline-block p-4 rounded-xl bg-white dark:bg-gray-800 shadow-lg",
                    currentTab.borderColor,
                    "border-2 overflow-visible"
                  )}
                >
                  {loading ? (
                    <div className="w-40 h-40 flex items-center justify-center">
                      <div className="w-8 h-8 border-2 border-primary border-t-transparent rounded-full animate-spin" />
                    </div>
                  ) : currentTab.image ? (
                    <img
                      src={currentTab.image}
                      alt={`${currentTab.title}二维码`}
                      className="w-40 h-40 object-contain cursor-zoom-in transition-transform duration-300 hover:scale-[3] relative z-10"
                      draggable={false}
                      onDragStart={(e) => e.preventDefault()}
                      title="鼠标悬浮可放大查看"
                    />
                  ) : (
                    <div className="w-40 h-40 flex items-center justify-center text-gray-400">
                      <svg className="w-16 h-16" fill="currentColor" viewBox="0 0 20 20">
                        <path fillRule="evenodd" d="M4 3a2 2 0 00-2 2v10a2 2 0 002 2h12a2 2 0 002-2V5a2 2 0 00-2-2H4zm12 12H4l4-8 3 6 2-4 3 6z" clipRule="evenodd"/>
                      </svg>
                    </div>
                  )}
                </div>

                <p className="text-xs text-muted-foreground">
                  扫描二维码即可支持开发者
                </p>
              </div>
            </div>

            {/* Footer */}
            <div className="flex items-center justify-between px-5 py-4 border-t border-black/5 dark:border-white/5 bg-black/[0.02] dark:bg-white/[0.02]">
              <span className="text-xs text-muted-foreground">
                您的支持是我继续开发的动力 ♥ 鼠标悬停在二维码可以放大
              </span>
              <div className="flex items-center gap-2">
                <button
                  onClick={handleCopyLink}
                  className={cn(
                    "flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium transition-all",
                    copied
                      ? "bg-green-500/10 text-green-600 dark:text-green-400"
                      : "bg-primary/10 text-primary hover:bg-primary/20"
                  )}
                >
                  {copied ? (
                    <>
                      <Checkmark20Regular className="w-3.5 h-3.5" />
                      已复制
                    </>
                  ) : (
                    <>
                      <Copy20Regular className="w-3.5 h-3.5" />
                      复制链接
                    </>
                  )}
                </button>
              </div>
            </div>
          </motion.div>
        </>
      )}
    </AnimatePresence>
  );
}