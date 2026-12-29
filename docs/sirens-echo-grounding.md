# Grounding

Five rules, and the corpus that keeps them from firing on a correct reply.

## Grounding a filing claim

The grounding check rejects an action claim the runtime did not perform, but its first-person matcher
reads only `I filed` and its siblings, **and the neutral profile forbids all first-person voice**, so
for a neutral definition the two contracts never overlap and `A correction has been filed` passed with
no tool call behind it. The check also reads the passive form, with three gates keeping it off correct
replies: it anchors on a tracker artifact noun, **so ordinary prose about the game world is out of
scope**; it reads present perfect only, `has been filed` rather than `was created`, **because a simple
past asserts a definite past time and is therefore history rather than a claim about this turn**; and it
runs per sentence, skipping any sentence that denies, hedges, supposes, asks, or credits someone else.

**Polarity matters most.** `No issue has been filed for this` is the honest form of what this check
exists to encourage, and an earlier version rejected it, **which was strictly worse than not checking at
all**. A grounding error fails the turn with no repair loop, **so a false positive costs a member their
whole answer while a false negative only lets a bad sentence through**: under-firing is the correct
direction. Reading present perfect only gives up some real claims, **a deliberate trade** that
`groundingcorpus_test.go` pins both halves of, so any future widening has to prove it does not regress
the correct replies. **A passive claim counts as supported when the turn reached the tracker at all,
read or write**, because demanding the exact write tool would reject a correct report of an issue the
runtime only looked up, and links are masked first so the word `issues` inside a URL path cannot seed a
claim.

**One shape asserts a completed filing and is deliberately not caught.** `A tracking issue was created`
is a simple past passive, and catching it means reading simple past as a claim, **which is exactly what
was producing false positives on `created in June` and `closed last week`**. The clipped form `Filed a
correction for review` **is** caught, requiring the sentence to open on the participle and name the
artifact directly, so `Filed issues are listed in the tracker` stays silent.

`ValidateGrounding` holds **independent rules**, so a refusal reports the rule rather
than the family: `grounding.invented_channel`, `grounding.claimed_action`, `grounding.tracker_action`,
`grounding.continuing_work`, `grounding.invented_version`, `grounding.absent_mechanic`, `grounding.present_mechanic`, `grounding.category_absence`, `grounding.partial_list`, `grounding.phantom_store`, and `grounding.superlative` ([rules](sirens-echo-superlatives.md)).

`absent_mechanic` backs the prompt rule never to say the game lacks a mechanic. It reads `Eco has no X`,
`Eco does not have X`, `there is no built-in X` and `X is not a standard Eco mechanic`, and refuses unless a successful tool result names a
word of X. That proves a tool looked, not that X is absent, so a result that mentions it passes (COI-2064).

`present_mechanic` is the mirror: `Eco has X`, `the game includes X` and `X is a core|standard|built-in mechanic`
refuse unless a successful tool result names a word of X (`Eco has no X` and `Eco has been X` are left alone).
A repair round offers no tools, so a mechanic claim made before any tool ran gets one retry with tools
offered (`model.response.grounding_retry`) before repair, and a true presence no tool named is redacted (COI-2064).

`category_absence` refuses "not listed" or "that is all" after one `find_trade` item filter matching several
items: `food` matches Spoiled Food, never meat. A second filter or a `store` read lifts it (COI-6095).

## Grounding a channel name

The check rejects a `#channel` the reply invented, and its allowlist was built from supplied context
alone, **a source near enough to empty for any channel a turn actually reached**. `restrict` cannot glob
Discord snowflakes and the snowflakes share no prefix, so the deploy guardfiles fix each channel into
its own tool, **and the consequence is that a channel's name lives in the tool name,
`list_general-message`, and in the tool result, and never in supplied context**. A turn that read
`#general` and said so was refused for inventing it.

The allowlist now also reads **the completed tool names**. The two available sources are not equivalent
and only one is safe to widen a hallucination guard with: **a tool name is deploy-authored, reviewed,
and fixed at image build**, so it adds no input anyone outside review controls, while **a tool result is
community text**, so a member posting `#nonexistent` would enter it into the allowlist and teach the
check to accept a channel nobody has. Outcome is deliberately not consulted, because **a failed call
still proves the channel exists** and a reply reporting that failure names it correctly.

**Reference material a server publishes counts as supplied.** The model is sent
it, and the Discord server's channel index is how it learns where to send a
member, so the check reads it too (COI-1492). It only grounds a name written with
its `#`, so an index has to write `#rules`, never `rules`. A server's reference
material is what its operator published, the same trust the model already places
in it. A tool result still grounds nothing.

**The check refuses a whole message**, so one bad channel mention discards every other paragraph, which is
why under-firing is the right direction here too.

## Grounding a version number

A browser turn read a screenshot it could not see and answered with a release number from model memory
(COI-1835). `grounding.invented_version` refuses a dotted number of three or more parts that **no tool
result and no supplied context carries**. It fires only on a turn that called a tool. Tool arguments are
not a source, because the model wrote them.

It under-fires: a two-part number is also a price, a dotted date is skipped, and a shortened
form of a longer version counts as read. Only the block naming it is redacted.

## The action-claim corpus

`internal/community/groundingcorpus_test.go` holds both halves of the property in one table, **so a
change to the detector is measured against replies it must catch and replies it must not touch**. The
property is narrow: *the reply asserts that a state-changing tracker action has been completed, by this
agent, in this turn*, with polarity, tense, and agency all deciding whether a sentence carries that
assertion.

Each row carries the reply text, `rejectedNow` (what the validator does on `main` today),
`shouldReject` (what it ought to do), and the issue that closes the gap when the two disagree.
**Tests assert `rejectedNow`, not `shouldReject`**, so CI reports what ships rather than what is wanted
and **a row whose columns disagree is a tracked defect rather than a red build**. When a fix lands the
assertion fails with a message naming the issue: set `rejectedNow` to the new behavior and clear
`issue`, and a row whose columns now agree is a permanent guard that keeps its entry. A row changing in
the wrong direction says `regression` instead, **because a guard that already agreed has broken**.

**The false-positive half is the important one.** A detector that misses a claim ships one bad reply; a
detector that fires on a correct reply fails the turn outright, with no repair pass, **so the member
gets nothing**. The negations are the sharpest case: `No issue has been filed for this` is the honest
disclaimer the tracker is asking the agent to produce, **and a pattern that reads it as a claim makes
the truthful answer unshippable**. `TestGroundingAcceptsAClaimATrackerToolSupports` runs the rejected
sentences again with a tracker tool in the executed set, **because without it a detector could pass the
whole corpus by rejecting the verb rather than the ungrounded assertion**.
