package convert

import (
	"context"
	"strings"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
	"github.com/openai/openai-go/v3/shared/constant"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// ResponsesParamsToChatCompletionParams translates a Responses API request to an
// OpenAI ChatCompletionNewParams. Used by the ChatCompletionsResponsesBridge to
// route models through Chat Completions when the client is using the Responses
// API wire format.
//
// Translation contract:
//   - PreviousResponseID is rejected as INVALID_REQUEST.
//   - system / developer role messages are emitted as system Chat Completions
//     messages.
//   - function-call and function-call-output input items are translated to
//     assistant tool-call messages and tool-role messages so multi-turn agentic
//     flows work end-to-end.
//   - Custom function tools (params.Tools.OfFunction) are translated; built-in
//     Responses tools (file_search, web_search, code_interpreter, mcp, …) are
//     dropped — Chat Completions does not host them in the same shape.
//   - Input items of types other than easy_input_message / message /
//     function_call / function_call_output are skipped.
func ResponsesParamsToChatCompletionParams(ctx context.Context, params responses.ResponseNewParams) (openai.ChatCompletionNewParams, error) {
	if params.PreviousResponseID.Valid() {
		return openai.ChatCompletionNewParams{}, &TranslationError{
			Message: "previous_response_id is not supported via the Chat Completions bridge; " +
				"inline conversation history in the Input field instead",
		}
	}

	var msgs []openai.ChatCompletionMessageParamUnion
	if params.Instructions.Valid() {
		msgs = append(msgs, openai.SystemMessage(params.Instructions.Value))
	}
	msgs = append(msgs, responsesInputToChatMessages(params.Input)...)

	// MaxOutputTokens, Temperature, TopP, and ParallelToolCalls are all
	// param.Opt[T] from the same openai-go/packages/param package, so they
	// assign directly — no value extraction needed.
	out := openai.ChatCompletionNewParams{
		Model:             params.Model,
		Messages:          msgs,
		MaxTokens:         params.MaxOutputTokens,
		Temperature:       params.Temperature,
		TopP:              params.TopP,
		Tools:             convertResponsesToolsToChatCompletion(params.Tools),
		ToolChoice:        chatCompletionToolChoice(params.ToolChoice),
		ParallelToolCalls: params.ParallelToolCalls,
		ResponseFormat:    chatCompletionResponseFormat(params.Text.Format),
	}
	reasoning := inferencegw.ReasoningFromContext(ctx, params.Model)
	if e, ok := reasoning.Fit(string(params.Reasoning.Effort)); ok {
		out.ReasoningEffort = shared.ReasoningEffort(e)
	}
	return out, nil
}

// chatCompletionToolChoice translates a Responses API tool_choice to the Chat
// Completions union. Hosted and MCP tool choices are not representable in Chat
// Completions and are ignored (they have no function equivalent).
func chatCompletionToolChoice(tc responses.ResponseNewParamsToolChoiceUnion) openai.ChatCompletionToolChoiceOptionUnionParam {
	if tc.OfToolChoiceMode.Valid() {
		return openai.ChatCompletionToolChoiceOptionUnionParam{
			OfAuto: openai.String(string(tc.OfToolChoiceMode.Value)),
		}
	}
	if fn := tc.OfFunctionTool; fn != nil {
		return openai.ChatCompletionToolChoiceOptionUnionParam{
			OfFunctionToolChoice: &openai.ChatCompletionNamedToolChoiceParam{
				Function: openai.ChatCompletionNamedToolChoiceFunctionParam{Name: fn.Name},
			},
		}
	}
	return openai.ChatCompletionToolChoiceOptionUnionParam{}
}

// chatCompletionResponseFormat translates a Responses API text.format to the
// Chat Completions response_format union. The Strict and Description fields on
// both JSON schema types are param.Opt[T] from the same package and assign directly.
func chatCompletionResponseFormat(f responses.ResponseFormatTextConfigUnionParam) openai.ChatCompletionNewParamsResponseFormatUnion {
	if js := f.OfJSONSchema; js != nil {
		return openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:        js.Name,
					Schema:      js.Schema,
					Strict:      js.Strict,
					Description: js.Description,
				},
			},
		}
	}
	if f.OfJSONObject != nil {
		return openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONObject: &shared.ResponseFormatJSONObjectParam{}}
	}
	if f.OfText != nil {
		return openai.ChatCompletionNewParamsResponseFormatUnion{OfText: &shared.ResponseFormatTextParam{}}
	}
	return openai.ChatCompletionNewParamsResponseFormatUnion{}
}

func responsesInputToChatMessages(input responses.ResponseNewParamsInputUnion) []openai.ChatCompletionMessageParamUnion {
	if input.OfString.Valid() {
		return []openai.ChatCompletionMessageParamUnion{
			openai.UserMessage(input.OfString.Value),
		}
	}
	if len(input.OfInputItemList) > 0 {
		return convertResponsesItemsToChatMessages(input.OfInputItemList)
	}
	return nil
}

// convertResponsesItemsToChatMessages walks the Responses input item list and
// produces a Chat Completions message sequence. Adjacent function_call items
// are coalesced into a single assistant message carrying multiple tool_calls,
// matching the canonical Chat Completions tool-use shape.
func convertResponsesItemsToChatMessages(items []responses.ResponseInputItemUnionParam) []openai.ChatCompletionMessageParamUnion {
	var (
		msgs        []openai.ChatCompletionMessageParamUnion
		pendingTool []openai.ChatCompletionMessageToolCallUnionParam
	)
	flushPendingTool := func() {
		if len(pendingTool) == 0 {
			return
		}
		assistant := openai.ChatCompletionAssistantMessageParam{ToolCalls: pendingTool}
		msgs = append(msgs, openai.ChatCompletionMessageParamUnion{OfAssistant: &assistant})
		pendingTool = nil
	}

	for _, item := range items {
		switch {
		case item.OfMessage != nil:
			flushPendingTool()
			if msg := convertEasyMessageToChat(item.OfMessage); msg != nil {
				msgs = append(msgs, *msg)
			}

		case item.OfInputMessage != nil:
			flushPendingTool()
			if msg := convertInputMessageParamToChat(item.OfInputMessage); msg != nil {
				msgs = append(msgs, *msg)
			}

		case item.OfFunctionCall != nil:
			fc := item.OfFunctionCall
			pendingTool = append(pendingTool, openai.ChatCompletionMessageToolCallUnionParam{
				OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
					ID: fc.CallID,
					Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
						Name:      joinToolName(fc.Namespace.Value, fc.Name),
						Arguments: fc.Arguments,
					},
				},
			})

		case item.OfFunctionCallOutput != nil:
			flushPendingTool()
			fco := item.OfFunctionCallOutput
			// A list with no text part is skipped rather than sent as an empty result.
			text, ok := functionCallOutputText(fco.Output)
			if !ok {
				continue
			}
			msgs = append(msgs, openai.ToolMessage(text, fco.CallID.Value))
		}
	}
	flushPendingTool()
	return msgs
}

func convertEasyMessageToChat(m *responses.EasyInputMessageParam) *openai.ChatCompletionMessageParamUnion {
	text := extractEasyMessageText(m)
	switch m.Role {
	case responses.EasyInputMessageRoleUser:
		msg := openai.UserMessage(text)
		return &msg
	case responses.EasyInputMessageRoleSystem, responses.EasyInputMessageRoleDeveloper:
		msg := openai.SystemMessage(text)
		return &msg
	case responses.EasyInputMessageRoleAssistant:
		msg := openai.AssistantMessage(text)
		return &msg
	}
	return nil
}

func convertInputMessageParamToChat(m *responses.ResponseInputItemMessageParam) *openai.ChatCompletionMessageParamUnion {
	text := extractContentListText(m.Content)
	switch m.Role {
	case "user":
		msg := openai.UserMessage(text)
		return &msg
	case "system", "developer":
		msg := openai.SystemMessage(text)
		return &msg
	case "assistant":
		msg := openai.AssistantMessage(text)
		return &msg
	}
	return nil
}

// convertResponsesToolsToChatCompletion translates Responses API function tools
// to ChatCompletion tool params. A namespace tool's functions become tools
// named joinToolName(namespace, name): Chat Completions has no namespaces, and
// Codex puts MCP tools in one. Built-in tools (file_search, web_search, etc.)
// are silently dropped — they are not supported via Chat Completions.
func convertResponsesToolsToChatCompletion(tools []responses.ToolUnionParam) []openai.ChatCompletionToolUnionParam {
	out := make([]openai.ChatCompletionToolUnionParam, 0, len(tools))
	for _, t := range tools {
		switch {
		case t.OfFunction != nil:
			out = append(out, chatCompletionTool(t.OfFunction.Name, t.OfFunction.Description, t.OfFunction.Parameters))
		case t.OfNamespace != nil:
			for _, inner := range t.OfNamespace.Tools {
				if fn := inner.OfFunction; fn != nil {
					out = append(out, chatCompletionTool(joinToolName(t.OfNamespace.Name, fn.Name), fn.Description, namespaceParams(fn.Parameters)))
				}
			}
		}
	}
	return out
}

func chatCompletionTool(name string, description param.Opt[string], parameters map[string]any) openai.ChatCompletionToolUnionParam {
	def := openai.FunctionDefinitionParam{
		Name:       name,
		Parameters: parameters,
	}
	if description.Valid() {
		def.Description = openai.String(description.Value)
	}
	return openai.ChatCompletionFunctionTool(def)
}

// ChatCompletionToResponsesResponse converts an openai.ChatCompletion to a
// responses.Response. Used by the ChatCompletionsResponsesBridge to return
// Chat Completions model responses in the Responses API wire format.
func ChatCompletionToResponsesResponse(completion *openai.ChatCompletion, names ToolNames) *responses.Response {
	var outputItems []responses.ResponseOutputItemUnion

	if len(completion.Choices) > 0 {
		choice := completion.Choices[0]
		msg := choice.Message

		var content []responses.ResponseOutputMessageContentUnion
		if msg.Content != "" {
			content = []responses.ResponseOutputMessageContentUnion{newOutputTextContent(msg.Content)}
		}
		outputItems = append(outputItems, newMessageItem(completion.ID, "completed", content))

		for _, tc := range msg.ToolCalls {
			namespace, name := names.split(tc.Function.Name)
			outputItems = append(outputItems, newFunctionCallItem(
				tc.ID, tc.ID, namespace, name, tc.Function.Arguments,
			))
		}
	}

	status := responses.ResponseStatus("completed")
	if len(completion.Choices) > 0 && completion.Choices[0].FinishReason == "length" {
		status = "incomplete"
	}

	return &responses.Response{
		ID:     completion.ID,
		Object: constant.Response("response"),
		Model:  completion.Model,
		Status: status,
		Output: outputItems,
		Usage:  responsesUsageOfChat(completion.Usage),
	}
}

// responsesUsageOfChat is u in the shape of the Responses API. Both count the
// cached tokens inside those of the prompt.
func responsesUsageOfChat(u openai.CompletionUsage) responses.ResponseUsage {
	return responses.ResponseUsage{
		InputTokens:  u.PromptTokens,
		OutputTokens: u.CompletionTokens,
		TotalTokens:  u.TotalTokens,
		InputTokensDetails: responses.ResponseUsageInputTokensDetails{
			CachedTokens:     u.PromptTokensDetails.CachedTokens,
			CacheWriteTokens: u.PromptTokensDetails.CacheWriteTokens,
		},
		OutputTokensDetails: responses.ResponseUsageOutputTokensDetails{
			ReasoningTokens: u.CompletionTokensDetails.ReasoningTokens,
		},
	}
}

// pendingChatToolCall accumulates a streaming tool_call across deltas.
type pendingChatToolCall struct {
	id          string
	name        string
	argsBuf     strings.Builder
	outputIndex int64
	announced   bool // whether response.output_item.added was emitted
	sent        int  // how many bytes of argsBuf were emitted as deltas
}

// ChatCompletionsStreamState holds inter-event state for translating a
// sequence of OpenAI ChatCompletionChunk events into Responses API stream events.
// Create one per stream with NewChatCompletionsStreamState.
type ChatCompletionsStreamState struct {
	CompletionID         string
	Model                string
	textBuf              strings.Builder
	toolCalls            map[int64]*pendingChatToolCall
	toolOrder            []int64
	seqNum               int64
	started              bool
	pendingCompletedResp *responses.Response // deferred until the usage chunk arrives
	usage                openai.CompletionUsage
	names                ToolNames
}

// NewChatCompletionsStreamState initializes state for a new stream.
func NewChatCompletionsStreamState(names ToolNames) *ChatCompletionsStreamState {
	return &ChatCompletionsStreamState{toolCalls: map[int64]*pendingChatToolCall{}, names: names}
}

func (s *ChatCompletionsStreamState) nextSeq() int64 {
	s.seqNum++
	return s.seqNum
}

func (s *ChatCompletionsStreamState) partialResponse() responses.Response {
	return responses.Response{
		ID:     s.CompletionID,
		Object: constant.Response("response"),
		Model:  s.Model,
		Status: "in_progress",
	}
}

func (s *ChatCompletionsStreamState) completedToolItems() []responses.ResponseOutputItemUnion {
	out := make([]responses.ResponseOutputItemUnion, 0, len(s.toolOrder))
	for _, idx := range s.toolOrder {
		t := s.toolCalls[idx]
		args := t.argsBuf.String()
		if args == "" {
			args = "{}"
		}
		namespace, name := s.names.split(t.name)
		out = append(out, newFunctionCallItem(t.id, t.id, namespace, name, args))
	}
	return out
}

// FlushPendingCompletion emits the deferred response.completed event with the
// usage the stream has sent. Must be called after the upstream stream
// ends to guarantee the terminal event is always sent even when the provider
// does not return a usage chunk (e.g. stream_options not supported).
func (s *ChatCompletionsStreamState) FlushPendingCompletion() *responses.ResponseStreamEventUnion {
	if s.pendingCompletedResp == nil {
		return nil
	}
	s.pendingCompletedResp.Usage = responsesUsageOfChat(s.usage)
	ev := responses.ResponseStreamEventUnion{
		Type:           "response.completed",
		SequenceNumber: s.nextSeq(),
		Response:       *s.pendingCompletedResp,
	}
	s.pendingCompletedResp = nil
	return &ev
}

// toolCallEvents reads one fragment of a tool call. The call becomes an output
// item as soon as its id and name are known, and its arguments follow as deltas.
func (s *ChatCompletionsStreamState) toolCallEvents(tc openai.ChatCompletionChunkChoiceDeltaToolCall) []responses.ResponseStreamEventUnion {
	t, ok := s.toolCalls[tc.Index]
	if !ok {
		t = &pendingChatToolCall{outputIndex: int64(len(s.toolOrder) + 1)}
		s.toolCalls[tc.Index] = t
		s.toolOrder = append(s.toolOrder, tc.Index)
	}
	if tc.ID != "" {
		t.id = tc.ID
	}
	if tc.Function.Name != "" {
		t.name = tc.Function.Name
	}
	t.argsBuf.WriteString(tc.Function.Arguments)
	if t.id == "" || t.name == "" {
		return nil
	}

	var events []responses.ResponseStreamEventUnion
	if !t.announced {
		t.announced = true
		namespace, name := s.names.split(t.name)
		events = append(events, responses.ResponseStreamEventUnion{
			Type:           "response.output_item.added",
			SequenceNumber: s.nextSeq(),
			OutputIndex:    t.outputIndex,
			Item:           newInProgressFunctionCallItem(t.id, t.id, namespace, name),
		})
	}
	if unsent := t.argsBuf.String()[t.sent:]; unsent != "" {
		t.sent += len(unsent)
		events = append(events, responses.ResponseStreamEventUnion{
			Type:           "response.function_call_arguments.delta",
			SequenceNumber: s.nextSeq(),
			ItemID:         t.id,
			OutputIndex:    t.outputIndex,
			Delta:          unsent,
		})
	}
	return events
}

// finishEvents builds the terminal pre-completion events on FinishReason and
// stores the pending completed response for deferred emission by FlushPendingCompletion.
// response.completed itself is NOT included — it is deferred until usage is available.
func (s *ChatCompletionsStreamState) finishEvents(finishReason string) []responses.ResponseStreamEventUnion {
	fullText := s.textBuf.String()
	toolItems := s.completedToolItems()
	status := responses.ResponseStatus("completed")
	if finishReason == "length" {
		status = "incomplete"
	}
	var content []responses.ResponseOutputMessageContentUnion
	if fullText != "" {
		content = []responses.ResponseOutputMessageContentUnion{newOutputTextContent(fullText)}
	}
	completedMsg := newMessageItem(s.CompletionID, "completed", content)
	output := append([]responses.ResponseOutputItemUnion{completedMsg}, toolItems...)
	s.pendingCompletedResp = &responses.Response{
		ID:     s.CompletionID,
		Object: constant.Response("response"),
		Model:  s.Model,
		Status: status,
		Output: output,
	}
	events := []responses.ResponseStreamEventUnion{
		{
			Type:           "response.output_text.done",
			SequenceNumber: s.nextSeq(),
			ItemID:         s.CompletionID,
			OutputIndex:    0,
			ContentIndex:   0,
			Text:           fullText,
		},
		{
			Type:           "response.content_part.done",
			SequenceNumber: s.nextSeq(),
			ItemID:         s.CompletionID,
			OutputIndex:    0,
			ContentIndex:   0,
		},
		{
			Type:           "response.output_item.done",
			SequenceNumber: s.nextSeq(),
			OutputIndex:    0,
			Item:           completedMsg,
		},
	}
	// Clients such as Codex collect calls from output_item.done and ignore the
	// output of response.completed.
	for i, item := range toolItems {
		t := s.toolCalls[s.toolOrder[i]]
		idx := t.outputIndex
		call := item.AsFunctionCall()
		if !t.announced {
			events = append(events, responses.ResponseStreamEventUnion{Type: "response.output_item.added", SequenceNumber: s.nextSeq(), OutputIndex: idx, Item: item})
		}
		events = append(events,
			responses.ResponseStreamEventUnion{Type: "response.function_call_arguments.done", SequenceNumber: s.nextSeq(), ItemID: call.ID, OutputIndex: idx, Arguments: call.Arguments},
			responses.ResponseStreamEventUnion{Type: "response.output_item.done", SequenceNumber: s.nextSeq(), OutputIndex: idx, Item: item},
		)
	}
	return events
}

// ChatCompletionChunkToResponsesEvents translates one OpenAI ChatCompletionChunk
// into zero or more Responses API stream events. The caller must process chunks
// in order; state carries context across chunks within the same stream.
//
// Each tool call is its own output item, and is in the terminal
// response.completed event again, matching the non-streaming bridge's output shape.
func ChatCompletionChunkToResponsesEvents(chunk openai.ChatCompletionChunk, s *ChatCompletionsStreamState) []responses.ResponseStreamEventUnion {
	var events []responses.ResponseStreamEventUnion

	if !s.started && chunk.ID != "" {
		s.CompletionID = chunk.ID
		s.Model = chunk.Model
		s.started = true
		r := s.partialResponse()
		msgItem := newMessageItem(s.CompletionID, "in_progress", nil)
		events = append(events,
			responses.ResponseStreamEventUnion{Type: "response.created", SequenceNumber: s.nextSeq(), Response: r},
			responses.ResponseStreamEventUnion{Type: "response.in_progress", SequenceNumber: s.nextSeq(), Response: r},
			responses.ResponseStreamEventUnion{
				Type:           "response.output_item.added",
				SequenceNumber: s.nextSeq(),
				OutputIndex:    0,
				Item:           msgItem,
			},
			responses.ResponseStreamEventUnion{
				Type:           "response.content_part.added",
				SequenceNumber: s.nextSeq(),
				ItemID:         s.CompletionID,
				OutputIndex:    0,
				ContentIndex:   0,
			},
		)
	}

	for _, choice := range chunk.Choices {
		// Accumulate text deltas and stream them through.
		if choice.Delta.Content != "" {
			s.textBuf.WriteString(choice.Delta.Content)
			events = append(events, responses.ResponseStreamEventUnion{
				Type:           "response.output_text.delta",
				SequenceNumber: s.nextSeq(),
				ItemID:         s.CompletionID,
				OutputIndex:    0,
				ContentIndex:   0,
				Delta:          choice.Delta.Content,
			})
		}

		for _, tc := range choice.Delta.ToolCalls {
			events = append(events, s.toolCallEvents(tc)...)
		}

		if choice.FinishReason != "" {
			events = append(events, s.finishEvents(choice.FinishReason)...)
		}
	}

	// OpenAI ends with a chunk of usage alone. A provider that sends usage with
	// its choices may send more, so its response.completed waits for the end.
	s.usage = inferencegw.LargestUsage(s.usage, chunk.Usage)
	if len(chunk.Choices) == 0 && chunk.Usage.TotalTokens > 0 {
		if ev := s.FlushPendingCompletion(); ev != nil {
			events = append(events, *ev)
		}
	}

	return events
}

// namespaceParams returns a namespaced function's JSON schema, or nil when it
// is not an object.
func namespaceParams(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}
