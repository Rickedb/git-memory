**If `{GM}` does not exist** ("No such file or directory", "command not found"), git-memory is not set up on this machine yet. Do not work around it and do not touch the memory files by hand. Check whether the binary is installed (`command -v git-memory`, or `Get-Command git-memory` on Windows), then tell the user what is missing and how to fix it, and ask whether you should do it for them:
- binary installed: `git-memory agent init {AGENTS}` (naming the agent to set up), run from the repository root, sets this project up (hooks, commands and the CLI launcher).
- binary not installed: install it first, then run `git-memory agent init {AGENTS}`. On Linux: `{INSTALL_UNIX}`. On Windows (PowerShell): `{INSTALL_WINDOWS}`. It installs into the user's home directory, needs no root, and may need a new shell before `git-memory` is on the PATH.

Run those commands only after the user says yes; if they decline, stop. Once `{GM} doctor` works, carry on with what the user asked.
