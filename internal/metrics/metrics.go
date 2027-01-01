// Package metrics is what bingle says about itself in Prometheus' text format.
//
// Stage 2 of docs/history/observability-plan.md: the registry, the HTTP
// middleware and the exposition. The database, the games, the bots and the
// session gauges are later stages and are not here yet.
//
// Two rules shape the whole package, and ADR 0064 says why:
//
//   - **The registry is our own**, never prometheus' default one, so /metrics
//     carries exactly what bingle chose to register and nothing a dependency
//     registered behind our back.
//   - **Labels are a whitelist.** Call sites never name a label value
//     themselves: they call a method here, and the method decides. A room
//     code, a player's name, an address, a position or a move must never
//     become a label — a label is published, and a room code is the key to a
//     game (ADR 0063).
package metrics

import (
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Namespace prefixes every series bingle registers.
const Namespace = "bingle"

// durationBuckets are the buckets of every duration histogram here.
//
// They are chosen once, deliberately, and are not to be changed casually: a
// bucket change makes the quantiles of history recorded before it
// incomparable with those after (see ADR 0064). The range is a millisecond —
// a static file off the embedded filesystem — to thirty seconds, which is
// past the longest bot move, with +Inf above that.
var durationBuckets = []float64{
	0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30,
}

// Metrics owns bingle's registry and the series registered in it. A nil
// *Metrics is usable and records nothing, which is what the server does when
// BINGLE_METRICS_ADDR is empty and what most tests want.
type Metrics struct {
	reg *prometheus.Registry

	httpRequests  *prometheus.CounterVec
	httpDuration  *prometheus.HistogramVec
	httpInFlight  prometheus.Gauge
	httpBytes     *prometheus.CounterVec
	httpErrors    *prometheus.CounterVec
	wsConnections *prometheus.GaugeVec
	wsTotal       *prometheus.CounterVec

	dbQueries    *prometheus.CounterVec
	dbDuration   *prometheus.HistogramVec
	dbRows       *prometheus.CounterVec
	dbTxDuration prometheus.Histogram
	dbBusy       prometheus.Counter
	db           *dbCollector
	// dbHandles caches each statement name's metrics: see handles.
	dbHandles sync.Map

	gameMoves      *prometheus.CounterVec
	gameApply      *prometheus.HistogramVec
	gameLegal      *prometheus.HistogramVec
	gameLegalMoves *prometheus.HistogramVec
	gameFinished   *prometheus.CounterVec
	ratedResults   *prometheus.CounterVec
	factsDropped   *prometheus.CounterVec
	gameCounts     *prometheus.CounterVec
	badgeChecks    *prometheus.CounterVec
	gameSummaries  *prometheus.CounterVec
	gameIllegal    *prometheus.CounterVec
	botSearch      *prometheus.HistogramVec
	botNodes       *botNodes
	slotWait       *prometheus.HistogramVec
	slotInUse      *prometheus.GaugeVec
	slotSize       *prometheus.GaugeVec
	batchWorkers   prometheus.Gauge
	realTime       *prometheus.CounterVec
	clientErrors   *prometheus.CounterVec
	mail           *prometheus.CounterVec
	mailSend       prometheus.Histogram
	// translations and translateReq are registered only once a translation
	// service is set up (EnableTranslation), so a server without one exposes
	// nothing about it.
	translations  *prometheus.CounterVec
	translateReq  prometheus.Histogram
	translateOnce sync.Once
}

// New builds the registry, registers the Go runtime and process collectors
// explicitly, and records the build's version.
func New(version string) *Metrics {
	reg := prometheus.NewRegistry()
	m := &Metrics{
		reg: reg,

		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "http", Name: "requests_total",
			Help: "Requests answered, by route pattern, method and status.",
		}, []string{"route", "method", "status"}),

		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "http", Name: "request_duration_seconds",
			Help: "How long answering a request took, by route pattern and method.", Buckets: durationBuckets,
		}, []string{"route", "method"}),

		httpInFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: Namespace, Subsystem: "http", Name: "requests_in_flight",
			Help: "Requests being answered right now.",
		}),

		httpBytes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "http", Name: "response_bytes_total",
			Help: "Response bodies written, in bytes, by route pattern.",
		}, []string{"route"}),

		httpErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "http", Name: "errors_total",
			Help: "Requests refused or failed, by route pattern and the family of the refusal.",
		}, []string{"route", "kind"}),

		wsConnections: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: Namespace, Subsystem: "ws", Name: "connections",
			Help: "WebSocket connections open right now, by kind.",
		}, []string{"kind"}),

		wsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "ws", Name: "connections_total",
			Help: "WebSocket connections accepted, by kind.",
		}, []string{"kind"}),

		dbQueries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "db", Name: "queries_total",
			Help: "Statements run, by name and how they turned out.",
		}, []string{"stmt", "result"}),

		dbDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "db", Name: "query_duration_seconds",
			Help: "How long a statement took, by name.", Buckets: durationBuckets,
		}, []string{"stmt"}),

		dbRows: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "db", Name: "rows_total",
			Help: "Rows read or changed, by statement name.",
		}, []string{"stmt"}),

		dbTxDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "db", Name: "tx_duration_seconds",
			Help: "How long a transaction was open.", Buckets: durationBuckets,
		}),

		dbBusy: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "db", Name: "busy_total",
			Help: "Statements that waited out the busy timeout and still could not get the lock.",
		}),

		db: newDBCollector(),

		gameMoves: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "game", Name: "moves_total",
			Help: "Moves the engine applied or refused, by game family and outcome.",
		}, []string{"game", "result"}),

		gameApply: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "game", Name: "apply_duration_seconds",
			Help: "How long applying a move took, by game family.", Buckets: durationBuckets,
		}, []string{"game"}),

		gameLegal: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "game", Name: "legal_duration_seconds",
			Help: "How long working out the legal moves took, by game family.", Buckets: durationBuckets,
		}, []string{"game"}),

		gameLegalMoves: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "game", Name: "legal_moves",
			Help: "How many legal moves a position offered, by game family.", Buckets: moveBuckets,
		}, []string{"game"}),

		ratedResults: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bingle_rated_results_total", Help: "Rated games that ended, by what became of their result.",
		}, []string{"outcome"}),
		gameCounts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bingle_game_counts_total", Help: "Finished games looked at for their players' lasting counts, by what became of them.",
		}, []string{"outcome"}),
		badgeChecks: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bingle_badge_checks_total", Help: "Games whose badges were checked during play, by what became of the check.",
		}, []string{"outcome"}),
		gameSummaries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bingle_game_summaries_total", Help: "Finished games read for their players' statistics, by what became of them.",
		}, []string{"outcome"}),
		factsDropped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bingle_facts_undeclared_total", Help: "Facts the rules reported that the game does not declare, dropped, by game family.",
		}, []string{"game"}),
		gameFinished: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "games", Name: "finished_total",
			Help: "Games that ended, by game family and why. A spike in ply-limit or no-legal-moves means a rule stopped working.",
		}, []string{"game", "end_reason"}),

		gameIllegal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "game", Name: "illegal_moves_total",
			Help: "Moves a ruleset refused, by game family. A spike means a rules change or a stale client.",
		}, []string{"game"}),

		botSearch: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "bot", Name: "search_duration_seconds",
			Help: "How long a bot thought, by bot and game family.", Buckets: durationBuckets,
		}, []string{"bot", "game"}),

		botNodes: &botNodes{desc: prometheus.NewDesc(
			Namespace+"_bot_nodes_total", "Positions each bot has looked at.", []string{"bot"}, nil)},

		slotWait: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "slot", Name: "wait_seconds",
			Help: "How long a caller queued for one of the CPU pools. This is what grows first under load.", Buckets: durationBuckets,
		}, []string{"pool"}),

		slotInUse: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: Namespace, Subsystem: "slot", Name: "in_use",
			Help: "Slots of each CPU pool in use right now.",
		}, []string{"pool"}),

		slotSize: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: Namespace, Subsystem: "slot", Name: "size",
			Help: "How many slots each CPU pool has.",
		}, []string{"pool"}),

		realTime: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Subsystem: "game", Name: "real_time_events_total",
			Help: "What the real-time rules did: warnings given, slow turns a bot played when asked, and moves a bot made for a player who stayed away.",
		}, []string{"event"}),
		batchWorkers: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: Namespace, Subsystem: "batch", Name: "workers",
			Help: "Games a practice batch plays at once.",
		}),

		clientErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Name: "client_errors_total",
			Help: "Faults reported by browsers, by the page they happened on; \"refused\" is a report the endpoint would not take.",
		}, []string{"page"}),

		mail: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Name: "mail_total",
			Help: "Mail, by kind (confirm, reset, turn, notice) and what became of it: queued, sent, failed, limited, suppressed, dropped, stopped, auth_failed, rate_limited.",
		}, []string{"kind", "outcome"}),

		mailSend: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "mail", Name: "send_duration_seconds",
			Help: "How long handing one message to the mail server took, sent or not.", Buckets: durationBuckets,
		}),

		translations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: Namespace, Name: "translations_total",
			Help: "Chat lines asked to be put into a reader's language, by what became of them: translated, same (already in it), skipped (nothing to translate), rejected (the answer was dropped), failed, dropped (the queue was full), paused (the service was being left alone).",
		}, []string{"outcome"}),

		translateReq: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: Namespace, Subsystem: "translate", Name: "request_duration_seconds",
			Help: "How long one request to the translation service took, answered or not.", Buckets: durationBuckets,
		}),
	}

	buildInfo := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: Namespace, Name: "build_info",
		Help: "Always 1; its label carries the version of the running engine.",
	}, []string{"version"})
	buildInfo.WithLabelValues(version).Set(1)

	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo,
		m.httpRequests, m.httpDuration, m.httpInFlight, m.httpBytes, m.httpErrors,
		m.wsConnections, m.wsTotal,
		m.dbQueries, m.dbDuration, m.dbRows, m.dbTxDuration, m.dbBusy, m.db,
		m.gameMoves, m.gameApply, m.gameLegal, m.gameLegalMoves, m.gameFinished, m.gameIllegal, m.ratedResults, m.factsDropped, m.gameCounts, m.badgeChecks, m.gameSummaries,
		m.botSearch, m.botNodes, m.slotWait, m.slotInUse, m.slotSize, m.batchWorkers, m.realTime,
		m.clientErrors, m.mail, m.mailSend,
	)
	return m
}

// Registry is the registry, for a test that wants to gather it directly.
func (m *Metrics) Registry() *prometheus.Registry {
	if m == nil {
		return nil
	}
	return m.reg
}

// Handler serves the exposition in Prometheus' text format. It is mounted on
// the private listener only, never on the public site, which has no
// authentication of any kind (ADR 0064).
func (m *Metrics) Handler() http.Handler {
	if m == nil {
		return http.NotFoundHandler()
	}
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{
		// A fault in gathering is worth a line in the log and a 500, not a
		// panic in the scraper's request.
		ErrorHandling: promhttp.HTTPErrorOnError,
		Registry:      m.reg,
	})
}
