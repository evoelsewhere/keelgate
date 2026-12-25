package registry

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// The presets of the cloud providers: what they take, what is stored and what is
// refused. A form is filled in by a catalog admin, who does not control the
// server, so nothing he enters may name a host, and nothing may fall back to
// the identity of the server.

// defaultAzureAPIVersion is used when the form leaves the version out.
const defaultAzureAPIVersion = "2024-10-21"

// Limits of the cloud fields.
const (
	maxServiceAccountLength = 32 << 10
	maxHeaders              = 20
	maxHeaderNameLength     = 256
	maxHeaderValueLength    = 1024
)

// The fixed addresses a service account key may name.
const (
	googleTokenURI = "https://oauth2.googleapis.com/token"
	googleUniverse = "googleapis.com"
)

var (
	// A region and a location are part of a host name.
	regionRE     = regexp.MustCompile(`^[a-z]{2,4}(-[a-z]+)+-[0-9]{1,2}$`)
	locationRE   = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	projectRE    = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)
	apiVersionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.-]{0,63}$`)
	roleRE       = regexp.MustCompile(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/[\w+=,.@/-]{1,512}$`)
	externalIDRE = regexp.MustCompile(`^[\w+=,.@:/-]{2,}$`)
	awsKeyIDRE   = regexp.MustCompile(`^\w{16,128}$`)
	awsSecretRE  = regexp.MustCompile(`^[!-~]{16,128}$`)
	emailRE      = regexp.MustCompile(`^[!-?A-~]+@[!-?A-~]+$`)
)

// isCloud reports whether preset is a cloud one, whose type has its own name.
func isCloud(preset string) bool {
	return preset == inferencegw.PresetBedrock || preset == inferencegw.PresetVertexAI || preset == inferencegw.PresetAzure
}

// knownPreset refuses a preset the console does not offer.
func knownPreset(preset string) error {
	switch preset {
	case inferencegw.PresetAnthropic, inferencegw.PresetOpenAI, inferencegw.PresetCompatible:
		return nil
	}
	if isCloud(preset) {
		return nil
	}
	return invalid("preset must be anthropic, openai, compatible, bedrock, vertexai or azure")
}

// credentialFields are the request fields of which one holds the credential of preset.
func credentialFields(preset string) []string {
	switch preset {
	case inferencegw.PresetBedrock:
		return []string{"aws_key", "api_key"}
	case inferencegw.PresetVertexAI:
		return []string{"service_account_key"}
	}
	return []string{"api_key"}
}

// credentialField names them for a person.
func credentialField(preset string) string { return strings.Join(credentialFields(preset), " or ") }

// awsSecret is the sealed text of a Bedrock provider: a pair of keys of AWS, or
// an API key of Bedrock.
type awsSecret struct {
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	APIKey          string `json:"api_key,omitempty"`
}

// credentialText is the text to seal for a request's credential, "" when the
// request has none. A credential of another preset's shape is refused.
func credentialText(preset string, cred inferencegw.ProviderCredential) (string, error) {
	var aws awsSecret
	if cred.AWSKey != nil {
		aws = awsSecret{
			AccessKeyID:     strings.TrimSpace(cred.AWSKey.AccessKeyID.Reveal()),
			SecretAccessKey: strings.TrimSpace(cred.AWSKey.SecretAccessKey.Reveal()),
		}
	}
	serviceAccountKey := strings.TrimSpace(cred.ServiceAccountKey.Reveal())
	apiKey := strings.TrimSpace(cred.APIKey.Reveal())
	for name, set := range map[string]bool{
		"api_key": apiKey != "", "aws_key": aws != awsSecret{}, "service_account_key": serviceAccountKey != "",
	} {
		if set && !slices.Contains(credentialFields(preset), name) {
			return "", invalid("the credential of this preset is " + credentialField(preset))
		}
	}
	if aws != (awsSecret{}) && apiKey != "" {
		return "", invalid("give aws_key or api_key, not both")
	}
	switch preset {
	case inferencegw.PresetBedrock:
		if apiKey != "" {
			key, err := cleanKey(cred.APIKey)
			if err != nil {
				return "", err
			}
			raw, err := json.Marshal(awsSecret{APIKey: key})
			return string(raw), err
		}
		if aws == (awsSecret{}) {
			return "", nil
		}
		if !awsKeyIDRE.MatchString(aws.AccessKeyID) || !awsSecretRE.MatchString(aws.SecretAccessKey) {
			return "", invalid("aws_key needs an access key id and a secret access key")
		}
		raw, err := json.Marshal(aws)
		return string(raw), err
	case inferencegw.PresetVertexAI:
		if serviceAccountKey == "" {
			return "", nil
		}
		key, _, err := cleanServiceAccount(serviceAccountKey)
		return key, err
	}
	return cleanKey(cred.APIKey)
}

// parseAWSSecret reads the sealed text of a Bedrock provider.
func parseAWSSecret(text string) (awsSecret, bool) {
	var s awsSecret
	if json.Unmarshal([]byte(text), &s) != nil {
		return s, false
	}
	if s.APIKey != "" {
		return s, s.AccessKeyID == "" && s.SecretAccessKey == ""
	}
	return s, awsKeyIDRE.MatchString(s.AccessKeyID) && awsSecretRE.MatchString(s.SecretAccessKey)
}

// serviceAccount holds the fields of a service account key the gateway needs.
// Every other field of the file is dropped: several name an address.
type serviceAccount struct {
	Type         string `json:"type"`
	ClientEmail  string `json:"client_email"`
	PrivateKeyID string `json:"private_key_id,omitempty"`
	PrivateKey   string `json:"private_key"`
	ProjectID    string `json:"project_id,omitempty"`
	TokenURI     string `json:"token_uri"`
}

// cleanServiceAccount checks a service account key and returns it with the
// needed fields only and the fixed token address. No message quotes the key.
func cleanServiceAccount(raw string) (string, serviceAccount, error) {
	var none serviceAccount
	var in struct {
		serviceAccount
		UniverseDomain string `json:"universe_domain"`
	}
	if len(raw) > maxServiceAccountLength || json.Unmarshal([]byte(raw), &in) != nil {
		return "", none, invalid("service_account_key must be the JSON of a service account key")
	}
	if err := checkServiceAccount(in.serviceAccount, in.UniverseDomain); err != nil {
		return "", none, err
	}
	block, _ := pem.Decode([]byte(in.PrivateKey))
	if block == nil || !isRSAKey(block.Bytes) {
		return "", none, invalid("the private_key of service_account_key cannot be read")
	}
	out := in.serviceAccount
	out.PrivateKey = string(pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes}))
	out.TokenURI = googleTokenURI
	if !projectRE.MatchString(out.ProjectID) {
		out.ProjectID = ""
	}
	clean, err := json.Marshal(out)
	if err != nil {
		return "", none, invalid("service_account_key cannot be stored")
	}
	return string(clean), out, nil
}

// checkServiceAccount checks the fields of a service account key that could
// name another kind of credential or another address.
func checkServiceAccount(key serviceAccount, universe string) error {
	switch {
	case key.Type != "service_account":
		return invalid("service_account_key must have the type service_account")
	case len(key.ClientEmail) > 320 || !emailRE.MatchString(key.ClientEmail):
		return invalid("service_account_key needs a client_email")
	case key.TokenURI != "" && key.TokenURI != googleTokenURI:
		return invalid("the token_uri of service_account_key must be " + googleTokenURI)
	case universe != "" && universe != googleUniverse:
		return invalid("the universe_domain of service_account_key must be " + googleUniverse)
	case len(key.PrivateKeyID) > 128 || strings.ContainsFunc(key.PrivateKeyID, notGraphic):
		return invalid("the private_key_id of service_account_key is not valid")
	}
	return nil
}

func notGraphic(r rune) bool { return r <= ' ' || r > '~' }

func isRSAKey(der []byte) bool {
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		_, ok := key.(*rsa.PrivateKey)
		return ok
	}
	_, err := x509.ParsePKCS1PrivateKey(der)
	return err == nil
}

// headerSpec checks the headers of a request and returns them as a spec holds
// them. The rules on names are those of a declared provider.
func headerSpec(headers []inferencegw.HeaderSetting) ([]ip.Header, error) {
	if len(headers) > maxHeaders {
		return nil, invalid("headers holds at most 20 headers")
	}
	var out []ip.Header
	for _, h := range headers {
		value := h.Value
		if len(h.Name) > maxHeaderNameLength {
			return nil, invalid("a header name is too long")
		}
		if len(value) > maxHeaderValueLength || strings.ContainsFunc(value, func(r rune) bool {
			return !unicode.IsPrint(r)
		}) {
			return nil, invalid("a header value must be at most 1024 printable characters")
		}
		out = append(out, ip.Header{Name: h.Name, Value: &value})
	}
	return out, nil
}

// headerSettings are the inline headers of a console row.
func headerSettings(headers []ip.Header) []inferencegw.HeaderSetting {
	var out []inferencegw.HeaderSetting
	for _, h := range headers {
		if h.Value != nil {
			out = append(out, inferencegw.HeaderSetting{Name: h.Name, Value: *h.Value})
		}
	}
	return out
}

// headerMap is what a connector and a test send.
func headerMap(headers []ip.Header) map[string]string {
	var out map[string]string
	for _, h := range headerSettings(headers) {
		if out == nil {
			out = map[string]string{}
		}
		out[strings.ToLower(h.Name)] = h.Value
	}
	return out
}

// presetBlocks are the blocks of a request.
type presetBlocks struct {
	bedrock *inferencegw.BedrockSettings
	vertex  *inferencegw.VertexAISettings
	azure   *inferencegw.AzureSettings
}

// only refuses a block of another preset than preset.
func (b presetBlocks) only(preset string) error {
	for name, set := range map[string]bool{
		inferencegw.PresetBedrock: b.bedrock != nil, inferencegw.PresetVertexAI: b.vertex != nil,
		inferencegw.PresetAzure: b.azure != nil,
	} {
		if set && name != preset {
			return invalid("the " + name + " block cannot be set for this preset")
		}
	}
	return nil
}

// has reports whether the block of preset is set.
func (b presetBlocks) has(preset string) bool {
	switch preset {
	case inferencegw.PresetBedrock:
		return b.bedrock != nil
	case inferencegw.PresetVertexAI:
		return b.vertex != nil
	case inferencegw.PresetAzure:
		return b.azure != nil
	}
	return false
}

// setBlock puts the block of preset into spec. A Vertex AI block with no
// project takes the one of the service account key that keyProject returns.
func setBlock(spec *ip.Spec, preset string, b presetBlocks, keyProject func() (string, error)) error {
	switch preset {
	case inferencegw.PresetBedrock:
		spec.Bedrock = &ip.Bedrock{
			Region: strings.TrimSpace(b.bedrock.Region), AssumeRoleARN: strings.TrimSpace(b.bedrock.AssumeRoleARN),
			ExternalID: strings.TrimSpace(b.bedrock.ExternalID),
		}
	case inferencegw.PresetVertexAI:
		v := &ip.VertexAI{
			ProjectID: strings.TrimSpace(b.vertex.ProjectID), Location: strings.TrimSpace(b.vertex.Location),
			AnthropicLocation: strings.TrimSpace(b.vertex.AnthropicLocation),
		}
		if v.ProjectID == "" {
			project, err := keyProject()
			if err != nil {
				return err
			}
			v.ProjectID = project
		}
		spec.VertexAI = v
	case inferencegw.PresetAzure:
		a := &ip.Azure{APIVersion: strings.TrimSpace(b.azure.APIVersion)}
		if a.APIVersion == "" {
			a.APIVersion = defaultAzureAPIVersion
		}
		var err error
		if a.Endpoint, err = parseURL("azure.endpoint", b.azure.Endpoint); err != nil {
			return err
		}
		if strings.TrimSpace(b.azure.AnthropicEndpoint) != "" {
			if a.AnthropicEndpoint, err = parseURL("azure.anthropic_endpoint", b.azure.AnthropicEndpoint); err != nil {
				return err
			}
		}
		spec.Azure = a
	}
	return nil
}

// checkCloudSpec checks what a cloud provider connects to. It runs on create,
// update and test, and again when a connector is built from a row.
func checkCloudSpec(preset string, spec ip.Spec) error {
	if string(spec.Type) != preset {
		return invalid("the provider type does not match the preset")
	}
	switch {
	case preset == inferencegw.PresetBedrock && spec.Bedrock != nil:
		return checkBedrock(spec.Bedrock)
	case preset == inferencegw.PresetVertexAI && spec.VertexAI != nil:
		return checkVertexAI(spec.VertexAI)
	case preset == inferencegw.PresetAzure && spec.Azure != nil:
		return checkAzure(spec.Azure)
	}
	return invalid("the provider has no settings of its preset")
}

func checkBedrock(b *ip.Bedrock) error {
	switch {
	case !regionRE.MatchString(b.Region):
		return invalid("bedrock.region must be an AWS region such as us-east-1")
	case b.AssumeRoleARN != "" && !roleRE.MatchString(b.AssumeRoleARN):
		return invalid("bedrock.assume_role_arn must be the ARN of an IAM role")
	case b.ExternalID != "" && (len(b.ExternalID) > 1224 || !externalIDRE.MatchString(b.ExternalID)):
		return invalid("bedrock.external_id holds a character that AWS does not allow")
	case b.Credentials != nil || b.RoleSessionName != "":
		return invalid("the provider holds a setting that only a file may set")
	}
	return nil
}

func checkVertexAI(v *ip.VertexAI) error {
	switch {
	case !projectRE.MatchString(v.ProjectID):
		return invalid("vertexai.project_id must be a Google Cloud project id")
	case !locationRE.MatchString(v.Location):
		return invalid("vertexai.location must be a location such as us-central1")
	case v.AnthropicLocation != "" && !locationRE.MatchString(v.AnthropicLocation):
		return invalid("vertexai.anthropic_location must be a location such as us-east5")
	}
	return nil
}

func checkAzure(a *ip.Azure) error {
	if !apiVersionRE.MatchString(a.APIVersion) {
		return invalid("azure.api_version is not a version")
	}
	if err := checkAzureURL("azure.endpoint", a.Endpoint); err != nil {
		return err
	}
	if a.AnthropicEndpoint == "" {
		return nil
	}
	return checkAzureURL("azure.anthropic_endpoint", a.AnthropicEndpoint)
}

// checkAzureURL wants https: the Azure SDK sends a key over nothing else.
func checkAzureURL(field, raw string) error {
	parsed, err := parseURL(field, raw)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToLower(parsed), "https://") {
		return invalid(field + " must use https")
	}
	return nil
}

// cloudSettings are the blocks of a stored cloud spec, as the API shows them.
func cloudSettings(spec ip.Spec) presetBlocks {
	var out presetBlocks
	if b := spec.Bedrock; b != nil {
		out.bedrock = &inferencegw.BedrockSettings{Region: b.Region, AssumeRoleARN: b.AssumeRoleARN, ExternalID: b.ExternalID}
	}
	if v := spec.VertexAI; v != nil {
		out.vertex = &inferencegw.VertexAISettings{ProjectID: v.ProjectID, Location: v.Location, AnthropicLocation: v.AnthropicLocation}
	}
	if a := spec.Azure; a != nil {
		out.azure = &inferencegw.AzureSettings{Endpoint: a.Endpoint, APIVersion: a.APIVersion, AnthropicEndpoint: a.AnthropicEndpoint}
	}
	return out
}

// azureAddresses are the two addresses an Azure key is sent to.
func azureAddresses(a *ip.Azure) []string {
	if a == nil {
		return nil
	}
	anthropic := a.AnthropicEndpoint
	if anthropic == "" {
		anthropic = a.Endpoint
	}
	return []string{a.Endpoint, anthropic}
}

// movesAzureKey reports whether after sends the key to an address before does not.
func movesAzureKey(before, after *ip.Azure) bool {
	return !slices.Equal(azureAddresses(before), azureAddresses(after))
}

// secretOf is the credential of a test: the request's, or else the stored one.
func secretOf(box *secretbox.Box, st *Stored, text string) (string, error) {
	if text != "" {
		return text, nil
	}
	stored, err := openKey(box, st)
	if err != nil || stored == "" {
		return "", inferencegw.ErrCredentialUnreadable
	}
	return stored, nil
}
