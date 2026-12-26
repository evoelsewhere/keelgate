package triggers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func verificationConfig(kv ...any) map[string]any {
	v := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		v[kv[i].(string)] = kv[i+1]
	}
	return map[string]any{"verification": v}
}

func signedTimestamp(header, text string) map[string]any {
	return map[string]any{"header": header, "signed_text": text}
}

func hexHMAC(secret, text string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(text))
	return hex.EncodeToString(mac.Sum(nil))
}

func basicAuth(user, password string) http.Header {
	r := &http.Request{Header: http.Header{}}
	r.SetBasicAuth(user, password)
	return r.Header
}

// checkVerify runs deliveries against one source. want is nil, or the error.
type verifyCase struct {
	headers http.Header
	body    string
	want    error
}

func checkVerify(t *testing.T, config map[string]any, secret string, cases map[string]verifyCase) {
	t.Helper()
	a := configuredGeneric(t, config)
	for name, c := range cases {
		err := a.Verify(secret, c.headers, []byte(c.body))
		if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if err != nil && (!errors.Is(err, ErrSignatureInvalid) || strings.Contains(err.Error(), secret)) {
			t.Errorf("%s: %v must answer as a wrong signature and not name the secret", name, err)
		}
	}
}

func TestGenericVerify_TokenInAnyHeader(t *testing.T) {
	const secret = "the-token"
	none := http.Header{}
	checkVerify(t, verificationConfig("method", genericBearer, "header", "X-Api-Key"), secret, map[string]verifyCase{
		"the token":              {http.Header{"X-Api-Key": {secret}}, "{}", nil},
		"another token":          {http.Header{"X-Api-Key": {"no"}}, "{}", ErrSignatureInvalid},
		"in the wrong header":    {http.Header{"Authorization": {"Bearer " + secret}}, "{}", ErrSignatureInvalid},
		"none":                   {none, "{}", ErrSignatureInvalid},
		"with a prefix not told": {http.Header{"X-Api-Key": {"Bearer " + secret}}, "{}", ErrSignatureInvalid},
	})
	checkVerify(t, verificationConfig("method", genericBearer, "prefix", "GenieKey "), secret, map[string]verifyCase{
		"the prefix":  {http.Header{"Authorization": {"GenieKey " + secret}}, "{}", nil},
		"the default": {http.Header{"Authorization": {"Bearer " + secret}}, "{}", ErrSignatureInvalid},
	})
	checkVerify(t, methodConfig(genericBearer), secret, map[string]verifyCase{
		"the default":  {http.Header{"Authorization": {"Bearer " + secret}}, "{}", nil},
		"no prefix":    {http.Header{"Authorization": {secret}}, "{}", ErrSignatureInvalid},
		"empty header": {none, "{}", ErrSignatureInvalid},
	})
}

// Azure DevOps sends the name and the password of the service hook as basic auth.
func TestGenericVerify_Basic(t *testing.T) {
	const secret = "the-password"
	checkVerify(t, verificationConfig("method", genericBasic, "username", "azure-devops"), secret, map[string]verifyCase{
		"right":                  {basicAuth("azure-devops", secret), "{}", nil},
		"another name":           {basicAuth("someone", secret), "{}", ErrSignatureInvalid},
		"another password":       {basicAuth("azure-devops", "no"), "{}", ErrSignatureInvalid},
		"no password":            {basicAuth("azure-devops", ""), "{}", ErrSignatureInvalid},
		"nothing":                {http.Header{}, "{}", ErrSignatureInvalid},
		"the secret as a bearer": {http.Header{"Authorization": {"Bearer " + secret}}, "{}", ErrSignatureInvalid},
		"no base64":              {http.Header{"Authorization": {"Basic ???"}}, "{}", ErrSignatureInvalid},
	})
}

// PagerDuty joins the signatures of the old and the new secret with a comma
// while a secret is changed. A delivery passes with either.
func TestGenericVerify_SeveralSignatures(t *testing.T) {
	const old, fresh = "old-secret", "new-secret"
	const body = `{"event":{"id":"01BWGTF5VXKN8LHPBL8JYGAFJ9","event_type":"incident.triggered"}}`
	config := verificationConfig("method", genericHMACSHA256, "header", "X-PagerDuty-Signature", "prefix", "v1=")
	header := func(v ...string) http.Header { return http.Header{"X-Pagerduty-Signature": v} }
	both := "v1=" + hexHMAC(old, body) + ",v1=" + hexHMAC(fresh, body)
	for _, secret := range []string{old, fresh} {
		checkVerify(t, config, secret, map[string]verifyCase{
			"both in one value":   {header(both), body, nil},
			"with a space":        {header(strings.Replace(both, ",", ", ", 1)), body, nil},
			"two header lines":    {header("v1="+hexHMAC(old, body), "v1="+hexHMAC(fresh, body)), body, nil},
			"both, another body":  {header(both), body + " ", ErrSignatureInvalid},
			"a version not known": {header(strings.ReplaceAll(both, "v1=", "v2=")), body, ErrSignatureInvalid},
			// The example of the documentation, signed with a secret of theirs.
			"signatures of others": {header("v1=f03de6f61df6e454f3620c4d6aca17ad072d3f8bbb2760eac3b2ad391b5e8073,v1=130dcacb53a94d983a37cf2acba98e805a1c37185309ba56fdcccbcf00d6dd8b"), body, ErrSignatureInvalid},
			"only commas":          {header(",,,"), body, ErrSignatureInvalid},
		})
	}
	// A prefix that itself holds a comma read as one signature before.
	checkVerify(t, verificationConfig("method", genericHMACSHA256, "header", "X-Sig", "prefix", "a,b="), old, map[string]verifyCase{
		"as before": {http.Header{"X-Sig": {"a,b=" + hexHMAC(old, body)}}, body, nil},
	})
}

// Grafana signs HMAC(timestamp + ":" + body) in hex, with Unix seconds.
func TestGenericVerify_GrafanaTimestamp(t *testing.T) {
	const secret, body = "grafana-secret", `{"status":"firing","title":"{timestamp} and {body} in a title"}`
	config := verificationConfig("method", genericHMACSHA256, "header", "X-Grafana-Alerting-Signature",
		"timestamp", signedTimestamp("X-Grafana-Timestamp", "{timestamp}:{body}"))
	at := func(d time.Duration, unit time.Duration) string {
		return strconv.FormatInt(genericNow.Add(d).UnixNano()/int64(unit), 10)
	}
	send := func(ts, signed string) http.Header {
		return http.Header{"X-Grafana-Alerting-Signature": {hexHMAC(secret, signed+":"+body)}, "X-Grafana-Timestamp": {ts}}
	}
	now := at(0, time.Second)
	checkVerify(t, config, secret, map[string]verifyCase{
		"now":                  {send(now, now), body, nil},
		"four minutes old":     {send(at(-4*time.Minute, time.Second), at(-4*time.Minute, time.Second)), body, nil},
		"milliseconds":         {send(at(0, time.Millisecond), at(0, time.Millisecond)), body, nil},
		"six minutes old":      {send(at(-6*time.Minute, time.Second), at(-6*time.Minute, time.Second)), body, errTimestampOutsideWindow},
		"six minutes early":    {send(at(6*time.Minute, time.Second), at(6*time.Minute, time.Second)), body, errTimestampOutsideWindow},
		"no time":              {send("soon", "soon"), body, errTimestampOutsideWindow},
		"a time of its own":    {send(now, at(-6*time.Minute, time.Second)), body, ErrSignatureInvalid},
		"without the header":   {http.Header{"X-Grafana-Alerting-Signature": {hexHMAC(secret, body)}}, body, ErrSignatureInvalid},
		"signs the body alone": {http.Header{"X-Grafana-Alerting-Signature": {hexHMAC(secret, body)}, "X-Grafana-Timestamp": {now}}, body, ErrSignatureInvalid},
	})
	// A wrong signature with an old time says nothing about the time.
	a := configuredGeneric(t, config)
	old := at(-time.Hour, time.Second)
	if err := a.Verify("another", send(old, old), []byte(body)); errors.Is(err, errTimestampOutsideWindow) {
		t.Error("the time was judged before the signature")
	}
}

// Zendesk signs base64(HMACSHA256(TIMESTAMP + BODY)), with a time in RFC 3339.
func TestGenericVerify_ZendeskTimestamp(t *testing.T) {
	const secret, body = "dGhpc19zZWNyZXRfaXNfZm9yX3Rlc3Rpbmdfb25seQ==", `{"ticket_id":"35436"}`
	send := func(at time.Time) http.Header {
		ts := at.Format(time.RFC3339)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + body))
		return http.Header{
			"X-Zendesk-Webhook-Signature":           {base64.StdEncoding.EncodeToString(mac.Sum(nil))},
			"X-Zendesk-Webhook-Signature-Timestamp": {ts},
		}
	}
	checkVerify(t, verificationConfig("method", genericHMACSHA256, "header", "X-Zendesk-Webhook-Signature", "encoding", encodingBase64,
		"timestamp", signedTimestamp("X-Zendesk-Webhook-Signature-Timestamp", "{timestamp}{body}")), secret, map[string]verifyCase{
		"now":            {send(genericNow), body, nil},
		"an hour old":    {send(genericNow.Add(-time.Hour)), body, errTimestampOutsideWindow},
		"a changed body": {send(genericNow), `{"ticket_id":"1"}`, ErrSignatureInvalid},
	})
}

func TestGenericVerification_ConfigValidation(t *testing.T) {
	a := &genericAdapter{}
	hmacWith := func(ts any) map[string]any {
		return verificationConfig("method", genericHMACSHA256, "header", "X-Sig", "timestamp", ts)
	}
	for name, c := range map[string]map[string]any{
		"prefix over the limit":        verificationConfig("method", genericBearer, "prefix", strings.Repeat("x", 33)),
		"token in a bad header":        verificationConfig("method", genericBearer, "header", "X Key"),
		"encoding on bearer":           verificationConfig("method", genericBearer, "encoding", encodingHex),
		"username on bearer":           verificationConfig("method", genericBearer, "username", "a"),
		"timestamp on bearer":          verificationConfig("method", genericBearer, "timestamp", signedTimestamp("X-T", "{timestamp}{body}")),
		"basic without a name":         verificationConfig("method", genericBasic),
		"basic with a colon":           verificationConfig("method", genericBasic, "username", "a:b"),
		"basic with a long name":       verificationConfig("method", genericBasic, "username", strings.Repeat("a", 129)),
		"basic with a header":          verificationConfig("method", genericBasic, "username", "a", "header", "X-A"),
		"header on standard webhooks":  verificationConfig("method", genericStandardWebhooks, "header", "X-A"),
		"timestamp without a header":   hmacWith(signedTimestamp("", "{timestamp}{body}")),
		"timestamp in the signature":   hmacWith(signedTimestamp("x-sig", "{timestamp}{body}")),
		"signed text without the time": hmacWith(signedTimestamp("X-T", "{body}")),
		"signed text without the body": hmacWith(signedTimestamp("X-T", "{timestamp}")),
		"signed text with two bodies":  hmacWith(signedTimestamp("X-T", "{timestamp}{body}{body}")),
		"signed text too long":         hmacWith(signedTimestamp("X-T", "{timestamp}{body}"+strings.Repeat(".", 64))),
		"an unknown key":               hmacWith(map[string]any{"header": "X-T", "signed_text": "{timestamp}{body}", "window": 1}),
		"a key in another case":        hmacWith(map[string]any{"header": "X-T", "Signed_Text": "{timestamp}{body}"}),
	} {
		if err := a.ValidateConfig(c); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want ErrValidation", name, err)
		}
	}
	// The token's header must not become the event type.
	c := verificationConfig("method", genericBearer, "header", "X-Api-Key")
	c["event_type"] = map[string]any{"header": "x-api-key"}
	if err := a.ValidateConfig(c); !errors.Is(err, ErrValidation) {
		t.Errorf("the token as the event type: %v, want ErrValidation", err)
	}
}

// Through ingest: the platform makes the password, one that comes from outside
// is refused, and a delivery with an old time is counted with its own reason.
func TestIngest_NewVerificationMethods(t *testing.T) {
	svc, deps := newTestService(t)
	basic, err := createGeneric(t, deps.sources, verificationConfig("method", genericBasic, "username", "azure-devops"), "")
	if err != nil || basic.Secret == "" {
		t.Fatalf("CreateSource = %+v, %v, want a password", basic, err)
	}
	if _, err := createGeneric(t, deps.sources, verificationConfig("method", genericBasic, "username", "a"), "hunter2"); !errors.Is(err, ErrValidation) {
		t.Errorf("a password from outside: %v, want ErrValidation", err)
	}
	if out, err := svc.Ingest(t.Context(), basic.ID, basicAuth("azure-devops", basic.Secret), []byte(`{"id":1}`)); err != nil || out.Outcome != IngestAccepted {
		t.Errorf("Ingest = %v, %v", out.Outcome, err)
	}

	signed, err := createGeneric(t, deps.sources, verificationConfig("method", genericHMACSHA256, "header", "X-Sig",
		"timestamp", signedTimestamp("X-T", "{timestamp}:{body}")), "")
	if err != nil {
		t.Fatal(err)
	}
	old := strconv.FormatInt(time.Now().Add(-6*time.Minute).Unix(), 10)
	headers := http.Header{"X-Sig": {hexHMAC(signed.Secret, old+":{}")}, "X-T": {old}}
	if _, err := svc.Ingest(t.Context(), signed.ID, headers, []byte(`{}`)); !errors.Is(err, ErrSignatureInvalid) {
		t.Errorf("an old delivery: %v, want ErrSignatureInvalid", err)
	}
	if got := deps.repo.sources[signed.ID].LastRejectionReason; got != "the timestamp of the signature is too old or too new" {
		t.Errorf("reason = %q", got)
	}
}
