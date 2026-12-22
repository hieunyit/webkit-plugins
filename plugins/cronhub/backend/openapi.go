package backend

import "github.com/hieunyit/plugins/cronhub"

func (*Plugin) OpenAPI() []byte {
	return cronhub.OpenAPISpec
}
