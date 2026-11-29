package main

import (
	"embed"
	"log"
	"os"

	"FluentInstallWails/internal/app"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

// 下列资源必须在模块根目录声明（//go:embed 只能引用当前目录及子目录），
// 启动时再通过 app.SetAssets 注入 internal/app 包。
//
//go:embed build/appicon.png
var appIconFS embed.FS

//go:embed resources/assets/*
var donateAssetsFS embed.FS

//go:embed resources/assets/微信.jpg
var wechatPayImage []byte

//go:embed resources/assets/支付宝.jpg
var alipayImage []byte

//go:embed resources/DRM/steam_api64.dll
var steamAPI64DLL []byte

//go:embed resources/goldberg/regular/x86/steam_api.dll
var goldbergRegularX86 []byte

//go:embed resources/goldberg/regular/x64/steam_api64.dll
var goldbergRegularX64 []byte

//go:embed resources/goldberg/experimental/x86/steam_api.dll
var goldbergExperimentalX86 []byte

//go:embed resources/goldberg/experimental/x64/steam_api64.dll
var goldbergExperimentalX64 []byte

//go:embed resources/dlls/*
var ostDLLFS embed.FS

//go:embed resources/steam_loader/SteamAPICheckBypass_x64.dll
var steamApiCheckBypassX64 []byte

//go:embed resources/steam_loader/SteamAPICheckBypass_x86.dll
var steamApiCheckBypassX86 []byte

//go:embed resources/uplay/uplay_r2_loader64.dll
var uplayLoaderDLL []byte

func main() {
	app.SetAssets(app.Assets{
		AppIcon:                 appIconFS,
		DonateAssets:            donateAssetsFS,
		OstDLLs:                 ostDLLFS,
		WechatPayImage:          wechatPayImage,
		AlipayImage:             alipayImage,
		SteamAPI64DLL:           steamAPI64DLL,
		GoldbergRegularX86:      goldbergRegularX86,
		GoldbergRegularX64:      goldbergRegularX64,
		GoldbergExperimentalX86: goldbergExperimentalX86,
		GoldbergExperimentalX64: goldbergExperimentalX64,
		SteamAPICheckBypassX64:  steamApiCheckBypassX64,
		SteamAPICheckBypassX86:  steamApiCheckBypassX86,
		UplayLoaderDLL:          uplayLoaderDLL,
	})

	// Achievement worker mode: a child process spawned by the UI process with a
	// fixed SteamAppId. It must exit before any Wails/UI initialisation.
	if app.IsAchievementWorkerRequest(os.Args[1:]) {
		os.Exit(app.RunAchievementWorker(os.Args[1:]))
	}

	// Denuvo ticket worker: extracts AppTicket / ETicket through steamclient64.dll
	// in a dedicated process so the Steam client DLL never enters the UI process.
	if app.IsDenuvoTicketWorkerRequest(os.Args[1:]) {
		os.Exit(app.RunDenuvoTicketWorker(os.Args[1:]))
	}

	a := app.NewApp()

	wailsApp := application.New(application.Options{
		Name:        "FluentInstall",
		Description: "Fluent Steam game installer/unlocker",
		// 单实例：程序已在运行时，新进程只负责唤醒并置顶已有实例的主窗口，
		// 随后由 Wails 直接退出新进程，避免出现多个托盘图标/重复窗口。
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "FluentInstallWails",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				a.RestoreMainWindow()
			},
		},
		Windows: application.WindowsOptions{
			DisabledFeatures:      webviewDisabledFeatures(),
			AdditionalBrowserArgs: webviewBuildArgs(),
		},
		Services: []application.Service{
			application.NewService(a),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	a.SetApplication(wailsApp)

	window := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "FluentInstall",
		Width:            1200,
		Height:           800,
		MinWidth:         900,
		MinHeight:        600,
		Frameless:        true,
		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		URL:              "/",
		EnableFileDrop:   true,
		Windows: application.WindowsWindow{
			BackdropType: app.BackdropTypeForEffect(a.GetConfig().WindowEffect),
		},
	})

	a.SetMainWindow(window)
	a.RegisterWindowCloseHandler(window)
	a.RegisterFileDropHandler(window)

	if cfg := a.GetConfig(); cfg.TrayEnabled {
		_ = a.SetTrayEnabled(true)
	}

	err := wailsApp.Run()
	if err != nil {
		log.Fatal("Error:", err.Error())
		os.Exit(1)
	}
}