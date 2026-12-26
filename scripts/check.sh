#!/bin/sh
# Runs the checks in Docker, so no local Go or Node installation is needed.
# CI (.github/workflows/ci.yml) calls the same script, so a green local run
# means a green CI run.
#
#   scripts/check.sh            the default checks, in this order:
#   scripts/check.sh fmt        gofmt
#   scripts/check.sh vet        go vet
#   scripts/check.sh lint       golangci-lint (.golangci.yml)
#   scripts/check.sh tidy       go mod tidy -diff
#   scripts/check.sh verify     go mod verify
#   scripts/check.sh test       go test -race -shuffle=on, prints the coverage
#                               total (no threshold)
#   scripts/check.sh lint-js    Biome linter on web/js and web/sw.js
#                               (biome.json; warnings fail, no npm)
#   scripts/check.sh types      type check of web/js and web/sw.js from JSDoc
#                               (TypeScript as a checker only, tsconfig*.json;
#                               installed from e2e/package-lock.json, npm
#                               runs in the container only)
#   scripts/check.sh js         front-end unit tests (web/js/**/*.test.js,
#                               node --test, no npm packages)
#   scripts/check.sh smoke      build-site against example-instance/ and a
#                               0.15.0 copy of it (migrated in memory), every
#                               command on its own and in the one binary; the
#                               Go version of the Containerfile matches the
#                               test image, and every module of go.mod is in
#                               backend/THIRD-PARTY-NOTICES.txt
#   scripts/check.sh vuln       govulncheck
#
#   scripts/check.sh workflows  actionlint and zizmor on the workflows, tests
#                               of scripts/release-guard.sh
#   scripts/check.sh containerfiles  hadolint (.hadolint.yaml) and the Docker
#                               build checks on the Containerfile and the
#                               Dockerfiles
#   scripts/check.sh image      build the image, try its health check and
#                               licence files, scan it and the Containerfile
#                               with Trivy
#   scripts/check.sh pushed     scan a pushed image with Trivy, every
#                               platform in CHECK_PLATFORMS (default
#                               linux/amd64 linux/arm64); CHECK_IMAGE names
#                               it, e.g. ghcr.io/<owner>/<repo>@sha256:...
#
#   scripts/check.sh e2e        browser tests (e2e/, Playwright on Chromium,
#                               Firefox and WebKit) against a site built
#                               from example-instance/ and served by the
#                               image, once per interface language with the
#                               other one as a further language
#                               (E2E_LANGUAGES, default "de en"); npm runs
#                               in the container only.
#                               Without E2E_ARGS, path.spec.js then runs
#                               against the instance under a path.
#                               E2E_ARGS goes to playwright test, e.g.
#                               E2E_ARGS="--project=firefox list.spec.js"
#
#   scripts/check.sh fuzz       run every fuzz target for FUZZ_TIME each
#                               (default 30s); FUZZ_TARGET=FuzzParseICal
#                               runs only that one. FUZZ_PARALLEL sets
#                               the workers (default 4). Failing inputs land
#                               in testdata/fuzz/ next to the package and
#                               then run with every go test.
#
#   scripts/check.sh bench      run the benchmarks on BENCH_BASE (default
#                               origin/main) and on the working tree,
#                               compare them with benchstat; never fails,
#                               warns about slowdowns above BENCH_THRESHOLD
#                               percent (default 15)
#
#   scripts/check.sh clean      remove the images and leftover containers of
#                               this checkout (not the shared caches)
#
# Several checkouts (git worktrees) can run the checks at the same time. The
# images and containers carry the id of the checkout, a checksum of its path
# (CHECK_ID overrides it): openlitfass:e2e-<id>, openlitfass:check-<id> and
# ol-e2e-site-<id>-<pid>. All have the label openlitfass.checkout=<path>:
#   docker images --filter label=openlitfass.checkout
#   docker ps -a --filter label=openlitfass.checkout
# npm modules go into anonymous volumes that are removed with their
# container. Only the caches are shared, all safe for parallel use:
# ol-gocache, ol-gomod, ol-lintcache and ol-trivycache (volumes; Trivy runs
# wait for each other through a lock in it).
#
# Works from any directory, in Git Bash on Windows as well. Set GH_TOKEN to
# let zizmor run its online audits too. With CHECK_SARIF_DIR set (CI),
# workflows and image also write SARIF reports there for code scanning.
set -eu

# Tool versions. The golang, golangci-lint, actionlint, zizmor, Trivy, hadolint, Node and
# Biome images are pinned by version and digest in scripts/check-tools/Dockerfile,
# which Dependabot updates. The Go image matches the go line of backend/go.mod
# (GOTOOLCHAIN=local makes a too old image fail instead of downloading Go).
# CHECK_GOCACHE_DIR and CHECK_GOMOD_DIR (CI) mount host directories as the Go
# build and module caches instead of the named Docker volumes.
#
# Dependabot does not see the two tools below (run by go run); update them by
# hand. For an image: docker buildx imagetools inspect <image>:<tag> and use
# the Digest of the index.
GOVULNCHECK_VERSION=v1.10.0
BENCHSTAT_VERSION=v0.0.0-20261117185222-4febdb082b2c # golang.org/x/perf has no tags

# Keep Git Bash from rewriting container paths such as /src.
export MSYS_NO_PATHCONV=1

repo=$(cd "$(dirname "$0")/.." && pwd)
# Docker Desktop on Windows needs C:/... rather than /c/...
host_repo=$(cd "$repo" && { pwd -W 2>/dev/null || pwd; })

# Names that one checkout must not share with another, see above.
CHECK_ID=${CHECK_ID:-$(printf '%s' "$host_repo" | cksum | cut -d ' ' -f 1)}
checkout_label="openlitfass.checkout=$host_repo"
e2e_image="openlitfass:e2e-$CHECK_ID"
# Image tag for the local scan; CI's image.yml scans its own build.
CHECK_IMAGE=${CHECK_IMAGE:-openlitfass:check-$CHECK_ID}

tool_image() {
	sed -n "s/^FROM \([^ ]*\) AS $1\$/\1/p" "$repo/scripts/check-tools/Dockerfile"
}
actionlint_image=$(tool_image actionlint)
zizmor_image=$(tool_image zizmor)
trivy_image=$(tool_image trivy)
node_image=$(tool_image node)
biome_image=$(tool_image biome)
hadolint_image=$(tool_image hadolint)
# Debian rather than Alpine: the race detector needs cgo and gcc.
go_image=$(tool_image golang)
golangci_lint_image=$(tool_image golangci-lint)

gocache=${CHECK_GOCACHE_DIR:-ol-gocache}
gomod=${CHECK_GOMOD_DIR:-ol-gomod}

go_run() {
	docker run --rm \
		-e GOTOOLCHAIN=local \
		-v "$host_repo:/src" \
		-v "$gocache:/root/.cache/go-build" \
		-v "$gomod:/go/pkg/mod" \
		-w "${GO_WORKDIR:-/src/backend}" \
		"$go_image" "$@"
}

check_fmt() {
	go_run sh -c 'out=$(gofmt -l .); if [ -n "$out" ]; then echo "Not gofmt-formatted:"; echo "$out"; exit 1; fi'
}

check_vet() {
	go_run go vet ./...
}

check_lint() {
	docker run --rm \
		-v "$host_repo:/src" \
		-v "$gomod:/go/pkg/mod" \
		-v ol-lintcache:/root/.cache \
		-w /src/backend \
		"$golangci_lint_image" \
		golangci-lint run --config ../.golangci.yml ./...
}

check_tidy() {
	go_run go mod tidy -diff
}

check_verify() {
	go_run go mod verify
}

# Coverage is measured and shown only; there is no threshold yet.
check_test() {
	out=$(mktemp)
	if ! go_run sh -c 'go test -race -shuffle=on -coverpkg=./internal/... -coverprofile=/tmp/cover.out ./... && go tool cover -func=/tmp/cover.out | tail -n 1' >"$out" 2>&1; then
		cat "$out"
		rm -f "$out"
		return 1
	fi
	cat "$out"
	total=$(sed -n 's/^total:.*[[:space:]]\([0-9.]*%\)[[:space:]]*$/\1/p' "$out")
	rm -f "$out"
	if [ -n "${GITHUB_STEP_SUMMARY:-}" ] && [ -n "$total" ]; then
		echo "Go test coverage (statements): **$total**" >>"$GITHUB_STEP_SUMMARY"
	fi
}

# The image's entry point is biome.
check_lint_js() {
	docker run --rm -v "$host_repo:/src:ro" -w /src "$biome_image" \
		lint --error-on-warnings
}

# The modules go into an anonymous volume (--rm removes it): npm ci installs
# from scratch anyway, and no other run can empty it. Both projects run, also
# after a finding.
check_types() {
	docker run --rm -v "$host_repo:/src" -v /src/e2e/node_modules -w /src/e2e \
		"$node_image" \
		sh -c 'npm ci --ignore-scripts && npm audit signatures || exit 1
			status=0
			for project in web sw; do npx --no-install tsc -p "../tsconfig.$project.json" || status=1; done
			exit "$status"'
}

check_js() {
	docker run --rm -v "$host_repo:/src:ro" -w /src "$node_image" \
		node --test --test-forbid-only "web/js/**/*.test.js"
}

# The release binary is built with the Go version the tests run with.
# Dependabot updates the two files in separate pull requests.
check_go_version() {
	release=$(sed -n 's/^FROM .* golang:\([0-9.]*\)-alpine@.* AS build.*/\1/p' "$repo/Containerfile")
	tested=$(printf '%s\n' "$go_image" | sed 's/^golang:\([0-9.]*\)@.*/\1/')
	if [ "$release" != "$tested" ]; then
		echo "Go versions differ: Containerfile builds with '$release', scripts/check-tools/Dockerfile tests with '$tested'" >&2
		return 1
	fi
}

# Every module required in go.mod has a heading line of its own in the notices
# file, which the image ships.
check_notices() {
	modules=$(awk '$1 == "require" && $2 != "(" { print $2 }
		$1 == "require" && $2 == "(" { block = 1; next }
		$1 == ")" { block = 0 }
		block && NF && $1 !~ /^\/\// { print $1 }' "$repo/backend/go.mod")
	for module in $modules; do
		tr -d '\r' <"$repo/backend/THIRD-PARTY-NOTICES.txt" | grep -qxF "$module" || {
			echo "$module (backend/go.mod) is missing in backend/THIRD-PARTY-NOTICES.txt" >&2
			return 1
		}
	done
}

check_smoke() {
	check_go_version || return 1
	check_notices || return 1
	go_run sh -c 'go run ./cmd/build-site -web ../web -out /tmp/site ../example-instance && test -f /tmp/site/index.html || exit 1
		go build -buildvcs=false -o /tmp/bin/ ./cmd/... && mkdir /tmp/links || exit 1
		cp -r ../example-instance /tmp/old &&
			sed -i "/\"schemaVersion\"/d; /\"language\"/d" /tmp/old/instance.json &&
			printf ":root { --color-fehler-500: #c1392b; }\n" >>/tmp/old/site/css/theme.css &&
			cp -r /tmp/old /tmp/old-before || exit 1
		/tmp/bin/build-site -web ../web -out /tmp/old-site /tmp/old 2>/tmp/old.log &&
			grep -q "level=ERROR msg=\"instance in an outdated format" /tmp/old.log &&
			grep -q -- "--color-danger-500" /tmp/old-site/css/theme.css &&
			diff -r /tmp/old-before /tmp/old || { echo "0.15.0 instance not migrated in memory"; cat /tmp/old.log; exit 1; }
		for cmd in fetch build-site serve; do
			ln -s /tmp/bin/openlitfass "/tmp/links/$cmd"
			for run in "/tmp/bin/$cmd" "/tmp/links/$cmd" "/tmp/bin/openlitfass $cmd"; do
				$run -version | grep -q "^openLitfass " || { echo "$run -version failed"; exit 1; }
				$run -h | grep -q "^  $cmd " || { echo "$run -h failed"; exit 1; }
			done
		done'
}

check_vuln() {
	go_run go run "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK_VERSION" ./...
}

workflow_files() {
	echo .github/workflows/*.yml example-instance/.github/workflows/*.yml
}

check_workflows() {
	sh "$repo/scripts/release-guard.test.sh"
	# shellcheck disable=SC2046 # word splitting of the file list is wanted
	docker run --rm -v "$host_repo:/src" -w /src \
		"$actionlint_image" -color $(cd "$repo" && workflow_files)
	# Without a token zizmor skips the audits that query GitHub.
	if [ -n "${GH_TOKEN:-}" ]; then
		set -- -e GH_TOKEN "$zizmor_image"
	else
		set -- "$zizmor_image" --offline
	fi
	if [ -n "${CHECK_SARIF_DIR:-}" ]; then
		docker run --rm -v "$host_repo:/src" -w /src "$@" \
			--min-severity low --format sarif .github example-instance/.github \
			>"$CHECK_SARIF_DIR/zizmor.sarif" || true
	fi
	docker run --rm -v "$host_repo:/src" -w /src "$@" \
		--min-severity low .github example-instance/.github
}

# The Containerfile and every Dockerfile in git.
container_files() {
	git ls-files | grep -E '(^|/)(Containerfile|Dockerfile)[^/]*$'
}

check_containerfiles() {
	# shellcheck disable=SC2046 # word splitting of the file list is wanted
	docker run --rm -v "$host_repo:/src:ro" -w /src "$hadolint_image" \
		hadolint --config .hadolint.yaml $(cd "$repo" && container_files)
	# The build checks read a file without building it.
	(cd "$repo" && container_files) | while read -r file; do
		docker build --check -f "$host_repo/$file" "$host_repo"
	done
}

# All checkouts share one database volume. flock lets one Trivy use it at a
# time: a second one updating the database crashes the first.
trivy() {
	if [ -n "${CHECK_SARIF_DIR:-}" ]; then
		set -- -v "$CHECK_SARIF_DIR:/out" "$trivy_image" /root/.cache/trivy/openlitfass.lock trivy "$@"
	else
		set -- "$trivy_image" /root/.cache/trivy/openlitfass.lock trivy "$@"
	fi
	docker run --rm \
		-v /var/run/docker.sock:/var/run/docker.sock \
		-v "$host_repo:/src:ro" \
		-v ol-trivycache:/root/.cache/trivy \
		--entrypoint flock \
		"$@"
}

# Runs the HEALTHCHECK command of the image with a wget that only prints the
# URL, once per form of OL_HEALTH_ADDR, all in one container.
check_healthcheck() {
	command=$(docker image inspect --format '{{index .Config.Healthcheck.Test 1}}' "$CHECK_IMAGE")
	# shellcheck disable=SC2016 # expanded by the shell in the container
	docker run --rm --entrypoint sh "$CHECK_IMAGE" -c '
		check() {
			got=$(env "$@" sh -c "wget() { echo \"\$2\" >&2; }; $command" 2>&1)
			if [ "$got" != "$want" ]; then echo "health check with $*: $got, want $want" >&2; exit 1; fi
		}
		command=$1
		want=http://127.0.0.1:8081/healthz
		check -u OL_HEALTH_ADDR
		check OL_HEALTH_ADDR=:8081
		check OL_HEALTH_ADDR=127.0.0.1:8081
		want=http://127.0.0.1:8080/healthz
		check OL_HEALTH_ADDR=
		want=http://127.0.0.1:9000/healthz
		check OL_HEALTH_ADDR=0.0.0.0:9000' healthcheck "$command"
}

check_image() {
	docker build -q -t "$CHECK_IMAGE" --label "$checkout_label" -f "$host_repo/Containerfile" "$host_repo" >/dev/null
	for cmd in fetch build-site serve; do
		docker run --rm "$CHECK_IMAGE" "$cmd" -h | grep -q "^  $cmd " || {
			echo "the image does not run $cmd" >&2
			return 1
		}
	done
	check_healthcheck || return 1
	docker run --rm --entrypoint sh "$CHECK_IMAGE" -c \
		'cd /usr/share/licenses/openlitfass && test -s LICENSE && test -s THIRD-PARTY-NOTICES.txt' || {
		echo "the image lacks its licence files" >&2
		return 1
	}
	if [ -n "${CHECK_SARIF_DIR:-}" ]; then
		trivy image --scanners vuln --ignore-unfixed --format sarif --output /out/trivy-image.sarif "$CHECK_IMAGE"
	fi
	# Only what can be fixed by an update; unfixed CVEs would block forever.
	trivy image --scanners vuln --severity CRITICAL,HIGH --ignore-unfixed --exit-code 1 "$CHECK_IMAGE"
	trivy config --severity CRITICAL,HIGH --exit-code 1 /src/Containerfile
}

check_pushed() {
	# Scan every platform, also after a finding, then fail once.
	failed=""
	for platform in ${CHECK_PLATFORMS:-linux/amd64 linux/arm64}; do
		echo "--- $platform"
		trivy image --image-src remote --platform "$platform" \
			--scanners vuln --severity CRITICAL,HIGH --ignore-unfixed --exit-code 1 "$CHECK_IMAGE" ||
			failed="$failed $platform"
	done
	if [ -n "$failed" ]; then
		echo "fixable CRITICAL/HIGH vulnerabilities on:$failed" >&2
		return 1
	fi
}

check_e2e() {
	playwright_image=$(tool_image playwright)
	version=$(sed -n 's/.*"@playwright\/test": "\([^"]*\)".*/\1/p' "$repo/e2e/package.json")
	case $playwright_image in
	*":v$version-noble@"*) ;;
	*)
		echo "@playwright/test $version (e2e/package.json) needs the image tag v$version-noble (scripts/check-tools/Dockerfile)" >&2
		return 1
		;;
	esac

	# "Today" of the instance, for its event dates and the browser clock.
	E2E_DATE=$(docker run --rm "$node_image" node -p \
		'new Intl.DateTimeFormat("sv-SE", { timeZone: "Europe/Berlin" }).format(new Date())')
	export E2E_DATE
	docker run --rm -e E2E_DATE -v "$host_repo:/src" -w /src/e2e "$node_image" \
		node prepare-instance.js .instance
	# The same under a path of a domain (e2e/path.spec.js).
	docker run --rm -e E2E_DATE -e E2E_BASE_URL=http://localhost:8080/calendar/ -v "$host_repo:/src" -w /src/e2e "$node_image" \
		node prepare-instance.js .instance-path

	docker build -q -t "$e2e_image" --label "$checkout_label" -f "$host_repo/Containerfile" "$host_repo" >/dev/null
	e2e_site=ol-e2e-site-$CHECK_ID-$$
	trap 'docker rm -f "$e2e_site" >/dev/null 2>&1 || true' EXIT

	# Every interface language in turn, all of them also after a failure.
	failed=""
	for language in ${E2E_LANGUAGES:-de en}; do
		echo "--- interface language $language"
		e2e_language "$language" .instance "${E2E_ARGS:-}" "" || failed="$failed $language"
	done
	case "${E2E_ARGS:-}" in
	"" | *path.spec*)
		echo "--- under a path"
		e2e_language de .instance-path "${E2E_ARGS:-path.spec.js}" /calendar/ || failed="$failed path"
		;;
	esac
	if [ -n "$failed" ]; then
		echo "browser tests failed in:$failed" >&2
		return 1
	fi
}

# Serves a prepared instance (below e2e/) in one language and runs the suite
# against it: e2e_language LANGUAGE INSTANCE ARGS BASE_PATH.
e2e_language() {
	# The other interface language below its prefix (e2e/language.spec.js).
	other=en
	if [ "$1" = en ]; then other=de; fi
	docker run -d --name "$e2e_site" --label "$checkout_label" -e OL_STATIC_PAGES=true -e OL_EMBED=true \
		-e OL_LANGUAGE="$1" -e OL_LANGUAGES="$other" \
		-v "$host_repo/e2e/$2:/instance:ro" \
		"$e2e_image" serve -interval 0 -public /tmp/public /instance >/dev/null
	tries=60
	until docker exec "$e2e_site" wget -qO /dev/null http://127.0.0.1:8080/healthz 2>/dev/null; do
		tries=$((tries - 1))
		if [ "$tries" -eq 0 ]; then
			docker logs "$e2e_site" >&2
			docker rm -f "$e2e_site" >/dev/null
			return 1
		fi
		sleep 1
	done

	# The tests share the server's network, so the site is on localhost, which
	# the service worker needs.
	status=0
	# shellcheck disable=SC2086 # word splitting of the arguments is wanted
	docker run --rm --ipc=host --network "container:$e2e_site" -e CI -e E2E_DATE -e E2E_LANGUAGE="$1" -e E2E_BASE_PATH="$4" \
		-v "$host_repo:/src" -v /src/e2e/node_modules -w /src/e2e \
		"$playwright_image" \
		sh -c 'npm ci --ignore-scripts && npm audit signatures && npx playwright test "$@"' e2e $3 || status=$?
	if [ "$status" -ne 0 ]; then docker logs "$e2e_site" >&2; fi
	docker rm -f "$e2e_site" >/dev/null
	return "$status"
}

check_fuzz() {
	# go test -fuzz takes one target of one package per run.
	go_run sh -c '
		for pkg in $(go list ./...); do
			for target in $(go test -list "^Fuzz" "$pkg" | grep "^Fuzz"); do
				if [ -n "$1" ] && [ "$1" != "$target" ]; then continue; fi
				echo "--- $target ($pkg)"
				go test -run "^\$" -fuzz "^$target\$" -fuzztime "$2" -parallel "$3" "$pkg" || exit 1
			done
		done' fuzz "${FUZZ_TARGET:-}" "${FUZZ_TIME:-30s}" "${FUZZ_PARALLEL:-4}"
}

check_bench() {
	base=${BENCH_BASE:-origin/main}
	count=${BENCH_COUNT:-10}
	threshold=${BENCH_THRESHOLD:-15}
	work="$repo/.bench" # gitignored; results stay for a look afterwards
	rm -rf "$work"
	mkdir -p "$work/base"
	(cd "$repo" && git archive "$base" backend web) | tar -x -C "$work/base"

	bench="go test -run '^\$' -bench . -count $count ./..."
	echo "base: $base"
	GO_WORKDIR=/src/.bench/base/backend go_run sh -c "$bench > /src/.bench/old.txt"
	echo "head: working tree"
	go_run sh -c "$bench > /src/.bench/new.txt"
	go_run go run "golang.org/x/perf/cmd/benchstat@$BENCHSTAT_VERSION" \
		base=/src/.bench/old.txt head=/src/.bench/new.txt >"$work/benchstat.txt"
	cat "$work/benchstat.txt"

	# Slower by more than the threshold in the time table, and significant
	# (benchstat prints "~" instead of a delta when it is not).
	prefix="warning:"
	if [ "${GITHUB_ACTIONS:-}" = true ]; then prefix="::warning::"; fi
	awk -v t="$threshold" -v p="$prefix" '
		/sec\/op/ { s = 1; next }
		/B\/op|allocs\/op/ { s = 0 }
		s && match($0, /\+[0-9.]+% \(p=/) {
			d = substr($0, RSTART + 1, RLENGTH - 1) + 0
			if (d > t) { print p " benchmark slower by more than " t "%: " $1 " (+" d "%)" }
		}' "$work/benchstat.txt"
}

# Removes only what carries this checkout's label or id. The image of an
# earlier build is left without a tag; prune removes those.
check_clean() {
	containers=$(docker ps -aq --filter "label=$checkout_label")
	if [ -n "$containers" ]; then
		# shellcheck disable=SC2086 # one id per line
		docker rm -f -v $containers
	fi
	for image in "$e2e_image" "openlitfass:check-$CHECK_ID"; do
		if docker image inspect "$image" >/dev/null 2>&1; then docker rmi "$image"; fi
	done
	docker image prune -f --filter "label=$checkout_label"
}

run() {
	echo "==> $1"
	# Function names cannot contain "-".
	"check_$(echo "$1" | tr - _)"
}

if [ $# -eq 0 ]; then
	set -- fmt vet lint tidy verify test lint-js types js smoke vuln
fi

for step in "$@"; do
	case $step in
	fmt | vet | lint | tidy | verify | test | lint-js | types | js | smoke | vuln | workflows | containerfiles | image | pushed | bench | fuzz | e2e) run "$step" ;;
	clean) run "$step" ;;
	*)
		echo "unknown check: $step (fmt, vet, lint, tidy, verify, test, lint-js, types, js, smoke, vuln, workflows, containerfiles, image, pushed, bench, fuzz, e2e, clean)" >&2
		exit 2
		;;
	esac
done
if [ "$*" != clean ]; then echo "==> all checks passed"; fi
