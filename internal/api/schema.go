package api

import (
	"encoding/json"
	"reflect"
	"time"

	"github.com/noderunner/bingle/internal/auth"
	"github.com/noderunner/bingle/internal/batch"
	"github.com/noderunner/bingle/internal/botreport"
	"github.com/noderunner/bingle/internal/botreport/runner"
	"github.com/noderunner/bingle/internal/bots"
	"github.com/noderunner/bingle/internal/clientbuilds"
	"github.com/noderunner/bingle/internal/engine/cards"
	"github.com/noderunner/bingle/internal/engine/dsl/schemagen"
	"github.com/noderunner/bingle/internal/engine/state"
	"github.com/noderunner/bingle/internal/session"
	"github.com/noderunner/bingle/internal/session/presence"
	"github.com/noderunner/bingle/internal/store"
	"github.com/noderunner/bingle/internal/tutorial"
	"github.com/noderunner/bingle/internal/version"
	"github.com/noderunner/bingle/internal/wire"
)

// SchemaID is the $id of docs/api.schema.json.
const SchemaID = "https://github.com/noderunner/bingle/docs/api.schema.json"

type schemaEndpoint struct {
	route    string
	request  reflect.Type // nil: no body
	response reflect.Type // nil: not JSON
	media    string       // the response's media type, when it is not JSON
}

// schemaEndpoints cover all of indexEndpoints and more (tests/app holds the
// schema to the index).
var schemaEndpoints = []schemaEndpoint{
	{route: "GET /api", response: reflect.TypeFor[apiIndex]()},
	{route: "POST /api/guest", response: reflect.TypeFor[auth.GuestKey]()},
	{route: "GET /api/game-defs", response: reflect.TypeFor[[]wire.GameDef]()},
	{route: "GET /api/game-defs/{id}", response: reflect.TypeFor[session.GameInfo]()},
	{route: "GET /api/game-defs/{id}/guide", media: "text/markdown"},
	{route: "POST /api/game-defs/{id}/arrange", request: reflect.TypeFor[arrangeRequest](), response: reflect.TypeFor[session.Arranged]()},
	{route: "GET /api/game-defs/{id}/clients/{client}", response: reflect.TypeFor[session.ClientIndex]()},
	{route: "GET /api/game-defs/{id}/clients/{client}/files/{path}", media: "application/octet-stream"},
	// The bingle-3d client itself (ADR 0151), on a server that offers it.
	{route: "GET /api/client", response: reflect.TypeFor[clientBuildsResponse]()},
	{route: "GET /api/client/files/{file}", media: "application/octet-stream"},
	{route: "POST /api/client/setup", media: "application/toml"},
	// A build with the asker's setup file beside the program (ADR 0174).
	{route: "POST /api/client/download", request: reflect.TypeFor[clientDownloadRequest](), response: reflect.TypeFor[clientDownloadResponse]()},
	{route: "GET /api/client/download/{ticket}", media: "application/octet-stream"},
	// A link that opens the client at a game (ADR 0163): its one-time code.
	{route: "POST /api/client/code", response: reflect.TypeFor[auth.ClientCode]()},
	// Tutorials (docs/tutorials.md): a game's, one with its steps, a room to play
	// one in, and that it was finished.
	{route: "GET /api/game-defs/{id}/tutorials", response: reflect.TypeFor[tutorialsResponse]()},
	{route: "GET /api/game-defs/{id}/tutorials/{tutorial}", response: reflect.TypeFor[tutorialResponse]()},
	{route: "POST /api/tutorials", request: reflect.TypeFor[startTutorialRequest](), response: reflect.TypeFor[createGameResponse]()},
	{route: "POST /api/tutorials/done", request: reflect.TypeFor[tutorialDoneRequest](), response: reflect.TypeFor[tutorialDoneResponse]()},
	{route: "GET /api/bots", response: reflect.TypeFor[[]bots.Info]()},
	{route: "GET /api/games", response: reflect.TypeFor[openGamesResponse]()},
	{route: "POST /api/games", request: reflect.TypeFor[createGameRequest](), response: reflect.TypeFor[createGameResponse]()},
	{route: "POST /api/games/{code}/join", request: reflect.TypeFor[joinGameRequest](), response: reflect.TypeFor[joinGameResponse]()},
	{route: "GET /api/games/{code}", response: reflect.TypeFor[getGameResponse]()},
	{route: "GET /api/games/{code}/state", response: reflect.TypeFor[getGameStateResponse]()},
	{route: "GET /api/games/{code}/observe", response: reflect.TypeFor[wire.ObservationResponse]()},
	{route: "GET /api/games/{code}/selections", response: reflect.TypeFor[selectionsResponse]()},
	{route: "POST /api/games/{code}/moves", request: reflect.TypeFor[makeMoveRequest](), response: reflect.TypeFor[makeMoveResponse]()},
	{route: "GET /api/games/{code}/moves", response: reflect.TypeFor[[]wire.Move]()},
	{route: "POST /api/games/{code}/resign", request: reflect.TypeFor[playerRequest](), response: reflect.TypeFor[getGameStateResponse]()},
	{route: "POST /api/games/{code}/bots", request: reflect.TypeFor[addBotRequest](), response: reflect.TypeFor[session.AddBotResult]()},
	{route: "POST /api/games/{code}/start", request: reflect.TypeFor[playerRequest](), response: reflect.TypeFor[gameStatusResponse]()},
	{route: "POST /api/games/{code}/seat", request: reflect.TypeFor[seatRequest](), response: reflect.TypeFor[gameStatusResponse]()},
	{route: "POST /api/games/{code}/leave", request: reflect.TypeFor[playerRequest](), response: reflect.TypeFor[gameStatusResponse]()},
	{route: "POST /api/games/{code}/remove", request: reflect.TypeFor[seatRequest](), response: reflect.TypeFor[gameStatusResponse]()},
	{route: "GET /api/me/games", response: reflect.TypeFor[ownGamesResponse]()},
	{route: "GET /api/me/deals", response: reflect.TypeFor[ownDealsResponse]()},
	// A player's statistics (ADR 0188); its query is in docs/api.md.
	{route: "GET /api/players/{handle}/stats", response: reflect.TypeFor[session.PlayerStats]()},
	{route: "POST /api/bot-matches", request: reflect.TypeFor[botMatchRequest](), response: reflect.TypeFor[botMatchResponse]()},

	// Practice batches (ADR 0034, ADR 0161), on a server that runs them. Deleting
	// one answers 204 with no body.
	{route: "GET /api/batches", response: reflect.TypeFor[batchListResponse]()},
	{route: "POST /api/batches", request: reflect.TypeFor[batchRequest](), response: reflect.TypeFor[batch.Info]()},
	{route: "GET /api/batches/{id}", response: reflect.TypeFor[batch.Info]()},
	{route: "GET /api/batches/{id}/report", response: reflect.TypeFor[batchReportResponse]()},
	{route: "GET /api/batches/{id}/games", response: reflect.TypeFor[batchGamesResponse]()},
	{route: "GET /api/batches/{id}/games/{n}/events", response: reflect.TypeFor[batchEventsResponse]()},
	{route: "POST /api/batches/{id}/cancel", response: reflect.TypeFor[batch.Info]()},
	{route: "DELETE /api/batches/{id}"},

	// Bot reports (ADR 0184). Stopping one answers 204 with no body.
	{route: "GET /api/bot-reports", response: reflect.TypeFor[botReportListResponse]()},
	{route: "GET /api/bot-reports/{game}", response: reflect.TypeFor[botReportResponse]()},
	{route: "POST /api/bot-reports/{game}", response: reflect.TypeFor[runner.Info]()},
	{route: "DELETE /api/bot-reports/{game}"},

	// Voice chat (docs/voice.md): the network helpers of every call, and a
	// game's call. Its messages arrive on /ws/{code}?only=voice.
	{route: "GET /api/rtc/config", response: reflect.TypeFor[rtcConfigResponse]()},
	{route: "GET /api/games/{code}/voice", response: reflect.TypeFor[voicePeersResponse]()},
	{route: "POST /api/games/{code}/voice", request: reflect.TypeFor[voiceRequest](), response: reflect.TypeFor[voicePeersResponse]()},
	{route: "POST /api/games/{code}/voice/signal", request: reflect.TypeFor[signalRequest](), response: reflect.TypeFor[okResponse]()},

	// Signing in, for a client that is not a browser (ADR 0138): the answers
	// are those of a sign-in that asks for a token.
	{route: "POST /auth/login", request: reflect.TypeFor[auth.LoginRequest](), response: reflect.TypeFor[auth.SessionTokenResponse]()},
	{route: "POST /auth/second", request: reflect.TypeFor[auth.SecondRequest](), response: reflect.TypeFor[auth.SessionTokenResponse]()},
	{route: "POST /auth/client", request: reflect.TypeFor[auth.ClientSignInRequest](), response: reflect.TypeFor[auth.ClientSignIn]()},
	{route: "GET /auth/me", response: reflect.TypeFor[auth.Me]()},
	{route: "POST /auth/tour-seen", response: reflect.TypeFor[auth.TourSeenResponse]()},
	{route: "POST /auth/announcements-seen", request: reflect.TypeFor[auth.AnnouncementsSeenRequest](), response: reflect.TypeFor[auth.AnnouncementsSeenResponse]()},
	{route: "GET /api/announcements", response: reflect.TypeFor[auth.AnnouncementsResponse]()},
	{route: "POST /auth/language", request: reflect.TypeFor[auth.LanguageRequest](), response: reflect.TypeFor[auth.LanguageResponse]()},
	{route: "POST /auth/translate", request: reflect.TypeFor[auth.TranslateRequest](), response: reflect.TypeFor[auth.TranslateResponse]()},
	{route: "POST /auth/time-zone", request: reflect.TypeFor[auth.TimeZoneRequest](), response: reflect.TypeFor[auth.TimeZoneResponse]()},
	{route: "POST /auth/browser-time-zone", request: reflect.TypeFor[auth.TimeZoneRequest](), response: reflect.TypeFor[auth.TimeZoneResponse]()},
	{route: "POST /auth/logout", response: reflect.TypeFor[auth.LogoutResponse]()},

	// Friends (ADR 0105), who is here and direct messages, for a signed-in
	// account. Writing and calling need the account to be here.
	{route: "POST /api/here", request: reflect.TypeFor[hereRequest](), response: reflect.TypeFor[hereResponse]()},
	{route: "GET /api/here", response: reflect.TypeFor[hereResponse]()},
	{route: "GET /api/friends", response: reflect.TypeFor[session.FriendsList]()},
	{route: "POST /api/friends/request", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/answer", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/remove", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/invite", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/invite-answer", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/dismiss", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/block", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/friends/unblock", request: reflect.TypeFor[friendRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "GET /api/friends/blocks", response: reflect.TypeFor[blocksResponse]()},
	{route: "GET /api/friends/settings", response: reflect.TypeFor[store.FriendSettings]()},
	{route: "PUT /api/friends/settings", request: reflect.TypeFor[friendSettingsRequest](), response: reflect.TypeFor[store.FriendSettings]()},
	{route: "POST /api/dm", request: reflect.TypeFor[dmRequest](), response: reflect.TypeFor[session.DirectMessage]()},
	{route: "POST /api/dm/history", request: reflect.TypeFor[dmReadRequest](), response: reflect.TypeFor[dmHistoryResponse]()},
	{route: "POST /api/dm/threads", response: reflect.TypeFor[dmThreadsResponse]()},
	{route: "POST /api/dm/read", request: reflect.TypeFor[dmMarkReadRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/dm/call", request: reflect.TypeFor[dmCallRequest](), response: reflect.TypeFor[okResponse]()},
	{route: "POST /api/dm/signal", request: reflect.TypeFor[dmSignalRequest](), response: reflect.TypeFor[okResponse]()},
}

// schemaEvents are the WebSocket events of /ws/{code} the schema describes,
// by type. A socket opened with only=voice is a voice call's: it sends
// "joined", "voice" and "rtc" and nothing else, and only it sends "rtc".
var schemaEvents = []struct {
	typ  string
	data reflect.Type
}{
	{"joined", reflect.TypeFor[wsJoined]()},
	{"move", reflect.TypeFor[session.MoveEventData]()},
	{"state", reflect.TypeFor[session.StateEventData]()},
	{"chat", reflect.TypeFor[session.ChatLine]()},
	{"chat_translation", reflect.TypeFor[session.ChatTranslationEventData]()},
	{"connection", reflect.TypeFor[session.ConnectionEventData]()},
	{"kick_vote", reflect.TypeFor[session.KickVoteEventData]()},
	{"seat_replaced", reflect.TypeFor[session.SeatReplacedEventData]()},
	{"slow_turn", reflect.TypeFor[session.SlowTurnEventData]()},
	{"voice", reflect.TypeFor[presence.VoiceEventData]()},
	{"rtc", reflect.TypeFor[presence.RTCSignal]()},
}

// signalMessages are the definitions whose data is a WebRTC message, which
// the server passes on unread: the schema says what a browser puts there.
var signalMessages = []string{"VoiceSignalRequest", "RTCSignal", "DirectSignalRequest", "DirectSignal"}

var signalData = map[string]any{
	"description": "What a browser's RTCPeerConnection exchanges, by the message's kind. The server does not read it: it checks only that it is JSON, not null and at most 16 KB. A client that is not a browser sends and expects what a browser does (docs/voice.md).",
	"oneOf": []any{
		map[string]any{
			"title":       "SessionDescription",
			"description": "kind offer or answer: RTCSessionDescription's type and sdp.",
			"type":        "object",
			"properties": map[string]any{
				"type": map[string]any{"type": "string", "enum": []any{"offer", "answer"}},
				"sdp":  map[string]any{"type": "string"},
			},
			"required": []any{"type", "sdp"},
		},
		map[string]any{
			"title":       "IceCandidate",
			"description": "kind ice: RTCIceCandidate.toJSON(), one candidate per message, with no message for the end of the candidates.",
			"type":        "object",
			"properties": map[string]any{
				"candidate":        map[string]any{"type": "string"},
				"sdpMid":           map[string]any{"type": []any{"string", "null"}},
				"sdpMLineIndex":    map[string]any{"type": []any{"integer", "null"}},
				"usernameFragment": map[string]any{"type": []any{"string", "null"}},
			},
			"required": []any{"candidate"},
		},
		map[string]any{
			"title":                "Retry",
			"description":          "kind retry: {}, the side that does not offer asking the other to offer again.",
			"type":                 "object",
			"properties":           map[string]any{},
			"additionalProperties": false,
		},
	},
}

// schemaDirectEvents are the WebSocket events of /ws-dm, a signed-in
// account's own socket: its messages, its calls, its badges and its friends.
var schemaDirectEvents = []struct {
	typ  string
	data reflect.Type
}{
	{"ready", reflect.TypeFor[dmReady]()},
	{"dm", reflect.TypeFor[session.DirectMessage]()},
	{"dm-translation", reflect.TypeFor[session.ChatTranslationEventData]()},
	{"dm-read", reflect.TypeFor[session.DirectRead]()},
	{"dm-call", reflect.TypeFor[presence.DirectCall]()},
	{"dm-rtc", reflect.TypeFor[presence.DirectSignal]()},
	{"badge", reflect.TypeFor[session.BadgeEventData]()},
	{"friends", reflect.TypeFor[session.FriendsEventData]()},
}

// eventSchemas also lists each event whole, for a WebSocketEvent's oneOf.
func eventSchemas(m *schemagen.Messages, list []struct {
	typ  string
	data reflect.Type
}) (map[string]any, []any) {
	byType := map[string]any{}
	var events []any
	for _, e := range list {
		data := m.Response(e.data)
		byType[e.typ] = data
		events = append(events, map[string]any{
			"type":       "object",
			"properties": map[string]any{"type": map[string]any{"const": e.typ}, "data": data},
			"required":   []string{"type", "data"},
		})
	}
	return byType, events
}

// Schema returns docs/api.schema.json: the JSON Schema of the messages of
// version.API, generated from the Go types the handlers send and read, with
// their doc comments read from the repository at root (ADR 0134). Routes are
// not its business: they are in GET /api and docs/api.md. The schema names
// the endpoints and events it covers under "x-endpoints" and "x-events".
func Schema(root string) ([]byte, error) {
	m := schemagen.NewMessages(root, schemagen.MessageOptions{
		Special: map[reflect.Type]map[string]any{
			reflect.TypeFor[time.Time](): {"type": "string", "format": "date-time"},
			// A game's state is its own, and left open wherever one is sent.
			reflect.TypeFor[state.BoardState](): {},
			// Types with a JSON form of their own: their schemas are written beside
			// them (batch.SpecSchema, batch.ReportSchema) and added to the definitions below.
			reflect.TypeFor[batch.Spec]():   {"$ref": "#/$defs/BatchSpec"},
			reflect.TypeFor[batchRequest](): {"$ref": "#/$defs/StartBatchRequest"},
			reflect.TypeFor[batch.Report](): {"$ref": "#/$defs/BatchReport"},
			reflect.TypeFor[clockSeconds](): {"oneOf": []any{
				map[string]any{"type": "integer"},
				map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
			}},
		},
		Required: map[reflect.Type][]string{
			reflect.TypeFor[createGameRequest](): {"game_def_id", "player_name"},
			reflect.TypeFor[joinGameRequest]():   {"player_name"},
			reflect.TypeFor[makeMoveRequest]():   {"player_name"},
			reflect.TypeFor[playerRequest]():     {"player_name"},
			reflect.TypeFor[seatRequest]():       {"player_name", "seat"},
			reflect.TypeFor[addBotRequest]():     {"player_name", "bot"},
			reflect.TypeFor[botMatchRequest]():   {"game_def_id", "bot_a", "bot_b"},
			reflect.TypeFor[dmRequest]():         {"to", "text"},
			reflect.TypeFor[dmReadRequest]():     {"with"},
			reflect.TypeFor[dmMarkReadRequest](): {"with", "id"},
			reflect.TypeFor[dmSignalRequest]():   {"to", "kind", "data"},
			reflect.TypeFor[voiceRequest]():      {"player_name"},
			reflect.TypeFor[signalRequest]():     {"player_name", "to", "kind", "data"},

			reflect.TypeFor[startTutorialRequest](): {"game_def_id", "tutorial", "player_name"},
			reflect.TypeFor[tutorialDoneRequest]():  {"room_code"},
		},
		Names: map[reflect.Type]string{
			reflect.TypeFor[apiIndex]():           "IndexResponse",
			reflect.TypeFor[wsJoined]():           "JoinedEventData",
			reflect.TypeFor[bots.Info]():          "BotInfo",
			reflect.TypeFor[dmReady]():            "DirectReadyEventData",
			reflect.TypeFor[okResponse]():         "OKResponse",
			reflect.TypeFor[friendRequest]():      "FriendRequest",
			reflect.TypeFor[blocksResponse]():     "BlocksResponse",
			reflect.TypeFor[dmRequest]():          "DirectMessageRequest",
			reflect.TypeFor[dmReadRequest]():      "DirectHistoryRequest",
			reflect.TypeFor[dmMarkReadRequest]():  "DirectReadRequest",
			reflect.TypeFor[dmCallRequest]():      "DirectCallRequest",
			reflect.TypeFor[dmSignalRequest]():    "DirectSignalRequest",
			reflect.TypeFor[dmHistoryResponse]():  "DirectHistoryResponse",
			reflect.TypeFor[dmThreadsResponse]():  "DirectThreadsResponse",
			reflect.TypeFor[auth.Me]():            "MeResponse",
			reflect.TypeFor[signalRequest]():      "VoiceSignalRequest",
			reflect.TypeFor[rtcConfigResponse]():  "RTCConfigResponse",
			reflect.TypeFor[iceServer]():          "ICEServer",
			reflect.TypeFor[clientbuilds.Build](): "ClientBuild",
			reflect.TypeFor[batch.Info]():         "BatchInfo",
			reflect.TypeFor[batch.GameInfo]():     "BatchGameInfo",
			reflect.TypeFor[batch.Event]():        "BatchEvent",
			reflect.TypeFor[batch.Player]():       "BatchPlayer",
			reflect.TypeFor[batch.Limits]():       "BatchLimits",
			reflect.TypeFor[batch.Ceilings]():     "BatchCeilings",
			reflect.TypeFor[batch.Dist]():         "BatchDist",
			reflect.TypeFor[batch.Histogram]():    "BatchHistogram",
			reflect.TypeFor[batch.SeatReport]():   "BatchSeatReport",
			reflect.TypeFor[batch.BotReport]():    "BatchBotReport",

			reflect.TypeFor[tutorial.Step]():      "TutorialStep",
			reflect.TypeFor[tutorial.StepGuide](): "TutorialStepGuide",

			reflect.TypeFor[runner.Info]():                 "BotReportInfo",
			reflect.TypeFor[runner.Kept]():                 "BotReportKept",
			reflect.TypeFor[botreport.Report]():            "BotReport",
			reflect.TypeFor[botreport.Host]():              "BotReportHost",
			reflect.TypeFor[botreport.RandomGames]():       "BotReportRandomGames",
			reflect.TypeFor[botreport.Range]():             "BotReportRange",
			reflect.TypeFor[botreport.Phase]():             "BotReportPhase",
			reflect.TypeFor[botreport.Call]():              "BotReportCall",
			reflect.TypeFor[botreport.Position]():          "BotReportPosition",
			reflect.TypeFor[botreport.TacticalDecision]():  "BotReportTactical",
			reflect.TypeFor[bots.FilterStats]():            "BotReportFilter",
			reflect.TypeFor[botreport.MCTSDecision]():      "BotReportMCTS",
			reflect.TypeFor[botreport.MinimaxDecision]():   "BotReportMinimax",
			reflect.TypeFor[botreport.Steadiness]():        "BotReportSteadiness",
			reflect.TypeFor[botreport.SteadyRun]():         "BotReportSteadyRun",
			reflect.TypeFor[botreport.Heuristic]():         "BotReportHeuristic",
			reflect.TypeFor[botreport.Hidden]():            "BotReportHidden",
			reflect.TypeFor[botreport.Repetition]():        "BotReportRepetition",
			reflect.TypeFor[botreport.ReproducibleCheck](): "BotReportReproducible",
			reflect.TypeFor[botreport.Finding]():           "BotReportFinding",
		},
	})

	endpoints := map[string]any{}
	for _, e := range schemaEndpoints {
		out := map[string]any{}
		if e.request != nil {
			out["request"] = m.Request(e.request)
		}
		switch {
		case e.response != nil:
			out["response"] = m.Response(e.response)
		case e.media != "":
			out["media_type"] = e.media
		}
		endpoints[e.route] = out
	}
	errRef := m.Response(reflect.TypeFor[errorResponse]())

	eventTypes, events := eventSchemas(m, schemaEvents)
	directTypes, directEvents := eventSchemas(m, schemaDirectEvents)
	// The batch's spec and report have JSON forms of their own, written beside
	// them; the types they name are reflected first, so that they are defined.
	ref := m.Response
	batchSpec := batch.SpecSchema(ref, false)
	startBatch := batch.SpecSchema(ref, true)
	startBatch["properties"].(map[string]any)["name"] = map[string]any{"type": "string", "description": "What the batch is called, at most 200 characters."}
	batchReport := batch.ReportSchema(ref)
	// A game's state is its own (the state is left open), but a seat's
	// details in its view are the platform's, which a client reads (ADR 0172).
	ref(reflect.TypeFor[state.SeatDetail]())
	// So are the zones of a card table (ADR 0182).
	ref(reflect.TypeFor[cards.ZoneView]())
	defs, err := m.Defs()
	if err != nil {
		return nil, err
	}
	defs["BatchSpec"] = batchSpec
	defs["StartBatchRequest"] = startBatch
	defs["BatchReport"] = batchReport
	defs["SignalData"] = signalData
	for _, name := range signalMessages {
		props := defs[name].(map[string]any)["properties"].(map[string]any)
		props["data"] = map[string]any{"$ref": "#/$defs/SignalData"}
	}
	defs["WebSocketEvent"] = map[string]any{
		"description": "A message the server sends on /ws/{code}. A client skips an event whose type it does not know. A voice call's socket, /ws/{code}?only=voice, sends joined, voice and rtc only, and is the only one to send rtc: a client opens it and waits for joined before it posts to /voice, so as to miss no offer.",
		"oneOf":       events,
	}
	defs["DirectWebSocketEvent"] = map[string]any{
		"description": "A message the server sends on /ws-dm, a signed-in account's own socket. A client skips an event whose type it does not know.",
		"oneOf":       directEvents,
	}

	out := map[string]any{
		"$schema":       "https://json-schema.org/draft/2020-12/schema",
		"$id":           SchemaID,
		"title":         "Bingle API messages",
		"description":   "The requests, responses and WebSocket events of bingle's API, version " + version.API + ". Generated from the Go types of the server: do not edit. Objects let unknown fields through: a client ignores those it does not know.",
		"x-api-version": version.API,
		"x-endpoints":   endpoints,
		"x-error":       errRef,
		"x-events":      eventTypes,
		"x-dm-events":   directTypes,
		"$defs":         defs,
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
