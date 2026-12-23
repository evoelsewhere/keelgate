package suggest

import (
	"encoding/json"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// drivers name the service a dependency is a client of. It says less than a Compose file does.
var drivers = map[string]map[string][]string{
	packageFile: {
		"postgresql": {"pg", "postgres"}, "mysql": {"mysql", "mysql2"}, "mongodb": {"mongodb", "mongoose"},
		"redis": {"redis", "ioredis", "bullmq", "bull"}, "rabbitmq": {"amqplib"}, "kafka": {"kafkajs"},
		"clickhouse": {"@clickhouse/client"}, "nats": {"nats"}, "mailpit": {"nodemailer"}, "s3": {"@aws-sdk/client-s3", "minio"},
		"opensearch": {"@elastic/elasticsearch", "@opensearch-project/opensearch"}, "qdrant": {"@qdrant/js-client-rest"},
	},
	"go.mod": {
		"postgresql": {"github.com/jackc/pgx", "github.com/lib/pq"}, "mysql": {"github.com/go-sql-driver/mysql"},
		"mongodb": {"go.mongodb.org/mongo-driver"}, "redis": {"github.com/redis/go-redis", "github.com/gomodule/redigo"},
		"rabbitmq": {"github.com/rabbitmq/amqp091-go"}, "nats": {"github.com/nats-io/nats.go"},
		"kafka":      {"github.com/segmentio/kafka-go", "github.com/IBM/sarama", "github.com/twmb/franz-go"},
		"clickhouse": {"github.com/ClickHouse/clickhouse-go"}, "s3": {"github.com/aws/aws-sdk-go-v2/service/s3", "github.com/minio/minio-go"},
	},
	"python": {
		"postgresql": {"psycopg", "psycopg2", "psycopg2-binary", "asyncpg"}, "mysql": {"pymysql", "mysqlclient"},
		"mongodb": {"pymongo", "motor"}, "redis": {"redis"}, "rabbitmq": {"pika", "aio-pika"},
		"kafka": {"kafka-python", "confluent-kafka", "aiokafka"}, "clickhouse": {"clickhouse-connect", "clickhouse-driver"},
		"opensearch": {"opensearch-py", "elasticsearch"}, "qdrant": {"qdrant-client"}, "nats": {"nats-py"},
	},
	"jvm": {
		"postgresql": {"<artifactId>postgresql</artifactId>", "org.postgresql:postgresql"}, "mysql": {"mysql-connector"},
		"mongodb": {"mongodb-driver", "starter-data-mongodb"}, "redis": {"jedis", "lettuce-core", "starter-data-redis"},
		"rabbitmq": {"starter-amqp", "amqp-client"}, "kafka": {"spring-kafka", "kafka-clients"},
	},
	"Gemfile":       {"postgresql": {"pg"}, "mysql": {"mysql2"}, "mongodb": {"mongoid", "mongo"}, "redis": {"redis", "sidekiq"}, "rabbitmq": {"bunny"}},
	"composer.json": {"postgresql": {"ext-pdo_pgsql", "ext-pgsql"}, "mysql": {"ext-pdo_mysql"}, "redis": {"ext-redis", "predis/predis"}},
}

// driverServices adds the services whose clients has reports.
func (a *analysis) driverServices(kind, file string, has func(client string) bool) {
	for _, service := range sortedKeys(drivers[kind]) {
		// MariaDB takes the place of MySQL when Compose names it.
		if service == "mysql" && a.picked["mariadb"] {
			continue
		}
		if i := slices.IndexFunc(drivers[kind][service], has); i >= 0 {
			a.add(service, "", file, "The project depends on "+strings.Trim(drivers[kind][service][i], "<>/")+".")
		}
	}
}

func (a *analysis) testcontainers(file string) {
	if strings.Contains(a.files[file], "testcontainers") {
		a.hint(file, "It uses Testcontainers, which cannot run here: use the services.")
	}
}

var (
	goDirective = regexp.MustCompile(`(?m)^go[ \t]+([0-9]{1,3}\.[0-9]{1,3})`)
	goRequire   = regexp.MustCompile(`(?m)^(?:require[ \t]+|[ \t]+)([A-Za-z0-9._~/-]+)[ \t]+v`)
)

func (a *analysis) goModule() {
	content, ok := a.files["go.mod"]
	if !ok {
		return
	}
	reason := "The project is a Go module."
	if m := goDirective.FindStringSubmatch(content); m != nil {
		reason = "go.mod asks for Go " + m[1] + "."
	}
	a.language(imageGo, "go.mod", reason)
	var modules []string
	for _, m := range goRequire.FindAllStringSubmatch(content, 500) {
		modules = append(modules, m[1])
	}
	a.driverServices("go.mod", "go.mod", func(client string) bool {
		return slices.ContainsFunc(modules, func(mod string) bool { return mod == client || strings.HasPrefix(mod, client+"/") })
	})
	a.testcontainers("go.mod")
}

var (
	nodeComparator = regexp.MustCompile(`(>=|<=|>|<|\^|~|=)?[ \t]*v?([0-9]{1,4})(\.[0-9xX*]+)*`)
	playwrightAt   = regexp.MustCompile(`^[\^~>=v ]*([0-9]{1,3})\.([0-9]{1,3})`)
)

// nodeAllows reports whether an engines range of Node.js admits a major version. A range it cannot read admits all.
func nodeAllows(expression string, major int) bool {
	for alternative := range strings.SplitSeq(expression, "||") {
		ok := true
		for _, m := range nodeComparator.FindAllStringSubmatch(alternative, 20) {
			v, _ := strconv.Atoi(m[2])
			switch m[1] {
			case ">=":
				ok = ok && major >= v
			case ">":
				ok = ok && major >= v
			case "<=":
				ok = ok && major <= v
			case "<":
				// "<23" and "<23.0.0" stop below 23, "<22.5" still admits 22.
				ok = ok && (major < v || (major == v && strings.Trim(m[3], ".0") != ""))
			default:
				ok = ok && major == v
			}
		}
		if ok {
			return true
		}
	}
	return false
}

type packageJSON struct {
	file string
	raw  map[string]json.RawMessage
	deps map[string]string
}

// packages reads the root package.json and, in a monorepo, those of its workspaces.
func (a *analysis) packages() []packageJSON {
	root := a.object(packageFile)
	var files []string
	if _, ok := a.files[packageFile]; ok {
		files = append(files, packageFile)
	}
	_, pnpm := a.files["pnpm-workspace.yaml"]
	if root["workspaces"] != nil || pnpm {
		for _, f := range sortedKeys(a.files) {
			if f != packageFile && path.Base(f) == packageFile {
				files = append(files, f)
			}
		}
		a.needsRoom(packageFile, "The repository holds several packages.")
	}
	var out []packageJSON
	for _, f := range files {
		raw := root
		if f != packageFile {
			raw = a.object(f)
		}
		p := packageJSON{file: f, raw: raw, deps: map[string]string{}}
		for _, key := range []string{"dependencies", "devDependencies"} {
			for name, v := range objectOf(raw[key]) {
				p.deps[name] = stringOf(v)
			}
		}
		out = append(out, p)
	}
	return out
}

func (a *analysis) node() {
	packages := a.packages()
	wanted, file := "", ""
	for _, f := range []string{".nvmrc", ".node-version"} {
		if v, ok := a.files[f]; ok && wanted == "" {
			if m := nodeComparator.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
				wanted, file = m[2], f
				a.language(imageNode, f, f+" names Node.js "+m[2]+".")
			}
		}
	}
	for _, p := range packages {
		reason := "The project has a package.json."
		manager := stringOf(p.raw["packageManager"])
		if name, _, _ := strings.Cut(manager, "@"); name != "" {
			reason = "The project uses " + Clean(name) + "."
		}
		a.language(imageNode, p.file, reason)
		if wanted == "" {
			if wanted = a.engineMajor(p); wanted != "" {
				file = p.file
			}
		}
		if strings.HasPrefix(manager, "yarn@") {
			a.add("node", "", p.file, "The project uses Yarn, which the image does not have.")
		}
		a.driverServices(packageFile, p.file, func(client string) bool { _, ok := p.deps[client]; return ok })
		a.testcontainers(p.file)
		a.playwright(p)
	}
	if wanted != "" && wanted != strconv.Itoa(imageNodeMajor) {
		a.add("node", wanted, file, "The project asks for Node.js "+Clean(wanted)+".")
	}
}

// engineMajor is the Node.js major that engines.node asks for when the image's does not fit, "" otherwise.
func (a *analysis) engineMajor(p packageJSON) string {
	engine := stringOf(objectOf(p.raw["engines"])["node"])
	if engine == "" || nodeAllows(engine, imageNodeMajor) {
		return ""
	}
	for _, major := range []int{22, 20, 26} {
		if nodeAllows(engine, major) {
			return strconv.Itoa(major)
		}
	}
	a.hint(p.file, "engines.node asks for %s. The image has Node.js %d.", Clean(engine), imageNodeMajor)
	return ""
}

// playwright suggests the browsers the Playwright configuration names, Chromium without one.
func (a *analysis) playwright(p packageJSON) {
	version, ok := p.deps["@playwright/test"]
	if !ok {
		version, ok = p.deps["playwright"]
	}
	if !ok {
		return
	}
	a.needsRoom(p.file, "Browser tests need memory.")
	minor := ""
	if m := playwrightAt.FindStringSubmatch(version); m != nil {
		minor = m[1] + "." + m[2]
	}
	chromium, firefox, webkit := a.browsers()
	if chromium {
		a.add("chromium", "", p.file, "The project tests with Playwright "+Clean(version)+".")
		if minor != "" && !slices.Contains([]string{"1.63", "1.64", "1.65", "1.66"}, minor) {
			a.hint(p.file, "Chromium stands in for Playwright 1.63 to 1.66. The project has %s.", minor)
		}
	}
	for _, b := range []struct {
		name string
		used bool
	}{{"firefox", firefox}, {"webkit", webkit}} {
		if b.used {
			a.add(b.name, minor, p.file, "The Playwright configuration tests with it.")
		}
	}
}

// browsers are those the Playwright configurations name: Chromium when they name no other.
func (a *analysis) browsers() (chromium, firefox, webkit bool) {
	var config strings.Builder
	for _, f := range sortedKeys(a.files) {
		if strings.HasPrefix(f, "playwright.config.") {
			config.WriteString(a.files[f])
		}
	}
	text := config.String()
	names := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(text, w) })
	}
	firefox = names("Desktop Firefox", "'firefox'", `"firefox"`)
	webkit = names("Desktop Safari", "iPhone", "iPad", "'webkit'", `"webkit"`)
	return !firefox && !webkit || names("Desktop Chrome", "chromium", "Pixel"), firefox, webkit
}

var (
	requiresPython = regexp.MustCompile(`(?m)^requires-python[ \t]*=[ \t]*["']([^"'\n]{1,60})["']`)
	pythonCompare  = regexp.MustCompile(`(>=|<=|==|~=|>|<|=|\^|~)?[ \t]*3\.([0-9]{1,2})`)
	requirement    = regexp.MustCompile(`(?m)^[ \t]*["']?([A-Za-z0-9._-]+)`)
	quotedName     = regexp.MustCompile(`["']([A-Za-z0-9._-]+)(?:\[[A-Za-z0-9,_-]*\])?[ \t]*(?:[><=~!;][^"'\n]*)?["']`)
	tomlKey        = regexp.MustCompile(`(?m)^[ \t]*([A-Za-z0-9._-]+)[ \t]*=`)
)

// pythonAllows reports whether a requires-python admits 3.minor.
func pythonAllows(expression string, minor int) bool {
	for _, m := range pythonCompare.FindAllStringSubmatch(expression, 20) {
		v, _ := strconv.Atoi(m[2])
		var ok bool
		switch m[1] {
		case ">=", ">", "^":
			ok = minor >= v
		case "<=":
			ok = minor <= v
		case "<":
			ok = minor < v
		case "~=", "~":
			ok = minor >= v
		default:
			ok = minor == v
		}
		if !ok {
			return false
		}
	}
	return true
}

// pythonVersion takes the language from the version the project names, and adds Python as a tool when the image's does
// not fit.
func (a *analysis) pythonVersion(project, pinned string, hasProject, hasPinned bool) {
	imageMinor, _ := strconv.Atoi(strings.TrimPrefix(imagePythonText, "3."))
	switch m := requiresPython.FindStringSubmatch(project); {
	case hasPinned && pythonCompare.MatchString(pinned):
		v := "3." + pythonCompare.FindStringSubmatch(pinned)[2]
		a.language(imagePython, ".python-version", ".python-version names Python "+v+".")
		if v != imagePythonText {
			a.add("python", v, ".python-version", ".python-version names Python "+v+".")
		}
	case m != nil:
		a.language(imagePython, "pyproject.toml", "The project requires Python "+Clean(m[1])+".")
		if !pythonAllows(m[1], imageMinor) {
			version := ""
			for _, minor := range []int{12, 14} {
				if pythonAllows(m[1], minor) {
					version = "3." + strconv.Itoa(minor)
					break
				}
			}
			if version == "" {
				a.hint("pyproject.toml", "requires-python is %s. The image has Python %s.", Clean(m[1]), imagePythonText)
			} else {
				a.add("python", version, "pyproject.toml", "requires-python does not admit the image's Python "+imagePythonText+".")
			}
		}
	default:
		file := "requirements.txt"
		if hasProject {
			file = "pyproject.toml"
		}
		a.language(imagePython, file, "The project is written in Python.")
	}
}

func (a *analysis) python() {
	project, hasProject := a.files["pyproject.toml"]
	requirements, hasRequirements := a.files["requirements.txt"]
	pinned, hasPinned := a.files[".python-version"]
	if !hasProject && !hasRequirements && !hasPinned {
		return
	}
	a.pythonVersion(project, pinned, hasProject, hasPinned)
	names := map[string]map[string]bool{"requirements.txt": {}, "pyproject.toml": {}}
	for _, m := range requirement.FindAllStringSubmatch(requirements, 1000) {
		names["requirements.txt"][strings.ToLower(m[1])] = true
	}
	// A dependency is a quoted requirement in a list, or a key of a Poetry table.
	for _, re := range []*regexp.Regexp{quotedName, tomlKey} {
		for _, m := range re.FindAllStringSubmatch(project, 1000) {
			names["pyproject.toml"][strings.ToLower(m[1])] = true
		}
	}
	for _, file := range sortedKeys(names) {
		a.driverServices("python", file, func(client string) bool { return names[file][client] })
		a.testcontainers(file)
	}
}

var javaVersions = []*regexp.Regexp{
	regexp.MustCompile(`<(?:java\.version|maven\.compiler\.release|maven\.compiler\.source|maven\.compiler\.target|release)>\s*(?:1\.)?([0-9]{1,3})\s*<`),
	regexp.MustCompile(`JavaLanguageVersion\.of\(\s*["']?([0-9]{1,3})`),
	regexp.MustCompile(`(?:sourceCompatibility|targetCompatibility)\s*=?\s*(?:JavaVersion\.VERSION_(?:1_)?|["']?(?:1\.)?)([0-9]{1,3})`),
}

func (a *analysis) jvm() {
	for _, file := range []string{"pom.xml", "build.gradle", "build.gradle.kts"} {
		content, ok := a.files[file]
		if !ok {
			continue
		}
		version, reason := "", "The project builds with Java."
		for _, re := range javaVersions {
			if m := re.FindStringSubmatch(content); m != nil {
				major, _ := strconv.Atoi(m[1])
				reason = "The project asks for Java " + m[1] + "."
				// A newer JDK builds for an older release.
				switch {
				case major > 25:
					version = m[1]
				case major > 21:
					version = "25"
				default:
					version = "21"
				}
				break
			}
		}
		a.add("java", version, file, reason)
		a.needsRoom(file, "Java builds need memory.")
		a.driverServices("jvm", file, func(client string) bool { return strings.Contains(content, client) })
		a.testcontainers(file)
	}
}

func (a *analysis) rust() {
	for _, file := range []string{"rust-toolchain.toml", "rust-toolchain", "Cargo.toml"} {
		if _, ok := a.files[file]; ok {
			a.add("rust", "", file, "The project is written in Rust.")
			a.needsRoom(file, "Rust builds need memory.")
			a.testcontainers("Cargo.toml")
			return
		}
	}
}

func (a *analysis) dotnet() {
	if _, ok := a.files["global.json"]; !ok {
		return
	}
	major, _, _ := strings.Cut(stringOf(objectOf(a.object("global.json")["sdk"])["version"]), ".")
	a.add("dotnet", major, "global.json", "The project is written for .NET.")
	a.needsRoom("global.json", ".NET builds need memory.")
}

func (a *analysis) php() {
	if _, ok := a.files["composer.json"]; !ok {
		return
	}
	require := objectOf(a.object("composer.json")["require"])
	a.add("php", "", "composer.json", "The project is written in PHP.")
	if v := stringOf(require["php"]); v != "" {
		a.hint("composer.json", "composer.json asks for PHP %s.", Clean(v))
	}
	a.driverServices("composer.json", "composer.json", func(client string) bool { _, ok := require[client]; return ok })
}

var gem = regexp.MustCompile(`(?m)^[ \t]*gem[ \t]+["']([A-Za-z0-9._-]+)["']`)

func (a *analysis) ruby() {
	content, ok := a.files["Gemfile"]
	version, pinned := a.files[".ruby-version"]
	if !ok && !pinned {
		return
	}
	file := "Gemfile"
	if !ok {
		file = ".ruby-version"
	}
	a.add("ruby", "", file, "The project is written in Ruby.")
	if pinned {
		a.hint(".ruby-version", ".ruby-version names Ruby %s.", Clean(strings.TrimSpace(version)))
	}
	gems := map[string]bool{}
	for _, m := range gem.FindAllStringSubmatch(content, 500) {
		gems[m[1]] = true
	}
	a.driverServices("Gemfile", "Gemfile", func(client string) bool { return gems[client] })
	a.testcontainers("Gemfile")
}

// containerLanguages are the languages of the devcontainer images and features.
var containerLanguages = map[string]string{
	"go": "go", "javascript-node": "node", "typescript-node": "node", "node": "node", "python": "python", "java": "java",
	"rust": "rust", "dotnet": "dotnet", "php": "php", "ruby": "ruby", "cpp": "cpp",
}

var hostMemory = regexp.MustCompile(`(?i)^([0-9]{1,6})\s*(tb|gb|mb|kb)?$`)

func (a *analysis) devcontainer() {
	file := ".devcontainer/devcontainer.json"
	if _, ok := a.files[file]; !ok {
		file = ".devcontainer.json"
	}
	config := a.object(file)
	if config == nil {
		return
	}
	if image := stringOf(config["image"]); image != "" && len(image) <= 300 {
		repo, _ := repository(image)
		if name, ok := strings.CutPrefix(repo, "mcr.microsoft.com/devcontainers/"); ok {
			a.containerLanguage(file, name, "", "The devcontainer image is for "+Clean(name)+".")
		}
	}
	features := objectOf(config["features"])
	for _, key := range sortedKeys(features) {
		repo, _ := repository(key)
		name, ok := strings.CutPrefix(repo, "ghcr.io/devcontainers/features/")
		if !ok {
			continue
		}
		version := stringOf(objectOf(features[key])["version"])
		if version == "latest" || version == "lts" {
			version = ""
		}
		a.containerLanguage(file, name, version, "The devcontainer adds "+Clean(name)+".")
	}
	host := objectOf(config["hostRequirements"])
	var cpus float64
	if json.Unmarshal(host["cpus"], &cpus) == nil && cpus > 0 {
		a.cpus, a.host = int(min(math.Ceil(cpus), 1024)), file
	}
	if m := hostMemory.FindStringSubmatch(stringOf(host["memory"])); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		unit := map[string]int64{"": 1, "kb": 1 << 10, "mb": 1 << 20, "gb": 1 << 30, "tb": 1 << 40}[strings.ToLower(m[2])]
		a.memory, a.host = min(n, (1<<60)/unit)*unit, file
	}
}

// containerLanguage takes a language of a devcontainer. A bundled image holds Go, Node.js and Python; the other
// languages are tools.
func (a *analysis) containerLanguage(file, name, version, reason string) {
	switch language := containerLanguages[name]; language {
	case "":
	case imageGo, imagePython:
		a.language(language, file, reason)
	case imageNode:
		a.language(language, file, reason)
		major, _, _ := strings.Cut(version, ".")
		if major != "" && major != strconv.Itoa(imageNodeMajor) {
			a.add("node", major, file, reason)
		}
	case "java":
		a.add(language, version, file, reason)
	default:
		a.add(language, "", file, reason)
	}
}
