package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// AppVersion 当前应用版本号
const AppVersion = "3.1.1"

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	wailsApp := application.New(application.Options{
		Name:        "FluentInstall",
		Description: "Fluent Steam game installer/unlocker",
		Services: []application.Service{
			application.NewService(app),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	app.SetApplication(wailsApp)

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
			BackdropType: backdropTypeForEffect(app.GetConfig().WindowEffect),
		},
	})

	app.registerWindowCloseHandler(window)
	app.registerFileDropHandler(window)

	if cfg := app.GetConfig(); cfg.TrayEnabled {
		_ = app.SetTrayEnabled(true)
	}

	err := wailsApp.Run()
	if err != nil {
		log.Fatal("Error:", err.Error())
		os.Exit(1)
	}
}
