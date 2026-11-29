//go:build production

package main

// webviewBuildArgs applies memory-optimisation switches instead of the DevTools
// debugging port in production. None of these flags touch application
// behaviour:
//   - --disable-breakpad: no Crashpad helper staying resident in every process
//   - --disable-component-update: no component-update scheduler keeping timers alive
//   - --disable-domain-reliability: no network-reliability beacon collector
//   - --disable-sync: no browser account-sync machinery
func webviewBuildArgs() []string {
	return []string{
		"--disable-breakpad",
		"--disable-component-update",
		"--disable-domain-reliability",
		"--disable-sync",
	}
}