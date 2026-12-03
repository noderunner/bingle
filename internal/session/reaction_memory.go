package session

import "sync"

// reactionMemory remembers, by the id of a stored row, whether it answered a reaction. A row's
// answer never changes and rows are never renumbered, so what a move recorded live or a
// listing replayed once is kept: a listing of a long game replays each row at most once.
type reactionMemory struct {
	mu   sync.Mutex
	rows map[int64]bool
}

// reactionMemoryRows bounds the memory: past it, it starts over.
const reactionMemoryRows = 200_000

func (r *reactionMemory) get(row int64) (answered, known bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	answered, known = r.rows[row]
	return answered, known
}

func (r *reactionMemory) set(row int64, answered bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rows == nil || len(r.rows) >= reactionMemoryRows {
		r.rows = make(map[int64]bool)
	}
	r.rows[row] = answered
}
