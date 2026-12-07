---
name: memory-verify
description: Check that the project's memories are still true (against the code and the other memories) and supersede the ones that are not.
hint: [page]
writes: true
---

Check whether what the project remembers is still true, and retire what is not. Arguments: a page to check, or none for the pages that are due.

1. Run `{GM} verify` (it also removes the pages that were superseded for longer than the project keeps them): it lists the pages due to be checked. If the user named a page, check that one instead (find it with `{GM} grep`). If nothing is due, say so and stop.
2. For each page, read it with `{GM} show HEAD:<path>` and look at what it claims: a decision (is the code still doing it? is there a later page that decides otherwise?), a procedure (do the commands, files and order still exist?), a fact (is it still how the code is?). Check the code with Read, Grep and Glob, and compare with the other pages (`{GM} grep`). Skip pages that say `kept:` in their frontmatter: a person chose to keep them.
3. A page is **superseded** only when the code or a newer memory clearly shows it is no longer true, not merely because it is old or you did not find it. Run `{GM} supersede <path> --reason "<one line: what contradicts it>"`, and `--by <path>` when a newer page replaces it. If a page is partly true, or you are in any doubt, leave it and say why. Never delete or edit a page for this.
4. Report: what you checked, what you superseded and why (each with its path), what you left in doubt. Tell the user that `{GM} keep <path>` undoes any of them, and that `git-memory agent verify off` turns the automatic checking off (`--keep-days <n>` changes how long a superseded page stays; 30 by default).

When this runs unattended (started by the hooks, nobody to ask), follow the same steps, add `--auto` to every `supersede` (the next prompt tells the user what was done), and where a person would have to decide, leave the page as it is.
