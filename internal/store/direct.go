package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Direct messages between two accounts (ADR 0168): kept as plain text, by the
// pair of accounts, for the number of days an administrator sets. Every read
// names the account reading and returns nothing of a pair it is not one of,
// nothing of a pair either has blocked, and nothing of a pair with a deleted
// account. Whatever deletes an account must call DeleteDirectMessagesOf.

// DirectMessage is one stored message, with its two ends as they are now.
type DirectMessage struct {
	ID int64
	// Sender and Recipient are account ids; their principals and the
	// sender's handle are read with the message, so a rename changes nothing
	// but the name shown.
	Sender, Recipient                   int64
	SenderPrincipal, RecipientPrincipal string
	SenderHandle                        string
	Body                                string
	CreatedAt                           time.Time
}

// DirectQuery picks the messages of a correspondence: those before Before, or
// after After (0 for neither), at most Limit of them. Without After they are
// the latest that match; with it, the first after it.
type DirectQuery struct {
	Before, After int64
	Limit         int
}

// Correspondent is the other account of a correspondence, with its last
// message and how many are kept.
type Correspondent struct {
	Account     int64
	PrincipalID string
	Handle      string
	LastID      int64
	LastBody    string
	LastAt      time.Time
	Count       int
}

// maxCorrespondents bounds the list of one account's correspondences.
const maxCorrespondents = 500

// directVisible is the condition on a message m that both its accounts still
// exist and neither has blocked the other.
const directVisible = `EXISTS (SELECT 1 FROM accounts lo WHERE lo.id = m.low_account AND lo.deleted_at IS NULL)
	AND EXISTS (SELECT 1 FROM accounts hi WHERE hi.id = m.high_account AND hi.deleted_at IS NULL)
	AND NOT EXISTS (SELECT 1 FROM blocks b WHERE (b.blocker = m.low_account AND b.blocked = m.high_account) OR (b.blocker = m.high_account AND b.blocked = m.low_account))`

// AddDirectMessage stores a message from one account to another and returns
// it. A pair keeps at most keep messages: the oldest go first.
func (s *Store) AddDirectMessage(ctx context.Context, from, to int64, body string, now time.Time, keep int) (DirectMessage, error) {
	if from == to || from <= 0 || to <= 0 {
		return DirectMessage{}, errors.New("store: a direct message is between two accounts")
	}
	low, high := friendPair(from, to)
	tx, err := s.begin(ctx, "AddDirectMessage")
	if err != nil {
		return DirectMessage{}, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.exec(ctx, "AddDirectMessage.insert",
		`INSERT INTO direct_messages (low_account, high_account, sender, body, created_at) VALUES (?, ?, ?, ?, ?)`,
		low, high, from, body, stamp(now))
	if err != nil {
		return DirectMessage{}, fmt.Errorf("storing a direct message: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return DirectMessage{}, err
	}
	if keep > 0 {
		if _, err := tx.exec(ctx, "AddDirectMessage.trim",
			`DELETE FROM direct_messages WHERE low_account = ? AND high_account = ? AND id <= (
			   SELECT id FROM direct_messages WHERE low_account = ? AND high_account = ? ORDER BY id DESC LIMIT 1 OFFSET ?)`,
			low, high, low, high, keep); err != nil {
			return DirectMessage{}, fmt.Errorf("trimming a correspondence: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return DirectMessage{}, err
	}
	msgs, err := s.directMessages(ctx, "AddDirectMessage.readBack", from, to, `m.id = ?`, []any{id}, "", 1)
	if err != nil {
		return DirectMessage{}, err
	}
	if len(msgs) == 0 {
		return DirectMessage{}, ErrNotFound
	}
	return msgs[0], nil
}

// DirectMessages reads the correspondence of reader with other, oldest first.
// A pair reader is not one of, or that is hidden, reads as empty.
func (s *Store) DirectMessages(ctx context.Context, reader, other int64, q DirectQuery) ([]DirectMessage, error) {
	if q.Limit <= 0 {
		return []DirectMessage{}, nil
	}
	where, args, order := "1 = 1", []any{}, "DESC"
	if q.Before > 0 {
		where += " AND m.id < ?"
		args = append(args, q.Before)
	}
	if q.After > 0 {
		where += " AND m.id > ?"
		args = append(args, q.After)
		order = "ASC"
	}
	out, err := s.directMessages(ctx, "DirectMessages", reader, other, where, args, order, q.Limit)
	if err != nil {
		return nil, err
	}
	if order == "DESC" {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out, nil
}

// directMessages runs one read of a pair's messages. where and order are
// fixed text from this file, never data; every value is an argument.
func (s *Store) directMessages(ctx context.Context, name string, reader, other int64, where string, args []any, order string, limit int) ([]DirectMessage, error) {
	if reader == other || reader <= 0 || other <= 0 {
		return []DirectMessage{}, nil
	}
	low, high := friendPair(reader, other)
	all := append([]any{low, high, reader, reader}, args...)
	all = append(all, limit)
	rows, err := s.query(ctx, name,
		`SELECT m.id, m.sender, CASE WHEN m.sender = m.low_account THEN m.high_account ELSE m.low_account END,
		        s.principal_id, r.principal_id, s.handle, m.body, m.created_at
		 FROM direct_messages m
		 JOIN accounts s ON s.id = m.sender
		 JOIN accounts r ON r.id = CASE WHEN m.sender = m.low_account THEN m.high_account ELSE m.low_account END
		 WHERE m.low_account = ? AND m.high_account = ? AND (m.low_account = ? OR m.high_account = ?)
		   AND `+directVisible+` AND `+where+`
		 ORDER BY m.id `+order+` LIMIT ?`, all...)
	if err != nil {
		return nil, fmt.Errorf("reading direct messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DirectMessage{}
	for rows.Next() {
		var m DirectMessage
		if err := rows.Scan(&m.ID, &m.Sender, &m.Recipient, &m.SenderPrincipal, &m.RecipientPrincipal, &m.SenderHandle, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Correspondents lists the correspondences of an account, the newest first,
// leaving out those hidden by a block either way or a deleted account.
func (s *Store) Correspondents(ctx context.Context, account int64) ([]Correspondent, error) {
	rows, err := s.query(ctx, "Correspondents",
		`SELECT a.id, a.principal_id, a.handle, m.id, m.body, m.created_at, c.n
		 FROM (SELECT low_account, high_account, MAX(id) AS last, COUNT(*) AS n FROM direct_messages
		       WHERE low_account = ? OR high_account = ? GROUP BY low_account, high_account) c
		 JOIN direct_messages m ON m.id = c.last
		 JOIN accounts a ON a.id = CASE WHEN c.low_account = ? THEN c.high_account ELSE c.low_account END
		 WHERE `+directVisible+`
		 ORDER BY m.id DESC LIMIT ?`, account, account, account, maxCorrespondents)
	if err != nil {
		return nil, fmt.Errorf("reading correspondences: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Correspondent{}
	for rows.Next() {
		var c Correspondent
		if err := rows.Scan(&c.Account, &c.PrincipalID, &c.Handle, &c.LastID, &c.LastBody, &c.LastAt, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// WroteDirectSince says whether from has written to to since a time, in a
// correspondence neither has hidden.
func (s *Store) WroteDirectSince(ctx context.Context, from, to int64, since time.Time) (bool, error) {
	if from == to || from <= 0 || to <= 0 {
		return false, nil
	}
	low, high := friendPair(from, to)
	var n int
	err := s.queryRow(ctx, "WroteDirectSince",
		`SELECT COUNT(*) FROM (SELECT 1 FROM direct_messages m
		 WHERE m.low_account = ? AND m.high_account = ? AND m.sender = ? AND m.created_at > ? AND `+directVisible+` LIMIT 1)`,
		low, high, from, stamp(since)).Scan(&n)
	return n > 0, err
}

// DeleteDirectMessagesBefore deletes every message older than a time, with
// its translations, and says how many went.
func (s *Store) DeleteDirectMessagesBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.exec(ctx, "DeleteDirectMessagesBefore", `DELETE FROM direct_messages WHERE created_at < ?`, stamp(before))
	if err != nil {
		return 0, fmt.Errorf("deleting old direct messages: %w", err)
	}
	return affected(res), nil
}

// DeleteDirectMessagesOf deletes every correspondence of an account, for both
// of its people, with their translations.
func (s *Store) DeleteDirectMessagesOf(ctx context.Context, account int64) (int64, error) {
	res, err := s.exec(ctx, "DeleteDirectMessagesOf", `DELETE FROM direct_messages WHERE low_account = ? OR high_account = ?`, account, account)
	if err != nil {
		return 0, fmt.Errorf("deleting an account's direct messages: %w", err)
	}
	return affected(res), nil
}

// AddDirectTranslation keeps what a direct message came to in a language. A
// message deleted meanwhile keeps nothing, and that is no error.
func (s *Store) AddDirectTranslation(ctx context.Context, messageID int64, lang string, t ChatTranslation) error {
	_, err := s.exec(ctx, "AddDirectTranslation",
		`INSERT INTO direct_message_translations (message_id, lang, source, body)
		 SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM direct_messages WHERE id = ?)
		 ON CONFLICT (message_id, lang) DO UPDATE SET source = excluded.source, body = excluded.body`,
		messageID, lang, t.Source, t.Body, messageID)
	if err != nil {
		return fmt.Errorf("keeping a direct message's translation (message %d): %w", messageID, err)
	}
	return nil
}

// DirectTranslations are what the messages ids came to in lang, by message.
// The ids are those a read of DirectMessages returned to the reader.
func (s *Store) DirectTranslations(ctx context.Context, ids []int64, lang string) (map[int64]ChatTranslation, error) {
	out := map[int64]ChatTranslation{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, lang)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.query(ctx, "DirectTranslations",
		`SELECT message_id, source, body FROM direct_message_translations WHERE lang = ? AND message_id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("reading direct messages' translations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id int64
		var t ChatTranslation
		if err := rows.Scan(&id, &t.Source, &t.Body); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// ---- server settings --------------------------------------------------------

// The direct messages' setting: how many days a message is kept.
const (
	DMDaysKey     = "dm_days"
	DefaultDMDays = 60
	MinDMDays     = 1
	MaxDMDays     = 365
)

// ErrSettingRange is returned for a setting outside what it may be.
var ErrSettingRange = errors.New("store: that setting is out of range")

// DMDays is how many days a direct message is kept: what an administrator
// set, or DefaultDMDays.
func (s *Store) DMDays(ctx context.Context) (int, error) {
	var v string
	err := s.queryRow(ctx, "DMDays", `SELECT value FROM server_settings WHERE key = ?`, DMDaysKey).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultDMDays, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < MinDMDays || n > MaxDMDays {
		return DefaultDMDays, nil
	}
	return n, nil
}

// SetDMDays sets how many days a direct message is kept, from MinDMDays to
// MaxDMDays.
func (s *Store) SetDMDays(ctx context.Context, days int, now time.Time) error {
	if days < MinDMDays || days > MaxDMDays {
		return fmt.Errorf("%w: direct messages are kept from %d to %d days", ErrSettingRange, MinDMDays, MaxDMDays)
	}
	_, err := s.exec(ctx, "SetDMDays",
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		DMDaysKey, strconv.Itoa(days), stamp(now))
	return err
}
