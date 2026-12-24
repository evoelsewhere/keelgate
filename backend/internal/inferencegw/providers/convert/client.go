package convert

import (
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
)

// OpenAIClient is openai.NewClient, or with isolated a client that reads
// nothing from the environment of the gateway. NewClient adds OPENAI_API_KEY,
// the organization, the project and OPENAI_CUSTOM_HEADERS, which must not reach
// an address or an account a catalog admin chose. The isolated client has the
// services the connectors call, and its options must set the base URL and the
// HTTP client.
func OpenAIClient(isolated bool, opts ...option.RequestOption) openai.Client {
	if !isolated {
		return openai.NewClient(opts...)
	}
	return openai.Client{
		Options:    opts,
		Chat:       openai.NewChatService(opts...),
		Embeddings: openai.NewEmbeddingService(opts...),
		Models:     openai.NewModelService(opts...),
		Responses:  responses.NewResponseService(opts...),
	}
}
