//go:build !darwin || !cgo

package apps

func slackSidebar(int, string) []sidebarRow { return nil }
