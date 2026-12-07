---
name: memory-prune
description: Prune old session pages, recapping them first: what lasts becomes memories, the rest is kept as a short digest in the archive folder.
hint: [days] [no recap]
writes: true
scope: true
---

Housekeeping for the session pages. Old ones are replaced by a short digest in the archive folder (`archive/`, the same date folders and file names), so the sessions folder stays small. **A recap always comes first**, so nothing worth remembering is lost: what lasts becomes memories, and what was not worth a memory is still said, briefly, in the digest. Arguments: a number of days (sessions older than that; the project's `sessions.keepDays`, 90 by default, otherwise), and "no recap" to skip the recap.

1. **See what is due.** Run `{GM} agent sessions prune --dry-run` (with `--older-than <days>` when the user gave a number). It lists the session pages that would be pruned and the ones that still need a recap. If none is older than the limit, say so and stop.
2. **No recap?** Only when the user said so (no recap, skip the recap, just prune): tell them the digests will be made from the pages themselves, with their outcome and first prompts, and run `{GM} agent sessions prune --no-recap` (and `--older-than <days>` when given). Report what it printed and stop.
3. **Recap each one that needs it.** For each listed session (the ones already recapped are done), follow `/memory-recap` steps 1 to 5 for it: read it with `{GM} session <id>`, find what is worth keeping (the kinds from `{GM} list kinds`), check what is already stored, verify against the code, draft. Do the sessions one after the other, and keep every candidate with the id of its session.
4. **Ask once.** Show one numbered list for all the sessions (the session, kind, title, text, and whether it is new, refines or replaces a page). Ask which to save. Write nothing before they answer. Where a session gave nothing worth keeping, say so in a line.
5. **Save.** Write each approved memory and commit it exactly as `/memory-remember` does, with `source: session <id>`.
6. **Digest each session.** For every session recapped, saved or not, run `{GM} agent sessions archive <id> --summary "<text>"`: two to six sentences of what the session was about, what came of it and, when it saved memories, which ones (their paths). Say what was *not* worth a memory but may help to find the session again (a topic, a file, a dead end). No secrets, nothing nobody said. The digest stays in the archive until someone removes it, so it is the place for what is too small for a memory.
7. **Prune.** Run `{GM} agent sessions prune` (with `--older-than <days>` when given). It removes only the pages that have a digest. Report: how many pages were pruned, which memories were saved (paths), and that the digests are in `archive/` (`{GM} list sessions` shows them, `{GM} session <id>` reads one; `{GM} rm archive/<path>` removes one for good). Pruned pages that were shared stay in git's history.

When this runs unattended, save no memory and write no digest by yourself: change nothing, and tell the user which sessions are waiting for a recap.
