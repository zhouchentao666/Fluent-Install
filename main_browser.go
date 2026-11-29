package main

// webviewDisabledFeatures lists WebView2 components that this application does
// not use. Disabling them stops the shared WebView2 browser environment from
// loading the corresponding subsystems, which reduces the memory footprint
// without removing any application functionality:
//   - msWebOOUI / msPdfOOUI: WebView2-specific UI helpers (web-root help, PDF toolbars)
//   - MediaRouter: Chromecast / cast-to-device service
//   - OptimizationHints: Chrome data-saver hint fetching
//   - Translate / msTranslate: inline translation engine
func webviewDisabledFeatures() []string {
	return []string{
		"msWebOOUI",
		"msPdfOOUI",
		"MediaRouter",
		"OptimizationHints",
		"Translate",
		"msTranslate",
	}
}

// webviewBuildArgs returns the extra WebView2 browser arguments for the current
// build flavour. Each build mode defines it in its own file that enforces the
// right Go build tag:
//   - main_browser_debug.go  (//go:build !production) keeps the DevTools port
//   - main_browser_prod.go   (//go:build production)  applies memory tweaks only