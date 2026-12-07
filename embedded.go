package main

import "embed"

// webFS holds the front end served by the "serve" command.
//
//go:embed web
var webFS embed.FS

// sampleJSON is the small offline dataset used by --offline.
//
//go:embed sample/sample.json
var sampleJSON []byte
