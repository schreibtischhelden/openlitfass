#!/bin/sh
# Decides what a version tag may publish; image.yml and release.yml call it,
# scripts/release-guard.test.sh tests it (scripts/check.sh workflows). It only
# reads: nothing here pushes, tags or releases.
#
#   release-guard.sh latest TAG              existing tags on stdin, one per
#                                            line; prints true if TAG is the
#                                            highest release version
#   release-guard.sh verify-commit COMMIT    COMMIT is on main and every
#                                            required check succeeded on it
#   release-guard.sh new-version IMAGE TAG   IMAGE has no tag for TAG's
#                                            version yet
#   release-guard.sh check TAG [IMAGE]       dry run for a checkout of the
#                                            tagged commit: all of the above
#
# verify-commit needs gh (GH_TOKEN, GH_REPO, checks: read) and the history of
# GUARD_MAIN_REF (default origin/main). It waits up to GUARD_WAIT_SECONDS
# (1800) for running checks and GUARD_GRACE_SECONDS (300) for checks that have
# not appeared yet; the run GITHUB_RUN_ID, which asks, does not count.
set -eu

# The required status checks of the main ruleset; change both together.
required_checks='go
workflows
image
analyze (go)
analyze (javascript-typescript)
analyze (actions)
e2e'

fail() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then echo "::error::$*"; else echo "error: $*" >&2; fi
	exit 1
}

require_version_tag() {
	printf '%s\n' "$1" | grep -Eqx 'v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?' ||
		fail "$1 is not a version tag (v1.2.3 or v1.2.3-rc.1)"
}

latest() {
	require_version_tag "$1"
	case $1 in *-*)
		echo false
		return
		;;
	esac
	highest=$({ cat; echo "$1"; } | grep -Ex 'v[0-9]+\.[0-9]+\.[0-9]+' |
		sed 's/^v//' | sort -t . -k 1,1n -k 2,2n -k 3,3n | tail -n 1)
	if [ "v$highest" = "$1" ]; then echo true; else echo false; fi
}

new_version() {
	require_version_tag "$2"
	ref="$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]'):${2#v}"
	if out=$(docker buildx imagetools inspect "$ref" 2>&1); then
		fail "$ref exists already; a released image is never replaced. Release a new patch version instead."
	fi
	# Anything but "not found" (network, login) must not count as absent.
	printf '%s\n' "$out" | grep -Eq "(: not found|manifest unknown)" ||
		fail "cannot tell whether $ref exists: $out"
	echo "$ref does not exist yet."
}

# One line per check run of GitHub Actions: name, status, conclusion, URL.
check_runs() {
	gh api --paginate "repos/$GH_REPO/commits/$1/check-runs?per_page=100" \
		--jq '.check_runs[] | select(.app.slug == "github-actions")
			| [.name, .status, .conclusion // "-", .details_url] | @tsv'
}

# Prints "ok", "running", "absent" or "failed" for the check $1; runs on stdin.
check_state() {
	awk -F '\t' -v name="$1" -v own="/runs/${GITHUB_RUN_ID:-none}/" '
		$1 != name || index($4, own) { next }
		$2 != "completed" { running = 1; next }
		$3 == "success" { ok = 1; next }
		{ failed = 1 }
		END { print ok ? "ok" : running ? "running" : failed ? "failed" : "absent" }'
}

verify_commit() {
	main=${GUARD_MAIN_REF:-origin/main}
	commit=$(git rev-parse --verify "$1^{commit}") || fail "unknown commit $1"
	git merge-base --is-ancestor "$commit" "$main" ||
		fail "commit $commit is not part of $main; tag a commit on main"

	wait_seconds=${GUARD_WAIT_SECONDS:-1800}
	grace_seconds=${GUARD_GRACE_SECONDS:-300}
	interval=${GUARD_INTERVAL_SECONDS:-30}
	waited=0
	while :; do
		runs=$(check_runs "$commit") || fail "cannot read the check runs of $commit"
		failed="" pending="" absent=""
		# A here-document, not a pipe: the variables must survive the loop.
		while IFS= read -r name; do
			case $(printf '%s\n' "$runs" | check_state "$name") in
			ok) ;;
			running) pending="$pending '$name'" ;;
			absent) absent="$absent '$name'" ;;
			*) failed="$failed '$name'" ;;
			esac
		done <<EOF
$required_checks
EOF
		if [ -n "$failed" ]; then fail "required checks did not succeed on $commit:$failed"; fi
		if [ -z "$pending$absent" ]; then break; fi
		if [ -z "$pending" ] && [ "$waited" -ge "$grace_seconds" ]; then
			fail "required checks missing on $commit:$absent"
		fi
		if [ "$waited" -ge "$wait_seconds" ]; then
			fail "required checks not finished on $commit after ${waited}s:$pending$absent"
		fi
		echo "waiting for:$pending$absent"
		sleep "$interval"
		waited=$((waited + interval))
	done
	echo "$commit is on $main and all required checks succeeded."
}

check() {
	require_version_tag "$1"
	verify_commit HEAD
	if [ -n "${2:-}" ]; then new_version "$2" "$1"; fi
	is_latest=$(git tag --list 'v*' | latest "$1")
	echo "latest=$is_latest"
	if [ -n "${GITHUB_OUTPUT:-}" ]; then echo "latest=$is_latest" >>"$GITHUB_OUTPUT"; fi
}

case "${1:-}:$#" in
latest:2) latest "$2" ;;
verify-commit:2) verify_commit "$2" ;;
new-version:3) new_version "$2" "$3" ;;
check:2) check "$2" ;;
check:3) check "$2" "$3" ;;
*)
	echo "usage: release-guard.sh latest TAG | verify-commit COMMIT | new-version IMAGE TAG | check TAG [IMAGE]" >&2
	exit 2
	;;
esac
