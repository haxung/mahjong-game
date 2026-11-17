package riichi

import "context"

type counts [34]uint8
type solver struct {
	ctx   context.Context
	cache map[[35]uint8]int
	nodes int
}

func (s *solver) shanten(c counts, melds int) int {
	var key [35]uint8
	copy(key[:], c[:])
	key[34] = uint8(melds)
	if result, ok := s.cache[key]; ok {
		return result
	}
	best := 8
	var walk func(int, int, int)
	walk = func(m, t, p int) {
		s.nodes++
		if s.nodes%128 == 0 && s.ctx.Err() != nil {
			return
		}
		if m > 4 || t > 4-m {
			return
		}
		i := 0
		for i < 34 && c[i] == 0 {
			i++
		}
		if i == 34 {
			best = min(best, 8-2*m-t-p)
			return
		}
		if c[i] >= 3 {
			c[i] -= 3
			walk(m+1, t, p)
			c[i] += 3
		}
		if i < 27 && i%9 < 7 && c[i+1] > 0 && c[i+2] > 0 {
			c[i]--
			c[i+1]--
			c[i+2]--
			walk(m+1, t, p)
			c[i]++
			c[i+1]++
			c[i+2]++
		}
		if c[i] >= 2 {
			c[i] -= 2
			if p == 0 {
				walk(m, t, 1)
			}
			walk(m, t+1, p)
			c[i] += 2
		}
		if i < 27 {
			for d := 1; d <= 2; d++ {
				if i%9+d < 9 && c[i+d] > 0 {
					c[i]--
					c[i+d]--
					walk(m, t+1, p)
					c[i]++
					c[i+d]++
				}
			}
		}
		c[i]--
		walk(m, t, p)
		c[i]++
	}
	walk(melds, 0, 0)
	if melds == 0 {
		pairs, unique, terminals, terminalPair := 0, 0, 0, 0
		for i, n := range c {
			if n > 0 {
				unique++
				if i >= 27 || i%9 == 0 || i%9 == 8 {
					terminals++
					if n >= 2 {
						terminalPair = 1
					}
				}
			}
			if n >= 2 {
				pairs++
			}
		}
		best = min(best, 6-pairs+max(0, 7-unique), 13-terminals-terminalPair)
	}
	s.cache[key] = best
	return best
}
func (s *solver) ukeire(c counts, melds, distance int, visible counts) int {
	total := 0
	for tile := range c {
		if visible[tile] >= 4 || c[tile] >= 4 {
			continue
		}
		c[tile]++
		if s.shanten(c, melds) < distance {
			total += 4 - int(visible[tile])
		}
		c[tile]--
	}
	return total
}
