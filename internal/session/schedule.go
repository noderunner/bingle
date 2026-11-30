package session

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/i18n"
	"github.com/noderunner/bingle/internal/mail"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/zone"
)

// Games set up for later (ADR 0109). A scheduled game is a room whose lobby stays open: it never starts
// by itself. It has a time, or a list of times for those invited to answer; when all of them have,
// the earliest time they can all make becomes its time.

const (
	// scheduleRange is how far ahead a game can be set.
	scheduleRange = 30 * 24 * time.Hour
	// maxSlots bounds the times offered for a game.
	maxSlots = 20
	// noAgreementWait is how long a creator has when no time suits everyone.
	noAgreementWait = 48 * time.Hour
	// scheduleEvery is how often the schedules are looked at.
	scheduleEvery = time.Minute
	// eventLength is the length of a game on a calendar: nobody can know, and it needs one.
	eventLength = time.Hour
)

var (
	// ErrBadSchedule is returned for a schedule that cannot be set as asked.
	ErrBadSchedule = errors.New("session: that game cannot be scheduled so")
	// ErrNotScheduled is returned for a game with no schedule, or none in that state.
	ErrNotScheduled = errors.New("session: that game is not waiting to be scheduled")
	// ErrNotScheduleCreator is returned to anybody else trying what its creator may do.
	ErrNotScheduleCreator = errors.New("session: only the player who scheduled this game can do that")
	// ErrNotInvited is returned to somebody answering who was not invited.
	ErrNotInvited = errors.New("session: you are not invited to this game")
)

// ScheduleRequest is what a setup asks for: a time or several, and who to invite.
type ScheduleRequest struct {
	At    *time.Time  `json:"at,omitempty"`
	Slots []time.Time `json:"slots,omitempty"`
	// Zone, with LocalAt or LocalSlots in place of At or Slots, gives wall times with no zone of their
	// own ("2026-03-29T14:30", as a datetime-local field holds them), read in that IANA zone (ADR 0171):
	// a time the clocks skip falls after the change, a time they repeat is the first.
	Zone       string   `json:"zone,omitempty"`
	LocalAt    string   `json:"local_at,omitempty"`
	LocalSlots []string `json:"local_slots,omitempty"`
	Invite     []string `json:"invite,omitempty"`
}

// ErrNotAZone is the answer to a time zone's name that is not one.
var ErrNotAZone = errors.New("session: that is not a time zone")

// WallTimes reads wall times typed in the zone called name, as the moments they are there (ADR 0171):
// as many as a game can be offered.
func WallTimes(name string, values []string) ([]time.Time, error) {
	loc, err := zone.Load(name)
	if err != nil {
		return nil, ErrNotAZone
	}
	if len(values) > maxSlots {
		return nil, fmt.Errorf("%w: offer between 1 and %d times", ErrBadSchedule, maxSlots)
	}
	out := make([]time.Time, 0, len(values))
	for _, v := range values {
		at, err := zone.Wall(v, loc)
		if err != nil {
			return nil, fmt.Errorf("%w: a time is YYYY-MM-DDTHH:MM", ErrBadSchedule)
		}
		out = append(out, at)
	}
	return out, nil
}

// readWallTimes puts a request's wall times, if it gave them, in place of its moments.
func (req *ScheduleRequest) readWallTimes() error {
	if req.Zone == "" && req.LocalAt == "" && len(req.LocalSlots) == 0 {
		return nil
	}
	if req.At != nil || len(req.Slots) > 0 {
		return fmt.Errorf("%w: give times with a zone or without one, not both", ErrBadSchedule)
	}
	if req.LocalAt != "" {
		at, err := WallTimes(req.Zone, []string{req.LocalAt})
		if err != nil {
			return err
		}
		req.At = &at[0]
	}
	if len(req.LocalSlots) > 0 {
		slots, err := WallTimes(req.Zone, req.LocalSlots)
		if err != nil {
			return err
		}
		req.Slots = slots
	}
	if req.At == nil && len(req.Slots) == 0 && !zone.Valid(req.Zone) {
		return ErrNotAZone
	}
	req.Zone, req.LocalAt, req.LocalSlots = "", "", nil
	return nil
}

// checkSlots makes sure times can be offered, and returns them in order.
func (m *Manager) checkSlots(slots []time.Time) ([]time.Time, error) {
	if len(slots) == 0 || len(slots) > maxSlots {
		return nil, fmt.Errorf("%w: offer between 1 and %d times", ErrBadSchedule, maxSlots)
	}
	now := m.now()
	out := make([]time.Time, 0, len(slots))
	seen := map[int64]bool{}
	for _, at := range slots {
		if err := m.checkWhen(at, now); err != nil {
			return nil, err
		}
		if !seen[at.Unix()] {
			seen[at.Unix()] = true
			out = append(out, at.UTC())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out, nil
}

func (m *Manager) checkWhen(at, now time.Time) error {
	if !at.After(now) {
		return fmt.Errorf("%w: choose a time that has not passed", ErrBadSchedule)
	}
	if at.After(now.Add(scheduleRange)) {
		return fmt.Errorf("%w: choose a time within 30 days", ErrBadSchedule)
	}
	return nil
}

// checkSchedule makes sure a schedule can be set: it needs an account, a real-time game and a time,
// and an open seat for each of those invited who has none kept for them. It returns who is invited.
func (m *Manager) checkSchedule(ctx context.Context, opts *CreateOptions, openSeats int, reserved map[int]store.Account) ([]store.Account, error) {
	req := opts.Schedule
	me := viewerAccount(ctx)
	if me == 0 {
		return nil, fmt.Errorf("%w: sign in first", ErrBadSchedule)
	}
	if opts.RealTime == nil {
		return nil, fmt.Errorf("%w: only a real-time game can be scheduled", ErrBadSchedule)
	}
	if err := req.readWallTimes(); err != nil {
		return nil, err
	}
	if (req.At == nil) == (len(req.Slots) == 0) {
		return nil, fmt.Errorf("%w: give one time or a list of times", ErrBadSchedule)
	}
	if req.At != nil {
		if err := m.checkWhen(*req.At, m.now()); err != nil {
			return nil, err
		}
	} else {
		slots, err := m.checkSlots(req.Slots)
		if err != nil {
			return nil, err
		}
		req.Slots = slots
		if len(req.Invite) == 0 {
			return nil, fmt.Errorf("%w: invite somebody to answer the times", ErrBadSchedule)
		}
	}
	kept := map[int64]bool{}
	for _, a := range reserved {
		kept[a.ID] = true
	}
	tooMany := fmt.Errorf("%w: that is more players than there are open seats", ErrBadSchedule)
	// A longer list cannot fit, and is refused before anybody on it is looked up.
	if len(req.Invite) > openSeats+len(kept) {
		return nil, tooMany
	}
	invited := make([]store.Account, 0, len(req.Invite))
	seen := map[int64]bool{me: true}
	needSeats := 0
	for _, handle := range req.Invite {
		other, err := m.activeAccount(ctx, handle)
		if err != nil {
			return nil, fmt.Errorf("%w: no player is called %q", ErrBadSchedule, strings.TrimSpace(handle))
		}
		if seen[other.ID] {
			continue
		}
		seen[other.ID] = true
		if m.blocks(ctx, me, other.ID) {
			return nil, fmt.Errorf("%w: you have blocked @%s", ErrBadSchedule, other.Handle)
		}
		settings, err := m.store.FriendSettings(ctx, other.ID)
		if err != nil {
			return nil, err
		}
		if !settings.AcceptInvites {
			return nil, fmt.Errorf("%w: @%s is not taking invitations to games", ErrBadSchedule, other.Handle)
		}
		invited = append(invited, other)
		if !kept[other.ID] {
			needSeats++
		}
	}
	if needSeats > openSeats {
		return nil, tooMany
	}
	if !m.chat.allow("schedule|"+fmt.Sprint(me), m.now()) {
		return nil, ErrChatTooFast
	}
	return invited, nil
}

// mailAccount sends an account a mail about a schedule, if it has a confirmed address. A mail that
// cannot go is no failure of what it tells: the lobby and the friends list say the same.
func (m *Manager) mailAccount(ctx context.Context, a store.Account, build func(base string) mail.Message) {
	if !m.MailEnabled() || !a.EmailVerified {
		return
	}
	_ = m.SendAccountMail(ctx, "schedule", a.Email, "", build)
}

// gameNameOf is what a mail calls a game.
func (m *Manager) gameNameOf(defID string) string {
	if title, _ := m.GameListLabel(defID); title != "" {
		return title
	}
	if compiled, ok := m.catalog.Get(defID); ok {
		return compiled.Definition.Title()
	}
	return "a game"
}

// calendarEvent is a game on the calendar of address.
func (m *Manager) calendarEvent(game store.Game, sched store.Schedule, method, address, base, lang string) mail.Event {
	start, _ := time.Parse(time.RFC3339, sched.StartAt)
	from, _ := m.NotifyFrom()
	return mail.Event{
		UID:       "game-" + game.RoomCode + "@bingle",
		Seq:       sched.IcsSeq,
		Start:     start,
		End:       start.Add(eventLength),
		Summary:   m.branded(mail.EventSummary(lang, m.gameNameOf(game.GameDefID))),
		URL:       base + "/game/" + game.RoomCode,
		Method:    method,
		Organizer: from,
		Attendee:  address,
		Lang:      lang,
	}
}

// sendCalendar sends an account the game's time, for its calendar.
func (m *Manager) sendCalendar(ctx context.Context, game store.Game, sched store.Schedule, a store.Account) {
	m.mailAccount(ctx, a, func(base string) mail.Message {
		return mail.GameScheduled(a.MailLanguage(), a.MailZone(), a.Email, m.gameNameOf(game.GameDefID), game.RoomCode, base, m.calendarEvent(game, sched, "REQUEST", a.Email, base, a.MailLanguage()), m.now())
	})
}

// saveSchedule records the schedule of a new game, tells those invited, and tells its creator's calendar.
func (m *Manager) saveSchedule(ctx context.Context, game store.Game, req *ScheduleRequest, invited []store.Account) error {
	me := viewerAccount(ctx)
	sched := store.Schedule{GameID: game.ID, CreatorAccount: me, Status: store.SchedPolling}
	if req.At != nil {
		sched.Status = store.SchedScheduled
		sched.StartAt = req.At.UTC().Format(time.RFC3339)
	}
	if err := m.store.SaveSchedule(ctx, sched); err != nil {
		return err
	}
	now := m.now().UTC()
	creator, err := m.store.AccountByID(ctx, me)
	if err != nil {
		return err
	}
	// The creator has a row too, for news of the game, and can make all the times they offered.
	if err := m.store.AddGameInvite(ctx, game.ID, me, me, now); err != nil {
		return err
	}
	if _, err := m.store.AnswerGameInvite(ctx, game.ID, me, store.InviteAccepted); err != nil {
		return err
	}
	if err := m.offerSlots(ctx, game.ID, me, req.Slots); err != nil {
		return err
	}
	name := m.gameNameOf(game.GameDefID)
	var at time.Time
	if req.At != nil {
		at = *req.At
	}
	for _, other := range invited {
		if err := m.store.AddGameInvite(ctx, game.ID, other.ID, me, now); err != nil {
			return err
		}
		// Somebody who has blocked the creator is invited, unseen: an invitation nobody answers.
		if m.blocks(ctx, other.ID, me) {
			continue
		}
		m.tellFriends(other.PrincipalID)
		a := other
		m.mailAccount(ctx, a, func(base string) mail.Message {
			return mail.GameInvitation(a.MailLanguage(), a.MailZone(), a.Email, creator.Handle, name, game.RoomCode, base, at, req.At == nil)
		})
	}
	if req.At != nil {
		m.sendCalendar(ctx, game, sched, creator)
	}
	return nil
}

// offerSlots offers times, all of which the creator can make to begin with.
func (m *Manager) offerSlots(ctx context.Context, gameID, creator int64, times []time.Time) error {
	if len(times) == 0 {
		return nil
	}
	if err := m.store.ReplaceSlots(ctx, gameID, times); err != nil {
		return err
	}
	slots, err := m.store.SlotsOf(ctx, gameID)
	if err != nil {
		return err
	}
	for _, slot := range slots {
		if err := m.store.SetVote(ctx, slot.ID, creator, true); err != nil {
			return err
		}
	}
	return nil
}

// GameSlotView is a time offered, as a page shows it.
type GameSlotView struct {
	ID    int64  `json:"id"`
	At    string `json:"at"`
	Count int    `json:"count"`
	Mine  bool   `json:"mine,omitempty"`
	Past  bool   `json:"past,omitempty"`
}

// GamePersonView is somebody a muster counts, as a page shows them: an account invited, or
// somebody else holding a seat (ADR 0175).
type GamePersonView struct {
	// Handle is an invited account's handle; empty for a seat holder.
	Handle string `json:"handle"`
	// Name is the name a seat holder with no invitation sits under.
	Name string `json:"name,omitempty"`
	// Seated says they are counted for holding a seat, with no invitation: a guest who came with the seat code, say.
	Seated bool   `json:"seated,omitempty"`
	Status string `json:"status"`
	// Answered says they have said which times they can make.
	Answered bool `json:"answered,omitempty"`
}

// GameScheduleView is a game's schedule, as a page shows it.
type GameScheduleView struct {
	Status   string           `json:"status"`
	StartAt  string           `json:"start_at,omitempty"`
	DecideBy string           `json:"decide_by,omitempty"`
	Creator  string           `json:"creator"`
	Mine     bool             `json:"mine,omitempty"`
	CanVote  bool             `json:"can_vote,omitempty"`
	People   []GamePersonView `json:"people"`
	Slots    []GameSlotView   `json:"slots,omitempty"`
}

// GameSchedule reads a game's schedule as the one asking sees it; nil for a game with none.
func (m *Manager) GameSchedule(ctx context.Context, room string) (*GameScheduleView, error) {
	game, err := m.store.GetGame(ctx, canonRoom(room))
	if err != nil {
		return nil, err
	}
	sched, err := m.store.ScheduleOf(ctx, game.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	creator, err := m.store.AccountByID(ctx, sched.CreatorAccount)
	if err != nil {
		return nil, err
	}
	me := viewerAccount(ctx)
	principal := auth.IDFrom(ctx)
	out := &GameScheduleView{Status: sched.Status, StartAt: sched.StartAt, DecideBy: sched.DecideBy, Creator: creator.Handle, Mine: me != 0 && me == sched.CreatorAccount, People: []GamePersonView{}}
	voters, err := m.musterVoters(ctx, game.ID)
	if err != nil {
		return nil, err
	}
	slots, err := m.store.SlotsOf(ctx, game.ID)
	if err != nil {
		return nil, err
	}
	var self *voter
	for i, v := range voters {
		if (me != 0 && v.account == me) || (v.seated && principal != "" && v.principal == principal) {
			self = &voters[i]
		}
		if v.account != 0 && v.account == sched.CreatorAccount {
			continue
		}
		person := GamePersonView{Handle: v.name, Status: v.status, Answered: v.answered(slots)}
		if v.seated {
			person = GamePersonView{Name: v.name, Seated: true, Status: v.status, Answered: person.Answered}
		}
		out.People = append(out.People, person)
	}
	out.CanVote = out.Mine || (self != nil && self.counted())
	// The times are shown while they are being answered; once one is agreed it is the game's.
	if sched.Status == store.SchedPolling || sched.Status == store.SchedNoAgreement {
		now := m.now()
		counted := countedOf(voters)
		for _, slot := range slots {
			n := 0
			for _, v := range counted {
				if v.can(slot) {
					n++
				}
			}
			out.Slots = append(out.Slots, GameSlotView{ID: slot.ID, At: slot.At.Format(time.RFC3339), Count: n, Mine: self != nil && self.can(slot), Past: !slot.At.After(now)})
		}
	}
	return out, nil
}

// mayStartScheduled says whether a seated player other than the host may start a game: from its time on.
func (m *Manager) mayStartScheduled(ctx context.Context, gameID int64) bool {
	sched, err := m.store.ScheduleOf(ctx, gameID)
	if err != nil || sched.Status != store.SchedScheduled {
		return false
	}
	at, err := time.Parse(time.RFC3339, sched.StartAt)
	return err == nil && !m.now().Before(at)
}

// markScheduleStarted notes that a scheduled game has begun.
func (m *Manager) markScheduleStarted(ctx context.Context, gameID int64) {
	sched, err := m.store.ScheduleOf(ctx, gameID)
	if err != nil {
		return
	}
	sched.Status = store.SchedStarted
	_ = m.store.SaveSchedule(ctx, sched)
}

// loadSchedule reads what an action on a room's schedule needs.
func (m *Manager) loadSchedule(ctx context.Context, room string) (store.Game, store.Schedule, error) {
	game, err := m.store.GetGame(ctx, room)
	if err != nil {
		return store.Game{}, store.Schedule{}, err
	}
	sched, err := m.store.ScheduleOf(ctx, game.ID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Game{}, store.Schedule{}, ErrNotScheduled
	}
	return game, sched, err
}

// VoteSlot says whether the one asking can make a time: an account invited (saying so accepts an
// invitation still open), or anybody holding a seat in the game (ADR 0175).
func (m *Manager) VoteSlot(ctx context.Context, room string, slotID int64, on bool) error {
	room = canonRoom(room)
	unlock := m.lockRoom(ctx, room)
	defer unlock()
	game, sched, err := m.loadSchedule(ctx, room)
	if err != nil {
		return err
	}
	if sched.Status != store.SchedPolling && sched.Status != store.SchedNoAgreement {
		return ErrNotScheduled
	}
	voters, err := m.musterVoters(ctx, game.ID)
	if err != nil {
		return err
	}
	me, principal := viewerAccount(ctx), auth.IDFrom(ctx)
	var self *voter
	for i, v := range voters {
		if v.counted() && ((me != 0 && v.account == me) || (v.seated && principal != "" && v.principal == principal)) {
			self = &voters[i]
		}
	}
	if self == nil {
		return ErrNotInvited
	}
	slots, err := m.store.SlotsOf(ctx, game.ID)
	if err != nil {
		return err
	}
	found := false
	for _, slot := range slots {
		if slot.ID == slotID {
			found = true
			if !slot.At.After(m.now()) {
				return fmt.Errorf("%w: that time has passed", ErrBadSchedule)
			}
		}
	}
	if !found {
		return fmt.Errorf("%w: no such time", ErrBadSchedule)
	}
	if self.account != 0 {
		if self.status == store.InvitePending {
			if _, err := m.store.AnswerGameInvite(ctx, game.ID, self.account, store.InviteAccepted); err != nil {
				return err
			}
			m.tellFriends(self.principal)
		}
		err = m.store.SetVote(ctx, slotID, self.account, on)
	} else {
		err = m.store.SetPrincipalVote(ctx, slotID, self.principal, on)
	}
	if err != nil {
		return err
	}
	if err := m.resolveSchedule(ctx, game, sched); err != nil {
		return err
	}
	m.publishState(ctx, room, "join")
	return nil
}

// resolveSchedule looks at a game's answers. It waits until everybody counted has answered; then the
// earliest time still to come that they can all make is the game's time, and if there is none, its
// creator is told.
func (m *Manager) resolveSchedule(ctx context.Context, game store.Game, sched store.Schedule) error {
	if sched.Status != store.SchedPolling && sched.Status != store.SchedNoAgreement {
		return nil
	}
	voters, err := m.musterVoters(ctx, game.ID)
	if err != nil {
		return err
	}
	slots, err := m.store.SlotsOf(ctx, game.ID)
	if err != nil {
		return err
	}
	counted := countedOf(voters)
	for _, v := range counted {
		if !v.answered(slots) {
			return nil
		}
	}
	now := m.now()
	for _, slot := range slots {
		if !slot.At.After(now) {
			continue
		}
		all := true
		for _, v := range counted {
			all = all && v.can(slot)
		}
		if all {
			return m.fixSchedule(ctx, game, sched, slot.At, counted)
		}
	}
	if sched.Status == store.SchedPolling {
		return m.noAgreement(ctx, game, sched)
	}
	return nil
}

// fixSchedule makes a time the game's time, and tells everybody's calendar.
func (m *Manager) fixSchedule(ctx context.Context, game store.Game, sched store.Schedule, at time.Time, counted []voter) error {
	sched.Status = store.SchedScheduled
	sched.StartAt = at.UTC().Format(time.RFC3339)
	sched.DecideBy = ""
	sched.IcsSeq++
	if err := m.store.SaveSchedule(ctx, sched); err != nil {
		return err
	}
	// The times and their answers are kept: somebody who sits down later opens the vote again
	// (seatTakenInMuster). A seat holder with no account sees the time in the lobby.
	for _, v := range counted {
		if v.account == 0 {
			continue
		}
		// Somebody who answers has accepted.
		if _, err := m.store.AnswerGameInvite(ctx, game.ID, v.account, store.InviteAccepted); err != nil {
			return err
		}
		if err := m.store.SetInviteNotice(ctx, game.ID, v.account, "a time has been set. Open the game to see it."); err != nil {
			return err
		}
		if m.blocks(ctx, v.account, sched.CreatorAccount) {
			continue
		}
		a, err := m.store.AccountByID(ctx, v.account)
		if err != nil {
			return err
		}
		m.tellFriends(a.PrincipalID)
		m.sendCalendar(ctx, game, sched, a)
	}
	return nil
}

// noAgreement gives a game's creator their time to do something about it.
func (m *Manager) noAgreement(ctx context.Context, game store.Game, sched store.Schedule) error {
	by := m.now().UTC().Add(noAgreementWait)
	sched.Status = store.SchedNoAgreement
	sched.DecideBy = by.Format(time.RFC3339)
	if err := m.store.SaveSchedule(ctx, sched); err != nil {
		return err
	}
	creator, err := m.store.AccountByID(ctx, sched.CreatorAccount)
	if err != nil {
		return err
	}
	if err := m.store.SetInviteNotice(ctx, game.ID, creator.ID, "no time suits everyone. Offer new times or cancel it within 48 hours."); err != nil {
		return err
	}
	m.tellFriends(creator.PrincipalID)
	m.mailAccount(ctx, creator, func(base string) mail.Message {
		return mail.NoCommonTime(creator.MailLanguage(), creator.MailZone(), creator.Email, m.gameNameOf(game.GameDefID), game.RoomCode, base, by)
	})
	return nil
}

// DecideSchedule is the creator ceasing to wait: whoever has not answered is left out.
func (m *Manager) DecideSchedule(ctx context.Context, me store.Account, room string) error {
	room = canonRoom(room)
	unlock := m.lockRoom(ctx, room)
	defer unlock()
	game, sched, err := m.creatorsSchedule(ctx, me, room)
	if err != nil {
		return err
	}
	if sched.Status != store.SchedPolling && sched.Status != store.SchedNoAgreement {
		return ErrNotScheduled
	}
	voters, err := m.musterVoters(ctx, game.ID)
	if err != nil {
		return err
	}
	slots, err := m.store.SlotsOf(ctx, game.ID)
	if err != nil {
		return err
	}
	for _, v := range countedOf(voters) {
		if v.answered(slots) {
			continue
		}
		if v.seated {
			if err := m.store.DropSeat(ctx, game.ID, v.principal); err != nil {
				return err
			}
			continue
		}
		if _, err := m.store.AnswerGameInvite(ctx, game.ID, v.account, store.InviteDropped); err != nil {
			return err
		}
		m.tellFriends(v.principal)
	}
	if err := m.resolveSchedule(ctx, game, sched); err != nil {
		return err
	}
	m.publishState(ctx, room, "join")
	return nil
}

func (m *Manager) creatorsSchedule(ctx context.Context, me store.Account, room string) (store.Game, store.Schedule, error) {
	game, sched, err := m.loadSchedule(ctx, room)
	if err != nil {
		return game, sched, err
	}
	if sched.CreatorAccount != me.ID {
		return game, sched, ErrNotScheduleCreator
	}
	return game, sched, nil
}

// OfferNewTimes is the creator offering other times, and everybody starts again.
func (m *Manager) OfferNewTimes(ctx context.Context, me store.Account, room string, times []time.Time) error {
	room = canonRoom(room)
	unlock := m.lockRoom(ctx, room)
	defer unlock()
	game, sched, err := m.creatorsSchedule(ctx, me, room)
	if err != nil {
		return err
	}
	if sched.Status != store.SchedPolling && sched.Status != store.SchedNoAgreement {
		return ErrNotScheduled
	}
	checked, err := m.checkSlots(times)
	if err != nil {
		return err
	}
	if err := m.offerSlots(ctx, game.ID, me.ID, checked); err != nil {
		return err
	}
	sched.Status = store.SchedPolling
	sched.DecideBy = ""
	if err := m.store.SaveSchedule(ctx, sched); err != nil {
		return err
	}
	if err := m.store.SetInviteNotice(ctx, game.ID, me.ID, ""); err != nil {
		return err
	}
	invited, err := m.store.InviteesOf(ctx, game.ID)
	if err != nil {
		return err
	}
	for _, v := range invited {
		if v.Account.ID == me.ID || (v.Status != store.InvitePending && v.Status != store.InviteAccepted) {
			continue
		}
		if err := m.store.SetInviteNotice(ctx, game.ID, v.Account.ID, "new times have been offered. Open the game to answer."); err != nil {
			return err
		}
		if m.blocks(ctx, v.Account.ID, me.ID) {
			continue
		}
		m.tellFriends(v.Account.PrincipalID)
		a := v.Account
		m.mailAccount(ctx, a, func(base string) mail.Message {
			return mail.NewTimesOffered(a.MailLanguage(), a.Email, m.gameNameOf(game.GameDefID), game.RoomCode, base)
		})
	}
	m.tellFriends(me.PrincipalID)
	m.publishState(ctx, room, "join")
	return nil
}

// CancelSchedule is the creator closing a game that has not started.
func (m *Manager) CancelSchedule(ctx context.Context, me store.Account, room string) error {
	room = canonRoom(room)
	unlock := m.lockRoom(ctx, room)
	defer unlock()
	game, sched, err := m.creatorsSchedule(ctx, me, room)
	if err != nil {
		return err
	}
	return m.closeSchedule(ctx, game, sched, "mail.closed_cancelled")
}

// closeSchedule closes a game that will not be played, and tells everybody invited why: reason is a
// key of the catalog, for each one's mail in their own language.
func (m *Manager) closeSchedule(ctx context.Context, game store.Game, sched store.Schedule, reason string) error {
	if sched.Status == store.SchedStarted || sched.Status == store.SchedClosed || game.Status != "waiting" {
		return ErrNotScheduled
	}
	// A time was sent to calendars if one was agreed, even if somebody new has opened the vote
	// again since (it is kept in StartAt).
	hadTime := sched.Status == store.SchedScheduled || sched.StartAt != ""
	sched.Status = store.SchedClosed
	sched.IcsSeq++
	if err := m.store.SaveSchedule(ctx, sched); err != nil {
		return err
	}
	if err := m.store.FinishGame(ctx, game.ID, nil, "unscheduled"); err != nil {
		return err
	}
	invited, err := m.store.InviteesOf(ctx, game.ID)
	if err != nil {
		return err
	}
	for _, v := range invited {
		if v.Status == store.InviteDeclined || v.Status == store.InviteDropped {
			continue
		}
		if err := m.store.SetInviteNotice(ctx, game.ID, v.Account.ID, "closed: "+i18n.T(i18n.Default, reason)); err != nil {
			return err
		}
		if m.blocks(ctx, v.Account.ID, sched.CreatorAccount) {
			continue
		}
		m.tellFriends(v.Account.PrincipalID)
		a := v.Account
		// Only those who were sent the time have an entry on their calendars to take back.
		withEntry := hadTime && (v.Status == store.InviteAccepted)
		m.mailAccount(ctx, a, func(base string) mail.Message {
			var event *mail.Event
			if withEntry {
				e := m.calendarEvent(game, sched, "CANCEL", a.Email, base, a.MailLanguage())
				event = &e
			}
			return mail.GameCancelled(a.MailLanguage(), a.Email, m.gameNameOf(game.GameDefID), game.RoomCode, reason, base, event, m.now())
		})
	}
	m.publishState(ctx, game.RoomCode, "join")
	return nil
}

// tellAcceptedTime sends somebody who has just accepted the game's time, if it has one.
func (m *Manager) tellAcceptedTime(ctx context.Context, game store.Game, a store.Account) error {
	sched, err := m.store.ScheduleOf(ctx, game.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if sched.Status == store.SchedScheduled {
		m.sendCalendar(ctx, game, sched, a)
		return nil
	}
	return m.resolveSchedule(ctx, game, sched)
}

// GameCalendar is a game's time as a file to download, with no people in it, its words in lang.
func (m *Manager) GameCalendar(ctx context.Context, room, base, lang string) (string, error) {
	game, sched, err := m.loadSchedule(ctx, canonRoom(room))
	if err != nil {
		return "", err
	}
	if sched.Status != store.SchedScheduled {
		return "", ErrNotScheduled
	}
	if base == "" {
		base = m.publicBase()
	}
	return m.calendarEvent(game, sched, "PUBLISH", "", base, lang).ICS(m.now()), nil
}

// publicBase is the server's public URL, where one is known.
func (m *Manager) publicBase() string {
	if m.notify != nil {
		return m.notify.opts.BaseURL
	}
	return ""
}

// RunSchedules moves on the games nobody has answered: one whose last time has passed has no
// agreement, and one whose creator has let the 48 hours go by is closed.
func (m *Manager) RunSchedules(ctx context.Context) {
	t := time.NewTicker(scheduleEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.CheckSchedules(ctx)
		}
	}
}

// CheckSchedules looks at each game waiting for a decision.
func (m *Manager) CheckSchedules(ctx context.Context) {
	rooms, err := m.store.OpenSchedules(ctx)
	if err != nil {
		m.logger().Error("schedule: could not read the games waiting for a decision", "err", err)
		return
	}
	for _, room := range rooms {
		if err := m.checkSchedule1(ctx, room); err != nil && !errors.Is(err, ErrNotScheduled) {
			m.logger().Error("schedule: could not move a game on", "err", err)
		}
	}
}

func (m *Manager) checkSchedule1(ctx context.Context, room string) error {
	unlock := m.lockRoom(ctx, room)
	defer unlock()
	game, sched, err := m.loadSchedule(ctx, room)
	if err != nil {
		return err
	}
	now := m.now()
	switch sched.Status {
	case store.SchedNoAgreement:
		by, err := time.Parse(time.RFC3339, sched.DecideBy)
		if err != nil || now.Before(by) {
			return err
		}
		return m.closeSchedule(ctx, game, sched, "mail.closed_no_time")
	case store.SchedPolling:
		slots, err := m.store.SlotsOf(ctx, game.ID)
		if err != nil {
			return err
		}
		for _, slot := range slots {
			if slot.At.After(now) {
				return nil
			}
		}
		if err := m.noAgreement(ctx, game, sched); err != nil {
			return err
		}
		m.publishState(ctx, room, "join")
	}
	return nil
}
