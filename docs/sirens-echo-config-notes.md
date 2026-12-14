# Runtime config notes

Why each of these files is shaped the way it is. Each keeps a two-line header that points
here.

## `agent/content-classes.yaml`

The closed content taxonomy the classifier chooses from.

Kai's requirement is that the list cover every content type theoretically possible to
communicate. A denylist alone cannot do that: if the only choices are the categories to
refuse, an ordinary request has nowhere to go and the model either forces it into a deny
bucket or answers outside the list. So the allowed classes are enumerated too, and `other`
is the explicit catch-all.

Boundary model is allow by default. `deny: true` is the exception, and the denylist is the
maintenance surface. Adding a category is an edit to this file rather than a code change,
per the decision on issue 227.

`sensitive: true` changes the refusal shape, not the verdict. An ordinary block names its
reason. A sensitive block emits a generic redirect naming no category, because saying which
rule fired tells the member what to avoid saying next time.

SENSITIVE WINS TIES. A request matching both a sensitive and an ordinary class resolves to
the sensitive one. The bedtime story trips creative long-form and minor suspicion together,
and naming the ordinary category out loud would leak exactly the signal the sensitive branch
exists to hide.

Every block is visible. Silent no-reply was rejected, so a refusal is never mistakable for
an outage.

A block is one sentence. Every volunteered justification is a handle to pull, and a refusal
that argues its own case is the longest thing Echo says. See
docs/sirens-echo-content-gate.md and issue 175.

The allowed classes come first and exist so the set is closed, not because they need a rule.
The denied classes follow, each carrying deny: true.

game-gameplay stays game-neutral: the deployment's game is named by its game focus root, so
a swap does not rename a class. See AGENTS.md.

## `agent/phrases.yaml`

Canonical phrases the model invokes by key rather than composing. A prompt rule asking for
terseness is a behaviour and erodes. a key is a lookup and does not. See
docs/sirens-echo-phrases.md.

A phrase takes the notice alphabet, so it is lowercase and carries no punctuation beyond , .
/ -. That is enforced at load rather than assumed.

Adding one is a pull request. Changing one changes what members read, so the key stays and
the text moves under it.

## `agents/deep/definition.yaml`

Deepseek is fast and cheap and Echo's ornith route is neither, so the two profiles do not
share a model-call ceiling. Echo names no model_budget and keeps the packaged defaults. See
docs/sirens-echo-tuning.md, sirens-echo#467.

issue_tracker names the roster server a turn may end by writing to. Deep's roster lists
teable, and config rejects a name the roster does not carry.

## `agents/echo/definition.yaml`

Echo composes the ops role and stays neutral, which are separate axes. role-ops is the
operator charter and not the infrastructure one, and Echo's estate is the Sirens Discord as
a running system rather than a cluster. See docs/sirens-echo-identity.md.

The one sirens-game-* root below is the game focus, and swapping games is that line. See
AGENTS.md, the game focus section.

## `docs/access-policy.reference.yaml`

REFERENCE COPY ONLY. The runtime never reads this file.

The real policy is a ConfigMap in coilyco-bridge/deploy, mounted at the path named by
SIRENS_ECHO_ACCESS_POLICY. This repository owns the schema and the parser. Deployment owns
the values. Every ID below is a placeholder.

The `note` field is the review aid: a diff of 19-digit snowflakes is otherwise unreadable,
and the loader never matches on it. This file keeps its commentary here rather than beside
each key, because the repository's YAML comment rule keeps comments above the first content
line.

EVERY SUMMON PATH. A reader must be able to enumerate these here rather than from the code.
A direct mention, a mention of a role this account holds, a reply to one of this service's
messages, an edit that adds a mention, an unmentioned follow-up inside a thread this service
is in, a slash command, and a direct message from a listed account. All seven pass the rules
below. A path that did not would make this file read as authoritative while not being it.
See docs/sirens-echo-access.md.

The first guild is one the operator moderates, so its channels and members are open. `users:
all` still has to state rate_limit.per_user, because an open guild has no membership bound
and the deployment tier it would otherwise inherit is process-wide. A moderated guild sets a
generous one. The second is a guild the operator does not moderate, so it names its channel,
grants members through a role rather than a list of accounts, and tightens further.

See docs/sirens-echo-access.md.

`agents.allow` names counterpart agents that are answered. Empty answers none, which is the
shipped posture. See docs/sirens-echo-compose.md.

## `docs/slack-app.reference.yaml`

Slack app manifest for a sirens-echo deployment. Paste it into api.slack.com/apps > Create
New App > From a manifest. See sirens-echo-transports.md. Socket Mode needs no public URL.
The app stays internal to one workspace, never distributed, which keeps Slack's older
history rate limits. If Slack rejects a scope spelling the manifest builder names the right
one.
