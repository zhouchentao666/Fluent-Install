package app

// 内嵌的 Goldberg DLL 数据，由 main 包启动时通过 SetAssets 注入。
var goldbergRegularX86 []byte
var goldbergRegularX64 []byte
var goldbergExperimentalX86 []byte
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
