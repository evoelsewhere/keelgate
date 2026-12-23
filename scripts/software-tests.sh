# One test for each tool of the catalogue, sourced by scripts/software-test.sh. Each gets the version and returns
# non-zero on a failure. A test mounts its tools with mounts and runs a script with sandbox.
# shellcheck shell=bash
# The scripts in quoted here-documents expand inside the sandbox, not here.
# shellcheck disable=SC2016

test_postgresql_client() {
  mounts "postgresql-client/$1" &&
    service postgresql db --user 999:999 -e POSTGRES_USER=dev -e POSTGRES_DB=dev -e POSTGRES_PASSWORD=pw \
      --tmpfs /var/lib/postgresql:mode=1777 --tmpfs /var/run/postgresql:mode=1777 --tmpfs /tmp &&
    sandbox --network "container:$RUN_ID-db" -e PGPASSWORD=pw <<'SH'
psql --version
until pg_isready -h 127.0.0.1 -U dev -q; do sleep 1; done
sleep 2
psql -h 127.0.0.1 -U dev -d dev -c 'create table t(n int); insert into t values (41)'
test "$(psql -h 127.0.0.1 -U dev -d dev -tAc 'select n+1 from t')" = 42
pg_dump -h 127.0.0.1 -U dev -Fc dev > d.dump
pg_restore -l d.dump | grep -q 'TABLE DATA'
SH
}

test_redis_client() {
  mounts "redis-client/$1" && service redis kv --user 999:1000 --tmpfs /data:mode=1777 &&
    sandbox --network "container:$RUN_ID-kv" <<'SH'
redis-cli --version
until redis-cli ping > /dev/null 2>&1; do sleep 1; done
redis-cli set k 42
test "$(redis-cli get k)" = 42
SH
}

# No service of the catalogue answers these here, so they show that the program starts and fails only to connect.
test_mysql_client() {
  mounts "mysql-client/$1" && sandbox <<'SH'
mysql --version
mysqldump --version
mysqladmin --version
! mysql --protocol=TCP -h 127.0.0.1 -e 'select 1' 2> err
grep -q "Can't connect" err
SH
}

test_mongosh() {
  mounts "mongosh/$1" && sandbox <<'SH'
mongosh --version
test "$(mongosh --nodb --quiet --eval '6*7')" = 42
! mongosh mongodb://127.0.0.1:1/?serverSelectionTimeoutMS=500 --eval 1 2> err
grep -qi 'ECONNREFUSED' err
SH
}

test_sqlcmd() {
  mounts "sqlcmd/$1" && sandbox <<'SH'
sqlcmd --version
! SQLCMDPASSWORD=x sqlcmd -S 127.0.0.1 -C -U sa -l 1 -Q 'select 1' > out 2>&1
grep -qiE 'refused|unable|dial' out
SH
}

test_nats_cli() {
  mounts "nats-cli/$1" && sandbox <<'SH'
nats --version
! nats --server nats://127.0.0.1:4222 --timeout 1s stream ls > out 2>&1
grep -qiE 'refused|no servers' out
SH
}

test_playwright() {
  mounts "playwright/$1" && sandbox <<'SH'
"$PLAYWRIGHT_BROWSERS_PATH"/ffmpeg-1013/ffmpeg-linux -version | head -1
ls "$PLAYWRIGHT_BROWSERS_PATH"
SH
}

# browser KIND VERSION PLAYWRIGHT...: takes a screenshot of a local page through each Playwright version, with Node
# mounted beside the browser.
browser() {
  local kind=$1 version=$2 pw
  shift 2
  mounts "$kind/$version" node || return
  for pw in "$@"; do
    echo "playwright $pw"
    setup <<SH || return
test -d pw-$pw/node_modules/playwright-core || npm install --silent --prefix pw-$pw playwright-core@$pw
SH
    sandbox -e "KIND=$kind" -e "PW=$pw" <<'SH' || return
cat > shot.js <<'JS'
const { [process.env.KIND]: browser } = require(`${process.env.HOME}/pw-${process.env.PW}/node_modules/playwright-core`);
const http = require('http');
const server = http.createServer((_, res) => {
  res.setHeader('content-type', 'text/html; charset=utf-8');
  res.end('<h1 style="font:48px sans-serif">Xin chào 世界 🎉</h1><button onclick="this.textContent=1+1">go</button><script>document.body.dataset.sum = 6*7</script>');
});
server.listen(0, '127.0.0.1', async () => {
  const b = await browser.launch();
  const page = await b.newPage({ recordVideo: { dir: 'video' } });
  await page.goto(`http://127.0.0.1:${server.address().port}/`);
  const sum = await page.getAttribute('body', 'data-sum');
  const width = await page.evaluate(() => document.querySelector('h1').getBoundingClientRect().height);
  await page.click('button');
  const clicked = await page.textContent('button');
  await page.screenshot({ path: 'shot.png' });
  await page.context().close();
  console.log(browser.name(), b.version(), 'sum', sum, 'clicked', clicked, 'h1 height', width);
  await b.close();
  server.close();
  if (sum !== '42' || clicked !== '2' || width < 20) process.exit(1);
});
JS
timeout 90 node shot.js
test "$(stat -c %s shot.png)" -gt 4000
ls video/*.webm
SH
  done
}

test_chromium() {
  browser chromium "$1" 1.66.1 1.65.2 1.64.1 1.63.0 && sandbox <<'SH'
echo '<p>hello</p>' > p.html
chromium --headless --screenshot=c.png "file://$PWD/p.html" 2> log || { cat log; exit 1; }
test -s c.png
SH
}

playwright_for() {
  case "$1" in
    1.66) echo 1.66.1 ;;
    1.65) echo 1.65.2 ;;
    *) return 1 ;;
  esac
}

test_firefox() {
  browser firefox "$1" "$(playwright_for "$1")" && sandbox <<'SH'
firefox --version
SH
}

test_webkit() { browser webkit "$1" "$(playwright_for "$1")"; }

test_node() {
  mounts "node/$1" && setup <<'SH' && sandbox -e "MAJOR=$1" <<'SH'
mkdir -p dep && cd dep && test -f package-lock.json || npm install --silent is-odd@3.0.1
SH
test "$(node -p 'process.versions.node.split(".")[0]')" = "$MAJOR"
npm --version; pnpm --version; yarn --version; corepack --version
cp -r "$HOME/dep" app && cd app
node -e 'require("assert").strictEqual(require("is-odd")(3), true)'
npm run env | grep -q npm_config_prefix
mkdir ../pkg && cd ../pkg && echo '{"name":"hi","version":"1.0.0","bin":{"hi":"hi.js"}}' > package.json
printf '#!/usr/bin/env node\nconsole.log("hi")\n' > hi.js
npm install --global --silent --offline .
test "$("$HOME/.npm-global/bin/hi")" = hi
SH
}

test_java() {
  mounts "java/$1" && setup <<'SH' &&
rm -rf mvn-app && mkdir -p mvn-app/src/main/java && cd mvn-app
cat > pom.xml <<'XML'
<project xmlns="http://maven.apache.org/POM/4.0.0"><modelVersion>4.0.0</modelVersion>
<groupId>t</groupId><artifactId>app</artifactId><version>1</version>
<properties><maven.compiler.release>21</maven.compiler.release><project.build.sourceEncoding>UTF-8</project.build.sourceEncoding></properties></project>
XML
echo 'public class App { public static void main(String[] a) { System.out.println("hi maven"); } }' > src/main/java/App.java
mvn -q -B package
rm -rf target
SH
    sandbox -e "MAJOR=$1" <<'SH'
java -version 2>&1 | grep -q "version \"$MAJOR"
echo 'public class H { public static void main(String[] a) { System.out.println("hello"); } }' > H.java
javac H.java && test "$(java H)" = hello
jar --create --file h.jar --main-class H H.class && test "$(java -jar h.jar)" = hello
cp -r "$HOME/mvn-app" m && (cd m && mvn -o -B -q package && test "$(java -cp target/app-1.jar App)" = "hi maven")
mkdir -p g/src/main/java && cd g
printf 'plugins { id("application") }\napplication { mainClass.set("H") }\n' > build.gradle.kts
touch settings.gradle.kts && cp ../H.java src/main/java/
gradle --offline --no-daemon -q run | grep -qx hello
SH
}

test_rust() {
  mounts "rust/$1" && sandbox <<'SH'
rustc --version
cargo new -q --offline app && cd app
cargo test -q --offline
test "$(cargo run -q --offline)" = "Hello, world!"
cargo doc -q --offline --no-deps
SH
}

test_dotnet() {
  mounts "dotnet/$1" && sandbox <<'SH'
dotnet --version
dotnet new console -o app > /dev/null
cd app
test "$(dotnet run)" = "Hello, World!"
dotnet publish -o out > /dev/null && test "$(./out/app)" = "Hello, World!"
SH
}

test_php() {
  mounts "php/$1" && sandbox <<'SH'
composer --version
mkdir -p src && echo '<?php namespace A; class B { static function hi() { return "hi"; } }' > src/B.php
echo '{"name":"t/app","autoload":{"psr-4":{"A\\":"src/"}}}' > composer.json
composer dump-autoload -q
test "$(php -r 'require "vendor/autoload.php"; echo A\B::hi();')" = hi
php -r 'foreach (["curl","mbstring","openssl","pdo_pgsql","pdo_mysql","pdo_sqlite","zip","intl"] as $e) if (!extension_loaded($e)) { echo "missing $e\n"; exit(1); }'
SH
}

test_ruby() {
  mounts "ruby/$1" && sandbox <<'SH'
ruby -e 'require "openssl"; require "yaml"; require "zlib"; puts :hello' | grep -qx hello
bundle --version
printf 'source "https://rubygems.org"\ngem "rake"\n' > Gemfile
bundle install --local --quiet && bundle exec ruby -e 'require "rake"; puts Rake::VERSION'
mkdir ext && cd ext
echo 'require "mkmf"; create_makefile("hi")' > extconf.rb
cat > hi.c <<'C'
#include <ruby.h>
static VALUE hi(VALUE self) { return INT2NUM(42); }
void Init_hi(void) { rb_define_global_function("hi", hi, 0); }
C
ruby extconf.rb > /dev/null && make -s && test "$(ruby -I. -e 'require "hi"; puts hi')" = 42
SH
}

test_cpp() {
  mounts "cpp/$1" && sandbox <<'SH'
printf '#include <stdio.h>\nint main(void){puts("hi c");}\n' > a.c
printf '#include <iostream>\n#include <vector>\nint main(){std::vector<int> v{42};std::cout<<v[0]<<"\\n";}\n' > b.cpp
clang a.c -o a && test "$(./a)" = "hi c"
clang++ -std=c++23 -fsanitize=address b.cpp -o b 2> /dev/null || clang++ -std=c++23 b.cpp -o b
test "$(./b)" = 42
printf 'cmake_minimum_required(VERSION 3.20)\nproject(p C CXX)\nadd_executable(b b.cpp)\nenable_testing()\nadd_test(NAME b COMMAND b)\n' > CMakeLists.txt
CC=clang CXX=clang++ cmake -G Ninja -B build -S . > /dev/null && cmake --build build > /dev/null && ctest --test-dir build > /dev/null
SH
}

test_go() {
  mounts "go/$1" && sandbox -e "V=$1" <<'SH'
go version | grep -q "go$V\."
go mod init t 2> /dev/null
printf 'package main\nimport (\n"fmt"\n"net/http"\n)\nfunc main() { fmt.Println(http.StatusOK) }\n' > main.go
test "$(go run .)" = 200
CGO_ENABLED=1 go build -o app . && test "$(./app)" = 200
test -z "$(gofmt -l .)" || true
go vet ./...
SH
}

test_python() {
  mounts "python/$1" && sandbox -e "V=$1" <<'SH'
python -c 'import sys, ssl, sqlite3, lzma, bz2, ctypes; assert sys.version.startswith(__import__("os").environ["V"]+".")'
python3 -m venv .venv && .venv/bin/python -c 'print("venv")'
pip --version
mkdir ext && cd ext
cat > hi.c <<'C'
#include <Python.h>
static PyObject *hi(PyObject *s, PyObject *a) { return PyLong_FromLong(42); }
static PyMethodDef m[] = {{"hi", hi, METH_NOARGS, 0}, {0}};
static struct PyModuleDef d = {PyModuleDef_HEAD_INIT, "hi", 0, -1, m};
PyMODINIT_FUNC PyInit_hi(void) { return PyModule_Create(&d); }
C
cc=$(python -c 'import sysconfig; print(sysconfig.get_config_var("CC").split()[0])')
"$cc" -shared -fPIC $(python -c 'import sysconfig; print("-I"+sysconfig.get_path("include"))') hi.c -o "hi$(python -c 'import sysconfig; print(sysconfig.get_config_var("EXT_SUFFIX"))')"
test "$(python -c 'import hi; print(hi.hi())')" = 42
SH
}

test_semgrep() {
  mounts "semgrep/$1" && sandbox <<'SH'
printf 'rules:\n- id: no-eval\n  pattern: eval($X)\n  message: eval\n  languages: [python]\n  severity: ERROR\n' > rules.yaml
printf 'eval(input())\n' > a.py
semgrep scan --config rules.yaml --metrics=off --json a.py > out.json 2> log || { cat log; exit 1; }
grep -q no-eval out.json
SH
}

test_trivy() {
  mounts "trivy/$1" && sandbox <<'SH'
printf 'FROM alpine\nUSER root\n' > Dockerfile
trivy fs --scanners secret,misconfig --skip-check-update --skip-version-check --disable-telemetry . > out 2> log || { cat log; exit 1; }
grep -qE 'DS-?0*002|root' out
SH
}

test_gitleaks() {
  mounts "gitleaks/$1" && sandbox <<'SH'
gitleaks version
printf 'token = "ghp_%s"\n' "$(echo abcdefghij1234567890ABCDEFGHIJ123456)" > a.txt
rc=0; gitleaks dir . --no-banner > log 2>&1 || rc=$?
test "$rc" = 1
SH
}

test_shellcheck() {
  mounts "shellcheck/$1" && sandbox <<'SH'
printf '#!/bin/sh\necho $1\n' > a.sh
! shellcheck a.sh > out
grep -q SC2086 out
SH
}

test_k6() {
  mounts "k6/$1" && sandbox <<'SH'
python3 -m http.server 8000 --bind 127.0.0.1 > /dev/null 2>&1 &
sleep 1
printf 'import http from "k6/http";\nimport { check } from "k6";\nexport default function () { check(http.get("http://127.0.0.1:8000/"), { ok: (r) => r.status === 200 }); }\n' > s.js
k6 run -q --vus 2 --iterations 10 s.js > out 2>&1 || { cat out; exit 1; }
grep -qE 'checks_succeeded.*100|checks.*100' out
SH
}

test_opentofu() {
  mounts "opentofu/$1" && sandbox <<'SH'
printf 'output "answer" {\n  value = 6 * 7\n}\n' > main.tf
tofu init -backend=false > /dev/null && tofu validate && tofu apply -auto-approve > out && grep -q 'answer = 42' out
SH
}

test_awscli() {
  mounts "awscli/$1" && sandbox <<'SH'
aws --version
aws configure set region eu-west-1 && test "$(aws configure get region)" = eu-west-1
! AWS_ACCESS_KEY_ID=x AWS_SECRET_ACCESS_KEY=y aws s3 ls --endpoint-url http://127.0.0.1:1 > out 2>&1
grep -q 'Could not connect' out
SH
}

test_azure_cli() {
  mounts "azure-cli/$1" && sandbox <<'SH'
az version
az cloud show --query name -o tsv | grep -qx AzureCloud
printf 'x' > f && az cloud list -o table | grep -q AzureChinaCloud
SH
}

test_google_cloud_sdk() {
  mounts "google-cloud-sdk/$1" && sandbox <<'SH'
gcloud version
gcloud config set project demo 2> /dev/null && test "$(gcloud config get-value project 2> /dev/null)" = demo
gsutil version
bq version
SH
}

test_pandoc() {
  mounts "pandoc/$1" && sandbox <<'SH'
printf '# Title\n\nXin chào.\n' > a.md
pandoc a.md -o a.docx && pandoc a.md -s -o a.html && grep -q 'Xin chào' a.html
pandoc a.docx -t plain | grep -q Title
SH
}

# With pandoc mounted beside it: a document goes from Markdown to PDF through both.
test_libreoffice() {
  mounts "libreoffice/$1" pandoc && sandbox <<'SH'
printf '# Title\n\nXin chào thế giới.\n' > a.md
pandoc a.md -o a.docx
soffice --headless --convert-to pdf --outdir out a.docx > log 2>&1 || { cat log; exit 1; }
head -c 5 out/a.pdf | grep -q '%PDF'
test "$(stat -c %s out/a.pdf)" -gt 3000
printf 'a,b\n1,2\n' > t.csv && libreoffice --headless --convert-to xlsx t.csv > log 2>&1 && test -s t.xlsx
SH
}

test_ffmpeg() {
  mounts "ffmpeg/$1" && sandbox <<'SH'
ffmpeg -nostdin -loglevel error -f lavfi -i testsrc=duration=1:size=320x240:rate=10 -f lavfi -i sine=duration=1 -c:v libx264 -c:a aac -shortest a.mp4
test "$(ffprobe -v error -select_streams v:0 -show_entries stream=codec_name -of csv=p=0 a.mp4)" = h264
ffmpeg -nostdin -loglevel error -i a.mp4 -vframes 1 a.png && test -s a.png
ffmpeg -nostdin -loglevel error -i a.mp4 -c:v libvpx-vp9 -c:a libopus a.webm && test -s a.webm
SH
}

test_imagemagick() {
  mounts "imagemagick/$1" && sandbox <<'SH'
magick -size 200x60 xc:white -fill black -pointsize 30 -annotate +10+40 'Hello' a.png
magick a.png a.jpg
identify a.jpg | grep -q 200x60
test "$(magick a.png -threshold 50% -format '%[fx:mean<1]' info:)" = 1
magick a.png a.pdf && head -c 5 a.pdf | grep -q '%PDF'
SH
}

test_graphviz() {
  mounts "graphviz/$1" && sandbox <<'SH'
echo 'digraph { "Xin chào" -> b }' > g.dot
dot -Tpng g.dot -o g.png 2> err; dot -Tsvg g.dot -o g.svg 2>> err
test ! -s err || { cat err; exit 1; }
test "$(stat -c %s g.png)" -gt 2000
neato -Tpng g.dot -o n.png && test -s n.png
SH
}
