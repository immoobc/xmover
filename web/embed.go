// Package web embeds the static Web UI files for X Mover.
package web

import "embed"

//go:embed static/*
var StaticFiles embed.FS
