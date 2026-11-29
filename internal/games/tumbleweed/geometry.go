package tumbleweed

import (
	"sync"

	"github.com/noderunner/bingle/internal/engine/board"
	"github.com/noderunner/bingle/internal/engine/catalog"
)

// dirVec is the axial step to each of a hex's six neighbours, going round:
// the six straight lines a stack sees along.
var dirVec = [6][2]int{{1, 0}, {1, -1}, {0, -1}, {-1, 0}, {-1, 1}, {0, 1}}

// geo is the board in integer form: the hexes, the middle one, and the hexes
// along each of the six lines from every hex, nearest first.
type geo struct {
	ids    []board.PositionID
	index  map[board.PositionID]int
	ray    [][6][]int
	center int
}

var geoCache sync.Map // *catalog.CompiledGame → *geo

func geoOf(game *catalog.CompiledGame) *geo {
	if v, ok := geoCache.Load(game); ok {
		return v.(*geo)
	}
	v, _ := geoCache.LoadOrStore(game, buildGeo(game))
	return v.(*geo)
}

func buildGeo(game *catalog.CompiledGame) *geo {
	b := game.Board
	ids := b.Positions()
	g := &geo{ids: ids, index: make(map[board.PositionID]int, len(ids)), ray: make([][6][]int, len(ids))}
	at := map[[2]int]int{}
	coord := make([][2]int, len(ids))
	maxX := 0
	for i, id := range ids {
		g.index[id] = i
		c, _ := b.Coord(id)
		coord[i] = [2]int{c.X, c.Y}
		at[coord[i]] = i
		maxX = max(maxX, c.X)
	}
	for i := range ids {
		for d, step := range dirVec {
			q, r := coord[i][0], coord[i][1]
			for {
				q, r = q+step[0], r+step[1]
				j, ok := at[[2]int{q, r}]
				if !ok {
					break
				}
				g.ray[i][d] = append(g.ray[i][d], j)
			}
		}
	}
	// The middle of a hexhex board: both axial coordinates are half the span.
	g.center = at[[2]int{maxX / 2, maxX / 2}]
	return g
}
