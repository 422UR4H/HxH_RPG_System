# Skill and attribute tests — product design

> English version of `2026-12-06-skill-tests-design.pt-br.md`. The PT-BR file is the one the product
> owner reviews; in case of conflict, **the PT-BR version wins**.
> Product spec, born from the brainstorm of 2026-11-15 to 2026-12-06 (product owner + Claude as PO).
> Full source of the decisions, with who decided each one and the examples:
> `2026-11-15-testes-brainstorm-notas.md` (same folder; "P1"…"P25" are its questions). In case of
> conflict, **this document wins**.
> Markers: **[owner]** = decided by the owner; **[Claude]** = Claude's decision, approved by the owner
> on 2026-12-07 (§15).
> Depends on the status effects spec (`2026-11-15-status-effects-design.md`) and changes it in a few
> points (§14).

## 1. Intent

Today the combat engine rolls hit, dodge, defense and damage, and the statuses exist, but **no skill
test happens**: the master does not request a test through the system, the player does not attach a
skill to an action, nobody resists a status or recovers on their own, and damage per round does not
exist. This spec creates the **tests**: what the master requests, what the player sends, how one
test's margin passes to the next, and how each status is left through a test.

Guiding lines inherited, at the same level: **reality** and **canon** (status spec §1).

## 2. Words of this spec

- **DC (Difficulty Class):** the number the test must reach.
- **Margin:** how much the result went over the DC (**surplus**) or fell short of it (**shortfall**).
- **Chain:** the sequence of tests of one action or reaction (movement, skill, attack…), in which
  one test's margin passes to the next.
- **Passive test:** uses the **base value**, no dice. **Rolled test:** uses the dice.
- **The 10 threshold:** a shortfall of **10 or more** — the serious failure that brings the chain
  down.
- **Intensity and reserve:** the number of a damage-per-round status and what is left in its bar
  between one round and the next (§10.1).

## 3. General rules

### 3.1 Rolling (inherited from the status spec)

2 D10 summed; advantage and disadvantage stack (+1 D10 per level, keep the 2 best or worst) and
cancel one for one; numbers add up. Critical and critical failure only on tests. Roll only when it
can fail. The player picks the skill, in the mechanics; the narration has to reflect it; the master
penalizes, nullifies or swaps. Pending actions and dice are the master's secret until opened.

### 3.2 Reaching the DC is passing; the tie depends on the case

- **Against a DC: reached it, passed** [owner]. For the narration, a tie is a **costly success**:
  passed, but it was not easy (goes to the game docs).
- **Between two characters, the tie depends on the case** [owner]. The decided cases:
  | Case | Tie |
  |---|---|
  | Hit × dodge or defense (today's engine) | the target's victory: the blow does not land |
  | Grab contest (Grab × Force or Sneak), when grabbing and when trying to get out | the grabber's victory: the target is (or stays) Restrained and tries again next round |
  | Perception × Stealth | the Stealth already rolled works as a DC: whoever reaches it perceives |
- Note for the owner, not a rule: in the decided cases the tie **does not change the situation**
  (the blow does not land, the restrained stays restrained). [Claude]
- Contests without a DC, like the one for turn order, are out of this spec.

### 3.3 Passive and active [owner]

- **Every passive test uses the base value, no dice.** Dice roll only when the character **does
  something actively**.
- **Passive is, above all, the test rolled without the character knowing**: automatic perception
  (§10.4), reflex dodge and default defense. No strict definition; adjusted case by case.
- **Resisting and recovering keep rolling dice**: recovery every round, withstanding stun, fire and
  poison, staying conscious, the Heal of an unconscious bleeder. It is the body fighting;
  uncertainty is part of the scene.
- The existing rule holds: the master's bias on a passive test makes it rolled.

### 3.4 Who produces the number is swappable [owner]

The default case: the player clicks to roll (outside an action), the system rolls (NPCs and tests
inside an action). In the future there will be **physical dice** and a **match setting** for the
player to also roll the tests the system rolls today. **Do not build it now; do not close the
door**: the technical design must keep swappable who produces the number (system, player click,
typed die), even with the match running.

For the game docs [owner]: the player clicks because the system's dice use **true randomness**, not
a pseudo-random generator; the click "passes through the player's hand".

### 3.5 The DC [owner]

Everywhere the master gives a DC:
- **Types it**, or taps a **quick DC button**. The owner's initial scale (the characters of this
  game are strong): **10** super easy · **15** easy · **20** moderate · **25** hard · **30** very
  hard · **40** extremely hard. The scale is relative to level (for Kuroro, 40 is easy in many
  things); it will be enriched when there are high-level sheets.
- Or **rolls** the DC: default **the table's die** (2 D10 today; at a table that rolls D20, D20 — the
  table's die becomes a setting), with an option that opens a choice of **other dice**.
- **A rolled DC holds once**: it rolls when the master sets it, and the number stays until the master
  edits it. The rolled number is the master's secret, like the other dice.

### 3.6 The margin

Every test shows the margin to the master; the player sees it according to the test's mode (§4.3).
Degrees of success and failure are **case by case**, no general bands; only the tests with their own
rule use the margin alone (stun, fall, perception × Hidden, the chain of §5). [owner]

## 4. The test the master requests (outside an action)

### 4.1 The request [owner]

The master sets up: characters (one, several, all), skill or attribute, DC (§3.5), bias and
modifier, the difficulty display mode (§4.3) and, optionally, what failure causes (§4.5). Bias and
modifier come in **before** sending.

- **Batch:** one value for everyone (if the master wants) and a **per-character adjustment** in the
  batch list: DC, bias, modifier, status and damage of the failure. E.g.: explosion, Acrobatics DC
  15; Gon right next to the bomb, DC 20; Killua behind the pillar, advantage.
- The difficulty display mode is **one for the whole batch**. [Claude]
- Tact: the request says the face (touch, balance, preemption).

### 4.2 Rolling [owner]

- **The player presses a button to roll** and **sees the result right away**: the server rolls and
  returns it to the player and the master. A public test shows up at the table for everyone.
- **NPCs: the system rolls on its own**; the master does not click.
- **Swap request:** at roll time, the player can ask for another skill or attribute (the skill only,
  no text). The server **rolls on the click** and keeps it without showing. The master **accepts,
  denies or picks a third one**; accept or swap: the same dice hold with the value of the remaining
  skill, and the master can adjust DC and bias when deciding; deny: the same dice with the original
  skill. Only that player waits; the rest of the batch goes on.

### 4.3 What the player sees — four modes [owner]

1. **Explicit difficulty**: sees the DC before clicking.
2. **Difficulty after the roll** (default).
3. **Hidden difficulty**: sees their own result and "passed/failed", without the number.
4. **Secret test**: the player does not even know there was a test; only the master sees (e.g.:
   perception against Hidden — whoever fails learns nothing).

### 4.4 Perception against Hidden — the scale [owner]

By the surplus over Stealth: **0–4** knows someone is lurking · **5–9** a sense of direction ·
**10–14** a more precise sense of direction and distance · **15+** exactly where they are. The
system **suggests** the degree; **the master decides** what to show. Default values, adjustable.

### 4.5 What failure causes [owner]

- **One or more statuses** (optional), with each one's fields. With nothing marked, the test only
  informs.
- **Damage** (optional; value or dice), for a trap, collapse, explosion. It comes in as a blow that
  landed: defense reduces → leaves HP → stun test (Tenacity). **The master marks whether this damage
  can be defended.**
- **"Half on success"**: optional mark.
- Success that applies a status: out; the master applies it by hand.

### 4.6 The batch while the master waits [owner]

- Batch list with each one's state: **waiting** · **rolled** (with the result) · **asked for a swap**
  (Accept · Deny · Swap). NPCs already show as "rolled".
- To close: a checkbox **"Roll for whoever is missing"** and the **"Finish"** button.
  - Checked: the server rolls for whoever is missing and closes, without penalty.
  - Unchecked: closes, and whoever did not roll **fails** (with what failure causes); the card shows
    "did not roll".
  - **Checked by default.** The system **remembers the master's choice**: the next one opens as the
    master finished the last one. Stored **per master (user), across all their matches**. [Claude]
- No automatic time limit now. Future: a time-limit setting, which will also serve reactions.
- Cancelling the batch: out; may come with the general "Undo", future.

## 5. Tests inside the action — the chain

### 5.1 The player sends through the action panel [owner]

- There is no "Request test" button. In the **action panel**, the player **drags up** and other
  options appear; among them, **the tests**. **Tap** marks and unmarks; **tap and hold** selects
  more than one. **"Send"** is the action's own.
- **Action and test in one single action.** E.g.: a flip over the target with a sword strike → the
  player selects the **movement**, the **attack** and **Acrobatics**, and sends everything together.
  Or just a test (e.g.: Stealth).
- **It always goes through the master**, including hiding again and searching: players do not roll
  on their own. What to compare against comes **preconfigured** whenever possible; the decision is
  the master's (subjectivity and the campaign's narrative).
- **It enters the queue** by `actionSpeed`, like any action; the master can open it earlier, as is
  already possible. A test alone **is an action**.
- **The dice roll at the moment the player sends.**
- The master **alters** the test (skill, DC, bias…), **removes** or **denies** it. Today the master
  does not cancel a player's action (`cancel_action`); so the master acts **on the test**: in an
  action with a test, removes the test and the action goes on; on a test alone, denying takes it out
  of the queue. [owner; "takes it out of the queue" is Claude's]

### 5.2 The margin passes on [owner]

- The surplus of one test becomes a **bonus** on the next test of the same chain; the shortfall
  becomes a **penalty**. E.g.: Acrobatics DC 15, rolled 20 → attack +5; rolled 11 → attack −4.
- The DC, in general, **is given by the master**. The jump's DC will be computed by the system
  (movement refinement).
- What the narration gains beyond the number (reaching the back, catching off guard) is the
  master's.
- **Creativity and Adaptability** come in like any chain test (mental attribute test): the master
  gives the DC and the shortfall becomes a penalty on the next one. [Claude]

### 5.3 The 10 threshold: the chain that fails by itself [owner]

- A shortfall of **10 or more** on a chain test → **the rest of the chain fails by itself**: what
  came before holds; what came after **does not happen** (does not roll). E.g.: the flip failed by
  12 → the attack does not even roll; a movement before the jump happened.
- **The system suggests the consequence, the master confirms** (e.g.: "Prone + fall damage"; accept,
  adjust or remove).
- The character **gets Open guard**.
- **The action counts as used.**
- If the failure leads the master to apply something like **Prone**, the attack also fails.
- **In a reaction**, failing like this is failing the reaction: the character **takes the damage
  straight away**, on top of the rest.

### 5.4 The chain order — provisional until movement [owner]

- The **default** is the order in which the player taps, but the **chaining is explicit** on screen
  for the player to **reorder**. The player's choices: leave each part on its own bar's turn (the
  fastest first), attack before moving, move before attacking, and where the skill test goes.
- When one part happens "during" another (attacking during the flip), **what started first**
  counts: movement → test → attack.
- **Open, with movement** (the owner is redesigning it): the two bars (`moveSpeed` and
  `actionSpeed`), attacking from any square along a dash or jump path, and maybe the start of the
  dash and jump (with Accelerate) coming from the `actionSpeed` bar. This spec does not close it;
  the chain's technical design **must not depend** on there being two bars.

### 5.5 The master in the chain [owner]

After **opening the action** (when the player narrates), the master:
- **changes the order** at will, **adds tests** anywhere and **removes tests**;
- sees the predicted result (the dice are the master's) and can **add a test because of a predicted
  failure or success**. E.g.: a hidden opponent nobody saw; the character jumps and passes
  Acrobatics → the master requests perception, because spinning in the air gave a new perspective;
- **removes the consequences** the character would pay for failing a test midway, or **adds the
  penalty** the system did not apply because it is not the rule's default.

Replaces the 2026-11-15 rule ("the master only adds, does not change the order").

**A test the master adds inside an action: the system rolls it at once.** The player already acted
when sending; waiting for a click would stall the table. Outside an action §4.2 holds (the player
clicks). [owner]

### 5.6 Who sees the chain's tests [owner]

**They follow the action's rule**: before opening, **only the master** sees — not even the sender
(otherwise they would cancel on seeing a bad die); after opening, the table sees them along with the
rest of the action; the master can mark a test as **secret** (§4.3). Why: a skill test inside an
action **composes the action, that is, it is part of it**.

### 5.7 The reaction also takes tests [owner]

- The reaction works like the action: in the reaction panel the target marks skills (e.g.:
  Acrobatics) together with the dodge or the repel; the margin passes to the reaction (§5.2); the
  10 threshold holds (§5.3); the master changes, adds and removes.
- **Opening the panel:** repel already opens the panel directly (to say how to repel); in any
  reaction, **holding the button** opens the panel to configure it. The tech lead checks what
  already exists in the front end.
- **Notice to the master:** when the target opens the panel to configure the reaction, the master
  gets a card **"X is configuring the reaction"**; when it is sent, the **same card** gains the sent
  reaction.

## 6. Jump and fall [owner]

- **Jump as movement on a surface, failed the jump:** does not necessarily fall; lacked the speed to
  reach the square that turn → stays **Airborne** longer (exposed to several opponents, to a hidden
  one, to ranged weapons). Falls only if the master wants. It is the system default.
- **Jump over a precipice, failed:** falling into a void is the master's call (the map does not know
  what is below). But **if the character jumps over a wall of the "terrain" type**, the system
  **warns the master** that there may be a precipice.
- **Flip:** the failure is **on Acrobatics**. Shortfall of 10 or more → **falls**; less than 10 →
  only the penalty that passes to the attack.
- **Fall damage:** the rule that already exists in the status spec ("Fall": height factor + landing
  shortfall − Defense; landing with Acrobatics). Not defended like a blow. How much it is and where
  the piece lands: movement refinement (including whether the failed jump test serves as the
  landing).

## 7. Charged blow [owner]

- **Charge** enters the chain before the attack. The surplus goes to **damage** and to the **blow's
  speed** — not to the hit. The shortfall becomes a penalty.
- **Two speeds:** the speed **of acting** (the queue position) **drops**, because charging takes
  time; the speed **of the action** (the blow's when it lands) **rises**. The engine already
  separates the two: the rolled speed and the queue position are not the same thing
  (`docs/dev/match/combat-engine.md`).
- **The player chooses how much to charge**, trading queue speed for damage and blow speed.
- **Shortfall of 10 or more:** a **Tenacity test against the shortfall** (short by 13 → DC 13);
  failed → **Injured (hurt) in the attack's domain** (the master swaps the domain or the skill). The
  blow lands with the penalty.
- To enrich later: losing queue position takes hit away on one side, but the faster blow gives it
  back on the other.
- The **onrush** (Charge + the run's momentum) is left for the movement refinement.

## 8. Grabbing [owner]

- Strength skills: **Force, Grab, Charge**. The grab action: the character picks the target and
  taps **Grab**.
- **Hit:** Grab alone → **Quickness**; attack + Grab → **Accuracy** (grabbing a part: arm, clothes,
  hair, someone's weapon). The master swaps it according to the narration. The engine already
  accepts another skill for the hit.
- **The target's reaction: dodge or repel**; defense does not stop a grab (on the default reaction,
  only the reflex dodge counts). Tie: the target's victory.
- **Landed: contest** — the grabber's Grab against the target's **Force or Sneak** (target's
  choice). Won (or tied): the target is **Restrained by the grabber**, alone in the master's
  calculation, which the master can remove before closing the turn. The contest goes on in the
  attempts to get out (§10.2).
- **Crushing:** what Grab exceeded the target's test by **becomes damage** → **Defense reduces** →
  **Tenacity** decides the stun (the order of all damage). E.g.: Grab 30 × Force 18 → 12; Defense 7
  → takes 5; Tenacity against 5. There is no "choosing to hit" in grabbing.

## 9. Returning damage and Tact

### 9.1 Returning damage [owner]

When defense exceeds damage, the excess **returns to the attacker**, as **a blow on them**: **Defense
reduces** (rolled) and **Tenacity** (rolled) decides the stun on what they took. E.g.: punch of 20
against defense 50 → 30 returns; Defense 22 → takes 8; Tenacity against 8. A critical failure on the
hit **doubles** what returns; a critical hit **halves** it. A status on the limb that struck
(Injured, numb) is the master's call; the system does not suggest it.

**A ranged attack does not take the returning damage** (ranged weapon or ability). Weapons will get
the melee / ranged category (weapons card, on the owner's board); some melee ones (swords, maybe)
might also not take it, or the damage might go to the weapon itself — to be studied there.

### 9.2 Tact's face in an action [owner]

The player picks **Tact** and it is always **touch**, no selector; **the master changes the face** if
needed. Balance and preemption are more passive (the system or the master triggers them). Closes
item 38 of the status spec.

## 10. How each status is left

### 10.1 Damage per round: intensity and bar [owner]

Applies to the whole category — **Bleeding, Burning, Poisoned** and **Freezing** (except what the
Freezing-vs-Suffocating conversation decides, §13).

- The status's number is the **intensity**. Every round it goes into a **bar**; **each 10 in the
  bar = 1 HP lost**; what is left stays as **reserve** for the next round.
  | Round | Intensity | Bar (reserve + intensity) | HP lost | Reserve |
  |---|---|---|---|---|
  | 1 | 9 | 0 + 9 = 9 | 0 | 9 |
  | 2 | 9 | 9 + 9 = 18 | 1 | 8 |
  | 3 | 9 + 5 = 14 | 8 + 14 = 22 | 2 | 2 |
  | 4 | treated: 14 → 8 | 2 + 8 = 10 | 1 | 0 |
- The intensity **adds up** when the status is applied again and **goes down** when someone treats
  it. It stays stable until someone does something; weakening on its own belongs to each poison or
  source (Items/Abilities, future) — for now, by the master's hand.
- **Treating:** the **whole roll result** comes off the intensity, no DC. E.g.: Burning 30, the ally
  throws water and rolls 18 → 12 left.
- **Intensity zeroed:** the status **leaves at once**; the reserve counts as tenths of 1 HP, is
  **rounded to the nearest integer** and makes a **last discount** (0–4 → nothing; 5–9 → −1; 5
  rounds up [Claude]).
- **The master's "Remove" gives no last discount** (it is a correction or narration). For the
  discount, the master zeroes the intensity through editing — editing accepts **0** on these
  statuses.
- **Manual application:** the master sets the intensity; the field comes with **10** (1 HP per round,
  today's pace) and **open right away**.
- **Bleeding from dropping below 0** starts at **10**; the unconscious bleeder keeps rolling **Heal**
  every round, and the result comes off the intensity. [Claude: conversion, same behavior as before]
- **Putting out the fire** — the player chooses, the screen suggests, the master adjusts:
  | Way | Skill | Who does it |
  |---|---|---|
  | Rolling on the ground | Acrobatics | only oneself; **ends up Prone** |
  | Smothering (cloth, hands, earth) | Legerity | oneself or an ally |
  | Throwing water | Accuracy | an ally |
  Plenty of water at hand is a bonus from the master. **On the master's side**, in these treatments,
  there is the option to remove the skill and roll **only the pure die** (do not extend to other
  tests without the owner).
- First aid (Bleeding): Legerity, Accuracy or Force, as already decided; a medical kit is a bonus.
- **The bar shows** where the drowning bar shows; with more than one, they stack **in the size of a
  single one**, without distorting. **Whoever sees the status sees the bar and the reserve.**
  [Claude]
- Treating is an action (or part of one), per §5.

### 10.2 Restrained [owner]

- **"Restrained by": a character or a thing.** By a character, the status **keeps who holds**.
- **By a character:** getting out is the grab contest (§8), repeated on every attempt. If the holder
  becomes Stunned, falls, dies or moves away, the system **warns the master**, with **"Release"** as
  the default option. Letting go on purpose is the holder's action, no test.
- **By a thing** (net, rubble, wires): the master gives the **thing's DC** (§3.5; rolled, it holds
  for every attempt). Getting out is **pass or fail, at once**; failed, try again on the next action.
- **Who sees the DC:** the master picks the mode when applying (§4.3), including **public**; default:
  after the roll. This DC does **not** follow the screen rule "whoever sees the status sees the
  number".

### 10.3 Recovery

- **Stunned, Paralyzed, Dazed** (inherited): the shortfall on the entry test becomes **points**;
  every round the system rolls and subtracts; zeroed, it leaves.
- **Senses and Weakened — exit 2** (the body recovers: flash, blast, sand): the same rule. E.g.:
  flash DC 20, Tenacity 12 → Vision nullified with 8 points; rolled 10 the next round → fully back.
  Here the status has **two numbers**: the size of the impairment (disadvantage and/or penalty) and
  the points to leave. Exits 1 (while the cause lasts) and 3 (until treated) have no exit number. On
  manual application, the master picks the exit; on exit 2, types the points or leaves them "not
  set" (no self-recovery until the master sets them). [owner]
- **Outside battle it also rolls dice** [owner]: when the story clock skips, the system simulates
  round by round, with real dice, until the status leaves or the time runs out (few rolls: it stops
  when the points reach zero). Replaces the status spec's "average value, no roll".

### 10.4 Hidden and perception [owner]

- **Stealth:** rolls when hiding and **on every move** of the hidden one; the **most recent** always
  counts. While Hidden, the player can **hide again** at any time, even standing still — the new
  result replaces the previous one, even if worse. All of this goes through the master (§5.1): the
  hidden one's player sees their own result when the master opens it. [Claude: reconciles P9 with
  P15/P24]
- **Automatic perception:** every time the hidden one rolls Stealth, each character who could notice
  them (sees that square, or is close enough to hear) makes a **passive** test (base value), in
  **secret**, against the Stealth; the master gets the scale's suggestion (§4.4). It does not roll
  every round.
- **Searching on purpose** (the player sends it, or the master requests it): **rolls dice**, also in
  secret.
- **Skill:** default **Vision**; the master swaps it (in the dark, Hearing). A **master button**
  fills in, for each character who can perceive, their **strongest perception skill**.
- **Open guard** gives **disadvantage on any perception test**.

## 11. Each player sees what their own character perceived [owner]

Comes in this batch, as the **last phase**, together with the Health and Stamina bars for other
players (status spec, item 24).

- Whoever perceives something the others do not know **does not need to warn**: only they have the
  information.
- The master has a **button to show it to all players at once** and can **release it to chosen
  players** (when the character tells only one or another). In practice players tell each other, and
  the master solves it in one click.
- This is **"who sees from now on"**: whoever starts seeing sees, live and in the history, what
  happens **from then on**. The **past** only shows up when the master **reveals**, and the reveal
  is still **for everyone** (status spec, item 14).

## 12. For the tech lead and the implementer

- **Database — "the best design for everything"** [owner]: per-player visibility tends to **grow a
  lot** and, badly designed, becomes a problem hard to solve later. Design a top-notch solution,
  with a **junction table** (what × who sees or saw) and the right indexes. Once something is
  **revealed to everyone**, it becomes public and its per-player records stop mattering (they can be
  compacted or deleted). Review, in this light, the lists that live inside the row today
  (`actions.hidden_from`, the effects' visibility list). The shape is the tech lead's, with the why
  in the plan.
- **Who produces the number is swappable** (§3.4): system, player click, typed die — without
  building the alternatives now.
- **The chain must not depend on there being two speed bars** (§5.4).
- **Contracts that change** (`docs/dev/api/match-status-effects.md` §4 and the WS ones):
  `hpPerRound` → intensity with reserve (editing accepts 0); Restrained gains "by a character (who
  holds) or by a thing (DC + display mode)"; senses and Weakened gain the exit and the recovery
  points; the rolled DC; the master's, the action's and the reaction's tests; the "configuring the
  reaction" card.
- **Check in the front end:** whether repel already opens the panel directly and whether holding the
  reaction button opens the configuration panel.
- **Phase split — suggestion** [Claude]: (1) the test's base — DC, rolling, modes, the test the
  master requests and the batch; (2) the chain in the action and the reaction, with the margin and
  the 10 threshold; (3) the statuses' exits — damage per round, Restrained, recoveries, including
  outside battle; (4) grabbing, charged blow and returning damage; (5) perception and Hidden per
  player, with the bars for other players (§11). The front end follows each back-end phase.

## 13. Out of this spec

- **Movement refinement:** Slowed (the number comes from the test that generates the `moveSpeed`
  bar: Accelerate when walking, Brake on shift); the two bars and attacking from any square along
  the path; the jump's DC by number of squares; escaping with a jump or dash going farther; the
  onrush; landing after a failed jump; "Airborne" with height as a number; carrying characters; the
  piece stack that opens on tap.
- **Freezing like Suffocating** (its own bar that applies other statuses): a conversation the owner
  asked for, not yet held.
- **Weapons:** melee / ranged and returning damage (the owner's card).
- **Futures:** physical dice; the player rolling the tests the system rolls today; time limit (batch
  and reactions); general "Undo"; revealing history per player; the DC scale for high levels;
  contests without a DC (turn order); losing queue position × faster blow (§7).

## 14. Changes to the status spec (applied in the same commit as this spec)

1. §10, "Time outside the round": recovery **rolls dice**, round by round (§10.3); "average value,
   no roll" goes away.
2. Open guard (§5.4 and the table): **disadvantage on any perception test**.
3. Bleeding, Burning, Freezing, Poisoned: **intensity with bar and reserve** (§10.1) instead of
   "loses N HP per round"; "each ten removes 1 from the bleeding" becomes "the result comes off the
   intensity"; "damage per round starts at 1" becomes "intensity 10".
4. Restrained: "by a character or by a thing", who holds, the thing's DC and the "Release" warning
   (§10.2).
5. Senses and Weakened, exit 2: recovery points (§10.3).
6. Item 38 (Tact's face in an action): closed by §9.2.
7. "Stacking tests, only adds": replaced by §5.5.
8. Hidden (§5.3 and §9): perception and per-player visibility (§10.4 and §11).
9. "Negative damage returns to the attacker": closed by §9.1, with the ranged-attack exception.

## 15. Claude's decisions in this document (approved by the owner on 2026-12-07)

- The difficulty display mode is one for the whole batch (§4.1).
- The "Roll for whoever is missing" checkbox choice is stored per master, across all their matches
  (§4.6).
- On a test sent alone, denying takes it out of the queue (§5.1).
- Creativity and Adaptability like any chain test (§5.2).
- The reserve's 5 rounds up (§10.1).
- Bleeding from dropping below 0 starts at 10, and the unconscious's Heal comes off the intensity
  (§10.1).
- Whoever sees the status sees the bar and the reserve (§10.1).
- The phase split (§12).
- The reconciliation between "the hidden one's player sees their own result" (P9, from 2026-12-05)
  and "everything goes through the master / dice secret until opened" (P15 and P24, later): the
  newer one wins — hiding is an action; the player sees the result when the master opens it
  (§10.4).

## 16. Answers to the phase 1 gaps (2026-12-08)

The tech lead's questions while implementing phase 1 (plan `docs/superpowers/plans/2026-12-08-skill-tests-phase-1.md`,
L1–L10). They are part of the spec. **[Claude]** = answered by the PO session without taking it to
the owner, because it follows directly from the spec; the owner may review.

- **L1. Who sees the test — the "Public" mark** [owner; the default list is Claude's, for the owner to
  check]:
  - The request has a **"Public"** mark. On: **whoever sees the character** sees the test, by the
    existing visibility rules (fog, Hidden). Off: only the master and the character's owner. The
    secret test (mode 4) ignores the mark.
  - **On by default**: at the table, almost always everyone sees the test [owner]. It comes **off**
    when the test has to do with something hidden:
    1. **The failure applies a status that is hidden by default** (Poisoned, Freezing, Paralyzed,
       impaired sense, Weakened, Compelled…; the status spec's "who sees" list). Why: the test would
       give the status away. E.g.: Gon resisting poison.
    2. **The skill or attribute, by the table below.**
  - **Initial table** (kept in a single place in the code, easy to change; the owner checks it later):
    | Off by default | Why |
    |---|---|
    | Vision, Hearing, Smell, Taste; Tact on the touch and preemption faces | perceiving: the result reveals whether there is something to perceive |
    | Self-knowledge and mental attribute tests | they happen inside; nobody sees them |

    **Stealth comes on** [owner]: the master only requests it from someone already Hidden, to stay
    hidden; whoever does not perceive them does not see the character and so does not see the test —
    the Hidden rule already cuts it. **Feint comes on**: the master almost never requests it outside an
    action (see "Feint in an action", below). Everything else comes **on**: the effort is visible from outside (strength, agility, acrobatics,
    defense, resisting fire…). Tact on **balance** comes on (the tightrope is visible). Conscience Nen
    comes on for now; who sees aura (Gyo) belongs to the Nen migration.
  - The master turns the mark on and off at will, per request.
- **Feint in an action — for phase 2** [owner, 2026-12-08]: a Feint almost always comes in an attack
  with a feint. When the action opens, **the system rolls** the Feint. If the target **passes** the test
  against it, they see the attack has a feint; if they **fail**, they see nothing of it, only the
  attack. When the master closes the turn, everyone (by the visibility rule) sees there was a feint.
  Phase 1's design must not prevent this visibility, which depends on the target's result.
  TODO for the PO session on match settings: the owner thinks the Feint should **always be rolled by
  the system**, even when there is the setting for the player to roll tests (§3.4).
- **L2. When failure weighs:** **at once**, on the result, like the status spec's automatic tests
  ("outside a turn it enters at once; the master undoes it"). Exceptions: a pending swap weighs when
  the master decides; whoever did not roll fails on "Finish". With an open turn, it holds at once and
  is recorded when the turn closes. [Claude]
- **L3. Stun after damage:** the Tenacity test against final damage **does not exist in the engine**,
  not even for a combat blow. Phase 1 applies the failure's damage down to HP (including death by
  today's rule). Stun arrives **in phase 3**, for the blow and the trap at the same time (doing it only
  here would let the trap stun and the sword not). [Claude; the owner was informed]
- **L4. The defense that reduces the failure's damage:** **passive** (base value), like the default
  defense; Open guard forces a roll, as it already does. Only when the master marked the damage as
  defendable. [Claude]
- **L5. Damage in dice:** **one roll for the batch** (it is the same explosion); the per-character
  adjustment can change the damage. **"Half on success"** = half of the raw damage, rounded down,
  before defense. [Claude]
- **L6. Passive or rolled request:** a **"Passive"** mark on the request, off by default; the master
  turns it on when the character does not know about the test. Secret mode does not turn it on by
  itself (searching on purpose in secret rolls dice). [Claude]
- **L7. "Finish" with a pending swap:** counts as **Deny** (the dice already fell; the original skill
  holds). [Claude]
- **L8. Automatic failure by status** (Unconscious, Stunned, nullified sense…): the player does not
  click; the system resolves it at once and the card shows "failed automatically". **If the player
  does not see the status that caused it**, the card does not name it (same rule as
  `blocked_by_status`: "due to an unknown status"). [Claude; the owner agreed]
- **L9. Rolled DC in a batch:** the "value for everyone" rolls **once**; the per-character adjustment
  can have its own DC (typed or rolled). **"Other dice"**: any combination of D4, D6, D8, D10, D12 and
  D20. [Claude]
- **L10. Editing the request after sending:** in phase 1, **only when deciding a swap**. Editing a test
  already sent (and the general "Undo") comes later. The rolled DC's "stays until the master edits it"
  applies where there is editing — in practice, Restrained by a thing (phase 3). [Claude]
- **When the master requests** [owner]: at any time outside an action, in roleplay and in battle, with
  or without an open turn. Rolling **does not spend a bar nor enter the queue**. A batch requested with
  an open turn shows up in that turn's history.
- **A secret roll belongs to the system** [owner, 2026-12-09]: every secret roll — the secret test
  (mode 4) and any "search in secret" — is rolled by the **server**, never sent to the player to
  click, also when the character is a player's. Why: the player does not even know there was a test,
  so there is no click. Holds for the later phases.

## 17. Answers to the phase 2 gaps (2026-12-10)

The tech lead's questions while planning phase 2 (plan `docs/superpowers/plans/2026-12-10-skill-tests-phase-2.md`).
They are part of the spec. **[Claude]** = answered by the PO session without taking it to the owner,
because it follows from the spec; the owner may review.

- **1. Who passes and who receives the margin** [Claude]:
  - a) **A movement without a test** neither gives nor receives margin: it passes over it to the next
    test. (The jump, when it exists, will have a DC: movement refinement.)
  - b) **Attack:** uses the margin it receives (on the hit, against each target) and passes nothing
    on. Missing the blow does **not** bring the chain down.
  - c) **In a reaction**, the margin goes to the **dodge** (in dodges and escapes) or to **Repel**;
    not to the default defense nor to the escape's movement.
  - d) **In a reaction**, the tests always come **before** the dodge or the repel; only the order of
    the tests among themselves changes.
- **2. Test without a DC** [Claude]: the player sends no DC. Until the master gives it, the test shows
  only the total, passes no margin and does not bring the chain down. The master gives the DC before
  or after opening.
- **3. The 10 threshold:**
  - a) The chain **happens when the master opens the action**: Open guard comes in then (recorded when
    the turn closes) and what comes after does not happen. [Claude]
  - b) Without jump and fall in this phase, the system applies **only Open guard**; Prone and damage
    stay with the master, by hand. [Claude]
  - c) Each test has a **"breaks the chain"** mark: the system turns it on by itself on a shortfall of
    10 or more; the master turns it off (removes the consequences, §5.5) or on for a test that failed
    by less (the Prone that makes the attack fail, §5.3). [Claude]
  - d) A master change after opening that affects a movement already made: the piece **does not go
    back nor move by itself**; the master drags it. [Claude]
  - e) **"Takes the damage straight away" in a reaction** [owner, 2026-12-10]: the blow **lands**, with
    no dodge and no repel, but the **body's defense still reduces** the damage, as with every blow
    that lands (§4.5). Since the failure already leaves Open guard, that defense is **rolled**. Why:
    removing the defense too would make the same blow hurt more just because they tried to dodge.
- **4. Who sees the chain's tests** [Claude]: besides the action rule (§5.6), the **"Public" table** of
  §16 holds (e.g.: a "search" with Vision: only the master and the owner). Modes: those of §4.3
  **minus "explicit"**, because nobody sees anything before the master opens.
- **5. Denying a test sent alone** [Claude, by the owner's "denied is denied", P15]: the bar **does not
  come back**, as when the player cancels; the action goes to the cancelled ones with the cause
  "denied by the master".
- **6. A test in a reaction** [Claude]: it does not change the reaction's cost (a dodge with Acrobatics
  costs the same as without). The test composes the reaction, as it composes the action (§5.6).
- **7. Feint** [Claude; provisional]:
  - a) The target resists with **passive Vision** (base value), with the Feint's total as the DC; the
    master swaps the skill.
  - b) In this phase the feint **only decides who sees it**; it does not change the blow.
  - c) The feint stays **out of the chain**: it passes no margin to the attack.
  - **What the feint does to the blow** (the mechanical effect of deceiving the target) **is not
    decided yet**: to be discussed with the owner. The design must not prevent it from weighing on
    the blow or on the target's reaction later.
- **8. "Configuring the reaction" card** [Claude]: it disappears if the player closes the panel without
  sending; it only warns the master, without preventing the master from closing the turn.
- **9. "Each part on its own bar's turn"** [Claude]: out of phase 2 (it depends on the two bars, §5.4).
  The chain is always an explicit list, in tap order, that the player reorders.

### 17.1 The owner's review of PR #123 (2026-12-12)

- **The PR's questions:** G1 (the target still reacts to an attack the chain brought down) and "a
  reader with no test sees there were tests" **stay as they are**. Both become refinement
  conversations (tests notes, "Parte 3": the counter-attack and the secret, concealed and
  semi-concealed modes).
- **The tech lead's decisions approved:**
  - the action returned by "Remove and return" comes back with its chain and the same dice;
  - the master's test on the default reaction carries to the declared reaction;
  - denying sets no swap mark;
  - the margin reaches the player only when they see that test's margin;
  - the skipped movement does not go to the player's history;
  - a removed test disappears for those who saw it;
  - the renamed migration.
- **From the owner:** the test the master put on the default reaction is still **the master's** after
  the target declares a reaction: the master can remove it. The contract already allows it
  (`remove_chain_test` works at any time); the phase's front end must offer it.
- **For the future:** the actions of a character hidden only by fog (not by the Hidden status) show to
  players, as actions already do today. Changing that is bigger and stays in the pending list.
