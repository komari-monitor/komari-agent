//go:build !linux

package monitoring

func readContainerMemory(string) (RamInfo, bool) { return RamInfo{}, false }
