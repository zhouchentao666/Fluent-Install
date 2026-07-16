package main

import (
	_ "embed"
)

//go:embed resources/goldberg/regular/x86/steam_api.dll
var goldbergRegularX86 []byte

//go:embed resources/goldberg/regular/x64/steam_api64.dll
var goldbergRegularX64 []byte

//go:embed resources/goldberg/experimental/x86/steam_api.dll
var goldbergExperimentalX86 []byte

//go:embed resources/goldberg/experimental/x64/steam_api64.dll
var goldbergExperimentalX64 []byte

// getGoldbergDLL 获取内嵌的Goldberg DLL数据
func getGoldbergDLL(isX64 bool, useExperimental bool) []byte {
	if isX64 {
		if useExperimental {
			return goldbergExperimentalX64
		}
		return goldbergRegularX64
	}
	if useExperimental {
		return goldbergExperimentalX86
	}
	return goldbergRegularX86
}

// goldbergAvailable 检查内嵌的Goldberg DLL是否可用
func goldbergDLLAvailable(isX64 bool, useExperimental bool) bool {
	dll := getGoldbergDLL(isX64, useExperimental)
	return len(dll) > 0
}
