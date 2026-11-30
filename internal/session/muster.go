package session

import (
	"context"
	"errors"
	"time"

	"github.com/noderunner/bingle/internal/store"
)

// Who a muster counts (ADR 0175, amending ADR 0109): its creator and the accounts invited, as
// before, and now everybody else holding a seat in its game. In an invite-only game that is a
// guest, or an account, who sat down with the seat code (ADR 0173). Those are known by their
// principal, so a guest who signs up keeps their answers (the principal's rows go with it).

// voter is one person a muster counts, or counted.
type voter struct {
	// account is an invited account's; 0 for somebody holding a seat with no invitation.
	account int64
	// principal is who they are: an invited account's own, or the seat holder's.
	principal string
	// name is an account's handle, or the name a seat holder sits under.
	name string
	// status is the invitation's (pending, accepted, declined, dropped); a seat holder is
	// accepted, or dropped once the creator stopped waiting for them.
	status string
	seated bool
}

// counted says whether the muster waits for their answer.
func (v voter) counted() bool {
	return v.status == store.InvitePending || v.status == store.InviteAccepted
}

// can says whether they said they can make slot.
func (v voter) can(slot store.Slot) bool {
	return (v.account != 0 && slot.Voters[v.account]) || (v.principal != "" && slot.PrincipalVoters[v.principal])
}

// answered says whether they have said which times they can make.
func (v voter) answered(slots []store.Slot) bool {
	for _, slot := range slots {
		if v.can(slot) {
			return true
		}
	}
	return false
}

// musterVoters lists everybody a game's muster counts or counted: those invited (its creator
// among them), then everybody else holding a seat at its table, by principal. A bot is nobody.
func (m *Manager) musterVoters(ctx context.Context, gameID int64) ([]voter, error) {
	invited, err := m.store.InviteesOf(ctx, gameID)
	if err != nil {
		return nil, err
	}
	dropped, err := m.store.DroppedSeats(ctx, gameID)
	if err != nil {
		return nil, err
	}
	players, err := m.store.ListPlayers(ctx, gameID)
	if err != nil {
		return nil, err
	}
	out := make([]voter, 0, len(invited)+len(players))
	seen := map[string]bool{}
	for _, v := range invited {
		out = append(out, voter{account: v.Account.ID, principal: v.Account.PrincipalID, name: v.Account.Handle, status: v.Status})
		if v.Account.PrincipalID != "" {
			seen[v.Account.PrincipalID] = true
		}
	}
	for _, p := range players {
		if p.Bot != "" || p.PrincipalID == "" || seen[p.PrincipalID] {
			continue
		}
		seen[p.PrincipalID] = true
		status := store.InviteAccepted
		if dropped[p.PrincipalID] {
			status = store.InviteDropped
		}
		out = append(out, voter{principal: p.PrincipalID, name: p.Name, status: status, seated: true})
	}
	return out, nil
}

// countedOf keeps those the muster waits for.
func countedOf(voters []voter) []voter {
	var out []voter
	for _, v := range voters {
		if v.counted() {
			out = append(out, v)
		}
	}
	return out
}

// seatTakenInMuster is somebody sitting down in a muster's game. Somebody it did not count
// before is counted from now on; if a time had been agreed and is still to come, the vote opens
// again until they have answered (the maintainer's choice), everybody's answers kept. The room's
// lock is held.
func (m *Manager) seatTakenInMuster(ctx context.Context, game store.Game, principal string) error {
	sched, err := m.store.ScheduleOf(ctx, game.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil || sched.Status != store.SchedScheduled || principal == "" {
		return err
	}
	at, err := time.Parse(time.RFC3339, sched.StartAt)
	if err != nil || !at.After(m.now()) {
		return nil
	}
	// A game set for one time from the start had no times to choose from: there is no vote.
	slots, err := m.store.SlotsOf(ctx, game.ID)
	if err != nil || len(slots) == 0 {
		return err
	}
	voters, err := m.musterVoters(ctx, game.ID)
	if err != nil {
		return err
	}
	newcomer := false
	for _, v := range voters {
		newcomer = newcomer || (v.seated && v.principal == principal && v.counted() && !v.answered(slots))
	}
	if !newcomer {
		return nil
	}
	// The time agreed is kept as it was sent (StartAt), so that closing the game takes it back
	// from the calendars, and agreeing again updates it.
	sched.Status = store.SchedPolling
	if err := m.store.SaveSchedule(ctx, sched); err != nil {
		return err
	}
	for _, v := range countedOf(voters) {
		if v.account == 0 {
			continue
		}
		if err := m.store.SetInviteNotice(ctx, game.ID, v.account, "somebody new has joined, so the time is open again. Open the game to see it."); err != nil {
			return err
		}
		if m.blocks(ctx, v.account, sched.CreatorAccount) {
			continue
		}
		m.tellFriends(v.principal)
	}
	return nil
}

// seatLeftInMuster is somebody leaving their seat in a muster's game: their answers go, and the
// muster no longer waits for them. The room's lock is held.
func (m *Manager) seatLeftInMuster(ctx context.Context, game store.Game, principal string) error {
	if principal == "" {
		return nil
	}
	sched, err := m.store.ScheduleOf(ctx, game.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// An invited account's answers stand: its invitation counts it, seated or not.
	invited, err := m.store.InviteesOf(ctx, game.ID)
	if err != nil {
		return err
	}
	for _, v := range invited {
		if v.Account.PrincipalID == principal {
			return nil
		}
	}
	if err := m.store.ForgetPrincipalVotes(ctx, game.ID, principal); err != nil {
		return err
	}
	return m.resolveSchedule(ctx, game, sched)
}
