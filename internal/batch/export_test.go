package batch

import "time"

// SetWall makes every batch's wall-clock limit d, so that a test need not wait
// the minute that is the least a setting can be.
func (m *Manager) SetWall(d time.Duration) { m.wall = func(Ceilings) time.Duration { return d } }

// Waiting is how many batches stand in the queue: the one the runner has taken
// up, to run as soon as it has its turn, is not among them.
func (m *Manager) Waiting() int { return len(m.queue) }
