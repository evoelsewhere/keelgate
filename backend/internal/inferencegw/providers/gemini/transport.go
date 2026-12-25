// Package gemini lets the gateway's OpenAI client call an endpoint that serves
// Google's generateContent API: the Gemini API, and Vertex AI with an API key,
// which Google takes on no other API of Vertex AI.
package gemini

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// keyHeader carries the API key. Google also takes it in the query, where it
// would reach logs.
const keyHeader = "x-goog-api-key"

const (
	// maxAnswer bounds an answer that does not stream, and one page of models.
	maxAnswer = 64 << 20
	// maxEvent bounds one event of a stream, which can hold a picture.
	maxEvent = 32 << 20
	// maxPages bounds the pages of a model list.
	maxPages = 10
)

type transport struct {
	inner http.RoundTripper
	key   string
}

// Transport translates the Chat Completions requests and the model list of an
// OpenAI client to generateContent, and the answers back.
func Transport(inner http.RoundTripper, key string) http.RoundTripper {
	return transport{inner: inner, key: key}
}

// ListsModels reports whether the endpoint at host lists its models for an API
// key. Vertex AI does not, and what it answers says nothing about the key.
func ListsModels(host string) bool {
	return !strings.HasSuffix(strings.ToLower(host), "aiplatform.googleapis.com")
}

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if base, ok := strings.CutSuffix(req.URL.Path, "/chat/completions"); ok && req.Method == http.MethodPost {
		return t.chat(req, base)
	}
	if strings.HasSuffix(req.URL.Path, "/models") && req.Method == http.MethodGet && ListsModels(req.URL.Hostname()) {
		return t.models(req)
	}
	closeBody(req)
	return answered(req, http.StatusNotFound, []byte(`{"error":{"message":"the endpoint does not serve this API"}}`)), nil
}

// ask sends one request to path with the key and none of the client's own headers
// for a credential.
func (t transport) ask(req *http.Request, method, path string, query url.Values, body []byte) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.Method, out.URL.Path, out.URL.RawPath, out.URL.RawQuery = method, path, "", query.Encode()
	out.Header.Del("Authorization")
	if t.key != "" {
		out.Header.Set(keyHeader, t.key)
	}
	out.Body, out.GetBody, out.ContentLength = nil, nil, 0
	if body != nil {
		out.Body, out.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	}
	return t.inner.RoundTrip(out)
}

func (t transport) chat(req *http.Request, base string) (*http.Response, error) {
	raw, err := io.ReadAll(req.Body)
	closeBody(req)
	if err != nil {
		return nil, err
	}
	var in chatRequest
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("gemini: read the request: %w", err)
	}
	id := strings.TrimPrefix(in.Model, "models/")
	if id == "" || strings.ContainsAny(id, "/?#%:\\") || strings.Contains(id, "..") {
		return refused(req, errors.New("the model id is not valid"))
	}
	out, err := toGenerate(&in)
	if err != nil {
		return refused(req, err)
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("gemini: write the request: %w", err)
	}
	method, query := ":generateContent", url.Values{}
	if in.Stream {
		method, query = ":streamGenerateContent", url.Values{"alt": {"sse"}}
	}
	resp, err := t.ask(req, http.MethodPost, base+"/models/"+id+method, query, body)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return translateError(resp)
	case in.Stream:
		return stream(resp, newAnswer(in.Model)), nil
	}
	defer func() { _ = resp.Body.Close() }()
	var whole generateResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&whole); err != nil {
		return nil, fmt.Errorf("gemini: read the answer: %w", err)
	}
	text, err := json.Marshal(newAnswer(in.Model).whole(&whole))
	if err != nil {
		return nil, fmt.Errorf("gemini: write the answer: %w", err)
	}
	return replaceBody(resp, "application/json", io.NopCloser(bytes.NewReader(text)), int64(len(text))), nil
}

// stream translates the events of resp as they come.
func stream(resp *http.Response, a *answer) *http.Response {
	upstream := resp.Body
	reader, writer := io.Pipe()
	go func() {
		defer func() { _ = upstream.Close() }()
		_ = writer.CloseWithError(translateEvents(writer, upstream, a))
	}()
	return replaceBody(resp, "text/event-stream", closeBoth{reader, upstream}, -1)
}

// closeBoth ends the translation and the upstream answer when a caller leaves.
type closeBoth struct {
	*io.PipeReader
	upstream io.Closer
}

func (c closeBoth) Close() error { return errors.Join(c.PipeReader.Close(), c.upstream.Close()) }

func translateEvents(w io.Writer, r io.Reader, a *answer) error {
	send := func(v any) error {
		text, err := json.Marshal(v)
		if err == nil {
			_, err = fmt.Fprintf(w, "data: %s\n\n", text)
		}
		return err
	}
	events := bufio.NewScanner(r)
	events.Buffer(make([]byte, 0, 64<<10), maxEvent)
	read := false
	for events.Scan() {
		data, ok := strings.CutPrefix(events.Text(), "data:")
		if !ok {
			continue
		}
		var event generateResponse
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return fmt.Errorf("gemini: read an event: %w", err)
		}
		if event.Error != nil {
			_, err := fmt.Fprintf(w, "data: %s\n\n", errorBody([]byte(data)))
			return err
		}
		delta := a.read(&event)
		if !read {
			delta.Role = "assistant"
		}
		read = true
		if err := send(a.response("chat.completion.chunk", []chatChoice{{Delta: &delta}}, nil)); err != nil {
			return err
		}
	}
	if err := events.Err(); err != nil {
		return err
	}
	// Nothing at all stays nothing: the connector says that the endpoint sent no
	// events. An end without a reason is a stream that was cut.
	if !read {
		return nil
	}
	if a.finish == "" {
		return io.ErrUnexpectedEOF
	}
	if err := send(a.response("chat.completion.chunk", []chatChoice{{Delta: &chatAnswer{}, FinishReason: a.finishReason()}}, nil)); err != nil {
		return err
	}
	if a.usage != nil {
		if err := send(a.response("chat.completion.chunk", []chatChoice{}, a.usage)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "data: [DONE]\n\n")
	return err
}

// models lists the models that answer generateContent.
func (t transport) models(req *http.Request) (*http.Response, error) {
	data := []map[string]any{}
	token := ""
	for range maxPages {
		query := url.Values{"pageSize": {"1000"}}
		if token != "" {
			query.Set("pageToken", token)
		}
		resp, err := t.ask(req, http.MethodGet, req.URL.Path, query, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return translateError(resp)
		}
		var page struct {
			Models []struct {
				Name             string   `json:"name"`
				DisplayName      string   `json:"displayName"`
				InputTokenLimit  int64    `json:"inputTokenLimit"`
				OutputTokenLimit int64    `json:"outputTokenLimit"`
				Methods          []string `json:"supportedGenerationMethods"`
			} `json:"models"`
			NextPageToken string `json:"nextPageToken"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&page)
		_ = resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("gemini: read the model list: %w", err)
		}
		for _, m := range page.Models {
			if !strings.Contains(strings.Join(m.Methods, " "), "generateContent") {
				continue
			}
			data = append(data, map[string]any{
				"id": strings.TrimPrefix(m.Name, "models/"), "object": "model", "name": m.DisplayName,
				"context_length": m.InputTokenLimit, "max_output_tokens": m.OutputTokenLimit,
			})
		}
		if token = page.NextPageToken; token == "" {
			break
		}
	}
	body, err := json.Marshal(map[string]any{"object": "list", "data": data})
	if err != nil {
		return nil, fmt.Errorf("gemini: write the model list: %w", err)
	}
	return answered(req, http.StatusOK, body), nil
}

func translateError(resp *http.Response) (*http.Response, error) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if body := errorBody(raw); body != "" {
		raw = []byte(body)
	}
	return replaceBody(resp, "application/json", io.NopCloser(bytes.NewReader(raw)), int64(len(raw))), nil
}

// refused answers a request that cannot be translated as the provider would.
func refused(req *http.Request, why error) (*http.Response, error) {
	body, err := json.Marshal(map[string]any{"error": map[string]string{"message": why.Error(), "type": "invalid_request_error"}})
	return answered(req, http.StatusBadRequest, body), err
}

func answered(req *http.Request, status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)), Request: req,
	}
}

func replaceBody(resp *http.Response, contentType string, body io.ReadCloser, length int64) *http.Response {
	resp.Body, resp.ContentLength = body, length
	resp.Header.Set("Content-Type", contentType)
	resp.Header.Del("Content-Length")
	return resp
}

func closeBody(req *http.Request) {
	if req.Body != nil {
		_ = req.Body.Close()
	}
}
