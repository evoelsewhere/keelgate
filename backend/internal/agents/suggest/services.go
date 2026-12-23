package suggest

import (
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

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

// compose reads the images of the Compose files. The file is read as a tree of nodes, so that no alias is expanded.
func (a *analysis) compose() {
	for _, file := range []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"} {
		content, ok := a.files[file]
		if !ok {
			continue
		}
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
			a.hint(file, "Not understood: it is not valid YAML.")
			continue
		}
		if len(doc.Content) == 0 {
			continue
		}
		services := child(doc.Content[0], "services")
		if services == nil || services.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(services.Content) && i < 2*maxComposeServices; i += 2 {
			a.composeService(file, services.Content[i].Value, services.Content[i+1])
		}
	}
}

// child is the value of key in a mapping, followed through one alias and through merge keys. Nil when it is not there.
func child(n *yaml.Node, key string) *yaml.Node { return lookup(n, key, 0) }

func lookup(n *yaml.Node, key string, depth int) *yaml.Node {
	if n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n == nil || n.Kind != yaml.MappingNode || depth > 4 {
		return nil
	}
	var merged []*yaml.Node
	for i := 0; i+1 < len(n.Content) && i < 1000; i += 2 {
		switch n.Content[i].Value {
		case key:
			if v := n.Content[i+1]; v.Kind != yaml.AliasNode {
				return v
			} else {
				return v.Alias
			}
		case "<<":
			merged = append(merged, n.Content[i+1])
		}
	}
	for _, m := range merged {
		if v := lookup(m, key, depth+1); v != nil {
			return v
		}
	}
	return nil
}

func (a *analysis) composeService(file, name string, service *yaml.Node) {
	image := child(service, "image")
	// A service the project builds is the project itself.
	if child(service, "build") != nil || image == nil || image.Kind != yaml.ScalarNode || len(image.Value) > 300 {
		return
	}
	repo, tag := repository(image.Value)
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
	a.missing(file, image.Value, "Service "+Clean(name)+" has no match. Add it under Your services.")
}
