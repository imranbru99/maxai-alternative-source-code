package app

import (
	"encoding/csv"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// cell stops spreadsheet programs from running a text as a formula.
func cell(s string) string {
	if formulaStart(s) {
		return "'" + s
	}
	return s
}

var groupings = map[string]struct{ title, group, name string }{
	"model":   {"Model", "model_id", "MAX(model)"},
	"person":  {"Person", "user_id", "CASE WHEN user_id=0 THEN 'Programs' ELSE MAX(who) END"},
	"program": {"Program", "prog_id", "CASE WHEN prog_id=0 THEN 'Questions at the desk' ELSE MAX(who) END"},
	"day":     {"Day", "day", "day"},
}

func (d *desk) reportRoutes() {
	a := d.a
	span := func(c *platform.Ctx, set Row) (from, to string) {
		now := time.Now().In(zone(set))
		from, to = c.F("from"), c.F("to")
		if _, err := time.Parse("2006-01-02", to); err != nil {
			to = now.Format("2006-01-02")
		}
		if _, err := time.Parse("2006-01-02", from); err != nil {
			from = now.Format("2006-01") + "-01"
		}
		if from > to {
			from, to = to, from
		}
		return
	}
	rows := func(c *platform.Ctx, by, from, to string) ([]Row, error) {
		g := groupings[by]
		order := "book DESC,calls DESC"
		if by == "day" {
			order = "1"
		}
		return a.DB.All("SELECT "+g.name+" name,COUNT(*) calls,SUM(tokens_in) tin,SUM(tokens_out) tout,SUM(book) book,SUM(counted IN('estimate','held')) guessed,SUM(price_id=0) unpriced,SUM(status<>'done') broken FROM desk_calls WHERE workspace_id=? AND day>=? AND day<=? AND status<>'open' AND (? OR user_id=?) GROUP BY "+g.group+" ORDER BY "+order, c.WSID(), from, to, c.Can("manager"), c.UID())
	}
	pick := func(c *platform.Ctx) string {
		if _, ok := groupings[c.F("by")]; ok && (c.Can("manager") || c.F("by") == "day") {
			return c.F("by")
		}
		return "model"
	}
	a.Member("GET /app/report", "viewer", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		by, cur := pick(c), set.S("currency")
		from, to := span(c, set)
		rs, err := rows(c, by, from, to)
		if err != nil {
			return err
		}
		sum, top := Row{"calls": int64(0), "tin": int64(0), "tout": int64(0), "book": int64(0), "guessed": int64(0), "unpriced": int64(0), "broken": int64(0)}, int64(1)
		for _, r := range rs {
			for k := range sum {
				sum[k] = sum.I(k) + r.I(k)
			}
			top = max(top, r.I("book"))
		}
		for _, r := range append(rs, sum) {
			r["cost"] = amount(r.I("book"), cur)
			r["bar"] = r.I("book") / max(1, top/1000) / 10
		}
		samples := a.DB.Int("SELECT COUNT(*) FROM desk_calls WHERE workspace_id=? AND sample=1", c.WSID())
		return c.Render("report", Row{"Title": "Costs", "Rows": rs, "Sum": sum, "By": by, "ByTitle": groupings[by].title, "From": from, "To": to, "Set": set, "All": c.Can("manager"), "Samples": samples})
	})
	a.Member("GET /app/report/export.csv", "viewer", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		by := pick(c)
		from, to := span(c, set)
		rs, err := rows(c, by, from, to)
		if err != nil {
			return err
		}
		c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="costs-`+by+"-"+from+"-to-"+to+`.csv"`)
		w := csv.NewWriter(c.W)
		_ = w.Write([]string{by, "from", "to", "time_zone", "calls", "tokens_in", "tokens_out", "calls_with_estimated_tokens", "calls_without_price", "calls_not_finished", "cost", "currency"})
		for _, r := range rs {
			_ = w.Write([]string{cell(r.S("name")), from, to, set.S("tz"), r.S("calls"), r.S("tin"), r.S("tout"), r.S("guessed"), r.S("unpriced"), r.S("broken"), dec(r.I("book"), costPlaces, 2), set.S("currency")})
		}
		w.Flush()
		return w.Error()
	})
	a.Member("GET /app/calls", "viewer", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		page := max(1, Row{"n": c.F("page")}.I("n"))
		where, args := "workspace_id=? AND (? OR user_id=?)", []any{c.WSID(), c.Can("manager"), c.UID()}
		if s := c.F("status"); s != "" {
			where += " AND status=?"
			args = append(args, s)
		}
		if s := (Row{"n": c.F("program")}).I("n"); s > 0 {
			where += " AND prog_id=?"
			args = append(args, s)
		}
		total := a.DB.Int("SELECT COUNT(*) FROM desk_calls WHERE "+where, args...)
		rs, err := a.DB.All("SELECT * FROM desk_calls WHERE "+where+" ORDER BY started_at DESC,id DESC LIMIT 50 OFFSET ?", append(args, (page-1)*50)...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			d.dress(r, set)
		}
		return c.Render("calls", Row{"Title": "Call log", "Rows": rs, "Total": total, "Page": page, "Next": page + 1, "Prev": page - 1, "More": total > page*50, "Status": c.F("status"), "Program": c.F("program"), "Set": set, "All": c.Can("manager")})
	})
	a.Member("GET /app/calls/{id}", "viewer", func(c *platform.Ctx) error {
		r, err := a.Record("desk_calls", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if !c.Can("manager") && r.I("user_id") != c.UID() {
			return platform.ErrNotFound
		}
		set := d.settings(c.WSID())
		d.dress(r, set)
		p, _ := a.DB.One("SELECT * FROM desk_prices WHERE id=?", r.I("price_id"))
		out := Row{"Title": "Call " + r.S("id"), "Rec": r, "Set": set}
		if p != nil {
			out["Price"], out["Rate"] = priceText(p), dec(p.I("rate"), ratePlaces, 0)
			out["Exact"], out["Own"] = dec(r.I("book"), costPlaces, 2)+" "+set.S("currency"), dec(r.I("cost"), costPlaces, 2)+" "+p.S("currency")
			out["Other"] = p.S("currency") != set.S("currency")
		}
		if r.I("prog_id") > 0 {
			t, _ := a.DB.One("SELECT * FROM desk_texts WHERE call_id=?", r.I("id"))
			out["Text"] = t
		}
		return c.Render("call", out)
	})
}

// dress adds readable values to a call.
func (d *desk) dress(r Row, set Row) {
	r["at"] = time.Unix(r.I("started_at"), 0).In(zone(set)).Format("2 Jan 15:04")
	r["first"], r["total"] = clock(r.I("first_ms")), clock(r.I("total_ms"))
	r["price"] = amount(r.I("book"), set.S("currency"))
	if r.I("price_id") == 0 {
		r["price"] = "no price"
	}
	if r.S("status") == "open" {
		r["price"] = "up to " + amount(r.I("hold"), set.S("currency"))
	}
	r["how"] = map[string]string{"reported": "reported by the service", "estimate": "estimated", "held": "unknown, the held amount counts"}[r.S("counted")]
}

func clock(ms int64) string {
	if ms <= 0 {
		return "–"
	}
	if ms < 10 {
		return "under 0.01 s"
	}
	if ms < 10000 {
		return fmt.Sprintf("%d.%02d s", ms/1000, ms%1000/10)
	}
	return fmt.Sprintf("%d.%d s", ms/1000, ms%1000/100)
}

// formulaStart tells whether a spreadsheet could run the text as a formula, also after blanks or with full-width signs.
func formulaStart(s string) bool {
	t := strings.TrimLeft(s, " \t\r\n\u00a0\ufeff\u3000")
	return t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0]) || s != "" && strings.ContainsRune("\t\r", rune(s[0]))
}
