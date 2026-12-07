The CLI is `{GM}`, relative to the repository root: run it from there (in a linked worktree it is under the main repository's `.git`). It is git, run inside the user's memory repository (`{GM} doctor` says where it is), so any git command works; use only add, commit, mv, rm and read-only ones, and never push, reset or rewrite history unless the user asks. It is created per machine by `git-memory agent init {AGENTS}`.

If the CLI exists but `{GM} log` says the repository "does not have any commits yet", that is not an error: the memory is just empty.
