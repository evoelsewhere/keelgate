package triggers

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/egressgateway"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/messagehook"
	slackclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/slack"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// A trigger whose target is a message: what it says, where it sends it, and what came of it. It starts no run and
// calls no model.

// The channels of a message.
const (
	MessageSlack   = "slack"
	MessageWebhook = "webhook"
)

const (
	// messageWindow is how long the same thing is said once.
	messageWindow = time.Hour
	// messageTimeout bounds one attempt to send.
	messageTimeout = 30 * time.Second
	// maxMessageRunes bounds the text that goes out.
	maxMessageRunes = 3000
	// slackPostTool is the tool that lets an agent post with a Slack integration. Its scope is what a person needs to
	// have a trigger post with it.
	slackPostTool = "conversations_add_message"
)

// slackChannelPattern is a channel, a private channel or a direct message.
var slackChannelPattern = regexp.MustCompile(`^[CDG][A-Z0-9]{2,30}$`)

// MessageTarget is where a message trigger sends. The address and its signing key are sealed and never read back.
type MessageTarget struct {
	Channel string `json:"channel"`
	// Integration and SlackChannel are set for Slack: the integration's name and the id of the channel.
	Integration  string `json:"integration,omitempty"`
	SlackChannel string `json:"slack_channel,omitempty"`
	// URLHost is the host of a web address, all of it that is shown.
	URLHost string `json:"url_host,omitempty"`
	// SigningKey checks the signature of a message. It is only in the answer to the request that set the address.
	SigningKey string `json:"signing_key,omitempty"`
	// sealed is the encrypted hookSecret.
	sealed string
}

// MessageRequest sets where a message goes. URL is write-only.
type MessageRequest struct {
	Channel      string `json:"channel"`
	Integration  string `json:"integration,omitempty"`
	SlackChannel string `json:"slack_channel,omitempty"`
	URL          string `json:"url,omitempty"`
}

// hookSecret is what is sealed of a web address.
type hookSecret struct {
	URL string `json:"url"`
	Key string `json:"key"`
}

var (
	errMessageKind     = fmt.Errorf("%w: only webhook and event triggers can send a message", ErrValidation)
	errMessageMissing  = fmt.Errorf("%w: message is required when target_kind is %q", ErrValidation, TargetKindMessage)
	errMessageOnly     = fmt.Errorf("%w: message applies only when target_kind is %q", ErrValidation, TargetKindMessage)
	errMessageRetarget = fmt.Errorf("%w: a trigger cannot change between a message and an agent; create a new one", ErrValidation)
	errMessageNoAgent  = fmt.Errorf("%w: a trigger that sends a message starts no agent, so agent_type_id, routing and run_again_on_loss do not apply", ErrValidation)
	// ErrMessagePerson refuses anyone but a person who sets or changes where a message goes or what it says.
	ErrMessagePerson = errors.New("only a person can set or change where a trigger's message goes and what it says")
)

// validateMessageRequest checks the target of a message without looking anything up.
func validateMessageRequest(m MessageRequest) error {
	switch m.Channel {
	case MessageSlack:
		switch {
		case m.URL != "":
			return fmt.Errorf("%w: message.url applies to the channel %q only", ErrValidation, MessageWebhook)
		case strings.TrimSpace(m.Integration) == "":
			return fmt.Errorf("%w: message.integration names the Slack integration to post with", ErrValidation)
		case !slackChannelPattern.MatchString(m.SlackChannel):
			return fmt.Errorf("%w: message.slack_channel must be a channel id such as C0123ABCD", ErrValidation)
		}
	case MessageWebhook:
		if m.Integration != "" || m.SlackChannel != "" {
			return fmt.Errorf("%w: message.integration and message.slack_channel apply to the channel %q only", ErrValidation, MessageSlack)
		}
		if _, err := messagehook.ParseAddress(m.URL); err != nil {
			return fmt.Errorf("%w: message.url: %w", ErrValidation, err)
		}
	default:
		return fmt.Errorf("%w: message.channel must be %q or %q", ErrValidation, MessageSlack, MessageWebhook)
	}
	return nil
}

// validateMessageCreate checks a create request's target when it is a message, and that nothing of a message is set
// when it is not.
func validateMessageCreate(req CreateTriggerRequest) error {
	if req.TargetKind != TargetKindMessage {
		if req.Message != nil {
			return errMessageOnly
		}
		return nil
	}
	switch {
	case req.Kind != KindWebhook && req.Kind != KindEvent:
		return errMessageKind
	case req.Message == nil:
		return errMessageMissing
	case req.AgentTypeID != "" || req.Routing != nil || (req.RunAgainOnLoss != nil && *req.RunAgainOnLoss):
		return errMessageNoAgent
	}
	return validateMessageRequest(*req.Message)
}

// messageTargets turns requests into stored targets, for the trigger lifecycle.
type messageTargets struct {
	cipher       *secretCipher
	integrations integrationLookup
}

// WithMessages lets triggers send messages through the tenant's integrations. cipher seals web addresses.
func (s *TriggerService) WithMessages(cipher *secretCipher, integrations IntegrationRegistry) *TriggerService {
	s.messages = messageTargets{cipher: cipher, integrations: integrations}
	return s
}

// slackIntegration finds a Slack integration that can post.
func slackIntegration(lookup integrationLookup, tenantID, name string) (registeredIntegration, bool) {
	if lookup == nil {
		return registeredIntegration{}, false
	}
	entry, ok := lookup.get(tenantID, name)
	return entry, ok && entry.Provider == ProviderSlack && entry.Connection != ""
}

// postScope is the scope that posting with the integration takes.
func postScope(e registeredIntegration) string {
	return "mcp:" + cmp.Or(e.MCPServer, e.Name) + ":" + slackPostTool + ":use"
}

// resolve returns the target to store for a valid request.
func (m messageTargets) resolve(tenantID string, req MessageRequest) (*MessageTarget, error) {
	if req.Channel == MessageSlack {
		name := strings.TrimSpace(req.Integration)
		if _, ok := slackIntegration(m.integrations, tenantID, name); !ok {
			return nil, fmt.Errorf("%w: there is no Slack integration %q with a connection", ErrValidation, name)
		}
		return &MessageTarget{Channel: MessageSlack, Integration: name, SlackChannel: req.SlackChannel}, nil
	}
	u, err := messagehook.ParseAddress(req.URL)
	if err != nil {
		return nil, fmt.Errorf("%w: message.url: %w", ErrValidation, err)
	}
	key, err := generateSecret()
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(hookSecret{URL: req.URL, Key: key})
	if err != nil {
		return nil, fmt.Errorf("encode the address: %w", err)
	}
	sealed, err := m.cipher.encrypt(string(plain))
	if err != nil {
		return nil, fmt.Errorf("seal the address: %w", err)
	}
	return &MessageTarget{Channel: MessageWebhook, URLHost: u.Host, SigningKey: key, sealed: sealed}, nil
}

// requireMessagePerson refuses an agent, and a person's delegation to one: an address is a way out for data.
func requireMessagePerson(ctx context.Context, claims *token.PlatformClaims) error {
	if claims != nil && callerOf(ctx).Delegation == "" && policy.DelegationFromContext(ctx) == nil &&
		(claims.Keelgate.PrincipalType == token.PrincipalTypeHuman || claims.Keelgate.PrincipalType == token.PrincipalTypePAT) {
		return nil
	}
	return ErrMessagePerson
}

// authorizeMessage checks that the caller is a person who may post where the target sends.
func (s *TriggerService) authorizeMessage(ctx context.Context, tenantID string, claims *token.PlatformClaims, m *MessageTarget) error {
	if err := requireMessagePerson(ctx, claims); err != nil {
		return err
	}
	if m == nil || m.Channel != MessageSlack {
		return nil
	}
	entry, ok := slackIntegration(s.messages.integrations, tenantID, m.Integration)
	if !ok {
		// The name stands for itself, so that a person with the right can still edit or repair the trigger.
		entry = registeredIntegration{Name: m.Integration}
	}
	return s.authorizeCaller(ctx, claims, []string{postScope(entry)})
}

// applyMessageUpdate checks and applies an edit of a message trigger, and refuses a message on any other. edits says
// that the request changes what is sent or when.
func (s *TriggerService) applyMessageUpdate(ctx context.Context, t *Trigger, claims *token.PlatformClaims, req UpdateTriggerRequest, edits bool) error {
	if t.TargetKind != TargetKindMessage {
		if req.Message != nil {
			return errMessageOnly
		}
		return nil
	}
	if req.RunAgainOnLoss != nil && *req.RunAgainOnLoss {
		return errMessageNoAgent
	}
	if !edits && req.Message == nil {
		return nil
	}
	if err := s.authorizeMessage(ctx, t.TenantID, claims, t.Message); err != nil {
		return err
	}
	if req.Message == nil {
		return nil
	}
	if err := validateMessageRequest(*req.Message); err != nil {
		return err
	}
	target, err := s.messages.resolve(t.TenantID, *req.Message)
	if err != nil {
		return err
	}
	if err := s.authorizeMessage(ctx, t.TenantID, claims, target); err != nil {
		return err
	}
	t.Message = target
	return nil
}

// checkMessageRetarget checks an edit of the target of a trigger that sends a message, or would.
func checkMessageRetarget(stored, kind string, req UpdateTriggerRequest) error {
	switch {
	case kind != stored:
		return errMessageRetarget
	case req.AgentTypeID != nil:
		return errMessageNoAgent
	}
	return nil
}

// ─── What a message says ──────────────────────────────────────────────────────

// outgoingMessage is a message of one delivery.
type outgoingMessage struct {
	Text string
	// Event, Object and Link name what it is about.
	Event, Object, Link string
	// key is what the same thing is told apart by, for a trigger.
	key string
}

// titledProviders name their things by a title of their own. Elsewhere a title can be the text itself.
var titledProviders = []string{ProviderGitHub, ProviderGitLab, ProviderPlane, ProviderAtlassian}

// composeMessage makes the message of a queued fire. provider is the provider of a webhook trigger's source.
func composeMessage(t Trigger, fields map[string]string, provider, consoleURL string) outgoingMessage {
	m := outgoingMessage{Event: t.EventType}
	var said, about string
	if t.Kind == KindEvent {
		said, about = describeEvent(&m, fields[eventDocField], consoleURL)
	} else {
		said, about = describeDelivery(&m, fields, provider)
	}
	escape := func(s string) string { return s }
	if t.Message != nil && t.Message.Channel == MessageSlack {
		escape = slackEscaper.Replace
	}
	if strings.TrimSpace(t.PromptTemplate) == "" {
		m.Text = escape(said)
	} else {
		escaped := make(map[string]string, len(fields))
		for k, v := range fields {
			escaped[k] = escape(v)
		}
		m.Text = strings.TrimSpace(renderTemplate(t.PromptTemplate, escaped))
	}
	// The link comes last and whole. A text that is cut must not lose it.
	link := ""
	if m.Link != "" && !strings.Contains(m.Text, m.Link) && !strings.Contains(m.Text, escape(m.Link)) {
		link = "\n" + escape(m.Link)
	}
	m.Text = clampRunes(m.Text, maxMessageRunes-len([]rune(link))) + link
	if about == "" {
		// Nothing tells what it is about, so the text does.
		about = m.Text
	}
	sum := sha256.Sum256([]byte(t.EventType + "\n" + about))
	m.key = hex.EncodeToString(sum[:])
	return m
}

// slackEscaper takes from a value what Slack reads as markup, such as a call to everyone in the channel or a link that
// shows another address.
var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// describeDelivery describes a webhook delivery by its summary: the name, the title and the link. It never uses the
// quote, which is a comment or a body.
func describeDelivery(m *outgoingMessage, fields map[string]string, provider string) (said, about string) {
	links := linksFromFields(fields).sources
	i := slices.IndexFunc(links, func(l agentsclient.RunSource) bool { return l.Object != nil && l.Object.Linkable })
	if i >= 0 {
		m.Object, m.Link, about = links[i].Label, links[i].URL, links[i].Object.Key
	}
	verb := ""
	if e := eventFromFields(fields); e != nil {
		m.Object, m.Link, verb = e.Object.Label, cmp.Or(e.Object.URL, m.Link), e.Verb
		about = cmp.Or(about, e.Object.URL, e.Object.Label)
		said = capitalized(e.Object.Label)
		if slices.Contains(titledProviders, provider) && e.Preview != nil && e.Preview.Title != "" {
			said += ": " + e.Preview.Title
		}
	}
	if !agentsclient.ValidEventLink(m.Link) {
		m.Link = ""
	}
	var alert alertSaid
	if json.Unmarshal([]byte(fields[alertSaidField]), &alert) == nil {
		said, about = cmp.Or(alert.Text, said), cmp.Or(alert.About, about)
	}
	if about != "" {
		about = verb + "\n" + about
	}
	return cmp.Or(said, capitalized(m.Object), "An event arrived: "+m.Event), about
}

// alertSaid is an alert as a message names it. Its link is often the page of the
// rule, which many alerts share, so the link does not say which one it is.
type alertSaid struct {
	Text  string `json:"text"`
	About string `json:"about"`
}

func (s alertSaid) encode() string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

// sayAlert describes the alert of a payload. A message about several alerts, in
// the format of Alertmanager and Grafana, is about those that are in its state:
// another one that joins them, or one that fires again, is something new to say.
func sayAlert(a integrations.Alert, doc any) alertSaid {
	var about []string
	alerts, _ := resolveNode(doc, "alerts").([]any)
	for _, one := range alerts {
		if labels := resolveNode(one, "labels"); labels != nil && resolvePath(one, "status") == a.Status {
			about = append(about, encodeJSON([]any{labels, resolvePath(one, "startsAt")}))
		}
	}
	slices.Sort(about)
	count := len(about)
	if count == 0 {
		about, count = []string{a.StartedAt}, a.Count
	}
	left, _ := strconv.Atoi(resolvePath(doc, "truncatedAlerts"))
	about = append(about, a.Status, a.Key, strconv.Itoa(left))

	var facts []string
	if !strings.Contains(a.Title, a.Resource) {
		facts = append(facts, a.Resource)
	}
	if count > 1 {
		facts = append(facts, strconv.Itoa(count)+" alerts")
	}
	text := capitalized(a.Status) + ": " + a.Title
	if len(facts) > 0 {
		text += " (" + strings.Join(facts, ", ") + ")"
	}
	sum := sha256.Sum256([]byte(strings.Join(about, "\n")))
	return alertSaid{Text: text, About: hex.EncodeToString(sum[:])}
}

// describeEvent describes a platform event: what happened, to what, and its page in the console.
func describeEvent(m *outgoingMessage, envelope, consoleURL string) (said, about string) {
	var head struct {
		eventHead
		Subject string `json:"subject"`
		Data    struct {
			Entity struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				Agent       string `json:"agent"`
				Error       string `json:"error"`
				TriggerID   string `json:"trigger_id"`
				TriggerName string `json:"trigger_name"`
				DeliveryID  string `json:"delivery_id"`
				Scope       string `json:"scope"`
				Window      string `json:"window"`
				Level       int    `json:"level"`
			} `json:"entity"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(envelope), &head) != nil {
		return "An event arrived: " + m.Event, ""
	}
	entity := head.Data.Entity
	about, m.Object = head.Subject, cmp.Or(entity.Name, head.Subject)
	parts := strings.Split(strings.TrimSuffix(m.Event, ".v1"), ".")
	if len(parts) < 2 {
		return "An event arrived: " + m.Event, about
	}
	kind, action := parts[len(parts)-2], parts[len(parts)-1]
	switch kind {
	case "run":
		m.Object = "run " + entity.ID[:min(len(entity.ID), 8)]
		m.Link = consolePage(consoleURL, "/agents/"+url.PathEscape(entity.Agent)+"/runs/"+url.PathEscape(entity.ID))
		said = fmt.Sprintf(cmp.Or(runEventWords[action], "A run of %s: "+words(action)), entity.Agent)
		if entity.Error != "" {
			said += " (" + words(entity.Error) + ")"
		}
	case "delivery":
		// Each failed delivery is one of its own. The trigger that fails is the thing.
		about, m.Object = "triggers/"+entity.TriggerID, entity.TriggerName
		m.Link = consolePage(consoleURL, "/triggers?tab=deliveries&delivery="+url.QueryEscape(entity.DeliveryID))
		said = "Trigger " + cmp.Or(entity.TriggerName, entity.TriggerID) + " could not start its run"
	case "trigger":
		m.Link = consolePage(consoleURL, "/triggers?trigger="+url.QueryEscape(entity.ID))
		said = "Trigger " + entity.Name + " was " + words(action)
		if action == "autopaused" {
			said = "Trigger " + entity.Name + " paused itself after repeated failures"
		}
	case "budget":
		// 80 percent and used up are two things to say, also within the hour.
		about = fmt.Sprintf("%s/%s/%d", head.Subject, entity.Window, entity.Level)
		m.Link = consolePage(consoleURL, "/model-gateway/budgets")
		whose := "A " + entity.Window + " budget"
		if entity.Scope == "tenant" {
			whose = "The organization's " + entity.Window + " budget"
		}
		said = whose + " is used up"
		if action == "threshold_crossed" {
			said = fmt.Sprintf("%s reached %d%%", whose, entity.Level)
		}
	default:
		m.Link = consolePage(consoleURL, "/events")
		said = capitalized(words(kind)) + " " + cmp.Or(entity.Name, entity.ID, head.Subject) + ": " + words(action)
	}
	return said, about
}

// runEventWords say what happened to a run of the agent %s.
var runEventWords = map[string]string{
	"failed":           "A run of %s failed",
	"errored":          "A run of %s hit an error",
	"idle":             "A run of %s waits for a reply",
	"completed":        "A run of %s is done",
	"no_work":          "The schedule of %s looked and found no work",
	"budget_exhausted": "A run of %s was stopped: its budget is used up",
	"terminated":       "A run of %s was stopped",
	"guardrail_paused": "A run of %s was paused: it went in circles",
}

func consolePage(base, path string) string {
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + path
}

// ─── Sending ──────────────────────────────────────────────────────────────────

// messageError is why a message did not go out, in words for the delivery. It holds no address and no token.
type messageError struct {
	reason string
	// passing says that trying again can help, and after how long to wait at least, 0 for no wish.
	passing bool
	after   time.Duration
	cause   error
}

func (e *messageError) Error() string { return "the message was not sent: " + e.reason }
func (e *messageError) Unwrap() error { return e.cause }

// ErrMessageRefused is a message that no second try would get through.
var ErrMessageRefused = errors.New("the message was refused")

func refusedMessage(reason string) error {
	return &messageError{reason: reason, cause: ErrMessageRefused}
}

// slackPoster is the call a Slack message takes.
type slackPoster interface {
	PostMessage(ctx context.Context, apiURL, token string, p slackclient.Post) (channel, ts string, err error)
}

// hookPoster is the call a message to a web address takes.
type hookPoster interface {
	Post(ctx context.Context, address *url.URL, key, deliveryID string, body []byte) error
}

// Messenger sends the messages of triggers.
type Messenger struct {
	integrations integrationLookup
	minter       connectionMinter
	slack        slackPoster
	hooks        hookPoster
	cipher       *secretCipher
	consoleURL   string
}

// NewMessenger returns the sender of messages. consoleURL is the base of links to the console.
func NewMessenger(integrations IntegrationRegistry, minter connectionMinter, slack slackPoster, hooks hookPoster, cipher *secretCipher, consoleURL string) *Messenger {
	return &Messenger{integrations: integrations, minter: minter, slack: slack, hooks: hooks, cipher: cipher, consoleURL: consoleURL}
}

// SetMessenger lets message triggers send. Unset, their deliveries fail and say so.
func (s *Service) SetMessenger(m *Messenger) { s.messenger = m }

// send sends the message to the trigger's target.
func (m *Messenger) send(ctx context.Context, t Trigger, deliveryID string, msg outgoingMessage) error {
	switch {
	case m == nil || t.Message == nil:
		return refusedMessage("this service is not set up to send messages")
	case t.Message.Channel == MessageSlack:
		return m.sendSlack(ctx, t, msg)
	}
	return m.sendHook(ctx, t, deliveryID, msg)
}

func (m *Messenger) sendSlack(ctx context.Context, t Trigger, msg outgoingMessage) error {
	entry, ok := slackIntegration(m.integrations, t.TenantID, t.Message.Integration)
	if !ok {
		return refusedMessage(fmt.Sprintf("there is no Slack integration %q with a connection any more", t.Message.Integration))
	}
	tok, err := m.minter.MintNarrowedToken(ctx, t.TenantID, entry.Connection, nil)
	if err != nil {
		if errors.Is(err, egressgateway.ErrUnavailable) {
			return &messageError{reason: "the token of the Slack integration could not be read right now", passing: true, cause: err}
		}
		return &messageError{reason: "the Slack integration has no token to post with", cause: errors.Join(ErrMessageRefused, err)}
	}
	_, _, err = m.slack.PostMessage(ctx, entry.APIURL, tok.Token, slackclient.Post{Channel: t.Message.SlackChannel, Text: msg.Text, NoPreview: true})
	return slackMessageError(err)
}

// slackRefusals put Slack's codes into words a person can act on.
var slackRefusals = map[string]string{
	"channel_not_found":                 "Slack does not know the channel, or the app is not in it. Invite the app to the channel",
	"not_in_channel":                    "the app is not in the Slack channel. Invite it there",
	"is_archived":                       "the Slack channel is archived",
	"restricted_action":                 "a rule of the Slack workspace does not let the app post in the channel",
	"missing_scope":                     "the Slack app lacks the right to post (chat:write)",
	"invalid_auth":                      "Slack does not take the integration's token any more. Connect the integration again",
	"not_authed":                        "Slack does not take the integration's token any more. Connect the integration again",
	"token_revoked":                     "Slack does not take the integration's token any more. Connect the integration again",
	"token_expired":                     "Slack does not take the integration's token any more. Connect the integration again",
	"account_inactive":                  "Slack does not take the integration's token any more. Connect the integration again",
	"msg_too_long":                      "the message is too long for Slack",
	"no_text":                           "the message is empty",
	"posting_to_general_channel_denied": "the Slack workspace does not let the app post in its general channel",
}

func slackMessageError(err error) error {
	var limited *slackclient.RateLimitError
	var refused *slackclient.RefusedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &limited):
		return &messageError{reason: "Slack takes no more messages for a moment", passing: true, after: limited.RetryAfter, cause: err}
	case errors.As(err, &refused):
		return &messageError{reason: cmp.Or(slackRefusals[refused.Code], "Slack refused it with "+refused.Code), cause: errors.Join(ErrMessageRefused, err)}
	case errors.Is(err, slackclient.ErrUnavailable), errors.Is(err, context.DeadlineExceeded):
		return &messageError{reason: "Slack did not answer", passing: true, cause: err}
	}
	return &messageError{reason: "Slack gave an answer that makes no sense", cause: errors.Join(ErrMessageRefused, err)}
}

// hookBody is the JSON a web address gets. Text comes first, for services that show that field alone.
type hookBody struct {
	Text       string      `json:"text"`
	Event      string      `json:"event"`
	Object     hookObject  `json:"object"`
	Trigger    hookTrigger `json:"trigger"`
	DeliveryID string      `json:"delivery_id"`
}

type hookObject struct {
	Name string `json:"name,omitempty"`
	URL  string `json:"url,omitempty"`
}

type hookTrigger struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (m *Messenger) sendHook(ctx context.Context, t Trigger, deliveryID string, msg outgoingMessage) error {
	plain, err := m.cipher.decrypt(t.Message.sealed)
	var secret hookSecret
	if err == nil {
		err = json.Unmarshal([]byte(plain), &secret)
	}
	if err != nil {
		return refusedMessage("its address cannot be read. Enter it again")
	}
	address, err := messagehook.ParseAddress(secret.URL)
	if err != nil {
		return refusedMessage(err.Error())
	}
	body, err := json.Marshal(hookBody{Text: msg.Text, Event: msg.Event, Object: hookObject{Name: msg.Object, URL: msg.Link},
		Trigger: hookTrigger{ID: t.ID, Name: t.Name}, DeliveryID: deliveryID})
	if err != nil {
		return fmt.Errorf("encode the message: %w", err)
	}
	if err = m.hooks.Post(ctx, address, secret.Key, deliveryID, body); err == nil {
		return nil
	}
	// The console shows what follows the last ": ", which must be all of the reason.
	reason := strings.ReplaceAll(err.Error(), ": ", ", ")
	if retry, ok := errors.AsType[*messagehook.RetryError](err); ok {
		return &messageError{reason: reason, passing: true, after: retry.After, cause: err}
	}
	if errors.Is(err, messagehook.ErrUnavailable) {
		return &messageError{reason: reason, passing: true, cause: err}
	}
	return &messageError{reason: reason, cause: errors.Join(ErrMessageRefused, err)}
}

// messageStore keeps what a trigger said, so that it says the same thing once.
type messageStore interface {
	// ClaimMessage takes the right to say key for the trigger. It is refused while another delivery said it, or is at
	// it, within the window. The delivery that holds it gets it again, as after a restart.
	ClaimMessage(ctx context.Context, tenantID, triggerID, key, deliveryID string, window time.Duration) (bool, error)
	// ReleaseMessage gives the right back when the message did not go out.
	ReleaseMessage(ctx context.Context, triggerID, key, deliveryID string) error
}

// dispatchMessage sends the message of a claimed fire and records what came of it.
func (s *Service) dispatchMessage(ctx context.Context, t Trigger, p PendingDelivery) (held bool, err error) {
	// A worker that died after it noted the message has left the fire behind.
	if slices.ContainsFunc(s.recordedOutcomes(ctx, t, p.DeliveryID), func(r DeliveryRun) bool { return r.Status == RunStatusSent }) {
		s.outcomes.derive(ctx, p.DeliveryID)
		return false, nil
	}
	provider, console := "", ""
	if s.messenger != nil {
		console = s.messenger.consoleURL
	}
	if t.Kind == KindWebhook {
		provider = s.outcomes.provider(ctx, &DeliveryRun{TenantID: t.TenantID, TriggerID: t.ID})
	}
	msg := composeMessage(t, p.Fields, provider, console)
	claimed, err := s.repo.ClaimMessage(ctx, t.TenantID, t.ID, msg.key, p.DeliveryID, messageWindow)
	if err != nil {
		// Nothing was sent. The worker puts the fire back.
		return false, fmt.Errorf("look for the same message: %w", err)
	}
	if !claimed {
		s.outcomes.record(ctx, &DeliveryRun{
			TenantID: t.TenantID, DeliveryID: p.DeliveryID, TriggerID: t.ID, TriggerName: t.Name,
			Status: RunStatusRepeated, Error: new("the same was said within the last hour, so this message was left out"),
		})
		return false, nil
	}

	sendCtx, cancel := context.WithTimeout(ctx, messageTimeout)
	defer cancel()
	sendErr := s.messenger.send(sendCtx, t, p.DeliveryID, msg)
	if sendErr == nil {
		s.recordSent(ctx, t, p.DeliveryID)
		return false, nil
	}
	var failed *messageError
	if errors.As(sendErr, &failed) && failed.passing && fresh(p) {
		return true, s.waitAtLeast(ctx, t, p, sendErr, failed.after)
	}
	if err := s.repo.ReleaseMessage(ctx, t.ID, msg.key, p.DeliveryID); err != nil {
		s.logger.Error(ctx, "a message that was not sent still counts as said for an hour",
			logging.Field{Key: "trigger_id", Value: t.ID}, logging.Field{Key: "error", Value: err.Error()})
	}
	s.recordDispatchFailure(ctx, t, p.DeliveryID, sendErr)
	return false, nil
}

// recordSent records a message that went out.
func (s *Service) recordSent(ctx context.Context, t Trigger, deliveryID string) {
	s.outcomes.insert(ctx, &DeliveryRun{
		TenantID: t.TenantID, DeliveryID: deliveryID, TriggerID: t.ID, TriggerName: t.Name, Status: RunStatusSent,
	})
	s.noteSuccess(ctx, t)
	s.outcomes.derive(ctx, deliveryID)
	s.logger.Info(ctx, "trigger sent a message",
		logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "delivery_id", Value: deliveryID},
		logging.Field{Key: "channel", Value: t.Message.Channel},
	)
}
