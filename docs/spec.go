package docs

import _ "embed"

// SwaggerJSON is the generated Swagger specification served by the API.
//
//go:embed swagger.json
var SwaggerJSON []byte
