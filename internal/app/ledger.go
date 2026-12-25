package app

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// spender is who a call is counted for.
type spender struct {
	ws, user, prog int64
	name           string
}

func (s spender) scopes() [][2]any {
	out := [][2]any{{"workspace", int64(0)}}
	if s.user > 0 {
		out = append(out, [2]any{"person", s.user})
	}
	if s.prog > 0 {
		out = append(out, [2]any{"program", s.prog})
	}
	return out
}

// budgetError means that a call was not made because of a budget.
type budgetError string

func (e budgetError) Error() string { return string(e) }

// booking is a call that holds money until it is settled.
type booking struct {
	id    int64
	price Row
}

type request struct {
	who      spender
	model    Row
	conn     string
	in, out  int64 // the most tokens this call can use
	finds    string
	attempt  int64
	question string // stored only when wanted
}

const openCalls = 100

func priceAt(q querier, model, at int64) (Row, error) {
	return first(q, "SELECT * FROM desk_prices WHERE model_id=? AND valid_from<=? ORDER BY valid_from DESC,id DESC LIMIT 1", model, at)
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

func rowsOf(q querier, s string, args ...any) ([]Row, error) {
	rows, err := q.Query(s, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			r[c] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func first(q querier, s string, args ...any) (Row, error) {
	rs, err := rowsOf(q, s, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

// applying returns the budgets that count a call of this spender.
func applying(q querier, s spender) ([]Row, error) {
	return rowsOf(q, "SELECT * FROM desk_budgets WHERE workspace_id=? AND (scope='workspace' OR scope='person' AND ?>0 AND ref IN(0,?) OR scope='program' AND ?>0 AND ref IN(0,?)) ORDER BY id", s.ws, s.user, s.user, s.prog, s.prog)
}

func (s spender) ref(scope string) int64 {
	switch scope {
	case "person":
		return s.user
	case "program":
		return s.prog
	}
	return 0
}

func periodOf(b Row, day string) string {
	if b.S("period") == "month" {
		return day[:7]
	}
	return day
}

// reserve opens a call and holds the most it can cost. Checking and holding happen in one step,
// so requests that arrive together cannot spend the same money twice.
func (d *desk) reserve(r request) (booking, error) {
	d.ledger.Lock()
	defer d.ledger.Unlock()
	set, now := d.settings(r.who.ws), platform.Now()
	day := dayOf(now, zone(set))
	tx, err := d.a.DB.Begin()
	if err != nil {
		return booking{}, err
	}
	defer tx.Rollback()
	n, err := first(tx, "SELECT COUNT(*) n FROM desk_calls WHERE status='open' AND workspace_id=?", r.who.ws)
	if err != nil {
		return booking{}, err
	}
	if n.I("n") >= openCalls {
		return booking{}, budgetError(fmt.Sprintf("%d answers are being written in this workspace. Wait until some are finished.", openCalls))
	}
	price, err := priceAt(tx, r.model.I("id"), now)
	if err != nil {
		return booking{}, err
	}
	bs, err := applying(tx, r.who)
	if err != nil {
		return booking{}, err
	}
	hold := int64(0)
	if price != nil {
		_, hold = costOf(r.in, r.out, price.I("in_price"), price.I("out_price"), price.I("rate"))
	}
	for _, b := range bs {
		if !b.B("hard") {
			continue
		}
		if price == nil {
			return booking{}, budgetError("“" + r.model.S("name") + "” has no price yet, so the budget could not hold. A manager can enter one. For a model on your own machine it may be 0.")
		}
		t, err := first(tx, "SELECT spent,held FROM desk_tally WHERE workspace_id=? AND scope=? AND ref=? AND period=?", r.who.ws, b.S("scope"), r.who.ref(b.S("scope")), periodOf(b, day))
		if err != nil {
			return booking{}, err
		}
		if used := t.I("spent") + t.I("held"); hold > 0 && used+hold > b.I("amount") {
			d.later(b, r.who, periodOf(b, day), "stop")
			return booking{}, budgetError(refusal(b, max(0, b.I("amount")-used), hold, set.S("currency")))
		}
	}
	c := []any{r.who.ws, "desk", r.who.user, r.who.prog, r.who.name, r.model.I("id"), r.model.S("name"), r.conn, price.I("id"), "open", price.S("currency"), hold, r.finds, max(1, r.attempt), day, now}
	if r.who.prog > 0 {
		c[1] = "program"
	}
	res, err := tx.Exec("INSERT INTO desk_calls(workspace_id,source,user_id,prog_id,who,model_id,model,conn,price_id,status,currency,hold,finds,attempt,day,started_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", c...)
	if err != nil {
		return booking{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return booking{}, err
	}
	if r.question != "" {
		if _, err := tx.Exec("INSERT INTO desk_texts(call_id,workspace_id,question,created_at) VALUES(?,?,?,?)", id, r.who.ws, r.question, now); err != nil {
			return booking{}, err
		}
	}
	if err := tally(tx, r.who, day, 0, hold); err != nil {
		return booking{}, err
	}
	return booking{id, price}, tx.Commit()
}

func refusal(b Row, left, hold int64, cur string) string {
	whose := map[string]string{"workspace": "The budget of the workspace", "person": "Your budget", "program": "The budget of this program"}[b.S("scope")]
	when := "today"
	if b.S("period") == "month" {
		when = "this month"
	}
	return fmt.Sprintf("%s for %s is %s and %s of it is free. This request can cost up to %s, so it was not sent.", whose, when, amount(b.I("amount"), cur), amount(left, cur), amount(hold, cur))
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func tally(x execer, s spender, day string, spent, held int64) error {
	for _, sc := range s.scopes() {
		for _, p := range []string{day, day[:7]} {
			if _, err := x.Exec("INSERT INTO desk_tally(workspace_id,scope,ref,period,spent,held) VALUES(?,?,?,?,?,?) ON CONFLICT(workspace_id,scope,ref,period) DO UPDATE SET spent=spent+excluded.spent,held=held+excluded.held", s.ws, sc[0], sc[1], p, spent, held); err != nil {
				return err
			}
		}
	}
	return nil
}

// result is what became of a call.
type result struct {
	status, note, counted string
	in, out               int64
	first, total          time.Duration
	answer                string
}

// settle replaces the held money by the real cost. A second settlement of the same call changes nothing.
func (d *desk) settle(id int64, r result) (Row, error) {
	d.ledger.Lock()
	defer d.ledger.Unlock()
	tx, err := d.a.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := first(tx, "SELECT * FROM desk_calls WHERE id=?", id)
	if err != nil || c == nil || c.S("status") != "open" {
		return c, err
	}
	if r.first > 0 {
		r.first = max(r.first, time.Millisecond) // 0 means that nothing arrived
	}
	own, book := int64(0), int64(0)
	if c.I("price_id") > 0 {
		p, err := first(tx, "SELECT * FROM desk_prices WHERE id=?", c.I("price_id"))
		if err != nil {
			return nil, err
		}
		own, book = costOf(r.in, r.out, p.I("in_price"), p.I("out_price"), p.I("rate"))
	}
	if _, err := tx.Exec("UPDATE desk_calls SET status=?,note=?,counted=?,tokens_in=?,tokens_out=?,cost=?,book=?,first_ms=?,total_ms=? WHERE id=?", r.status, r.note, r.counted, r.in, r.out, own, book, r.first.Milliseconds(), r.total.Milliseconds(), id); err != nil {
		return nil, err
	}
	if r.answer != "" {
		if _, err := tx.Exec("UPDATE desk_texts SET answer=? WHERE call_id=?", r.answer, id); err != nil {
			return nil, err
		}
	}
	who := spender{ws: c.I("workspace_id"), user: c.I("user_id"), prog: c.I("prog_id"), name: c.S("who")}
	if err := tally(tx, who, c.S("day"), book, -c.I("hold")); err != nil {
		return nil, err
	}
	bs, err := applying(tx, who)
	if err != nil {
		return nil, err
	}
	for _, b := range bs {
		p := periodOf(b, c.S("day"))
		t, err := first(tx, "SELECT spent FROM desk_tally WHERE workspace_id=? AND scope=? AND ref=? AND period=?", who.ws, b.S("scope"), who.ref(b.S("scope")), p)
		if err != nil {
			return nil, err
		}
		if s := t.I("spent"); s > 0 && s >= b.I("amount")/100*b.I("warn") {
			d.later(b, who, p, "warn")
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	c["status"], c["note"], c["counted"], c["tokens_in"], c["tokens_out"], c["cost"], c["book"] = r.status, r.note, r.counted, r.in, r.out, own, book
	c["first_ms"], c["total_ms"] = r.first.Milliseconds(), r.total.Milliseconds()
	return c, nil
}

// later tells people about a budget once for each period, after the money decision is finished.
func (d *desk) later(b Row, who spender, period, kind string) {
	go func() {
		n, err := d.a.DB.Changed("INSERT OR IGNORE INTO desk_told(budget_id,ref,period,kind) VALUES(?,?,?,?)", b.I("id"), who.ref(b.S("scope")), period, kind)
		if err != nil || n == 0 {
			return
		}
		what := map[string]string{"workspace": "The workspace", "person": who.name, "program": "The program " + who.name}[b.S("scope")]
		text := fmt.Sprintf("%s has used %d%% of a budget for the %s", what, b.I("warn"), b.S("period"))
		if kind == "stop" {
			text = fmt.Sprintf("%s has reached a budget for the %s. A request was not sent", what, b.S("period"))
		}
		d.a.NotifyWorkspace(who.ws, "manager", text, "/app/budgets")
		if b.S("scope") == "person" && d.a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role IN('manager','owner')", who.ws, who.user) == 0 {
			d.a.Notify(who.user, strings.Replace(text, what+" has", "You have", 1), "/app")
		}
	}()
}

// rebuild counts all calls of a workspace again, for example after its time zone changed.
func (d *desk) rebuild(ws int64, l *time.Location) error {
	d.ledger.Lock()
	defer d.ledger.Unlock()
	tx, err := d.a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cs, err := rowsOf(tx, "SELECT id,user_id,prog_id,day,started_at FROM desk_calls WHERE workspace_id=?", ws)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if day := dayOf(c.I("started_at"), l); day != c.S("day") {
			if _, err := tx.Exec("UPDATE desk_calls SET day=? WHERE id=?", day, c.I("id")); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec("DELETE FROM desk_tally WHERE workspace_id=?", ws); err != nil {
		return err
	}
	for _, sc := range [][3]string{{"workspace", "0", "1"}, {"person", "user_id", "user_id>0"}, {"program", "prog_id", "prog_id>0"}} {
		for _, p := range []string{"day", "substr(day,1,7)"} {
			if _, err := tx.Exec("INSERT INTO desk_tally(workspace_id,scope,ref,period,spent,held) SELECT workspace_id,'"+sc[0]+"',"+sc[1]+","+p+",SUM(book),SUM(CASE status WHEN 'open' THEN hold ELSE 0 END) FROM desk_calls WHERE workspace_id=? AND "+sc[2]+" GROUP BY 3,4", ws); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// recover closes calls that were open when the server stopped. Nobody knows what they really cost,
// so the held amount is counted.
func (d *desk) recover() error {
	cs, err := d.a.DB.All("SELECT * FROM desk_calls WHERE status='open'")
	if err != nil {
		return err
	}
	for _, c := range cs {
		tx, err := d.a.DB.Begin()
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE desk_calls SET status='stopped',counted='held',book=hold,note='The server stopped during this call. The held amount is counted, because the real one is unknown.' WHERE id=?", c.I("id"))
		if err == nil {
			err = tally(tx, spender{ws: c.I("workspace_id"), user: c.I("user_id"), prog: c.I("prog_id")}, c.S("day"), c.I("hold"), -c.I("hold"))
		}
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	_, err = d.a.DB.Run("UPDATE desk_answers SET status='failed',note='The server was restarted while this answer was written.' WHERE status='open'")
	return err
}
