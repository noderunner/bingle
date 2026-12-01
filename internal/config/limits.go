package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// BotLadder is the schedule of the bot ladder's runs (ADR 0160): once a day,
// at a time of day in UTC, the built-in bots play each other in every game
// family for ratings of their own.
type BotLadder struct {
	// Off turns the runs off (BINGLE_BOT_LADDER=off).
	Off bool
	// At is the time of day a run starts, as minutes after midnight UTC
	// (BINGLE_BOT_LADDER, "HH:MM", default 00:00).
	At int
	// Games is how many games each pairing of bots plays in each family a run
	// (BINGLE_BOT_LADDER_GAMES, default 2: one each way round).
	Games int
	// Limit bounds a whole run (BINGLE_BOT_LADDER_LIMIT, default 1h): what was
	// played by then counts, and the rest waits for the next run.
	Limit time.Duration
}

// The bot ladder's defaults: midnight UTC, two games a pairing, an hour at most.
const (
	DefaultBotLadderGames = 2
	DefaultBotLadderLimit = time.Hour
)

// BatchLimits are the operator's limits on practice batches (ADR 0161): the
// ceilings a batch's spec cannot go past, the time a batch may run, and what
// one player may queue, keep and start. A field left at zero is the batch
// package's own default (batch.DefaultLimits).
type BatchLimits struct {
	// Workers (BINGLE_BATCH_MAX_WORKERS) is the most games one batch plays at
	// once; MCTSIterations (BINGLE_BATCH_MAX_MCTS_ITERATIONS) and
	// MinimaxNodes (BINGLE_BATCH_MAX_MINIMAX_NODES) bound a bot's search a
	// move; MaxPlies (BINGLE_BATCH_MAX_PLIES) a game's length; Games
	// (BINGLE_BATCH_MAX_GAMES) a batch's games; EventGames
	// (BINGLE_BATCH_MAX_EVENT_GAMES) the games that keep their decisions.
	Workers, MCTSIterations, MinimaxNodes, MaxPlies, Games, EventGames int
	// MCTSPlayoutPlies (BINGLE_BATCH_MAX_MCTS_PLAYOUT_PLIES) bounds one
	// playout of the MCTS bot.
	MCTSPlayoutPlies int
	// Time (BINGLE_BATCH_MAX_TIME) is how long a batch may play, from when it
	// starts.
	Time time.Duration
	// Queue (BINGLE_BATCH_QUEUE) is how many batches may wait;
	// QueuedPerPlayer (BINGLE_BATCH_QUEUED_PER_PLAYER) how many a player may
	// have queued or running, StoredPerPlayer (BINGLE_BATCH_STORED_PER_PLAYER)
	// how many they may keep and GamesPerDay (BINGLE_BATCH_GAMES_PER_DAY) how
	// many games they may start in 24 hours.
	Queue, QueuedPerPlayer, StoredPerPlayer, GamesPerDay int
}

// loadLiveCPUs reads how many CPUs background work may use.
func loadLiveCPUs(cfg *Config) error {
	if v := strings.TrimSpace(os.Getenv("BINGLE_LIVE_CPUS")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1024 {
			return fmt.Errorf("config: BINGLE_LIVE_CPUS must be a whole number from 1 to 1024, got %q", v)
		}
		cfg.LiveCPUs = n
	}
	return nil
}

// loadRetention reads how many days finished games are kept.
func loadRetention(cfg *Config) error {
	if v := os.Getenv("BINGLE_RETENTION_DAYS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fmt.Errorf("config: BINGLE_RETENTION_DAYS must be a non-negative integer, got %q", v)
		}
		cfg.RetentionDays = n
	}
	return nil
}

// loadBotLadder reads the BINGLE_BOT_LADDER* settings: a time of day in UTC
// or off, the games a pairing and the time limit of a run.
func loadBotLadder(cfg *Config) error {
	b := BotLadder{Games: DefaultBotLadderGames, Limit: DefaultBotLadderLimit}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("BINGLE_BOT_LADDER"))); v != "" {
		if v == "off" {
			b.Off = true
		} else {
			at, err := time.Parse("15:04", v)
			if err != nil {
				return fmt.Errorf("config: BINGLE_BOT_LADDER must be a time of day in UTC, such as 00:00 or 03:30, or off, got %q", v)
			}
			b.At = at.Hour()*60 + at.Minute()
		}
	}
	if v := strings.TrimSpace(os.Getenv("BINGLE_BOT_LADDER_GAMES")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return fmt.Errorf("config: BINGLE_BOT_LADDER_GAMES must be a whole number from 1 to 100, got %q", v)
		}
		b.Games = n
	}
	if v := strings.TrimSpace(os.Getenv("BINGLE_BOT_LADDER_LIMIT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute || d > 12*time.Hour {
			return fmt.Errorf("config: BINGLE_BOT_LADDER_LIMIT must be a duration from 1m to 12h, got %q", v)
		}
		b.Limit = d
	}
	cfg.BotLadder = b
	return nil
}

// loadBatchLimits reads the BINGLE_BATCH_* settings: whole numbers, and a
// duration for the time a batch may play. A setting left out stays zero, which
// is the default.
func loadBatchLimits(cfg *Config) error {
	var b BatchLimits
	for _, f := range []struct {
		name string
		to   *int
		max  int
	}{
		{"BINGLE_BATCH_MAX_WORKERS", &b.Workers, 1024},
		{"BINGLE_BATCH_MAX_MCTS_ITERATIONS", &b.MCTSIterations, 10_000_000},
		{"BINGLE_BATCH_MAX_MINIMAX_NODES", &b.MinimaxNodes, 100_000_000},
		{"BINGLE_BATCH_MAX_MCTS_PLAYOUT_PLIES", &b.MCTSPlayoutPlies, 100_000},
		{"BINGLE_BATCH_MAX_PLIES", &b.MaxPlies, 100_000},
		{"BINGLE_BATCH_MAX_GAMES", &b.Games, 1_000_000},
		{"BINGLE_BATCH_MAX_EVENT_GAMES", &b.EventGames, 10_000},
		{"BINGLE_BATCH_QUEUE", &b.Queue, 10_000},
		{"BINGLE_BATCH_QUEUED_PER_PLAYER", &b.QueuedPerPlayer, 10_000},
		{"BINGLE_BATCH_STORED_PER_PLAYER", &b.StoredPerPlayer, 100_000},
		{"BINGLE_BATCH_GAMES_PER_DAY", &b.GamesPerDay, 100_000_000},
	} {
		v := strings.TrimSpace(os.Getenv(f.name))
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > f.max {
			return fmt.Errorf("config: %s must be a whole number from 1 to %d, got %q", f.name, f.max, v)
		}
		*f.to = n
	}
	if v := strings.TrimSpace(os.Getenv("BINGLE_BATCH_MAX_TIME")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute || d > 30*24*time.Hour {
			return fmt.Errorf("config: BINGLE_BATCH_MAX_TIME must be a duration from 1m to 720h, got %q", v)
		}
		b.Time = d
	}
	cfg.Batch = b
	return nil
}
