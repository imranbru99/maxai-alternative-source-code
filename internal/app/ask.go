package app

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/agent"
	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

const (
	longest = 200_000 // bytes of a question
	letters = "ABCD"
)

func flush(c *platform.Ctx) bool { return http.NewResponseController(c.W).Flush() == nil }

// ask loads a question that the person may see: an own one, or one shared with the workspace.
func (d *desk) ask(c *platform.Ctx, own bool) (Row, error) {
	r, err := d.a.DB.One("SELECT q.*,u.name AS who FROM desk_asks q LEFT JOIN users u ON u.id=q.user_id WHERE q.id=? AND q.workspace_id=? AND (q.user_id=? OR q.shared=1 AND ?)", c.ID("id"), c.WSID(), c.UID(), !own)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, platform.ErrNotFound
	}
	r["mine"] = r.I("user_id") == c.UID()
	return r, nil
}

// hidden reports whether this person still judges without names.
func (d *desk) hidden(ask Row, user int64) bool {
	return ask.B("blind") && d.a.DB.Int("SELECT (SELECT COUNT(*) FROM desk_votes WHERE ask_id=?1 AND user_id=?2)+(SELECT COUNT(*) FROM desk_opened WHERE ask_id=?1 AND user_id=?2)", ask.I("id"), user) == 0
}

func titleOf(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	return platform.Trunc(90, strings.Join(strings.Fields(s), " "))
}

func (d *desk) askForm(c *platform.Ctx, in Row, code int) error {
	db := d.a.DB
	ms, err := db.All("SELECT m.id,m.name,m.note,m.context,k.name AS conn FROM desk_models m JOIN desk_conns k ON k.id=m.conn_id WHERE m.workspace_id=? AND m.active=1 AND k.active=1 ORDER BY m.name", c.WSID())
	if err != nil {
		return err
	}
	set := d.settings(c.WSID())
	for _, m := range ms {
		if p, _ := priceAt(db, m.I("id"), platform.Now()); p != nil {
			m["price"] = priceText(p)
		}
		m["on"] = slices.Contains(ids(in.S("models")), m.I("id"))
	}
	rules, err := db.All("SELECT id,name,act FROM desk_rules WHERE workspace_id=? AND active=1 ORDER BY name", c.WSID())
	if err != nil {
		return err
	}
	for _, r := range rules {
		r["on"] = slices.Contains(ids(in.S("labels")), r.I("id"))
	}
	topics, _ := db.All("SELECT topic,COUNT(*) n FROM desk_asks WHERE workspace_id=? AND topic<>'' AND (user_id=? OR shared=1) GROUP BY topic ORDER BY n DESC LIMIT 30", c.WSID(), c.UID())
	saved, _ := db.All("SELECT id,title FROM questions WHERE workspace_id=? ORDER BY title LIMIT 100", c.WSID())
	out := Row{"Title": "Ask side by side", "Models": ms, "Rules": rules, "Topics": topics, "Saved": saved, "In": in, "Set": set, "Paste": in.S("tab") == "paste" || len(ms) < 2, "Letters": []string{"A", "B", "C", "D"}, "Beams": d.mine(c, set)}
	if code != 200 {
		c.W.WriteHeader(code)
	}
	return c.Render("ask", out)
}

// seatsOf reads the chosen models of a form.
func (d *desk) chosen(c *platform.Ctx) ([]Row, error) {
	_ = c.F("text") // reads the form
	out, seen := []Row{}, map[int64]bool{}
	for _, v := range c.R.Form["models"] {
		id := Row{"n": v}.I("n")
		if seen[id] {
			continue
		}
		seen[id] = true
		m, err := d.a.DB.One("SELECT m.* FROM desk_models m JOIN desk_conns k ON k.id=m.conn_id WHERE m.id=? AND m.workspace_id=? AND m.active=1 AND k.active=1", id, c.WSID())
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, platform.UserError("One of the models is no longer available. Choose again.")
		}
		out = append(out, m)
	}
	return out, nil
}

// labelsOf keeps the rule marks that belong to this workspace.
func (d *desk) labelsOf(c *platform.Ctx) string {
	out := []string{}
	for _, v := range c.R.Form["labels"] {
		id := Row{"n": v}.I("n")
		if d.a.DB.Int("SELECT COUNT(*) FROM desk_rules WHERE id=? AND workspace_id=?", id, c.WSID()) > 0 {
			out = append(out, itoa(id))
		}
	}
	return strings.Join(out, ",")
}

// gate turns a verdict into a message for a person. stop is final, warn needs a confirmation.
func gate(v verdict, ms []Row) (stop, warn string) {
	names := func(x map[int64][]string) string {
		out := []string{}
		for _, m := range ms {
			if len(x[m.I("id")]) > 0 {
				out = append(out, m.S("name"))
			}
		}
		return strings.Join(out, ", ")
	}
	if s := names(v.stop); s != "" {
		stop = "Nothing was sent. This text falls under: " + strings.Join(v.found, "; ") + ". These models may not receive it: " + s + ". Leave them out or change the text."
	}
	if s := names(v.warn); s != "" {
		warn = "This text falls under: " + strings.Join(v.found, "; ") + ". These models are not on the list for it: " + s + ". Look at the text again before you send it."
	}
	return
}

func (d *desk) insertAsk(c *platform.Ctx, q Row, prompt string, seats []Row, blind bool) (ask, turn int64, out []int64, err error) {
	set, now := d.settings(c.WSID()), platform.Now()
	keep := set.B("texts")
	tx, err := d.a.DB.Begin()
	if err != nil {
		return 0, 0, nil, err
	}
	defer tx.Rollback()
	title, system, stored := q.S("title"), q.S("system"), prompt
	if !keep {
		title, system, stored = "Question of "+time.Now().In(zone(set)).Format("2 Jan, 15:04"), "", ""
	}
	add := func(s string, args ...any) int64 {
		if err != nil {
			return 0
		}
		res, e := tx.Exec(s, args...)
		if e != nil {
			err = e
			return 0
		}
		id, e := res.LastInsertId()
		err = e
		return id
	}
	ask = add("INSERT INTO desk_asks(workspace_id,user_id,title,topic,system,kind,blind,shared,labels,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)", c.WSID(), c.UID(), title, q.S("topic"), system, q.S("kind"), blind, q.B("shared"), q.S("labels"), now, now)
	turn = add("INSERT INTO desk_turns(ask_id,workspace_id,n,prompt,created_at) VALUES(?,?,1,?,?)", ask, c.WSID(), stored, now)
	if blind { // the order must not tell which model it is
		rand.Shuffle(len(seats), func(i, j int) { seats[i], seats[j] = seats[j], seats[i] })
	}
	status := "open"
	if q.S("kind") == "paste" {
		status = "typed"
	}
	for i, s := range seats {
		seat := add("INSERT INTO desk_seats(ask_id,workspace_id,letter,model_id,model) VALUES(?,?,?,?,?)", ask, c.WSID(), letters[i:i+1], s.I("id"), s.S("name"))
		body := s.S("body")
		if !keep {
			body = ""
		}
		id := add("INSERT INTO desk_answers(ask_id,workspace_id,turn_id,seat_id,body,status,created_at) VALUES(?,?,?,?,?,?,?)", ask, c.WSID(), turn, seat, body, status, now)
		out = append(out, id)
	}
	if err != nil {
		return
	}
	if err = tx.Commit(); err != nil {
		return
	}
	if !keep {
		d.keepBriefly("q"+itoa(turn), prompt)
		d.keepBriefly("s"+itoa(ask), q.S("system"))
		for i, s := range seats {
			if s.S("body") != "" {
				d.keepBriefly("a"+itoa(out[i]), s.S("body"))
			}
		}
	}
	return
}

// history returns the messages a seat has seen, ending with the new prompt.
func (d *desk) history(ask Row, seat int64) ([]agent.Message, error) {
	msgs := []agent.Message{}
	if s := d.text("s"+ask.S("id"), ask.S("system")); s != "" {
		msgs = append(msgs, agent.Message{Role: "system", Content: s})
	}
	rs, err := d.a.DB.All("SELECT t.id,t.prompt,a.id AS answer,a.body,a.status FROM desk_turns t JOIN desk_answers a ON a.turn_id=t.id WHERE t.ask_id=? AND a.seat_id=? ORDER BY t.n", ask.I("id"), seat)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		q, body := d.text("q"+r.S("id"), r.S("prompt")), d.text("a"+r.S("answer"), r.S("body"))
		if q == "" {
			return nil, platform.UserError("The text of this question was not kept, so it cannot go on. Start a new one.")
		}
		if r.S("status") == "open" {
			msgs = append(msgs, agent.Message{Role: "user", Content: q})
			continue
		}
		if body == "" { // an answer that failed leaves nothing to refer to
			continue
		}
		msgs = append(msgs, agent.Message{Role: "user", Content: q}, agent.Message{Role: "assistant", Content: body})
	}
	return msgs, nil
}

func (d *desk) begin(c *platform.Ctx, ask Row, answers []int64, finds string) error {
	ps := []pending{}
	for _, id := range answers {
		s, err := d.a.DB.One("SELECT a.id,a.seat_id,m.* FROM desk_answers a JOIN desk_seats s ON s.id=a.seat_id JOIN desk_models m ON m.id=s.model_id WHERE a.id=?", id)
		if err != nil {
			return err
		}
		if s == nil {
			return platform.UserError("This model is no longer available.")
		}
		msgs, err := d.history(ask, s.I("seat_id"))
		if err != nil {
			return err
		}
		ps = append(ps, pending{answer: id, ask: ask.I("id"), model: s, msgs: msgs, finds: finds, keep: d.settings(c.WSID()).B("texts"), who: spender{ws: c.WSID(), user: c.UID(), name: c.User.S("name")}})
	}
	d.start(ps)
	return nil
}

func (d *desk) askRoutes() {
	a := d.a
	a.Member("GET /app/ask", "editor", func(c *platform.Ctx) error {
		in := Row{"tab": c.F("tab")}
		if id := (Row{"n": c.F("question")}).I("n"); id > 0 {
			q, err := a.Record("questions", c.WSID(), id)
			if err != nil {
				return err
			}
			in["text"], in["topic"], in["system"] = q.S("question"), q.S("topic"), q.S("frame")
		}
		return d.askForm(c, in, 200)
	})
	a.Member("POST /app/ask", "editor", func(c *platform.Ctx) error {
		ms, err := d.chosen(c)
		if err != nil {
			return err
		}
		chosen := []string{}
		for _, m := range ms {
			chosen = append(chosen, m.S("id"))
		}
		in := Row{"text": c.F("text"), "system": c.F("system"), "topic": platform.Trunc(60, c.F("topic")), "blind": c.F("blind") == "1", "shared": c.F("shared") == "1", "labels": d.labelsOf(c), "models": strings.Join(chosen, ",")}
		again := func(msg string) error { in["stop"] = msg; return d.askForm(c, in, 422) }
		switch {
		case in.S("text") == "":
			return again("Write a question first.")
		case len(in.S("text"))+len(in.S("system")) > longest:
			return again("This text is too long. Use at most 200,000 characters.")
		case len(ms) < 2 || len(ms) > 4:
			return again("Choose two, three or four models.")
		}
		v, err := d.judge(c.WSID(), in.S("labels"), in.S("system")+"\n"+in.S("text"), ids(in.S("models")))
		if err != nil {
			return err
		}
		stop, warn := gate(v, ms)
		if stop != "" {
			return again(stop)
		}
		if warn != "" && c.F("sure") != "1" {
			in["warn"] = warn
			return d.askForm(c, in, 422)
		}
		if !a.Allow("ask:"+itoa(c.UID()), 30, time.Minute) {
			return again("Too many questions in one minute. Wait a moment.")
		}
		in["title"], in["kind"] = titleOf(in.S("text")), "models"
		id, _, answers, err := d.insertAsk(c, in, in.S("text"), ms, in.B("blind"))
		if err != nil {
			return err
		}
		ask, err := a.Record("desk_asks", c.WSID(), id)
		if err != nil {
			return err
		}
		if err := d.begin(c, ask, answers, strings.Join(v.found, "; ")); err != nil {
			return err
		}
		return c.Go("/app/asks/"+itoa(id), "")
	})
	a.Member("POST /app/ask/paste", "editor", func(c *platform.Ctx) error {
		in := Row{"tab": "paste", "text": c.F("text"), "topic": platform.Trunc(60, c.F("topic")), "blind": c.F("blind") == "1", "shared": c.F("shared") == "1"}
		seats, seen := []Row{}, map[string]bool{}
		problem := ""
		for i, body := range c.R.Form["body"] {
			body = strings.TrimSpace(body)
			from := ""
			if i < len(c.R.Form["from"]) {
				from = strings.TrimSpace(c.R.Form["from"][i])
			}
			in[fmt.Sprintf("body%d", i)], in[fmt.Sprintf("from%d", i)] = body, from
			if body == "" && from == "" {
				continue
			}
			switch {
			case body == "" || from == "":
				problem = "Each answer needs a text and a name for where it came from."
			case len(from) > 80 || len(body) > longest:
				problem = "One of the answers or names is too long."
			case seen[strings.ToLower(from)]:
				problem = "Two answers have the same name. Use different names."
			}
			seen[strings.ToLower(from)] = true
			s := Row{"name": from, "body": body}
			if m, _ := a.DB.One("SELECT id,name FROM desk_models WHERE workspace_id=? AND lower(name)=lower(?)", c.WSID(), from); m != nil {
				s["id"], s["name"] = m.I("id"), m.S("name")
			}
			seats = append(seats, s)
		}
		switch {
		case in.S("text") == "" || len(in.S("text")) > longest:
			problem = "Write the question that was asked."
		case problem == "" && (len(seats) < 2 || len(seats) > 4):
			problem = "Paste two, three or four answers."
		}
		if problem != "" {
			in["stop"] = problem
			return d.askForm(c, in, 422)
		}
		in["title"], in["kind"] = titleOf(in.S("text")), "paste"
		id, _, _, err := d.insertAsk(c, in, in.S("text"), seats, in.B("blind"))
		if err != nil {
			return err
		}
		return c.Go("/app/asks/"+itoa(id), "")
	})
	a.Member("GET /app/asks", "viewer", func(c *platform.Ctx) error {
		q := c.F("q")
		rs, err := a.DB.All("SELECT q.id,q.title,q.topic,q.shared,q.blind,q.kind,q.user_id,q.sample,q.updated_at,u.name AS who,(SELECT COUNT(*) FROM desk_votes v WHERE v.ask_id=q.id) AS votes,(SELECT COUNT(*) FROM desk_votes v WHERE v.ask_id=q.id AND v.user_id=?1) AS voted,(SELECT COUNT(*) FROM desk_seats s WHERE s.ask_id=q.id) AS seats FROM desk_asks q LEFT JOIN users u ON u.id=q.user_id WHERE q.workspace_id=?2 AND (q.user_id=?1 OR q.shared=1) AND (?3='' OR instr(lower(q.title),lower(?3))>0 OR instr(lower(q.topic),lower(?3))>0) ORDER BY q.updated_at DESC,q.id DESC LIMIT 200", c.UID(), c.WSID(), q)
		if err != nil {
			return err
		}
		return c.Render("asks", Row{"Title": "Questions", "Rows": rs, "Q": q, "Me": c.UID()})
	})
	a.Member("GET /app/asks/{id}", "viewer", func(c *platform.Ctx) error {
		ask, err := d.ask(c, false)
		if err != nil {
			return err
		}
		return d.showAsk(c, ask)
	})
	a.Member("GET /app/asks/{id}/live", "viewer", func(c *platform.Ctx) error {
		ask, err := d.ask(c, false)
		if err != nil {
			return err
		}
		return d.live(c, ask, d.hidden(ask, c.UID()))
	})
	home := func(c *platform.Ctx) string { return "/app/asks/" + itoa(c.ID("id")) }
	a.Member("POST /app/asks/{id}/follow", "editor", func(c *platform.Ctx) error {
		ask, err := d.ask(c, true)
		if err != nil {
			return err
		}
		text := c.F("text")
		if ask.S("kind") != "models" {
			return platform.UserError("Pasted answers have no model to go on with.")
		}
		if text == "" || len(text) > longest {
			return platform.UserError("Write what you want to ask next.")
		}
		seats, err := a.DB.All("SELECT s.* FROM desk_seats s WHERE s.ask_id=? AND (?='all' OR s.id=?) ORDER BY s.letter", ask.I("id"), c.F("seat"), Row{"n": c.F("seat")}.I("n"))
		if err != nil {
			return err
		}
		if len(seats) == 0 {
			return platform.UserError("Choose who should answer.")
		}
		// everything that travels again is checked again, because rules may have changed
		full, ms, models := ask.S("system")+"\n"+text, []Row{}, []int64{}
		for _, s := range seats {
			h, err := d.history(ask, s.I("id"))
			if err != nil {
				return err
			}
			for _, m := range h {
				full += "\n" + m.Content
			}
			name := s.S("model")
			if d.hidden(ask, c.UID()) {
				name = "answer " + s.S("letter")
			}
			ms, models = append(ms, Row{"id": s.I("model_id"), "name": name}), append(models, s.I("model_id"))
		}
		v, err := d.judge(c.WSID(), ask.S("labels"), full, models)
		if err != nil {
			return err
		}
		stop, warn := gate(v, ms)
		if stop != "" {
			return platform.UserError(stop)
		}
		if warn != "" && c.F("sure") != "1" {
			return platform.UserError(warn + " Tick “Send it anyway” to go on.")
		}
		if !a.Allow("ask:"+itoa(c.UID()), 30, time.Minute) {
			return platform.UserError("Too many questions in one minute. Wait a moment.")
		}
		keep := d.settings(c.WSID()).B("texts")
		stored := text
		if !keep {
			stored = ""
		}
		tx, err := a.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		busy, err := first(tx, "SELECT COUNT(*) n,(SELECT MAX(n) FROM desk_turns WHERE ask_id=?1) turns FROM desk_answers WHERE ask_id=?1 AND status='open'", ask.I("id"))
		if err != nil {
			return err
		}
		if busy.I("n") > 0 {
			return platform.UserError("Wait until the answers are finished, or stop them.")
		}
		if busy.I("turns") >= 50 {
			return platform.UserError("This question has 50 rounds. Start a new one.")
		}
		now := platform.Now()
		res, err := tx.Exec("INSERT INTO desk_turns(ask_id,workspace_id,n,prompt,created_at) VALUES(?,?,?,?,?)", ask.I("id"), c.WSID(), busy.I("turns")+1, stored, now)
		if err != nil {
			return err
		}
		turn, _ := res.LastInsertId()
		answers := []int64{}
		for _, s := range seats {
			res, err := tx.Exec("INSERT INTO desk_answers(ask_id,workspace_id,turn_id,seat_id,status,created_at) VALUES(?,?,?,?,'open',?)", ask.I("id"), c.WSID(), turn, s.I("id"), now)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			answers = append(answers, id)
		}
		if _, err := tx.Exec("UPDATE desk_asks SET updated_at=? WHERE id=?", now, ask.I("id")); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if !keep {
			d.keepBriefly("q"+itoa(turn), text)
		}
		if err := d.begin(c, ask, answers, strings.Join(v.found, "; ")); err != nil {
			for _, id := range answers {
				_, _ = a.DB.Run("UPDATE desk_answers SET status='failed',note='This answer could not be started.' WHERE id=?", id)
			}
			return err
		}
		return c.Go(home(c)+"#end", "")
	})
	a.Member("POST /app/asks/{id}/stop", "editor", func(c *platform.Ctx) error {
		ask, err := d.ask(c, true)
		if err != nil {
			return err
		}
		rs, _ := a.DB.All("SELECT id FROM desk_answers WHERE ask_id=? AND status='open'", ask.I("id"))
		wait := []*job{}
		d.mu.Lock()
		for _, r := range rs {
			if j := d.jobs[r.I("id")]; j != nil {
				j.cancel()
				wait = append(wait, j)
			}
		}
		d.mu.Unlock()
		for _, j := range wait { // the page that follows should show the end
			for range 40 {
				j.mu.Lock()
				done := j.done
				j.mu.Unlock()
				if done {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
		}
		return c.Go(home(c), "Stopped. What had arrived is kept and counted.")
	})
	a.Member("POST /app/asks/{id}/vote", "editor", func(c *platform.Ctx) error {
		ask, err := d.ask(c, false)
		if err != nil {
			return err
		}
		turn, seat := Row{"n": c.F("turn")}.I("n"), Row{"n": c.F("seat")}.I("n")
		if a.DB.Int("SELECT COUNT(*) FROM desk_turns WHERE id=? AND ask_id=?", turn, ask.I("id")) == 0 || c.F("seat") == "" {
			return platform.UserError("Choose an answer, or “none is better”.")
		}
		n := a.DB.Int("SELECT COUNT(*) FROM desk_answers WHERE turn_id=? AND status IN('done','typed')", turn)
		if a.DB.Int("SELECT COUNT(*) FROM desk_answers WHERE turn_id=? AND status='open'", turn) > 0 || n < 2 {
			return platform.UserError("A judgement needs at least two finished answers.")
		}
		if seat != 0 && a.DB.Int("SELECT COUNT(*) FROM desk_answers WHERE turn_id=? AND seat_id=? AND status IN('done','typed')", turn, seat) == 0 {
			return platform.UserError("Choose one of the finished answers.")
		}
		if _, err := a.DB.Run("INSERT INTO desk_votes(workspace_id,ask_id,turn_id,user_id,seat_id,reason,blind,created_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(turn_id,user_id) DO UPDATE SET seat_id=excluded.seat_id,reason=excluded.reason,blind=excluded.blind,created_at=excluded.created_at", c.WSID(), ask.I("id"), turn, c.UID(), seat, platform.Trunc(1000, c.F("reason")), d.hidden(ask, c.UID()), platform.Now()); err != nil {
			return err
		}
		return c.Go(home(c)+"#t"+itoa(turn), "Judgement saved.")
	})
	a.Member("POST /app/asks/{id}/reveal", "viewer", func(c *platform.Ctx) error {
		ask, err := d.ask(c, false)
		if err != nil {
			return err
		}
		_, err = a.DB.Run("INSERT OR IGNORE INTO desk_opened(ask_id,user_id,workspace_id) VALUES(?,?,?)", ask.I("id"), c.UID(), c.WSID())
		if err != nil {
			return err
		}
		return c.Go(home(c), "The names are shown. A judgement from you now counts as one with names.")
	})
	a.Member("POST /app/asks/{id}/share", "editor", func(c *platform.Ctx) error {
		ask, err := d.ask(c, true)
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("UPDATE desk_asks SET shared=1-shared WHERE id=?", ask.I("id")); err != nil {
			return err
		}
		if ask.B("shared") {
			return c.Go(home(c), "Only you can open this question now.")
		}
		return c.Go(home(c), "Everybody in this workspace can read and judge this question now.")
	})
	a.Member("POST /app/asks/{id}/delete", "editor", func(c *platform.Ctx) error {
		ask, err := d.ask(c, true)
		if err != nil {
			return err
		}
		id := ask.I("id")
		if a.DB.Int("SELECT COUNT(*) FROM desk_answers WHERE ask_id=? AND status='open'", id) > 0 {
			return platform.UserError("Stop the answers first.")
		}
		tx, err := a.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, t := range []string{"desk_votes", "desk_answers", "desk_turns", "desk_seats", "desk_opened"} {
			if _, err := tx.Exec("DELETE FROM "+t+" WHERE ask_id=?", id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("DELETE FROM desk_asks WHERE id=?", id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		d.flush()
		return c.Go("/app/asks", "Question, answers and judgements deleted. The costs stay in the records.")
	})
	a.Member("POST /app/asks/{id}/keep", "editor", func(c *platform.Ctx) error {
		ask, err := d.ask(c, false)
		if err != nil {
			return err
		}
		if d.hidden(ask, c.UID()) {
			return platform.UserError("Judge first. The library shows the name of the model.")
		}
		r, _ := a.DB.One("SELECT a.id,a.body,a.status,t.id AS turn,t.prompt,s.model FROM desk_answers a JOIN desk_turns t ON t.id=a.turn_id JOIN desk_seats s ON s.id=a.seat_id WHERE a.id=? AND a.ask_id=?", Row{"n": c.F("answer")}.I("n"), ask.I("id"))
		if r == nil {
			return platform.ErrNotFound
		}
		body := d.text("a"+r.S("id"), r.S("body"))
		if body == "" || r.S("status") == "open" {
			return platform.UserError("This answer has no text to keep.")
		}
		if c.F("reason") == "" {
			return platform.UserError("Write one sentence about why this answer is worth keeping.")
		}
		title := platform.Trunc(200, c.F("title"))
		if title == "" {
			title = ask.S("title")
		}
		id, err := a.DB.Insert("kept", Row{"workspace_id": c.WSID(), "created_by": c.UID(), "created_at": platform.Now(), "updated_at": platform.Now(), "title": title, "topic": ask.S("topic"), "model": r.S("model"), "reason": platform.Trunc(1000, c.F("reason")), "question": d.text("q"+r.S("turn"), r.S("prompt")), "answer": body})
		if err != nil {
			return err
		}
		return c.Go("/app/kept/"+itoa(id), "Kept in the library. The whole workspace can read it.")
	})
	a.Member("GET /app/asks/{id}/compare", "viewer", func(c *platform.Ctx) error {
		ask, err := d.ask(c, false)
		if err != nil {
			return err
		}
		get := func(k string) (Row, error) {
			r, err := a.DB.One("SELECT a.id,a.turn_id,a.body,s.letter,s.model FROM desk_answers a JOIN desk_seats s ON s.id=a.seat_id WHERE a.id=? AND a.ask_id=? AND a.status<>'open'", Row{"n": c.F(k)}.I("n"), ask.I("id"))
			if err == nil && r == nil {
				err = platform.ErrNotFound
			}
			return r, err
		}
		x, err := get("a")
		if err != nil {
			return err
		}
		y, err := get("b")
		if err != nil {
			return err
		}
		l, r := d.text("a"+x.S("id"), x.S("body")), d.text("a"+y.S("id"), y.S("body"))
		left, right := compare(l, r)
		nl, nr := onlyNumbers(l, r)
		if d.hidden(ask, c.UID()) {
			x["model"], y["model"] = "", ""
		}
		return c.Render("compare", Row{"Title": "Differences", "Ask": ask, "L": x, "R": y, "Left": left, "Right": right, "NumL": nl, "NumR": nr, "Empty": l == "" || r == ""})
	})
	d.scoreRoutes()
}

func (d *desk) showAsk(c *platform.Ctx, ask Row) error {
	db, id := d.a.DB, ask.I("id")
	set, hidden := d.settings(c.WSID()), d.hidden(ask, c.UID())
	seats, err := db.All("SELECT * FROM desk_seats WHERE ask_id=? ORDER BY letter", id)
	if err != nil {
		return err
	}
	turns, err := db.All("SELECT * FROM desk_turns WHERE ask_id=? ORDER BY n", id)
	if err != nil {
		return err
	}
	as, err := db.All("SELECT a.*,s.letter,s.model,k.first_ms,k.total_ms,k.tokens_in,k.tokens_out,k.counted,k.book,k.hold,k.price_id,k.started_at,k.status AS call_status FROM desk_answers a JOIN desk_seats s ON s.id=a.seat_id LEFT JOIN desk_calls k ON k.id=a.call_id WHERE a.ask_id=? ORDER BY s.letter", id)
	if err != nil {
		return err
	}
	open, seen, sum := false, map[int64]bool{}, int64(0)
	for _, a := range as {
		sum += a.I("book")
	}
	for _, t := range turns {
		t["prompt"] = d.text("q"+t.S("id"), t.S("prompt"))
		mine, done := []Row{}, 0
		fast, cheap := int64(-1), int64(-1)
		for _, a := range as {
			if a.I("turn_id") != t.I("id") {
				continue
			}
			a["body"] = d.text("a"+a.S("id"), a.S("body"))
			if s := a.S("status"); s == "done" || s == "typed" {
				done++
			}
			if a.S("status") == "open" {
				open = true
			}
			if hidden {
				a["model"] = ""
				if a.S("status") == "failed" {
					a["note"] = "This answer failed. The reason is shown after you judged."
				}
			} else if a.I("call_id") > 0 {
				ms, book := a.I("first_ms"), a.I("book")
				d.dress2(a, set)
				a["figures"] = true
				if a.S("status") == "done" {
					if fast < 0 || ms < fast {
						fast = ms
					}
					if a.I("price_id") > 0 && (cheap < 0 || book < cheap) {
						cheap = book
					}
				}
			}
			mine = append(mine, a)
		}
		firsts, cheaps := []Row{}, []Row{}
		for _, a := range mine {
			if a.S("status") == "done" && !hidden && a.I("call_id") > 0 {
				if a.I("first_ms") == fast {
					firsts = append(firsts, a)
				}
				if a.I("price_id") > 0 && a.I("book") == cheap {
					cheaps = append(cheaps, a)
				}
			}
		}
		if len(mine) > 1 && len(firsts) == 1 { // a tie has no best
			firsts[0]["fast"] = true
		}
		if len(mine) > 1 && len(cheaps) == 1 {
			cheaps[0]["cheap"] = true
		}
		full := 0
		for _, a := range mine {
			if a.S("body") != "" {
				full++
			}
		}
		t["pairs"] = full > 1
		t["answers"], t["judge"] = mine, done > 1 && !slices.ContainsFunc(mine, func(a Row) bool { return a.S("status") == "open" })
		votes, _ := db.All("SELECT v.*,u.name AS who,s.letter,s.model FROM desk_votes v LEFT JOIN users u ON u.id=v.user_id LEFT JOIN desk_seats s ON s.id=v.seat_id WHERE v.turn_id=? ORDER BY v.id", t.I("id"))
		for _, v := range votes {
			if v.I("user_id") == c.UID() {
				t["my"] = v
				seen[t.I("id")] = true
			}
		}
		if hidden { // the opinion of others would not be independent
			t["votes"], t["others"] = []Row{}, len(votes)
		} else {
			t["votes"] = votes
		}
	}
	return c.Render("ask_show", Row{"Title": ask.S("title"), "Ask": ask, "System": d.text("s"+ask.S("id"), ask.S("system")), "Seats": seats, "Turns": turns, "Hidden": hidden, "Open": open, "Sum": amount(sum, set.S("currency")), "Calls": ask.S("kind") == "models", "Edit": c.Can("editor"), "Numbers": !set.B("texts"), "Set": set})
}

// dress2 adds readable values to an answer with the numbers of its call.
func (d *desk) dress2(a, set Row) {
	st := a.S("status")
	a["status"] = a.S("call_status")
	d.dress(a, set)
	a["status"] = st
}
