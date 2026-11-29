# 0168. Direct messages are kept for a number of days an administrator sets, 60 unless changed

Status: accepted (2026-11-29). It replaces "Nothing is stored" in [ADR 0059](0059-direct-messages-and-their-calls.md),
and with it the line of [ADR 0143](0143-chat-translated-by-a-local-service.md) that kept a direct message's translations in
memory only. Its "Writing still needs both to be here" is replaced by [ADR 0169](0169-direct-messages-are-a-mailbox-between-friends.md): a friend can be written to whether or
not they are here.

## Context

Direct messages lived in memory: 200 a pair, 2000 pairs, a correspondence forgotten two hours after its last message,
and all of it gone at a restart. Players asked for what they had said to a friend to be there the next day. The
maintainer settled (issue #456) that messages are stored as plain text, as a game's chat is; that deleting an account
deletes its correspondences for both people; that blocking hides a correspondence from both while its messages age out
as any others do; that keeping them cannot be turned off; and that writing to somebody who is not here stays refused
(a separate issue).

## Decision

**What is kept.** Each message, as plain text, in `direct_messages`, by the two **accounts** (their ids, the pair
ordered as `friendships` orders it): not their addresses or handles, so a rename changes nothing. A message's
translations are kept beside it (`direct_message_translations`, as `global_chat_translations`) and are deleted with it.
They are in the database, and so in its backups. The API goes on naming people by address, worked out from an
account's principal; a message's `id` is its row's.

**For how long.** A message is deleted once it is older than `dm_days`, from 1 to 365, 60 unless an administrator sets
it. It is the first row of `server_settings`, a table of the server's own settings by key, where an absent key has its
default. An hourly sweep beside the one that removes old games reads it each time, so a change takes effect within the
hour, and lowering it deletes the older messages at the next sweep, for good. There is no setting that keeps nothing.
A pair holds at most 5,000 messages, the oldest going first; with the rate limit on sending, that bounds what two
accounts can store.

**Who can read it.** Only its two accounts: every read names the account reading, and the store's query returns nothing
of a pair it is not one of. While either has blocked the other the correspondence is hidden from both: absent from the
list, and its history answered exactly as one that does not exist (an empty list, by the same path). Unblocking shows
whatever has not aged out. A correspondence whose other account is deleted reads as nothing, and whatever deletes an
account must call `DeleteDirectMessagesOf`, which removes its correspondences for both people (nothing deletes an
account today). Administrators have no view of anybody's messages; whoever holds the database file has them.

**The setting** is read and changed at `GET` and `PUT /auth/admin/settings` (`{dm_days}`) by the admin group only,
signed in and never with a token, as the capability matrix is; a value outside 1 to 365 is a `400`, and each change is
written to the audit log (`setting-changed`). The admin page has one number field for it.

**Reading a long correspondence.** `POST /dm/history` answers the latest 100 messages, and takes `before` (a message's
id) and `limit` (200 at most) for older ones, which the window loads as it is scrolled to the top. `after` works as
before, so a client that sends only `with` or `after` goes on working.

**Somebody hidden can still be answered for two hours.** `presence.CanReach` lets a person write to somebody hidden who
has written to them first. That held while memory kept the correspondence, two hours; it now asks the store whether
they wrote within the last two hours, so that writing once does not leave a hidden person reachable for 60 days.

**Unchanged.** Writing still needs both to be here and to be friends; a message is at most 500 characters and under the
chat's rate limit; a message's body is never logged.

## Consequences

- One source of direct messages: the in-memory box is gone, and a restart loses nothing.
- What the server keeps about a player now includes what they wrote to their friends, for up to a year if an
  administrator chooses; `docs/api.md` says so.
- A server's backups hold direct messages; deleting one from a running server does not remove it from a backup.
- The list of correspondences counts what is kept, up to 5,000 a pair, where before it counted at most 200.
