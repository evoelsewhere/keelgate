package gemini

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// chatRequest is what the gateway sends of a Chat Completions request.
type chatRequest struct {
	Model               string          `json:"model"`
	Stream              bool            `json:"stream"`
	Messages            []chatMessage   `json:"messages"`
	Tools               []chatTool      `json:"tools"`
	ToolChoice          json.RawMessage `json:"tool_choice"`
	MaxTokens           *int64          `json:"max_tokens"`
	MaxCompletionTokens *int64          `json:"max_completion_tokens"`
	Temperature         *float64        `json:"temperature"`
	TopP                *float64        `json:"top_p"`
	Seed                *int64          `json:"seed"`
	Stop                json.RawMessage `json:"stop"`
	ReasoningEffort     string          `json:"reasoning_effort"`
	ResponseFormat      *struct {
		Type       string `json:"type"`
		JSONSchema struct {
			Schema json.RawMessage `json:"schema"`
		} `json:"json_schema"`
	} `json:"response_format"`
}

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"tool_call_id"`
	ToolCalls  []chatToolCall  `json:"tool_calls"`
}

type chatToolCall struct {
	Index    *int             `json:"index,omitempty"`
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatFunctionCall `json:"function"`
}

type chatFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatTool struct {
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

// chatPart is one part of a message's content.
type chatPart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL struct {
		URL string `json:"url"`
	} `json:"image_url"`
}

type generateRequest struct {
	Contents          []content         `json:"contents"`
	SystemInstruction *content          `json:"systemInstruction,omitempty"`
	Tools             []toolSet         `json:"tools,omitempty"`
	ToolConfig        *toolConfig       `json:"toolConfig,omitempty"`
	GenerationConfig  *generationConfig `json:"generationConfig,omitempty"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type part struct {
	Text             string            `json:"text,omitempty"`
	Thought          bool              `json:"thought,omitempty"`
	ThoughtSignature string            `json:"thoughtSignature,omitempty"`
	InlineData       *inlineData       `json:"inlineData,omitempty"`
	FunctionCall     *functionCall     `json:"functionCall,omitempty"`
	FunctionResponse *functionResponse `json:"functionResponse,omitempty"`
}

type inlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type functionCall struct {
	ID   string         `json:"id,omitempty"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type functionResponse struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type toolSet struct {
	FunctionDeclarations []functionDeclaration `json:"functionDeclarations"`
}

type functionDeclaration struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type toolConfig struct {
	FunctionCallingConfig struct {
		Mode                 string   `json:"mode"`
		AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
	} `json:"functionCallingConfig"`
}

type generationConfig struct {
	MaxOutputTokens  *int64          `json:"maxOutputTokens,omitempty"`
	Temperature      *float64        `json:"temperature,omitempty"`
	TopP             *float64        `json:"topP,omitempty"`
	Seed             *int64          `json:"seed,omitempty"`
	StopSequences    []string        `json:"stopSequences,omitempty"`
	ResponseMimeType string          `json:"responseMimeType,omitempty"`
	ResponseSchema   map[string]any  `json:"responseSchema,omitempty"`
	ThinkingConfig   *thinkingConfig `json:"thinkingConfig,omitempty"`
}

type thinkingConfig struct {
	IncludeThoughts bool   `json:"includeThoughts,omitempty"`
	ThinkingLevel   string `json:"thinkingLevel,omitempty"`
	ThinkingBudget  *int64 `json:"thinkingBudget,omitempty"`
}

var (
	errImage     = errors.New("an image must be a base64 data URL")
	errArguments = errors.New("the arguments of a tool call must be a JSON object")
	errContent   = errors.New("the content of a message is not valid")
)

// unsigned stands in for the signature of a call that Gemini did not make.
const unsigned = "skip_thought_signature_validator"

// signatureMark parts the id of a call from the signature Gemini gave it.
const signatureMark = "~ts~"

// toGenerate translates a Chat Completions request.
func toGenerate(req *chatRequest) (*generateRequest, error) {
	out := &generateRequest{Tools: declarations(req.Tools), ToolConfig: toolChoice(req.ToolChoice)}
	var system []part
	names := map[string]string{}
	for _, m := range req.Messages {
		parts, err := partsOf(m.Content)
		if err != nil {
			return nil, err
		}
		switch m.Role {
		case "system", "developer":
			system = append(system, parts...)
			continue
		case "assistant":
			calls, err := callParts(m.ToolCalls, names, generation(req.Model) >= 300)
			if err != nil {
				return nil, err
			}
			out.push("model", append(parts, calls...))
		case "tool":
			id, _, _ := strings.Cut(m.ToolCallID, signatureMark)
			out.push("user", []part{{FunctionResponse: &functionResponse{
				ID: ownID(id), Name: names[m.ToolCallID], Response: map[string]any{"output": textOf(parts)},
			}}})
		default:
			out.push("user", parts)
		}
	}
	if len(system) > 0 {
		out.SystemInstruction = &content{Parts: system}
	}
	// The API wants a conversation to open with the user.
	if len(out.Contents) == 0 || out.Contents[0].Role != "user" {
		out.Contents = slices.Insert(out.Contents, 0, content{Role: "user", Parts: []part{{Text: "(continue)"}}})
	}
	out.GenerationConfig = configOf(req)
	return out, nil
}

// push adds parts to the last turn when it has role: turns must alternate.
func (g *generateRequest) push(role string, parts []part) {
	if len(parts) == 0 {
		return
	}
	if n := len(g.Contents); n > 0 && g.Contents[n-1].Role == role {
		g.Contents[n-1].Parts = append(g.Contents[n-1].Parts, parts...)
		return
	}
	g.Contents = append(g.Contents, content{Role: role, Parts: parts})
}

func partsOf(raw json.RawMessage) ([]part, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text == "" {
			return nil, nil
		}
		return []part{{Text: text}}, nil
	}
	var in []chatPart
	if json.Unmarshal(raw, &in) != nil {
		return nil, errContent
	}
	var out []part
	for _, p := range in {
		switch p.Type {
		case "text":
			if p.Text != "" {
				out = append(out, part{Text: p.Text})
			}
		case "image_url":
			// The gateway fetches no address that a caller names.
			mime, data, ok := strings.Cut(strings.TrimPrefix(p.ImageURL.URL, "data:"), ";base64,")
			if !ok || !strings.HasPrefix(p.ImageURL.URL, "data:") {
				return nil, errImage
			}
			out = append(out, part{InlineData: &inlineData{MimeType: mime, Data: data}})
		}
	}
	return out, nil
}

func textOf(parts []part) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// callParts gives back the calls of an assistant, with the signature their id carries.
func callParts(calls []chatToolCall, names map[string]string, wantsSignature bool) ([]part, error) {
	var out []part
	signed := slices.ContainsFunc(calls, func(c chatToolCall) bool { return strings.Contains(c.ID, signatureMark) })
	for i, c := range calls {
		names[c.ID] = c.Function.Name
		args := map[string]any{}
		if strings.TrimSpace(c.Function.Arguments) != "" && json.Unmarshal([]byte(c.Function.Arguments), &args) != nil {
			return nil, errArguments
		}
		id, signature, _ := strings.Cut(c.ID, signatureMark)
		// The first call of a turn needs one. A turn that Gemini made has it.
		if signature == "" && i == 0 && wantsSignature && !signed {
			signature = unsigned
		}
		out = append(out, part{
			FunctionCall: &functionCall{ID: ownID(id), Name: c.Function.Name, Args: args}, ThoughtSignature: signature,
		})
	}
	return out, nil
}

// madeID starts the id of a call that came without one.
const madeID = "call_gw_"

// ownID is an id as Gemini gave it, "" for one the gateway made.
func ownID(id string) string {
	if strings.HasPrefix(id, madeID) {
		return ""
	}
	return id
}

// refusedKeys are the JSON Schema keys a function declaration must not have.
var refusedKeys = []string{
	"discriminator", "const", "exclusiveMinimum", "exclusiveMaximum", "additionalProperties",
	"$schema", "$id", "$ref", "$defs", "definitions", "contentEncoding", "contentMediaType",
}

func declarations(tools []chatTool) []toolSet {
	var out []functionDeclaration
	for _, t := range tools {
		if t.Function.Name == "" {
			continue
		}
		out = append(out, functionDeclaration{
			Name: t.Function.Name, Description: t.Function.Description, Parameters: cleanSchema(t.Function.Parameters, t.Function.Parameters, 0),
		})
	}
	if out == nil {
		return nil
	}
	return []toolSet{{FunctionDeclarations: out}}
}

// maxSchemaDepth bounds a schema that refers to itself.
const maxSchemaDepth = 32

// cleanSchema is schema in the subset the API takes: references are resolved in
// root, a constant is an enum of one, and a type that may be null is nullable.
func cleanSchema(schema, root map[string]any, depth int) map[string]any {
	if len(schema) == 0 || depth > maxSchemaDepth {
		return nil
	}
	if ref, ok := schema["$ref"].(string); ok {
		if target := resolve(root, ref); target != nil {
			return cleanSchema(target, root, depth+1)
		}
	}
	out := map[string]any{}
	for key, value := range schema {
		switch key {
		case "properties":
			out[key] = cleanFields(value, root, depth)
		case "type":
			setType(out, value)
		case "const":
			if text, ok := value.(string); ok {
				out["enum"], out["type"] = []any{text}, "string"
			}
		case "oneOf", "allOf":
			out["anyOf"] = cleanValue(value, root, depth)
		default:
			if !slices.Contains(refusedKeys, key) {
				out[key] = cleanValue(value, root, depth)
			}
		}
	}
	return out
}

func cleanFields(value any, root map[string]any, depth int) map[string]any {
	out := map[string]any{}
	in, _ := value.(map[string]any)
	for name, field := range in {
		out[name] = map[string]any{}
		if f, ok := field.(map[string]any); ok {
			if clean := cleanSchema(f, root, depth+1); clean != nil {
				out[name] = clean
			}
		}
	}
	return out
}

// setType sets the type of a schema. Of a list it takes the first, and null
// makes it nullable.
func setType(out map[string]any, value any) {
	types, ok := value.([]any)
	if !ok {
		out["type"] = value
		return
	}
	for _, t := range types {
		if t == "null" {
			out["nullable"] = true
		} else if out["type"] == nil {
			out["type"] = t
		}
	}
}

func cleanValue(value any, root map[string]any, depth int) any {
	switch v := value.(type) {
	case map[string]any:
		return cleanSchema(v, root, depth+1)
	case []any:
		out := make([]any, 0, len(v))
		for _, item := range v {
			out = append(out, cleanValue(item, root, depth))
		}
		return out
	}
	return value
}

func resolve(root map[string]any, ref string) map[string]any {
	path, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil
	}
	at := root
	for step := range strings.SplitSeq(path, "/") {
		at, _ = at[step].(map[string]any)
	}
	return at
}

func toolChoice(raw json.RawMessage) *toolConfig {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	out := &toolConfig{}
	mode := ""
	if json.Unmarshal(raw, &mode) == nil {
		names := map[string]string{"auto": "AUTO", "none": "NONE", "required": "ANY"}
		if out.FunctionCallingConfig.Mode = names[mode]; out.FunctionCallingConfig.Mode == "" {
			return nil
		}
		return out
	}
	var one chatTool
	if json.Unmarshal(raw, &one) != nil || one.Function.Name == "" {
		return nil
	}
	out.FunctionCallingConfig.Mode = "ANY"
	out.FunctionCallingConfig.AllowedFunctionNames = []string{one.Function.Name}
	return out
}

func configOf(req *chatRequest) *generationConfig {
	out := &generationConfig{
		MaxOutputTokens: req.MaxCompletionTokens, Temperature: req.Temperature, TopP: req.TopP, Seed: req.Seed,
		ThinkingConfig: thinking(req.Model, req.ReasoningEffort),
	}
	if out.MaxOutputTokens == nil {
		out.MaxOutputTokens = req.MaxTokens
	}
	var stop string
	if json.Unmarshal(req.Stop, &stop) == nil && stop != "" {
		out.StopSequences = []string{stop}
	} else {
		_ = json.Unmarshal(req.Stop, &out.StopSequences)
	}
	if f := req.ResponseFormat; f != nil && (f.Type == "json_object" || f.Type == "json_schema") {
		out.ResponseMimeType = "application/json"
		var schema map[string]any
		if json.Unmarshal(f.JSONSchema.Schema, &schema) == nil {
			out.ResponseSchema = cleanSchema(schema, schema, 0)
		}
	}
	return out
}

var versionRE = regexp.MustCompile(`^gemini-(\d+)(?:\.(\d+))?`)

// generation is the version of a Gemini model times 100, 0 for another name.
func generation(model string) int {
	m := versionRE.FindStringSubmatch(strings.TrimPrefix(model, "models/"))
	if m == nil {
		return 0
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major*100 + minor
}

// thinking asks for the thoughts of a model that thinks. Gemini 3 takes a level,
// of which every model has low and high, and Gemini 2.5 a number of tokens.
func thinking(model, effort string) *thinkingConfig {
	version := generation(model)
	if version < 205 {
		return nil
	}
	out := &thinkingConfig{IncludeThoughts: true}
	if version >= 300 {
		switch effort {
		case "minimal", "low":
			out.ThinkingLevel = "low"
		case "medium", "high", "xhigh", "max":
			out.ThinkingLevel = "high"
		}
		return out
	}
	budgets := map[string]int64{"minimal": 512, "low": 2048, "medium": 8192, "high": 16384, "xhigh": 24576, "max": 24576}
	if budget, ok := budgets[effort]; ok {
		out.ThinkingBudget = &budget
	}
	return out
}
