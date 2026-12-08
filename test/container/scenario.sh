#!/usr/bin/env bash
# Runs inside the container as an ordinary user: install git-memory from a release, wire a project, record and share
# sessions, sync with a "team mate" on a second machine, and prune old sessions. Any failed check stops the run.
set -uo pipefail

PASS=0
step() { printf '\n== %s\n' "$*"; }
ok() { PASS=$((PASS + 1)); printf '  ok   %s\n' "$*"; }
fail() { printf '  FAIL %s\n' "$*" >&2; exit 1; }
# check "<what>" <command...>: the command must succeed
check() { local what=$1; shift; if "$@" >/dev/null 2>&1; then ok "$what"; else fail "$what  (command: $*)"; fi; }
# contains "<what>" "<text>" "<needle>"
contains() { case $2 in *"$3"*) ok "$1" ;; *) fail "$1: expected to find [$3] in:
$2" ;; esac; }
lacks() { case $2 in *"$3"*) fail "$1: did not expect [$3] in:
$2" ;; *) ok "$1" ;; esac; }
equals() { [ "$2" = "$3" ] && ok "$1" || fail "$1: expected [$3], got [$2]"; }

# hook <dir> <event> <json fields>: what an agent does at each moment of a session
hook() {
	local dir=$1 event=$2 fields=$3
	(cd "$dir" && printf '{"cwd":"%s",%s}' "$dir" "$fields" | ./.git/git-memory/gm agent hook claude "$event")
}

export HOME=/home/dev
mkdir -p "$HOME"
git config --global init.defaultBranch main
git config --global user.name "Alex Dev"
git config --global user.email "alex@example.com"

step "1. install from a release with the real install.sh"
python3 -m http.server 8099 --directory /srv/www --bind 127.0.0.1 >/tmp/http.log 2>&1 &
trap 'kill %1 2>/dev/null' EXIT
for _ in $(seq 1 50); do curl -fsS http://127.0.0.1:8099/latest/download/SHA256SUMS >/dev/null 2>&1 && break; sleep 0.1; done
out=$(curl -fsSL http://127.0.0.1:8099/latest/download/install.sh | GIT_MEMORY_BASE_URL=http://127.0.0.1:8099 sh 2>&1) || fail "install.sh failed: $out"
contains "the installer verified the checksum" "$out" "Checksum verified"
export PATH="$HOME/.local/bin:$PATH"
check "git-memory is on the PATH" command -v git-memory
contains "it runs" "$(git-memory agent version)" "git-memory"
contains "the installer wrote the PATH" "$(cat "$HOME/.profile" "$HOME/.bashrc" 2>/dev/null)" ".local/bin"

step "2. wire a project: agent init all"
A=$HOME/work/shop
mkdir -p "$A" && cd "$A" && git init -q && echo "# shop" >README.md && git add . && git commit -qm init
out=$(git-memory agent init all 2>&1) || fail "agent init failed: $out"
for f in .claude/settings.local.json .claude/rules/git-memory.md .github/hooks/git-memory.json .codex/hooks.json .cursor/hooks.json .gemini/settings.json .git/git-memory/gm .git-memory.yml; do
	check "wrote $f" test -e "$f"
done
contains "all 12 slash commands" "$out" "/memory-prune"
status=$(git status --porcelain)
equals "the only new file in the project is the settings file" "$status" "?? .git-memory.yml"
cfg=$(cat .git-memory.yml)
for key in 'autoCommit: false' 'shareSessions: false' 'keepDays: 90' 'enabled: true' 'maxChars: 6000' '# git-memory settings'; do contains "default setting $key" "$cfg" "$key"; done
branch=$(git-memory symbolic-ref --short HEAD)
case $branch in alex-dev_[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]) ok "memory branch is <name>_<email hash>: $branch" ;; *) fail "unexpected memory branch: $branch" ;; esac
before=$(cat .git-memory.yml)
git-memory agent init all >/dev/null 2>&1
equals "a second init changes nothing in the settings" "$(cat .git-memory.yml)" "$before"
doc=$(git-memory doctor 2>&1)
contains "doctor: memory repository" "$doc" "✓ Memory repository"
contains "doctor: hooks" "$doc" "✓ Claude Code hooks"
contains "doctor: slash commands" "$doc" "Slash commands: Claude Code 12/12"
lacks "doctor: no hook errors" "$doc" "! Hook errors"

step "3. an agent session through the hooks"
S=11111111-2222-3333-4444-555555555555
hook "$A" SessionStart "\"session_id\":\"$S\",\"source\":\"startup\"" >/dev/null
hook "$A" UserPromptSubmit "\"session_id\":\"$S\",\"prompt\":\"Pin the retry clock so the upload test is deterministic\"" >/dev/null
hook "$A" Stop "\"session_id\":\"$S\",\"last_assistant_message\":\"The retry clock is pinned.\"" >/dev/null
hook "$A" SessionEnd "\"session_id\":\"$S\",\"reason\":\"other\"" >/dev/null
sess=$(git-memory list sessions 2>&1)
contains "the session is listed" "$sess" "11111111"
contains "its page reads back" "$(git-memory session 11111111)" "Pin the retry clock"
tracked=$(git-memory ls-files)
lacks "sessions are local by default (not in git)" "$tracked" "sessions/"

step "4. a memory, written and found"
root=$(git-memory rev-parse --show-toplevel)
mkdir -p "$root/memories/decision"
cat >"$root/memories/decision/use-pnpm.md" <<'MD'
---
kind: decision
description: Use pnpm, never npm, because of the single lockfile.
---

# Use pnpm

Use pnpm for every install. One lockfile; npm is not used.
MD
git-memory add memories && git-memory commit -qm "memory: use pnpm"
contains "grep finds it" "$(git-memory grep -n -i -I -e pnpm -- memories)" "use-pnpm.md"
start=$(hook "$A" SessionStart '"session_id":"22222222-0000-0000-0000-000000000000","source":"startup"')
contains "the next session is briefed with it" "$start" "use-pnpm"

step "5. share the sessions and sync through a remote"
git init -q --bare /tmp/remote.git
git-memory remote add origin /tmp/remote.git
out=$(git-memory agent sessions share 2>&1)
contains "sessions are shared" "$out" "sessions: shared"
contains "the pages are tracked now" "$(git-memory ls-files)" "sessions/"
equals "the memory repository is clean" "$(git-memory status --porcelain)" ""
out=$(git-memory sync 2>&1) || fail "sync failed: $out"
contains "sync pushed" "$out" "pushed"
equals "the remote has the memory" "$(git --git-dir=/tmp/remote.git cat-file -e main:memories/decision/use-pnpm.md 2>&1 && echo yes)" "yes"

step "6. a team mate with the same name on another machine"
export HOME=/home/dev/m2
mkdir -p "$HOME"
git config --global init.defaultBranch main
git config --global user.name "Alex Dev"
git config --global user.email "other.alex@example.com"
B=$HOME/work/shop
mkdir -p "$B" && cd "$B" && git init -q && echo "# shop" >README.md && git add . && git commit -qm init
git-memory clone -q /tmp/remote.git || fail "clone failed"
cp "$A/.git-memory.yml" "$B/.git-memory.yml"
git-memory agent init claude >/dev/null 2>&1 || fail "agent init on machine 2 failed"
branch2=$(git-memory symbolic-ref --short HEAD)
case $branch2 in alex-dev_*) ok "machine 2 branch: $branch2" ;; *) fail "unexpected branch on machine 2: $branch2" ;; esac
[ "$branch2" != "$branch" ] && ok "same name, different email: the branches differ" || fail "both people got the branch $branch"
contains "the shared session can be listed" "$(git-memory list sessions 2>&1)" "11111111"
contains "and read" "$(git-memory session 11111111 2>&1)" "Pin the retry clock"
contains "the memory is there too" "$(git-memory grep -n -i -I -e pnpm -- memories)" "use-pnpm.md"
# the mate saves a memory and syncs
root2=$(git-memory rev-parse --show-toplevel)
mkdir -p "$root2/memories/fact"
printf -- '---\nkind: fact\n---\n\n# Port\n\nThe API listens on 8080.\n' >"$root2/memories/fact/port.md"
git-memory add memories && git-memory commit -qm "memory: port"
out=$(git-memory sync 2>&1) || fail "sync on machine 2 failed: $out"
contains "machine 2 pushed" "$out" "pushed"

step "7. back on machine 1: the team's work arrives"
export HOME=/home/dev
cd "$A"
out=$(git-memory sync 2>&1) || fail "sync failed: $out"
contains "the merge brought the port fact" "$(git-memory grep -n -I -e 8080 -- memories)" "port.md"

step "8. housekeeping: prune old sessions"
root=$(git-memory rev-parse --show-toplevel)
mkdir -p "$root/sessions/2025/01"
cat >"$root/sessions/2025/01/2025-01-10-claude-aaaa1111.md" <<'MD'
---
kind: session
agent: claude
session: aaaa1111-0000
created: 2025-01-10T10:00:00.000Z
updated: 2025-01-10T11:00:00.000Z
---

# Rename the config key

## Outcome

Renamed the key.

## Prompts

1. Rename the config key
MD
git-memory add sessions && git-memory commit -qm "an old session"
out=$(git-memory agent sessions prune --dry-run 2>&1); rc=$?
equals "dry run exits 0" "$rc" "0"
contains "it says a recap is needed first" "$out" "must be recapped first"
out=$(git-memory agent sessions prune 2>&1); rc=$?
equals "no recap, no prune: exit 2" "$rc" "2"
check "the page is untouched" test -e "$root/sessions/2025/01/2025-01-10-claude-aaaa1111.md"
out=$(git-memory agent sessions archive aaaa1111 --summary "Renamed the config key. Not worth a memory." 2>&1) || fail "archive failed: $out"
out=$(git-memory agent sessions prune 2>&1) || fail "prune failed: $out"
contains "the recapped page is pruned" "$out" "pruned"
check "the page is gone" test ! -e "$root/sessions/2025/01/2025-01-10-claude-aaaa1111.md"
check "its digest is in the archive" test -e "$root/archive/2025/01/2025-01-10-claude-aaaa1111.md"
contains "the digest can still be read" "$(git-memory session aaaa1111 2>&1)" "Renamed the config key"
equals "the prune was committed" "$(git-memory status --porcelain)" ""
out=$(git-memory sync 2>&1) || fail "final sync failed: $out"
ok "final sync"

printf '\nALL %d CHECKS PASSED\n' "$PASS"
