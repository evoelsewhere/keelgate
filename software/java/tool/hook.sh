# Java reads neither HTTPS_PROXY nor the system's CA bundle. The launcher itself is wrapped, so that a project's own
# gradlew and mvnw, which run $JAVA_HOME/bin/java, reach the proxy too.
# shellcheck shell=bash
bin=$T/env/lib/jvm/bin
mv "$bin/java" "$bin/java.real"
install -m 0755 /src/tool/java-launcher.sh "$bin/java"
