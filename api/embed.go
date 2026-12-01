package api

import _ "embed"

//go:embed openapi.yaml
var OpenAPI []byte

//go:embed swagger.html
var Swagger []byte

//go:embed jawaban.html
var JawabanHTML []byte

//go:embed stats.html
var StatsHTML []byte
