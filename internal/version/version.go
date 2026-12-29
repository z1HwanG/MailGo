// Package version holds the MailGO build version.
package version

// Version is the running MailGO version. Release builds override it at link
// time with -ldflags "-X github.com/z1HwanG/MailGo/internal/version.Version=<tag>".
var Version = "dev"
