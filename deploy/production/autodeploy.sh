#!/usr/bin/env bash
# Deploys a commit of main to this machine (ADR-0021, docs/DEPLOY.md).
#
# GitHub Actions runs it over SSH after CI passes on main. The deploy key is
# locked to this script in ~/.ssh/authorized_keys (command="..."), so the
# commit id it asked for arrives in SSH_ORIGINAL_COMMAND rather than as an
# argument. Run by hand, it takes a commit id, or deploys the tip of main:
#
#   deploy/production/autodeploy.sh [commit]
#
# Steps: back up the database, fast-forward to the commit, `task prod:up`, and
# check health. If the new version fails, the code goes back to the previous
# commit and is started again. A migration can't be undone that way: restore
# the backup taken at the start (`task prod:restore -- <file>`).
#
# Everything runs inside main(), which bash reads in full before running it,
# so the script can safely update its own file when it fast-forwards.
set -euo pipefail

say() { printf 'deploy: %s\n' "$*"; }
die() {
	printf 'deploy: %s\n' "$*" >&2
	exit 1
}

healthy() {
	# prod:up already waited for the containers' health checks; this is the
	# same check from outside, with a little time for a slow start.
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		if task prod:health >/dev/null 2>&1; then return 0; fi
		sleep 3
	done
	return 1
}

main() {
	# A forced SSH command gets a minimal environment.
	export PATH="/usr/local/bin:/usr/bin:/bin:${PATH:-}"
	cd "$(dirname "$(readlink -f "$0")")/../.."

	# One deploy at a time; a second one waits for the first.
	exec 9>/tmp/fuxi-deploy.lock
	flock 9

	local want="${1:-${SSH_ORIGINAL_COMMAND:-}}"
	[ "$(git symbolic-ref --quiet --short HEAD || true)" = main ] ||
		die "the checkout isn't on branch main; fix it by hand first"

	git fetch --quiet origin main
	[ -n "$want" ] || want="$(git rev-parse origin/main)"
	[[ $want =~ ^[0-9a-f]{40}$ ]] || die "not a full commit id: $want"
	git merge-base --is-ancestor "$want" origin/main 2>/dev/null ||
		die "$want is not a commit on main"

	local prev
	prev="$(git rev-parse HEAD)"
	if git merge-base --is-ancestor "$want" "$prev"; then
		say "already running $(git rev-parse --short "$prev"), which includes $(git rev-parse --short "$want")"
		exit 0
	fi

	say "deploying $(git rev-parse --short "$prev") -> $(git rev-parse --short "$want")"
	git log --oneline "$prev..$want"

	say "backing up the database"
	task prod:backup

	git merge --ff-only --quiet "$want"
	if task prod:up && healthy; then
		say "running $(git rev-parse --short HEAD)"
		exit 0
	fi

	say "the new version isn't healthy; going back to $(git rev-parse --short "$prev")"
	git reset --hard --quiet "$prev"
	task prod:up || true
	if git diff --quiet "$prev" "$want" -- db/migrations; then
		die "rolled back to $(git rev-parse --short "$prev"); see task prod:logs"
	fi
	die "rolled back the code, but this release had migrations: if the app misbehaves, restore the backup above with task prod:restore -- <file>"
}

main "$@"
