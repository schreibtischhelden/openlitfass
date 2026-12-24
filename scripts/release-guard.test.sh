#!/bin/sh
# Tests scripts/release-guard.sh with stand-ins for gh and docker and a
# throwaway git repository; needs sh and git only.
set -eu

guard=$(cd "$(dirname "$0")" && pwd)/release-guard.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin" "$work/repo"

cat >"$work/bin/gh" <<'EOF'
#!/bin/sh
cat "$FAKE_RUNS"
EOF
cat >"$work/bin/docker" <<'EOF'
#!/bin/sh
case $FAKE_IMAGE in
exists) exit 0 ;;
missing) echo "ERROR: $4: not found" >&2 ;;
*) echo "ERROR: failed to authorize: 401 Unauthorized" >&2 ;;
esac
exit 1
EOF
chmod +x "$work/bin/gh" "$work/bin/docker"
PATH="$work/bin:$PATH"
export PATH GH_REPO=owner/repo FAKE_RUNS="$work/runs" FAKE_IMAGE=missing
export GITHUB_ACTIONS=false GITHUB_RUN_ID=99 GITHUB_OUTPUT="$work/output"
export GUARD_WAIT_SECONDS=0 GUARD_GRACE_SECONDS=0 GUARD_INTERVAL_SECONDS=0

cd "$work/repo"
git init -q
commit() {
	git -c user.name=t -c user.email=t@example.org -c commit.gpgsign=false commit -q --allow-empty -m "$1"
}
commit one
git branch -M main
git checkout -q -b side
commit side
git checkout -q main
export GUARD_MAIN_REF=main

failures=0
# expect STATUS PATTERN NAME COMMAND...
expect() {
	want=$1 pattern=$2 name=$3
	shift 3
	status=0
	out=$("$@" 2>&1) || status=$?
	if [ "$status" -ne "$want" ] || ! printf '%s\n' "$out" | grep -q -- "$pattern"; then
		echo "FAIL $name: status $status, output: $out"
		failures=$((failures + 1))
	fi
}

latest_of() {
	tag=$1
	shift
	printf '%s\n' "$@" | sh "$guard" latest "$tag"
}
expect 0 '^true$' "next minor" latest_of v0.15.0 v0.13.0 v0.14.0
expect 0 '^true$' "tag already listed" latest_of v0.15.0 v0.14.0 v0.15.0
expect 0 '^true$' "first tag" latest_of v0.1.0 ''
expect 0 '^true$' "numeric, not textual" latest_of v0.10.0 v0.9.0
expect 0 '^false$' "older tag" latest_of v0.14.0 v0.14.0 v0.15.0
expect 0 '^false$' "patch of an old line" latest_of v0.14.1 v0.15.0
expect 0 '^false$' "pre-release" latest_of v0.16.0-rc.1 v0.15.0
expect 0 '^true$' "newer pre-release ignored" latest_of v0.15.1 v0.16.0-rc.1
expect 1 'not a version tag' "not a version" latest_of main v0.15.0

new_version() { FAKE_IMAGE=$1 sh "$guard" new-version ghcr.io/Owner/Repo v1.2.3; }
expect 0 'ghcr.io/owner/repo:1.2.3 does not exist' "new version" new_version missing
expect 1 'exists already' "published version" new_version exists
expect 1 'cannot tell' "registry error" new_version denied

# run NAME CONCLUSION [STATUS] [RUN] appends one check run.
run() { printf '%s\t%s\t%s\thttps://x/runs/%s/job/1\n' "$1" "${3:-completed}" "$2" "${4:-1}" >>"$FAKE_RUNS"; }
all_green_but() {
	: >"$FAKE_RUNS"
	for name in go workflows image 'analyze (go)' 'analyze (javascript-typescript)' 'analyze (actions)' e2e; do
		if [ "$name" != "$1" ]; then run "$name" success; fi
	done
}
verify() { sh "$guard" verify-commit "${1:-main}"; }

all_green_but none
expect 0 'all required checks succeeded' "green commit" verify
expect 1 'is not part of main' "commit outside main" verify side
all_green_but e2e
expect 1 "missing.*'e2e'" "missing check" verify
run e2e failure
expect 1 "did not succeed.*'e2e'" "failed check" verify
all_green_but 'analyze (go)'
run 'analyze (go)' cancelled
expect 1 "did not succeed.*'analyze (go)'" "cancelled check" verify
all_green_but go
run go - in_progress
expect 1 "not finished.*'go'" "running check" verify
all_green_but image
run image - in_progress 99
expect 1 "missing.*'image'" "own run does not count" verify
run image success completed 2
run image failure completed 3
expect 0 'all required checks succeeded' "one success is enough" verify

git tag v1.0.0
all_green_but none
expect 0 '^latest=true$' "dry run" sh "$guard" check v1.1.0 ghcr.io/owner/repo
expect 0 '^latest=false$' "dry run, older version" sh "$guard" check v0.9.0
grep -q '^latest=false$' "$GITHUB_OUTPUT" || { echo "FAIL: no job output"; failures=$((failures + 1)); }
expect 2 '^usage' "usage" sh "$guard" publish

if [ "$failures" -ne 0 ]; then
	echo "release-guard: $failures test(s) failed"
	exit 1
fi
echo "release-guard: all tests passed"
