# Blast radius

The blast-radius line (#179) decides which capabilities Echo gets by decision and which need their
own. A capability that reaches any of the five below sits **past the line**, and nothing is added
there without a recorded decision.

## The line

- **Credentials**
- **Infrastructure mutation**
- **Code execution or publication**
- **Irreversible external publication**
- **Third-party personal data**

## Inside the line

A capability that reaches none of the five ships as an ordinary tool. The scratchpad is the worked
case: no credential, nothing mutated outside its own volume, nothing executed, nothing published, and
a rollout erases it. Its worst case is a requester filling their own 4 MB and being told so. See
[the scratchpad](sirens-echo-scratchpad.md).

## What stays behind it

**A writable path into a repository working tree** sits past the line. It needs its own decision
before any tool exposes it.

## How a reply is held to it

Reply checks gate by default. Only the checks listed as quality rules (`response_style` and
`tool_call_markup`) record a refusal and still ship the reply. A check nobody classified fails closed.
See [turn stages](sirens-echo-turn-stages.md) and [grounding](sirens-echo-grounding.md).
