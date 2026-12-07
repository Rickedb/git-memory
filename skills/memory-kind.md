---
name: memory-kind
description: Add a kind of memory to this project (a name and what belongs in it), or list the kinds it has.
hint: [name] [what belongs in it]
writes: true
---

Add a kind of memory next to `decision`, `procedure`, `fact` and `note`, or show the ones the project has. Arguments: a name and a description. A kind is only worth adding when the project keeps a sort of memory that none of the built-in ones describe (preferences about how to work, runbooks, glossary terms, gotchas of one service).

1. With no arguments, run `{GM} list kinds` and show the result: every kind with what belongs in it. Stop there.
2. Work out the two parts:
   - **name**: lowercase letters, digits and dashes, short, at most 30 characters (`preference`, `runbook`, `glossary`). It cannot be `decision`, `procedure`, `fact` or `note`, nor `session`, `remember`, `core`, `global`, `scopes`, `kinds`, `memories` or `agent`.
   - **description**: one line, at most 200 characters, saying what belongs in the kind and how it differs from the built-in ones, concrete enough that you or another agent can tell, from a memory alone, whether it goes here ("How the team wants things done: style, tone, tools to use or avoid"). It goes into every briefing, so it must read well out of context.
   If the user gave only a name or only an idea, draft the missing part and show it; add nothing until they agree to your wording. If they gave both, use their words as they are.
3. Run `{GM} list kinds` to see whether a kind with that name, or one that does what they describe, already exists. If it exists, say so: the same command with the same name replaces its description, which is what they probably want to do; confirm first.
4. Add it: `{GM} kind <name> "<description>"` (the description in double quotes). It writes `kinds/<name>.md` in the memory root folder and commits it, so the team gets it with `/memory-sync`. Tell the user the path, and that from now on a prompt line starting with `#<name>` saves a memory of that kind and `/memory-remember` and `/memory-recap` file under it by its description.
5. Never create the kind by writing the file yourself, and never add one the user did not ask for. To retire a kind (only when they ask): `{GM} rm <project folder>/kinds/<name>.md` (the `Project folder:` of `{GM} doctor --report`) and commit it with `{GM} commit`; the memories already filed under it stay where they are, and still read fine.
