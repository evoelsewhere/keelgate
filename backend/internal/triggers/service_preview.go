package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Try it: what a router would choose, without starting anything.

// maxPreviewTextBytes bounds a typed message.
const maxPreviewTextBytes = 8 << 10

// deliveryReadScopes is what the caller needs to try a stored delivery: the
// router's answer can quote it.
var deliveryReadScopes = []string{"triggers:read"}

// PreviewRoutingRequest asks a router about one stored delivery or typed text.
type PreviewRoutingRequest struct {
	Routing *RoutingConfig `json:"routing"`
	// Kind is the trigger's kind, webhook when unset.
	Kind           string `json:"kind"`
	PromptTemplate string `json:"prompt_template"`
	// DeliveryID and Text are exclusive, and one is required.
	DeliveryID string `json:"delivery_id,omitempty"`
	Text       string `json:"text,omitempty"`

	// seesDelivery says that the caller may see the delivery, though not every one.
	seesDelivery bool
}

// PreviewRouting asks the router with the caller's token and returns its
// choice. The caller is held to what saving the trigger needs. Nothing is
// started or recorded; the gateway records the model's usage.
func (s *Service) PreviewRouting(ctx context.Context, triggers *TriggerService, tenantID string, claims *token.PlatformClaims, req PreviewRoutingRequest, canReadEvents bool) (*RoutingDecision, error) {
	if s.inactive(tenantID) {
		return nil, ErrTenantInactive
	}
	if (req.DeliveryID == "") == (strings.TrimSpace(req.Text) == "") {
		return nil, fmt.Errorf("%w: give either delivery_id or text", ErrValidation)
	}
	if len(req.Text) > maxPreviewTextBytes {
		return nil, fmt.Errorf("%w: text must be %d bytes or fewer", ErrValidation, maxPreviewTextBytes)
	}
	if err := validateTextBounds("preview", req.PromptTemplate); err != nil {
		return nil, err
	}
	if req.DeliveryID != "" && !req.seesDelivery {
		if err := triggers.authorizeCaller(ctx, claims, deliveryReadScopes); err != nil {
			return nil, err
		}
	}
	t, err := triggers.draftRouted(ctx, tenantID, claims, req)
	if err != nil {
		return nil, err
	}
	prompt, err := s.previewPrompt(ctx, *t, req, canReadEvents)
	if err != nil {
		return nil, err
	}

	r := t.Routing
	d := &RoutingDecision{Router: r.routerKind(), Preset: r.Confidence}
	choice, decideErr := s.decide(ctx, *t, callerOf(ctx).Bearer, prompt)
	if decideErr != nil {
		choice = fallbackChoice(r.FallbackAgentTypeID, FallbackDecisionFailed)
		d.Error = new(decisionErrorText(decideErr))
	}
	applyChoice(d, r, choice)
	return d, nil
}

// draftRouted checks a routing object as saving it would and returns a trigger
// that joins no run.
func (s *TriggerService) draftRouted(ctx context.Context, tenantID string, claims *token.PlatformClaims, req PreviewRoutingRequest) (*Trigger, error) {
	routing, err := resolveRouting(ctx, req.Routing, s.callerBinder(tenantID))
	if err != nil {
		return nil, err
	}
	if err = s.authorizeCaller(ctx, claims, routedCallerScopes(routing)); err != nil {
		return nil, err
	}
	if err = s.resolveRouter(ctx, req.Routing.Router, routing, nil); err != nil {
		return nil, err
	}
	routing.JoinRuns, routing.JoinKey = new(false), ""
	kind := req.Kind
	switch kind {
	case "":
		kind = KindWebhook
	case KindWebhook, KindEvent, KindScheduled, KindManual:
	default:
		return nil, fmt.Errorf("%w: kind must be one of webhook, event, scheduled or manual", ErrValidation)
	}
	return &Trigger{
		TenantID: tenantID, Name: "preview", Kind: kind, TargetKind: TargetKindRouted,
		PromptTemplate: req.PromptTemplate, Routing: routing,
	}, nil
}

// previewPrompt renders the message the router reads. Typed text stands for the
// delivery's data, inside the same untrusted block.
func (s *Service) previewPrompt(ctx context.Context, t Trigger, req PreviewRoutingRequest, canReadEvents bool) (string, error) {
	if req.DeliveryID == "" {
		// A map of strings always encodes, and the encoder escapes <, > and &.
		block, _ := json.MarshalIndent(map[string]string{"message": req.Text}, "", "  ")
		return t.PromptTemplate + "\n\n<delivery-data>\n" + deliveryDataPreamble + "\n" + string(block) + "\n</delivery-data>", nil
	}
	d, err := s.repo.GetDelivery(ctx, t.TenantID, req.DeliveryID)
	if err != nil {
		return "", err
	}
	if d.Kind != t.Kind {
		return "", fmt.Errorf("%w: that delivery came from a %s trigger, not a %s trigger", ErrValidation, d.Kind, t.Kind)
	}
	if d.Kind == KindEvent && !canReadEvents {
		return "", &MissingScopesError{Scopes: eventsReadScopes}
	}
	if d.Kind != KindScheduled && len(d.Payload) == 0 && (d.Kind != KindManual || d.PayloadPurged) {
		return "", fmt.Errorf("%w: this delivery's payload is no longer stored", ErrValidation)
	}
	switch d.Kind {
	case KindWebhook:
		fields, err := s.previewWebhookFields(ctx, t, d)
		if err != nil {
			return "", err
		}
		return renderPrompt(t, fields), nil
	case KindEvent:
		return renderPrompt(t, map[string]string{eventDocField: string(d.Payload)}), nil
	case KindManual:
		return renderPrompt(t, varFields(storedVariables(ctx, s.logger, d.Payload))), nil
	default:
		return renderPrompt(t, nil), nil
	}
}

func (s *Service) previewWebhookFields(ctx context.Context, t Trigger, d *Delivery) (map[string]string, error) {
	src, err := s.repo.GetSource(ctx, t.TenantID, d.SourceID)
	if errors.Is(err, ErrSourceNotFound) {
		return nil, fmt.Errorf("%w: the source this delivery arrived on no longer exists", ErrValidation)
	}
	if err != nil {
		return nil, err
	}
	adapter, err := s.registry.ForSource(*src)
	if err != nil {
		return nil, err
	}
	doc, readable := triggerDocument(adapter, d.EventType, decodeBody(d.Payload))
	if !readable {
		return nil, fmt.Errorf("%w: this delivery's message cannot be read", ErrValidation)
	}
	return triggerFields(t, doc, map[string]string{
		metaEventType: d.EventType, metaDeliveryID: d.ProviderDeliveryID, metaSource: src.Name,
	}), nil
}
