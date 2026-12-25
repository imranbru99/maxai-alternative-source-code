package app

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

const enough = 10 // decided judgements before a share says anything

// tallyVote is what one judgement says: who took part and who was chosen.
type tallyVote struct {
	parts []string
	best  string // empty when none was better
	ask   int64
}

type score struct {
	Name                        string
	Decided, Best, Ties, Topics int64
	Share, Low, High, Chance    int64 // percent
	Verdict                     string
	Few                         bool
	chance                      float64
	asks                        map[int64]bool
}

// wilson returns the range that contains the true share in about 95 of 100 cases.
func wilson(k, n int64) (low, high float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.96
	p, m := float64(k)/float64(n), float64(n)
	mid, half := p+z*z/(2*m), z*math.Sqrt(p*(1-p)/m+z*z/(4*m*m))
	return max(0, (mid-half)/(1+z*z/m)), min(1, (mid+half)/(1+z*z/m))
}

// scoreboard counts judgements. A model is only compared with the ones it stood next to.
func scoreboard(vs []tallyVote) []*score {
	by := map[string]*score{}
	for _, v := range vs {
		for _, p := range v.parts {
			s := by[p]
			if s == nil {
				s = &score{Name: p, asks: map[int64]bool{}}
				by[p] = s
			}
			s.asks[v.ask] = true
			if v.best == "" {
				s.Ties++
				continue
			}
			s.Decided++
			s.chance += 1 / float64(len(v.parts))
			if v.best == p {
				s.Best++
			}
		}
	}
	out := []*score{}
	pct := func(x float64) int64 { return int64(math.Round(x * 100)) }
	for _, s := range by {
		s.Topics, s.Few = int64(len(s.asks)), s.Decided < enough
		if s.Decided > 0 {
			c := s.chance / float64(s.Decided)
			l, h := wilson(s.Best, s.Decided)
			s.Share, s.Low, s.High, s.Chance = pct(float64(s.Best)/float64(s.Decided)), pct(l), pct(h), pct(c)
			switch {
			case l > c:
				s.Verdict = "Chosen more often than by chance"
			case h < c:
				s.Verdict = "Chosen less often than by chance"
			default:
				s.Verdict = "No clear difference from chance"
			}
		}
		if s.Few {
			s.Verdict = fmt.Sprintf("Too few to say, %d of %d", s.Decided, enough)
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b *score) int {
		if a.Few != b.Few {
			if a.Few {
				return 1
			}
			return -1
		}
		if a.Share != b.Share {
			return int(b.Share - a.Share)
		}
		if a.Decided != b.Decided {
			return int(b.Decided - a.Decided)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// pairs counts how often the row was chosen while the column stood next to it.
func pairs(vs []tallyVote, names []string) [][]string {
	out := make([][]string, len(names))
	for i, a := range names {
		out[i] = make([]string, len(names))
		for j, b := range names {
			won, met := 0, 0
			for _, v := range vs {
				if i != j && slices.Contains(v.parts, a) && slices.Contains(v.parts, b) && (v.best == a || v.best == b) {
					met++
					if v.best == a {
						won++
					}
				}
			}
			if met > 0 {
				out[i][j] = fmt.Sprintf("%d of %d", won, met)
			}
		}
	}
	return out
}

func (d *desk) votes(ws int64, topic string, blind bool, who int64) ([]tallyVote, error) {
	rs, err := d.a.DB.All(`SELECT v.id,v.ask_id,v.seat_id,s.id AS seat,COALESCE(m.name,s.model) AS name FROM desk_votes v
		JOIN desk_asks q ON q.id=v.ask_id JOIN desk_answers a ON a.turn_id=v.turn_id AND a.status IN('done','typed') JOIN desk_seats s ON s.id=a.seat_id LEFT JOIN desk_models m ON m.id=s.model_id AND s.model_id>0
		WHERE v.workspace_id=? AND (?='' OR q.topic=?) AND (?=0 OR v.blind=1) AND (?=0 OR v.user_id=?) ORDER BY v.id,s.letter`, ws, topic, topic, blind, who, who)
	if err != nil {
		return nil, err
	}
	out, last := []tallyVote{}, int64(-1)
	for _, r := range rs {
		if r.I("id") != last {
			out, last = append(out, tallyVote{ask: r.I("ask_id")}), r.I("id")
		}
		v := &out[len(out)-1]
		if !slices.Contains(v.parts, r.S("name")) {
			v.parts = append(v.parts, r.S("name"))
		}
		if r.I("seat_id") == r.I("seat") {
			v.best = r.S("name")
		}
	}
	return out, nil
}

func (d *desk) scoreRoutes() {
	a := d.a
	a.Member("GET /app/scores", "viewer", func(c *platform.Ctx) error {
		topic, blind, who := c.F("topic"), c.F("blind") == "1", int64(0)
		if c.F("who") == "me" {
			who = c.UID()
		}
		vs, err := d.votes(c.WSID(), topic, blind, who)
		if err != nil {
			return err
		}
		board := scoreboard(vs)
		names := []string{}
		for _, s := range board {
			if len(names) < 8 {
				names = append(names, s.Name)
			}
		}
		topics, _ := a.DB.All("SELECT DISTINCT q.topic FROM desk_votes v JOIN desk_asks q ON q.id=v.ask_id WHERE v.workspace_id=? AND q.topic<>'' ORDER BY 1 LIMIT 100", c.WSID())
		return c.Render("scores", Row{"Title": "Scores", "Board": board, "Names": names, "Pairs": pairs(vs, names), "Votes": len(vs), "Topics": topics, "Topic": topic, "Blind": blind, "Who": c.F("who"), "Enough": enough,
			"Samples": a.DB.Int("SELECT COUNT(*) FROM desk_asks WHERE workspace_id=? AND sample=1", c.WSID()) > 0})
	})
	a.API("GET /api/v1/scores", "viewer", func(c *platform.Ctx) error {
		vs, err := d.votes(c.WSID(), c.F("topic"), c.F("blind") == "1", 0)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, s := range scoreboard(vs) {
			r := Row{"model": s.Name, "judgements": s.Decided, "chosen": s.Best, "none_better": s.Ties, "questions": s.Topics, "enough": !s.Few}
			if !s.Few {
				r["share_percent"], r["range_percent"], r["chance_percent"] = s.Share, []int64{s.Low, s.High}, s.Chance
			}
			out = append(out, r)
		}
		return c.JSON(200, Row{"data": out, "judgements": len(vs)})
	})
}
