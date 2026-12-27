# The weekend_spread tool

**The Pacific Friday to Sunday scheduling spread was hand-typed each time, so its cadence and numbering drifted** (COI-638). `schedule__weekend_spread` is a harness tool: the harness answers the call in process, with no network and no state. It takes the Friday's date and renders bold day headers with one `- 0️⃣ <t:...:F>` line per slot.

* **Defaults** - Friday 18:00 for 2 slots, Saturday and Sunday 14:00 for 4 slots each, every 2 hours. Each is a parameter.
* **Numbering** - one run from 0 across the whole weekend, never reset per day, at most 10 slots (the keycaps 0 to 9). The overnight jump is the next day's start hour.
* **Time** - hours are Pacific wall-clock and each slot is converted from zoneinfo, so a week crossing a daylight saving change keeps its hours and moves its instants. The tests pin a fall-back week, a spring-forward week and the week in the tracker record.
* **Markup** - bare `<t:...:F>` only, so each reader sees their own local time. A timestamp in a code span does not render, which the response check already refuses.
* **Refusals** - a non-Friday date, a day that runs past midnight, a bad cadence, more than 10 slots or none: a readable error result the model corrects.

The model is told to paste the result unchanged. The tool adds one entry to the roster the model sees, which matters while a roster size is under watch (COI-6053).
