# Code notes

The code has no comments. What they would say is here: why something is the way it is, what must stay true, and what
a reader would otherwise get wrong.

| Code in | Notes |
|---|---|
| `ee/services/billing/internal/domain/billing/` | [`services/billing/internal/domain/billing.md`](services/billing/internal/domain/billing.md) |
| its tests | [`…/billing/tests.md`](services/billing/internal/domain/billing/tests.md) |

This part covers `ee/`; the rest is in [`docs/code/`](../../../docs/code/README.md). Each page has a heading per file and per
type or function; a point about one line starts with that line. So search for the name you are reading:

```bash
grep -rn -A6 '`FreezeHold`' docs/code ee/docs/code
```

**When you change code**, change its note in the same commit, and remove the note of code you remove. Write a note only
for what the code cannot say. Do not repeat the code.

Comments that a tool reads stay in the code: build and lint directives, `SAFETY` lines, the annotations and field
descriptions the API document is generated from, Makefile help, and the explanations in configuration files and
examples that people edit.
