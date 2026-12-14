// Package app holds build metadata.
package app

// Version is set at build time via -ldflags "-X .../internal/app.Version=v1.0.0".
var Version = "dev"

const (
	Name          = "probed"
	Repo          = "https://github.com/noyevy/probed-cli"
	Domain        = "probed.noyevy.com"
	SchemaVersion = 2
	UserAgent     = "probed-cli (+https://github.com/noyevy/probed-cli)"
)
