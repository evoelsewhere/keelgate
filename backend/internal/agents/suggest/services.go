package suggest

import (
	"regexp"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// stand is the entry that stands for a Compose image, with what the person should know about it.
type stand struct{ entry, hint string }

// composeImages maps the repository of a Compose image to the catalogue.
var composeImages = func() map[string]stand {
	out := map[string]stand{}
	add := func(entry, hint string, repositories ...string) {
		for _, r := range repositories {
			out[r] = stand{entry, hint}
		}
	}
	add("postgresql", "", "postgres", "pgvector/pgvector", "bitnami/postgresql")
	add("postgresql", "The catalogue's PostgreSQL has pgvector and no PostGIS.", "postgis/postgis")
	add("postgresql", "The catalogue's PostgreSQL has no TimescaleDB.", "timescale/timescaledb", "timescale/timescaledb-ha")
	add("mysql", "", "mysql", "mysql/mysql-server", "bitnami/mysql", "percona")
	add("mariadb", "", "mariadb", "bitnami/mariadb")
	add("redis", "", "redis", "bitnami/redis")
	add("redis", "Redis stands in for Valkey.", "valkey/valkey", "bitnami/valkey")
	add("redis", "The catalogue's Redis has none of the Redis Stack modules.", "redis/redis-stack", "redis/redis-stack-server")
	add("mongodb", "", "mongo", "bitnami/mongodb", "mongodb/mongodb-community-server")
	add("clickhouse", "", "clickhouse", "clickhouse/clickhouse-server")
	add("opensearch", "", "opensearchproject/opensearch")
	add("opensearch", "OpenSearch stands in for Elasticsearch: check that the client accepts it.",
		"elasticsearch", "docker.elastic.co/elasticsearch/elasticsearch", "bitnami/elasticsearch")
	add("qdrant", "", "qdrant/qdrant")
	add("rabbitmq", "", "rabbitmq", "bitnami/rabbitmq")
	add("kafka", "", "apache/kafka", "apache/kafka-native", "bitnami/kafka")
	add("kafka", "Apache Kafka stands in for this Kafka server.", "confluentinc/cp-kafka", "confluentinc/confluent-local",
		"redpandadata/redpanda", "docker.redpanda.com/redpandadata/redpanda", "vectorized/redpanda")
	add("nats", "", "nats")
	add("mailpit", "", "axllent/mailpit")
	add("mailpit", "Mailpit stands in for this mail catcher.", "mailhog/mailhog", "maildev/maildev", "djfarrelly/maildev")
	add("s3", "The S3 service stands in for MinIO.", "minio/minio", "quay.io/minio/minio", "bitnami/minio", "chrislusf/seaweedfs")
	add("s3", "Only S3 of LocalStack is there.", "localstack/localstack")
	add("wiremock", "", "wiremock/wiremock")
	add("oidc", "", "dexidp/dex", "ghcr.io/dexidp/dex")
	add("oidc", "The OIDC stand-in replaces this sign-in server: its clients and users differ.",
		"keycloak/keycloak", "quay.io/keycloak/keycloak", "ghcr.io/navikt/mock-oauth2-server")
	return out
}()

// notNeeded are images whose work a catalogue service does by itself.
var notNeeded = []string{"zookeeper", "confluentinc/cp-zookeeper", "bitnami/zookeeper"}

var variableDefault = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*:?-([^}$]*)\}`)

// repository splits a Compose image into its repository, without the public registries' prefixes, and its tag.
func repository(image string) (repo, tag string) {
	image = variableDefault.ReplaceAllString(image, "$1")
	image, _, _ = strings.Cut(image, "@")
	repo = image
	if colon := strings.LastIndex(image, ":"); colon > strings.LastIndex(image, "/") {
		repo, tag = image[:colon], image[colon+1:]
	}
	repo = strings.ToLower(repo)
	for _, prefix := range []string{"docker.io/", "index.docker.io/", "mirror.gcr.io/", "public.ecr.aws/docker/", "library/"} {
		repo = strings.TrimPrefix(repo, prefix)
	}
	return repo, tag
}

var leadingVersion = regexp.MustCompile(`^(?:pg|v)?([0-9]{1,4})(?:\.([0-9]{1,4}))?`)

// tagVersion is the version of the entry a tag asks for: the major, or major.minor where the catalogue names both.
func tagVersion(e software.Entry, tag string) string {
	m := leadingVersion.FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	if strings.Contains(e.Default, ".") {
		if m[2] == "" {
			return ""
		}
		return m[1] + "." + m[2]
	}
	return m[1]
}

// maxComposeServices bounds the services of a Compose file that are looked at.
const maxComposeServices = 100

// composeLimits bound a Compose file, which nobody here wrote.
var composeLimits = config.YAMLLimits{Bytes: MaxFileBytes, Depth: 64, Nodes: 200_000}

// compose reads the images of the Compose files.
func (a *analysis) compose() {
	for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		content, ok := a.files[file]
		if !ok {
			continue
		}
		doc, err := config.UntrustedYAML([]byte(content), composeLimits)
		if err != nil {
			a.hint(file, "Not understood: it is not valid YAML, or it is too large or deep.")
			continue
		}
		root, _ := doc.(map[string]any)
		services, _ := root["services"].(map[string]any)
		for i, name := range sortedKeys(services) {
			if i == maxComposeServices {
				break
			}
			service, _ := services[name].(map[string]any)
			a.composeService(file, name, service)
		}
	}
}

func (a *analysis) composeService(file, name string, service map[string]any) {
	image, ok := service["image"].(string)
	// A service the project builds is the project itself.
	if _, built := service["build"]; built || !ok || len(image) > 300 {
		return
	}
	repo, tag := repository(image)
	if repo == "" || slices.Contains(notNeeded, repo) {
		return
	}
	reason := "Service " + Clean(name) + " runs " + Clean(repo) + "."
	if s, ok := composeImages[repo]; ok {
		e, known := a.in.Catalog.Entry(s.entry)
		version := ""
		// The tag of a stand-in is a version of another product.
		if known && s.hint == "" {
			version = tagVersion(e, tag)
		}
		if s.hint != "" {
			a.hint(file, "%s", s.hint)
		}
		a.add(s.entry, version, file, reason)
		return
	}
	// A service of the team stands for its own image.
	for _, e := range a.in.Catalog.Entries() {
		if !strings.HasPrefix(e.Name, software.CustomPrefix) || len(e.Versions) == 0 {
			continue
		}
		if own, _ := repository(e.Versions[0].Tag); own == repo {
			a.add(e.Name, "", file, reason)
			return
		}
	}
	a.missing(file, image, "Service "+Clean(name)+" has no match. Add it under Your services.")
}
