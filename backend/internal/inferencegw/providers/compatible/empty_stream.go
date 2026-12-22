package compatible

import (
	"errors"
	"io"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// errEmptyStream is a stream the endpoint accepted and ended with no event.
var errEmptyStream = errors.New("the endpoint sent no stream events")

// nonEmpty is a stream that fails when it ends with no event. An endpoint that
// ignores stream, or an address that serves a web page, answers 200 with
// nothing to read; without this the caller gets an empty answer and no reason.
type nonEmpty[E any] struct {
	stream[E]
	provider inferencegw.ProviderName
	read     bool
}

func notEmpty[E any](s stream[E], provider inferencegw.ProviderName) *nonEmpty[E] {
	return &nonEmpty[E]{stream: s, provider: provider}
}

func (n *nonEmpty[E]) Next() bool {
	next := n.stream.Next()
	n.read = n.read || next
	return next
}

func (n *nonEmpty[E]) Err() error {
	err := n.stream.Err()
	if n.read || (err != nil && !errors.Is(err, io.EOF)) {
		return err
	}
	return &inferencegw.ConnectorError{
		Provider:        n.provider,
		Code:            "PROVIDER_ERROR",
		Underlying:      errEmptyStream,
		ProviderMessage: "the endpoint accepted the call but sent no stream events; check its address and that it supports streaming",
	}
}
