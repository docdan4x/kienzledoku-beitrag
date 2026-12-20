//go:build !windows

package main

func adminWriterAllowed(path string) bool { return false }
func needsAdministrator(path string) bool { return false }
func requestAdminSave(path string, req commitRequest) (snapshot, error) {
	return snapshot{}, errAdminInput
}
func adminEntry()           {}
func machineConfig() string { return "" }
