---
name: memory-recap
description: Recap a whole agent session (the current one, or one by id or file) into memories: decisions with their reasons, procedures, facts. Checks what is already stored and asks before saving.
hint: [session id or file]
writes: true
scope: true
---

Turn what happened in a session into lasting memories, so future sessions start informed. Argument: a session id (or the start of one; `{GM} list sessions` shows them, each row ends with the id), or a file (a session page `.md` or a Claude Code transcript `.jsonl`); any other words are a focus ("only the auth decisions"). With no argument, the session you are in, whole.

1. **Read the session.** For the session you are in, start from the conversation as you have it; run `{GM} session` only when it is long or has been compacted, so that you may be missing its early part. For another session, a file or an id, always run `{GM} session <argument>`: it prints the conversation in order (what the user asked, what the agent answered, tool output left out, secrets redacted), then the files and commands. If it says the middle was left out, read what you need with `--max-chars <n>` or `--full`.
2. **Find what is worth keeping.** Run `{GM} list kinds` first: besides decision, procedure, fact and note it shows any kinds the project added and what belongs in each, and what they describe is worth keeping too. Look for, and nothing else:
   - **decisions**: a choice made, with the reason and what was rejected. Include the reversal when the user changed their mind: the final choice is the memory, the earlier one is its history.
   - **procedures**: how to do something in this project that took effort to find out (a command, an order of steps, a workaround).
   - **facts**: something true about the project, its environment or its people that the code does not show.
   - **preferences** about how the user wants to work (a kind of its own when the project added one, otherwise a decision, with the reason when they gave one).
   - whatever else one of the project's own kinds describes.
   Skip: chatter, what was only tried and dropped, status of work in progress, anything the code, the git history or the docs already say, and anything you only guess. A session often yields two to five memories, sometimes none: say so when it is none.
3. **Check what is already stored.** For each candidate run `{GM} grep -n -i -I -e "<keyword>" -- <the read folders>` (try synonyms; `{GM} doctor --report` lists the folders). If a memory already says it, do not add a near-duplicate: propose refining it (`/memory-refine`) or, when the session reversed it, retiring it (`/memory-forget`) and writing the new one.
4. **Verify.** Check every claim about the code, a file or a command that you can check in this repository, and drop or fix what is stale. Never add what nobody said and you cannot see.
5. **Draft.** For each memory: the kind (one from `{GM} list kinds`, chosen by its description; `note` when none fits), a short title, and one to four self-contained sentences that make sense without the session: for a decision, the choice, the reason and what was rejected. No secrets, no "as discussed". Say whether it applies to this project (the default) or to every project (the global folder). Never include secrets.
6. **Ask.** Show the numbered list (kind, title, text, and for each whether it is new, refines or replaces an existing page, with its path). Ask which to save and whether to change any. Write nothing before they answer.
7. **Save.** For each approved one write the page and commit it exactly as `/memory-remember` does (frontmatter `kind`, `description` (one line: what it holds and when it matters), `tags`, `created`; `# <title>`; the text) and add `source: session <id>` to the frontmatter. Report the path of each page, and the id of the session they came from.
