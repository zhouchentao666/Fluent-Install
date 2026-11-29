//go:build !production

package main

// webviewBuildArgs keeps the DevTools remote debugging port enabled in
// development builds so the WebView can be inspected.
func webviewBuildArgs() []string {
	return []string{"--remote-debugging-port=9222"}
}