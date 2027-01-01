CREATE TABLE IF NOT EXISTS games (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    room_code     TEXT NOT NULL UNIQUE,
    game_def_id   TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'waiting', -- waiting | active | finished
    board_state   TEXT NOT NULL,                   -- JSON snapshot, current
    impulse_seat     INTEGER,                          -- NULL while waiting/finished
    move_seq      INTEGER NOT NULL DEFAULT 0,
    winner_seat   INTEGER,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS players (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id       INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    seat          INTEGER NOT NULL,
    name          TEXT NOT NULL,
    color         TEXT NOT NULL,
    joined_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(game_id, seat),
    UNIQUE(game_id, name COLLATE NOCASE)
);

CREATE TABLE IF NOT EXISTS moves (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id              INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    seq                  INTEGER NOT NULL,
    seat                 INTEGER NOT NULL,
    color                TEXT NOT NULL,
    from_position        TEXT NOT NULL,
    to_position          TEXT NOT NULL,
    captured_position    TEXT,
    resulting_state      TEXT NOT NULL, -- JSON snapshot AFTER this move, for O(1) replay-at-seq
    created_at           TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(game_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_moves_game_seq ON moves(game_id, seq);

-- A person's choice, per game and seat, of when to be asked about their
-- reactions (the rest are declined for them; see session.ReactionSettings):
-- JSON {"v":2,"targeted":bool,"ask_all":bool,"ask_seats":[...]}. Rows from
-- before the choice was reversed hold {"all":bool,"seats":[...]} instead.
CREATE TABLE IF NOT EXISTS reaction_prefs (
    game_id       INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    seat          INTEGER NOT NULL,
    prefs         TEXT NOT NULL,
    PRIMARY KEY (game_id, seat)
);

-- The table talk of a game: players (seat > 0) and spectators (seat 0).
CREATE TABLE IF NOT EXISTS chat_messages (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id       INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    seat          INTEGER NOT NULL DEFAULT 0,
    name          TEXT NOT NULL,
    body          TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_chat_game_id ON chat_messages(game_id, id);

-- The global chat room of the home page: everybody sees it, no game needed.
CREATE TABLE IF NOT EXISTS global_chat (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    name          TEXT NOT NULL,
    body          TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- A chat line in a reader's language (ADR 0143): one row per line and language
-- asked for. An empty body means none is needed (the line is in that language
-- already, has nothing to translate, or the answer was dropped), so the line is
-- not sent again. They go with their line.
CREATE TABLE IF NOT EXISTS chat_translations (
    message_id    INTEGER NOT NULL REFERENCES chat_messages(id) ON DELETE CASCADE,
    lang          TEXT NOT NULL,
    source        TEXT NOT NULL DEFAULT '',
    body          TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (message_id, lang)
);

CREATE TABLE IF NOT EXISTS global_chat_translations (
    message_id    INTEGER NOT NULL REFERENCES global_chat(id) ON DELETE CASCADE,
    lang          TEXT NOT NULL,
    source        TEXT NOT NULL DEFAULT '',
    body          TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (message_id, lang)
);

-- A person's Auto-Play Timeout, per game and seat (see session.AutoPlay):
-- when it is their turn to act and they have not for timeout_seconds, a
-- tactical bot plays for them. Off by default, 24 hours when on.
CREATE TABLE IF NOT EXISTS autoplay_prefs (
    game_id         INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    seat            INTEGER NOT NULL,
    enabled         INTEGER NOT NULL DEFAULT 0,
    timeout_seconds INTEGER NOT NULL DEFAULT 86400,
    PRIMARY KEY (game_id, seat)
);

-- Bot practice batches (see internal/batch): many simulated games with the
-- metrics of each. A batch is its spec plus a base seed; its games are
-- reproducible from them. Nothing here belongs to a room.
CREATE TABLE IF NOT EXISTS batches (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL DEFAULT '',
    game_def_id TEXT NOT NULL,
    spec        TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'queued', -- queued | running | done | cancelled | failed | interrupted
    n_games     INTEGER NOT NULL,
    done        INTEGER NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    started_at  TIMESTAMP,
    finished_at TIMESTAMP
);

-- metrics is a cthulhuwars.GameMetrics document; events (only the first
-- games of a batch keep them) a list of decisions.
CREATE TABLE IF NOT EXISTS batch_games (
    batch_id   INTEGER NOT NULL REFERENCES batches(id) ON DELETE CASCADE,
    idx        INTEGER NOT NULL,
    seed       INTEGER NOT NULL,
    game_id    TEXT NOT NULL,
    seating    TEXT NOT NULL,
    winner     INTEGER NOT NULL DEFAULT 0,
    end_reason TEXT NOT NULL DEFAULT '',
    plies      INTEGER NOT NULL DEFAULT 0,
    rounds     INTEGER NOT NULL DEFAULT 0,
    metrics    TEXT NOT NULL,
    events     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (batch_id, idx)
);

-- The newest finished bot report of each game (see internal/botreport/runner,
-- ADR 0184): the versions it was made with, the report as JSON, and its numbers
-- as text.
CREATE TABLE IF NOT EXISTS bot_reports (
    game_def_id  TEXT PRIMARY KEY,
    game_version TEXT NOT NULL,
    engine       TEXT NOT NULL,
    finished_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    report       TEXT NOT NULL,
    text         TEXT NOT NULL
);

-- Email notifications (see session/notify.go and docs/history/email-notifications-plan.md).
-- A secret that proves a seat belongs to the browser that took it (only a hash
-- is kept), keyed by the player's name in the game.
-- Seat tokens proved a seat for the notify endpoints until seats were owned by
-- a principal (ADR 0067); the table is gone.
DROP TABLE IF EXISTS seat_tokens;

-- An address a browser asked to be notified at. It is mailed only once
-- verified (verified_at set by the confirmation link). secret_hash proves the
-- browser owns the contact; stop_token is the one-click unsubscribe secret.
-- The address itself is never returned by any endpoint.
CREATE TABLE IF NOT EXISTS notify_contacts (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    address          TEXT NOT NULL,
    addr_hash        TEXT NOT NULL,
    secret_hash      TEXT NOT NULL,
    stop_token       TEXT NOT NULL,
    confirm_hash     TEXT NOT NULL DEFAULT '',
    confirm_expires  TIMESTAMP,
    verified_at      TIMESTAMP,
    created_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notify_contacts_confirm ON notify_contacts(confirm_hash);
CREATE INDEX IF NOT EXISTS idx_notify_contacts_stop ON notify_contacts(stop_token);

-- Whether a seat is to be mailed when it is its turn, and where.
-- away_minutes 0 = every time; N = only if the turn waited N minutes.
CREATE TABLE IF NOT EXISTS notify_prefs (
    game_id       INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    name_key      TEXT NOT NULL,
    contact_id    INTEGER REFERENCES notify_contacts(id) ON DELETE CASCADE,
    enabled       INTEGER NOT NULL DEFAULT 0,
    away_minutes  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (game_id, name_key)
);

-- Addresses that asked never to be mailed again (hashes only).
CREATE TABLE IF NOT EXISTS notify_suppress (
    addr_hash     TEXT PRIMARY KEY,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Every mail sent, for the rate limits (they survive a restart).
CREATE TABLE IF NOT EXISTS notify_sent (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    at            TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    kind          TEXT NOT NULL,
    addr_hash     TEXT NOT NULL DEFAULT '',
    game_id       INTEGER NOT NULL DEFAULT 0,
    ip            TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_notify_sent_at ON notify_sent(at);

-- The versions each game implementation has had on this database: one row the
-- first time the server starts with a version (the version of a game is in its
-- definition and goes up whenever the definition or the Go code behind it changes).
CREATE TABLE IF NOT EXISTS game_versions (
    family      TEXT NOT NULL,
    version     TEXT NOT NULL,
    first_seen  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (family, version)
);

-- The games install packs have brought (ADR 0147), by id, with the name each
-- had when its pack last loaded. A pack that is gone leaves its games readable
-- as a retired game's, by this name (ADR 0076).
CREATE TABLE IF NOT EXISTS pack_games (
    id    TEXT PRIMARY KEY,
    name  TEXT NOT NULL
);

-- Whoever acts: a guest, or (later) an account (ADR 0067). The ID is the
-- server's own name for them and is never shown; a guest proves it is one with
-- a key, below. merged_into is set when a guest's key was adopted by another
-- device's guest and its seats moved there.
CREATE TABLE IF NOT EXISTS principals (
    id            TEXT PRIMARY KEY,
    kind          TEXT NOT NULL,
    account_id    INTEGER,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    merged_into   TEXT NOT NULL DEFAULT ''
);

-- A guest's keys, as SHA-256 hashes: whoever holds a key is that guest.
CREATE TABLE IF NOT EXISTS guest_keys (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    principal_id  TEXT NOT NULL REFERENCES principals(id),
    key_hash      TEXT NOT NULL UNIQUE,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at    TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_guest_keys_principal ON guest_keys(principal_id);

-- A guest's one-time codes for a link that opens the 3D client (ADR 0163), as
-- SHA-256 hashes: each is traded once, within a minute, for a new key of the
-- guest. An account's are sign-in codes, in account_tokens.
CREATE TABLE IF NOT EXISTS guest_codes (
    hash          TEXT PRIMARY KEY,
    principal_id  TEXT NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    expires_at    TIMESTAMP NOT NULL,
    used_at       TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_guest_codes_principal ON guest_codes(principal_id);

-- Accounts (the accounts plan, stage 3). A handle is unique case-blind and
-- shown as @handle; status is "pending" until the address is confirmed,
-- then "active". principal_id is the account's principal, which may have
-- been the guest that signed up (ADR 0068).
CREATE TABLE IF NOT EXISTS accounts (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    handle               TEXT NOT NULL,
    handle_lower         TEXT NOT NULL UNIQUE,
    display_name         TEXT NOT NULL,
    email                TEXT NOT NULL,
    email_lower          TEXT NOT NULL,
    email_verified_at    TIMESTAMP,
    status               TEXT NOT NULL,
    must_change_password INTEGER NOT NULL DEFAULT 0,
    principal_id         TEXT NOT NULL,
    created_at           TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at           TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_email ON accounts(email_lower) WHERE deleted_at IS NULL;

-- How an account proves itself: a password now; TOTP, recovery codes and
-- providers later. secret is the encoded hash, params whatever the kind needs.
CREATE TABLE IF NOT EXISTS credentials (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    kind          TEXT NOT NULL,
    secret        TEXT NOT NULL,
    params        TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at  TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_credentials_account ON credentials(account_id, kind);

CREATE TABLE IF NOT EXISTS groups (
    name          TEXT PRIMARY KEY
);

INSERT OR IGNORE INTO groups (name) VALUES ('admin');

CREATE TABLE IF NOT EXISTS account_groups (
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    group_name    TEXT NOT NULL REFERENCES groups(name),
    PRIMARY KEY (account_id, group_name)
);

-- Signed-in browsers, by the SHA-256 of the cookie's value. Signing out is a
-- delete, and so is signing out everywhere.
CREATE TABLE IF NOT EXISTS sessions (
    id_hash       TEXT PRIMARY KEY,
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at    TIMESTAMP NOT NULL,
    ip_hash       TEXT NOT NULL DEFAULT '',
    agent         TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_sessions_account ON sessions(account_id);

-- One-time links mailed to an account (the confirmation of its address), by
-- the SHA-256 of the token.
CREATE TABLE IF NOT EXISTS account_tokens (
    hash          TEXT PRIMARY KEY,
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    kind          TEXT NOT NULL,
    expires_at    TIMESTAMP NOT NULL,
    used_at       TIMESTAMP
);

-- What happened to whom: sign-ins and their failures, signups, password
-- changes, the seeded administrator.
CREATE TABLE IF NOT EXISTS auth_events (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    at            TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    account_id    INTEGER,
    kind          TEXT NOT NULL,
    detail        TEXT NOT NULL DEFAULT '',
    ip_hash       TEXT NOT NULL DEFAULT ''
);

-- A provider's identity is one account's at most.
CREATE UNIQUE INDEX IF NOT EXISTS idx_credentials_oidc ON credentials(secret) WHERE kind = 'oidc';

-- What each class may do (stage 6 of the accounts plan, ADR 0071), seeded
-- from bingle-capabilities.yaml on a fresh database and managed on the
-- admin page from then on. The admin group may do everything and has no rows.
CREATE TABLE IF NOT EXISTS capabilities (
    class         TEXT NOT NULL,
    capability    TEXT NOT NULL,
    allowed       INTEGER NOT NULL,
    PRIMARY KEY (class, capability)
);

-- Per-class rate limits, per minute: chat lines, games made, direct messages.
CREATE TABLE IF NOT EXISTS cap_limits (
    class         TEXT NOT NULL,
    kind          TEXT NOT NULL,
    per_minute    INTEGER NOT NULL,
    PRIMARY KEY (class, kind)
);

-- API tokens: an account's, for scripts and agents, by the SHA-256 of the
-- token. scopes is a comma-separated list; a token never carries the admin
-- group's powers.
CREATE TABLE IF NOT EXISTS api_tokens (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    name          TEXT NOT NULL,
    hash          TEXT NOT NULL UNIQUE,
    scopes        TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at  TIMESTAMP,
    revoked_at    TIMESTAMP
);

-- Invitations to sign up, when BINGLE_SIGNUP=invite: by the SHA-256 of the
-- code in the link, used once.
CREATE TABLE IF NOT EXISTS invites (
    code_hash     TEXT PRIMARY KEY,
    created_by    INTEGER NOT NULL REFERENCES accounts(id),
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at    TIMESTAMP NOT NULL,
    used_by       INTEGER,
    used_at       TIMESTAMP
);

-- A handle given up by a rename is held for its old owner for 30 days, so
-- nobody can take it and be mistaken for them (stage 7 of the accounts plan).
CREATE TABLE IF NOT EXISTS handle_holds (
    handle_lower  TEXT PRIMARY KEY,
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    until         TIMESTAMP NOT NULL
);

-- Ratings (the tournaments plan). Everything here is written when a rated game
-- ends and needs no games row afterwards, because retention deletes those.
-- family_name is kept so that a game no longer in the build can still be named.
CREATE TABLE IF NOT EXISTS ratings (
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    family        TEXT NOT NULL,
    family_name   TEXT NOT NULL,
    rating        REAL NOT NULL,
    deviation     REAL NOT NULL,
    volatility    REAL NOT NULL,
    games         INTEGER NOT NULL DEFAULT 0,
    opponents     INTEGER NOT NULL DEFAULT 0,
    last_game_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (account_id, family)
);

CREATE INDEX IF NOT EXISTS idx_ratings_board ON ratings(family, rating DESC);

-- One row per player per rated result, never changed: score is 1, 0.5 or 0.
CREATE TABLE IF NOT EXISTS rating_history (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id     INTEGER NOT NULL REFERENCES accounts(id),
    opponent_id    INTEGER NOT NULL REFERENCES accounts(id),
    family         TEXT NOT NULL,
    family_name    TEXT NOT NULL,
    game_def_id    TEXT NOT NULL,
    room_code      TEXT NOT NULL,
    seat           INTEGER NOT NULL,
    score          REAL NOT NULL,
    rating_before  REAL NOT NULL,
    rating_after   REAL NOT NULL,
    deviation_after REAL NOT NULL,
    played_at      TIMESTAMP NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_rating_history_pair ON rating_history(account_id, opponent_id, family, played_at);
CREATE INDEX IF NOT EXISTS idx_rating_history_room ON rating_history(room_code);

-- A rated game a moderator took out of the ratings (ADR 0157). Its history rows
-- stay, and every replay of the family's ratings skips them. recomputed says
-- whether the family was replayed without it (1) or only its own change was
-- reversed (0).
CREATE TABLE IF NOT EXISTS rating_removals (
    room_code     TEXT PRIMARY KEY,
    removed_by    INTEGER NOT NULL REFERENCES accounts(id),
    removed_at    TIMESTAMP NOT NULL,
    recomputed    INTEGER NOT NULL DEFAULT 0
);

-- The bot ladder (ADR 0160): the built-in bots' ratings, one per bot per game
-- family, written by the nightly run. It is a table of its own, with no
-- account in it, so that no query for people's ratings can reach a bot and no
-- bot's game can move a person's rating.
CREATE TABLE IF NOT EXISTS bot_ratings (
    bot           TEXT NOT NULL,
    family        TEXT NOT NULL,
    family_name   TEXT NOT NULL,
    rating        REAL NOT NULL,
    deviation     REAL NOT NULL,
    volatility    REAL NOT NULL,
    games         INTEGER NOT NULL DEFAULT 0,
    won           INTEGER NOT NULL DEFAULT 0,
    drawn         INTEGER NOT NULL DEFAULT 0,
    lost          INTEGER NOT NULL DEFAULT 0,
    updated_at    TIMESTAMP NOT NULL,
    PRIMARY KEY (bot, family)
);

-- Counters per account, shared with the achievements plan, which adds keys.
CREATE TABLE IF NOT EXISTS stats (
    account_id    INTEGER NOT NULL REFERENCES accounts(id),
    key           TEXT NOT NULL,
    value         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (account_id, key)
);

-- A tournament (the tournaments plan, ADR 0082). Its results live here and not
-- in the games, which retention may delete once the tournament is over.
CREATE TABLE IF NOT EXISTS tournaments (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    name              TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    game_def_id       TEXT NOT NULL,
    game_name         TEXT NOT NULL,
    format            TEXT NOT NULL,                  -- round_robin | swiss | elimination
    clock_seconds     INTEGER NOT NULL,
    clock_increment   INTEGER NOT NULL DEFAULT 0,
    games_per_pairing INTEGER NOT NULL DEFAULT 2,
    rated             INTEGER NOT NULL DEFAULT 1,
    pie_rule          INTEGER NOT NULL DEFAULT 1,
    min_players       INTEGER NOT NULL DEFAULT 2,
    max_players       INTEGER NOT NULL DEFAULT 0,     -- 0: the server's limit
    rounds            INTEGER NOT NULL DEFAULT 0,     -- Swiss; 0: from the number of players
    total_rounds      INTEGER NOT NULL DEFAULT 0,     -- settled at the start
    current_round     INTEGER NOT NULL DEFAULT 0,
    status            TEXT NOT NULL DEFAULT 'draft',  -- draft | registration | running | finished | abandoned
    end_detail        TEXT NOT NULL DEFAULT '',
    seed              INTEGER NOT NULL DEFAULT 0,
    organiser_id      INTEGER NOT NULL REFERENCES accounts(id),
    created_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    started_at        TIMESTAMP,
    ended_at          TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_tournaments_status ON tournaments(status);

CREATE TABLE IF NOT EXISTS tournament_entries (
    tournament_id  INTEGER NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    account_id     INTEGER NOT NULL REFERENCES accounts(id),
    rating         REAL NOT NULL DEFAULT 0,              -- at the start, for the seeding
    seed_no        INTEGER NOT NULL DEFAULT 0,           -- the place in a round robin's table, or the seed in a bracket
    withdrawn      INTEGER NOT NULL DEFAULT 0,
    entered_at     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tournament_id, account_id)
);

-- One game of a pairing, or what stands in for one: a bye (player_b NULL), or a
-- forfeit nobody needed to play (game_id NULL). score_a is NULL until the result
-- is in. A game's row may go when retention deletes it; this row stays.
CREATE TABLE IF NOT EXISTS tournament_games (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    tournament_id  INTEGER NOT NULL REFERENCES tournaments(id) ON DELETE CASCADE,
    round          INTEGER NOT NULL,
    board          INTEGER NOT NULL,
    game_no        INTEGER NOT NULL,
    player_a       INTEGER NOT NULL REFERENCES accounts(id),  -- first seat at the start
    player_b       INTEGER REFERENCES accounts(id),
    game_id        INTEGER REFERENCES games(id) ON DELETE SET NULL,
    room_code      TEXT NOT NULL DEFAULT '',
    score_a        REAL,
    score_b        REAL,
    reason         TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_tournament_games_t ON tournament_games(tournament_id, round);
CREATE INDEX IF NOT EXISTS idx_tournament_games_game ON tournament_games(game_id);
CREATE INDEX IF NOT EXISTS idx_tournament_games_open ON tournament_games(tournament_id) WHERE score_a IS NULL;

-- A seat a bot took over from its player during a game, for good (ADR 0091): who
-- played its moves up to move_seq, and who may not take a seat in this game again.
CREATE TABLE IF NOT EXISTS seat_replacements (
    game_id        INTEGER NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    seat           INTEGER NOT NULL,
    name           TEXT NOT NULL,
    principal_id   TEXT NOT NULL DEFAULT '',
    reason         TEXT NOT NULL,                        -- kicked, timeout
    move_seq       INTEGER NOT NULL,
    replaced_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (game_id, seat)
);

-- Setups an account has saved to start games from (ADR 0094): a layout and the
-- options of its create call. shared puts one in everyone's list, guests' too.
CREATE TABLE IF NOT EXISTS setup_profiles (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id   INTEGER NOT NULL REFERENCES accounts(id),
    family       TEXT NOT NULL,
    name         TEXT NOT NULL,
    name_lower   TEXT NOT NULL,
    game_def_id  TEXT NOT NULL,
    options      TEXT NOT NULL,
    shared       INTEGER NOT NULL DEFAULT 0,
    updated_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (account_id, family, name_lower)
);

CREATE INDEX IF NOT EXISTS idx_setup_profiles_shared ON setup_profiles(family, updated_at DESC) WHERE shared = 1;

-- Friends (ADR 0105), between accounts. One row per pair, low < high. requester asked; status is
-- 'pending', 'accepted' or 'declined' (kept, so a declined request cannot be sent again at once).
CREATE TABLE IF NOT EXISTS friendships (
    low        INTEGER NOT NULL REFERENCES accounts(id),
    high       INTEGER NOT NULL REFERENCES accounts(id),
    requester  INTEGER NOT NULL,
    status     TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (low, high)
);
CREATE INDEX IF NOT EXISTS idx_friendships_high ON friendships(high);

-- An account's choices about friends. No row means the defaults.
CREATE TABLE IF NOT EXISTS friend_settings (
    account_id    INTEGER PRIMARY KEY REFERENCES accounts(id),
    mail_requests INTEGER NOT NULL DEFAULT 0,
    show_presence INTEGER NOT NULL DEFAULT 1
);

-- Blocks (ADR 0156): blocker will not hear from blocked. Only the blocker sees the row.
CREATE TABLE IF NOT EXISTS blocks (
    blocker    INTEGER NOT NULL REFERENCES accounts(id),
    blocked    INTEGER NOT NULL REFERENCES accounts(id),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (blocker, blocked)
);

-- Direct messages between two accounts (ADR 0168), by the pair ordered low
-- then high as friendships are, kept as plain text for the days server_settings'
-- dm_days says (60 without it) and at most 5,000 a pair.
CREATE TABLE IF NOT EXISTS direct_messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    low_account  INTEGER NOT NULL REFERENCES accounts(id),
    high_account INTEGER NOT NULL REFERENCES accounts(id),
    sender       INTEGER NOT NULL REFERENCES accounts(id),
    body         TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_direct_messages_pair ON direct_messages(low_account, high_account, id);
CREATE INDEX IF NOT EXISTS idx_direct_messages_high ON direct_messages(high_account);
CREATE INDEX IF NOT EXISTS idx_direct_messages_created ON direct_messages(created_at);

-- A direct message in its reader's language (ADR 0143), as a chat line's: it goes with its message.
CREATE TABLE IF NOT EXISTS direct_message_translations (
    message_id    INTEGER NOT NULL REFERENCES direct_messages(id) ON DELETE CASCADE,
    lang          TEXT NOT NULL,
    source        TEXT NOT NULL DEFAULT '',
    body          TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (message_id, lang)
);

-- How far an account has read its correspondence with another (ADR 0169): the last message read,
-- and when a mail last told it of a message waiting there, NULL again once it reads.
CREATE TABLE IF NOT EXISTS direct_reads (
    account      INTEGER NOT NULL REFERENCES accounts(id),
    other        INTEGER NOT NULL REFERENCES accounts(id),
    last_read_id INTEGER NOT NULL DEFAULT 0,
    mailed_at    TIMESTAMP,
    PRIMARY KEY (account, other)
);

-- The server's own settings, one value by key, read and changed by the admin group. An absent key
-- has its default.
CREATE TABLE IF NOT EXISTS server_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Invitations to a game, sent from the friends list: kept, as the friend may be away.
CREATE TABLE IF NOT EXISTS game_invites (
    game_id      INTEGER NOT NULL REFERENCES games(id),
    to_account   INTEGER NOT NULL REFERENCES accounts(id),
    from_account INTEGER NOT NULL REFERENCES accounts(id),
    created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (game_id, to_account)
);
CREATE INDEX IF NOT EXISTS idx_game_invites_to ON game_invites(to_account);

-- Who may find a game (ADR 0107). No row means anybody can. creator_account is 0 for a guest.
CREATE TABLE IF NOT EXISTS game_access (
    game_id         INTEGER PRIMARY KEY REFERENCES games(id),
    invite_only     INTEGER NOT NULL DEFAULT 0,
    creator_account INTEGER NOT NULL DEFAULT 0
);

-- A seat kept for a friend. A game whose seats are all held or kept is "friends only".
CREATE TABLE IF NOT EXISTS seat_reservations (
    game_id    INTEGER NOT NULL REFERENCES games(id),
    seat       INTEGER NOT NULL,
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    PRIMARY KEY (game_id, seat)
);

-- A game set up for later (ADR 0109). status is 'scheduled' (start_at holds when), 'polling' (its
-- slots are being answered), 'no_agreement' (decide_by is when it closes), 'started' or 'closed'.
CREATE TABLE IF NOT EXISTS game_schedules (
    game_id         INTEGER PRIMARY KEY REFERENCES games(id),
    creator_account INTEGER NOT NULL REFERENCES accounts(id),
    status          TEXT NOT NULL,
    start_at        TEXT NOT NULL DEFAULT '',
    decide_by       TEXT NOT NULL DEFAULT '',
    ics_seq         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_game_schedules_status ON game_schedules(status);

-- The times offered for a game, and who can make each.
CREATE TABLE IF NOT EXISTS game_slots (
    id      INTEGER PRIMARY KEY AUTOINCREMENT,
    game_id INTEGER NOT NULL REFERENCES games(id),
    at      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_game_slots_game ON game_slots(game_id);
CREATE TABLE IF NOT EXISTS slot_votes (
    slot_id    INTEGER NOT NULL REFERENCES game_slots(id),
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    PRIMARY KEY (slot_id, account_id)
);
-- Who else can make a time: somebody holding a seat with no invitation, a guest above all, by
-- principal (ADR 0175).
CREATE TABLE IF NOT EXISTS slot_principal_votes (
    slot_id      INTEGER NOT NULL REFERENCES game_slots(id),
    principal_id TEXT NOT NULL,
    PRIMARY KEY (slot_id, principal_id)
);
-- The seat holders a game's creator stopped waiting for (Schedule with those who've answered).
CREATE TABLE IF NOT EXISTS schedule_dropped_seats (
    game_id      INTEGER NOT NULL REFERENCES games(id),
    principal_id TEXT NOT NULL,
    PRIMARY KEY (game_id, principal_id)
);

-- The tutorials an account has finished (ADR 0123), as "family/id", for the marks on the lists.
CREATE TABLE IF NOT EXISTS tutorials_done (
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    tutorial   TEXT NOT NULL,
    done_at    TEXT NOT NULL,
    PRIMARY KEY (account_id, tutorial)
);

-- A badge an account has earned (ADR 0130): one row per account and badge,
-- never changed but to become visible. The badge's name and description are
-- kept as they were, and the game by id and room without a reference, since
-- retention may delete it. visible_at is NULL while the award waits for its
-- game to end (an award that depends on a secret fact).
CREATE TABLE IF NOT EXISTS badge_awards (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id  INTEGER NOT NULL REFERENCES accounts(id),
    badge       TEXT NOT NULL,
    name        TEXT NOT NULL,
    description TEXT NOT NULL,
    family      TEXT NOT NULL DEFAULT '',
    game_id     INTEGER NOT NULL DEFAULT 0,
    room_code   TEXT NOT NULL DEFAULT '',
    detail      TEXT NOT NULL DEFAULT '',
    awarded_at  TEXT NOT NULL,
    visible_at  TEXT,
    -- against is how it was earned: 'people', or 'bots' (a game of one
    -- account against bots). A badge earned both ways has a row for each.
    against     TEXT NOT NULL DEFAULT 'people',
    UNIQUE (account_id, badge, against)
);
-- The awards still waiting for their game to end before everyone sees them.
CREATE INDEX IF NOT EXISTS idx_badge_awards_hidden ON badge_awards(game_id) WHERE visible_at IS NULL;

-- A score an account made in a game that keeps one (ADR 0135): the moves a
-- game of patience was won in, the fewer the better. One row per game and
-- account, written with the game's counts; the game is kept by id without a
-- reference, since retention may delete it, so a best score outlives it.
CREATE TABLE IF NOT EXISTS scores (
    game_id     INTEGER NOT NULL,
    account_id  INTEGER NOT NULL REFERENCES accounts(id),
    game_def_id TEXT NOT NULL,
    score       INTEGER NOT NULL,
    room_code   TEXT NOT NULL DEFAULT '',
    scored_at   TEXT NOT NULL,
    PRIMARY KEY (game_id, account_id)
);
-- An account's best in one game, and a game's best of all.
CREATE INDEX IF NOT EXISTS idx_scores_best ON scores(account_id, game_def_id, score);
CREATE INDEX IF NOT EXISTS idx_scores_game ON scores(game_def_id, score);

-- What an account did in one finished game, for its statistics (ADR 0188):
-- numbers and ids, written once by the game's study when the game was read.
-- The game is kept by id without a reference, since retention may delete it:
-- its numbers outlive it. opponents is the other seats, as JSON: who played
-- each, a bot by its id, and a person as "" and never by name.
CREATE TABLE IF NOT EXISTS game_summaries (
    account_id  INTEGER NOT NULL REFERENCES accounts(id),
    game_id     INTEGER NOT NULL,
    family      TEXT NOT NULL,
    game_def_id TEXT NOT NULL,
    seat        INTEGER NOT NULL,
    faction     TEXT NOT NULL DEFAULT '',
    result      TEXT NOT NULL, -- won | drawn | lost
    end_reason  TEXT NOT NULL DEFAULT '',
    opponents   TEXT NOT NULL DEFAULT '[]',
    summary     TEXT NOT NULL,
    ended_at    TEXT NOT NULL,
    PRIMARY KEY (account_id, game_id)
);
CREATE INDEX IF NOT EXISTS idx_game_summaries_family ON game_summaries(account_id, family, ended_at);
CREATE INDEX IF NOT EXISTS idx_game_summaries_game ON game_summaries(game_id);

-- Major announcements (ADR 0155): what an administrator wrote, shown once in
-- the welcome tour's card to each guest or account that existed before it was
-- published. A withdrawn one is offered and listed no more, but kept.
CREATE TABLE IF NOT EXISTS announcements (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    title         TEXT NOT NULL,
    body          TEXT NOT NULL,
    published_at  TEXT NOT NULL,
    withdrawn     INTEGER NOT NULL DEFAULT 0
);

-- Who has closed the card that showed an announcement: it is not shown to
-- them again.
CREATE TABLE IF NOT EXISTS announcements_seen (
    principal_id     TEXT NOT NULL REFERENCES principals(id) ON DELETE CASCADE,
    announcement_id  INTEGER NOT NULL REFERENCES announcements(id) ON DELETE CASCADE,
    seen_at          TEXT NOT NULL,
    PRIMARY KEY (principal_id, announcement_id)
);

-- An announcement's pictures (#357): PNG or JPEG files its body shows by
-- name, kept with it and gone with it.
CREATE TABLE IF NOT EXISTS announcement_pictures (
    announcement_id  INTEGER NOT NULL REFERENCES announcements(id) ON DELETE CASCADE,
    name             TEXT NOT NULL,
    content_type     TEXT NOT NULL,
    data             BLOB NOT NULL,
    PRIMARY KEY (announcement_id, name)
);
