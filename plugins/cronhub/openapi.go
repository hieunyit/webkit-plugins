package cronhub

import _ "embed"

//go:embed api/cronhub.openapi.yaml
var OpenAPISpec []byte
