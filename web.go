package main

import (
	"embed"
	"io/fs"
)

//go:embed all:web/dist
var webFS embed.FS

func staticFS() (fs.FS, error) { return fs.Sub(webFS, "web/dist") }
