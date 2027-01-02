---
name: writing-voice-guide-linter
description: Lint prose against a voice profile you supply - deterministic regex rules with code-fence awareness and a strict exit. Triggers - voice lint, voice check, lint prose, house style check.
---
<!-- generated, do not edit -->

# voice-guide-linter

Pre-flight check for prose before it ships: commits, PRs, READMEs, issues,
posts, notes. Catches the high-frequency slips a house style names.

The engine holds no rules. Every value a house style could disagree about
lives in a profile, so this skill is reusable and the profile is the thing
that belongs to whoever wrote the style guide.

## Procedure

```sh
python3 <loaded-skill-dir>/writing-voice-guide-linter/lint.py \
  --profile <profile.json> <file-or-dir>... [--strict] [--gate <L1|L2|L3>]
```

Reports each violation as `path:line: [rule] 'span' - hint`.

Reads `.md`, `.html` and `.htm`. Inside a git work tree a directory target skips ignored files. A page is scored as the text a reader sees,
with script, style, comments and tags blanked in place so a finding keeps its
source line, and entities decoded so an encoded apostrophe does not read as
punctuation. Fenced code, inline code and `~~struck~~` specimens never score.

For somebody else's words kept as evidence, end the line with
`<!-- voice-lint: specimen -->`. That line's double-quoted spans stop scoring,
and the rest of it is still linted. A quote wrapped across lines is not covered.

Resolve `<loaded-skill-dir>` from the current harness's native skill root.
The source checkout keeps the helper under `.agents/skills/`, and a harness
that installs the skill carries it in its own native skill root.

Default mode reports and exits zero. `--strict` exits non-zero on any
violation, suitable for pre-commit hook integration.

`--gate` names the lowest level `--strict` fails on, while every finding is
still reported. That is what lets one rule ship as a gate while another ships
as a warning, so a hook lands before every rule's findings are cleared rather
than after.

- `L1` warns only. `--gate L1` fails on everything.
- `L2` gates the seats a caller names and warns the rest. `--gate L2` fails on
  `L2` and `L3`.
- `L3` gates every seat. `--gate L3` fails on `L3` alone.

The engine knows levels and not seats. The caller maps a seat to a gate, so the
reply hook runs `--gate L2` for the seats it gates and `--gate L3` for the rest.
With a gate set, a finding at `L2` or `L3` ends in a `[L2]` or `[L3]` marker.
`--block-only` is kept as an alias for `--gate L2`, and it refuses to join a
different `--gate`.

## Profile rule

A profile is JSON: an object with a non-empty `rules` list.

```json
{
  "name": "example-house-style",
  "generated": {
    "head_lines": 12,
    "markers": ["auto-?generated", "do not edit"]
  },
  "rules": [
    {"id": "em-dash", "pattern": "—", "hint": "replace with ' - '",
     "level": "L2"},
    {"id": "prose-table", "pattern": "^\\s*\\|.*\\|\\s*$", "scope": "line",
     "hint": "use flat bullets"}
  ]
}
```

- `id`, `pattern`, `hint` - required non-empty strings. `pattern` is a Python
  regex.
- `scope` - `span` (default) reports every match on the line. `line` matches
  the whole line, reports once, and skips the span rules for that line, which
  is what keeps a table row from also tripping every punctuation rule.
- `flags` - a list holding any of `i`, `m`, `s`. A bare string is a `ProfileError`.
- `source` - optional string naming where the rule came from.
- `level` - `L1`, `L2` or `L3`, as above. Absent means `L1`. Anything else is a
  `ProfileError`. The old `blocking` boolean is retired and also a
  `ProfileError` naming `level`, because `blocking: true` cannot say `L2` from
  `L3` and an ignored field would leave a rule ungated behind a green exit.

`generated` is optional. Its `markers` are case-insensitive regexes, and a
file whose first `head_lines` lines match any of them is skipped whole. A
generator overwrites its output on the next sync, so a finding there names a
fix nobody can keep. Absent, no file is treated as generated.

A profile that will not load is an error instead of zero rules. Linting
nothing and reporting success is the failure mode this refuses.

## Notes

- Rules are regexes, so any rule needing a referent, a name, or judgement
  belongs in human review instead of here. A profile can still carry an
  over-flagging rule deliberately, and should say so in its own hint.
- Deciding which rules to carry is the profile's job. This skill has no
  opinion about em-dashes, pronouns, or anyone's address.
