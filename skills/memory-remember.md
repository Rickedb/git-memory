---
name: memory-remember
description: Store something in this project's memory, filed under the kind that fits (decision, procedure, fact, note or one the project added).
hint: [what to remember]
writes: true
scope: true
---

Store what the user wants remembered: the text they typed after the command, or what they point at ("the thing we just discussed").

1. Pick the kind. Run `{GM} list kinds`: it prints every kind with what belongs in it (`decision`, `procedure`, `fact`, `note`, and any the project added). Choose the one whose description fits best, and `note` only when none does. If the user names a kind that is not listed, do not invent it: tell them, and offer `/memory-kind` to add it.
2. Write it as one or two self-contained sentences that make sense without this conversation. Never include secrets or credentials. Choose a short title.
3. Run `{GM} doctor --report`. Its `Memory repository:` line says where the memory repository is, `Write folder:` is where this project's new memories go (the scope the user works in, when one is chosen) and `Global folder:` is the one for memories apart from the project's own. Use the write folder unless the user said it applies everywhere (then the global folder).
4. Write the page to `<repo>/<folder>/memories/<kind>/<title-slug>.md` (lowercase words joined by dashes), exactly in this shape:

   ---
   kind: <kind>
   description: <one line, at most 160 characters: what this page holds and when it matters, so someone can tell without opening it>
   tags: []
   created: <current UTC time, ISO 8601>
   ---

   # <title>

   <text>

   A memory the user wants **always loaded in full** ("always follow this", "pin it") is a rule: it goes in a kind whose folder is listed under `"briefing": {"always": [...]}` in `.git-memory.json` (the file at the top of the project; the entries are folders of `memories/`, so `rule` is `memories/rule/`). Read that file; if no folder is listed, offer to add a kind for rules (`{GM} kind rule "<what belongs in it>"`) and to list `rule` under `always`, and do both only when the user agrees. Keep rules short: they are loaded in full into every session, and the briefing is cut at `maxChars`.
5. Commit just that page: `{GM} add -A -- <folder>/memories` then `{GM} commit -m "memory: <title>" -- <folder>/memories`. Tell the user the page's path.
