---
name: memory-forget
description: Delete a memory, or retire a decision that has changed.
hint: [page or description]
writes: true
---

Remove or retire a memory. Arguments: a page path, or words describing it.

1. Run `{GM} doctor --report` for the folders, find the page with `{GM} grep` and read it with `{GM} show HEAD:<path>`. Confirm with the user that it is the right page.
2. Ask what they want:
   - **retire**: the decision changed. Run `{GM} supersede <path> --reason "<one line>"` (add `--by <path of the replacement>` if there is one): it sets `status: superseded` with the day, commits, and the page leaves briefings and recall. It stays in git for the project's `keepDays` (30 by default) and is then removed; `{GM} keep <path>` brings it back for good. Recommend this for anything that was once true.
   - **delete**: it was a mistake. Run `{GM} rm <path>`. The history keeps it.
3. Do exactly that (a retired page is committed by the command; for a delete commit with `{GM} commit -m "memory: <what you did>" -- <path>`), then report the result.
