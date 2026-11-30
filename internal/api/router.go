// Package api implements bingle's REST API as a chi.Router mounted by
// internal/app at "/api", per docs/history/plan.md section 6.8. Every handler here
// is a thin HTTP adapter over internal/session.Manager: request decoding,
// input validation, and error→status mapping (see errors.go) live here;
// game-lifecycle logic stays in internal/session.
package api

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/clientbuilds"
	"github.com/noderunner/bingle/internal/envs"
	"github.com/noderunner/bingle/internal/journal"
	"github.com/noderunner/bingle/internal/metrics"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/transport"
	"github.com/noderunner/bingle/internal/version"
)

// NewRouter returns a chi.Router for bingle's REST API, with routes
// relative to its eventual mount point — it does not bake in an "/api"
// prefix itself; internal/app mounts it at "/api".
func NewRouter(mgr *session.Manager, opts ...Option) chi.Router {
	r := chi.NewRouter()

	h := &handlers{mgr: mgr}
	for _, opt := range opts {
		opt(h)
	}

	// Every answer says which version of the API's messages it speaks (ADR 0134).
	r.Use(apiVersionHeader)

	h.mountDiscovery(r)
	h.mountClientError(r)
	h.mountGuests(r)
	h.mountNewGames(r)
	h.mountTournaments(r)
	h.mountGameDefs(r)
	h.mountClientBuilds(r)
	h.mountGameTutorials(r)
	h.mountReference(r)
	h.mountOpenGamesAndRatings(r)
	h.mountPresenceAndDirect(r)
	h.mountFriends(r)
	h.mountGameLobby(r)
	h.mountChatAndVoice(r)
	h.mountNotify(r)
	h.mountPlay(r)
	h.mountEnvs(r)
	h.mountBatches(r)

	return r
}

// mountDiscovery: What a client finds without reading the source: an index, the docs, the
// schema of the messages, and JSON for a wrong turn.
func (h *handlers) mountDiscovery(r chi.Router) {
	r.Get("/", h.handleIndex)
	r.Get("/docs", h.handleDocs)
	r.Get("/schema", h.handleSchema)
	r.NotFound(handleNoSuchEndpoint)
	r.MethodNotAllowed(handleWrongMethod)
}

// mountClientError: POST /client-error, when it is asked for.
func (h *handlers) mountClientError(r chi.Router) {
	if h.clientErrorsOn {
		r.Post("/client-error", h.handlePostClientError)
	}
}

// mountGuests: The guest routes, when a resolver is supplied.
func (h *handlers) mountGuests(r chi.Router) {
	if h.guests != nil {
		r.Post("/guest", h.guests.HandleNewGuest)
		r.Get("/guest/key", h.guests.HandleGuestKey)
		r.Post("/guest/adopt", h.guests.HandleAdopt)
		r.Post("/guest/rotate", h.guests.HandleRotate)
		r.Post("/guest/discard", h.guests.HandleDiscard)
	}
}

// mountNewGames: The caller's own games and deals, and the ways to start a game.
func (h *handlers) mountNewGames(r chi.Router) {
	r.Get("/me/games", h.handleOwnGames)
	r.Get("/me/deals", h.handleOwnDeals)
	r.Post("/games", h.handleCreateGame)
	r.Post("/games/import", h.handleImportGame)
	r.Post("/tutorials", h.handleStartTutorial)
	r.Post("/tutorials/done", h.handleTutorialDone)
	r.Post("/bot-matches", h.handleBotMatch)
}

// mountTournaments: The tournaments.
func (h *handlers) mountTournaments(r chi.Router) {
	r.Get("/tournaments", h.handleTournaments)
	r.Post("/tournaments", h.handleCreateTournament)
	r.Get("/tournaments/{id}", h.handleTournament)
	r.Put("/tournaments/{id}", h.handleUpdateTournament)
	r.Post("/tournaments/{id}/open", h.tournamentAction(h.mgr.OpenTournament))
	r.Post("/tournaments/{id}/start", h.tournamentAction(h.mgr.StartTournament))
	r.Post("/tournaments/{id}/abandon", h.tournamentAction(h.mgr.AbandonTournament))
	r.Post("/tournaments/{id}/enter", h.tournamentAction(h.mgr.EnterTournament))
	r.Post("/tournaments/{id}/check-in", h.tournamentAction(h.mgr.CheckInTournament))
	r.Post("/tournaments/{id}/leave", h.handleLeaveTournament)
}

// mountGameDefs: The game definitions and what they carry, and setup profiles.
func (h *handlers) mountGameDefs(r chi.Router) {
	r.Get("/game-defs", h.handleListGameDefs)
	r.Get("/game-defs/{id}", h.handleGameDef)
	r.Get("/game-defs/{id}/setup-catalog", h.handleSetupCatalog)
	r.Get("/setup-profiles", h.handleSetupProfiles)
	r.Post("/setup-profiles", h.handleSaveSetupProfile)
	r.Delete("/setup-profiles/{id}", h.handleDeleteSetupProfile)
	r.Get("/game-defs/{id}/guide", h.handleGameGuide)
	r.Get("/game-defs/{id}/assets/*", h.handleGameAsset)
	r.Get("/game-defs/{id}/web", h.handleGameWeb)
	r.Get("/game-defs/{id}/clients/{client}", h.handleClientIndex)
	r.Get("/game-defs/{id}/clients/{client}/files/*", h.handleClientFile)
}

// mountClientBuilds: The builds of the bingle-3d client on offer, when there are any.
func (h *handlers) mountClientBuilds(r chi.Router) {
	if h.clientBuilds != nil {
		r.Get("/client", h.handleClientBuilds)
		r.Get("/client/files/{file}", h.handleClientBuildFile)
		if h.guests != nil {
			r.Post("/client/setup", h.guests.HandleClientSetup)
			r.Post("/client/code", h.guests.HandleClientCode)
			r.Post("/client/download", h.handleClientDownload)
			r.Get("/client/download/{ticket}", h.handleClientDownloadTicket)
		}
	}
}

// mountGameTutorials: A game definition's tutorials.
func (h *handlers) mountGameTutorials(r chi.Router) {
	r.Get("/game-defs/{id}/tutorials", h.handleListTutorials)
	r.Get("/game-defs/{id}/tutorials/{tutorial}", h.handleGetTutorial)
}

// mountReference: Bots, configuration, changelog, announcements, the bot guide and puzzles.
func (h *handlers) mountReference(r chi.Router) {
	r.Get("/bots", h.handleListBots)
	r.Get("/config", h.handleConfig)
	r.Get("/changelog", h.handleChangelog)
	r.Get("/changelog/entries", h.handleChangelogEntries)
	if h.guests != nil {
		r.Get("/announcements", h.guests.HandleAnnouncements)
		r.Get("/announcements/{id}/pictures/{name}", h.guests.HandleAnnouncementPicture)
	}
	r.Get("/bot-guide", h.handleBotGuide)
	r.Get("/bot-guide/assets/*", h.handleBotGuideAsset)
	r.Get("/puzzles", h.handleListPuzzles)
	r.Get("/puzzles/{id}", h.handleGetPuzzle)
}

// mountOpenGamesAndRatings: The open games, ratings, rated games and badges.
func (h *handlers) mountOpenGamesAndRatings(r chi.Router) {
	r.Get("/games", h.handleListOpenGames)
	r.Get("/ratings", h.handleRatedFamilies)
	r.Get("/ratings/{family}", h.handleLeaderboard)
	r.Get("/bot-ratings", h.handleBotLadder)
	r.Get("/players/{handle}/ratings", h.handlePlayerRatings)
	r.Get("/rated-games", h.handleRatedGames)
	r.Post("/rated-games/{code}/remove", h.handleRemoveRatedGame)
	r.Get("/players/{handle}/badges", h.handlePlayerBadges)
	r.Get("/badges", h.handleBadges)
}

// mountPresenceAndDirect: Who is here, and direct messages and calls.
func (h *handlers) mountPresenceAndDirect(r chi.Router) {
	r.Get("/here", h.handleGetHere)
	r.Post("/here", h.handlePostHere)
	r.Post("/dm", h.handlePostDirect)
	r.Post("/dm/history", h.handleDirectHistory)
	r.Post("/dm/threads", h.handleDirectThreads)
	r.Post("/dm/read", h.handleDirectRead)
	r.Post("/dm/call", h.handleDirectCall)
	r.Post("/dm/signal", h.handleDirectSignal)
}

// mountFriends: Friends, invitations and blocks.
func (h *handlers) mountFriends(r chi.Router) {
	r.Get("/friends", h.handleGetFriends)
	r.Post("/friends/request", h.handleFriendRequest)
	r.Post("/friends/answer", h.handleFriendAnswer)
	r.Post("/friends/remove", h.handleFriendRemove)
	r.Post("/friends/invite", h.handleFriendInvite)
	r.Post("/friends/invite-answer", h.handleInviteAnswer)
	r.Post("/friends/dismiss", h.handleFriendDismiss)
	r.Post("/friends/block", h.handleFriendBlock)
	r.Post("/friends/unblock", h.handleFriendUnblock)
	r.Get("/friends/blocks", h.handleGetBlocks)
	r.Get("/friends/settings", h.handleGetFriendSettings)
	r.Put("/friends/settings", h.handlePutFriendSettings)
}

// mountGameLobby: A game's lobby: seats, schedule, reactions, auto-play and kick votes.
func (h *handlers) mountGameLobby(r chi.Router) {
	r.Get("/games/{code}", h.handleGetGame)
	r.Post("/games/{code}/join", h.handleJoinGame)
	r.Post("/games/{code}/bots", h.handleAddBot)
	r.Post("/games/{code}/start", h.handleStartGame)
	r.Post("/games/{code}/seat", h.handleChooseSeat)
	r.Post("/games/{code}/seat-faction", h.handleSetSeatFaction)
	r.Post("/games/{code}/leave", h.handleLeave)
	r.Post("/games/{code}/remove", h.handleRemoveSeat)
	r.Post("/games/{code}/release", h.handleReleaseSeat)
	r.Post("/games/{code}/schedule/vote", h.handleScheduleVote)
	r.Post("/games/{code}/schedule/decide", h.handleScheduleDecide)
	r.Post("/games/{code}/schedule/slots", h.handleScheduleSlots)
	r.Post("/games/{code}/schedule/cancel", h.handleScheduleCancel)
	r.Get("/games/{code}/schedule.ics", h.handleScheduleICS)
	r.Get("/games/{code}/reactions", h.handleGetReactions)
	r.Put("/games/{code}/reactions", h.handleSetReactions)
	r.Get("/games/{code}/autoplay", h.handleGetAutoPlay)
	r.Put("/games/{code}/autoplay", h.handleSetAutoPlay)
	r.Post("/games/{code}/auto-play-impulse", h.handleAutoPlayImpulse)
	r.Post("/games/{code}/kick-vote", h.handleKickVote)
}

// mountChatAndVoice: Chat, connections, voice and the RTC configuration.
func (h *handlers) mountChatAndVoice(r chi.Router) {
	r.Get("/chat", h.handleGetGlobalChat)
	r.Post("/chat", h.handlePostGlobalChat)
	r.Get("/games/{code}/chat", h.handleGetChat)
	r.Post("/games/{code}/chat", h.handlePostChat)
	r.Get("/games/{code}/connections", h.handleGetConnections)
	r.Get("/games/{code}/voice", h.handleGetVoice)
	r.Post("/games/{code}/voice", h.handlePostVoice)
	r.Post("/games/{code}/voice/signal", h.handlePostVoiceSignal)
	r.Get("/rtc/config", h.handleRTCConfig)
}

// mountNotify: Notification settings.
func (h *handlers) mountNotify(r chi.Router) {
	r.Get("/notify/config", h.handleNotifyConfig)
	r.Post("/notify/contact", h.handleSaveContact)
	r.Post("/notify/contact/status", h.handleContactStatus)
	r.Post("/notify/contact/resend", h.handleContactResend)
	r.Post("/notify/contact/forget", h.handleContactForget)
	r.Get("/games/{code}/notify", h.handleGetGameNotify)
	r.Put("/games/{code}/notify", h.handleSetGameNotify)
}

// mountPlay: Playing a game: state, moves, history and the rest.
func (h *handlers) mountPlay(r chi.Router) {
	r.Get("/games/{code}/state", h.handleGetGameState)
	r.Post("/games/{code}/moves", h.handleMakeMove)
	r.Get("/games/{code}/moves", h.handleListMoves)
	r.Get("/games/{code}/history", h.handleHistory)
	r.Get("/games/{code}/selections", h.handleSelections)
	r.Post("/games/{code}/undo", h.handleUndo)
	r.Post("/games/{code}/resign", h.handleResign)
	r.Post("/games/{code}/draw", h.handleDraw)
	r.Post("/games/{code}/simulate", h.handleSimulate)
	r.Post("/games/{code}/hint", h.handleHint)
	r.Get("/games/{code}/export", h.handleExport)
	r.Get("/games/{code}/observe", h.handleObserve)
}

// mountEnvs: In-memory training environments (when an envs manager is supplied).
func (h *handlers) mountEnvs(r chi.Router) {
	if h.envs != nil {
		r.Post("/envs", h.handleEnvReset)
		r.Get("/envs", h.handleEnvList)
		r.Post("/envs/batch-step", h.handleEnvBatchStep)
		r.Get("/envs/{id}", h.handleEnvObserve)
		r.Post("/envs/{id}/step", h.handleEnvStep)
		r.Post("/envs/{id}/fork", h.handleEnvFork)
		r.Delete("/envs/{id}", h.handleEnvClose)
		r.Get("/env-specs/{game}", h.handleEnvSpec)
		r.Post("/matches", h.handleMatch)
	}
}

// mountBatches: Bot practice batches (when a batch manager is supplied).
func (h *handlers) mountBatches(r chi.Router) {
	if h.batches != nil {
		r.Post("/batches", h.handleBatchStart)
		r.Get("/batches", h.handleBatchList)
		r.Get("/batches/{id}", h.handleBatchGet)
		r.Get("/batches/{id}/report", h.handleBatchReport)
		r.Get("/batches/{id}/games", h.handleBatchGames)
		r.Get("/batches/{id}/games/{n}/events", h.handleBatchEvents)
		r.Post("/batches/{id}/cancel", h.handleBatchCancel)
		r.Delete("/batches/{id}", h.handleBatchDelete)
	}
}

// NewWSHandler returns the http.HandlerFunc for GET /ws/{code}, per
// docs/history/plan.md section 6.9. It is mounted directly by internal/app (a
// sibling of the "/api" mount, not nested under it), rather than via
// NewRouter, since "/ws/{code}" has no "/api" prefix.
func NewWSHandler(mgr *session.Manager) http.HandlerFunc {
	h := &handlers{mgr: mgr}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(APIVersionHeader, version.API)
		h.handleWS(w, r)
	}
}

// handlers holds the dependencies shared by every handler in this package.
type handlers struct {
	mgr *session.Manager
	// clientDownloads are the downloads of a client with a setup file in it,
	// waiting to be made (clientdownload.go).
	clientDownloads downloadTickets
	// schema is docs/api.schema.json, for GET /schema (nil: not served).
	schema []byte
	// guests makes guests for scripts (POST /guest); nil leaves it unmounted.
	guests *auth.Resolver
	// clientBuilds are the builds of the bingle-3d client on offer (ADR
	// 0151); nil leaves /client unmounted.
	clientBuilds *clientbuilds.Set
	envs         *envs.Manager
	// batches runs bot practice batches (nil when not mounted).
	batches *batch.Manager
	// publicURL is the base URL clients on other networks reach the server by
	// (invite links); empty when not configured.
	publicURL string
	// rtc is what voice chat clients are told about STUN and TURN servers.
	rtc RTCConfig
	// docs is docs/api.md, served at GET /docs (empty when the server has none).
	docs string
	// changelog is the releases of CHANGELOG.md, the newest first (none when
	// the server has no changelog).
	changelog []changelogEntry
	// changelogs are the releases in other languages: by the language's code,
	// each release's Markdown by its version.
	changelogs map[string]map[string]string
	// log is the server's logger; nil means slog's default.
	log *slog.Logger
	// metrics is the registry; nil records nothing.
	metrics *metrics.Metrics
	// journal is the metrics database, where a browser's faults are kept;
	// nil counts them and keeps none.
	journal *journal.DB
	// clientErrors counts reports per address (see clienterror.go).
	clientErrors clientErrorLimiter
	// transport says how to read a request's scheme and peer address: behind
	// a trusted proxy both come from headers, and otherwise neither does.
	transport transport.Policy
	// clientErrorsOn mounts POST /client-error. It is off unless asked for,
	// because it is the one observability route on the public listener.
	clientErrorsOn bool
}

// WithGuests mounts POST /guest, which makes a guest for a script.
func WithGuests(rs *auth.Resolver) Option { return func(h *handlers) { h.guests = rs } }

// WithTransport tells the API how to read a request's peer address. Without
// it the zero policy applies: no proxy trusted, no forwarded header believed.
func WithTransport(p transport.Policy) Option {
	return func(h *handlers) { h.transport = p }
}

// WithClientErrors turns POST /client-error on, recording into lg, mx and db
// (any of which may be nil).
func WithClientErrors(lg *slog.Logger, mx *metrics.Metrics, db *journal.DB) Option {
	return func(h *handlers) {
		h.clientErrorsOn = true
		h.log = lg
		h.metrics = mx
		h.journal = db
	}
}

// Option customises NewRouter.
type Option func(*handlers)

// WithPublicURL sets the base URL that invite links and /config report: how
// players on other networks reach this server.
func WithPublicURL(u string) Option {
	return func(h *handlers) { h.publicURL = strings.TrimRight(u, "/") }
}

// WithEnvs mounts the in-memory training-environment endpoints (/envs,
// /env-specs, /matches) backed by em.
func WithEnvs(em *envs.Manager) Option { return func(h *handlers) { h.envs = em } }

// NewGlobalChatWSHandler returns the http.HandlerFunc for GET /ws-chat, the
// live feed of the global chat room.
func NewGlobalChatWSHandler(mgr *session.Manager) http.HandlerFunc {
	h := &handlers{mgr: mgr}
	return h.handleGlobalChatWS
}
