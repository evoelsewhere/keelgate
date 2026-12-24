package compatible

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream"
)

func TestScrubbedCloudAWSEventStream(t *testing.T) {
	const secret = "made-up-Qw8Er3Ty6Ui1"
	var stream bytes.Buffer
	for _, frame := range []struct{ kind, payload string }{
		{"event", `{"bytes":"aGVsbG8="}`},
		{"exception", `{"message":"bad key ` + secret + `"}`},
	} {
		msg := eventstream.Message{Payload: []byte(frame.payload)}
		msg.Headers.Set(":message-type", eventstream.StringValue(frame.kind))
		if err := eventstream.NewEncoder().Encode(&stream, msg); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
		_, _ = w.Write(stream.Bytes())
	}))
	defer server.Close()
	client := &http.Client{Transport: ScrubbedCloud(http.DefaultTransport, secret)}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "Qw8Er3") || !strings.Contains(string(got), "was removed") ||
		!strings.Contains(string(got), "aGVsbG8=") {
		t.Errorf("stream = %q", got)
	}
}
