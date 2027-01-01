package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// moveBuckets count moves, not seconds: how many legal moves a position
// offers, from a forced single move to the thousand-odd of a wide-open
// Cthulhu Wars turn.
var moveBuckets = []float64{1, 2, 3, 5, 8, 13, 21, 34, 55, 89, 150, 250, 500, 1000}

// MoveResult is how a move turned out. The set is closed, because it is a
// label.
type MoveResult string

// The outcomes of a move.
const (
	// MoveApplied: the move was legal and the game moved on.
	MoveApplied MoveResult = "applied"
	// MoveIllegal: the ruleset refused it. A spike means a rules change or a
	// stale client, and is one of the two most valuable things in this plan.
	MoveIllegal MoveResult = "illegal"
	// MoveFailed: something other than the rules went wrong — the position
	// would not unmarshal, the database refused the write.
	MoveFailed MoveResult = "failed"
)

// Slot names the pools whose queues are worth watching: the CPU semaphores
// that are where load first hurts. Closed set, because it is a label.
type Slot string

// The pools.
const (
	SlotHint  Slot = "hint"
	SlotBot   Slot = "bot"
	SlotMatch Slot = "match"
	// SlotLive and SlotBackground are the two classes of the shared CPU
	// budget (internal/cpu, ADR 0162): live play, which never waits for it,
	// and background work, which waits and gives way.
	SlotLive       Slot = "live"
	SlotBackground Slot = "background"
)

// maxEndReason caps the length of an end-reason label. A ruleset's reasons are
// a short closed set ("ply-limit", "no-legal-moves", "resign"), but a label is
// published and a reason is a string from game code, so anything unexpected
// becomes "other" rather than a new series.
const maxEndReason = 40

// Move records a move the engine applied or refused: how it turned out, how
// long Apply took, and — when the game ended — why.
func (m *Metrics) Move(game string, result MoveResult, apply time.Duration) {
	if m == nil {
		return
	}
	m.gameMoves.WithLabelValues(game, string(result)).Inc()
	if result == MoveApplied {
		m.gameApply.WithLabelValues(game).Observe(apply.Seconds())
	}
	if result == MoveIllegal {
		m.gameIllegal.WithLabelValues(game).Inc()
	}
}

// Finished records a game that ended, and why.
//
// A spike in "ply-limit" or "no-legal-moves" means a rule stopped working,
// which is why this is one of the two series the plan calls most valuable.
func (m *Metrics) Finished(game, endReason string) {
	if m == nil {
		return
	}
	m.gameFinished.WithLabelValues(game, safeReason(endReason)).Inc()
}

// RatedOutcome is what became of a rated game that ended: a closed set of labels.
type RatedOutcome string

const (
	RatedRecorded   RatedOutcome = "rated"
	RatedNoMoves    RatedOutcome = "no_moves"
	RatedDailyLimit RatedOutcome = "daily_limit"
	RatedVoid       RatedOutcome = "void"
	RatedFailed     RatedOutcome = "failed"
)

// RatedResult records what became of a rated game. "failed" is the one to watch:
// a result is written away from the move that ended the game, so nothing else
// would say that it stopped working.
func (m *Metrics) RatedResult(outcome RatedOutcome) {
	if m == nil {
		return
	}
	m.ratedResults.WithLabelValues(string(outcome)).Inc()
}

// CountOutcome is what became of a finished game looked at for its players'
// lasting counts (ADR 0130): a closed set of labels.
type CountOutcome string

const (
	CountCounted CountOutcome = "counted"
	CountSkipped CountOutcome = "skipped"
	CountFailed  CountOutcome = "failed"
)

// GameCount records what became of a finished game's counts. "failed" is the
// one to watch: counts are written away from the move that ended the game, and
// a badge waiting on one would never come.
func (m *Metrics) GameCount(outcome CountOutcome) {
	if m == nil {
		return
	}
	m.gameCounts.WithLabelValues(string(outcome)).Inc()
}

// SummaryOutcome is what became of a finished game looked at for its players'
// statistics (ADR 0188): a closed set of labels.
type SummaryOutcome string

const (
	SummaryRead    SummaryOutcome = "read"
	SummarySkipped SummaryOutcome = "skipped"
	SummaryFailed  SummaryOutcome = "failed"
)

// GameSummary records what became of a finished game's summaries. "failed" is
// the one to watch: a game nothing could read is missing from its players'
// statistics, and retention may delete it.
func (m *Metrics) GameSummary(outcome SummaryOutcome) {
	if m == nil {
		return
	}
	m.gameSummaries.WithLabelValues(string(outcome)).Inc()
}

// BadgeCheck is what became of a game's badges checked during play (ADR
// 0130): a closed set of labels.
type BadgeCheck string

const (
	BadgeChecked BadgeCheck = "checked"
	BadgeSkipped BadgeCheck = "skipped"
	BadgeFailed  BadgeCheck = "failed"
)

// BadgeCheck records a check of a game's badges during play. "failed" is
// the one to watch: the check runs away from the moves, and nothing else
// would say it had stopped.
func (m *Metrics) BadgeCheck(outcome BadgeCheck) {
	if m == nil {
		return
	}
	m.badgeChecks.WithLabelValues(string(outcome)).Inc()
}

// FactsUndeclared counts facts a game's rules reported without declaring them
// (ADR 0129). They are dropped, so a badge that wanted them never comes: any
// count above zero is a bug in that game's rules.
func (m *Metrics) FactsUndeclared(game string, n int) {
	if m == nil || n == 0 {
		return
	}
	m.factsDropped.WithLabelValues(game).Add(float64(n))
}

// safeReason keeps the end-reason label a closed set.
func safeReason(reason string) string {
	if reason == "" {
		return "none"
	}
	if len(reason) > maxEndReason {
		return "other"
	}
	for i := 0; i < len(reason); i++ {
		c := reason[i]
		ok := c == '-' || c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !ok {
			return "other"
		}
	}
	return reason
}

// Legal records how long working out the legal moves took, and how many there
// were.
func (m *Metrics) Legal(game string, d time.Duration, moves int) {
	if m == nil {
		return
	}
	m.gameLegal.WithLabelValues(game).Observe(d.Seconds())
	m.gameLegalMoves.WithLabelValues(game).Observe(float64(moves))
}

// BotSearch records one bot's turn of thinking.
func (m *Metrics) BotSearch(bot, game string, d time.Duration) {
	if m == nil {
		return
	}
	m.botSearch.WithLabelValues(bot, game).Observe(d.Seconds())
}

// SlotWait records how long a caller queued for one of the CPU pools. Queue
// *wait* is the number that matters as load grows: the pools stay full and the
// work takes the same time, so the only sign of trouble is that getting in
// takes longer.
func (m *Metrics) SlotWait(pool Slot, d time.Duration) {
	if m == nil {
		return
	}
	m.slotWait.WithLabelValues(string(pool)).Observe(d.Seconds())
}

// SlotEnter and SlotLeave track how much of a pool is in use.
func (m *Metrics) SlotEnter(pool Slot) {
	if m == nil {
		return
	}
	m.slotInUse.WithLabelValues(string(pool)).Inc()
}

// SlotLeave is SlotEnter's other half; always deferred.
func (m *Metrics) SlotLeave(pool Slot) {
	if m == nil {
		return
	}
	m.slotInUse.WithLabelValues(string(pool)).Dec()
}

// SlotInUse sets how much of a pool is in use, for a pool that counts its own
// (the shared CPU budget) rather than entering and leaving.
func (m *Metrics) SlotInUse(pool Slot, n int) {
	if m == nil {
		return
	}
	m.slotInUse.WithLabelValues(string(pool)).Set(float64(n))
}

// SetSlotSizes records how large each pool is, so "in use" can be read as a
// fraction of it.
func (m *Metrics) SetSlotSizes(sizes map[Slot]int) {
	if m == nil {
		return
	}
	for pool, n := range sizes {
		m.slotSize.WithLabelValues(string(pool)).Set(float64(n))
	}
}

// RealTimeEvent is something the real-time rules did.
type RealTimeEvent string

// What the real-time rules can do.
const (
	RealTimeFirstWarning  RealTimeEvent = "first_warning"
	RealTimeSecondWarning RealTimeEvent = "second_warning"
	RealTimeOfferTaken    RealTimeEvent = "offer_taken"
	RealTimeAbsentMove    RealTimeEvent = "absent_move"
	RealTimeKickVote      RealTimeEvent = "kick_vote"
	RealTimeKick          RealTimeEvent = "kick"
	RealTimeTimeoutBot    RealTimeEvent = "timeout_bot"
)

// RealTime counts what the real-time rules did. It has no label for the room.
func (m *Metrics) RealTime(ev RealTimeEvent) {
	if m == nil {
		return
	}
	m.realTime.WithLabelValues(string(ev)).Inc()
}

// SetBatchWorkers records how many games a batch plays at once.
func (m *Metrics) SetBatchWorkers(n int) {
	if m == nil {
		return
	}
	m.batchWorkers.Set(float64(n))
}

// ClientError records one report from a browser, by the page it happened on.
// "refused" is a report the endpoint would not take — too many from one
// address, or nothing usable in it — which is worth seeing on its own: it says
// whether the endpoint is being abused rather than used.
func (m *Metrics) ClientError(page string) {
	if m == nil {
		return
	}
	m.clientErrors.WithLabelValues(page).Inc()
}

// botNodes is a Collector over however many positions each bot has looked at,
// read from internal/bots at scrape time: the bots count their own nodes and
// nothing has to be threaded through the search.
type botNodes struct {
	source func() map[string]int64
	desc   *prometheus.Desc
}

// Describe implements prometheus.Collector.
func (c *botNodes) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

// Collect implements prometheus.Collector.
func (c *botNodes) Collect(ch chan<- prometheus.Metric) {
	if c.source == nil {
		return
	}
	for bot, n := range c.source() {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.CounterValue, float64(n), bot)
	}
}

// SetBotNodeSource gives the registry something to ask about how hard the bots
// have been thinking.
func (m *Metrics) SetBotNodeSource(f func() map[string]int64) {
	if m == nil {
		return
	}
	m.botNodes.source = f
}
