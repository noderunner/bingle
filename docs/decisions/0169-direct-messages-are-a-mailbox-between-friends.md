# 0169. Direct messages are a mailbox between friends

Status: accepted (2026-11-29). It replaces the line of [ADR 0059](0059-direct-messages-and-their-calls.md) that refused a
message to somebody who is not here ("not a mailbox"), the line of [ADR 0105](0105-friends.md) that refused one to a friend
who is offline, the `404` for a message to a hidden friend in [ADR 0106](0106-presence-can-be-hidden.md) and what it said
`can_write` means, and the last line of [ADR 0168](0168-direct-messages-are-kept-for-days-an-administrator-sets.md)'s
*Unchanged*: writing no longer needs the other to be here.

## Context

A direct message could be sent only to somebody who could be reached at that moment, because nothing was kept for them
to find. Once messages were stored (ADR 0168), that reason was gone, and players wanted to write to a friend who was
away. The issue (#457) asked for it to stay between friends, for somebody hidden to look the same as somebody gone, for
what has been read to be kept on the server rather than in one browser, and for a mail of the same kind as the one about
friend requests. Its plan was posted and built as written.

## Decision

**Who can be written to.** An accepted friend, whether or not they are here: the message is stored and delivered at once
to any page they have open. Blocking either way removes the friendship (ADR 0156), so a blocked writer is refused. Anybody
else is refused as before, with the same `403` whether the address is nobody's, somebody's who is here or somebody's who
is away, since the friends are looked for first and only among the writer's own. The writer must be here, and the rate
limit is the one sending had.

**Away and hidden look the same.** For a friend the answer is the stored message in both cases, with the same fields and
status; the writer's own socket echoes it the same way. Nothing the writer is answered waits for anything that depends on
the friend: the mail, if any, is decided after the answer, and a message takes from the writer's translation limit whether
or not anybody listens. `can_write` in `GET /friends` is now true for every friend; `can_call`, new, says what `can_write`
used to: that a friend can be rung (they are here, or hidden but have written or rung within two hours).

**What has been read** is kept by the server, for each account and correspondence, in `direct_reads (account, other,
last_read_id, mailed_at)`. `POST /dm/read {with, id}` marks a correspondence read up to a message, never back and never
past its latest message; a correspondence that does not exist or that a block hides is answered the same, `{ok}`, and
nothing changes. The account's other pages and devices are told by a `dm-read` event, `{with, last_read_id, unread,
last_id}`. Each correspondence in `POST /dm/threads` carries `unread`: the other's messages after the last read. The page
takes its counts from there, adds the messages that arrive, and keeps nothing of its own: the browser's `bingle.dm.seen`
is no longer read or written.

**Telling the friend.** One more friend setting, `mail_messages`, off unless chosen, a checkbox in the profile's Friends
section. A mail is sent when a message is to a friend who has it on, a confirmed address and no `/ws-dm` socket open, and
when none has been sent for that correspondence since they last read it (`mailed_at`, cleared by a read): so at most one a
correspondence until it is read, and at most five a day to one address. It says who wrote, links to the site and says how
to stop it, as the mail about friend requests does. It never carries the message's text. The writer is not told whether it
went.

**Translation.** A message nobody is listening to is put into its reader's language when they read the correspondence,
as a history is (ADR 0143).

**Unchanged.** Calls ring only somebody who is here. How long a message is kept and how many a pair holds are ADR 0168's.

## Consequences

- A friend can be written to at any time, and the window's line that a friend is offline is gone.
- The unread mark is the same on every device and survives a reload; it no longer counts every message kept when one is
  new.
- What the server keeps about a player now includes how far they have read each correspondence, and whether a mail was
  sent about it since; deleting an account's correspondences deletes these too.
- A client that wants to say whether a friend can be rung reads `can_call`, not `can_write`.
